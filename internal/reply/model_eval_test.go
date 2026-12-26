package reply

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// paid keeps every answer on disk, so that scoring again costs nothing, and
// stops when the money is spent.
type paid struct {
	dir   string
	mu    *sync.Mutex
	spent *float64
	limit float64
}

func (p paid) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	file := filepath.Join(p.dir, fmt.Sprintf("%x.json", sha256.Sum256(body)))
	answer := func(b []byte) *http.Response {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b)), Request: req}
	}
	if b, err := os.ReadFile(file); err == nil {
		return answer(b), nil
	}
	p.mu.Lock()
	over := *p.spent >= p.limit
	p.mu.Unlock()
	if over {
		return nil, fmt.Errorf("the money is spent")
	}
	var last string
	for range 3 {
		again := req.Clone(req.Context())
		again.Body = io.NopCloser(bytes.NewReader(body))
		resp, err := http.DefaultTransport.RoundTrip(again)
		if err != nil {
			last = err.Error()
			continue
		}
		b, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			last = err.Error()
			continue
		}
		var out struct {
			Usage struct {
				Cost float64 `json:"cost"`
			} `json:"usage"`
			Error any `json:"error"`
		}
		_ = json.Unmarshal(b, &out)
		p.mu.Lock()
		*p.spent += out.Usage.Cost
		p.mu.Unlock()
		if resp.StatusCode == 400 || resp.StatusCode == 422 {
			resp.Body = io.NopCloser(bytes.NewReader(b))
			fmt.Printf("status %d: %.300s\n", resp.StatusCode, b)
			return resp, nil
		}
		if resp.StatusCode != 200 || out.Error != nil {
			last = fmt.Sprintf("status %d %.200s", resp.StatusCode, b)
			continue
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			return nil, err
		}
		return answer(b), nil
	}
	return nil, fmt.Errorf("gave up: %s", last)
}

// TestModelOnMadeUpReplies scores a real language model the way the service uses
// it, with the settings of the server. It costs money, so it runs only when asked:
//
//	REPLY_MODEL_PROVIDER=openai REPLY_MODEL_URL=http://localhost:11434/v1 REPLY_MODEL_KEY= \
//		MODEL=name go test -run ModelOnMadeUp -v ./internal/reply
//
// MODEL_SETS names other files of testdata, MODEL_CACHE a directory that keeps
// the answers, and MODEL_LIMIT the dollars to spend, for services that say what a
// request cost. MODEL_QUIET prints only totals.
func TestModelOnMadeUpReplies(t *testing.T) {
	name := os.Getenv("MODEL")
	if name == "" {
		t.Skip("set MODEL")
	}
	setting := func(name, otherwise string) string {
		if v := os.Getenv(name); v != "" {
			return v
		}
		return otherwise
	}
	limit, err := strconv.ParseFloat(setting("MODEL_LIMIT", "1"), 64)
	require.NoError(t, err)
	dir := filepath.Join(setting("MODEL_CACHE", t.TempDir()), strings.ReplaceAll(name, "/", "_"))
	require.NoError(t, os.MkdirAll(dir, 0o700))
	m, err := NewModel(setting("REPLY_MODEL_PROVIDER", "openai"), os.Getenv("REPLY_MODEL_URL"), name, os.Getenv("REPLY_MODEL_KEY"))
	require.NoError(t, err)
	var mu sync.Mutex
	var spent float64
	m.client.Transport = paid{dir, &mu, &spent, limit}

	for _, file := range strings.Split(setting("MODEL_SETS", "blind.txt,blind2.txt"), ",") {
		cases := loadMadeUp(t, file)
		type both struct{ raw, final *Reading }
		readings := make([]both, len(cases))
		errs := make([]error, len(cases))
		var wg sync.WaitGroup
		slots := make(chan struct{}, 6)
		for i, c := range cases {
			wg.Add(1)
			go func() {
				defer wg.Done()
				slots <- struct{}{}
				defer func() { <-slots }()
				mail, err := parseMail(asMail(c))
				if err != nil {
					errs[i] = err
					return
				}
				req := Request{Text: mail.Text, GuestName: "Anna Berg"}
				plain, _ := Builtin{}.Read(context.Background(), req)
				raw, err := m.Read(context.Background(), req)
				if err != nil {
					errs[i] = err
					readings[i] = both{plain, plain} // as the service does
					return
				}
				final := *raw
				final.Unclear = slices.Clone(raw.Unclear)
				final.check(plain, req.Text)
				readings[i] = both{raw, &final}
			}()
		}
		wg.Wait()
		failed := 0
		for i, err := range errs {
			if err != nil {
				failed++
				t.Log("no answer:", cases[i].line, err)
			}
		}
		show := func(stage string, pick func(both) *Reading) {
			at, stray, kept := 0, 0, 0
			alone, aloneRight, numbered, exact, zero, unsaid, invented := 0, 0, 0, 0, 0, 0, 0
			s := evaluateWith(t, cases, func(Request) *Reading { at++; return pick(readings[at-1]) }, func(c madeUp, r *Reading, note string) {
				if c.status == "" && r.Status == "" {
					kept++
				}
				if c.status == "" {
					stray++
				}
				switch {
				case c.total > 1:
					numbered++
					switch r.Total {
					case c.total:
						exact++
					case 0:
						zero++
					}
				case c.unknownTotal:
					unsaid++
					if r.Total > 0 {
						invented++
					}
				case c.status == "attending":
					alone++
					if r.Total == 1 {
						aloneRight++
					}
				}
				if os.Getenv("MODEL_QUIET") != "" {
					return
				}
				if strings.Contains(note, "WRONG") || strings.Contains(note, "MISSED") || note == "empty" && c.status != "" {
					t.Logf("%s %s %3d %-34s %q -> %s %d %v", stage, c.language, c.line, note, c.text, r.Status, r.Total, r.Unclear)
				}
			})
			t.Logf("NUMBER %s %s %s: of %d parties of 2 or more %d exact, %d left empty; of %d alone %d exact; made up for %d of %d without a number", name, file, stage, numbered, exact, zero, alone, aloneRight, invented, unsaid)
			t.Logf("RESULT %s %s %s: answered %d of %d right, left open %d of %d rightly, failed calls %d; %s", name, file, stage, s.right, len(cases)-stray, kept, stray, failed, s)
		}
		show("raw", func(b both) *Reading { return b.raw })
		show("final", func(b both) *Reading { return b.final })
	}
	t.Logf("SPENT %s %.4f", name, spent)
}
