package metrics

import (
	"testing"
)

// stampLine is a transcript line of no particular kind, stamped ts: a user message or a tool result.
func stampLine(ts string) string {
	return `{"type":"user","timestamp":"` + ts + `","message":{"role":"user"}}` + "\n"
}

// A card can be worked on inside one turn: start and stop fall between two lines of
// the same turn and no turn_duration line exists. The span still counts its time.
func TestActiveTimeInsideOneTurn(t *testing.T) {
	main := stampLine("2026-12-06T10:00:10Z") + stampLine("2026-12-06T10:00:40Z")
	_, files := transcriptRoot(t, main, "")
	ms, err := Measure(files, at("2026-12-06T10:00:00Z"), at("2026-12-06T10:01:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	// 10s from start to the first line, 30s between the lines, 20s to stop
	if ms != 60000 {
		t.Errorf("active = %d ms, want 60000", ms)
	}
}

// A silence longer than IdleGap is waiting: each gap counts up to the cap, no more.
func TestActiveTimeCapsIdleGaps(t *testing.T) {
	main := stampLine("2026-12-06T10:00:30Z") + stampLine("2026-12-06T10:20:00Z")
	_, files := transcriptRoot(t, main, "")
	ms, err := Measure(files, at("2026-12-06T10:00:00Z"), at("2026-12-06T10:20:10Z"))
	if err != nil {
		t.Fatal(err)
	}
	// 30s, then 1170s capped to IdleGap (300s), then 10s to stop
	want := int64((30 + 300 + 10) * 1000)
	if IdleGap.Milliseconds() != 300000 {
		t.Fatalf("IdleGap = %v, the rule this test states is 5 minutes", IdleGap)
	}
	if ms != want {
		t.Errorf("active = %d ms, want %d", ms, want)
	}
}

// Parallel subagents overlap in wall time: their lines merge with the main transcript's,
// so the span counts the clock once, not once per agent.
func TestActiveTimeMergesSubagentsWallClock(t *testing.T) {
	main := stampLine("2026-12-06T10:00:10Z") + stampLine("2026-12-06T10:00:50Z")
	sub := stampLine("2026-12-06T10:00:20Z") + stampLine("2026-12-06T10:00:40Z")
	_, files := transcriptRoot(t, main, sub)
	ms, err := Measure(files, at("2026-12-06T10:00:00Z"), at("2026-12-06T10:01:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	// stamps 0, 10, 20, 40, 50, 60 seconds: every gap is at most 20s, and the sum is 60s
	if ms != 60000 {
		t.Errorf("active = %d ms, want 60000 (wall clock, not per agent)", ms)
	}
}

// A span with no lines in it still shows the time it covered, up to the idle cap.
func TestActiveTimeWithNoLines(t *testing.T) {
	_, files := transcriptRoot(t, "", "")
	ms, err := Measure(files, at("2026-12-06T10:00:00Z"), at("2026-12-06T10:02:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if ms != 120000 {
		t.Errorf("active = %d ms, want 120000", ms)
	}
}
