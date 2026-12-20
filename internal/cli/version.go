package cli

import (
	"fmt"

	"github.com/bnidev/trac2gitlab/internal/app"

	"github.com/spf13/cobra"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Show the version of trac2gitlab",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("trac2gitlab", app.Version())
	},
}
