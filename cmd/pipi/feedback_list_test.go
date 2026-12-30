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
)

// feedbackRoot is serveRoot with one stamped item on a card of phl (dirjen) and one on
// a card of ops (kpi), so the list spans two workspaces. The dirjen-slice fixture adds
// an open item on PBPH-A43 at 2026-12-04 09:15 and a resolved one at 2026-11-28 16:40.
func feedbackRoot(t *testing.T) string {
	t.Helper()
	root := serveRoot(t)
	appendCard(t, filepath.Join(root, "phl", "dirjen", "pbph", "items", "PBPH-A44.md"),
		"\n## Feedback\n\n- [ ] 2026-12-05 08:00 · Dari phl.\n")
	appendCard(t, filepath.Join(root, "ops", "kpi", "items", "KPI-T1.md"),
		"\n## Feedback\n\n- [ ] 2026-12-03 17:00 · Dari ops.\n")
	return root
}

func appendCard(t *testing.T, path, text string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, text...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// listAt sends one GET to the feedback endpoint of h, addressed to host.
func listAt(t *testing.T, h http.Handler, host, query string) (int, string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/_pipi/feedback"+query, nil)
	req.Host = host
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(b)
}

// listed is the JSON of GET /_pipi/feedback.
type listed struct {
	Count    int `json:"count"`
	Feedback []struct {
		Workspace string `json:"workspace"`
		URL       string `json:"url"`
		ID        string `json:"id"`
		Site      string `json:"site"`
		At        string `json:"at"`
		Done      bool   `json:"done"`
	} `json:"feedback"`
}

func decodeList(t *testing.T, body string) listed {
	t.Helper()
	var got listed
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, body)
	}
	if got.Count != len(got.Feedback) {
		t.Errorf("count %d for %d items", got.Count, len(got.Feedback))
	}
	return got
}

// stampsOf is "at workspace/id" for each listed item, in order.
func stampsOf(got listed) string {
	var out []string
	for _, it := range got.Feedback {
		out = append(out, it.At+" "+it.Workspace+"/"+it.ID)
	}
	return strings.Join(out, ", ")
}

func TestFeedbackListAcrossWorkspaces(t *testing.T) {
	root := feedbackRoot(t)
	h := handler(root, "")
	code, body := listAt(t, h, "127.0.0.1:8080", "")
	if code != 200 {
		t.Fatalf("list: %d\n%s", code, body)
	}
	got := decodeList(t, body)
	want := "2026-12-05 08:00 phl/PBPH-A44, 2026-12-04 09:15 phl/PBPH-A43, 2026-12-03 17:00 ops/KPI-T1"
	if s := stampsOf(got); s != want {
		t.Errorf("order:\n%s\nwant\n%s", s, want)
	}
	// Each URL is the page of its card, and the card's anchor is on that page.
	for _, it := range got.Feedback {
		path, anchor, _ := strings.Cut(it.URL, "#")
		pcode, page := get(t, h, path)
		if pcode != 200 || !strings.Contains(page, `id="`+anchor+`"`) {
			t.Errorf("url %s: %d, anchor %s not on the page", it.URL, pcode, anchor)
		}
	}
	if got.Feedback[0].URL != "/phl/dirjen/pbph.html#w-pbph-a44" || got.Feedback[2].URL != "/ops/kpi/index.html#w-kpi-t1" {
		t.Errorf("urls: %q %q", got.Feedback[0].URL, got.Feedback[2].URL)
	}
	// A workspace with no feedback still answers, with an empty list and not null.
	if code, body := listAt(t, h, "127.0.0.1:8080", "?workspace=finance"); code != 200 || !strings.Contains(body, `"feedback":[]`) {
		t.Errorf("empty workspace: %d %s", code, body)
	}
}

func TestFeedbackListFilters(t *testing.T) {
	root := feedbackRoot(t)
	h := handler(root, "")
	cases := []struct {
		query string
		code  int
		want  string // stampsOf, or the error text when code is not 200
	}{
		{"?workspace=ops", 200, "2026-12-03 17:00 ops/KPI-T1"},
		{"?workspace=phl&site=dirjen", 200, "2026-12-05 08:00 phl/PBPH-A44, 2026-12-04 09:15 phl/PBPH-A43"},
		{"?site=kpi", 200, "2026-12-03 17:00 ops/KPI-T1"},
		{"?since=2026-12-04", 200, "2026-12-05 08:00 phl/PBPH-A44, 2026-12-04 09:15 phl/PBPH-A43"},
		{"?since=2026-12-04%2009:15", 200, "2026-12-05 08:00 phl/PBPH-A44, 2026-12-04 09:15 phl/PBPH-A43"},
		{"?since=2026-12-04%2009:16", 200, "2026-12-05 08:00 phl/PBPH-A44"},
		{"?all=1", 200, "2026-12-05 08:00 phl/PBPH-A44, 2026-12-04 09:15 phl/PBPH-A43, 2026-12-03 17:00 ops/KPI-T1, 2026-11-28 16:40 phl/PBPH-A43"},
		{"?all=1&since=2026-11-28", 200, "2026-12-05 08:00 phl/PBPH-A44, 2026-12-04 09:15 phl/PBPH-A43, 2026-12-03 17:00 ops/KPI-T1, 2026-11-28 16:40 phl/PBPH-A43"},
		{"?limit=1", 200, "2026-12-05 08:00 phl/PBPH-A44"},
		{"?limit=2&workspace=phl", 200, "2026-12-05 08:00 phl/PBPH-A44, 2026-12-04 09:15 phl/PBPH-A43"},
		{"?limit=50", 200, "2026-12-05 08:00 phl/PBPH-A44, 2026-12-04 09:15 phl/PBPH-A43, 2026-12-03 17:00 ops/KPI-T1"},
		{"?workspace=nope", 404, "no workspace"},
		{"?site=nope", 404, "no site"},
		{"?workspace=ops&site=dirjen", 404, "no site"},
		{"?since=2026-12-04T09:15", 400, "since"},
		{"?since=04-12-2026", 400, "since"},
		{"?since=2026-02-30", 400, "since"},
		{"?all=maybe", 400, "all"},
		{"?limit=0", 200, "2026-12-05 08:00 phl/PBPH-A44, 2026-12-04 09:15 phl/PBPH-A43, 2026-12-03 17:00 ops/KPI-T1"},
		{"?limit=-1", 400, "limit"},
		{"?limit=many", 400, "limit"},
	}
	for _, c := range cases {
		code, body := listAt(t, h, "127.0.0.1:8080", c.query)
		if code != c.code {
			t.Errorf("%s: %d, want %d\n%s", c.query, code, c.code, body)
			continue
		}
		if c.code != 200 {
			if !strings.Contains(body, `"error"`) || !strings.Contains(body, c.want) {
				t.Errorf("%s: error %s, want it to mention %q", c.query, body, c.want)
			}
			continue
		}
		if s := stampsOf(decodeList(t, body)); s != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.query, s, c.want)
		}
	}
}

// The list is read-only, but a page that rebinds its name to this server could still
// read the comments, so it gets the same Host check as a post.
func TestFeedbackListRefusesForeignHost(t *testing.T) {
	h := handler(feedbackRoot(t), "")
	if code, body := listAt(t, h, "evil.example", ""); code != 403 || !strings.Contains(body, `"error"`) {
		t.Errorf("foreign host: %d %s", code, body)
	}
	if code, _ := listAt(t, handler(feedbackRoot(t), "", "pipi.example"), "pipi.example", ""); code != 200 {
		t.Errorf("public host: %d", code)
	}
}

// With one workspace served (pipi serve ROOT/ops style), the others are not listed and name a 404.
func TestFeedbackListOnlyServedWorkspace(t *testing.T) {
	h := handler(feedbackRoot(t), "ops")
	if code, body := listAt(t, h, "127.0.0.1:8080", "?workspace=phl"); code != 404 {
		t.Errorf("phl while ops is served: %d %s", code, body)
	}
	if code, body := listAt(t, h, "127.0.0.1:8080", ""); code != 200 || decodeList(t, body).Count != 1 {
		t.Errorf("only ops is listed: %d %s", code, body)
	}
}
