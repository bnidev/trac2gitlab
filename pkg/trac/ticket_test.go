package trac

import (
	"testing"
	"time"
)

func TestParseTicketHistoryKeepsStatusChanges(t *testing.T) {
	closedAt := time.Date(2020, 3, 1, 10, 0, 0, 0, time.UTC)
	resp := []any{
		[]any{time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), "alice", "comment", "1", "first", int64(1)},
		[]any{closedAt, "bob", "status", "new", "closed", int64(1)},
		[]any{closedAt, "bob", "resolution", "", "fixed", int64(1)},
		[]any{time.Date(2020, 4, 1, 0, 0, 0, 0, time.UTC), "carol", "description", "old", "new", int64(1)},
	}
	history, err := (&Client{}).parseTicketHistory(1, resp)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Comments) != 1 || len(history.Descriptions) != 1 {
		t.Fatalf("comments %d, descriptions %d", len(history.Comments), len(history.Descriptions))
	}
	if len(history.StatusChanges) != 1 {
		t.Fatalf("status changes = %+v", history.StatusChanges)
	}
	change := history.StatusChanges[0]
	if !change.Time.Equal(closedAt) || change.Author != "bob" || *change.OldValue != "new" || *change.NewValue != "closed" {
		t.Fatalf("status change = %+v", change)
	}
}
