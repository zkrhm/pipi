package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/ws"
)

const workSession = "de055402-70fa-4164-a5a8-fe74e4dcd0f5"

// do sends one request with the given Host; body may be empty.
func do(t *testing.T, h http.Handler, method, target, host, ctype, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = host
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(b)
}

// workFixture is a serve root whose phl/dirjen project holds a transcript root with the
// workSession transcript (empty for now).
type workFixture struct {
	root, transcripts, project string
}

func newWorkFixture(t *testing.T) workFixture {
	t.Helper()
	f := workFixture{root: serveRoot(t)}
	f.project = filepath.Join(f.root, "phl", "dirjen")
	f.transcripts = filepath.Join(t.TempDir(), "projects")
	writeFile(t, filepath.Join(f.transcripts, "-home-x-pipi", workSession+".jsonl"), "")
	return f
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// appendLine adds one transcript line stamped now, so it falls inside a span that is open.
func (f workFixture) appendLine(t *testing.T) {
	t.Helper()
	line := `{"type":"user","timestamp":"` + time.Now().UTC().Format(time.RFC3339Nano) +
		`","message":{"role":"user"}}` + "\n"
	p := filepath.Join(f.transcripts, "-home-x-pipi", workSession+".jsonl")
	b, _ := os.ReadFile(p)
	writeFile(t, p, string(b)+line)
}

func (f workFixture) handler() http.Handler {
	return handlerWith(f.root, "", []string{f.transcripts})
}

func (f workFixture) post(t *testing.T, body string) (int, string) {
	return do(t, f.handler(), "POST", "/_pipi/work", "127.0.0.1:8080", "application/json", body)
}

func startBody(card, session string) string {
	return `{"workspace":"phl","site":"dirjen","id":"` + card + `","action":"start","session":"` + session + `"}`
}

func stopBody(card, session string) string {
	return `{"workspace":"phl","site":"dirjen","id":"` + card + `","action":"stop","session":"` + session + `"}`
}

func TestWorkStartStopLogsAndShowsOnCard(t *testing.T) {
	f := newWorkFixture(t)
	if code, body := f.post(t, startBody("PBPH-A44", workSession)); code != 200 {
		t.Fatalf("start: %d %s", code, body)
	}
	f.appendLine(t)
	if code, body := f.post(t, stopBody("PBPH-A44", workSession)); code != 200 {
		t.Fatalf("stop: %d %s", code, body)
	}
	recs := readLines(t, filepath.Join(f.project, "metrics.jsonl"))
	if len(recs) != 1 || !strings.Contains(recs[0], `"card":"PBPH-A44"`) || !strings.Contains(recs[0], `"active_ms":`) || strings.Contains(recs[0], "tokens") {
		t.Fatalf("log = %q", recs)
	}

	code, body := do(t, f.handler(), "GET", "/_pipi/metrics?workspace=phl&site=dirjen&id=PBPH-A44", "localhost", "", "")
	if code != 200 {
		t.Fatalf("metrics: %d %s", code, body)
	}
	var sum struct {
		Spans    int   `json:"spans"`
		Open     bool  `json:"open"`
		ActiveMS int64 `json:"active_ms"`
	}
	if err := json.Unmarshal([]byte(body), &sum); err != nil {
		t.Fatal(err)
	}
	if sum.Spans != 1 || sum.Open {
		t.Errorf("summary = %+v", sum)
	}

	_, page := get(t, f.handler(), "/phl/dirjen/pbph.html")
	if !strings.Contains(page, `<p class="work">`) || !strings.Contains(page, " active") || !strings.Contains(page, ".work{") {
		t.Errorf("page has no work line")
	}
}

func TestWorkStartAutoClosesOtherCard(t *testing.T) {
	f := newWorkFixture(t)
	f.post(t, startBody("PBPH-A44", workSession))
	f.appendLine(t)
	code, body := f.post(t, startBody("PBPH-A53", workSession))
	if code != 200 || !strings.Contains(body, `"closed":[{`) || !strings.Contains(body, `"card":"PBPH-A44"`) {
		t.Fatalf("switch: %d %s", code, body)
	}
	if recs := readLines(t, filepath.Join(f.project, "metrics.jsonl")); len(recs) != 1 {
		t.Fatalf("log after switch = %q", recs)
	}
	_, page := do(t, f.handler(), "GET", "/_pipi/metrics?workspace=phl&site=dirjen&id=PBPH-A53", "localhost", "", "")
	if !strings.Contains(page, `"open":true`) {
		t.Errorf("new card not open: %s", page)
	}
	// stop on the card that was closed by the switch is refused
	if code, _ := f.post(t, stopBody("PBPH-A44", workSession)); code != 409 {
		t.Errorf("stop closed card = %d, want 409", code)
	}
}

func TestWorkErrorCodes(t *testing.T) {
	f := newWorkFixture(t)
	other := "00000000-0000-4000-8000-000000000000"
	cases := []struct {
		name, method, host, ctype, body string
		want                            int
	}{
		{"get not allowed", "GET", "localhost", "", "", 405},
		{"foreign host", "POST", "evil.example", "application/json", startBody("PBPH-A44", workSession), 403},
		{"not json", "POST", "localhost", "text/plain", startBody("PBPH-A44", workSession), 403},
		{"bad body", "POST", "localhost", "application/json", "{not json", 400},
		{"no card", "POST", "localhost", "application/json", `{"workspace":"phl","site":"dirjen","action":"start","session":"` + workSession + `"}`, 400},
		{"bad action", "POST", "localhost", "application/json", `{"workspace":"phl","site":"dirjen","id":"PBPH-A44","action":"pause","session":"` + workSession + `"}`, 400},
		{"session not uuid", "POST", "localhost", "application/json", startBody("PBPH-A44", "../../etc/passwd"), 400},
		{"unknown workspace", "POST", "localhost", "application/json", `{"workspace":"nope","site":"dirjen","id":"PBPH-A44","action":"start","session":"` + workSession + `"}`, 404},
		{"unknown site", "POST", "localhost", "application/json", `{"workspace":"phl","site":"nope","id":"PBPH-A44","action":"start","session":"` + workSession + `"}`, 404},
		{"unknown card", "POST", "localhost", "application/json", startBody("PBPH-ZZZ", workSession), 404},
		{"no transcript", "POST", "localhost", "application/json", startBody("PBPH-A44", other), 404},
		{"stop without start", "POST", "localhost", "application/json", stopBody("PBPH-A44", workSession), 409},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if code, body := do(t, f.handler(), c.method, "/_pipi/work", c.host, c.ctype, c.body); code != c.want {
				t.Errorf("%d, want %d: %s", code, c.want, body)
			}
		})
	}

	// the metrics read: the same host rule, and its three parameters are required
	if code, _ := do(t, f.handler(), "GET", "/_pipi/metrics?workspace=phl&site=dirjen&id=PBPH-A44", "evil.example", "", ""); code != 403 {
		t.Errorf("metrics foreign host = %d", code)
	}
	if code, _ := do(t, f.handler(), "GET", "/_pipi/metrics?workspace=phl&site=dirjen", "localhost", "", ""); code != 400 {
		t.Errorf("metrics no id = %d", code)
	}
	if code, _ := do(t, f.handler(), "GET", "/_pipi/metrics?workspace=phl&site=dirjen&id=PBPH-ZZZ", "localhost", "", ""); code != 404 {
		t.Errorf("metrics unknown card = %d", code)
	}
	if code, _ := do(t, f.handler(), "POST", "/_pipi/metrics", "localhost", "", ""); code != 405 {
		t.Errorf("metrics POST = %d", code)
	}
}

// The client names a session, a workspace, a site and a card, never a path: names that
// would reach outside the served folders are refused, and nothing is written outside.
func TestWorkClientCannotInjectPath(t *testing.T) {
	f := newWorkFixture(t)
	outside := filepath.Join(t.TempDir(), "metrics.jsonl")
	for _, body := range []string{
		`{"workspace":"../phl","site":"dirjen","id":"PBPH-A44","action":"start","session":"` + workSession + `"}`,
		`{"workspace":"phl","site":"../../dirjen","id":"PBPH-A44","action":"start","session":"` + workSession + `"}`,
		`{"workspace":"phl","site":"dirjen","id":"../../../x","action":"start","session":"` + workSession + `"}`,
		`{"workspace":"phl","site":"dirjen","id":"PBPH-A44","action":"start","session":"../../` + filepath.Base(outside) + `"}`,
	} {
		if code, _ := f.post(t, body); code == 200 {
			t.Errorf("accepted %s", body)
		}
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("a file was written outside the served folders")
	}
	if _, err := os.Stat(filepath.Join(f.project, "metrics.open.json")); err == nil {
		t.Error("a span was opened by a refused request")
	}
}

// A project with no metrics log renders with no work data at all, and a card
// without a span gets no line.
func TestWorkPageUnchangedWithoutMetrics(t *testing.T) {
	plain := serveRoot(t)
	code, page := get(t, handler(plain, ""), "/phl/dirjen/pbph.html")
	if code != 200 || strings.Contains(page, `class="work"`) || strings.Contains(page, ".work{") {
		t.Fatal("page without metrics has work markup")
	}
}

func TestWorkFilesPassPipiCheck(t *testing.T) {
	f := newWorkFixture(t)
	_, diags := ws.Load(filepath.Join(f.root, "phl"))
	before := len(diags)
	f.post(t, startBody("PBPH-A44", workSession))
	f.appendLine(t)
	f.post(t, stopBody("PBPH-A44", workSession))
	f.post(t, startBody("PBPH-A53", workSession))
	if _, err := os.Stat(filepath.Join(f.project, "metrics.jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.project, "metrics.open.json")); err != nil {
		t.Fatal(err)
	}
	_, after := ws.Load(filepath.Join(f.root, "phl"))
	if len(after) != before {
		t.Errorf("check problems: %d -> %d: %v", before, len(after), after)
	}

	// a file that does not parse is a metrics diagnostic, not a silent drop of the work lines
	for _, c := range []struct{ name, path, body string }{
		{"log", filepath.Join("dirjen", "metrics.jsonl"), "{not json\n"},
		{"state", filepath.Join("dirjen", "metrics.open.json"), "[oops"},
	} {
		g := newWorkFixture(t)
		writeFile(t, filepath.Join(g.root, "phl", c.path), c.body)
		_, diags := ws.Load(filepath.Join(g.root, "phl"))
		found := false
		for _, d := range diags {
			found = found || d.Code == diag.Metrics
		}
		if !found {
			t.Errorf("%s: corrupt file not reported: %v", c.name, diags)
		}
	}
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}
