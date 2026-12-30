// Package metrics logs the time an agent spends on a card. A card's
// span is opened and closed over HTTP by pipi serve; the time is read from
// the agent's Claude Code transcript, never typed in.
package metrics

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// LogFile and StateFile sit in each project folder: the closed spans, and the spans still open.
const (
	LogFile   = "metrics.jsonl"
	StateFile = "metrics.open.json"
)

// ErrNoTranscript means no transcript of the session is under the roots.
var ErrNoTranscript = errors.New("no transcript for this session")

// ErrNoSpan means the session has no open span on that card to stop.
var ErrNoSpan = errors.New("no open span for this session on this card")

var uuidRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ValidSession reports whether s is a UUID, the only form a session id may take.
func ValidSession(s string) bool { return uuidRE.MatchString(s) }

// Record is one line of metrics.jsonl: the time between a start and a stop on one card.
// A tokens field written by an older pipi is ignored.
type Record struct {
	Card     string    `json:"card"`
	Session  string    `json:"session"`
	Start    time.Time `json:"start"`
	End      time.Time `json:"end"`
	ActiveMS int64     `json:"active_ms"`
}

// Open is a span that has started and not stopped yet.
type Open struct {
	Card  string    `json:"card"`
	Start time.Time `json:"start"`
}

// ReadLog returns the records of a metrics.jsonl; a missing file has none.
func ReadLog(path string) ([]Record, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Record
	for i, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var r Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return nil, fmt.Errorf("line %d: %v", i+1, err)
		}
		out = append(out, r)
	}
	return out, nil
}

// AppendLog adds one record as a line at the end of metrics.jsonl.
func AppendLog(path string, r Record) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(b, '\n'))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// ReadOpen returns the open spans of a project, by session; a missing state file has none.
func ReadOpen(path string) (map[string]Open, error) {
	out := map[string]Open{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// WriteOpen replaces the state file, through a temporary file so a crash never leaves it half written.
func WriteOpen(path string, open map[string]Open) error {
	b, err := json.MarshalIndent(open, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Locate finds the transcript files of a session under the roots: each root is a
// Claude Code projects folder, holding <cwd-slug>/<session>.jsonl and, beside it,
// <session>/subagents/agent-*.jsonl. The session must already be a valid UUID.
func Locate(roots []string, session string) ([]string, error) {
	if !ValidSession(session) {
		return nil, ErrNoTranscript
	}
	var main, subs []string
	for _, root := range roots {
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			proj := filepath.Join(root, e.Name())
			if f := filepath.Join(proj, session+".jsonl"); isFile(f) {
				main = append(main, f)
			}
			agents, _ := os.ReadDir(filepath.Join(proj, session, "subagents"))
			for _, a := range agents {
				n := a.Name()
				if !a.IsDir() && strings.HasPrefix(n, "agent-") && strings.HasSuffix(n, ".jsonl") {
					subs = append(subs, filepath.Join(proj, session, "subagents", n))
				}
			}
		}
	}
	if len(main) == 0 {
		return nil, ErrNoTranscript
	}
	return append(main, subs...), nil
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

// IdleGap caps the time between two transcript lines that still counts as work; a longer
// silence is the agent waiting, not working.
const IdleGap = 5 * time.Minute

// transcriptLine is the part of a transcript line that is read: when it happened.
type transcriptLine struct {
	Timestamp string `json:"timestamp"`
}

// Measure reads the transcript files of one span and returns its active time in milliseconds.
// Active time is wall-clock: the timestamps of every line in the span, from the main and
// subagent transcripts, are merged with the span's start and stop, and each gap between
// neighbours counts up to IdleGap. Parallel subagents overlap in time, so they count once.
func Measure(files []string, start, end time.Time) (int64, error) {
	var stamps []int64
	inSpan := func(t time.Time) bool { return !t.Before(start) && !t.After(end) }
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			return 0, err
		}
		r := bufio.NewReader(fh)
		for {
			b, rerr := r.ReadBytes('\n')
			if len(b) > 0 {
				var l transcriptLine
				if json.Unmarshal(b, &l) == nil {
					at, perr := time.Parse(time.RFC3339Nano, l.Timestamp)
					if perr == nil && inSpan(at) {
						stamps = append(stamps, at.UnixNano())
					}
				}
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				fh.Close()
				return 0, rerr
			}
		}
		fh.Close()
	}
	return activeMS(stamps, start, end), nil
}

// activeMS merges the line timestamps with the span's ends and sums the gaps between
// neighbours, each capped at IdleGap. Stamps lie inside the span already.
func activeMS(stamps []int64, start, end time.Time) int64 {
	pts := append(append([]int64{start.UnixNano()}, stamps...), end.UnixNano())
	slices.Sort(pts)
	var total int64
	for i := 1; i < len(pts); i++ {
		total += min(pts[i]-pts[i-1], int64(IdleGap))
	}
	return total / int64(time.Millisecond)
}

// Summary is one card's logged time: its totals over every closed span, and whether a span is open.
type Summary struct {
	Card     string `json:"card"`
	Open     bool   `json:"open"`
	Spans    int    `json:"spans"`
	ActiveMS int64  `json:"active_ms"`
}

// Summarize totals the records of card from a project's log.
func Summarize(card string, recs []Record, open bool) Summary {
	s := Summary{Card: card, Open: open}
	for _, r := range recs {
		if r.Card != card {
			continue
		}
		s.Spans++
		s.ActiveMS += r.ActiveMS
	}
	return s
}

// Begin opens a span for session on card in dir. Any span the session has open in
// dirs (the folders of the workspace's projects) is closed first, so a session has at
// most one open span; the records it closed are returned. A start on the card that is
// already open changes nothing.
func Begin(dirs []string, dir, session, card string, files []string, now time.Time) (Open, []Record, error) {
	state := filepath.Join(dir, StateFile)
	own, err := ReadOpen(state)
	if err != nil {
		return Open{}, nil, err
	}
	if o, ok := own[session]; ok && o.Card == card {
		return o, nil, nil
	}
	var closed []Record
	for _, d := range dirs {
		st, err := ReadOpen(filepath.Join(d, StateFile))
		if err != nil {
			return Open{}, nil, err
		}
		if o, ok := st[session]; ok {
			rec, err := closeSpan(d, session, o, files, now)
			if err != nil {
				return Open{}, closed, err
			}
			closed = append(closed, rec)
		}
	}
	own, err = ReadOpen(state)
	if err != nil {
		return Open{}, closed, err
	}
	o := Open{Card: card, Start: now}
	own[session] = o
	return o, closed, WriteOpen(state, own)
}

// Stop closes the session's open span on card in dir and appends its record.
func Stop(dir, session, card string, files []string, now time.Time) (Record, error) {
	st, err := ReadOpen(filepath.Join(dir, StateFile))
	if err != nil {
		return Record{}, err
	}
	o, ok := st[session]
	if !ok || o.Card != card {
		return Record{}, ErrNoSpan
	}
	return closeSpan(dir, session, o, files, now)
}

// closeSpan measures the span, appends its record, then drops it from the state. The
// record is written first: if the state write fails, a later stop would log it twice,
// which is better than losing it.
func closeSpan(dir, session string, o Open, files []string, now time.Time) (Record, error) {
	ms, err := Measure(files, o.Start, now)
	if err != nil {
		return Record{}, err
	}
	rec := Record{Card: o.Card, Session: session, Start: o.Start, End: now, ActiveMS: ms}
	if err := AppendLog(filepath.Join(dir, LogFile), rec); err != nil {
		return Record{}, err
	}
	state := filepath.Join(dir, StateFile)
	st, err := ReadOpen(state)
	if err != nil {
		return rec, err
	}
	delete(st, session)
	return rec, WriteOpen(state, st)
}
