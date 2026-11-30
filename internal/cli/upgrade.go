package cli

import (
	"fmt"

	"github.com/JLugagne/sandwarden/internal/update"
	"github.com/spf13/cobra"
)

// upgradeCmd replaces the running binary (or the macOS .app bundle) with a
// published release, verifying its checksum first.
func upgradeCmd(opts *Options) *cobra.Command {
	var force, check bool
	cmd := &cobra.Command{
		Use:   "upgrade [latest|unstable|vX.Y.Z]",
		Short: "Upgrade the installed sandwarden to a newer release",
		Long: `Download a published release, verify its checksum and replace the
running binary in place. On macOS the sandwarden.app bundle is replaced.

The channel defaults to latest (the newest stable release, falling back to the
unstable pre-release before the first stable release exists). Pass unstable or
a version tag such as v0.1.0 to pin a specific release.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			channel := ""
			if len(args) == 1 {
				channel = args[0]
			}
			result, err := update.Install(cmd.Context(), update.InstallOptions{
				Channel:   channel,
				Current:   opts.Version,
				Force:     force,
				CheckOnly: check,
				Log:       cmd.ErrOrStderr(),
			})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			switch {
			case check && result.To != result.From:
				fmt.Fprintf(out, "sandwarden %s is available (current %s); run 'sandwarden upgrade' to install it\n", result.To, displayVersion(result.From))
			case result.Updated:
				fmt.Fprintf(out, "sandwarden upgraded from %s to %s\n", displayVersion(result.From), result.To)
				fmt.Fprintln(out, "Restart the desktop app to use the new version.")
			default:
				fmt.Fprintf(out, "sandwarden is up to date (%s)\n", displayVersion(result.From))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&force, "force", false, "reinstall even when the resolved version is already running")
	cmd.Flags().BoolVar(&check, "check", false, "resolve and report the target version without downloading")
	return cmd
}

// displayVersion keeps the user-facing version readable for development and
// pre-release builds.
func displayVersion(version string) string {
	if version == "" {
		return "unknown"
	}
	return version
}
