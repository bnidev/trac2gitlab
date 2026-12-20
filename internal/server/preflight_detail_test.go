package server

import (
	"strings"
	"testing"

	"github.com/bnidev/trac2gitlab/internal/preflight"
)

func TestTimestampCheckStatesTheResult(t *testing.T) {
	cases := []struct {
		name   string
		report preflight.Report
		state  string
		detail string
	}{
		{"admin", preflight.Report{Role: "Administrator", TimestampOK: true}, "pass", "Administrator"},
		{"owner", preflight.Report{Role: "Owner", TimestampOK: true}, "pass", "Owner"},
		{"maintainer", preflight.Report{Role: "Maintainer", Blocked: true}, "fail", "Owner or Administrator"},
		{"not checked", preflight.Report{}, "fail", "not checked"},
	}
	for _, tc := range cases {
		got := toResult(&tc.report).Checks[2]
		if got.State != tc.state || !strings.Contains(got.Detail, tc.detail) {
			t.Errorf("%s: %+v, want state %s and detail containing %q", tc.name, got, tc.state, tc.detail)
		}
	}
}
