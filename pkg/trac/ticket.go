package trac

import (
	"fmt"
	"strings"
	"time"

	"github.com/bnidev/trac2gitlab/internal/utils"
)

// Ticket represents a single Trac ticket
type Ticket struct {
	ID          int64
	TimeCreated time.Time
	TimeChanged time.Time
	Attributes  map[string]any
	Attachments []Attachment
	History     []ChangeLogEntry
	Comments    []ChangeLogEntry
	// StatusChanges holds the changes of the status field, so the importer can
	// find when a ticket was closed. Older exports do not have it.
	StatusChanges []ChangeLogEntry
}

// GetAllTicketIDs queries Trac for all matching ticket IDs
func (c *Client) GetAllTicketIDs(query string) ([]int, error) {
	var result []int
	err := c.rpc.Call("ticket.query", []any{query}, &result)
	if err != nil {
		return nil, fmt.Errorf("failed to query tickets: %w", err)
	}
	return result, nil
}

// GetTicket fetches full ticket data by ID
func (c *Client) GetTicket(id int) (*Ticket, error) {
	var resp []any
	err := c.rpc.Call("ticket.get", []any{id}, &resp)
	if err != nil {
		return nil, fmt.Errorf("ticket.get call failed: %w", err)
	}

	ticketID, ok := resp[0].(int64)
	if !ok {
		return nil, fmt.Errorf("unexpected ticket ID type: %T", resp[0])
	}

	timeCreated, err := utils.ParseRequiredTracTime(resp[1])
	if err != nil {
		return nil, fmt.Errorf("failed to parse required created time: %w", err)
	}

	timeChanged, err := utils.ParseRequiredTracTime(resp[2])
	if err != nil {
		return nil, fmt.Errorf("failed to parse required changed time: %w", err)
	}

	attributes, ok := resp[3].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("unexpected attributes type: %T", resp[3])
	}

	if desc, ok := attributes["description"].(string); ok {
		attributes["description"] = c.toMarkdown(desc, ConversionWarning{Ticket: int64(id), Field: FieldDescription}, true)
	}

	attachments, err := ListAttachments(c, ResourceTicket, id)
	if err != nil {
		return nil, fmt.Errorf("failed to get attachments for ticket %d: %w", id, err)
	}

	history, err := c.GetTicketHistory(id)
	if err != nil {
		return nil, fmt.Errorf("failed to get ticket history for %d: %w", id, err)
	}

	return &Ticket{
		ID:            ticketID,
		TimeCreated:   timeCreated,
		TimeChanged:   timeChanged,
		Attributes:    attributes,
		Attachments:   attachments,
		History:       history.Descriptions,
		Comments:      history.Comments,
		StatusChanges: history.StatusChanges,
	}, nil
}

// ChangeLogEntry represents a single entry in the ticket change log
type ChangeLogEntry struct {
	Time      time.Time
	Author    string
	Field     string
	OldValue  *string
	NewValue  *string
	Permanent int64
}

// TicketHistory is the part of a ticket's change log that the export keeps.
type TicketHistory struct {
	Descriptions  []ChangeLogEntry
	Comments      []ChangeLogEntry
	StatusChanges []ChangeLogEntry
}

// GetTicketHistory retrieves the change log for a specific ticket ID, keeping
// the description, comment and status entries.
func (c *Client) GetTicketHistory(id int) (TicketHistory, error) {
	var resp []any
	err := c.rpc.Call("ticket.changeLog", []any{id}, &resp)
	if err != nil {
		return TicketHistory{}, fmt.Errorf("ticket.changeLog call failed: %w", err)
	}
	return c.parseTicketHistory(id, resp)
}

func (c *Client) parseTicketHistory(id int, resp []any) (TicketHistory, error) {
	var history TicketHistory
	for i, item := range resp {
		fields, ok := item.([]any)
		if !ok || len(fields) != 6 {
			return TicketHistory{}, fmt.Errorf("unexpected changelog format at index %d", i)
		}

		field := fmt.Sprintf("%v", fields[2])
		var list *[]ChangeLogEntry
		switch field {
		case "description":
			list = &history.Descriptions
		case "comment":
			list = &history.Comments
		case "status":
			list = &history.StatusChanges
		default:
			continue
		}

		// Only the text of a comment is imported (the current description
		// comes from ticket.get), so only its warnings are reported.
		where := ConversionWarning{Ticket: int64(id), Field: field}
		if field == FieldComment && fields[3] != nil {
			where.Comment = CommentNumber(fmt.Sprintf("%v", fields[3]))
		}
		// Status values are names such as "closed", not wiki text.
		value := func(v any, report bool) *string {
			if v == nil {
				return nil
			}
			val := fmt.Sprintf("%v", v)
			if field != "status" {
				val = c.toMarkdown(val, where, report)
			}
			return &val
		}

		time, _ := utils.ParseRequiredTracTime(fields[0])
		*list = append(*list, ChangeLogEntry{
			Time:      time,
			Author:    fmt.Sprintf("%v", fields[1]),
			Field:     field,
			OldValue:  value(fields[3], false),
			NewValue:  value(fields[4], field == FieldComment),
			Permanent: fields[5].(int64),
		})
	}
	return history, nil
}

type TicketField struct {
	Label      string   `json:"label"`
	Name       string   `json:"name"`
	InputType  string   `json:"type"`
	Format     string   `json:"format,omitempty"`
	Options    []string `json:"options,omitempty"`
	TicketType any      `json:"value,omitempty"`
	Optional   bool     `json:"optional,omitempty"`
	Order      int      `json:"order,omitempty"`
	Custom     bool     `json:"custom,omitempty"`
}

func (c *Client) GetTicketFields() ([]TicketField, error) {
	var rawFields []map[string]any
	if err := c.rpc.Call("ticket.getTicketFields", nil, &rawFields); err != nil {
		return nil, fmt.Errorf("failed to get ticket fields: %w", err)
	}

	fields := make([]TicketField, 0, len(rawFields))
	for _, raw := range rawFields {
		field := TicketField{
			Label:      utils.GetString(raw["label"]),
			Name:       utils.GetString(raw["name"]),
			InputType:  utils.GetString(raw["type"]),
			Format:     utils.GetString(raw["format"]),
			Options:    utils.GetStringSlice(raw["options"]),
			TicketType: raw["value"],
			Optional:   utils.GetBool(raw["optional"]),
			Order:      utils.GetInt(raw["order"]),
			Custom:     utils.GetBool(raw["custom"]),
		}
		fields = append(fields, field)
	}

	return fields, nil
}

// CommentNumber returns the number of a Trac comment from the OldValue of its
// changelog entry: "3", or "2.3" for comment 3 replying to comment 2.
func CommentNumber(oldValue string) string {
	if i := strings.LastIndex(oldValue, "."); i >= 0 {
		return oldValue[i+1:]
	}
	return oldValue
}
