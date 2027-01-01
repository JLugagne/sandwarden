package kits

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/ssh"
	"github.com/kevinburke/ssh_config"
	gossh "golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// defaultSSHUser is the login name git hosts expect when neither the url nor
// ~/.ssh/config names one.
const defaultSSHUser = "git"

// defaultSSHKeyNames are the key names ssh loads when no IdentityFile applies.
var defaultSSHKeyNames = []string{"id_ed25519", "id_ecdsa", "id_rsa"}

// Auth selects how a skill store is fetched.
type Auth string

const (
	// AuthPublic clones without credentials; the URL may still embed a token.
	AuthPublic Auth = ""
	// AuthSSH authenticates with the user's ssh-agent or the default private
	// keys of ~/.ssh; host keys are verified against ~/.ssh/known_hosts.
	AuthSSH Auth = "ssh"
)

type checkoutMutex struct {
	mu   sync.Mutex
	refs int
}

var checkoutLocks = struct {
	sync.Mutex
	m map[string]*checkoutMutex
}{m: map[string]*checkoutMutex{}}

func lockCheckoutDir(dir string) func() {
	key := dir
	if abs, err := filepath.Abs(dir); err == nil {
		key = abs
	}
	checkoutLocks.Lock()
	entry, ok := checkoutLocks.m[key]
	if !ok {
		entry = &checkoutMutex{}
		checkoutLocks.m[key] = entry
	}
	entry.refs++
	checkoutLocks.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		checkoutLocks.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(checkoutLocks.m, key)
		}
		checkoutLocks.Unlock()
	}
}

// Checkout replaces dir with a fresh clone of url, optionally checked out at a
// branch or tag ref. The clone lands in a sibling temporary directory first, so
// a failed fetch never destroys the previous checkout.
func Checkout(ctx context.Context, dir, url, ref string, auth Auth) error {
	url = strings.TrimSpace(url)
	if url == "" {
		return errors.New("git url is required")
	}
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errors.New("checkout directory is required")
	}
	dir = filepath.Clean(dir)
	if auth == AuthPublic && isSSHURL(url) {
		auth = AuthSSH
	}
	if err := ValidateAuthURL(url, auth); err != nil {
		return err
	}
	unlock := lockCheckoutDir(dir)
	defer unlock()

	options := &git.CloneOptions{URL: url}
	if auth == AuthSSH {
		method, closeAuth, err := sshAuth(url)
		if err != nil {
			return err
		}
		defer closeAuth()
		options.Auth = method
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, ".checkout-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	repo, err := git.PlainCloneContext(ctx, tmp, false, options)
	if err != nil {
		return fmt.Errorf("clone %s: %w", url, err)
	}
	if ref = strings.TrimSpace(ref); ref != "" {
		if err := checkoutRef(repo, ref); err != nil {
			return err
		}
	}
	previousDir, err := os.MkdirTemp(parent, ".previous-*")
	if err != nil {
		return err
	}
	previous := filepath.Join(previousDir, "prev")
	defer os.RemoveAll(previousDir)
	if _, err := os.Stat(dir); err == nil {
		if err := os.Rename(dir, previous); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, dir); err != nil {
		if _, statErr := os.Stat(previous); statErr == nil {
			_ = os.Rename(previous, dir)
		}
		return err
	}
	return nil
}

// ValidateAuthURL rejects auth/url combinations go-git cannot serve: SSH
// authentication paired with an http(s) URL fails deep inside the HTTP
// transport with an opaque "invalid auth method" error instead of clearly
// naming the mismatch, and an unrecognized auth value would otherwise only
// surface once a clone is attempted.
func ValidateAuthURL(url string, auth Auth) error {
	switch auth {
	case AuthPublic:
		return nil
	case AuthSSH:
		lower := strings.ToLower(strings.TrimSpace(url))
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			return fmt.Errorf("ssh authentication requires an ssh:// or git@host:path url, not %s", url)
		}
		return nil
	default:
		return fmt.Errorf("unsupported auth %q", auth)
	}
}

// agentSigners returns the keys held by a running ssh-agent, trying
// SSH_AUTH_SOCK first and falling back to the socket paths a desktop session
// commonly starts one at: a process launched from a desktop entry (rather than
// a login shell) often does not inherit SSH_AUTH_SOCK even though an agent is
// running. The caller must invoke the returned closer once the signers are no
// longer needed.
func agentSigners() ([]gossh.Signer, func(), error) {
	var candidates []string
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		candidates = append(candidates, sock)
	}
	if runtimeDir := os.Getenv("XDG_RUNTIME_DIR"); runtimeDir != "" {
		candidates = append(candidates,
			filepath.Join(runtimeDir, "ssh-agent.socket"),
			filepath.Join(runtimeDir, "keyring", "ssh"),
		)
	}
	var lastErr error
	for _, sock := range candidates {
		conn, err := net.Dial("unix", sock)
		if err != nil {
			lastErr = err
			continue
		}
		signers, err := agent.NewClient(conn).Signers()
		if err != nil {
			_ = conn.Close()
			lastErr = err
			continue
		}
		return signers, func() { _ = conn.Close() }, nil
	}
	if lastErr != nil {
		return nil, func() {}, errors.Join(errors.New("connect to ssh agent"), lastErr)
	}
	return nil, func() {}, errors.New("no ssh agent socket found")
}

// isSSHURL reports whether url uses SSH transport (ssh://, git@, or scp-style user@host:path).
func isSSHURL(url string) bool {
	lower := strings.ToLower(strings.TrimSpace(url))
	if strings.HasPrefix(lower, "ssh://") || strings.HasPrefix(lower, "git@") {
		return true
	}
	if strings.Contains(lower, "://") {
		return false
	}
	if at := strings.Index(url, "@"); at > 0 {
		if colon := strings.Index(url[at:], ":"); colon > 0 {
			return true
		}
	}
	return false
}

func resolveTagCommit(repo *git.Repository, h plumbing.Hash) plumbing.Hash {
	if obj, err := repo.TagObject(h); err == nil {
		if commit, err := obj.Commit(); err == nil {
			return commit.Hash
		}
	}
	return h
}

// checkoutRef switches a fresh clone to a branch, tag, revision, or commit SHA.
func checkoutRef(repo *git.Repository, ref string) error {
	worktree, err := repo.Worktree()
	if err != nil {
		return err
	}
	branch := plumbing.NewBranchReferenceName(ref)
	if err := worktree.Checkout(&git.CheckoutOptions{Branch: branch, Force: true}); err == nil {
		return nil
	}
	if remote, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", ref), true); err == nil {
		return worktree.Checkout(&git.CheckoutOptions{Branch: branch, Hash: remote.Hash(), Create: true, Force: true})
	}
	if tag, err := repo.Tag(ref); err == nil {
		return worktree.Checkout(&git.CheckoutOptions{Hash: resolveTagCommit(repo, tag.Hash()), Force: true})
	}
	if tagRef, err := repo.Reference(plumbing.ReferenceName("refs/tags/"+ref), true); err == nil {
		return worktree.Checkout(&git.CheckoutOptions{Hash: resolveTagCommit(repo, tagRef.Hash()), Force: true})
	}
	cleanRef := strings.TrimPrefix(ref, "refs/heads/")
	cleanRef = strings.TrimPrefix(cleanRef, "refs/tags/")
	cleanRef = strings.TrimPrefix(cleanRef, "refs/remotes/origin/")
	if cleanRef != ref {
		cleanBranch := plumbing.NewBranchReferenceName(cleanRef)
		if err := worktree.Checkout(&git.CheckoutOptions{Branch: cleanBranch, Force: true}); err == nil {
			return nil
		}
		if remote, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", cleanRef), true); err == nil {
			return worktree.Checkout(&git.CheckoutOptions{Branch: cleanBranch, Hash: remote.Hash(), Create: true, Force: true})
		}
		if tag, err := repo.Tag(cleanRef); err == nil {
			return worktree.Checkout(&git.CheckoutOptions{Hash: resolveTagCommit(repo, tag.Hash()), Force: true})
		}
		if tagRef, err := repo.Reference(plumbing.ReferenceName("refs/tags/"+cleanRef), true); err == nil {
			return worktree.Checkout(&git.CheckoutOptions{Hash: resolveTagCommit(repo, tagRef.Hash()), Force: true})
		}
	}
	if hash, err := repo.ResolveRevision(plumbing.Revision(ref)); err == nil {
		return worktree.Checkout(&git.CheckoutOptions{Hash: *hash, Force: true})
	}
	if cleanRef != ref {
		if hash, err := repo.ResolveRevision(plumbing.Revision(cleanRef)); err == nil {
			return worktree.Checkout(&git.CheckoutOptions{Hash: *hash, Force: true})
		}
	}
	if plumbing.IsHash(ref) {
		h := plumbing.NewHash(ref)
		if _, err := repo.CommitObject(h); err == nil {
			return worktree.Checkout(&git.CheckoutOptions{Hash: h, Force: true})
		}
	}
	return fmt.Errorf("ref %q is neither a branch, tag, nor commit revision", ref)
}

// sshAuth resolves an SSH auth method for url the way ssh itself would: the
// identity files ~/.ssh/config names for that host, then the keys held by a
// running ssh-agent, then the default ~/.ssh keys — all offered in one attempt
// so the server picks whichever it recognizes (a single wrong-but-present key
// would otherwise be tried alone and rejected, even though a working key sits
// right next to it). "IdentitiesOnly yes" drops the agent keys, as in OpenSSH.
// The login name comes from url, else ~/.ssh/config, else "git". Host keys are
// verified against ~/.ssh/known_hosts by go-git.
func sshAuth(url string) (transport.AuthMethod, func(), error) {
	host, user := sshEndpoint(url)
	config := sshConfig()
	if user == "" {
		user = strings.TrimSpace(config.Get(host, "User"))
	}
	if user == "" {
		user = defaultSSHUser
	}
	signers, closeFn, err := sshSigners(host, config)
	if err != nil {
		return nil, func() {}, err
	}
	return &ssh.PublicKeysCallback{
		User:     user,
		Callback: func() ([]gossh.Signer, error) { return signers, nil },
	}, closeFn, nil
}

// sshConfig reads ~/.ssh/config relative to the current HOME. The package
// default resolves the home directory through /etc/passwd instead, which
// ignores a HOME override.
func sshConfig() *ssh_config.UserSettings {
	settings := &ssh_config.UserSettings{IgnoreErrors: true}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	settings.ConfigFinder(func() string { return filepath.Join(home, ".ssh", "config") })
	return settings
}

// sshEndpoint extracts the host and the login name url carries, tolerating a
// url go-git cannot parse: the clone itself will report that failure.
func sshEndpoint(url string) (host, user string) {
	endpoint, err := transport.NewEndpoint(url)
	if err != nil {
		return "", ""
	}
	return endpoint.Host, endpoint.User
}

// sshSigners collects every key worth offering for host, deduplicated by
// fingerprint so a key present both on disk and in the agent does not burn two
// of the server's authentication attempts.
func sshSigners(host string, config *ssh_config.UserSettings) ([]gossh.Signer, func(), error) {
	var signers []gossh.Signer
	seen := make(map[string]bool)
	add := func(candidates ...gossh.Signer) {
		for _, signer := range candidates {
			fingerprint := gossh.FingerprintSHA256(signer.PublicKey())
			if seen[fingerprint] {
				continue
			}
			seen[fingerprint] = true
			signers = append(signers, signer)
		}
	}
	var failures []error
	closeFn := func() {}
	for _, path := range sshIdentityFiles(host, config) {
		key, err := ssh.NewPublicKeysFromFile(defaultSSHUser, path, "")
		if err != nil {
			failures = append(failures, errors.Join(fmt.Errorf("load %s", path), err))
			continue
		}
		add(key.Signer)
	}
	if !strings.EqualFold(strings.TrimSpace(config.Get(host, "IdentitiesOnly")), "yes") {
		fromAgent, agentClose, err := agentSigners()
		if err != nil {
			failures = append(failures, err)
		} else {
			closeFn = agentClose
		}
		add(fromAgent...)
	}
	if len(signers) == 0 {
		closeFn()
		return nil, func() {}, errors.Join(append([]error{sshNoKeyError(host)}, failures...)...)
	}
	return signers, closeFn, nil
}

// sshIdentityFiles lists the existing private keys to offer for host: those
// ~/.ssh/config declares first, then the default names, so a host-specific key
// is tried before the generic ones.
func sshIdentityFiles(host string, config *ssh_config.UserSettings) []string {
	var paths []string
	seen := make(map[string]bool)
	for _, entry := range config.GetAll(host, "IdentityFile") {
		if path := expandSSHPath(entry); path != "" && !seen[path] {
			seen[path] = true
			paths = append(paths, path)
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		for _, name := range defaultSSHKeyNames {
			path := filepath.Join(home, ".ssh", name)
			if !seen[path] {
				seen[path] = true
				paths = append(paths, path)
			}
		}
	}
	return slices.DeleteFunc(paths, func(path string) bool {
		info, err := os.Stat(path)
		return err != nil || info.IsDir()
	})
}

// expandSSHPath resolves the ~ and quoting ssh_config permits in an
// IdentityFile entry; a path relative to nothing else resolves under ~/.ssh,
// as ssh does.
func expandSSHPath(entry string) string {
	entry = strings.Trim(strings.TrimSpace(entry), `"`)
	if entry == "" {
		return ""
	}
	if filepath.IsAbs(entry) {
		return filepath.Clean(entry)
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	switch {
	case entry == "~":
		return home
	case strings.HasPrefix(entry, "~/"):
		return filepath.Join(home, entry[2:])
	default:
		return filepath.Join(home, ".ssh", entry)
	}
}

// sshNoKeyError names the three places a key was looked for, so the message
// tells the user which one to populate.
func sshNoKeyError(host string) error {
	if host == "" {
		host = "this host"
	}
	return fmt.Errorf("no usable ssh key for %s: nothing in ssh-agent, no IdentityFile in ~/.ssh/config for that host, and no %s in ~/.ssh",
		host, strings.Join(defaultSSHKeyNames, "/"))
}
