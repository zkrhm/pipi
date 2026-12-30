package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A session that starts a card in one served workspace closes its open span in
// another, so it never has two open spans; stopping each card then charges once.
func TestWorkStartClosesSpanInOtherWorkspace(t *testing.T) {
	f := newWorkFixture(t)
	if code, body := f.post(t, startBody("PBPH-A44", workSession)); code != 200 {
		t.Fatalf("start phl: %d %s", code, body)
	}
	f.appendLine(t)

	ops := `{"workspace":"ops","site":"kpi","id":"KPI-T1","action":"start","session":"` + workSession + `"}`
	code, body := f.post(t, ops)
	if code != 200 || !strings.Contains(body, `"card":"PBPH-A44"`) {
		t.Fatalf("start ops: %d %s", code, body)
	}
	state, err := os.ReadFile(filepath.Join(f.project, "metrics.open.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(state), workSession) {
		t.Errorf("phl still has an open span for the session: %s", state)
	}
	if recs := readLines(t, filepath.Join(f.project, "metrics.jsonl")); len(recs) != 1 {
		t.Fatalf("phl log = %q", recs)
	}

	stop := `{"workspace":"ops","site":"kpi","id":"KPI-T1","action":"stop","session":"` + workSession + `"}`
	if code, body := f.post(t, stop); code != 200 {
		t.Fatalf("stop ops: %d %s", code, body)
	}
	if code, _ := f.post(t, stop); code != 409 {
		t.Errorf("second stop = %d, want 409", code)
	}
}
