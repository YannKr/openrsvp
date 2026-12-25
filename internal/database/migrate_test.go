package database_test

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yannkr/openrsvp/internal/database"
	"github.com/yannkr/openrsvp/internal/testutil"
)

type migrationFile struct {
	version int
	sql     string
}

func migrationFiles(t *testing.T, dialect string) []migrationFile {
	t.Helper()
	paths, err := filepath.Glob("migrations/" + dialect + "/*.up.sql")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	var files []migrationFile
	for _, path := range paths {
		body, err := os.ReadFile(path)
		require.NoError(t, err)
		version, err := strconv.Atoi(filepath.Base(path)[:6])
		require.NoError(t, err)
		files = append(files, migrationFile{version, string(body)})
	}
	return files
}

// migrated returns a database in the state older versions could leave behind:
// every migration up to version ran, except the skipped ones. It returns nil
// when a later migration cannot run without a skipped one.
func migrated(t *testing.T, version int, dirty bool, skip ...int) database.DB {
	t.Helper()
	db := testutil.NewEmptyTestDB(t)
	for _, m := range migrationFiles(t, db.Dialect()) {
		if m.version > version || slices.Contains(skip, m.version) {
			continue
		}
		if _, err := db.Underlying().Exec(m.sql); err != nil {
			return nil
		}
	}
	_, err := db.Underlying().Exec(fmt.Sprintf(`
		CREATE TABLE schema_migrations (version BIGINT NOT NULL PRIMARY KEY, dirty BOOLEAN NOT NULL);
		INSERT INTO schema_migrations VALUES (%d, %t);`, version, dirty))
	require.NoError(t, err)
	return db
}

// dump describes the whole schema, without the version table.
func dump(t *testing.T, db database.DB) []string {
	t.Helper()
	query := `SELECT type || ' ' || name || ' ' || COALESCE(sql, '') FROM sqlite_master
		WHERE tbl_name <> 'schema_migrations' ORDER BY 1`
	if db.Dialect() == "postgres" {
		query = `
			SELECT table_name || '.' || column_name || ' ' || data_type || ' ' || is_nullable || ' ' || COALESCE(column_default, '')
			FROM information_schema.columns WHERE table_schema = current_schema() AND table_name <> 'schema_migrations'
			UNION ALL SELECT replace(pg_get_indexdef(indexrelid), current_schema(), '') FROM pg_index JOIN pg_class ON pg_class.oid = indrelid
			WHERE relnamespace = current_schema()::regnamespace AND relname <> 'schema_migrations'
			UNION ALL SELECT conname || ' ' || pg_get_constraintdef(oid) FROM pg_constraint
			WHERE connamespace = current_schema()::regnamespace AND contype <> 'n' AND conname NOT LIKE 'schema_migrations%'
			ORDER BY 1`
	}
	return queryStrings(t, db, query)
}

func queryStrings(t *testing.T, db database.DB, query string) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), query)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(t, rows.Err())
	return out
}

func recorded(t *testing.T, db database.DB) (version int, dirty bool) {
	t.Helper()
	require.NoError(t, db.QueryRowContext(context.Background(),
		"SELECT version, dirty FROM schema_migrations").Scan(&version, &dirty))
	return version, dirty
}

func assertComplete(t *testing.T, want []string, db database.DB) {
	t.Helper()
	files := migrationFiles(t, db.Dialect())
	version, dirty := recorded(t, db)
	assert.Equal(t, files[len(files)-1].version, version)
	assert.False(t, dirty)
	assert.Equal(t, want, dump(t, db))
	altered, err := database.AlteredParts(db)
	require.NoError(t, err)
	assert.Empty(t, altered)
}

// An upgrade by an older version could stop at three moments: before the
// migration was committed, after it, or it could then have been started again,
// which skipped the migration and recorded it as done.
func TestRunMigrationsAfterInterruptedUpgrade(t *testing.T) {
	fresh := testutil.NewTestDB(t)
	want := dump(t, fresh)
	for _, m := range migrationFiles(t, fresh.Dialect()) {
		if fresh.Dialect() == "postgres" && m.version < 10 {
			continue // Slow there, and no different from the later ones.
		}
		for _, tc := range []struct {
			name  string
			dirty bool
			skip  []int
		}{
			{"before the commit", true, []int{m.version}},
			{"after the commit", true, nil},
			{"then started again", false, []int{m.version}},
		} {
			t.Run(fmt.Sprintf("%d %s", m.version, tc.name), func(t *testing.T) {
				db := migrated(t, m.version, tc.dirty, tc.skip...)
				require.NotNil(t, db)
				require.NoError(t, database.RunMigrations(db))
				assertComplete(t, want, db)
			})
		}
	}
}

// A migration skipped long ago is added when that cannot touch data. Otherwise
// the start stops and leaves the database as it was.
func TestRunMigrationsAfterSkippedMigration(t *testing.T) {
	fresh := testutil.NewTestDB(t)
	want := dump(t, fresh)
	files := migrationFiles(t, fresh.Dialect())
	latest := files[len(files)-1].version

	repaired := map[int]bool{}
	for _, m := range files[:len(files)-1] {
		// A subtest closes its database at the end. All of them together would
		// need more connections than PostgreSQL allows.
		t.Run(fmt.Sprint(m.version), func(t *testing.T) {
			db := migrated(t, latest, false, m.version)
			if db == nil {
				return // No server could have got this far.
			}
			before := dump(t, db)
			if err := database.RunMigrations(db); err != nil {
				assert.Contains(t, err.Error(), fmt.Sprintf("%06d_", m.version))
				assert.Contains(t, err.Error(), "backup")
				assert.Equal(t, before, dump(t, db), "a refused start must change nothing")
				return
			}
			assertComplete(t, want, db)
			repaired[m.version] = true
		})
	}
	for _, version := range []int{20, 24, 25, 27, 30, 31} {
		assert.True(t, repaired[version], "migration %d only adds things, so it can be repaired", version)
	}
	// On SQLite, 22 rebuilds the attendees table, which would now delete the
	// answers and comments of the guests.
	assert.Equal(t, fresh.Dialect() == "postgres", repaired[22])
	// 34 adds a column to the same table as 28, so on SQLite they would now be
	// in the wrong order. An upgrade repairs 28 before it gets to 34, as
	// TestRunMigrationsRepairsAnAlteredDatabase shows.
	assert.Equal(t, fresh.Dialect() == "postgres", repaired[28])
}

// Before v1.7.0, migrations 11 and 22 could not run on PostgreSQL. The next
// start skipped each of them, so such databases exist and work.
func TestRunMigrationsRepairsOldPostgresDatabases(t *testing.T) {
	fresh := testutil.NewTestDB(t)
	if fresh.Dialect() != "postgres" {
		t.Skip("PostgreSQL only")
	}
	db := migrated(t, 32, false, 11, 22)
	require.NoError(t, database.RunMigrations(db))
	assertComplete(t, dump(t, fresh), db)
}

func insertDuplicateGuests(t *testing.T, db database.DB) {
	t.Helper()
	_, err := db.Underlying().Exec(`
		INSERT INTO organizers (id, email, created_at, updated_at) VALUES ('o', 'o@example.com', '', '');
		INSERT INTO events (id, organizer_id, title, event_date, share_token, created_at, updated_at) VALUES ('e', 'o', '', '', 's', '', '');
		INSERT INTO attendees (id, event_id, name, email, rsvp_token, created_at, updated_at)
			VALUES ('a', 'e', '', 'twice@example.com', 'a', '', ''), ('b', 'e', '', 'twice@example.com', 'b', '', '');`)
	require.NoError(t, err)
}

func TestRunMigrationsRetriesAFailedMigration(t *testing.T) {
	db := migrated(t, 13, false)
	ctx := context.Background()
	insertDuplicateGuests(t, db)

	for range 2 {
		require.ErrorContains(t, database.RunMigrations(db), "14")
		version, dirty := recorded(t, db)
		assert.Equal(t, 13, version)
		assert.False(t, dirty)
	}

	_, err := db.ExecContext(ctx, "DELETE FROM attendees WHERE id = 'b'")
	require.NoError(t, err)
	require.NoError(t, database.RunMigrations(db))
	assertComplete(t, dump(t, testutil.NewTestDB(t)), db)
	assert.Equal(t, []string{"a"}, queryStrings(t, db, "SELECT id FROM attendees"))
}

func TestRunMigrationsRefusesANewerDatabase(t *testing.T) {
	db := testutil.NewTestDB(t)
	_, err := db.ExecContext(context.Background(), "UPDATE schema_migrations SET version = 999")
	require.NoError(t, err)
	require.ErrorContains(t, database.RunMigrations(db), "newer version")
}

// Operators change their database by hand. That is no skipped migration, so the
// server starts, before and after an upgrade, and says what is different.
func TestRunMigrationsAcceptsChangesByHand(t *testing.T) {
	const (
		emailIndex  = "unique index idx_attendees_event_email"
		statusCheck = "check events.status"
		allowed     = "'draft','published','cancelled','archived','retention_warning'"
	)
	type change struct {
		sql     string
		altered []string
	}
	changes := map[string]change{
		"own table":         {"CREATE TABLE my_notes (status TEXT CHECK(status IN ('a')))", nil},
		"own column":        {"ALTER TABLE events ADD COLUMN my_note TEXT", nil},
		"own indexes":       {"CREATE INDEX a ON events(title); CREATE UNIQUE INDEX b ON events(id, title)", nil},
		"own view":          {"CREATE VIEW my_events AS SELECT * FROM events", nil},
		"no ordinary index": {"DROP INDEX idx_events_status", nil},
		"no unique index":   {"DROP INDEX idx_attendees_event_email", []string{emailIndex}},
		// Exactly what a skipped migration 14 looks like, so they are added again.
		"no guest indexes":    {"DROP INDEX idx_attendees_event_email; DROP INDEX idx_attendees_event_phone", nil},
		"renamed index":       {"DROP INDEX idx_attendees_event_email; CREATE UNIQUE INDEX mine ON attendees(event_id, email) WHERE email != ''", []string{emailIndex}},
		"no notification col": {"ALTER TABLE notification_log DROP COLUMN clicked_at", []string{"column notification_log.clicked_at"}},
	}
	sqlite := map[string]change{
		"quoted check":     {rewriteTable("events", "CHECK(status IN", `CHECK("status" IN`), nil},
		"lower case check": {rewriteTable("events", "CHECK(status IN", "check (status in "), nil},
		"no check":         {rewriteTable("events", "CHECK(status IN ("+allowed+"))", ""), []string{statusCheck}},
		"table of a missing module": {`PRAGMA writable_schema=ON;
			INSERT INTO sqlite_master VALUES ('table', 'search', 'search', 0, 'CREATE VIRTUAL TABLE search USING no_such_module(a)');
			PRAGMA writable_schema=RESET`, nil},
	}
	postgres := map[string]change{
		"no check":       {"ALTER TABLE events DROP CONSTRAINT events_status_check", []string{statusCheck}},
		"narrower check": {"ALTER TABLE events ADD CONSTRAINT a CHECK (status IN ('draft','published'))", []string{statusCheck}},
		// The order of the rows must not matter, so one name before and one after.
		"wider checks": {`ALTER TABLE events ADD CONSTRAINT a CHECK (status IN (` + allowed + `, 'x'));
			ALTER TABLE events ADD CONSTRAINT z CHECK (status IN (` + allowed + `, 'y'))`, nil},
		"other checks": {`ALTER TABLE events ADD CONSTRAINT a CHECK (status <> 'x');
			ALTER TABLE events ADD CONSTRAINT z CHECK (status = 'draft' OR title <> '')`, nil},
		"check not valid": {`ALTER TABLE events DROP CONSTRAINT events_status_check;
			ALTER TABLE events ADD CONSTRAINT events_status_check CHECK (status IN (` + allowed + `)) NOT VALID`, nil},
		"varchar":             {"ALTER TABLE events ALTER COLUMN status TYPE varchar(40)", nil},
		"varchar, one value":  {"ALTER TABLE event_cohosts ALTER COLUMN role TYPE varchar(40)", nil},
		"unique constraint":   {"DROP INDEX idx_attendees_event_email; ALTER TABLE attendees ADD CONSTRAINT mine UNIQUE (event_id, email)", []string{emailIndex}},
		"check as in varchar": {"ALTER TABLE events DROP CONSTRAINT events_status_check; ALTER TABLE events ALTER COLUMN status TYPE varchar(40); ALTER TABLE events ADD CHECK (status IN (" + allowed + "))", nil},
	}

	dialect := testutil.NewEmptyTestDB(t).Dialect()
	maps.Copy(changes, map[string]map[string]change{"sqlite": sqlite, "postgres": postgres}[dialect])
	files := migrationFiles(t, dialect)
	for name, tc := range changes {
		for _, version := range []int{32, files[len(files)-1].version} {
			t.Run(fmt.Sprintf("%s at %d", name, version), func(t *testing.T) {
				db := migrated(t, version, false)
				_, err := db.Underlying().Exec(tc.sql)
				require.NoError(t, err)
				require.NoError(t, database.RunMigrations(db))
				altered, err := database.AlteredParts(db)
				require.NoError(t, err)
				assert.Equal(t, tc.altered, altered)
			})
		}
	}
}

func rewriteTable(name, old, replacement string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	return fmt.Sprintf(`PRAGMA writable_schema=ON;
		UPDATE sqlite_master SET sql = replace(sql, %s, %s) WHERE name = %s;
		PRAGMA writable_schema=RESET`, quote(old), quote(replacement), quote(name))
}

// Changes by hand must not hide a skipped migration, nor stop its repair.
func TestRunMigrationsRepairsAnAlteredDatabase(t *testing.T) {
	for _, tc := range []struct {
		version int
		dirty   bool
		skip    int
	}{{32, false, 28}, {33, false, 28}, {32, false, 30}, {32, false, 32}, {32, true, 32}, {33, true, 33}, {33, true, 0}} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			db := migrated(t, tc.version, tc.dirty, tc.skip)
			_, err := db.Underlying().Exec("ALTER TABLE events ADD COLUMN my_note TEXT; DROP INDEX idx_attendees_event_phone")
			require.NoError(t, err)
			require.NoError(t, database.RunMigrations(db))
			altered, err := database.AlteredParts(db)
			require.NoError(t, err)
			assert.Equal(t, []string{"unique index idx_attendees_event_phone"}, altered)
			_, dirty := recorded(t, db)
			assert.False(t, dirty)
		})
	}
}

// Older versions skipped migration 14 when a guest was there twice. The server
// did start with that, so it still does.
func TestRunMigrationsStartsWithDuplicateGuests(t *testing.T) {
	db := migrated(t, 32, false, 14, 22)
	insertDuplicateGuests(t, db)
	err := database.RunMigrations(db)
	if db.Dialect() == "sqlite" {
		require.ErrorContains(t, err, "000022_") // See TestRunMigrationsAfterSkippedMigration.
		return
	}
	require.NoError(t, err)
	altered, err := database.AlteredParts(db)
	require.NoError(t, err)
	assert.Equal(t, []string{"unique index idx_attendees_event_email", "unique index idx_attendees_event_phone"}, altered)
	assert.Equal(t, []string{"a", "b"}, queryStrings(t, db, "SELECT id FROM attendees ORDER BY id"))
}

func TestSeriesOccurrencesCreatedMigration(t *testing.T) {
	db := migrated(t, 32, false)
	_, err := db.Underlying().Exec(`
		INSERT INTO organizers (id, email, created_at, updated_at) VALUES ('o', 'o@example.com', '', '');
		INSERT INTO event_series (id, organizer_id, title, event_time, recurrence_rule, created_at, updated_at) VALUES
			('empty', 'o', '', '', 'weekly', '', ''), ('purged', 'o', '', '', 'weekly', '', ''), ('restarted', 'o', '', '', 'weekly', '', '');
		INSERT INTO events (id, organizer_id, title, event_date, share_token, series_id, series_index, created_at, updated_at) VALUES
			('p5', 'o', '', '', 'p5', 'purged', 5, '', ''), ('p6', 'o', '', '', 'p6', 'purged', 6, '', ''),
			('r1', 'o', '', '', 'r1', 'restarted', 2, '', ''), ('r2', 'o', '', '', 'r2', 'restarted', 2, '', ''), ('r3', 'o', '', '', 'r3', 'restarted', 1, '', '');`)
	require.NoError(t, err)
	require.NoError(t, database.RunMigrations(db))
	assert.Equal(t, []string{"empty 0", "purged 6", "restarted 3"},
		queryStrings(t, db, "SELECT id || ' ' || occurrences_created FROM event_series ORDER BY id"))
}

// A guest list from v1.8.6 keeps its numbers, and gets no people nobody named.
func TestNamedGuestsMigrationsKeepTheGuests(t *testing.T) {
	db := migrated(t, 31, false)
	_, err := db.Underlying().Exec(`
		INSERT INTO organizers (id, email, created_at, updated_at) VALUES ('o', 'o@example.com', '', '');
		INSERT INTO events (id, organizer_id, title, event_date, share_token, created_at, updated_at) VALUES ('e', 'o', '', '', 's', '', '');
		INSERT INTO event_questions (id, event_id, label, type, created_at, updated_at) VALUES ('q', 'e', 'Song', 'text', '', '');
		INSERT INTO attendees (id, event_id, name, email, rsvp_token, dietary_notes, plus_ones, created_at, updated_at)
			VALUES ('a', 'e', 'Anna', 'a@example.com', 'a', 'vegan', 3, '', ''), ('b', 'e', 'Ben', 'b@example.com', 'b', '', 0, '', '');
		INSERT INTO attendee_answers (id, attendee_id, question_id, answer, created_at, updated_at) VALUES ('x', 'a', 'q', 'Waterloo', '', '');`)
	require.NoError(t, err)
	require.NoError(t, database.RunMigrations(db))
	assert.Equal(t, []string{"Anna a vegan 3 0", "Ben b  0 0"}, queryStrings(t, db,
		"SELECT name || ' ' || rsvp_token || ' ' || dietary_notes || ' ' || plus_ones || ' ' || children FROM attendees ORDER BY id"))
	assert.Equal(t, []string{"Waterloo"}, queryStrings(t, db, "SELECT answer FROM attendee_answers"))
	assert.Equal(t, []string{"0 0 0"}, queryStrings(t, db,
		"SELECT child_count_enabled || ' ' || named_guests_enabled || ' ' || per_person FROM events, event_questions"))
	assert.Empty(t, queryStrings(t, db, "SELECT id FROM party_people"))
}
