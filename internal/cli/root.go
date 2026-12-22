package cli

import (
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/bnidev/trac2gitlab/internal/app"
	"github.com/bnidev/trac2gitlab/internal/config"
	"github.com/spf13/cobra"
)

var rootCmd = &cobra.Command{
	Use:   "trac2gitlab",
	Short: "CLI to export Trac data and migrate it to GitLab",
	Long:  "trac2gitlab helps you extract tickets, attachments, wiki pages, and history from Trac and import them into a GitLab instance.",
}

// Execute runs the root command and handles any errors
func Execute(ctx *app.AppContext) {
	projectDir := "."
	rootCmd.PersistentFlags().StringVar(&projectDir, "project-dir", ".", "migration project directory")
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		// Flags and arguments are valid by now: a later error is about the
		// migration, not the command line, so the help text would only bury it.
		cmd.SilenceUsage = true
		ctx.ProjectDir = projectDir
		switch cmd.Name() {
		case "init", "status", "version", "serve", "wizard":
			return nil
		}
		cfg, err := config.LoadProject(projectDir)
		if err != nil {
			return err
		}
		cfg.OnLimitWait = func(text string, _ time.Duration) { slog.Warn(text) }
		ctx.Config = &cfg
		return nil
	}

	SetupCommands(ctx)

	// Cobra would print the error too; print it once, here.
	rootCmd.SilenceErrors = true
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// SetupCommands wires the available commands.
func SetupCommands(ctx *app.AppContext) {
	rootCmd.AddCommand(exportCmd(ctx))
	rootCmd.AddCommand(initCmd(ctx))
	rootCmd.AddCommand(discoverCmd(ctx))
	rootCmd.AddCommand(migrateCmd(ctx))
	rootCmd.AddCommand(patchCmd(ctx))
	rootCmd.AddCommand(preflightCmd(ctx))
	rootCmd.AddCommand(serveCmd(ctx))
	rootCmd.AddCommand(statusCmd(ctx))
	rootCmd.AddCommand(usersCmd(ctx))
	rootCmd.AddCommand(validateCmd(ctx))
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(wizardCmd(ctx))
}
