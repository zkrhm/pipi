package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/guide"
)

var update = flag.Bool("update", false, "rewrite golden files")

const fixture = "../../testdata/dirjen-slice"

func golden(t *testing.T, path string, got []byte) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./cmd/pipi -update to create)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from output; run go test ./cmd/pipi -update and review the diff", path)
	}
}

// copyTree copies src into dst, overwriting files that already exist.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			if d.Name() == "out" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func renderTo(t *testing.T, dir string) []byte {
	t.Helper()
	return renderPage(t, dir, "pbph.html")
}

func renderPage(t *testing.T, dir, file string) []byte {
	t.Helper()
	var out, errb bytes.Buffer
	if code := run([]string{"render", "dirjen", "-o", dir}, fixture, &out, &errb); code != exitOK {
		t.Fatalf("render exit %d\n%s%s", code, out.String(), errb.String())
	}
	b, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRenderGolden(t *testing.T) {
	golden(t, "../../testdata/golden/dirjen-slice/pbph.html", renderTo(t, t.TempDir()))
}

// lintas holds the multi-system diagram: bands, numbered node and legend groups.
func TestRenderGoldenLintas(t *testing.T) {
	golden(t, "../../testdata/golden/dirjen-slice/lintas.html", renderPage(t, t.TempDir(), "lintas.html"))
}

// A ```subtasks block in a card: a header counting the closed rows, one row per sub-task with
// its status chip, id, Markdown task, owner chip (machine marked) and result, and the detail folded.
func TestSubtasksRender(t *testing.T) {
	html := string(renderTo(t, t.TempDir()))
	for _, want := range []string{
		`<div class="subhead">Sub-tugas · 1 dari 3 selesai</div>`,
		`<span class="chip ok"><i aria-hidden="true">✓</i>Selesai</span> <span class="subid">PBPH-T80-1</span>`,
		`<span class="own mach"><i class="mk"`,
		`<div class="subres">Selesai 2026-12-05 · 2 baris tidak cocok</div>`,
		`<strong>kedaluwarsa</strong>`,
		`<details class="tech subdet"><summary>Langkah</summary><pre>Sumber: tabel sk_wilayah_kph, read-only.`,
		`<a class="ref ok" href="#w-pbph-t79">`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
}

// Filters: one floating Filter button, hidden until JS shows it, and one panel per filtered
// block, hidden. system is toggle buttons (several may be pressed); the other dimensions stay selects.
func TestFilterBarControls(t *testing.T) {
	html := string(renderTo(t, t.TempDir()))
	for _, want := range []string{
		`<button type="button" id="ffab" class="ffab" aria-expanded="false" hidden>Filter`,
		`<div class="fpanel" role="dialog" aria-label="Filter" hidden>`,
		`<div class="fblock">` + "\n" + `<button type="button" class="fopen" hidden>Filter</button>`,
		`<select data-f="type">`,
		`<select data-f="owner">`,
		`<select data-f="status">`,
		`<button type="button" class="fbtn" data-f="system" data-v="pbph" aria-pressed="false">PBPH (13)</button>`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(html, `<select data-f="system">`) {
		t.Error("system is still a select")
	}
	if strings.Contains(html, `class="fbar"`) {
		t.Error("the inline filter bar is still rendered")
	}
	blocks := strings.Count(html, `<div class="fblock">`)
	if blocks == 0 || blocks != strings.Count(html, `<div class="fpanel" `) {
		t.Errorf("want one panel per filtered block, got %d blocks", blocks)
	}
}

// The filter panel has a Download .md button. The item is built in the browser from the rendered
// card, so the page carries no per-card export text.
func TestFilterDownloadButton(t *testing.T) {
	html := string(renderTo(t, t.TempDir()))
	if !strings.Contains(html, `<button type="button" class="fdl">Unduh .md</button>`) {
		t.Error("missing download button")
	}
	if strings.Contains(html, "data-md=") {
		t.Error("cards must not carry export text")
	}
}

func TestRenderTwiceIsByteIdentical(t *testing.T) {
	a := renderTo(t, t.TempDir())
	b := renderTo(t, t.TempDir())
	if !bytes.Equal(a, b) {
		t.Fatal("two renders of the same source differ")
	}
}

func TestCheckClean(t *testing.T) {
	var out bytes.Buffer
	if code := run([]string{"check", "--json"}, fixture, &out, &out); code != exitOK {
		t.Fatalf("exit %d\n%s", code, out.String())
	}
	var res struct {
		OK          bool
		Diagnostics []diag.D
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || !res.OK || len(res.Diagnostics) != 0 {
		t.Fatalf("want ok with no diagnostics, got %s", out.String())
	}
}

// Each testdata/broken/<code>[--<case>]/files tree is laid over a copy of the fixture;
// check must fail with only <code> diagnostics, matching want.json.
func TestCheckBroken(t *testing.T) {
	dirs, err := os.ReadDir("../../testdata/broken")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		name := d.Name()
		code, _, _ := strings.Cut(name, "--")
		t.Run(name, func(t *testing.T) {
			base := filepath.Join("../../testdata/broken", name)
			ws := t.TempDir()
			copyTree(t, fixture, ws)
			copyTree(t, filepath.Join(base, "files"), ws)

			var out bytes.Buffer
			if exit := run([]string{"check", "--json"}, ws, &out, &out); exit != exitInvalid {
				t.Fatalf("exit %d, want %d\n%s", exit, exitInvalid, out.String())
			}
			var res struct{ Diagnostics []diag.D }
			if err := json.Unmarshal(out.Bytes(), &res); err != nil {
				t.Fatal(err)
			}
			if len(res.Diagnostics) == 0 {
				t.Fatal("no diagnostics")
			}
			for _, x := range res.Diagnostics {
				if x.Code != code {
					t.Errorf("unexpected %s diagnostic: %s", x.Code, x)
				}
			}
			golden(t, filepath.Join(base, "want.json"), out.Bytes())
		})
	}
}

func TestRenderRefusesOnErrors(t *testing.T) {
	ws := t.TempDir()
	copyTree(t, fixture, ws)
	copyTree(t, "../../testdata/broken/unknown_value/files", ws)
	outDir := filepath.Join(t.TempDir(), "out")
	var out bytes.Buffer
	if code := run([]string{"render", "dirjen", "-o", outDir}, ws, &out, &out); code != exitInvalid {
		t.Fatalf("exit %d, want %d", code, exitInvalid)
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Fatal("render wrote output despite errors")
	}
}

// A flow with a shape error still reports the unknown status of its steps.
func TestFlowStatusReportedWithShapeError(t *testing.T) {
	ws := t.TempDir()
	copyTree(t, fixture, ws)
	card := filepath.Join(ws, "dirjen", "pbph", "items", "PBPH-A43.md")
	src, err := os.ReadFile(card)
	if err != nil {
		t.Fatal(err)
	}
	src = append(src, "\n```flow\nsteps:\n  - {title: Satu, status: selesai}\n  - {text: tanpa judul}\n```\n"...)
	if err := os.WriteFile(card, src, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	run([]string{"check", "--json"}, ws, &out, &out)
	var res struct{ Diagnostics []diag.D }
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, d := range res.Diagnostics {
		got[d.Code] = true
	}
	if !got["schema"] || !got["unknown_value"] {
		t.Fatalf("want schema and unknown_value, got %s", out.String())
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{nil, {"frob"}, {"render"}, {"check", "--nope"}, {"render", "nosuchsite"}, {"render", ""}, {"render", "/"}} {
		var out bytes.Buffer
		if code := run(args, fixture, &out, &out); code != exitUsage {
			t.Errorf("%v: exit %d, want %d", args, code, exitUsage)
		}
	}
}

// Outside any workspace, ~/.pipi holds workspace folders: check covers all of
// them, and a project is named <workspace>/<project>.
func TestGuideCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"guide"}, fixture, &out, &errb); code != exitOK {
		t.Fatalf("guide: exit %d, %s", code, errb.String())
	}
	if out.String() != guide.Cards {
		t.Error("guide output differs from guide.Cards")
	}
	out.Reset()
	if code := run([]string{"guide", "extra"}, fixture, &out, &errb); code != exitUsage {
		t.Errorf("guide with an argument: exit %d, want %d", code, exitUsage)
	}
	if out.Len() != 0 {
		t.Errorf("usage error wrote to stdout: %q", out.String())
	}
}

func TestHomeWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	var out, errb bytes.Buffer
	if code := run([]string{"check"}, t.TempDir(), &out, &errb); code != exitUsage || !strings.Contains(errb.String(), "~/.pipi") {
		t.Fatalf("no workspace: exit %d, %s", code, errb.String())
	}
	copyTree(t, "../../testdata/multi", filepath.Join(home, ".pipi"))
	copyTree(t, fixture, filepath.Join(home, ".pipi", "phl"))
	outside := t.TempDir()
	out.Reset()
	if code := run([]string{"check"}, outside, &out, &errb); code != exitOK || !strings.Contains(out.String(), "ok: 3 projects") {
		t.Fatalf("check all from outside: exit %d, %s%s", code, out.String(), errb.String())
	}
	if code := run([]string{"check", "phl/dirjen"}, outside, &out, &errb); code != exitOK {
		t.Fatalf("check one project from outside: exit %d, %s", code, errb.String())
	}
	if code := run([]string{"check", "nope/dirjen"}, outside, &out, &errb); code != exitUsage {
		t.Fatalf("unknown workspace: exit %d", code)
	}
	errb.Reset()
	if code := run([]string{"render", "dirjen"}, outside, &out, &errb); code != exitUsage || !strings.Contains(errb.String(), "<workspace>/<project>") {
		t.Fatalf("render without workspace: exit %d, %s", code, errb.String())
	}
	outDir := filepath.Join(t.TempDir(), "out")
	if code := run([]string{"render", "phl/dirjen", "-o", outDir}, outside, &out, &errb); code != exitOK {
		t.Fatalf("render from outside: exit %d, %s", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(outDir, "pbph.html")); err != nil {
		t.Fatal(err)
	}
	// Tab completion adds a trailing slash; an empty project is a usage error, never a panic.
	slashOut := filepath.Join(t.TempDir(), "out")
	if code := run([]string{"render", "phl/dirjen/", "-o", slashOut}, outside, &out, &errb); code != exitOK {
		t.Fatalf("render with trailing slash: exit %d, %s", code, errb.String())
	}
	for _, args := range [][]string{{"render", "phl/"}, {"render", "phl//"}, {"render", ""}, {"render", "/"}, {"check", "phl/"}} {
		if code := run(args, outside, &out, &errb); code != exitUsage {
			t.Errorf("%v outside a workspace: exit %d, want %d", args, code, exitUsage)
		}
	}
}

// --public-host may repeat for serve, and is refused for the other commands.
func TestPublicHostFlag(t *testing.T) {
	o, err := parseArgs([]string{"--public-host", "a.example", "--public-host", "b.example"})
	if err != nil || len(o.publicHosts) != 2 || o.publicHosts[1] != "b.example" {
		t.Fatalf("parse: %+v %v", o, err)
	}
	var out, errb bytes.Buffer
	if code := run([]string{"rpc", "--public-host", "x"}, t.TempDir(), &out, &errb); code != exitUsage {
		t.Errorf("rpc with --public-host: exit %d", code)
	}
}

// render copies the project's pictures into out/img, beside the pages that link them.
func TestRenderCopiesPictures(t *testing.T) {
	dir := t.TempDir()
	renderTo(t, dir)
	if _, err := os.Stat(filepath.Join(dir, "img", "pbph-a43-uji.png")); err != nil {
		t.Fatalf("picture not copied: %v", err)
	}
}

// A picture that is a symlink to a file outside the workspace is not served, so
// check reports a card that links it and render leaves it out of out/img.
func TestPictureSymlinkOutsideWorkspace(t *testing.T) {
	ws := t.TempDir()
	copyTree(t, fixture, ws)
	secret := filepath.Join(t.TempDir(), "secret.png")
	if err := os.WriteFile(secret, []byte("SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	img := filepath.Join(ws, "dirjen", "items", "img")
	if err := os.Symlink(secret, filepath.Join(img, "leak.png")); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(t.TempDir(), "out")
	var out bytes.Buffer
	if code := run([]string{"render", "dirjen", "-o", outDir}, ws, &out, &out); code != exitOK {
		t.Fatalf("unlinked symlink: render exit %d\n%s", code, out.String())
	}
	if _, err := os.Stat(filepath.Join(outDir, "img", "leak.png")); err == nil {
		t.Fatal("render copied a picture that links outside the workspace")
	}

	card := filepath.Join(ws, "dirjen", "pbph", "items", "PBPH-A43.md")
	b, err := os.ReadFile(card)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(card, append(b, []byte("\n![leak](img/leak.png)\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := run([]string{"check", "--json"}, ws, &out, &out); code != exitInvalid {
		t.Fatalf("linked symlink: check exit %d, want %d\n%s", code, exitInvalid, out.String())
	}
	if !strings.Contains(out.String(), "links a file outside the workspace") {
		t.Fatalf("check does not name the outside link:\n%s", out.String())
	}
}

// Picture links are decoded and ./ prefixes are accepted, as in a browser URL.
func TestPictureLinkForms(t *testing.T) {
	ws := t.TempDir()
	copyTree(t, fixture, ws)
	img := filepath.Join(ws, "dirjen", "items", "img")
	if err := os.Rename(filepath.Join(img, "pbph-a43-uji.png"), filepath.Join(img, "my pic.png")); err != nil {
		t.Fatal(err)
	}
	card := filepath.Join(ws, "dirjen", "pbph", "items", "PBPH-A43.md")
	b, err := os.ReadFile(card)
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(string(b), "img/pbph-a43-uji.png", "./img/my%20pic.png", 1)
	if err := os.WriteFile(card, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code := run([]string{"check"}, ws, &out, &out); code != exitOK {
		t.Fatalf("encoded and ./ link: check exit %d\n%s", code, out.String())
	}
}
