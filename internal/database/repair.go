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

// repairSchema makes the schema match the recorded version, or returns an error
// that tells the operator what to do. It changes nothing when it returns one.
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

	steps, err := migrationSteps(db.Dialect())
	if err != nil {
		return fmt.Errorf("read migrations: %w", err)
	}
	last := slices.IndexFunc(steps, func(s migrationStep) bool { return s.version == version })
	if last < 0 {
		return fmt.Errorf("the database is at migration %d, which this version of OpenRSVP does not have: a newer version has used it. "+
			"Start that newer version again, or restore the backup you made before you upgraded to it", version)
	}
	steps = steps[:last+1]

	have, err := readSchema(db.Underlying(), db.Dialect())
	if err != nil {
		return fmt.Errorf("read schema: %w", err)
	}
	missing := steps[last].after.missingFrom(have)
	if len(missing) == 0 && !dirty {
		return nil
	}

	refuse := func(steps []migrationStep, cause error) error {
		return refusal(steps, missing, dirty, cause)
	}
	if len(missing) == 0 && len(steps[last].traces(steps)) == 0 {
		return refuse(steps[last:], errors.New("it is not visible in the schema whether the migration ran"))
	}

	var skipped []migrationStep
	for i, step := range steps {
		traces := step.traces(steps[i:])
		absent := 0
		for _, seen := range traces {
			if !seen(have) {
				absent++
			}
		}
		if absent == 0 {
			continue
		}
		skipped = append(skipped, step)
		if absent < len(traces) {
			return refuse(skipped, errors.New("only a part of the migration is there"))
		}
	}

	// When nothing ran after the skipped migrations, the database is exactly
	// where it was before them, and the normal upgrade continues from there.
	gaps := skipped
	for len(gaps) > 0 && gaps[len(gaps)-1].version == steps[last].version {
		gaps = gaps[:len(gaps)-1]
		last--
	}
	version = database.NilVersion
	if last >= 0 {
		version = steps[last].version
	}

	// Others ran after the rest. Those are safe to add late only when they
	// cannot touch a row, and when the result is what it should have been.
	tx, err := db.Underlying().Begin()
	if err != nil {
		return fmt.Errorf("begin repair: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, step := range gaps {
		if !onlyAdds(step.sql) {
			return refuse(gaps, errors.New("running it now could delete data"))
		}
		if _, err := tx.Exec(step.sql); err != nil {
			return refuse(gaps, err)
		}
	}
	if len(gaps) > 0 {
		got, err := readSchema(tx, db.Dialect())
		if err != nil {
			return fmt.Errorf("read repaired schema: %w", err)
		}
		want := steps[last].after
		if len(want.missingFrom(got)) > 0 {
			return refuse(gaps, errors.New("running it now does not give the right schema"))
		}
		// Migrations on SQLite copy whole tables with SELECT *.
		if db.Dialect() == "sqlite" && !maps.Equal(want.columns, got.columns) {
			return refuse(gaps, errors.New("running it now puts the columns in the wrong order"))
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

func refusal(steps []migrationStep, missing []string, dirty bool, cause error) error {
	var names []string
	for _, step := range steps {
		names = append(names, step.name)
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
		after, err := readSchema(memory, "sqlite")
		if err != nil {
			return nil, err
		}
		steps = append(steps, migrationStep{version, strings.TrimSuffix(name, ".up.sql"), string(body), before, after})
		before = after
	}
	return steps, nil
}

// traces returns a check for each thing this step added or changed and that the
// last of the given steps still has. A check also accepts what a later step made
// of it. The steps start with this one.
func (s migrationStep) traces(steps []migrationStep) []func(have schema) bool {
	var traces []func(schema) bool
	for part, value := range s.after.parts {
		if old, ok := s.before.parts[part]; ok && old == value {
			continue
		}
		if _, ok := steps[len(steps)-1].after.parts[part]; !ok {
			continue
		}
		traces = append(traces, func(have schema) bool {
			got, ok := have.parts[part]
			return ok && slices.ContainsFunc(steps, func(later migrationStep) bool {
				return later.after.parts[part] == got
			})
		})
	}
	return traces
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

// missingFrom returns the parts of s that are not the same in have.
func (s schema) missingFrom(have schema) []string {
	var missing []string
	for part, value := range s.parts {
		if got, ok := have.parts[part]; !ok || got != value {
			missing = append(missing, part)
		}
	}
	slices.Sort(missing)
	return missing
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// The check rows hold the whole definition: the CREATE TABLE statement on
// SQLite, one constraint on PostgreSQL.
var schemaQueries = map[string]string{
	"sqlite": `
		SELECT 'column', m.name, c.name, c.cid FROM sqlite_master m JOIN pragma_table_info(m.name) c
		WHERE m.type = 'table' AND m.name <> 'schema_migrations'
		UNION ALL SELECT 'check', name, sql, 0 FROM sqlite_master WHERE type = 'table' AND name <> 'schema_migrations'
		UNION ALL SELECT 'unique index', name, '', 0 FROM sqlite_master WHERE type = 'index' AND sql LIKE 'CREATE UNIQUE INDEX%'
		ORDER BY 1, 2, 4`,
	// Views like pg_indexes describe every schema before they filter, and fail
	// when a table elsewhere disappears meanwhile.
	"postgres": `
		SELECT 'column', t.relname::text, a.attname::text, a.attnum::int FROM pg_class t JOIN pg_attribute a ON a.attrelid = t.oid
		WHERE t.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema()) AND t.relkind IN ('r', 'p') AND t.relname <> 'schema_migrations'
			AND a.attnum > 0 AND NOT a.attisdropped
		UNION ALL SELECT 'check', t.relname::text, pg_get_constraintdef(c.oid), 0 FROM pg_constraint c JOIN pg_class t ON t.oid = c.conrelid
		WHERE c.contype = 'c' AND c.connamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema())
		UNION ALL SELECT 'unique index', t.relname::text, '', 0 FROM pg_class t JOIN pg_index i ON i.indexrelid = t.oid
		WHERE t.relnamespace = (SELECT oid FROM pg_namespace WHERE nspname = current_schema()) AND i.indisunique AND i.indisvalid
		ORDER BY 1, 2, 4`,
}

// PostgreSQL rewrites CHECK(status IN ('a','b')) as
// CHECK ((status = ANY (ARRAY['a'::text, 'b'::text]))).
var (
	checkClauses = map[string]*regexp.Regexp{
		"sqlite":   regexp.MustCompile(`CHECK\s*\(\s*(\w+)\s+IN\s*\(([^)]*)\)\s*\)`),
		"postgres": regexp.MustCompile(`^CHECK \(+(\w+)\)? = (.*)$`),
	}
	quoted = regexp.MustCompile(`'[^']*'`)
)

func readSchema(q queryer, dialect string) (schema, error) {
	rows, err := q.QueryContext(context.Background(), schemaQueries[dialect])
	if err != nil {
		return schema{}, err
	}
	defer func() { _ = rows.Close() }()

	s := schema{parts: map[string]string{}, columns: map[string]string{}}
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
				values := quoted.FindAllString(clause[2], -1)
				slices.Sort(values)
				s.parts["check "+name+"."+clause[1]] = strings.Join(values, ",")
			}
		default:
			s.parts[kind+" "+name] = ""
		}
	}
	return s, rows.Err()
}
