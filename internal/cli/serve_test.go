package cli

import (
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/app"
)

// TestWizardStarts guards against the command calling itself forever. The port
// is taken, so a working command returns an error instead of serving, and must
// not have opened a browser.
func TestWizardStarts(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	_, port, _ := net.SplitHostPort(listener.Addr().String())

	real := openBrowser
	defer func() { openBrowser = real }()
	opened := false
	openBrowser = func(string) error { opened = true; return nil }

	cmd := wizardCmd(&app.AppContext{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetArgs([]string{"--port", port, "--projects-root", t.TempDir()})
	if err := cmd.Execute(); err == nil {
		t.Fatal("expected an error on a port in use")
	}
	if opened {
		t.Fatal("opened a browser although the port is in use")
	}
}

func TestServeHelpDescribesTheWizard(t *testing.T) {
	var out strings.Builder
	cmd := serveCmd(&app.AppContext{})
	cmd.SetOut(&out)
	cmd.SetArgs([]string{"--help"})
	if err := cmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if help := out.String(); !strings.Contains(help, "migration wizard") || strings.Contains(help, "read-only") {
		t.Errorf("serve --help does not describe the wizard:\n%s", help)
	}
}
