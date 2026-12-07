package admin

import (
	"encoding/csv"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"

	"github.com/Barney241/agentmark/internal/api"
	"github.com/Barney241/agentmark/internal/registry/routes"
)

const (
	RosterPath           = "/api/am/admin/sessions/{id}/roster"
	ReasonMissingEmail   = "missing email"
	ReasonDeletedRow     = "row was deleted"
	ReasonDuplicateEmail = "duplicate email"
	ReasonBadCSV         = "unreadable csv line"
)

func init() {
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodGet, Path: RosterPath, Handle: listRoster})
	routes.Register(routes.Route{Audience: routes.Admin, Method: http.MethodPost, Path: RosterPath, Handle: importRoster})
}

type DeviceView struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	LastSeen *time.Time `json:"last_seen"`
	Revoked  bool       `json:"revoked"`
}

type RosterRow struct {
	ID          string       `json:"id"`
	Email       string       `json:"email"`
	DisplayName string       `json:"display_name"`
	Track       string       `json:"track"`
	Claimed     bool         `json:"claimed"`
	ClaimedAt   *time.Time   `json:"claimed_at"`
	Deleted     bool         `json:"deleted"`
	Devices     []DeviceView `json:"devices"`
	LastSeen    *time.Time   `json:"last_seen"`
}

func devicesOf(app core.App, participantID string) []DeviceView {
	records, err := app.FindRecordsByFilter("devices", "participant = {:p}", "created", 0, 0, dbx.Params{"p": participantID})
	views := []DeviceView{}
	if err != nil {
		return views
	}
	for _, record := range records {
		views = append(views, DeviceView{
			ID: record.Id, Name: record.GetString("name"), LastSeen: optionalTime(record, "last_seen"), Revoked: record.GetBool("revoked"),
		})
	}
	return views
}

func listRoster(e *core.RequestEvent) error {
	session, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	records, err := e.App.FindRecordsByFilter("participants", "session = {:s}", "display_name", 0, 0, dbx.Params{"s": session.Id})
	if err != nil {
		return e.InternalServerError("", err)
	}
	rows := make([]RosterRow, 0, len(records))
	for _, record := range records {
		row := RosterRow{
			ID: record.Id, Email: record.GetString("email"), DisplayName: record.GetString("display_name"),
			Track: record.GetString("track"), ClaimedAt: optionalTime(record, "claimed_at"), Deleted: record.GetBool("deleted"),
			Devices: devicesOf(e.App, record.Id),
		}
		row.Claimed = row.ClaimedAt != nil
		for _, device := range row.Devices {
			if device.LastSeen != nil && (row.LastSeen == nil || device.LastSeen.After(*row.LastSeen)) {
				row.LastSeen = device.LastSeen
			}
		}
		rows = append(rows, row)
	}
	return e.JSON(http.StatusOK, map[string]any{"participants": rows})
}

type Rejected struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type ImportResult struct {
	Added    int        `json:"added"`
	Updated  int        `json:"updated"`
	Rejected []Rejected `json:"rejected"`
}

type rosterEntry struct {
	line        int
	email       string
	displayName string
	track       string
}

func importRoster(e *core.RequestEvent) error {
	session, err := e.App.FindRecordById("sessions", e.Request.PathValue("id"))
	if err != nil {
		return notFound(e)
	}
	text, err := rosterText(e)
	if err != nil {
		return fail(e, http.StatusBadRequest, ErrInvalidPayload, err.Error())
	}
	entries, result := ParseRoster(text)
	collection, err := e.App.FindCollectionByNameOrId("participants")
	if err != nil {
		return e.InternalServerError("", err)
	}
	err = e.App.RunInTransaction(func(tx core.App) error {
		for _, entry := range entries {
			existing, err := tx.FindFirstRecordByFilter("participants", "session = {:s} && email = {:e}", dbx.Params{"s": session.Id, "e": entry.email})
			if err == nil {
				if existing.GetBool("deleted") {
					result.Rejected = append(result.Rejected, Rejected{Line: entry.line, Reason: ReasonDeletedRow})
					continue
				}
				existing.Set("display_name", entry.displayName)
				if entry.track != "" {
					existing.Set("track", entry.track)
				}
				if err := tx.Save(existing); err != nil {
					return err
				}
				result.Updated++
				continue
			}
			row := core.NewRecord(collection)
			row.Set("session", session.Id)
			row.Set("email", entry.email)
			row.Set("display_name", entry.displayName)
			row.Set("track", entry.track)
			if err := tx.Save(row); err != nil {
				return err
			}
			result.Added++
		}
		return nil
	})
	if err != nil {
		return e.InternalServerError("", err)
	}
	after := map[string]any{"added": result.Added, "updated": result.Updated, "rejected": len(result.Rejected)}
	if err := audit(e, "roster.import", "sessions/"+session.Id, nil, after, ""); err != nil {
		return e.InternalServerError("", err)
	}
	return e.JSON(http.StatusOK, result)
}

func rosterText(e *core.RequestEvent) (string, error) {
	body := http.MaxBytesReader(e.Response, e.Request.Body, maxAdminBody)
	if strings.HasPrefix(e.Request.Header.Get("Content-Type"), "text/csv") {
		raw, err := io.ReadAll(body)
		return string(raw), err
	}
	var in struct {
		Paste string `json:"paste"`
	}
	if err := decodeBody(body, &in); err != nil {
		return "", errors.New(`send text/csv or {"paste": "<csv>"}`)
	}
	return in.Paste, nil
}

func ParseRoster(text string) ([]rosterEntry, ImportResult) {
	result := ImportResult{Rejected: []Rejected{}}
	var entries []rosterEntry
	seen := map[string]bool{}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		number := i + 1
		if strings.TrimSpace(line) == "" {
			continue
		}
		reader := csv.NewReader(strings.NewReader(line))
		reader.FieldsPerRecord = -1
		reader.TrimLeadingSpace = true
		fields, err := reader.Read()
		if err != nil {
			result.Rejected = append(result.Rejected, Rejected{Line: number, Reason: ReasonBadCSV})
			continue
		}
		if number == 1 && strings.EqualFold(strings.TrimSpace(fields[0]), "email") {
			continue
		}
		email := api.NormalizeEmail(fields[0])
		if !strings.Contains(email, "@") || strings.ContainsAny(email, " \t") {
			result.Rejected = append(result.Rejected, Rejected{Line: number, Reason: ReasonMissingEmail})
			continue
		}
		if seen[email] {
			result.Rejected = append(result.Rejected, Rejected{Line: number, Reason: ReasonDuplicateEmail})
			continue
		}
		seen[email] = true
		entry := rosterEntry{line: number, email: email, displayName: strings.Split(email, "@")[0]}
		if len(fields) > 1 && strings.TrimSpace(fields[1]) != "" {
			entry.displayName = truncate(strings.TrimSpace(fields[1]), maxActorNameLength)
		}
		if len(fields) > 2 {
			entry.track = strings.TrimSpace(fields[2])
		}
		entries = append(entries, entry)
	}
	return entries, result
}
