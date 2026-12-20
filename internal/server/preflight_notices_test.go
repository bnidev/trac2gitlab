package server

import (
	"testing"

	"github.com/bnidev/trac2gitlab/internal/preflight"
)

func TestNoticesAreShownAsRows(t *testing.T) {
	checks := toResult(&preflight.Report{Notices: []preflight.Notice{{Name: "Ticket titles", Detail: "too long: #11"}}}).Checks
	last := checks[len(checks)-1]
	if last.Name != "Ticket titles" || last.Detail != "too long: #11" || last.State != "warn" {
		t.Fatalf("%+v", last)
	}
}
