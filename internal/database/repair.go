package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/golang-migrate/migrate/v4/database"
)

// Up to v1.8.6 an interrupted migration left the version marked as dirty, and
// the next start took the migration as done, whether it had run or not. Its
// tables were then missing without any error. A migration that failed was
// skipped in the same way.
//
// The drivers did run each migration in one transaction (an explicit one on
// SQLite, the implicit one of a multi-statement query on PostgreSQL). So every
// migration ran completely or not at all, and looking at the schema tells which.

// repairSchema runs the migrations that were skipped, or returns an error that
// tells the operator what to do. It changes nothing when it returns one.
//
// Operators also change their database by hand. A missing part is therefore no
// reason to stop as long as it does not look like a skipped migration:
// AlteredParts lists it.
func repairSchema(db DB, driver database.Driver) (err error) {
	// On PostgreSQL this waits for another server that is migrating.
	if err := driver.Lock(); err != nil {
		return fmt.Errorf("lock migrations: %w", err)
	}
	defer func() { err = errors.Join(err, driver.Unlock()) }()

	version, dirty, err := driver.Version()
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	if version == database.NilVersion {
		return nil
	}

	steps, err := stepsTo(db.Dialect(), version)
	if err != nil {
		return err
	}
	have, err := readSchema(db.Underlying(), db.Dialect(), ownedTables(steps))
	if err != nil {
		return fmt.Errorf("read schema: %w", err)
	}

	var skipped, certain []migrationStep
	for i, step := range steps {
		interrupted := dirty && i == len(steps)-1
		switch step.outcome(have, steps[i:]) {
		case ran:
		case didNotRun:
			skipped = append(skipped, step)
			certain = append(certain, step)
		case mayNotHaveRun:
			skipped = append(skipped, step)
			if interrupted {
				certain = append(certain, step)
			}
		case unclear:
			if interrupted {
				return refusal([]migrationStep{step}, steps, have, dirty, errors.New("the schema does not show whether the migration ran"))
			}
		}
	}
	if len(skipped) == 0 && !dirty {
		return nil
	}

	err = runSkipped(db, steps, skipped, have, dirty)
	if err != nil && len(certain) < len(skipped) {
		// What cannot be added and was perhaps removed on purpose is no reason
		// to stop.
		if len(certain) == 0 && !dirty {
			return nil
		}
		err = runSkipped(db, steps, certain, have, dirty)
	}
	return err
}

// runSkipped brings the schema to a state from which the normal upgrade can
// continue, and records its version.
func runSkipped(db DB, steps, skipped []migrationStep, have schema, dirty bool) error {
	// When nothing ran after the skipped migrations, the database is exactly
	// where it was before them, and the normal upgrade continues from there.
	gaps := skipped
	for len(gaps) > 0 && gaps[len(gaps)-1].version == steps[len(steps)-1].version {
		gaps = gaps[:len(gaps)-1]
		steps = steps[:len(steps)-1]
	}
	version := database.NilVersion
	if len(steps) > 0 {
		version = steps[len(steps)-1].version
	}

	// Others ran after the rest. Those are safe to add late only when they
	// cannot touch a row, and when the result is what it should have been.
	tx, err := db.Underlying().Begin()
	if err != nil {
		return fmt.Errorf("begin repair: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	refuse := func(cause error) error { return refusal(gaps, steps, have, dirty, cause) }
	for _, step := range gaps {
		if !onlyAdds(step.sql) {
			return refuse(errors.New("running it now could delete data"))
		}
		if _, err := tx.Exec(step.sql); err != nil {
			return refuse(err)
		}
	}
	if len(gaps) > 0 {
		got, err := readSchema(tx, db.Dialect(), ownedTables(steps))
		if err != nil {
			return fmt.Errorf("read repaired schema: %w", err)
		}
		for i, step := range steps {
			isGap := slices.ContainsFunc(gaps, func(gap migrationStep) bool { return gap.version == step.version })
			if isGap && step.outcome(got, steps[i:]) != ran {
				return refuse(errors.New("running it now does not give the right schema"))
			}
		}
		// Migrations on SQLite copy whole tables with SELECT *.
		if db.Dialect() == "sqlite" {
			for table, columns := range steps[len(steps)-1].after.columns {
				if got.columns[table] != have.columns[table] && got.columns[table] != columns {
					return refuse(errors.New("running it now puts the columns in the wrong order"))
				}
			}
		}
	}
	if err := recordVersion(tx, version); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit repair: %w", err)
	}
	return nil
}

// AlteredParts lists what a migrated database lacks or has in another form than
// the migrations made it, such as "unique index idx_attendees_event_email".
// Somebody changed it by hand, and the app may not work as it should.
func AlteredParts(db DB) ([]string, error) {
	var version int
	err := db.QueryRowContext(context.Background(), "SELECT version FROM schema_migrations").Scan(&version)
	if err != nil {
		return nil, fmt.Errorf("read schema version: %w", err)
	}
	steps, err := stepsTo(db.Dialect(), version)
	if err != nil {
		return nil, err
	}
	have, err := readSchema(db.Underlying(), db.Dialect(), ownedTables(steps))
	if err != nil {
		return nil, fmt.Errorf("read schema: %w", err)
	}
	var altered []string
	for part, value := range steps[len(steps)-1].after.parts {
		if got, ok := have.parts[part]; !ok || got != value {
			altered = append(altered, part)
		}
	}
	slices.Sort(altered)
	return altered, nil
}

func refusal(skipped, steps []migrationStep, have schema, dirty bool, cause error) error {
	var names, missing []string
	for _, step := range skipped {
		names = append(names, step.name)
		later := steps[slices.IndexFunc(steps, func(s migrationStep) bool { return s.version == step.version }):]
		for _, part := range step.traces(later) {
			if !seen(part, have, later) {
				missing = append(missing, part)
			}
		}
	}
	msg := "the database is incomplete, so OpenRSVP did not start and changed nothing. " +
		"An earlier upgrade was interrupted or failed at " + strings.Join(names, ", ")
	if len(missing) > 0 {
		msg += " (missing: " + strings.Join(missing, ", ") + ")"
	}
	msg += ". It cannot be repaired automatically: %w. What to do: " +
		"1. Keep a copy of the database as it is now. " +
		"2. Restore the backup from before that upgrade and start this version: it does the whole upgrade again. " +
		"3. If you have no such backup, open an issue with this message at https://github.com/YannKr/OpenRSVP/issues"
	if !dirty {
		msg += ". Until then, the version you ran before still works with this database as it did"
	}
	return fmt.Errorf(msg, cause)
}

// recordVersion replaces the recorded version, inside the transaction that
// brings the schema to it.
func recordVersion(tx *sql.Tx, version int) error {
	query := "DELETE FROM schema_migrations;"
	if version != database.NilVersion {
		query += fmt.Sprintf(" INSERT INTO schema_migrations (version, dirty) VALUES (%d, FALSE);", version)
	}
	if _, err := tx.Exec(query); err != nil {
		return fmt.Errorf("record schema version %d: %w", version, err)
	}
	return nil
}

var (
	sqlComment = regexp.MustCompile(`(?m)--.*$`)
	addition   = regexp.MustCompile(`(?i)^(CREATE TABLE|CREATE (UNIQUE )?INDEX|ALTER TABLE \w+ (ADD (COLUMN|CONSTRAINT)|DROP CONSTRAINT))\s`)
)

// onlyAdds reports whether no statement of a migration can change a row.
func onlyAdds(migration string) bool {
	for statement := range strings.SplitSeq(sqlComment.ReplaceAllString(migration, ""), ";") {
		statement = strings.TrimSpace(statement)
		if statement != "" && !addition.MatchString(statement) {
			return false
		}
	}
	return true
}

type migrationStep struct {
	version int
	name    string
	sql     string // For the dialect of the database.
	before  schema
	after   schema
}

// migrationSteps returns every migration with the schema it leads to. That
// schema comes from running the SQLite migrations in memory. It holds for both
// databases, because schema contains only what they have in common.
func migrationSteps(dialect string) ([]migrationStep, error) {
	files, err := fs.Glob(migrationsFS, "migrations/sqlite/*.up.sql")
	if err != nil {
		return nil, err
	}
	memory, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		return nil, err
	}
	defer func() { _ = memory.Close() }()
	memory.SetMaxOpenConns(1) // Each connection would have its own database.

	var steps []migrationStep
	var before schema
	for _, file := range files {
		name := path.Base(file)
		number, _, _ := strings.Cut(name, "_")
		version, err := strconv.Atoi(number)
		if err != nil {
			return nil, fmt.Errorf("version of %s: %w", name, err)
		}
		forSQLite, err := migrationsFS.ReadFile(file)
		if err != nil {
			return nil, err
		}
		body, err := migrationsFS.ReadFile("migrations/" + dialect + "/" + name)
		if err != nil {
			return nil, err
		}
		if _, err := memory.Exec(string(forSQLite)); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		tables, err := tableNames(memory)
		if err != nil {
			return nil, err
		}
		after, err := readSchema(memory, "sqlite", tables)
		if err != nil {
			return nil, err
		}
		steps = append(steps, migrationStep{version, strings.TrimSuffix(name, ".up.sql"), string(body), before, after})
		before = after
	}
	return steps, nil
}

func tableNames(sqlite *sql.DB) ([]string, error) {
	rows, err := sqlite.Query("SELECT name FROM sqlite_master WHERE type = 'table'")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// stepsTo returns the migrations up to the version of a database.
func stepsTo(dialect string, version int) ([]migrationStep, error) {
	steps, err := migrationSteps(dialect)
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	last := slices.IndexFunc(steps, func(s migrationStep) bool { return s.version == version })
	if last < 0 {
		return nil, fmt.Errorf("the database is at migration %d, which this version of OpenRSVP does not have: a newer version has used it. "+
			"Start that newer version again, or restore the backup you made before you upgraded to it", version)
	}
	return steps[:last+1], nil
}

// ownedTables returns the tables the migrations create. Others are none of our
// business, and reading them can fail: SQLite knows the columns of a virtual
// table only with its module.
func ownedTables(steps []migrationStep) []string {
	tables := map[string]bool{}
	for _, step := range steps {
		for table := range step.after.columns {
			tables[table] = true
		}
	}
	return slices.Sorted(maps.Keys(tables))
}

type outcome int

const (
	ran outcome = iota
	didNotRun
	mayNotHaveRun // Or somebody dropped its unique indexes.
	unclear
)

// outcome tells from the schema whether this step ran. The later steps start
// with this one.
func (s migrationStep) outcome(have schema, later []migrationStep) outcome {
	traces := s.traces(later)
	absent := 0
	proof, indexesOnly := false, true
	for _, part := range traces {
		if seen(part, have, later) {
			continue
		}
		absent++
		// A dropped or changed CHECK says nothing, one that still has the values
		// from before this step does.
		got, ok := have.parts[part]
		old, existed := s.before.parts[part]
		proof = proof || strings.HasPrefix(part, "column ") || (ok && existed && got == old)
		indexesOnly = indexesOnly && strings.HasPrefix(part, "unique index ")
	}
	switch {
	case len(traces) > 0 && absent == 0:
		return ran
	case absent < len(traces) || len(traces) == 0:
		return unclear
	case proof:
		return didNotRun
	case indexesOnly:
		return mayNotHaveRun
	default:
		return unclear
	}
}

// traces returns the parts this step added or changed and that the last step
// still has. The later steps start with this one.
func (s migrationStep) traces(later []migrationStep) []string {
	var traces []string
	for part, value := range s.after.parts {
		old, existed := s.before.parts[part]
		_, kept := later[len(later)-1].after.parts[part]
		if kept && (!existed || old != value) {
			traces = append(traces, part)
		}
	}
	slices.Sort(traces)
	return traces
}

// seen reports whether have has a part as one of the later steps made it.
func seen(part string, have schema, later []migrationStep) bool {
	got, ok := have.parts[part]
	return ok && slices.ContainsFunc(later, func(s migrationStep) bool { return s.after.parts[part] == got })
}

// schema is what the app needs from its database. Ordinary indexes are not in
// it: without one the app is slower, but still right.
type schema struct {
	// parts has "column events.title", "unique index idx_name", and
	// "check events.status" with the allowed values.
	parts map[string]string
	// columns has the columns of each table in their order.
	columns map[string]string
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// Each query gets the tables to read. The check rows hold the whole definition:
// the CREATE TABLE statement on SQLite, one constraint on PostgreSQL.
var schemaQueries = map[string]string{
	"sqlite": `
		SELECT 'column', m.name, c.name, c.cid FROM sqlite_master m JOIN pragma_table_info(m.name) c
		WHERE m.type = 'table' AND m.name IN (%[1]s)
		UNION ALL SELECT 'check', name, sql, 0 FROM sqlite_master WHERE type = 'table' AND name IN (%[1]s)
		UNION ALL SELECT 'unique index', name, '', 0 FROM sqlite_master
		WHERE type = 'index' AND sql LIKE 'CREATE UNIQUE INDEX%%' AND tbl_name IN (%[1]s)
		ORDER BY 1, 2, 4`,
	// Views like pg_indexes describe every schema before they filter, and fail
	// when a table elsewhere disappears meanwhile.
	"postgres": `
		WITH owned AS (
			SELECT oid, relname::text AS name FROM pg_class WHERE relkind IN ('r', 'p') AND relname IN (%[1]s)
				AND relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())
		)
		SELECT 'column', t.name, a.attname::text, a.attnum::int FROM owned t JOIN pg_attribute a ON a.attrelid = t.oid
		WHERE a.attnum > 0 AND NOT a.attisdropped
		UNION ALL SELECT 'check', t.name, pg_get_constraintdef(c.oid), 0 FROM owned t JOIN pg_constraint c ON c.conrelid = t.oid
		WHERE c.contype = 'c'
		UNION ALL SELECT 'unique index', x.relname::text, '', 0 FROM owned t JOIN pg_index i ON i.indrelid = t.oid JOIN pg_class x ON x.oid = i.indexrelid
		WHERE i.indisunique AND i.indisvalid
		ORDER BY 1, 2, 4`,
}

// Only a check that lists the values of one column counts. PostgreSQL rewrites
// CHECK(status IN ('a','b')) as CHECK ((status = ANY (ARRAY['a'::text, 'b'::text]))),
// with more casts when the column is a varchar, and with a plain comparison when
// there is one value.
var (
	checkClauses = map[string]*regexp.Regexp{
		"sqlite":   regexp.MustCompile("(?i)CHECK\\s*\\(\\s*[\"`\\[]?(\\w+)[\"`\\]]?\\s+IN\\s*\\(([^)]*)\\)\\s*\\)"),
		"postgres": regexp.MustCompile(`^CHECK \(+"?(\w+)"?\)?(?:::[\w ]+)? = (?:ANY \(+ARRAY\[([^\]]*)\]\)?(?:::[\w ]+\[\])?|('[^']*'(?:::[\w ]+)?))\)+(?: NOT VALID)?$`),
	}
	quoted = regexp.MustCompile(`'[^']*'`)
)

func readSchema(q queryer, dialect string, tables []string) (schema, error) {
	// The names come from our own migrations.
	query := fmt.Sprintf(schemaQueries[dialect], "'"+strings.Join(tables, "', '")+"'")
	rows, err := q.QueryContext(context.Background(), query)
	if err != nil {
		return schema{}, err
	}
	defer func() { _ = rows.Close() }()

	s := schema{parts: map[string]string{}, columns: map[string]string{}}
	checks := map[string][]string{}
	for rows.Next() {
		var kind, name, detail string
		var position int
		if err := rows.Scan(&kind, &name, &detail, &position); err != nil {
			return schema{}, err
		}
		switch kind {
		case "column":
			s.parts["column "+name+"."+detail] = ""
			s.columns[name] += detail + " "
		case "check":
			for _, clause := range checkClauses[dialect].FindAllStringSubmatch(detail, -1) {
				part := "check " + name + "." + strings.ToLower(clause[1])
				values := quoted.FindAllString(strings.Join(clause[2:], ""), -1)
				// Several checks on a column allow what all of them allow.
				if others, ok := checks[part]; ok {
					values = slices.DeleteFunc(values, func(v string) bool { return !slices.Contains(others, v) })
				}
				checks[part] = values
			}
		default:
			s.parts[kind+" "+name] = ""
		}
	}
	for part, values := range checks {
		slices.Sort(values)
		s.parts[part] = strings.Join(slices.Compact(values), ",")
	}
	return s, rows.Err()
}
