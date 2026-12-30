package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A corrupt work log is a warning: pipi render still renders the project, exit 0 and
// the page written; pipi check reports the warning and exits 1.
func TestRenderIgnoresCorruptMetricsLog(t *testing.T) {
	f := newWorkFixture(t)
	writeFile(t, filepath.Join(f.project, "metrics.jsonl"), "{bad\n")
	wd := filepath.Join(f.root, "phl")

	var out, errb bytes.Buffer
	if code := run([]string{"render", "dirjen"}, wd, &out, &errb); code != exitOK {
		t.Fatalf("render exit %d, want 0\n%s%s", code, out.String(), errb.String())
	}
	if _, err := os.Stat(filepath.Join(f.project, "out", "pbph.html")); err != nil {
		t.Errorf("render wrote no page: %v", err)
	}

	out.Reset()
	if code := run([]string{"check", "--json"}, wd, &out, &out); code != exitInvalid {
		t.Errorf("check exit %d, want 1 for a warning", code)
	}
	if !strings.Contains(out.String(), `"code": "metrics"`) || !strings.Contains(out.String(), `"level": "warning"`) {
		t.Errorf("check did not report the corrupt log as a metrics warning:\n%s", out.String())
	}
}

// A corrupt log is already named by its own diagnostic, so the page does not repeat it
// in the work-log banner; it still renders.
func TestServeCorruptLogNamedOnce(t *testing.T) {
	f := newWorkFixture(t)
	writeFile(t, filepath.Join(f.project, "metrics.jsonl"), "{bad\n")
	code, page := get(t, f.handler(), "/phl/dirjen/pbph.html")
	if code != 200 {
		t.Fatalf("page %d", code)
	}
	if strings.Contains(page, "work log:") {
		t.Errorf("corrupt log repeated in a work-log banner")
	}
	if !strings.Contains(page, "metrics.jsonl") {
		t.Errorf("corrupt log not named in the banner")
	}
}
