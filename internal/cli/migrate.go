package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

func migrateCmd(opts *Options) *cobra.Command {
	return &cobra.Command{
		Use:   "migrate",
		Short: "Migrate legacy spec.yaml sandboxes to sbxenv.yaml",
		Long: "Migrate iterates over every configured sandbox, writes sbxenv.yaml and\n" +
			"sandwarden.yaml, and removes any legacy spec.yaml.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			core, closeApp, err := openApp(cmd.Context(), opts)
			if err != nil {
				return err
			}
			defer closeApp()
			out := cmd.OutOrStdout()
			migrated := 0
			already := 0
			for _, s := range core.Fleet.Sandboxes() {
				changed, err := core.Fleet.MigrateSandbox(s.Slug)
				if err != nil {
					return fmt.Errorf("migrate %s: %w", s.Slug, err)
				}
				if changed {
					migrated++
					fmt.Fprintf(out, "migrated %s\n", s.Slug)
				} else {
					already++
				}
			}
			fmt.Fprintf(out, "done: %d migrated, %d already migrated\n", migrated, already)
			return nil
		},
	}
}
