package reply

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"github.com/rs/zerolog"
)

const (
	imapDialTimeout = 20 * time.Second
	imapTimeout     = 3 * time.Minute // for one visit to the mailbox
	takeFor         = time.Minute     // after that, a visit takes no further mail
	maxMailsAVisit  = 500
	maxTries        = 30 // visits, for a mail that cannot be stored
	maxHeaderBytes  = 128 << 10
	// maxMailBytes is how much of a mail is loaded. The text comes first, so a
	// photo that a guest attached is cut off, and never loaded whole.
	maxMailBytes = 1 << 20
)

// MailboxConfig says where the replies arrive.
type MailboxConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	Folder   string
	// Delete removes a reply from the mailbox once it is stored.
	Delete bool
	// Every is the pause between two visits.
	Every time.Duration
	// TLS is nil for the defaults. Tests add their certificate here.
	TLS *tls.Config
}

// Mailbox reads replies from a mailbox over IMAP. It is a job of the scheduler.
//
// It remembers how far it read by the number of the last mail, and not by the
// "seen" mark, because people open the same mailbox in their mail program. Mail
// that is not for a guest is recognized by its headers; its text is not loaded.
type Mailbox struct {
	cfg     MailboxConfig
	store   *Store
	service *Service
	logger  zerolog.Logger

	mu        sync.Mutex
	checkedAt *time.Time
	problem   string // of the last visit
	loggedAt  time.Time
	stuck     imap.UID // the mail that could not be stored in the last visits
	tries     int
}

// NewMailbox creates a Mailbox.
func NewMailbox(cfg MailboxConfig, store *Store, service *Service, logger zerolog.Logger) *Mailbox {
	return &Mailbox{cfg: cfg, store: store, service: service, logger: logger}
}

// Name implements scheduler.Job.
func (m *Mailbox) Name() string { return "replies" }

// Interval implements scheduler.Job.
func (m *Mailbox) Interval() time.Duration { return m.cfg.Every }

// Run implements scheduler.Job. It visits the mailbox once and deals with every
// reply that is stored and not read yet.
func (m *Mailbox) Run(ctx context.Context) error {
	m.report(ctx, m.visit(ctx))
	if ctx.Err() != nil {
		return nil
	}
	if err := m.service.Process(ctx); err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

// State says when the mailbox was read last and whether that works.
func (m *Mailbox) State() MailboxState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return MailboxState{CheckedAt: m.checkedAt, Failing: m.problem != ""}
}

// report logs a problem when it is new, and then once an hour.
func (m *Mailbox) report(ctx context.Context, err error) {
	if err != nil && ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if err == nil {
		if m.problem != "" {
			m.logger.Info().Msg("replies: the mailbox can be read again")
		}
		m.checkedAt, m.problem = &now, ""
		return
	}
	if text := err.Error(); text != m.problem || now.Sub(m.loggedAt) > time.Hour {
		m.problem, m.loggedAt = text, now
		m.logger.Error().Err(err).Str("host", m.cfg.Host).Msg("replies: cannot read the mailbox, so answers by email do not arrive")
	}
}

// Check signs in and opens the folder, and changes nothing.
func (m *Mailbox) Check(ctx context.Context) error {
	return m.session(ctx, func(*imapclient.Client, *imap.SelectData) error { return nil })
}

// session connects, signs in, opens the folder and runs fn.
func (m *Mailbox) session(ctx context.Context, fn func(*imapclient.Client, *imap.SelectData) error) error {
	ctx, cancel := context.WithTimeout(ctx, imapTimeout)
	defer cancel()

	address := net.JoinHostPort(m.cfg.Host, strconv.Itoa(m.cfg.Port))
	conn, err := (&net.Dialer{Timeout: imapDialTimeout}).DialContext(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("connect to %s: %w", address, err)
	}
	defer func() { _ = conn.Close() }()
	// The client knows no context. Closing the connection unblocks it.
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	config := &tls.Config{}
	if m.cfg.TLS != nil {
		config = m.cfg.TLS.Clone()
	}
	config.ServerName = m.cfg.Host
	options := &imapclient.Options{TLSConfig: config}
	var c *imapclient.Client
	// There is no way to read the mailbox without TLS, because the password would
	// be readable on the way.
	if m.cfg.Port == 143 {
		if c, err = imapclient.NewStartTLS(conn, options); err != nil {
			return fmt.Errorf("start TLS: %w", err)
		}
	} else {
		secure := tls.Client(conn, config)
		if err := secure.HandshakeContext(ctx); err != nil {
			return fmt.Errorf("start TLS: %w", err)
		}
		c = imapclient.New(secure, options)
	}
	defer func() { _ = c.Close() }()

	if err := c.Login(m.cfg.Username, m.cfg.Password).Wait(); err != nil {
		return fmt.Errorf("sign in as %s: %w", m.cfg.Username, err)
	}
	// Read-only, unless replies are to be deleted.
	folder, err := c.Select(m.cfg.Folder, &imap.SelectOptions{ReadOnly: !m.cfg.Delete}).Wait()
	if err != nil {
		return fmt.Errorf("open the folder %s: %w", m.cfg.Folder, err)
	}
	if err := fn(c, folder); err != nil {
		return err
	}
	_ = c.Logout().Wait()
	return nil
}

// id names the mailbox in the database.
func (m *Mailbox) id() string {
	sum := sha256.Sum256([]byte(strings.ToLower(m.cfg.Host+"\n"+m.cfg.Username) + "\n" + m.cfg.Folder))
	return hex.EncodeToString(sum[:])
}

// visit takes every mail that came since the last visit.
func (m *Mailbox) visit(ctx context.Context) error {
	return m.session(ctx, func(c *imapclient.Client, folder *imap.SelectData) error {
		at, err := m.store.position(ctx, m.id())
		if err != nil {
			return err
		}
		criteria := &imap.SearchCriteria{}
		if at == nil || at.validity != folder.UIDValidity {
			// The first visit, or the server numbered all mails anew. A mail that is
			// older than the first reply address cannot be an answer, and one that was
			// stored before is recognized.
			at = &position{validity: folder.UIDValidity}
			first, err := m.store.firstAddress(ctx)
			if err != nil {
				return err
			}
			if first == nil {
				return m.skipAll(ctx, folder)
			}
			criteria.Since = first.AddDate(0, 0, -1)
		} else {
			criteria.UID = []imap.UIDSet{{imap.UIDRange{Start: imap.UID(at.last + 1), Stop: 0}}}
		}
		found, err := c.UIDSearch(criteria, nil).Wait()
		if err != nil {
			return fmt.Errorf("look for new mail: %w", err)
		}
		uids := found.AllUIDs()
		slices.Sort(uids)
		// "From 7 on" gives also the last mail when its number is less than 7.
		uids = slices.DeleteFunc(uids, func(uid imap.UID) bool { return uint32(uid) <= at.last })
		start := time.Now()
		for _, uid := range uids[:min(len(uids), maxMailsAVisit)] {
			if time.Since(start) > takeFor {
				break // the rest comes with the next visit
			}
			if err := m.take(ctx, c, uid); err != nil {
				if m.tryAgain(uid) || ctx.Err() != nil {
					return err
				}
				m.giveUp(ctx, c, uid, err)
			}
			at.last = uint32(uid)
			if err := m.store.savePosition(ctx, m.id(), *at); err != nil {
				return err
			}
		}
		if len(uids) == 0 && at.last == 0 {
			return m.skipAll(ctx, folder)
		}
		return nil
	})
}

// tryAgain reports whether a mail that failed gets another visit. One mail must
// not keep all the later ones out for ever.
func (m *Mailbox) tryAgain(uid imap.UID) bool {
	if m.stuck != uid {
		m.stuck, m.tries = uid, 0
	}
	m.tries++
	return m.tries < maxTries
}

// skipAll passes over everything that is in the folder now.
func (m *Mailbox) skipAll(ctx context.Context, folder *imap.SelectData) error {
	if folder.UIDNext == 0 {
		return nil // the server did not say; the next visit looks again
	}
	return m.store.savePosition(ctx, m.id(), position{folder.UIDValidity, uint32(folder.UIDNext) - 1})
}

// take loads one mail and hands it over, if it is for a guest.
func (m *Mailbox) take(ctx context.Context, c *imapclient.Client, uid imap.UID) error {
	head, err := fetch(c, uid, headerOnly)
	if err != nil || head == nil || !m.service.forGuest(head.bytes) {
		return err
	}
	mail, err := fetch(c, uid, &imap.FetchItemBodySection{Peek: true, Partial: &imap.SectionPartial{Size: maxMailBytes}})
	if err != nil || mail == nil {
		return err
	}
	whole, err := m.service.Receive(ctx, mail.bytes, mail.arrived, len(mail.bytes) >= maxMailBytes)
	if err != nil {
		return fmt.Errorf("store a reply: %w", err)
	}
	// The host is sent to the mailbox for whatever is missing here.
	if !whole || !m.cfg.Delete {
		return nil
	}
	if err := c.Store(imap.UIDSetNum(uid), &imap.StoreFlags{Op: imap.StoreFlagsAdd, Silent: true, Flags: []imap.Flag{imap.FlagDeleted}}, nil).Close(); err != nil {
		return fmt.Errorf("delete a reply from the mailbox: %w", err)
	}
	// Without this extension, the command would remove also what other programs
	// marked. The mail stays marked then.
	if c.Caps().Has(imap.CapUIDPlus) || c.Caps().Has(imap.CapIMAP4rev2) {
		if err := c.UIDExpunge(imap.UIDSetNum(uid)).Close(); err != nil {
			return fmt.Errorf("delete a reply from the mailbox: %w", err)
		}
	}
	return nil
}

// giveUp passes over a mail that failed in many visits. If its headers can be
// loaded, the host hears that there is a mail.
func (m *Mailbox) giveUp(ctx context.Context, c *imapclient.Client, uid imap.UID, cause error) {
	m.logger.Error().Err(cause).Uint32("uid", uint32(uid)).Msg("replies: gave up on a mail that cannot be loaded or stored; look for it in the mailbox")
	head, err := fetch(c, uid, headerOnly)
	if err != nil || head == nil || !m.service.forGuest(head.bytes) {
		return
	}
	if err := m.service.ReceiveHeader(ctx, head.bytes, head.arrived); err != nil {
		m.logger.Error().Err(err).Msg("replies: could not store that there is a mail either")
	}
}

var headerOnly = &imap.FetchItemBodySection{Specifier: imap.PartSpecifierHeader, Peek: true, Partial: &imap.SectionPartial{Size: maxHeaderBytes}}

// fetched is a part of a mail, and when the mail arrived in the mailbox.
type fetched struct {
	bytes   []byte
	arrived time.Time
}

// fetch loads a part of a mail. It returns nil for a mail that is gone. A server
// that refuses may give the mail later, so that is an error.
func fetch(c *imapclient.Client, uid imap.UID, section *imap.FetchItemBodySection) (*fetched, error) {
	messages, err := c.Fetch(imap.UIDSetNum(uid), &imap.FetchOptions{UID: true, InternalDate: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
	if err != nil {
		return nil, fmt.Errorf("load a mail: %w", err)
	}
	for _, message := range messages {
		if message.UID != uid {
			continue // news about another mail
		}
		for _, part := range message.BodySection {
			if part.Bytes != nil {
				return &fetched{part.Bytes, message.InternalDate}, nil
			}
		}
		return nil, errors.New("load a mail: the server sent no text")
	}
	return nil, nil
}

// forGuest reports from its headers whether a mail can be the answer of a guest.
func (s *Service) forGuest(head []byte) bool {
	h, _, err := readHeader(head)
	if err != nil {
		return false
	}
	var m Mail
	m.readHeaders(h)
	if m.Robot {
		return false
	}
	// An answer to one of our emails, in a mailbox with one address for all.
	return slices.ContainsFunc(m.Recipients, s.address.Own) || len(m.Refs) > 0 && !s.address.tagged
}
