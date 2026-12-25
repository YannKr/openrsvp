package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	_ "github.com/lib/pq"

	"github.com/yannkr/openrsvp/tests/replay/play"
)

// bench holds the two versions, each built with the player inside.
type bench struct {
	old, new *version // old is nil when only the rules are checked
	jobs     int
	postgres string
	scratch  string
	count    atomic.Int64
}

type version struct {
	name, program string
	empty         string // a database without parties, so that not every party waits for the migrations
}

// The part of the web app that the server changes: it puts the link preview of an
// invitation in the head of this page.
const page = "<!doctype html>\n<html>\n\t<head>\n\t\t<title>OpenRSVP</title>\n\t\t<meta name=\"description\" content=\"RSVP\" />\n\t</head>\n\t<body></body>\n</html>\n"

func (b *bench) build(work, old, new string) error {
	names := map[string]**version{"new": &b.new}
	if old != "" {
		names["old"] = &b.old
	}
	for side, to := range names {
		name := map[string]string{"old": old, "new": new}[side]
		v, err := b.buildOne(filepath.Join(work, side), name)
		if err != nil {
			return fmt.Errorf("build %s: %w", name, err)
		}
		*to = v
	}
	return nil
}

func (b *bench) buildOne(dir, name string) (*version, error) {
	if err := os.RemoveAll(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "tests/replay"), 0o755); err != nil {
		return nil, err
	}
	if info, err := os.Stat(name); err == nil && info.IsDir() {
		if err := run(name, "cp", "-r", "go.mod", "go.sum", "internal", dir); err != nil {
			return nil, err
		}
	} else if err := run(".", "sh", "-c", `git archive "$1" go.mod go.sum internal | tar x -C "$2"`, "sh", name, dir); err != nil {
		return nil, err
	}
	// The player is always the one from here.
	if err := run(".", "cp", "-r", "tests/replay/play", filepath.Join(dir, "tests/replay")); err != nil {
		return nil, err
	}
	shim, err := os.ReadFile("internal/server/replay_test.go")
	if err != nil {
		return nil, err
	}
	if server, err := os.ReadFile(filepath.Join(dir, "internal/server/server.go")); err != nil {
		return nil, err
	} else if !bytes.Contains(server, []byte("notifService.Start()")) {
		var kept []string
		for _, line := range strings.Split(string(shim), "\n") {
			if !strings.HasSuffix(line, "// v1.8.6 and later") {
				kept = append(kept, line)
			}
		}
		shim = []byte(strings.Join(kept, "\n"))
	}
	frontend := filepath.Join(dir, "internal/server/frontend")
	_ = os.RemoveAll(frontend)
	if err := os.MkdirAll(frontend, 0o755); err != nil {
		return nil, err
	}
	for file, content := range map[string][]byte{
		filepath.Join(dir, "internal/server/replay_test.go"): shim,
		filepath.Join(frontend, "index.html"):                []byte(page),
		filepath.Join(frontend, "200.html"):                  []byte(page),
	} {
		if err := os.WriteFile(file, content, 0o644); err != nil {
			return nil, err
		}
	}
	v := &version{name: name, program: dir + ".test"}
	if err := run(dir, "go", "test", "-c", "-trimpath", "-o", v.program, "./internal/server"); err != nil {
		return nil, err
	}
	empty := filepath.Join(b.scratch, filepath.Base(dir)+".db")
	if b.postgres == "" {
		if _, err := b.play(v, &play.Party{Start: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}, empty); err != nil {
			return nil, err
		}
		v.empty = empty
	}
	return v, nil
}

func run(dir, name string, args ...string) error {
	c := exec.Command(name, args...)
	c.Dir = dir
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w\n%s", name, err, out)
	}
	return nil
}

// play plays one party in a process of its own and returns what was noticed.
func (b *bench) play(v *version, party *play.Party, keep string) ([]play.Note, error) {
	dir := filepath.Join(b.scratch, fmt.Sprint(b.count.Add(1)))
	if err := os.MkdirAll(filepath.Join(dir, "uploads"), 0o755); err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	raw, err := json.Marshal(party)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, "party.json"), raw, 0o644); err != nil {
		return nil, err
	}

	driver, dsn := "sqlite", filepath.Join(dir, "party.db")
	if b.postgres != "" {
		schema := "replay_" + filepath.Base(b.scratch)[len("replay-"):] + "_" + filepath.Base(dir)
		admin, err := sql.Open("postgres", b.postgres)
		if err != nil {
			return nil, err
		}
		defer func() { _, _ = admin.Exec("DROP SCHEMA " + schema + " CASCADE"); _ = admin.Close() }()
		if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
			return nil, err
		}
		driver, dsn = "postgres", b.postgres+"&options=-c%20search_path%3D"+schema
	}
	for _, part := range []string{"", "-wal"} {
		if v.empty == "" {
			break
		}
		if content, err := os.ReadFile(v.empty + part); err == nil {
			if err := os.WriteFile(dsn+part, content, 0o644); err != nil {
				return nil, err
			}
		}
	}

	c := exec.Command(v.program, "-test.run=^TestReplay$", "-test.timeout=2m")
	c.Dir = dir
	c.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "TZ=UTC", "GOMAXPROCS=1", "GOGC=400",
		"REPLAY_PARTY=party.json", "REPLAY_NOTES=notes.json", "ENV=development", "DB_DRIVER=" + driver, "DB_DSN=" + dsn, "UPLOADS_DIR=" + filepath.Join(dir, "uploads"),
		"BASE_URL=http://localhost:8080", "SMTP_HOST=127.0.0.1", "SMTP_FROM=OpenRSVP <noreply@replay.example>", "ADMIN_EMAILS=ann@hosts.example"}
	out, err := c.CombinedOutput()
	if err != nil {
		if len(out) > 6000 {
			out = out[len(out)-6000:]
		}
		return nil, fmt.Errorf("%s stopped in the middle of the party: %w\n%s", v.name, err, out)
	}
	if keep != "" {
		for _, part := range []string{"", "-wal"} {
			if content, err := os.ReadFile(dsn + part); err == nil {
				if err := os.WriteFile(keep+part, content, 0o644); err != nil {
					return nil, err
				}
			}
		}
	}
	raw, err = os.ReadFile(filepath.Join(dir, "notes.json"))
	if err != nil {
		return nil, err
	}
	var notes []play.Note
	return notes, json.Unmarshal(raw, &notes)
}
