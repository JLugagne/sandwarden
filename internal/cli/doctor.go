package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/JLugagne/sandwarden/internal/app"
	"github.com/JLugagne/sandwarden/internal/fleet"
	"github.com/JLugagne/sandwarden/internal/sbx"
	"github.com/spf13/cobra"
)

func doctorCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check sandbox specs for secrets and sbx compatibility",
		Long: "doctor checks every sandbox sbxenv.yaml/spec.yaml environment block against the same\n" +
			"heuristic the create path enforces. Findings report the variable name, file\n" +
			"and line only: values are never printed. It also prints the installed sbx\n" +
			"version and lists the sandboxes whose create block needs a newer sbx. It\n" +
			"exits non-zero when secret findings exist.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			core, closeApp, err := openApp(cmd.Context(), opts)
			if err != nil {
				return err
			}
			defer closeApp()

			out := cmd.OutOrStdout()
			sandboxes := core.Fleet.Sandboxes()

			versions, versionErr := core.Sbx.Versions(cmd.Context())
			version := versions.Effective()
			if versionErr != nil && !version.Known {
				fmt.Fprintf(cmd.ErrOrStderr(), "doctor: could not read the sbx version: %v\n", versionErr)
			}
			if versions.Client.Known {
				fmt.Fprintf(out, "doctor: sbx CLI is %s\n", versions.Client)
			}
			if versions.ServerPresent && versions.Server.Known {
				fmt.Fprintf(out, "doctor: sbx daemon is %s\n", versions.Server)
			}
			restartRequired := versions.DaemonRestartRequired()
			var restartErr error
			if restartRequired {
				restartErr = &sbx.DaemonRestartError{ClientVersion: versions.Client, ServerVersion: versions.Server}
				fmt.Fprintf(out, "doctor: %v\n", restartErr)
			}

			// Compatibility section: list the sandboxes whose create block uses
			// features the installed sbx cannot run. An unknown version skips it.
			if version.Known {
				fmt.Fprintf(out, "doctor: installed sbx is %s\n", version)
			} else {
				fmt.Fprintln(out, "doctor: installed sbx version is unknown; compatibility checks are skipped")
			}
			affected := 0
			for _, s := range sandboxes {
				for _, message := range core.SandboxCompatibility(cmd.Context(), s) {
					affected++
					fmt.Fprintf(out, "sbx compatibility: sandbox %s: %s\n", s.Name(), message)
				}
			}
			if version.Known && affected == 0 {
				fmt.Fprintln(out, "doctor: no sbx compatibility issue found")
			}

			findings := 0
			var readErrs []error
			for _, s := range sandboxes {
				lines, err := secretEnvFindings(s)
				if err != nil {
					readErrs = append(readErrs, fmt.Errorf("doctor: %s: %w", s.Slug, err))
					fmt.Fprintf(cmd.ErrOrStderr(), "doctor: %s: %v\n", s.Slug, err)
					continue
				}
				for _, line := range lines {
					findings++
					fmt.Fprintln(out, line)
				}
			}
			if findings == 0 {
				fmt.Fprintf(out, "doctor: %d sandbox spec(s) scanned, no likely secrets found\n", len(sandboxes))
				return errors.Join(append([]error{restartErr}, readErrs...)...)
			}
			fmt.Fprintf(out, "doctor: %d environment value(s) look like secrets; rotate them, store them with `sbx secret set` (or from the Secrets page), then keep only the bare KEY form in spec.yaml\n", findings)
			return errors.Join(append([]error{restartErr, fmt.Errorf("doctor: %d environment value(s) look like secrets", findings)}, readErrs...)...)
		},
	}
}

// secretEnvFindings lists the secret-looking environment entries of one
// sandbox. It scans sbxenv.yaml (the primary spec) and spec.yaml when present,
// reporting the variable name, file and line only.
func secretEnvFindings(s *fleet.Sandbox) ([]string, error) {
	env := s.Spec.Env()
	type source struct {
		name string
		data []byte
	}
	var sources []source
	for _, name := range []string{"sbxenv.yaml", "spec.yaml"} {
		path := filepath.Join(s.Dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		sources = append(sources, source{name: name, data: data})
	}
	if len(sources) == 0 || len(env) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out []string
	for _, key := range keys {
		reason := app.SecretReason(env[key])
		if reason == "" {
			continue
		}
		where := sources[0].name
		for _, src := range sources {
			if line := keyLine(string(src.data), key); line > 0 {
				where = fmt.Sprintf("%s:%d", src.name, line)
				break
			}
		}
		out = append(out, fmt.Sprintf("sandbox %s: %s: %s looks like a secret (%s)", s.Name(), where, key, reason))
	}
	return out, nil
}

// keyLine returns the 1-based line of the YAML mapping entry for key, or 0
// when the key is not found.
func keyLine(data, key string) int {
	pattern := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*:`)
	for i, line := range strings.Split(data, "\n") {
		if pattern.MatchString(line) {
			return i + 1
		}
	}
	return 0
}
