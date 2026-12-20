package cli

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/bnidev/trac2gitlab/internal/app"
	"github.com/bnidev/trac2gitlab/internal/discover"
	"github.com/spf13/cobra"
)

func discoverCmd(ctx *app.AppContext) *cobra.Command {
	var writeUsers string
	var matchGitLab bool
	cmd := &cobra.Command{
		Use:   "discover",
		Short: "Summarise an exported project and propose authors",
		RunE: func(cmd *cobra.Command, args []string) error {
			result, err := discover.Run(ctx.Config)
			if err != nil {
				return err
			}
			if matchGitLab {
				if err := discover.MatchGitLab(ctx.Config, result); err != nil {
					return fmt.Errorf("--match-gitlab: %w", err)
				}
			}
			data, err := json.MarshalIndent(result, "", "  ")
			if err != nil {
				return err
			}
			fmt.Println(string(data))

			if writeUsers != "" {
				path := writeUsers
				if !filepath.IsAbs(path) {
					path = filepath.Join(ctx.Config.ProjectDir, path)
				}
				added, err := discover.WriteUsers(path, result)
				if err != nil {
					return err
				}
				fmt.Printf("added %d authors to %s\n", len(added), path)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&matchGitLab, "match-gitlab", false, "propose GitLab users for authors whose email exactly matches a GitLab account (needs an administrator token)")
	cmd.Flags().StringVar(&writeUsers, "write-users", "", "write a users.yaml skeleton, or add new authors to an existing one (relative to the project dir)")
	return cmd
}
