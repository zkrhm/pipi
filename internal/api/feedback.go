package api

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/zkrhm/pipi/internal/ws"
)

// Feedback is kept in the card file: a `## Feedback` section at the end of the
// body with one checklist item per comment. Open items start `- [ ] `, resolved
// ones `- [x] `. A comment is Markdown: its first line follows the time stamp on
// the item's line, and every further line is indented two spaces under the item,
// so a multi-line comment is still one item. Items are never deleted, so the
// history stays on the card.
const (
	feedbackHeading = "## Feedback"
	feedbackOpen    = "- [ ] "
	feedbackDone    = "- [x] "
	feedbackMax     = 2000 // characters, after trimming
	feedbackTries   = 3    // reads per AddFeedback when another write lands in between
)

// FeedbackItem is one feedback item with the card it sits on. At is the item's
// time stamp, "YYYY-MM-DD HH:MM", empty for an item with none. Line is the text
// after the checkbox, with the lines indented under it, which is what
// ResolveFeedback matches. Page and Kind say where the card is: its page's name
// and its kind (work or decision).
type FeedbackItem struct {
	ID       string `json:"id"`
	Site     string `json:"site"`
	Page     string `json:"page"`
	Kind     string `json:"kind"`
	File     string `json:"file"`
	At       string `json:"at"`
	Line     string `json:"line"`
	Done     bool   `json:"done"`
	Revision string `json:"revision"`
}

// FeedbackQuery narrows ListFeedback. An empty Site means every site. All adds
// resolved items. Since keeps items stamped at or after it, "YYYY-MM-DD" (from
// midnight) or "YYYY-MM-DD HH:MM". Limit keeps the newest that many; 0 keeps all.
type FeedbackQuery struct {
	Site  string
	All   bool
	Since string
	Limit int
}

// AddFeedback appends one open feedback item to a card. text is the comment as
// Markdown. It reads the card and writes back against the revision it read, so
// an edit made in between is a conflict rather than a lost update.
func (a *API) AddFeedback(id, site, text string) (*Result, error) {
	md, err := cleanFeedback(text)
	if err != nil {
		return nil, err
	}
	item := feedbackItem(time.Now().Format("2006-01-02 15:04"), md)
	a.fbMu.Lock()
	defer a.fbMu.Unlock()
	// A conflict means something else wrote the card after the read (an agent,
	// an editor). Read again and add the item to what is there now.
	for try := 1; ; try++ {
		cur, err := a.GetCard(id, site)
		if err != nil {
			return nil, err
		}
		fm, body := splitCard(lf(cur.Content))
		r, err := a.apply(cur.Meta.File, normalize(fm+addFeedbackItem(body, item)), cur.Revision, false, mustExist)
		if !errors.Is(err, ErrConflict) || try == feedbackTries {
			return r, err
		}
	}
}

// ListFeedback returns the feedback items matching q, newest first. Items with
// the same stamp keep the order of their cards, and a card's items run newest first.
func (a *API) ListFeedback(q FeedbackQuery) ([]FeedbackItem, error) {
	since, err := parseSince(q.Since)
	if err != nil {
		return nil, err
	}
	if q.Limit < 0 {
		return nil, fmt.Errorf("%w: limit is %d; it cannot be negative", ErrInvalid, q.Limit)
	}
	w, _ := a.load()
	if q.Site != "" && findSite(w, q.Site) == nil {
		return nil, fmt.Errorf("%w: no site %q in workspace.yaml", ErrNotFound, q.Site)
	}
	out := []FeedbackItem{}
	for _, s := range w.Sites {
		if q.Site != "" && !strings.EqualFold(s.Alias, q.Site) {
			continue
		}
		for _, p := range s.Pages {
			for _, c := range p.Cards {
				lines := feedbackLines(string(c.Source))
				if len(lines) == 0 {
					continue
				}
				rev := a.meta(c, s, p).Revision
				for i := len(lines) - 1; i >= 0; i-- {
					l := lines[i]
					at := stampOf(l.text)
					if (l.done && !q.All) || (since != "" && at < since) {
						continue
					}
					out = append(out, FeedbackItem{ID: c.ID, Site: s.Alias, Page: p.Name, Kind: c.Kind,
						File: c.File, At: at, Line: l.text, Done: l.done, Revision: rev})
				}
			}
		}
	}
	slices.SortStableFunc(out, func(x, y FeedbackItem) int { return strings.Compare(y.At, x.At) })
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// feedbackStamp matches the stamp that opens a feedback line, as AddFeedback writes it.
var feedbackStamp = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2} \d{2}:\d{2}) ·(?: |\n|$)`)

// stampOf returns the stamp a feedback line opens with, or "" when it has none.
func stampOf(line string) string {
	if m := feedbackStamp.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return ""
}

// sinceForm is the shape of a since value: a date, optionally with a time.
var sinceForm = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}( \d{2}:\d{2})?$`)

// parseSince turns a since value into the stamp form that compares with At, or
// "" for no filter. A date alone means midnight.
func parseSince(s string) (string, error) {
	if s == "" {
		return "", nil
	}
	if sinceForm.MatchString(s) {
		layout := "2006-01-02"
		if len(s) > len(layout) {
			layout = "2006-01-02 15:04"
		}
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02 15:04"), nil
		}
	}
	return "", fmt.Errorf(`%w: since is %q; use "YYYY-MM-DD" or "YYYY-MM-DD HH:MM"`, ErrInvalid, s)
}

// ResolveFeedback ticks the open feedback item whose text after `- [ ] ` is
// line, with its indented lines. The revision is required, as for every overwrite.
func (a *API) ResolveFeedback(id, site, line, revision string) (*Result, error) {
	if revision == "" {
		return nil, fmt.Errorf("%w: revision is required: read the card first and pass its revision", ErrInvalid)
	}
	if strings.TrimSpace(line) == "" {
		return nil, fmt.Errorf("%w: line is empty", ErrInvalid)
	}
	cur, err := a.GetCard(id, site)
	if err != nil {
		return nil, err
	}
	if cur.Revision != revision {
		return nil, fmt.Errorf("%w: %s is at revision %s, not %s", ErrConflict, cur.Meta.File, cur.Revision, revision)
	}
	fm, body := splitCard(lf(cur.Content))
	lines := splitBody(body)
	target := -1
	if start, end, ok := feedbackRange(lines); ok {
		for _, it := range feedbackItems(lines, start, end) {
			if !it.done && it.text == line {
				target = it.at
				break
			}
		}
	}
	if target < 0 {
		return nil, fmt.Errorf("%w: no open feedback line %q on %s", ErrNotFound, line, cur.Meta.File)
	}
	lines[target] = feedbackDone + lines[target][len(feedbackOpen):]
	return a.apply(cur.Meta.File, normalize(fm+joinBody(lines)), revision, false, mustExist)
}

// cleanFeedback takes the Markdown of a comment and returns its lines. Trailing
// spaces go, blank lines at either end go, and a run of blank lines inside
// becomes one. It refuses what is empty or too long, rather than cutting, and
// code fences: a fence inside an item would hide the lines after it from the
// section parser.
func cleanFeedback(text string) ([]string, error) {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		l = strings.TrimRight(l, " \t")
		if t := strings.TrimLeft(l, " \t"); strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			return nil, fmt.Errorf("%w: feedback cannot hold a code block; use `code` inside a line", ErrInvalid)
		}
		if l == "" && (len(lines) == 0 || lines[len(lines)-1] == "") {
			continue
		}
		lines = append(lines, l)
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return nil, fmt.Errorf("%w: feedback is empty", ErrInvalid)
	}
	if n := utf8.RuneCountInString(strings.Join(lines, "\n")); n > feedbackMax {
		return nil, fmt.Errorf("%w: feedback is %d characters; the limit is %d", ErrInvalid, n, feedbackMax)
	}
	return lines, nil
}

// splitCard separates a card file into its frontmatter block (kept verbatim,
// with its closing ---) and the body after it.
func splitCard(content string) (fm, body string) {
	_, b, ok := ws.SplitFrontmatter([]byte(content))
	if !ok {
		return "", content
	}
	return content[:len(content)-len(b)], string(b)
}

// lf turns CRLF line endings into LF, so the section rules see one line form.
func lf(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// splitBody cuts a body into lines without a trailing newline.
func splitBody(body string) []string {
	return strings.Split(strings.TrimRight(body, "\n"), "\n")
}

func joinBody(lines []string) string {
	return strings.Join(lines, "\n") + "\n"
}

// feedbackRange finds the ## Feedback section: start is its heading, end is the
// first later line that opens a level-1 or level-2 heading, or len(lines). ok is
// false when there is no such heading. A heading inside a code fence does not count.
func feedbackRange(lines []string) (start, end int, ok bool) {
	start = -1
	var fenceChar byte
	fenceLen := 0 // length of the open code fence; 0 outside a fence
	for i, l := range lines {
		if fenceLen > 0 {
			// Only a fence of the same character, at least as long, with nothing after it closes it.
			if c, n, rest, isFence := fence(l); isFence && c == fenceChar && n >= fenceLen && rest == "" {
				fenceLen = 0
			}
			continue
		}
		if c, n, _, ok := fence(l); ok {
			fenceChar, fenceLen = c, n
			continue
		}
		if start < 0 {
			if strings.TrimRight(l, " \t") == feedbackHeading {
				start = i
			}
			continue
		}
		if strings.HasPrefix(l, "# ") || strings.HasPrefix(l, "## ") {
			return start, i, true
		}
	}
	if start < 0 {
		return 0, 0, false
	}
	return start, len(lines), true
}

// fence reads a code fence line (CommonMark): up to three spaces, then three or
// more backticks or tildes. It returns the character, the run length and what
// follows the run. ok is false for any other line.
func fence(l string) (c byte, n int, rest string, ok bool) {
	t := strings.TrimLeft(l, " ")
	if len(l)-len(t) > 3 || t == "" || (t[0] != '`' && t[0] != '~') {
		return 0, 0, "", false
	}
	c = t[0]
	for n < len(t) && t[n] == c {
		n++
	}
	if n < 3 {
		return 0, 0, "", false
	}
	return c, n, strings.TrimSpace(t[n:]), true
}

// listStart matches a first line that opens a Markdown list.
var listStart = regexp.MustCompile(`^([-+*]|\d+[.)])( |$)`)

// feedbackItem returns the lines of one open checklist item for a comment whose
// Markdown lines are md (trimmed, non-empty at both ends). A comment whose first
// line opens a list puts the stamp alone on the item's line, so the list renders
// as a list and not as text after the stamp.
func feedbackItem(stamp string, md []string) []string {
	var out []string
	if listStart.MatchString(md[0]) {
		out = []string{feedbackOpen + stamp + " ·"}
	} else {
		out = []string{feedbackOpen + stamp + " · " + md[0]}
		md = md[1:]
	}
	for _, l := range md {
		if l != "" {
			l = "  " + l
		}
		out = append(out, l)
	}
	return out
}

// addFeedbackItem returns body with item added at the end of its feedback
// section, creating the section at the end of the body when there is none.
func addFeedbackItem(body string, item []string) string {
	lines := splitBody(body)
	start, end, ok := feedbackRange(lines)
	if !ok {
		return joinBody(append(lines, append([]string{"", feedbackHeading, ""}, item...)...))
	}
	at, items := start+1, false
	for i := start + 1; i < end; i++ {
		if strings.TrimSpace(lines[i]) != "" {
			at, items = i+1, true
		}
	}
	if !items {
		item = append([]string{""}, item...)
	}
	return joinBody(slices.Insert(lines, at, item...))
}

// feedbackLine is one feedback item of a card. at is the index of its checkbox
// line. text is what follows the checkbox and the lines indented under it,
// dedented and joined with newlines.
type feedbackLine struct {
	at   int
	text string
	done bool
}

// feedbackLines lists the feedback items of a card body, open and resolved.
func feedbackLines(body string) []feedbackLine {
	lines := splitBody(lf(body))
	start, end, ok := feedbackRange(lines)
	if !ok {
		return nil
	}
	return feedbackItems(lines, start, end)
}

// feedbackItems lists the checklist items in lines[start:end]. An item runs from
// its checkbox line over the lines indented two spaces below it, and over blank
// lines that are followed by an indented line.
func feedbackItems(lines []string, start, end int) []feedbackLine {
	var out []feedbackLine
	for i := start + 1; i < end; i++ {
		var done bool
		switch {
		case strings.HasPrefix(lines[i], feedbackOpen):
		case strings.HasPrefix(lines[i], feedbackDone):
			done = true
		default:
			continue
		}
		j := i + 1
		for j < end {
			if strings.HasPrefix(lines[j], "  ") {
				j++
				continue
			}
			k := j
			for k < end && strings.TrimSpace(lines[k]) == "" {
				k++
			}
			if k == end || !strings.HasPrefix(lines[k], "  ") {
				break
			}
			j = k
		}
		// Both checkbox prefixes are the same length.
		parts := []string{lines[i][len(feedbackOpen):]}
		for _, l := range lines[i+1 : j] {
			if strings.TrimSpace(l) == "" {
				parts = append(parts, "")
			} else {
				parts = append(parts, strings.TrimPrefix(l, "  "))
			}
		}
		out = append(out, feedbackLine{at: i, text: strings.Join(parts, "\n"), done: done})
		i = j - 1
	}
	return out
}
