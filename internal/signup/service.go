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
	// forUpdate and forShare end a query that locks its rows until the end of the
	// transaction. With SQLite a transaction has the only connection, so nothing
	// can change next to it.
	forUpdate, forShare string
}

// NewService creates a new sign-up Service.
func NewService(db database.DB, findGuest FindGuestFunc) *Service {
	s := &Service{db: db, findGuest: findGuest}
	if db.Dialect() == "postgres" {
		s.forUpdate, s.forShare = " FOR UPDATE", " FOR SHARE"
	}
	return s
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
func (s *Service) SignUpAsGuest(ctx context.Context, rsvpToken, itemID string, quantity int, note string) ([]*GuestList, error) {
	g, err := s.findGuest(ctx, rsvpToken)
	if err != nil {
		return nil, err
	}
	if g.EventEnded {
		return nil, errClosed
	}
	if err := s.SignUp(ctx, g.EventID, itemID, g.ID, quantity, note); err != nil {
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
	if err := s.Withdraw(ctx, g.EventID, itemID, g.ID); err != nil {
		return nil, err
	}
	return s.ForGuest(ctx, g)
}

// SignUp stores what a guest takes of an item, or changes it. There are never
// more sign-ups than places.
func (s *Service) SignUp(ctx context.Context, eventID, itemID, attendeeID string, quantity int, note string) error {
	note = strings.TrimSpace(note)
	if quantity < 1 || quantity > maxNeeded {
		return errcode.Validationf("Choose how many: 1 or more.")
	}
	if err := checkNote(note); err != nil {
		return err
	}
	return database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		// The locks hold until the end. A guest who declines at the same moment
		// waits for this one, and then gives the place back; everybody else who
		// wants this item waits and then counts this guest too.
		var status string
		err := tx.QueryRowContext(ctx, "SELECT rsvp_status FROM attendees WHERE id = ? AND event_id = ?"+s.forShare, attendeeID, eventID).Scan(&status)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock guest: %w", err)
		}
		if status != "attending" {
			return errNotComing
		}
		var name string
		var needed, others int
		err = tx.QueryRowContext(ctx, "SELECT name, needed FROM signup_items WHERE id = ? AND list_id IN (SELECT id FROM signup_lists WHERE event_id = ?)"+s.forUpdate, itemID, eventID).Scan(&name, &needed)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock item: %w", err)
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

// Withdraw takes a guest off an item. It is no error if the guest is not there.
func (s *Service) Withdraw(ctx context.Context, eventID, itemID, attendeeID string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM signups WHERE item_id = ? AND attendee_id IN (SELECT id FROM attendees WHERE id = ? AND event_id = ?)", itemID, attendeeID, eventID)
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
	return database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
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
	return database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		var version int
		err := tx.QueryRowContext(ctx, "SELECT version FROM signup_lists WHERE id = ? AND event_id = ?"+s.forUpdate, listID, eventID).Scan(&version)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return fmt.Errorf("lock list: %w", err)
		}
		if version != req.Version {
			return errChanged
		}
		// Nobody can sign up for these until the end.
		old, err := lockItems(ctx, tx, listID, s.forUpdate)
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

// lockItems returns the items of a list by ID with how many of each are taken.
// The locks come first and the count after them, in a query of its own: only
// that sees the sign-ups which the locks waited for.
func lockItems(ctx context.Context, tx database.Tx, listID, forUpdate string) (map[string]itemBefore, error) {
	items := map[string]itemBefore{}
	read := func(query string, scan func(*sql.Rows) error) error {
		rows, err := tx.QueryContext(ctx, query, listID)
		if err != nil {
			return fmt.Errorf("read items: %w", err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			if err := scan(rows); err != nil {
				return fmt.Errorf("read items: %w", err)
			}
		}
		return rows.Err()
	}
	err := read("SELECT id, name FROM signup_items WHERE list_id = ? ORDER BY id"+forUpdate, func(rows *sql.Rows) error {
		var id, name string
		err := rows.Scan(&id, &name)
		items[id] = itemBefore{name: name}
		return err
	})
	if err != nil {
		return nil, err
	}
	err = read("SELECT item_id, SUM(quantity) FROM signups WHERE item_id IN (SELECT id FROM signup_items WHERE list_id = ?) GROUP BY item_id", func(rows *sql.Rows) error {
		var id string
		var taken int
		err := rows.Scan(&id, &taken)
		items[id] = itemBefore{name: items[id].name, taken: taken}
		return err
	})
	return items, err
}

// Delete removes a list with everybody on it.
func (s *Service) Delete(ctx context.Context, eventID, listID string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM signup_lists WHERE id = ? AND event_id = ?", listID, eventID); err != nil {
		return fmt.Errorf("delete list: %w", err)
	}
	return nil
}

// Reorder puts the lists of an event in the given order. Lists that are not
// named, such as one that a co-host just added, come last.
func (s *Service) Reorder(ctx context.Context, eventID string, listIDs []string) error {
	lists, err := s.Lists(ctx, eventID)
	if err != nil {
		return err
	}
	for _, l := range lists {
		if !slices.Contains(listIDs, l.ID) {
			listIDs = append(listIDs, l.ID)
		}
	}
	return database.InTx(ctx, s.db, func(ctx context.Context, tx database.Tx) error {
		for n, id := range listIDs {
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
