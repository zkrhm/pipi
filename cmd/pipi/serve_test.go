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

	"github.com/zkrhm/pipi/internal/guide"
)

// multi is the serve root fixture: shared themes, and two workspaces. The
// dirjen-slice workspace is added as phl by serveRoot.
const multi = "../../testdata/multi"

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	b, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(b)
}

// serveRoot returns a fresh serve root holding the multi fixture and the
// dirjen-slice workspace as phl, so /phl/dirjen/ is the full preview project.
func serveRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	copyTree(t, multi, root)
	copyTree(t, fixture, filepath.Join(root, "phl"))
	return root
}

func TestServeRendersFromSource(t *testing.T) {
	h := handler(serveRoot(t), "")
	code, body := get(t, h, "/phl/dirjen/pbph.html")
	if code != 200 || !strings.Contains(body, `id="w-pbph-a53"`) || !strings.Contains(body, "/_pipi/version") {
		t.Fatalf("page: %d", code)
	}
	if strings.Contains(body, `class="pipi-banner"`) {
		t.Fatal("clean workspace shows an error banner")
	}
	if code, _ := get(t, h, "/phl/dirjen/nope.html"); code != 404 {
		t.Fatalf("missing page: %d", code)
	}
	if code, _ := get(t, h, "/nope/dirjen/pbph.html"); code != 404 {
		t.Fatalf("missing workspace: %d", code)
	}
	if code, _ := get(t, h, "/phl/dirjen/pbph.html/extra"); code != 404 {
		t.Fatalf("extra path segment: %d", code)
	}
}

// Every served page starts with root › workspace › project, each linked.
func TestServePageBreadcrumb(t *testing.T) {
	_, body := get(t, handler(serveRoot(t), ""), "/phl/dirjen/pbph.html")
	for _, want := range []string{
		`<nav class="pipi-crumbs" aria-label="Breadcrumb"><a href="/">root</a> › <a href="/phl/">phl</a> › <a href="/phl/dirjen/">Dashboard Dirjen</a></nav>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
}

// pipi render output is published, so it must carry no serve-only links.
func TestRenderHasNoBreadcrumb(t *testing.T) {
	if strings.Contains(string(renderTo(t, t.TempDir())), `<nav class="pipi-crumbs"`) {
		t.Fatal("rendered page has a breadcrumb")
	}
}

// tileFor returns the index markup of the tile linking to href.
func tileFor(t *testing.T, body, href string) string {
	t.Helper()
	i := strings.Index(body, `href="`+href+`"`)
	if i < 0 {
		t.Fatalf("no link to %s on index", href)
	}
	start := strings.LastIndex(body[:i], "<a ")
	end := strings.Index(body[i:], "</a>")
	if start < 0 || end < 0 {
		t.Fatalf("tile for %s is not an anchor", href)
	}
	return body[start : i+end]
}

// cardFor returns the root-page card linking to href.
func cardFor(t *testing.T, body, href string) string {
	t.Helper()
	i := strings.Index(body, `href="`+href+`"`)
	if i < 0 {
		t.Fatalf("no link to %s on root", href)
	}
	end := strings.Index(body[i:], "</article>")
	if end < 0 {
		t.Fatalf("card for %s is not an article", href)
	}
	return body[i : i+end]
}

func TestServeRootListsWorkspaces(t *testing.T) {
	code, body := get(t, handler(serveRoot(t), ""), "/")
	if code != 200 {
		t.Fatalf("root: %d", code)
	}
	ops := cardFor(t, body, "/ops/")
	for _, want := range []string{`>Operasi<`, `1 projects`, `● 1 open work items`, `⚠ 0 problem(s)`} {
		if !strings.Contains(ops, want) {
			t.Errorf("ops card missing %q:\n%s", want, ops)
		}
	}
	// No title: the folder name stands in.
	if fin := cardFor(t, body, "/finance/"); !strings.Contains(fin, `>finance<`) || !strings.Contains(fin, `● 0 open work items`) {
		t.Errorf("finance card:\n%s", fin)
	}
	if !strings.Contains(body, "/_pipi/version") {
		t.Error("root lost the live-reload script")
	}
}

func TestServeWorkspaceOverviewListsProjects(t *testing.T) {
	code, body := get(t, handler(serveRoot(t), ""), "/ops/")
	if code != 200 {
		t.Fatalf("overview: %d", code)
	}
	for _, want := range []string{
		`<dt>projects</dt><dd>1</dd>`, `<dt>pages</dt><dd>1</dd>`, `<dt>cards</dt><dd>2</dd>`, `<dt>open items</dt><dd>1</dd>`,
		`<h1>Operasi</h1>`, `<a href="/">pipi serve</a>`,
		`<h3 id="site-kpi">KPI Operasi</h3>`, `● 1 open work items`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("overview missing %q", want)
		}
	}
	tile := tileFor(t, body, "/ops/kpi/index.html")
	for _, want := range []string{`class="tile hot"`, `class="ptitle">Ringkasan KPI<`, `2 cards`, `● 1`} {
		if !strings.Contains(tile, want) {
			t.Errorf("page tile missing %q:\n%s", want, tile)
		}
	}
}

func TestServeProjectIndexAndPageURLs(t *testing.T) {
	h := handler(serveRoot(t), "")
	for _, path := range []string{"/ops/kpi/", "/ops/kpi", "/ops/kpi/index.html"} {
		code, body := get(t, h, path)
		if code != 200 || !strings.Contains(body, `id="s01"`) {
			t.Errorf("%s: %d", path, code)
		}
		if !strings.Contains(body, `<a href="/ops/kpi/">KPI Operasi</a>`) {
			t.Errorf("%s: breadcrumb does not link the project", path)
		}
	}
}

func TestServeIndexCalmPageHasNoOpenBadges(t *testing.T) {
	root := serveRoot(t)
	if err := os.MkdirAll(filepath.Join(root, "phl", "dirjen", "calm"), 0o755); err != nil {
		t.Fatal(err)
	}
	page := "---\ntitle: Calm\n---\n\nNothing open here.\n"
	if err := os.WriteFile(filepath.Join(root, "phl", "dirjen", "calm", "page.md"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	site := filepath.Join(root, "phl", "dirjen", "site.yaml")
	b, _ := os.ReadFile(site)
	if err := os.WriteFile(site, []byte(strings.Replace(string(b), "pages: [pbph, lintas]", "pages: [pbph, lintas, calm]", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	_, body := get(t, handler(root, ""), "/phl/")
	tile := tileFor(t, body, "/phl/dirjen/calm.html")
	if strings.Contains(tile, "hot") || strings.Contains(tile, `class="bdg`) || !strings.Contains(tile, "no open items") {
		t.Errorf("calm page tile should look calm:\n%s", tile)
	}
}

func TestServeWorkspaceGroupsProblemsByProject(t *testing.T) {
	root := serveRoot(t)
	copyTree(t, "../../testdata/broken/unknown_value/files", filepath.Join(root, "phl"))
	h := handler(root, "")
	_, body := get(t, h, "/phl/")
	for _, want := range []string{
		`<section class="problems"`, `pipi check: 3 problem(s)`,
		`<div class="pgroup"><h3>Dashboard Dirjen</h3>`, `unknown status &#34;Terbuka&#34;`,
		`⚠ 3 problem(s)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("overview missing %q", want)
		}
	}
	if _, rootBody := get(t, h, "/"); !strings.Contains(cardFor(t, rootBody, "/phl/"), `⚠ 3 problem(s)`) {
		t.Error("root card does not count the problems")
	}
	if _, ops := get(t, h, "/ops/"); strings.Contains(ops, `class="problems"`) {
		t.Error("a clean workspace shows a problems panel")
	}
}

func TestServeShowsBannerInsteadOfRefusing(t *testing.T) {
	root := serveRoot(t)
	copyTree(t, "../../testdata/broken/unknown_value/files", filepath.Join(root, "phl"))
	code, body := get(t, handler(root, ""), "/phl/dirjen/pbph.html")
	if code != 200 || !strings.Contains(body, `class="pipi-banner"`) || !strings.Contains(body, `unknown status &#34;Terbuka&#34;`) {
		t.Fatalf("want page with banner, got %d", code)
	}
}

func TestServeGuideIsMarkdown(t *testing.T) {
	rec := httptest.NewRecorder()
	handler(serveRoot(t), "").ServeHTTP(rec, httptest.NewRequest("GET", "/_pipi/guide", nil))
	if rec.Code != 200 || rec.Body.String() != guide.Cards {
		t.Fatalf("/_pipi/guide: %d, body differs from guide.Cards", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/markdown; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestServeVersionChangesWithSource(t *testing.T) {
	root := serveRoot(t)
	h := handler(root, "")
	_, v1 := get(t, h, "/_pipi/version")
	copyTree(t, "../../testdata/broken/section_missing/files", filepath.Join(root, "phl"))
	if _, v2 := get(t, h, "/_pipi/version"); v1 == v2 {
		t.Fatal("version did not change after a source edit")
	}
}

// A workspace folder added while serving is picked up, and reloads open tabs.
func TestServeNewWorkspaceAppears(t *testing.T) {
	root := serveRoot(t)
	h := handler(root, "")
	_, v1 := get(t, h, "/_pipi/version")
	if code, _ := get(t, h, "/new/"); code != 404 {
		t.Fatalf("workspace before it exists: %d", code)
	}
	if err := os.MkdirAll(filepath.Join(root, "new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "new", "workspace.yaml"), []byte("sites: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _ := get(t, h, "/new/"); code != 200 {
		t.Fatalf("new workspace: %d", code)
	}
	if _, v2 := get(t, h, "/_pipi/version"); v1 == v2 {
		t.Fatal("version did not change after a workspace was added")
	}
}

// A workspace folder named like a skipped folder (.pipi) still reloads on edits.
func TestServeVersionChangesInDotPipiWorkspace(t *testing.T) {
	root := t.TempDir()
	copyTree(t, filepath.Join(multi, "ops"), filepath.Join(root, ".pipi"))
	copyTree(t, filepath.Join(multi, "themes"), filepath.Join(root, "themes")) // ops uses the shared phl theme
	h := handler(root, "")
	if code, _ := get(t, h, "/.pipi/kpi/"); code != 200 {
		t.Fatalf("project in .pipi workspace: %d", code)
	}
	_, v1 := get(t, h, "/_pipi/version")
	page := filepath.Join(root, ".pipi", "kpi", "index.md")
	b, err := os.ReadFile(page)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, append(b, "\nMore.\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, v2 := get(t, h, "/_pipi/version"); v1 == v2 {
		t.Fatal("version did not change after an edit in a .pipi workspace")
	}
}

// A folder holding workspace.yaml served alone shows only that workspace.
func TestServeSingleWorkspace(t *testing.T) {
	h := handler(serveRoot(t), "phl")
	if _, body := get(t, h, "/"); !strings.Contains(body, `href="/phl/"`) || strings.Contains(body, `href="/ops/"`) {
		t.Fatalf("root should list only phl:\n%s", body)
	}
	if code, _ := get(t, h, "/ops/"); code != 404 {
		t.Fatalf("other workspace: %d", code)
	}
	if code, _ := get(t, h, "/phl/dirjen/pbph.html"); code != 200 {
		t.Fatalf("page: %d", code)
	}
}

func TestServeTarget(t *testing.T) {
	root := serveRoot(t)
	wd := t.TempDir()
	for _, tc := range []struct{ arg, root, only string }{
		{root, root, ""},
		{filepath.Join(root, "phl"), root, "phl"},
	} {
		gotRoot, gotOnly, err := serveTarget(wd, []string{tc.arg})
		if err != nil || gotRoot != tc.root || gotOnly != tc.only {
			t.Errorf("serveTarget(%s) = %q, %q, %v", tc.arg, gotRoot, gotOnly, err)
		}
	}
	if _, _, err := serveTarget(wd, []string{t.TempDir()}); err == nil {
		t.Error("a folder with no workspaces should be refused")
	}
}

// post sends one request to the feedback endpoint of h, addressed to the
// loopback host name a browser on this machine would use.
func post(t *testing.T, h http.Handler, method, contentType, origin, body string) (int, string) {
	t.Helper()
	return postAt(t, h, "127.0.0.1:8080", method, contentType, origin, body)
}

// postAt is post with the request's Host chosen by the caller.
func postAt(t *testing.T, h http.Handler, host, method, contentType, origin, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(method, "/_pipi/feedback", strings.NewReader(body))
	req.Host = host
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	b, _ := io.ReadAll(rec.Result().Body)
	return rec.Code, string(b)
}

func TestFeedbackPostWritesLine(t *testing.T) {
	root := serveRoot(t)
	ws := filepath.Join(root, "phl")
	h := handler(root, "")
	code, body := post(t, h, "POST", "application/json", "", `{"workspace":"phl","site":"dirjen","id":"PBPH-A44","text":"Cek lagi."}`)
	if code != 200 || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("post: %d\n%s", code, body)
	}
	b, _ := os.ReadFile(filepath.Join(ws, "dirjen", "pbph", "items", "PBPH-A44.md"))
	if !strings.Contains(string(b), "## Feedback\n\n- [ ] ") || !strings.HasSuffix(string(b), " · Cek lagi.\n") {
		t.Errorf("line not written:\n%s", b)
	}
}

func TestFeedbackPostOriginAndTypeRules(t *testing.T) {
	root := serveRoot(t)
	ws := filepath.Join(root, "phl")
	h := handler(root, "")
	path := filepath.Join(ws, "dirjen", "pbph", "items", "PBPH-A44.md")
	before, _ := os.ReadFile(path)
	good := `{"workspace":"phl","site":"dirjen","id":"PBPH-A44","text":"Cek lagi."}`

	if code, _ := post(t, h, "POST", "application/json", "http://127.0.0.1:8080", good); code != 200 {
		t.Errorf("same-origin: %d", code)
	}
	for _, origin := range []string{"http://evil.example", "null"} {
		if code, body := post(t, h, "POST", "application/json", origin, good); code != 403 || !strings.Contains(body, `"error"`) {
			t.Errorf("origin %q: %d %s", origin, code, body)
		}
	}
	if code, _ := post(t, h, "POST", "text/plain", "", good); code != 403 {
		t.Errorf("text/plain: %d", code)
	}
	if code, _ := post(t, h, "POST", "", "", good); code != 403 {
		t.Errorf("no content type: %d", code)
	}
	if code, _ := post(t, h, "POST", "application/json", "", "{"); code != 400 {
		t.Errorf("malformed JSON: %d", code)
	}
	if code, body := post(t, h, "POST", "application/json", "", `{"workspace":"phl","site":"dirjen","id":"PBPH-A44","text":" "}`); code != 400 || !strings.Contains(body, "empty") {
		t.Errorf("empty text: %d %s", code, body)
	}
	if code, body := post(t, h, "POST", "application/json", "", `{"workspace":"phl","site":"dirjen","id":"NOPE-1","text":"x"}`); code != 404 {
		t.Errorf("unknown card: %d %s", code, body)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before)+"\n## Feedback\n\n"+lineOf(t, string(after))+"\n" {
		t.Errorf("refused requests changed the file:\n%s", after)
	}
}

// Feedback goes to the workspace of the page it was sent from, not to the first
// or only one: a card in ops gets the line in ops, and an unknown workspace is a 404.
func TestFeedbackPostRoutesToWorkspace(t *testing.T) {
	root := serveRoot(t)
	h := handler(root, "")
	code, body := post(t, h, "POST", "application/json", "", `{"workspace":"ops","site":"kpi","id":"KPI-T1","text":"Dari ops."}`)
	if code != 200 || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("post to ops: %d\n%s", code, body)
	}
	b, _ := os.ReadFile(filepath.Join(root, "ops", "kpi", "items", "KPI-T1.md"))
	if !strings.HasSuffix(string(b), " · Dari ops.\n") {
		t.Errorf("line not written in ops:\n%s", b)
	}
	if code, _ := post(t, h, "POST", "application/json", "", `{"workspace":"nope","site":"kpi","id":"KPI-T1","text":"x"}`); code != 404 {
		t.Errorf("unknown workspace: %d", code)
	}
	if code, _ := post(t, handler(root, "phl"), "POST", "application/json", "", `{"workspace":"ops","site":"kpi","id":"KPI-T1","text":"x"}`); code != 404 {
		t.Errorf("workspace outside the one served: %d", code)
	}
}

// lineOf returns the one feedback line after the ## Feedback heading.
func lineOf(t *testing.T, content string) string {
	t.Helper()
	i := strings.Index(content, "- [ ] ")
	if i < 0 {
		t.Fatalf("no feedback line in\n%s", content)
	}
	return content[i : i+strings.Index(content[i:], "\n")]
}

// DNS rebinding: a page on evil.example resolves its name to 127.0.0.1 and
// sends its own name in Host and Origin. Matching the two is not enough.
func TestFeedbackRefusesForeignHost(t *testing.T) {
	root := serveRoot(t)
	ws := filepath.Join(root, "phl")
	h := handler(root, "")
	good := `{"workspace":"phl","site":"dirjen","id":"PBPH-A44","text":"Dari halaman lain."}`
	if code, body := postAt(t, h, "evil.com", "POST", "application/json", "http://evil.com", good); code != 403 {
		t.Errorf("rebound host: %d %s", code, body)
	}
	if code, _ := postAt(t, h, "evil.com:8080", "POST", "application/json", "", good); code != 403 {
		t.Errorf("rebound host without origin: %d", code)
	}
	b, _ := os.ReadFile(filepath.Join(ws, "dirjen", "pbph", "items", "PBPH-A44.md"))
	if strings.Contains(string(b), "Dari halaman lain.") {
		t.Error("rebound request wrote a line")
	}
}

// --public-host names the host a proxy forwards; only that name is accepted beyond loopback.
func TestFeedbackPublicHost(t *testing.T) {
	root := serveRoot(t)
	good := `{"workspace":"phl","site":"dirjen","id":"PBPH-A44","text":"Lewat proxy."}`
	if code, _ := postAt(t, handler(root, ""), "pipi.example", "POST", "application/json", "https://pipi.example", good); code != 403 {
		t.Errorf("without the flag: %d", code)
	}
	h := handler(root, "", "pipi.example")
	if code, body := postAt(t, h, "pipi.example", "POST", "application/json", "https://pipi.example", good); code != 200 {
		t.Errorf("with the flag: %d %s", code, body)
	}
	if code, _ := postAt(t, h, "PIPI.example:443", "POST", "application/json", "", good); code != 200 {
		t.Errorf("host name is case-insensitive and ignores the port: %d", code)
	}
	if code, _ := postAt(t, h, "other.example", "POST", "application/json", "", good); code != 403 {
		t.Errorf("unlisted name: %d", code)
	}
}

func TestFeedbackEndpointIsPostOnly(t *testing.T) {
	root := serveRoot(t)
	for _, method := range []string{"PUT", "DELETE"} {
		if code, _ := post(t, handler(root, ""), method, "application/json", "", ""); code != 405 {
			t.Errorf("%s: %d", method, code)
		}
	}
}

// The control is added by pipi serve only: a static render has no way to post.
func TestServePageHasFeedbackControl(t *testing.T) {
	_, served := get(t, handler(serveRoot(t), ""), "/phl/dirjen/pbph.html")
	if !strings.Contains(served, "/_pipi/feedback") || !strings.Contains(served, `article.card[id^="w-"]`) {
		t.Error("served page has no feedback control")
	}
}

func TestRenderHasNoFeedbackControl(t *testing.T) {
	out := string(renderTo(t, t.TempDir()))
	for _, s := range []string{"/_pipi/feedback", "<textarea", `class="fb"`, "Feedback on "} {
		if strings.Contains(out, s) {
			t.Errorf("static render contains %q", s)
		}
	}
	// The checklist is still there, as read-only boxes.
	if !strings.Contains(out, `<h2 class="feedback-head">Feedback</h2>`) || !strings.Contains(out, `<input disabled="" type="checkbox">`) {
		t.Error("static render lost the feedback checklist")
	}
}

// A multi-line comment is stored as one item, and the served page renders it
// as Markdown: bold, a hard break, inline code and a link. Raw HTML and a
// javascript: link do not get through.
func TestFeedbackMultiLineRendersOnPage(t *testing.T) {
	root := serveRoot(t)
	h := handler(root, "")
	text := "Perlu **cek**\\\nbaris dua\n- `tgl` harus 2026\n- <b>mentah</b> [tautan](https://example.com)\n- [bahaya](javascript:alert(1))"
	req, _ := json.Marshal(map[string]string{"workspace": "phl", "site": "dirjen", "id": "PBPH-A44", "text": text})
	if code, body := post(t, h, "POST", "application/json", "", string(req)); code != 200 || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("post: %d\n%s", code, body)
	}
	_, page := get(t, h, "/phl/dirjen/pbph.html")
	i := strings.Index(page, `id="w-pbph-a44"`)
	if i < 0 {
		t.Fatal("card not on the page")
	}
	card := page[i:]
	card = card[:strings.Index(card, "</article>")]
	for _, want := range []string{"<strong>cek</strong>", "<br", "<code>tgl</code>", `<a href="https://example.com">tautan</a>`} {
		if !strings.Contains(card, want) {
			t.Errorf("card lacks %q:\n%s", want, card)
		}
	}
	for _, bad := range []string{"<b>mentah</b>", "javascript:"} {
		if strings.Contains(page, bad) {
			t.Errorf("served page contains %q", bad)
		}
	}
}

// Pictures from a project's items/img are served with their media type; a card on
// a sub-page links them by the project's URL, and anything else is 404.
func TestServeImages(t *testing.T) {
	root := serveRoot(t)
	h := handler(root, "")
	code, body := get(t, h, "/phl/dirjen/img/pbph-a43-uji.png")
	if code != 200 || !strings.HasPrefix(body, "\x89PNG") {
		t.Fatalf("picture: %d", code)
	}
	_, page := get(t, h, "/phl/dirjen/pbph.html")
	if !strings.Contains(page, `src="/phl/dirjen/img/pbph-a43-uji.png"`) {
		t.Fatal("sub-page does not link the picture by the project URL")
	}
	img := filepath.Join(root, "phl", "dirjen", "items", "img")
	outside := filepath.Join(root, "secret.png")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(img, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(img, "leak.png")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"/phl/dirjen/img/notes.txt",
		"/phl/dirjen/img/leak.png",
		"/phl/dirjen/img/missing.png",
		"/phl/dirjen/img/.hidden.png",
		"/phl/dirjen/img/..%2F..%2Fsecret.png",
		"/phl/dirjen/img/sub/pbph-a43-uji.png",
	} {
		if code, _ := get(t, h, p); code != 404 && code != 301 {
			t.Errorf("%s: %d, want 404", p, code)
		}
	}
}

// A picture revalidates on every request, so a live reload is answered 304 when it is unchanged.
func TestServeImageRevalidates(t *testing.T) {
	h := handler(serveRoot(t), "")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/phl/dirjen/img/pbph-a43-uji.png", nil))
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("Cache-Control %q, want no-cache", got)
	}
	req := httptest.NewRequest("GET", "/phl/dirjen/img/pbph-a43-uji.png", nil)
	req.Header.Set("If-Modified-Since", rec.Header().Get("Last-Modified"))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified {
		t.Fatalf("revalidate: %d, want 304", rec.Code)
	}
}
