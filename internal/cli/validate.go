package cli

import (
	"fmt"

	"github.com/bnidev/trac2gitlab/internal/app"
	"github.com/bnidev/trac2gitlab/internal/validate"
	"github.com/bnidev/trac2gitlab/pkg/gitlab"
	"github.com/spf13/cobra"
)

func validateCmd(ctx *app.AppContext) *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Compare the Trac export with the GitLab target",
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := ctx.EnsureProjectID(); err != nil {
				return err
			}
			client, err := gitlab.NewGitLabClient(ctx.Config)
			if err != nil {
				return err
			}
			report, err := validate.Run(client, ctx.Config)
			if err != nil {
				return err
			}

			path, err := report.Save(ctx.Config.ProjectDir)
			if err != nil {
				return err
			}

			fmt.Printf("Validation: %s\n", report.Verdict())
			fmt.Printf("  issues:      %d found / %d expected\n", report.Issues.Found, report.Issues.Expected)
			fmt.Printf("  notes:       %d found / %d expected\n", report.Notes.Found, report.Notes.Expected)
			if report.LeftOut != "" {
				fmt.Printf("               %s\n", report.LeftOut)
			}
			fmt.Printf("  attachments: %d found / %d expected\n", report.Attachments.Found, report.Attachments.Expected)
			fmt.Printf("  wiki:        %d found / %d expected\n", report.Wiki.Found, report.Wiki.Expected)
			if report.Conversion != nil {
				fmt.Printf("  conversion:  %s\n", report.Conversion.Text)
			}
			if report.ExportProblem != "" {
				fmt.Printf("  export:      incomplete: %s\n", report.ExportProblem)
			}
			if report.IncludedAgain != "" {
				fmt.Printf("  export:      %s\n", report.IncludedAgain)
			}
			if report.Gone != "" {
				fmt.Printf("  gone:        %s\n", report.Gone)
			}
			fmt.Printf("  report:      %s\n", path)

			if report.Verdict() == "FAIL" {
				return fmt.Errorf("validation failed (%d errors)", len(report.Errors))
			}
			return nil
		},
	}
}
