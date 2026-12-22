package server

import (
	"testing"

	"github.com/bnidev/trac2gitlab/internal/config"
)

// Preflight warns about the emails that assigning owners causes, so a verdict
// made while it was off must not count once it is on.
func TestPreflightSettingsIncludeAssignOwners(t *testing.T) {
	off, on := config.DefaultConfig(), config.DefaultConfig()
	on.ImportOptions.AssignOwners = true
	if preflightSettings(&off) == preflightSettings(&on) {
		t.Fatal("turning assign_owners on keeps the old preflight verdict")
	}
}
