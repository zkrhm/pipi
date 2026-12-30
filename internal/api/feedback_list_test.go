package api

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// stampedFeedback gives PBPH-A44 three items, written out of time order: an open
// one at 12-01 08:00, an open one at 12-03 10:30 and a resolved one at 12-02 09:00.
// The fixture's PBPH-A43 adds an open item at 12-04 09:15 and a resolved one at 11-28 16:40.
func stampedFeedback(t *testing.T, a *API) {
	t.Helper()
	c, _ := a.GetCard("PBPH-A44", "")
	writeFile(t, filepath.Join(a.root, c.Meta.File), c.Content+"\n## Feedback\n\n"+
		"- [ ] 2026-12-01 08:00 · a\n- [ ] 2026-12-03 10:30 · b\n- [x] 2026-12-02 09:00 · c\n")
}

// stamps joins the At values of items, with the card id of each, for comparison.
func stamps(items []FeedbackItem) string {
	var out []string
	for _, it := range items {
		out = append(out, it.At+" "+it.ID)
	}
	return strings.Join(out, ", ")
}

func TestListFeedbackNewestFirst(t *testing.T) {
	a := workspace(t)
	stampedFeedback(t, a)
	all, err := a.ListFeedback(FeedbackQuery{All: true})
	if err != nil {
		t.Fatal(err)
	}
	want := "2026-12-04 09:15 PBPH-A43, 2026-12-03 10:30 PBPH-A44, 2026-12-02 09:00 PBPH-A44, " +
		"2026-12-01 08:00 PBPH-A44, 2026-11-28 16:40 PBPH-A43"
	if got := stamps(all); got != want {
		t.Errorf("order:\n%s\nwant\n%s", got, want)
	}
	for _, it := range all {
		if it.Kind != "work" || it.Page == "" {
			t.Errorf("card place missing on %+v", it)
		}
	}
	if open, _ := a.ListFeedback(FeedbackQuery{}); stamps(open) != "2026-12-04 09:15 PBPH-A43, 2026-12-03 10:30 PBPH-A44, 2026-12-01 08:00 PBPH-A44" {
		t.Errorf("open order: %s", stamps(open))
	}
}

// An item with no stamp has an empty At: it sorts last and no since matches it.
func TestListFeedbackStamplessItem(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A44", "")
	writeFile(t, filepath.Join(a.root, c.Meta.File), c.Content+"\n## Feedback\n\n- [ ] tanpa tanggal\n")
	all, _ := a.ListFeedback(FeedbackQuery{})
	if last := all[len(all)-1]; last.At != "" || last.Line != "tanpa tanggal" {
		t.Errorf("stampless item not last: %+v", last)
	}
	since, _ := a.ListFeedback(FeedbackQuery{Since: "2000-01-01"})
	for _, it := range since {
		if it.At == "" {
			t.Errorf("stampless item matched since: %+v", it)
		}
	}
}

func TestListFeedbackSince(t *testing.T) {
	a := workspace(t)
	stampedFeedback(t, a)
	cases := []struct {
		since string
		all   bool
		want  string
	}{
		{"2026-12-02", false, "2026-12-04 09:15 PBPH-A43, 2026-12-03 10:30 PBPH-A44"},
		{"2026-12-03 10:30", false, "2026-12-04 09:15 PBPH-A43, 2026-12-03 10:30 PBPH-A44"}, // boundary is included
		{"2026-12-03 10:31", false, "2026-12-04 09:15 PBPH-A43"},
		{"2026-12-04", false, "2026-12-04 09:15 PBPH-A43"},
		{"2026-12-05", false, ""},
		{"2026-12-02 09:00", true, "2026-12-04 09:15 PBPH-A43, 2026-12-03 10:30 PBPH-A44, 2026-12-02 09:00 PBPH-A44"},
		{"2026-12-02 09:01", true, "2026-12-04 09:15 PBPH-A43, 2026-12-03 10:30 PBPH-A44"},
	}
	for _, c := range cases {
		got, err := a.ListFeedback(FeedbackQuery{Since: c.since, All: c.all})
		if err != nil {
			t.Errorf("since %q: %v", c.since, err)
			continue
		}
		if s := stamps(got); s != c.want {
			t.Errorf("since %q all=%v:\n%s\nwant\n%s", c.since, c.all, s, c.want)
		}
	}
	for _, bad := range []string{
		"2026-12-04T09:15", "04-12-2026", "2026-12-4", "2026-02-30", "2026-12-04 9:15",
		"2026-12-04 09:15:00", " 2026-12-04", "yesterday", "2026-12-04 ",
	} {
		if _, err := a.ListFeedback(FeedbackQuery{Since: bad}); !errors.Is(err, ErrInvalid) {
			t.Errorf("since %q accepted: %v", bad, err)
		}
	}
}

func TestListFeedbackLimit(t *testing.T) {
	a := workspace(t)
	stampedFeedback(t, a)
	got, _ := a.ListFeedback(FeedbackQuery{All: true, Limit: 2})
	if s := stamps(got); s != "2026-12-04 09:15 PBPH-A43, 2026-12-03 10:30 PBPH-A44" {
		t.Errorf("limit 2: %s", s)
	}
	if got, _ := a.ListFeedback(FeedbackQuery{Limit: 1}); stamps(got) != "2026-12-04 09:15 PBPH-A43" {
		t.Errorf("limit 1 open: %s", stamps(got))
	}
	if got, _ := a.ListFeedback(FeedbackQuery{All: true}); len(got) != 5 {
		t.Errorf("limit 0 keeps %d, want all 5", len(got))
	}
	if got, _ := a.ListFeedback(FeedbackQuery{Limit: 10}); len(got) != 3 {
		t.Errorf("limit above the count keeps %d, want 3", len(got))
	}
	if _, err := a.ListFeedback(FeedbackQuery{Limit: -1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("negative limit: %v", err)
	}
	if got, _ := a.ListFeedback(FeedbackQuery{Site: "dirjen", Since: "2026-12-03", Limit: 1}); stamps(got) != "2026-12-04 09:15 PBPH-A43" {
		t.Errorf("site, since and limit together: %s", stamps(got))
	}
}
