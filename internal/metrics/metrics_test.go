package metrics

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const session = "de055402-70fa-4164-a5a8-fe74e4dcd0f5"

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}

// write puts a file under dir, creating its folders.
func write(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// transcriptRoot is a Claude Code projects folder with the session's main transcript and one subagent.
func transcriptRoot(t *testing.T, main, sub string) (string, []string) {
	root := t.TempDir()
	proj := filepath.Join(root, "-home-x-proj")
	f1 := write(t, filepath.Join(proj, session+".jsonl"), main)
	f2 := write(t, filepath.Join(proj, session, "subagents", "agent-a1.jsonl"), sub)
	return root, []string{f1, f2}
}

// Only the lines stamped inside the span count toward its active time, from both transcripts.
func TestMeasureCountsOnlyLinesInSpan(t *testing.T) {
	main := stampLine("2026-12-06T10:00:00Z") +
		stampLine("2026-12-06T10:00:01Z") +
		stampLine("2026-12-06T10:30:00Z") +
		stampLine("2026-12-06T12:00:00Z") // after the stop: not counted
	sub := stampLine("2026-12-06T10:10:00Z") + stampLine("2026-12-06T10:11:00Z")
	_, files := transcriptRoot(t, main, sub)

	ms, err := Measure(files, at("2026-12-06T10:00:00Z"), at("2026-12-06T11:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	// stamps 10:00:00, 10:00:01, 10:10, 10:11, 10:30 with the span ends 10:00 and 11:00;
	// gaps 0s, 1s, 300s (capped), 60s, 300s (capped), 300s (capped)
	if ms != 961000 {
		t.Errorf("active = %d, want 961000", ms)
	}
}

// A record written before tokens were dropped still reads: its tokens field is ignored.
func TestReadLogIgnoresOldTokens(t *testing.T) {
	p := write(t, filepath.Join(t.TempDir(), LogFile), `{"card":"A","session":"`+session+
		`","start":"2026-12-06T10:00:00Z","end":"2026-12-06T10:05:00Z","active_ms":300000,`+
		`"tokens":{"claude-opus-5-5":{"input":10,"output":5}}}`+"\n")
	recs, err := ReadLog(p)
	if err != nil || len(recs) != 1 || recs[0].Card != "A" || recs[0].ActiveMS != 300000 {
		t.Fatalf("old record: %+v %v", recs, err)
	}
}

func TestLocateRefusesBadSessionAndMissing(t *testing.T) {
	root, _ := transcriptRoot(t, "", "")
	if _, err := Locate([]string{root}, "../../etc/passwd"); err != ErrNoTranscript {
		t.Errorf("bad session: %v", err)
	}
	if _, err := Locate([]string{root}, "00000000-0000-4000-8000-000000000000"); err != ErrNoTranscript {
		t.Errorf("missing: %v", err)
	}
	files, err := Locate([]string{root}, session)
	if err != nil || len(files) != 2 {
		t.Fatalf("locate = %v, %v", files, err)
	}
}

func TestBeginStopAndAutoClose(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "proj-a")
	b := filepath.Join(root, "proj-b")
	if err := os.MkdirAll(a, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(b, 0o755); err != nil {
		t.Fatal(err)
	}
	_, files := transcriptRoot(t, stampLine("2026-12-06T10:05:00Z"), "")
	dirs := []string{a, b}
	t0 := at("2026-12-06T10:00:00Z")
	t1 := at("2026-12-06T10:10:00Z")
	t2 := at("2026-12-06T10:20:00Z")

	if _, _, err := Begin(dirs, a, session, "A-1", files, t0); err != nil {
		t.Fatal(err)
	}
	// same card again: no change, no record
	if o, closed, err := Begin(dirs, a, session, "A-1", files, t1); err != nil || len(closed) != 0 || !o.Start.Equal(t0) {
		t.Fatalf("repeat start: %+v %v %v", o, closed, err)
	}
	// another card in another project closes the open span first
	_, closed, err := Begin(dirs, b, session, "B-1", files, t1)
	if err != nil || len(closed) != 1 || closed[0].Card != "A-1" || !closed[0].End.Equal(t1) {
		t.Fatalf("auto close: %+v %v", closed, err)
	}
	if recs, _ := ReadLog(filepath.Join(a, LogFile)); len(recs) != 1 {
		t.Fatalf("log A has %d records", len(recs))
	}
	if st, _ := ReadOpen(filepath.Join(a, StateFile)); len(st) != 0 {
		t.Errorf("A still open: %v", st)
	}

	// stop on the wrong card is refused, and the span stays open
	if _, err := Stop(b, session, "A-1", files, t2); err != ErrNoSpan {
		t.Errorf("stop wrong card: %v", err)
	}
	rec, err := Stop(b, session, "B-1", files, t2)
	if err != nil || rec.Card != "B-1" || rec.ActiveMS != 300000 {
		t.Fatalf("stop: %+v %v", rec, err)
	}
	if _, err := Stop(b, session, "B-1", files, t2); err != ErrNoSpan {
		t.Errorf("second stop: %v", err)
	}
	recs, err := ReadLog(filepath.Join(b, LogFile))
	if err != nil || len(recs) != 1 {
		t.Fatalf("log B: %v %v", recs, err)
	}
	if !strings.Contains(recs[0].Session, "de055402") {
		t.Errorf("session not logged")
	}
}

func TestSpanSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	_, files := transcriptRoot(t, "", "")
	if _, _, err := Begin([]string{dir}, dir, session, "C-1", files, at("2026-12-06T10:00:00Z")); err != nil {
		t.Fatal(err)
	}
	// a fresh read of the state file, as after a restart, still holds the span
	st, err := ReadOpen(filepath.Join(dir, StateFile))
	if err != nil || st[session].Card != "C-1" {
		t.Fatalf("state after restart: %v %v", st, err)
	}
}
