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
	ReasonDuplicateName  = "duplicate name"
	ReasonInvalidName    = "invalid name"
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
		run := rosterImport{tx: tx, sessionID: session.Id, participants: collection, handles: handlesIn(tx, session.Id), result: &result}
		for _, entry := range entries {
			if entry.track != "" && !slices.Contains(tracks, entry.track) {
				run.reject(entry, unknownTrackReason(entry.track, tracks))
				continue
			}
			if err := run.apply(entry); err != nil {
				return err
			}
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

type rosterImport struct {
	tx           core.App
	sessionID    string
	participants *core.Collection
	handles      handlePool
	result       *ImportResult
}

func (r rosterImport) reject(entry rosterEntry, reason string) {
	r.result.Rejected = append(r.result.Rejected, Rejected{Line: entry.line, Reason: reason})
}

func (r rosterImport) apply(entry rosterEntry) error {
	if entry.email == "" {
		return r.applyName(entry)
	}
	return r.applyEmail(entry)
}

func (r rosterImport) applyEmail(entry rosterEntry) error {
	existing, err := r.tx.FindFirstRecordByFilter("participants", "session = {:s} && email = {:e}", dbx.Params{"s": r.sessionID, "e": entry.email})
	if err != nil {
		return r.add(entry, cmp.Or(entry.displayName, r.handles.next()))
	}
	if existing.GetBool("deleted") {
		r.reject(entry, ReasonDeletedRow)
		return nil
	}
	name := cmp.Or(entry.displayName, existing.GetString("display_name"))
	if api.NameInUse(r.tx, r.sessionID, name, existing.Id) {
		r.reject(entry, ReasonDuplicateName)
		return nil
	}
	existing.Set("display_name", name)
	existing.Set("name_key", api.NameKey(name))
	return r.update(existing, entry)
}

func (r rosterImport) applyName(entry rosterEntry) error {
	existing, err := api.ParticipantByName(r.tx, r.sessionID, entry.displayName)
	switch {
	case err != nil:
		return r.add(entry, entry.displayName)
	case existing.GetBool("deleted"):
		r.reject(entry, ReasonDeletedRow)
		return nil
	}
	return r.update(existing, entry)
}

func (r rosterImport) add(entry rosterEntry, name string) error {
	if api.NameInUse(r.tx, r.sessionID, name, "") {
		r.reject(entry, ReasonDuplicateName)
		return nil
	}
	row := core.NewRecord(r.participants)
	row.Set("session", r.sessionID)
	row.Set("email", entry.email)
	row.Set("display_name", name)
	row.Set("name_key", api.NameKey(name))
	row.Set("track", entry.track)
	if err := r.tx.Save(row); err != nil {
		return err
	}
	r.result.Added++
	return nil
}

func (r rosterImport) update(existing *core.Record, entry rosterEntry) error {
	if entry.track != "" {
		existing.Set("track", entry.track)
	}
	if err := r.tx.Save(existing); err != nil {
		return err
	}
	r.result.Updated++
	return nil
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

type rosterParser struct {
	namesOnly bool
	emails    map[string]bool
	names     map[string]bool
	entries   []rosterEntry
	result    ImportResult
}

func ParseRoster(text string) ([]rosterEntry, ImportResult) {
	parser := rosterParser{emails: map[string]bool{}, names: map[string]bool{}, result: ImportResult{Rejected: []Rejected{}}}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			parser.parseLine(i+1, line)
		}
	}
	return parser.entries, parser.result
}

func (p *rosterParser) parseLine(number int, line string) {
	reader := csv.NewReader(strings.NewReader(line))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true
	fields, err := reader.Read()
	if err != nil {
		p.reject(number, ReasonBadCSV)
		return
	}
	if number == 1 && p.readHeader(fields[0]) {
		return
	}
	if p.namesOnly {
		fields = append([]string{""}, fields...)
	}
	entry, reason := rosterEntryOf(number, fields)
	if reason == "" {
		reason = p.duplicateReason(entry)
	}
	if reason != "" {
		p.reject(number, reason)
		return
	}
	p.entries = append(p.entries, entry)
}

func (p *rosterParser) readHeader(first string) bool {
	switch strings.ToLower(strings.TrimSpace(first)) {
	case "email":
		return true
	case "name", "display_name":
		p.namesOnly = true
		return true
	}
	return false
}

func (p *rosterParser) reject(line int, reason string) {
	p.result.Rejected = append(p.result.Rejected, Rejected{Line: line, Reason: reason})
}

func (p *rosterParser) duplicateReason(entry rosterEntry) string {
	nameKey := api.NameKey(entry.displayName)
	switch {
	case entry.email != "" && p.emails[entry.email]:
		return ReasonDuplicateEmail
	case nameKey != "" && p.names[nameKey]:
		return ReasonDuplicateName
	}
	p.emails[entry.email] = entry.email != ""
	p.names[nameKey] = nameKey != ""
	return ""
}

func rosterEntryOf(line int, fields []string) (rosterEntry, string) {
	entry := rosterEntry{line: line, email: api.NormalizeEmail(fields[0])}
	if len(fields) > 1 && strings.TrimSpace(fields[1]) != "" {
		entry.displayName = truncate(strings.TrimSpace(fields[1]), maxActorNameLength)
	}
	if len(fields) > 2 {
		entry.track = strings.TrimSpace(fields[2])
	}
	if entry.email == "" {
		return namedEntry(entry)
	}
	if !strings.Contains(entry.email, "@") || strings.ContainsAny(entry.email, " \t") {
		return entry, ReasonMissingEmail
	}
	return entry, ""
}

func namedEntry(entry rosterEntry) (rosterEntry, string) {
	if entry.displayName == "" {
		return entry, ReasonMissingEmail
	}
	name, err := api.CleanName(entry.displayName)
	if err != nil {
		return entry, ReasonInvalidName + ": " + err.Error()
	}
	entry.displayName = name
	return entry, ""
}
