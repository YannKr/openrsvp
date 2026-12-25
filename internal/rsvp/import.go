package rsvp

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/security"
)

// Maximum number of rows allowed in a CSV import.
const maxImportRows = 500

// columnAliases maps canonical column names to their accepted aliases.
var columnAliases = map[string][]string{
	"name":          {"name", "full name", "full_name", "guest name", "guest_name", "attendee"},
	"email":         {"email", "email address", "email_address", "e-mail", "mail"},
	"phone":         {"phone", "phone number", "phone_number", "telephone", "mobile", "cell"},
	"dietary_notes": {"dietary notes", "dietary_notes", "dietary", "diet", "food", "allergies", "restrictions"},
	"plus_ones":     {"plus ones", "plus_ones", "plusones", "guests", "additional guests", "extra"},
}

// CSVImportRow represents a single row from a CSV import file.
type CSVImportRow struct {
	Name         string `json:"name"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	DietaryNotes string `json:"dietaryNotes"`
	PlusOnes     int    `json:"plusOnes"`
	Error        string `json:"error,omitempty"`
	Duplicate    bool   `json:"duplicate,omitempty"`
}

// CSVPreviewResponse contains the parsed and validated CSV data for review
// before import.
type CSVPreviewResponse struct {
	Rows       []CSVImportRow `json:"rows"`
	TotalRows  int            `json:"totalRows"`
	ValidRows  int            `json:"validRows"`
	ErrorRows  int            `json:"errorRows"`
	Duplicates int            `json:"duplicates"`
}

// CSVImportRequest contains the rows to import and whether to send invitations.
type CSVImportRequest struct {
	Rows            []CSVImportRow `json:"rows"`
	SendInvitations bool           `json:"sendInvitations"`
	// Source is "manual" for guests typed in by hand. Anything else means CSV.
	Source string `json:"source,omitempty"`
}

// Values of Attendee.ImportSource.
const (
	importSourceCSV    = "csv"
	importSourceManual = "manual"
)

// Outcomes of one row of an import.
const (
	ImportRowAdded     = "added"
	ImportRowDuplicate = "duplicate"
	ImportRowRefused   = "refused"
	ImportRowFailed    = "failed"
)

// ImportRowResult says what happened to one row of an import, and why when the
// guest was not added.
type ImportRowResult struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
	Status  string `json:"status"`
	Reason  string `json:"reason,omitempty"`
	Invited bool   `json:"invited"`
}

// CSVImportResult contains the outcome of a CSV import operation.
type CSVImportResult struct {
	Imported   int `json:"imported"`
	Skipped    int `json:"skipped"`
	Failed     int `json:"failed"`
	Duplicates int `json:"duplicates"`
	Invited    int `json:"invited"`
	// Rows has the outcome of each requested row, in the same order.
	Rows []ImportRowResult `json:"rows"`
}

// SetOnImportInvite registers the function that prepares invitation emails for
// CSV-imported attendees.
func (s *Service) SetOnImportInvite(fn PrepareEmailFunc) {
	s.onImportInvite = fn
}

// ParseCSVPreview parses a CSV file and returns a preview of the rows that
// would be imported. It validates the format, checks for duplicates against
// existing attendees, and returns validation errors per row.
func (s *Service) ParseCSVPreview(ctx context.Context, eventID, organizerID string, file io.Reader) (*CSVPreviewResponse, error) {
	// Verify organizer owns event.
	ev, err := s.eventService.GetByID(ctx, eventID)
	if err != nil {
		return nil, fmt.Errorf("event not found")
	}
	canManage, err := s.eventService.CanManageEvent(ctx, eventID, organizerID)
	if err != nil {
		return nil, fmt.Errorf("check event ownership: %w", err)
	}
	if !canManage {
		return nil, fmt.Errorf("event not found")
	}
	if ev.Status != "published" {
		return nil, validationErrorf("event must be published to import guests")
	}

	// Read all bytes to strip BOM before passing to CSV reader.
	raw, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read CSV file: %w", err)
	}

	// Strip UTF-8 BOM if present.
	if len(raw) >= 3 && raw[0] == 0xEF && raw[1] == 0xBB && raw[2] == 0xBF {
		raw = raw[3:]
	}

	reader := csv.NewReader(strings.NewReader(string(raw)))
	reader.TrimLeadingSpace = true
	reader.FieldsPerRecord = -1 // Allow variable number of fields.

	// Parse header row.
	header, err := reader.Read()
	if err != nil {
		return nil, validationErrorf("CSV file is empty or has no header row")
	}

	colMap := mapColumns(header)

	// Name column is required.
	if _, ok := colMap["name"]; !ok {
		return nil, validationErrorf("CSV must contain a 'Name' column")
	}

	// Read all data rows.
	records, err := reader.ReadAll()
	if err != nil {
		return nil, validationErrorf("parse CSV: %v", err)
	}

	if len(records) > maxImportRows {
		return nil, validationErrorf("CSV exceeds maximum of %d rows", maxImportRows)
	}

	known, err := s.knownContacts(ctx, eventID)
	if err != nil {
		return nil, err
	}

	resp := &CSVPreviewResponse{
		Rows: make([]CSVImportRow, 0, len(records)),
	}

	for _, record := range records {
		row := parseCSVRow(record, colMap)
		resp.TotalRows++

		// A row can already have a parse error (e.g., invalid plus_ones).
		if row.Error == "" {
			row.Error = row.normalize(false)
		}
		switch {
		case row.Error != "":
			resp.ErrorRows++
		case known.match(row) != "":
			row.Duplicate = true
			resp.Duplicates++
		default:
			resp.ValidRows++
			known.add(row)
		}

		resp.Rows = append(resp.Rows, row)
	}

	return resp, nil
}

// ExecuteCSVImport creates attendee records for each valid, non-duplicate row
// in the import request. The rows come from a CSV preview or, with the source
// "manual", from the organizer who typed them in.
func (s *Service) ExecuteCSVImport(ctx context.Context, eventID, organizerID string, req CSVImportRequest) (*CSVImportResult, error) {
	// Verify organizer owns event.
	ev, err := s.eventService.GetByID(ctx, eventID)
	if err != nil {
		return nil, fmt.Errorf("event not found")
	}
	canManage, err := s.eventService.CanManageEvent(ctx, eventID, organizerID)
	if err != nil {
		return nil, fmt.Errorf("check event ownership: %w", err)
	}
	if !canManage {
		return nil, fmt.Errorf("event not found")
	}
	if ev.Status != "published" {
		return nil, validationErrorf("event must be published to import guests")
	}

	known, err := s.knownContacts(ctx, eventID)
	if err != nil {
		return nil, err
	}

	manual := req.Source == importSourceManual
	importSrc := importSourceCSV
	if manual {
		importSrc = importSourceManual
	}

	result := &CSVImportResult{Rows: make([]ImportRowResult, 0, len(req.Rows))}

	// Each row stands on its own: one guest who cannot be stored does not keep
	// the others out, and the organizer is told the outcome of every row.
	for _, row := range req.Rows {
		// The rows come from the client, so the checks of the preview run again.
		if row.Error == "" {
			row.Error = row.normalize(manual)
		}

		outcome := ImportRowResult{Name: row.Name, Email: row.Email, Phone: row.Phone}
		if row.Error != "" {
			result.Skipped++
			outcome.Status, outcome.Reason = ImportRowRefused, row.Error
		} else if reason := known.match(row); reason != "" {
			result.Duplicates++
			outcome.Status, outcome.Reason = ImportRowDuplicate, reason
		} else if invited, err := s.importGuest(ctx, eventID, importSrc, row, req.SendInvitations); err != nil {
			s.logger.Error().Err(err).Str("event_id", eventID).Str("source", importSrc).Msg("import: failed to create attendee")
			result.Failed++
			outcome.Status, outcome.Reason = ImportRowFailed, "could not be saved, please try again"
		} else {
			result.Imported++
			outcome.Status, outcome.Invited = ImportRowAdded, invited
			if invited {
				result.Invited++
			}
			known.add(row)
		}
		result.Rows = append(result.Rows, outcome)
	}

	return result, nil
}

// importGuest stores one checked row as a pending attendee. It reports whether
// an invitation was queued with it.
func (s *Service) importGuest(ctx context.Context, eventID, source string, row CSVImportRow, invite bool) (bool, error) {
	rsvpToken, err := generateBase62Token(12)
	if err != nil {
		return false, fmt.Errorf("generate rsvp token: %w", err)
	}

	attendee := &Attendee{
		ID:            uuid.Must(uuid.NewV7()).String(),
		EventID:       eventID,
		Name:          row.Name,
		RSVPStatus:    "pending",
		RSVPToken:     rsvpToken,
		ContactMethod: "email",
		DietaryNotes:  row.DietaryNotes,
		PlusOnes:      row.PlusOnes,
		ImportSource:  &source,
	}
	if row.Email != "" {
		attendee.Email = &row.Email
	}
	if row.Phone != "" {
		attendee.Phone = &row.Phone
	}

	// The invitation is stored together with the guest. A guest who was
	// imported without one would be a duplicate next time and never get it.
	var invitation database.TxFunc
	if invite && row.Email != "" {
		invitation, err = s.prepareEmail(ctx, s.onImportInvite, eventID, attendee)
		if err != nil {
			return false, fmt.Errorf("prepare invitation: %w", err)
		}
	}

	if err := s.store.CreateWith(ctx, attendee, invitation); err != nil {
		return false, err
	}
	return invitation != nil, nil
}

// normalize cleans the row up in place and returns why it cannot be imported,
// or "" when it can. A guest typed in by hand needs an email or a phone number
// that works, because the organizer is there to correct it. A CSV file may hold
// guests with only a name, and phone numbers without a country code.
func (row *CSVImportRow) normalize(manual bool) string {
	row.Name = strings.Join(strings.Fields(stripControl(row.Name)), " ")
	row.Email = strings.TrimSpace(row.Email)
	row.Phone = strings.TrimSpace(stripControl(row.Phone))
	row.DietaryNotes = strings.TrimSpace(stripControl(row.DietaryNotes))
	// Every other way to store a phone number keeps it as bare E.164.
	// What is left as empty was only a placeholder such as "-".
	if phone := security.NormalizePhone(row.Phone); manual || phone == "" || security.ValidatePhone(phone) {
		row.Phone = phone
	}

	switch {
	case row.Name == "":
		return "name is required"
	case len(row.Name) > maxNameLen:
		return fmt.Sprintf("name must be %d characters or less", maxNameLen)
	case len(row.Email) > maxEmailLen:
		return fmt.Sprintf("email must be %d characters or less", maxEmailLen)
	case row.Email != "" && !security.ValidateEmail(row.Email):
		return "invalid email format"
	case len(row.Phone) > maxPhoneLen:
		return fmt.Sprintf("phone must be %d characters or less", maxPhoneLen)
	case manual && row.Phone != "" && !security.ValidatePhone(row.Phone):
		return "invalid phone format: include the country code (e.g. +14155552671)"
	case manual && row.Email == "" && row.Phone == "":
		return "an email or a phone number is required"
	case len(row.DietaryNotes) > maxDietaryNotesLen:
		return fmt.Sprintf("dietary notes must be %d characters or less", maxDietaryNotesLen)
	case row.PlusOnes < 0:
		return "plus ones must not be negative"
	case row.PlusOnes > maxPlusOnes:
		return fmt.Sprintf("plus ones must be %d or less", maxPlusOnes)
	}
	return ""
}

// stripControl removes control characters other than line breaks and tabs. They
// are never visible to the organizer, and PostgreSQL refuses to store a NUL.
func stripControl(v string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return -1
		}
		return r
	}, v)
}

// contacts maps the email addresses and phone numbers on a guest list to the
// guest's name. An event can hold each address and each number only once.
type contacts struct {
	emails, phones map[string]string
}

// knownContacts returns the contacts of everyone on the guest list.
func (s *Service) knownContacts(ctx context.Context, eventID string) (*contacts, error) {
	existing, err := s.store.FindByEventID(ctx, eventID)
	if err != nil {
		return nil, fmt.Errorf("fetch existing attendees: %w", err)
	}
	known := &contacts{emails: map[string]string{}, phones: map[string]string{}}
	for _, a := range existing {
		row := CSVImportRow{Name: a.Name}
		if a.Email != nil {
			row.Email = *a.Email
		}
		if a.Phone != nil {
			row.Phone = *a.Phone
		}
		known.add(row)
	}
	return known, nil
}

func (c *contacts) add(row CSVImportRow) {
	if row.Email != "" {
		c.emails[strings.ToLower(row.Email)] = row.Name
	}
	if row.Phone != "" {
		c.phones[security.NormalizePhone(row.Phone)] = row.Name
	}
}

// match returns why the row is a duplicate, or "" when it is not.
func (c *contacts) match(row CSVImportRow) string {
	if name, ok := c.emails[strings.ToLower(row.Email)]; ok && row.Email != "" {
		return fmt.Sprintf("%s is already on the guest list (%s)", row.Email, name)
	}
	if name, ok := c.phones[security.NormalizePhone(row.Phone)]; ok && row.Phone != "" {
		return fmt.Sprintf("%s is already on the guest list (%s)", row.Phone, name)
	}
	return ""
}

// mapColumns maps canonical column names to their index in the CSV header.
func mapColumns(header []string) map[string]int {
	colMap := make(map[string]int)
	for i, h := range header {
		normalized := strings.ToLower(strings.TrimSpace(h))
		for canonical, aliases := range columnAliases {
			for _, alias := range aliases {
				if normalized == alias {
					// First match wins; don't overwrite if already mapped.
					if _, exists := colMap[canonical]; !exists {
						colMap[canonical] = i
					}
				}
			}
		}
	}
	return colMap
}

// parseCSVRow extracts field values from a CSV record using the column mapping.
func parseCSVRow(record []string, colMap map[string]int) CSVImportRow {
	row := CSVImportRow{}

	if idx, ok := colMap["name"]; ok && idx < len(record) {
		row.Name = strings.TrimSpace(record[idx])
	}
	if idx, ok := colMap["email"]; ok && idx < len(record) {
		row.Email = strings.TrimSpace(record[idx])
	}
	if idx, ok := colMap["phone"]; ok && idx < len(record) {
		row.Phone = strings.TrimSpace(record[idx])
	}
	if idx, ok := colMap["dietary_notes"]; ok && idx < len(record) {
		row.DietaryNotes = strings.TrimSpace(record[idx])
	}
	if idx, ok := colMap["plus_ones"]; ok && idx < len(record) {
		val := strings.TrimSpace(record[idx])
		if val != "" {
			n, err := strconv.Atoi(val)
			if err != nil {
				row.Error = "invalid plus ones value: must be a number"
			} else {
				row.PlusOnes = n
			}
		}
	}

	return row
}

// DefangCSVCell neutralises CSV formula-injection payloads. Spreadsheet
// applications (Excel, Google Sheets, LibreOffice Calc) interpret cells
// beginning with =, +, -, @, tab, or carriage return as formulas — and will
// auto-execute them when the organizer opens the exported guest list,
// enabling DDE attacks, data exfiltration via HYPERLINK, and similar.
// Prepending a single quote tells the spreadsheet to treat the value as a
// literal string. Excel hides the leading quote on display.
//
// This is only applied at CSV export time. Storage retains the raw value
// so downstream consumers (SMS dispatch, API responses, UI rendering with
// HTML escaping) see the unmodified data.
func DefangCSVCell(v string) string {
	if v == "" {
		return v
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	}
	return v
}
