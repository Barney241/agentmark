package admin

import (
	"cmp"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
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
	ReasonUnknownTrack   = "unknown track"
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
	tracks := api.TrackKeys(session)
	err = e.App.RunInTransaction(func(tx core.App) error {
		handles := handlesIn(tx, session.Id)
		for _, entry := range entries {
			if entry.track != "" && !slices.Contains(tracks, entry.track) {
				result.Rejected = append(result.Rejected, Rejected{Line: entry.line, Reason: unknownTrackReason(entry.track, tracks)})
				continue
			}
			existing, err := tx.FindFirstRecordByFilter("participants", "session = {:s} && email = {:e}", dbx.Params{"s": session.Id, "e": entry.email})
			if err == nil {
				if existing.GetBool("deleted") {
					result.Rejected = append(result.Rejected, Rejected{Line: entry.line, Reason: ReasonDeletedRow})
					continue
				}
				if entry.displayName != "" {
					existing.Set("display_name", entry.displayName)
				}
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
			row.Set("display_name", cmp.Or(entry.displayName, handles.next()))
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

func unknownTrackReason(track string, tracks []string) string {
	if len(tracks) == 0 {
		return fmt.Sprintf("%s %q: this session has no tracks", ReasonUnknownTrack, track)
	}
	return fmt.Sprintf("%s %q: use one of %s", ReasonUnknownTrack, track, strings.Join(tracks, ", "))
}

type handlePool map[string]bool

func handlesIn(app core.App, sessionID string) handlePool {
	used := handlePool{}
	rows, _ := app.FindRecordsByFilter("participants", "session = {:s}", "", 0, 0, dbx.Params{"s": sessionID})
	for _, row := range rows {
		used[row.GetString("display_name")] = true
	}
	return used
}

func (used handlePool) next() string {
	for {
		handle := api.NewParticipantHandle()
		if !used[handle] {
			used[handle] = true
			return handle
		}
	}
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
		entry := rosterEntry{line: number, email: email}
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
