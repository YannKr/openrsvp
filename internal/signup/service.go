package signup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/errcode"
	"github.com/yannkr/openrsvp/internal/event"
	"github.com/yannkr/openrsvp/internal/notification/templates"
)

// ErrNotFound means that the event has no such list, item or guest.
var ErrNotFound = errors.New("not found")

// Conflict means that a request came too late: somebody took the last place, or
// changed the list. Its message is for people.
type Conflict string

func (c Conflict) Error() string { return string(c) }

const (
	errChanged   Conflict = "Somebody else changed this list in the meantime. Close it and open it again to see the changes."
	errNotComing Conflict = "Only guests who are coming can sign up."
	errListGone  Conflict = "Somebody else deleted a list in the meantime."
	errClosed    Conflict = "Sign-ups for this event are closed."
)

// Guest is the reader of a personal link.
type Guest struct {
	ID         string
	EventID    string
	ShowNames  bool // the host shows the guest list
	EventEnded bool // or was cancelled
}

// FindGuestFunc returns the guest with a personal link, or an error if there is
// none.
type FindGuestFunc func(ctx context.Context, rsvpToken string) (*Guest, error)

// Service keeps the sign-up lists of events.
type Service struct {
	db        database.DB
	findGuest FindGuestFunc
}

// NewService creates a new sign-up Service.
func NewService(db database.DB, findGuest FindGuestFunc) *Service {
	return &Service{db: db, findGuest: findGuest}
}

// change runs fn alone: nobody else changes the lists of this event, or who is
// coming, until it is done.
func (s *Service) change(ctx context.Context, eventID string, fn database.TxFunc) error {
	return database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		return database.LockEvent(ctx, s.db, tx, eventID)
	}, fn)
}

// Lists returns the lists of an event with everybody who signed up.
func (s *Service) Lists(ctx context.Context, eventID string) ([]*List, error) {
	lists := []*List{}
	byID := map[string]*List{}
	err := s.each(ctx, "SELECT id, title, version FROM signup_lists WHERE event_id = ? ORDER BY position, id", eventID, func(rows *sql.Rows) error {
		l := &List{Items: []*Item{}}
		if err := rows.Scan(&l.ID, &l.Title, &l.Version); err != nil {
			return err
		}
		lists, byID[l.ID] = append(lists, l), l
		return nil
	})
	// Most events have no lists, and cost no more than this query.
	if err != nil || len(lists) == 0 {
		return lists, err
	}

	items := map[string]*Item{}
	err = s.each(ctx, `SELECT id, list_id, name, note, starts_at, ends_at, needed FROM signup_items
		WHERE list_id IN (SELECT id FROM signup_lists WHERE event_id = ?) ORDER BY position, id`, eventID, func(rows *sql.Rows) error {
		i, listID := &Item{SignUps: []*By{}}, ""
		if err := rows.Scan(&i.ID, &listID, &i.Name, &i.Note, &i.StartsAt, &i.EndsAt, &i.Needed); err != nil {
			return err
		}
		i.Time = timeLabel(i.StartsAt, i.EndsAt)
		if l := byID[listID]; l != nil {
			l.Items, items[i.ID] = append(l.Items, i), i
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	err = s.each(ctx, `SELECT s.item_id, s.attendee_id, a.name, s.quantity, s.note FROM signups s
		JOIN attendees a ON a.id = s.attendee_id WHERE a.event_id = ? ORDER BY s.created_at, a.name, a.id`, eventID, func(rows *sql.Rows) error {
		by, itemID := &By{}, ""
		if err := rows.Scan(&itemID, &by.AttendeeID, &by.Name, &by.Quantity, &by.Note); err != nil {
			return err
		}
		if i := items[itemID]; i != nil {
			i.SignUps, i.Taken = append(i.SignUps, by), i.Taken+by.Quantity
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	markSameTimes(lists)
	return lists, nil
}

func (s *Service) each(ctx context.Context, query, eventID string, scan func(*sql.Rows) error) error {
	rows, err := s.db.QueryContext(ctx, query, eventID)
	if err != nil {
		return fmt.Errorf("read sign-up lists: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return fmt.Errorf("read sign-up lists: %w", err)
		}
	}
	return rows.Err()
}

// markSameTimes notes for each sign-up which others of the same guest overlap.
func markSameTimes(lists []*List) {
	type taken struct {
		item *Item
		by   *By
	}
	byGuest := map[string][]taken{}
	for _, l := range lists {
		for _, i := range l.Items {
			if i.StartsAt == "" {
				continue
			}
			for _, by := range i.SignUps {
				for _, other := range byGuest[by.AttendeeID] {
					if overlaps(i, other.item) {
						by.SameTimeAs = append(by.SameTimeAs, other.item.Name)
						other.by.SameTimeAs = append(other.by.SameTimeAs, i.Name)
					}
				}
				byGuest[by.AttendeeID] = append(byGuest[by.AttendeeID], taken{i, by})
			}
		}
	}
}

// ForGuest returns the lists of an event as one guest may see them.
func (s *Service) ForGuest(ctx context.Context, g *Guest) ([]*GuestList, error) {
	lists, err := s.Lists(ctx, g.EventID)
	if err != nil {
		return nil, err
	}
	out := []*GuestList{}
	for _, l := range lists {
		list := &GuestList{ID: l.ID, Title: l.Title, Items: []*GuestItem{}}
		for _, i := range l.Items {
			item := &GuestItem{ID: i.ID, Name: i.Name, Note: i.Note, Time: i.Time, Needed: i.Needed, Left: i.Needed - i.Taken}
			for _, by := range i.SignUps {
				if by.AttendeeID == g.ID {
					item.Mine = &Mine{Quantity: by.Quantity, Note: by.Note, SameTimeAs: by.SameTimeAs}
				} else if g.ShowNames {
					item.Others = append(item.Others, Other{Name: by.Name, Quantity: by.Quantity})
				}
			}
			list.Items = append(list.Items, item)
		}
		out = append(out, list)
	}
	return out, nil
}

// SignUpAsGuest is SignUp for the reader of a personal link, and returns the
// lists after it.
func (s *Service) SignUpAsGuest(ctx context.Context, rsvpToken, itemID string, req Request) ([]*GuestList, error) {
	g, err := s.findGuest(ctx, rsvpToken)
	if err != nil {
		return nil, err
	}
	if g.EventEnded {
		return nil, errClosed
	}
	err = s.SignUp(ctx, g.EventID, itemID, g.ID, req)
	var gone goneError
	if errors.As(err, &gone) {
		return nil, Conflict(fmt.Sprintf("You are no longer signed up for “%s”. The host may have taken you off. You can sign up again.", string(gone)))
	} else if err != nil {
		return nil, err
	}
	return s.ForGuest(ctx, g)
}

// WithdrawAsGuest is Withdraw for the reader of a personal link, and returns the
// lists after it.
func (s *Service) WithdrawAsGuest(ctx context.Context, rsvpToken, itemID string) ([]*GuestList, error) {
	g, err := s.findGuest(ctx, rsvpToken)
	if err != nil {
		return nil, err
	}
	if g.EventEnded {
		return nil, errClosed
	}
	err = s.change(ctx, g.EventID, func(ctx context.Context, tx database.Tx) error {
		if err := checkComing(ctx, tx, g.EventID, g.ID); err != nil {
			return err
		}
		return withdraw(ctx, tx, g.EventID, itemID, g.ID)
	})
	if err != nil {
		return nil, err
	}
	return s.ForGuest(ctx, g)
}

// Request is what a guest takes of an item.
type Request struct {
	Quantity int    `json:"quantity"`
	Note     string `json:"note"`
	// Change means that the sender saw a sign-up and changes it. If that is gone,
	// because somebody took the guest off, the request does not bring it back.
	Change bool `json:"change"`
}

// SignUp stores what a guest takes of an item, or changes it. There are never
// more sign-ups than places.
func (s *Service) SignUp(ctx context.Context, eventID, itemID, attendeeID string, req Request) error {
	quantity, note := req.Quantity, strings.TrimSpace(req.Note)
	if quantity < 1 || quantity > maxNeeded {
		return errcode.Validationf("Choose how many: 1 or more.")
	}
	if err := checkNote(note); err != nil {
		return err
	}
	return s.change(ctx, eventID, func(ctx context.Context, tx database.Tx) error {
		if err := checkComing(ctx, tx, eventID, attendeeID); err != nil {
			return err
		}
		var name string
		var needed, others, own int
		err := tx.QueryRowContext(ctx, "SELECT name, needed FROM signup_items WHERE id = ? AND list_id IN (SELECT id FROM signup_lists WHERE event_id = ?)", itemID, eventID).Scan(&name, &needed)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("find item: %w", err)
		}
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM signups WHERE item_id = ? AND attendee_id = ?", itemID, attendeeID).Scan(&own); err != nil {
			return fmt.Errorf("find sign-up: %w", err)
		}
		if req.Change && own == 0 {
			return goneError(name)
		}
		if err := tx.QueryRowContext(ctx, "SELECT COALESCE(SUM(quantity), 0) FROM signups WHERE item_id = ? AND attendee_id <> ?", itemID, attendeeID).Scan(&others); err != nil {
			return fmt.Errorf("count sign-ups: %w", err)
		}
		if left := needed - others; left < 1 {
			return Conflict(fmt.Sprintf("Sorry, all places for “%s” are taken.", name))
		} else if quantity > left {
			return Conflict(fmt.Sprintf("“%s” has room for at most %d.", name, left))
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := tx.ExecContext(ctx, `INSERT INTO signups (item_id, attendee_id, quantity, note, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (item_id, attendee_id) DO UPDATE SET quantity = excluded.quantity, note = excluded.note, updated_at = excluded.updated_at`,
			itemID, attendeeID, quantity, note, now, now); err != nil {
			return fmt.Errorf("sign up: %w", err)
		}
		return nil
	})
}

// goneError is the name of an item that the guest is no longer signed up for.
type goneError string

func (e goneError) Error() string {
	return fmt.Sprintf("This guest is no longer signed up for “%s”.", string(e))
}

func (e goneError) Unwrap() error { return Conflict(e.Error()) }

func checkComing(ctx context.Context, tx database.Tx, eventID, attendeeID string) error {
	var status string
	err := tx.QueryRowContext(ctx, "SELECT rsvp_status FROM attendees WHERE id = ? AND event_id = ?", attendeeID, eventID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("find guest: %w", err)
	}
	if status != "attending" {
		return errNotComing
	}
	return nil
}

// Withdraw takes a guest off an item. It is no error if the guest is not there.
func (s *Service) Withdraw(ctx context.Context, eventID, itemID, attendeeID string) error {
	return s.change(ctx, eventID, func(ctx context.Context, tx database.Tx) error {
		return withdraw(ctx, tx, eventID, itemID, attendeeID)
	})
}

func withdraw(ctx context.Context, tx database.Tx, eventID, itemID, attendeeID string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM signups WHERE item_id = ? AND attendee_id IN (SELECT id FROM attendees WHERE id = ? AND event_id = ?)", itemID, attendeeID, eventID)
	if err != nil {
		return fmt.Errorf("withdraw: %w", err)
	}
	return nil
}

// Create adds a list to an event.
func (s *Service) Create(ctx context.Context, eventID string, req SaveRequest) error {
	if err := req.check(); err != nil {
		return err
	}
	return s.change(ctx, eventID, func(ctx context.Context, tx database.Tx) error {
		var count, position int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE(MAX(position) + 1, 0) FROM signup_lists WHERE event_id = ?", eventID).Scan(&count, &position); err != nil {
			return fmt.Errorf("count lists: %w", err)
		}
		if count >= maxLists {
			return errcode.Validationf("An event can have at most %d lists.", maxLists)
		}
		return insertList(ctx, tx, eventID, position, req)
	})
}

func insertList(ctx context.Context, tx database.Tx, eventID string, position int, req SaveRequest) error {
	id, now := newID(), time.Now().UTC().Format(time.RFC3339)
	if _, err := tx.ExecContext(ctx, "INSERT INTO signup_lists (id, event_id, title, position, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
		id, eventID, req.Title, position, now, now); err != nil {
		return fmt.Errorf("create list: %w", err)
	}
	for n, i := range req.Items {
		if err := insertItem(ctx, tx, id, n, i); err != nil {
			return err
		}
	}
	return nil
}

func insertItem(ctx context.Context, tx database.Tx, listID string, position int, i SaveItem) error {
	if _, err := tx.ExecContext(ctx, "INSERT INTO signup_items (id, list_id, name, note, starts_at, ends_at, needed, position) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		newID(), listID, i.Name, i.Note, i.StartsAt, i.EndsAt, i.Needed, position); err != nil {
		return fmt.Errorf("create item: %w", err)
	}
	return nil
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

// Save replaces a list with what the host made of it. It refuses to take away
// places that somebody has.
func (s *Service) Save(ctx context.Context, eventID, listID string, req SaveRequest) error {
	if err := req.check(); err != nil {
		return err
	}
	return s.change(ctx, eventID, func(ctx context.Context, tx database.Tx) error {
		var version int
		err := tx.QueryRowContext(ctx, "SELECT version FROM signup_lists WHERE id = ? AND event_id = ?", listID, eventID).Scan(&version)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("find list: %w", err)
		}
		if version != req.Version {
			return errChanged
		}
		old, err := itemsBefore(ctx, tx, listID)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := tx.ExecContext(ctx, "UPDATE signup_lists SET title = ?, version = version + 1, updated_at = ? WHERE id = ?", req.Title, now, listID); err != nil {
			return fmt.Errorf("save list: %w", err)
		}
		for n, i := range req.Items {
			if i.ID == "" {
				if err := insertItem(ctx, tx, listID, n, i); err != nil {
					return err
				}
				continue
			}
			before, ok := old[i.ID]
			if !ok {
				return errcode.Validationf("“%s” is not on this list.", i.Name)
			}
			delete(old, i.ID)
			if i.Needed < before.taken {
				return errcode.Validationf("%d of “%s” are taken, so it cannot go down to %d. Take somebody off first.", before.taken, before.name, i.Needed)
			}
			if _, err := tx.ExecContext(ctx, "UPDATE signup_items SET name = ?, note = ?, starts_at = ?, ends_at = ?, needed = ?, position = ? WHERE id = ?",
				i.Name, i.Note, i.StartsAt, i.EndsAt, i.Needed, n, i.ID); err != nil {
				return fmt.Errorf("save item: %w", err)
			}
		}
		for id, gone := range old {
			if gone.taken > 0 {
				return errcode.Validationf("Somebody signed up for “%s”. Take them off before you remove it.", gone.name)
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM signup_items WHERE id = ?", id); err != nil {
				return fmt.Errorf("remove item: %w", err)
			}
		}
		return nil
	})
}

type itemBefore struct {
	name  string
	taken int
}

// itemsBefore returns the items of a list by ID with how many of each are taken.
func itemsBefore(ctx context.Context, tx database.Tx, listID string) (map[string]itemBefore, error) {
	rows, err := tx.QueryContext(ctx, `SELECT i.id, i.name, COALESCE(SUM(s.quantity), 0) FROM signup_items i
		LEFT JOIN signups s ON s.item_id = i.id WHERE i.list_id = ? GROUP BY i.id, i.name`, listID)
	if err != nil {
		return nil, fmt.Errorf("read items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	items := map[string]itemBefore{}
	for rows.Next() {
		var id string
		var i itemBefore
		if err := rows.Scan(&id, &i.name, &i.taken); err != nil {
			return nil, fmt.Errorf("read items: %w", err)
		}
		items[id] = i
	}
	return items, rows.Err()
}

// Delete removes a list with everybody on it.
func (s *Service) Delete(ctx context.Context, eventID, listID string) error {
	return s.change(ctx, eventID, func(ctx context.Context, tx database.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM signup_lists WHERE id = ? AND event_id = ?", listID, eventID); err != nil {
			return fmt.Errorf("delete list: %w", err)
		}
		return nil
	})
}

// Reorder puts the lists of an event in the given order. Lists that are not
// named, such as one that a co-host just added, come last.
func (s *Service) Reorder(ctx context.Context, eventID string, order []string) error {
	if len(order) > maxLists {
		return errcode.Validationf("An event can have at most %d lists.", maxLists)
	}
	var rest []string // the lists that order does not name yet
	err := s.each(ctx, "SELECT id FROM signup_lists WHERE event_id = ? ORDER BY position, id", eventID, func(rows *sql.Rows) error {
		var id string
		err := rows.Scan(&id)
		rest = append(rest, id)
		return err
	})
	if err != nil {
		return err
	}
	for n, id := range order {
		if slices.Contains(order[:n], id) {
			return errcode.Validationf("The order names a list twice.")
		}
		at := slices.Index(rest, id)
		if at < 0 {
			return errListGone
		}
		rest = slices.Delete(rest, at, at+1)
	}
	return s.change(ctx, eventID, func(ctx context.Context, tx database.Tx) error {
		for n, id := range slices.Concat(order, rest) {
			if _, err := tx.ExecContext(ctx, "UPDATE signup_lists SET position = ? WHERE id = ? AND event_id = ?", n, id, eventID); err != nil {
				return fmt.Errorf("reorder lists: %w", err)
			}
		}
		return nil
	})
}

// Copy gives an event the lists of another one, without the people on them.
func (s *Service) Copy(ctx context.Context, fromEventID, toEventID string) error {
	lists, err := s.Lists(ctx, fromEventID)
	if err != nil || len(lists) == 0 {
		return err
	}
	return database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		for n, l := range lists {
			req := SaveRequest{Title: l.Title}
			for _, i := range l.Items {
				req.Items = append(req.Items, SaveItem{Name: i.Name, Note: i.Note, StartsAt: i.StartsAt, EndsAt: i.EndsAt, Needed: i.Needed})
			}
			if err := insertList(ctx, tx, toEventID, n, req); err != nil {
				return err
			}
		}
		return nil
	})
}

// Has reports whether an event has a sign-up list.
func (s *Service) Has(ctx context.Context, eventID string) (bool, error) {
	var count int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM signup_lists WHERE event_id = ?", eventID).Scan(&count); err != nil {
		return false, fmt.Errorf("count lists: %w", err)
	}
	return count > 0, nil
}

// Lines describes for each guest of an event, by ID, what they signed up for, as
// in "Drinks × 2 (lemonade)".
func (s *Service) Lines(ctx context.Context, eventID string) (map[string][]string, error) {
	lists, err := s.Lists(ctx, eventID)
	if err != nil {
		return nil, err
	}
	lines := map[string][]string{}
	for _, l := range lists {
		for _, i := range l.Items {
			for _, by := range i.SignUps {
				line := i.Name
				if by.Quantity > 1 {
					line += fmt.Sprintf(" × %d", by.Quantity)
				}
				if i.Time != "" {
					line += ", " + i.Time
				}
				if by.Note != "" {
					line += " (" + by.Note + ")"
				}
				lines[by.AttendeeID] = append(lines[by.AttendeeID], line)
			}
		}
	}
	return lines, nil
}

// FollowEvent moves the times on the lists along when the event is about to get
// another time of day, as its guests see it: a party that moves from 10 AM to 2 PM
// takes "Set up, 9 to 10 AM" with it. Another day or another way to write the same
// time changes nothing. A time that would end up on the other side of midnight
// stays, because the lists only know the day of the event. e.MovedTasks tells the
// host about both.
func (s *Service) FollowEvent(ctx context.Context, tx database.Tx, e *event.Event) error {
	if err := database.LockEvent(ctx, s.db, tx, e.ID); err != nil {
		return err
	}
	// Not what the caller read before: two hosts can save the same change.
	var date, zone string
	err := tx.QueryRowContext(ctx, "SELECT event_date, timezone FROM events WHERE id = ?", e.ID).Scan(&date, &zone)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	} else if err != nil {
		return fmt.Errorf("read the time of the event: %w", err)
	}
	before, err := time.Parse(time.RFC3339, date)
	if err != nil {
		return fmt.Errorf("parse the time of the event: %w", err)
	}
	by := minuteOfDay(e.EventDate, e.Timezone) - minuteOfDay(before, zone)
	if by == 0 {
		return nil
	}

	type task struct {
		id, listID, name string
		Item
	}
	var tasks []task
	rows, err := tx.QueryContext(ctx, `SELECT i.id, i.list_id, i.name, i.starts_at, i.ends_at FROM signup_items i
		JOIN signup_lists l ON l.id = i.list_id WHERE l.event_id = ? AND i.starts_at <> '' ORDER BY l.position, l.id, i.position, i.id`, e.ID)
	if err != nil {
		return fmt.Errorf("read tasks: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var t task
		if err := rows.Scan(&t.id, &t.listID, &t.name, &t.StartsAt, &t.EndsAt); err != nil {
			return fmt.Errorf("read tasks: %w", err)
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil || len(tasks) == 0 {
		return err
	}

	moved := &event.MovedTasks{Minutes: by}
	changed := map[string]bool{}
	for _, t := range tasks {
		startsAt, endsAt, ok := t.shifted(by)
		if !ok {
			moved.Check = append(moved.Check, t.name)
			continue
		}
		if _, err := tx.ExecContext(ctx, "UPDATE signup_items SET starts_at = ?, ends_at = ? WHERE id = ?", startsAt, endsAt, t.id); err != nil {
			return fmt.Errorf("move task: %w", err)
		}
		moved.Moved++
		changed[t.listID] = true
	}
	for id := range changed {
		// An editor that is still open has the old times.
		if _, err := tx.ExecContext(ctx, "UPDATE signup_lists SET version = version + 1 WHERE id = ?", id); err != nil {
			return fmt.Errorf("move tasks: %w", err)
		}
	}
	e.MovedTasks = moved
	return nil
}

func minuteOfDay(t time.Time, zone string) int {
	t = templates.InZone(t, zone)
	return t.Hour()*60 + t.Minute()
}
