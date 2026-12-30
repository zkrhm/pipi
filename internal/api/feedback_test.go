package api

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// stampRe is one open feedback line as AddFeedback writes it.
var stampRe = regexp.MustCompile(`(?m)^- \[ \] \d{4}-\d{2}-\d{2} \d{2}:\d{2} · `)

func TestAddFeedbackCreatesSection(t *testing.T) {
	a := workspace(t)
	before, _ := a.GetCard("PBPH-A44", "")
	if strings.Contains(before.Content, "## Feedback") {
		t.Fatal("fixture card already has a feedback section")
	}
	r, err := a.AddFeedback("PBPH-A44", "dirjen", "Tolong cek tanggalnya.")
	if err != nil || !r.OK || r.Reverted {
		t.Fatalf("add: %v %+v", err, r)
	}
	after, _ := a.GetCard("PBPH-A44", "")
	if !strings.HasPrefix(after.Content, strings.TrimRight(before.Content, "\n")+"\n\n## Feedback\n\n") {
		t.Fatalf("section not created at the end:\n%s", after.Content)
	}
	tail := strings.TrimPrefix(after.Content, strings.TrimRight(before.Content, "\n")+"\n\n## Feedback\n\n")
	if !stampRe.MatchString(tail) || !strings.HasSuffix(tail, " · Tolong cek tanggalnya.\n") {
		t.Errorf("line shape: %q", tail)
	}
	if d, _, _ := a.Check(""); d.Errors() != 0 {
		t.Errorf("feedback introduced errors: %v", d)
	}
}

func TestAddFeedbackAppendsToExistingSection(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	if _, err := a.AddFeedback("PBPH-A43", "", "Ketiga."); err != nil {
		t.Fatal(err)
	}
	after, _ := a.GetCard("PBPH-A43", "")
	if strings.Count(after.Content, "## Feedback") != 1 {
		t.Fatalf("second feedback section:\n%s", after.Content)
	}
	if !strings.HasPrefix(after.Content, strings.TrimRight(c.Content, "\n")+"\n") {
		t.Fatalf("existing text moved:\n%s", after.Content)
	}
	if !regexp.MustCompile(`(?s)sudah benar\.\n- \[ \] \d{4}-\d{2}-\d{2} \d{2}:\d{2} · Ketiga\.\n$`).MatchString(after.Content) {
		t.Errorf("new line not after the last one:\n%s", after.Content)
	}
}

func TestAddFeedbackRefusesEmpty(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A44", "")
	for _, text := range []string{"", "   ", "\n\t\n \r\n"} {
		if _, err := a.AddFeedback("PBPH-A44", "", text); !errors.Is(err, ErrInvalid) {
			t.Errorf("text %q: %v", text, err)
		}
	}
	if again, _ := a.GetCard("PBPH-A44", ""); again.Revision != c.Revision {
		t.Error("refused feedback changed the card")
	}
}

// lineStampRe is the stamp that opens an item's text in ListFeedback's Line.
var lineStampRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2} ·(?: |\n|$)`)

// itemOf returns the open feedback item of id that ListFeedback reports, without its stamp.
func itemOf(t *testing.T, a *API, id string) string {
	t.Helper()
	items, _ := a.ListFeedback(FeedbackQuery{})
	for _, it := range items {
		if it.ID == id {
			return lineStampRe.ReplaceAllString(it.Line, "")
		}
	}
	t.Fatalf("no open feedback on %s", id)
	return ""
}

// A comment is Markdown, stored as one checklist item: its lines follow the
// first, indented under it, and blank lines inside stay.
func TestAddFeedbackStoresMarkdownAsOneItem(t *testing.T) {
	a := workspace(t)
	text := "Perlu **cek** tanggalnya:\n- `tgl` harus 2026\n- lihat [sumber](https://example.com)\n\nTerima kasih"
	if _, err := a.AddFeedback("PBPH-A44", "", text); err != nil {
		t.Fatal(err)
	}
	c, _ := a.GetCard("PBPH-A44", "")
	stored := regexp.MustCompile(`(?m)^- \[ \] \d{4}-\d{2}-\d{2} \d{2}:\d{2} · ` +
		regexp.QuoteMeta("Perlu **cek** tanggalnya:\n  - `tgl` harus 2026\n  - lihat [sumber](https://example.com)\n\n  Terima kasih") + `\n$`)
	if !stored.MatchString(c.Content) {
		t.Errorf("stored item:\n%s", c.Content)
	}
	if got := itemOf(t, a, "PBPH-A44"); got != text {
		t.Errorf("listed text = %q, want %q", got, text)
	}
	if d, _, _ := a.Check(""); d.Errors() != 0 {
		t.Errorf("multi-line feedback introduced errors: %v", d)
	}
}

// A comment that opens with a list puts the stamp on its own line, so the list
// is a list under the item and not text after the stamp.
func TestAddFeedbackListFirstLine(t *testing.T) {
	a := workspace(t)
	if _, err := a.AddFeedback("PBPH-A44", "", "- satu\n- dua"); err != nil {
		t.Fatal(err)
	}
	c, _ := a.GetCard("PBPH-A44", "")
	if !regexp.MustCompile(`(?m)^- \[ \] \d{4}-\d{2}-\d{2} \d{2}:\d{2} ·\n  - satu\n  - dua\n$`).MatchString(c.Content) {
		t.Errorf("stored item:\n%s", c.Content)
	}
	if got := itemOf(t, a, "PBPH-A44"); got != "- satu\n- dua" {
		t.Errorf("listed text = %q", got)
	}
}

// A line break in the comment is a Markdown hard break: a backslash at the end
// of the line, which the next indented line continues.
func TestAddFeedbackHardLineBreak(t *testing.T) {
	a := workspace(t)
	if _, err := a.AddFeedback("PBPH-A44", "", "Baris satu\\\nBaris dua"); err != nil {
		t.Fatal(err)
	}
	c, _ := a.GetCard("PBPH-A44", "")
	if !strings.HasSuffix(c.Content, " · Baris satu\\\n  Baris dua\n") {
		t.Errorf("stored item:\n%s", c.Content)
	}
	if got := itemOf(t, a, "PBPH-A44"); got != "Baris satu\\\nBaris dua" {
		t.Errorf("listed text = %q", got)
	}
}

// A code fence would hide the lines after it from the section parser, so the
// comment is refused and the card is left alone.
func TestAddFeedbackRefusesCodeFence(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A44", "")
	for _, text := range []string{"contoh:\n```\nx\n```", "~~~\nx\n~~~", "  ```go\nx", "x\n\t```\nafter", "x\n\t~~~\nafter"} {
		if _, err := a.AddFeedback("PBPH-A44", "", text); !errors.Is(err, ErrInvalid) {
			t.Errorf("text %q: %v", text, err)
		}
	}
	if again, _ := a.GetCard("PBPH-A44", ""); again.Revision != c.Revision {
		t.Error("refused feedback changed the card")
	}
}

// The item's indented lines stop before the next heading, so a section after
// the feedback keeps its place.
func TestAddFeedbackMultiLineBeforeHeading(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A44", "")
	content := c.Content + "\n## Feedback\n\n- [ ] lama\n\n## Lampiran\n\nteks\n"
	writeFile(t, filepath.Join(a.root, c.Meta.File), content)

	if _, err := a.AddFeedback("PBPH-A44", "", "satu\nkedua"); err != nil {
		t.Fatal(err)
	}
	after, _ := a.GetCard("PBPH-A44", "")
	at := strings.Index(after.Content, " · satu\n  kedua\n")
	if at < 0 || at > strings.Index(after.Content, "## Lampiran") {
		t.Errorf("item not in the feedback section:\n%s", after.Content)
	}
	items, _ := a.ListFeedback(FeedbackQuery{})
	found := false
	for _, it := range items {
		found = found || lineStampRe.ReplaceAllString(it.Line, "") == "satu\nkedua"
	}
	if !found {
		t.Errorf("multi-line item not listed: %+v", items)
	}
}

// Parsing: an item takes the lines indented under it and the blank lines
// between them, and stops at an unindented line.
func TestFeedbackLinesParsesIndentedItems(t *testing.T) {
	body := "\n## Feedback\n\n" +
		"- [ ] 2026-12-06 10:00 · Pertama\n" +
		"  Kedua\\\n" +
		"  Ketiga\n" +
		"\n" +
		"  - empat\n" +
		"\n" +
		"  Lima\n" +
		"catatan tanpa indent\n" +
		"- [x] 2026-12-06 11:00 · tunggal\n" +
		"- [ ] 2026-12-06 12:00 ·\n" +
		"  - satu\n"
	got := feedbackLines(body)
	want := []feedbackLine{
		{at: 3, text: "2026-12-06 10:00 · Pertama\nKedua\\\nKetiga\n\n- empat\n\nLima"},
		{at: 11, text: "2026-12-06 11:00 · tunggal", done: true},
		{at: 12, text: "2026-12-06 12:00 ·\n- satu"},
	}
	if len(got) != len(want) {
		t.Fatalf("items = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// A multi-line item is ticked as a whole: its first line alone does not match,
// and the lines under it stay as they were.
func TestResolveFeedbackMultiLineItem(t *testing.T) {
	a := workspace(t)
	if _, err := a.AddFeedback("PBPH-A44", "", "Satu\n- dua\n- tiga"); err != nil {
		t.Fatal(err)
	}
	items, _ := a.ListFeedback(FeedbackQuery{})
	var multi FeedbackItem
	for _, it := range items {
		if it.ID == "PBPH-A44" {
			multi = it
		}
	}
	c, _ := a.GetCard("PBPH-A44", "")
	if _, err := a.ResolveFeedback("PBPH-A44", "", lineStampRe.FindString(multi.Line), c.Revision); !errors.Is(err, ErrNotFound) {
		t.Fatalf("first line alone matched: %v", err)
	}
	if r, err := a.ResolveFeedback("PBPH-A44", "", multi.Line, multi.Revision); err != nil || !r.OK {
		t.Fatalf("resolve: %v %+v", err, r)
	}
	after, _ := a.GetCard("PBPH-A44", "")
	if !regexp.MustCompile(`(?m)^- \[x\] \d{4}-\d{2}-\d{2} \d{2}:\d{2} · Satu\n  - dua\n  - tiga\n$`).MatchString(after.Content) {
		t.Errorf("item not ticked as a whole:\n%s", after.Content)
	}
	if open, _ := a.ListFeedback(FeedbackQuery{}); len(open) != 1 || open[0].ID != "PBPH-A43" {
		t.Errorf("open after resolve: %+v", open)
	}
}

func TestAddFeedbackLengthLimit(t *testing.T) {
	a := workspace(t)
	// Counted in characters, not bytes: 2000 two-byte letters fit.
	if _, err := a.AddFeedback("PBPH-A44", "", strings.Repeat("ä", 2000)); err != nil {
		t.Fatalf("2000 characters refused: %v", err)
	}
	if _, err := a.AddFeedback("PBPH-A44", "", strings.Repeat("a", 2001)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("2001 characters accepted: %v", err)
	}
}

// An edit made between the read and the write is never overwritten: the add
// reads again and puts its line on top of the outside edit.
func TestAddFeedbackRereadsAfterOutsideEdit(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A44", "")
	path := filepath.Join(a.root, c.Meta.File)
	outside := c.Content + "\nCatatan dari luar.\n"
	calls := 0
	hookAt(t, "before-write", func() {
		if calls++; calls == 1 {
			writeFile(t, path, outside)
		}
	})

	if _, err := a.AddFeedback("PBPH-A44", "", "Ada yang salah."); err != nil {
		t.Fatalf("add after one outside edit: %v", err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "Catatan dari luar.\n\n## Feedback") || !strings.Contains(string(b), " · Ada yang salah.\n") {
		t.Errorf("outside edit lost or line missing:\n%s", b)
	}
}

// When every attempt conflicts, the add gives up with a conflict and writes nothing of its own.
func TestAddFeedbackGivesUpAfterRepeatedConflicts(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A44", "")
	path := filepath.Join(a.root, c.Meta.File)
	calls := 0
	hookAt(t, "before-write", func() {
		calls++
		writeFile(t, path, c.Content+"\nedit "+strings.Repeat("x", calls)+"\n")
	})

	if _, err := a.AddFeedback("PBPH-A44", "", "Ada yang salah."); !errors.Is(err, ErrConflict) {
		t.Fatalf("add under constant conflict: %v", err)
	}
	if calls != feedbackTries {
		t.Errorf("attempts = %d, want %d", calls, feedbackTries)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "Ada yang salah.") {
		t.Errorf("line written despite conflicts:\n%s", b)
	}
}

// Feedback adds from several goroutines all land: they serialize on the card.
func TestConcurrentAddsAllLand(t *testing.T) {
	a := workspace(t)
	const n = 8
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		go func(i int) {
			_, err := a.AddFeedback("PBPH-A44", "", "pesan "+strconv.Itoa(i))
			errs <- err
		}(i)
	}
	for i := 0; i < n; i++ {
		if err := <-errs; err != nil {
			t.Errorf("concurrent add: %v", err)
		}
	}
	items, _ := a.ListFeedback(FeedbackQuery{Site: "dirjen"})
	found := 0
	for _, it := range items {
		if it.ID == "PBPH-A44" {
			found++
		}
	}
	if found != n {
		t.Errorf("%d of %d lines landed", found, n)
	}
}

// A CRLF card with a feedback section keeps one section after an add.
func TestAddFeedbackCRLFBodyKeepsOneSection(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	fm, body := splitCard(c.Content)
	crlf := fm + strings.ReplaceAll(body, "\n", "\r\n")
	writeFile(t, filepath.Join(a.root, c.Meta.File), crlf)

	if _, err := a.AddFeedback("PBPH-A43", "", "Baris baru."); err != nil {
		t.Fatalf("add: %v", err)
	}
	after, _ := a.GetCard("PBPH-A43", "")
	if n := strings.Count(after.Content, "## Feedback"); n != 1 {
		t.Errorf("%d feedback sections:\n%s", n, after.Content)
	}
	items, _ := a.ListFeedback(FeedbackQuery{Site: "dirjen", All: true})
	if len(items) != 3 {
		t.Errorf("items = %+v", items)
	}
}

// A longer fence holds a shorter one inside it: a ``` line does not close a
// ```` fence, so a "## Feedback" example inside it is not a section.
func TestFeedbackHeadingInsideLongerFence(t *testing.T) {
	body := "\n### T\n\n````\n```\n## Feedback\n- [ ] fake\n```\n````\n"
	want := body + "\n## Feedback\n\n- [ ] x\n"
	if got := addFeedbackItem(body, []string{"- [ ] x"}); got != want {
		t.Errorf("long fence:\n%q\nwant\n%q", got, want)
	}
	if items := feedbackLines(body); len(items) != 0 {
		t.Errorf("fenced example read as feedback: %+v", items)
	}
}

func TestListFeedbackOpenAndAll(t *testing.T) {
	a := workspace(t)
	open, err := a.ListFeedback(FeedbackQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Done || open[0].ID != "PBPH-A43" || open[0].Site != "dirjen" {
		t.Fatalf("open = %+v", open)
	}
	if open[0].Line != "2026-12-04 09:15 · Tolong cantumkan tanggal uji realtime di kartu ini." {
		t.Errorf("line = %q", open[0].Line)
	}
	c, _ := a.GetCard("PBPH-A43", "")
	if open[0].Revision != c.Revision || open[0].File != c.Meta.File {
		t.Errorf("revision/file = %q %q", open[0].Revision, open[0].File)
	}

	all, _ := a.ListFeedback(FeedbackQuery{Site: "dirjen", All: true})
	if len(all) != 2 || !all[1].Done || all[1].Line != "2026-11-28 16:40 · Owner di kartu ini sudah benar." {
		t.Fatalf("all = %+v", all)
	}
	if none, _ := a.ListFeedback(FeedbackQuery{}); none == nil {
		t.Error("empty list is nil, which serializes as null")
	}
	if _, err := a.ListFeedback(FeedbackQuery{Site: "nope"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown site: %v", err)
	}
}

func TestResolveFeedbackTicksLine(t *testing.T) {
	a := workspace(t)
	items, _ := a.ListFeedback(FeedbackQuery{})
	line, rev := items[0].Line, items[0].Revision
	r, err := a.ResolveFeedback("PBPH-A43", "", line, rev)
	if err != nil || !r.OK {
		t.Fatalf("resolve: %v %+v", err, r)
	}
	c, _ := a.GetCard("PBPH-A43", "")
	if !strings.Contains(c.Content, "- [x] "+line+"\n") || strings.Contains(c.Content, "- [ ] "+line) {
		t.Errorf("line not ticked:\n%s", c.Content)
	}
	if open, _ := a.ListFeedback(FeedbackQuery{}); len(open) != 0 {
		t.Errorf("open after resolve: %+v", open)
	}
	if all, _ := a.ListFeedback(FeedbackQuery{All: true}); len(all) != 2 {
		t.Errorf("resolved line dropped: %+v", all)
	}
	if _, err := a.ResolveFeedback("PBPH-A43", "", line, rev); !errors.Is(err, ErrConflict) {
		t.Errorf("old revision accepted: %v", err)
	}
}

func TestResolveFeedbackNotFound(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	if _, err := a.ResolveFeedback("PBPH-A43", "", "tidak ada", c.Revision); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing line: %v", err)
	}
	// The ticked line is no longer open, so it cannot be ticked again.
	if _, err := a.ResolveFeedback("PBPH-A43", "", "2026-11-28 16:40 · Owner di kartu ini sudah benar.", c.Revision); !errors.Is(err, ErrNotFound) {
		t.Errorf("resolved line matched as open: %v", err)
	}
	if _, err := a.ResolveFeedback("PBPH-A43", "", "2026-12-04 09:15 · Tolong cantumkan tanggal uji realtime di kartu ini.", ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("no revision: %v", err)
	}
	if _, err := a.ResolveFeedback("PBPH-A44", "", "anything", ""); !errors.Is(err, ErrInvalid) {
		t.Errorf("no revision on a card without feedback: %v", err)
	}
}

func TestAddFeedbackItemSection(t *testing.T) {
	// A section ends at the next level 1 or 2 heading; a heading inside a code
	// fence is not a section.
	body := "\n### T\n\n## Feedback\n\n- [ ] a\n\n## Other\n\ntext\n"
	want := "\n### T\n\n## Feedback\n\n- [ ] a\n- [ ] x\n\n## Other\n\ntext\n"
	if got := addFeedbackItem(body, []string{"- [ ] x"}); got != want {
		t.Errorf("before a heading:\n%q\nwant\n%q", got, want)
	}
	fenced := "\n### T\n\n```\n## Feedback\n- [ ] fake\n```\n"
	want = fenced + "\n## Feedback\n\n- [ ] x\n"
	if got := addFeedbackItem(fenced, []string{"- [ ] x"}); got != want {
		t.Errorf("fenced heading:\n%q\nwant\n%q", got, want)
	}
	empty := "\n### T\n\n## Feedback\n"
	want = "\n### T\n\n## Feedback\n\n- [ ] x\n"
	if got := addFeedbackItem(empty, []string{"- [ ] x"}); got != want {
		t.Errorf("empty section:\n%q\nwant\n%q", got, want)
	}
}
