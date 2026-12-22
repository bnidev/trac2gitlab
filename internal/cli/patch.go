package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/bnidev/trac2gitlab/internal/app"
	"github.com/bnidev/trac2gitlab/internal/importer"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/spf13/cobra"
)

func patchCmd(ctx *app.AppContext) *cobra.Command {
	var container string
	var omnibus, apply bool
	cmd := &cobra.Command{
		Use:   "patch",
		Short: "Emit a Rails-runner script that restores issue and note authors",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := ctx.EnsureProjectID(); err != nil {
				return err
			}
			client, err := gitlab.NewGitLabClient(ctx.Config)
			if err != nil {
				return err
			}
			rows, unresolved, err := importer.BuildAuthorPatch(ctx.Config, client)
			if err != nil {
				return err
			}

			// stdout is for the shell of the GitLab host only: no rows, no script.
			if reason := importer.EmptyPatchReason(rows, unresolved); reason != "" {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), reason+" No script was written.")
				warnUnresolvedPatch(cmd.ErrOrStderr(), unresolved)
				return nil
			}

			ruby := importer.RenderAuthorPatch(rows, ctx.Config.GitLab.ProjectID, apply)
			_, _ = fmt.Fprint(cmd.OutOrStdout(), importer.RenderShell(ruby, container, omnibus))

			// The script is complete for every mapped author, and the user
			// accepted the unresolved ones at preflight. This is a warning, not a
			// failure: the CLI only prints the script, a person runs it.
			warnUnresolvedPatch(cmd.ErrOrStderr(), unresolved)
			return nil
		},
	}
	cmd.Flags().StringVar(&container, "container", "gitlab", "GitLab Docker container name")
	cmd.Flags().BoolVar(&omnibus, "omnibus", false, "emit commands for a host install (no docker exec)")
	cmd.Flags().BoolVar(&apply, "apply", false, "set DRY_RUN = false in the emitted script")
	return cmd
}

// warnUnresolvedPatch lists the items the patch skips because their author has
// no GitLab user. They keep the "Originally by ..." footer.
func warnUnresolvedPatch(w io.Writer, unresolved []string) {
	if len(unresolved) == 0 {
		return
	}
	_, _ = fmt.Fprintf(w, "warning: %d unresolved author(s) skipped; they keep the \"Originally by ...\" footer: %s\n",
		len(unresolved), strings.Join(unresolved, ", "))
}
