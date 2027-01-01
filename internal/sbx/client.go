package sbx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	envSocketPath = "DOCKER_SANDBOXES_API"

	// childWaitDelay bounds how long a cancelled or exited sbx child may keep
	// its captured stdout/stderr pipes open (grandchildren inherit them).
	childWaitDelay = 2 * time.Second

	// defaultDialTimeout bounds establishing a connection to the daemon socket.
	defaultDialTimeout = 10 * time.Second

	// defaultResponseHeaderTimeout bounds waiting for response headers on
	// non-streaming daemon requests. StreamEvents uses a separate client with no
	// response-header timeout.
	defaultResponseHeaderTimeout = 30 * time.Second

	// MaxConcurrentCLI caps the short sbx CLI calls one Client runs at once, so
	// background sweeps cannot flood the daemon with parallel sessions.
	// Streaming commands (Exec, CreateSandbox, RunCLI) are not counted.
	MaxConcurrentCLI = 3
)

// Client talks to the local sandboxd daemon over its unix socket using the
// daemon's HTTP (REST) API.
type Client struct {
	http       *http.Client
	streamHTTP *http.Client
	socketPath string
	base       string
	cliSlots   chan struct{}
	// versionMu guards the cached `sbx version` result. The zero value is ready
	// to use, so a hand-built Client still works. now and versionTTL are test
	// seams: both fall back to the real clock and defaultVersionTTL when nil/zero.
	versionMu     sync.Mutex
	versions      Versions
	versionAt     time.Time
	versionTTL    time.Duration
	versionGen    uint64
	versionLoaded bool
	now           func() time.Time
}

// SocketPath returns the unix socket path this client connects to, falling back
// to the default SocketPath when empty.
func (c *Client) SocketPath() string {
	if c.socketPath != "" {
		return c.socketPath
	}
	return SocketPath()
}

// SocketPath resolves the sandboxd unix socket path. Precedence: DOCKER_SANDBOXES_API,
// then the platform default under the user's home directory.
func SocketPath() string {
	if p := os.Getenv(envSocketPath); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return defaultSocketPath
	}
	return filepath.Join(home, defaultSocketPath)
}

// New builds a client bound to socketPath. An empty path resolves via SocketPath.
func New(socketPath string) *Client {
	if socketPath == "" {
		socketPath = SocketPath()
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		d := net.Dialer{Timeout: defaultDialTimeout}
		return d.DialContext(ctx, "unix", socketPath)
	}
	tr := &http.Transport{
		DialContext:           dial,
		ResponseHeaderTimeout: defaultResponseHeaderTimeout,
	}
	streamTr := &http.Transport{
		DialContext: dial,
	}
	return &Client{
		http:       &http.Client{Transport: tr},
		streamHTTP: &http.Client{Transport: streamTr},
		socketPath: socketPath,
		base:       "http://sandboxd",
		cliSlots:   make(chan struct{}, MaxConcurrentCLI),
	}
}

// APIError is a non-2xx response from the daemon, carrying its JSON message.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("sandboxd returned HTTP %d", e.Status)
}

// IsNotFound reports whether err is a 404 from the daemon.
func IsNotFound(err error) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == http.StatusNotFound
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("encode request: %w", err)
		}
		reader = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("sandboxd request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeError(resp)
	}
	if out == nil {
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func decodeError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var payload struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &payload)
	if payload.Message == "" {
		payload.Message = strings.TrimSpace(string(raw))
	}
	return &APIError{Status: resp.StatusCode, Message: payload.Message}
}

// syncWriter serializes concurrent stdout/stderr writes into a shared stream.
type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// runCLIStreams executes the sbx binary with stdout and stderr captured
// separately, optionally piping stdin and teeing output to stream. On a
// non-zero exit the error carries stderr (and stdout if needed) so callers can
// surface CLI messages directly.
func (c *Client) runCLIStreams(ctx context.Context, stdin io.Reader, stream io.Writer, args ...string) (string, string, error) {
	release, err := c.acquireCLI(ctx)
	if err != nil {
		return "", "", err
	}
	defer release()
	cmd := cliCommand(ctx, args...)
	var stdoutBuf, stderrBuf bytes.Buffer
	if stream != nil {
		sw := &syncWriter{w: stream}
		cmd.Stdout = io.MultiWriter(&stdoutBuf, sw)
		cmd.Stderr = io.MultiWriter(&stderrBuf, sw)
	} else {
		cmd.Stdout = &stdoutBuf
		cmd.Stderr = &stderrBuf
	}
	if stdin != nil {
		cmd.Stdin = stdin
	}
	runErr := cmd.Run()
	stdout := stdoutBuf.String()
	stderr := stderrBuf.String()
	if runErr != nil {
		if ctx.Err() != nil {
			return stdout, stderr, ctx.Err()
		}
		combined := combineOutput(stderr, stdout)
		msg := strings.TrimSpace(combined)
		if msg == "" {
			msg = runErr.Error()
		}
		if daemonRestartNotice(msg) {
			return stdout, stderr, newDaemonRestartError(msg)
		}
		return stdout, stderr, errors.New(msg)
	}
	return stdout, stderr, nil
}

func combineOutput(first, second string) string {
	f := strings.TrimSpace(first)
	s := strings.TrimSpace(second)
	switch {
	case f != "" && s != "":
		return f + "\n" + s
	case f != "":
		return f
	default:
		return s
	}
}

// runCLI executes the sbx binary, optionally piping stdin and teeing output to
// a stream. It returns stdout on success; on a non-zero exit the error carries
// the CLI's stderr/stdout message so callers can surface it directly.
func (c *Client) runCLI(ctx context.Context, stdin io.Reader, stream io.Writer, args ...string) (string, error) {
	stdout, _, err := c.runCLIStreams(ctx, stdin, stream, args...)
	return stdout, err
}

// decodeCLIJSON unmarshals into v the JSON value embedded in sbx stdout raw.
// It skips non-JSON lines so callers remain tolerant of CLI banner text. It
// returns an error when raw holds no decodable JSON value.
func decodeCLIJSON(raw string, v any) error {
	for offset := 0; offset < len(raw); {
		line := raw[offset:]
		end := strings.IndexByte(line, '\n')
		if end >= 0 {
			line = line[:end]
		}
		if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
			var value json.RawMessage
			if err := json.NewDecoder(strings.NewReader(raw[offset:])).Decode(&value); err == nil {
				return json.Unmarshal(value, v)
			}
		}
		if end < 0 {
			break
		}
		offset += end + 1
	}
	return errors.New("no JSON value in output")
}

func (c *Client) acquireCLI(ctx context.Context) (func(), error) {
	if c.cliSlots == nil {
		return func() {}, nil
	}
	select {
	case c.cliSlots <- struct{}{}:
		return func() { <-c.cliSlots }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func cliCommand(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, BinaryPath(), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); err != nil {
			return cmd.Process.Signal(syscall.SIGTERM)
		}
		return nil
	}
	cmd.WaitDelay = childWaitDelay
	return cmd
}

type inspectCacheKey struct{}

type inspectCache struct {
	mu      sync.Mutex
	details map[string]InspectDetail
}

// WithInspectCache returns a context under which InspectDetail and Mounts
// reuse one `sbx inspect` per sandbox. Mount changes made through the Client
// with that context drop the sandbox's entry; changes made elsewhere are not
// seen, so scope it to one short pass.
func WithInspectCache(ctx context.Context) context.Context {
	if _, ok := ctx.Value(inspectCacheKey{}).(*inspectCache); ok {
		return ctx
	}
	return context.WithValue(ctx, inspectCacheKey{}, &inspectCache{details: map[string]InspectDetail{}})
}

func cachedInspect(ctx context.Context, sandbox string) (InspectDetail, bool) {
	cache, ok := ctx.Value(inspectCacheKey{}).(*inspectCache)
	if !ok {
		return InspectDetail{}, false
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	detail, ok := cache.details[sandbox]
	return detail, ok
}

func storeInspect(ctx context.Context, sandbox string, detail InspectDetail) {
	if cache, ok := ctx.Value(inspectCacheKey{}).(*inspectCache); ok {
		cache.mu.Lock()
		cache.details[sandbox] = detail
		cache.mu.Unlock()
	}
}

func forgetInspect(ctx context.Context, sandbox string) {
	if cache, ok := ctx.Value(inspectCacheKey{}).(*inspectCache); ok {
		cache.mu.Lock()
		delete(cache.details, sandbox)
		cache.mu.Unlock()
	}
}
