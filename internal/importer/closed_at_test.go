package importer

import (
	"testing"
	"time"

	"github.com/bnidev/trac2gitlab/pkg/trac"
)

func TestClosedAt(t *testing.T) {
	str := func(s string) *string { return &s }
	day := func(d int) time.Time { return time.Date(2020, 1, d, 0, 0, 0, 0, time.UTC) }
	status := func(d int, from, to string) trac.ChangeLogEntry {
		return trac.ChangeLogEntry{Time: day(d), Field: "status", OldValue: str(from), NewValue: str(to)}
	}
	tests := []struct {
		name    string
		changes []trac.ChangeLogEntry
		want    time.Time
	}{
		{"older export without status changes", nil, day(20)},
		{"never set to closed", []trac.ChangeLogEntry{status(3, "new", "assigned")}, day(20)},
		{"closed, then commented", []trac.ChangeLogEntry{status(5, "new", "closed")}, day(5)},
		{"closed, reopened and closed again", []trac.ChangeLogEntry{
			status(5, "new", "closed"), status(7, "closed", "reopened"), status(9, "reopened", "closed"),
		}, day(9)},
		{"entry without a time is ignored", []trac.ChangeLogEntry{{Field: "status", NewValue: str("closed")}}, day(20)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := IssueRaw{TimeChanged: day(20).Format(time.RFC3339), StatusChanges: tt.changes}
			got, err := raw.ClosedAt()
			if err != nil || !got.Equal(tt.want) {
				t.Fatalf("ClosedAt = %v, %v; want %v", got, err, tt.want)
			}
		})
	}
}
