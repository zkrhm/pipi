package render

import (
	"fmt"
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2/lexers"
)

func script(ops []diffOp) string {
	var b strings.Builder
	for _, op := range ops {
		b.WriteByte(op.Kind)
	}
	return b.String()
}

func TestLineDiff(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want string
	}{
		{"", "", ""},
		{"", "x y", "++"},
		{"x y", "", "--"},
		{"a b c", "a b c", "   "},
		{"a b c", "a B c", " -+ "},
		{"a b c d", "a c d e", " -  +"},
		{"a b", "x a b", "+  "},
		{"a x b y c", "a b c", " - - "},
	} {
		a, b := strings.Fields(c.a), strings.Fields(c.b)
		ops := lineDiff(a, b)
		if got := script(ops); got != c.want {
			t.Errorf("lineDiff(%q, %q) = %q, want %q", c.a, c.b, got, c.want)
		}
		for _, op := range ops {
			if op.Kind != '+' && op.Old < 0 || op.Kind != '-' && op.New < 0 {
				t.Errorf("lineDiff(%q, %q): op %+v misses a side", c.a, c.b, op)
			}
			if op.Kind == ' ' && a[op.Old] != b[op.New] {
				t.Errorf("lineDiff(%q, %q): unchanged op pairs %q with %q", c.a, c.b, a[op.Old], b[op.New])
			}
		}
	}
}

func rowsOf(ops []diffOp) []diffRow {
	rows := make([]diffRow, len(ops))
	for i, op := range ops {
		rows[i].Same = op.Kind == ' '
	}
	return rows
}

func TestFoldRows(t *testing.T) {
	ops := lineDiff(strings.Fields("1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20"),
		strings.Fields("1 2 3 4 5 6 7 8 9 10 X 12 13 14 15 16 17 18 19 20"))
	var shape []string
	for _, s := range foldRows(rowsOf(ops)) {
		n := len(s.Rows)
		if s.Fold {
			shape = append(shape, "fold"+string(rune('0'+n)))
		} else {
			shape = append(shape, "show"+string(rune('0'+n)))
		}
	}
	// 10 unchanged, a 2-line change, 9 unchanged: fold 7, show 3+2+3, fold 6.
	if got := strings.Join(shape, " "); got != "fold7 show8 fold6" {
		t.Errorf("segments %q", got)
	}
	// A short unchanged run between changes stays visible.
	ops = lineDiff(strings.Fields("a 1 2 3 4 5 6 7 b"), strings.Fields("A 1 2 3 4 5 6 7 B"))
	if segs := foldRows(rowsOf(ops)); len(segs) != 1 || segs[0].Fold {
		t.Errorf("want one visible segment, got %d", len(segs))
	}
}

func TestWordChanges(t *testing.T) {
	am, bm := wordChanges("  PBPH_DB_CDC_USER: $DEV_PBPH_DB_CDC_USER", "  PBPH_DB_USER: $DEV_PBPH_DB_USER")
	if fmt.Sprint(am) != "[[10 14] [32 36]]" || bm != nil {
		t.Errorf("CDC edit: %v %v", am, bm)
	}
	am, bm = wordChanges("    kolom_sub", "    kolom_sub,")
	if am != nil || fmt.Sprint(bm) != "[[13 14]]" {
		t.Errorf("comma: %v %v", am, bm)
	}
	if am, bm = wordChanges("select a from b", "drop table c;"); am != nil || bm != nil {
		t.Errorf("rewrite should mark nothing: %v %v", am, bm)
	}
}

func TestMarkRanges(t *testing.T) {
	h := highlightLines(lexers.Get("sql"), []string{"select 'a&b', x"})[0]
	// runes 7..12 are 'a&b', inside a string token whose & is an entity.
	got := string(markRanges(h, [][2]int{{7, 12}}))
	want := `<span class="hl-k">select</span> <span class="hl-s"><mark>&#39;a&amp;b&#39;</mark></span>, x`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := markRanges("ab<i>cd</i>", [][2]int{{1, 3}}); got != "a<mark>b</mark><i><mark>c</mark>d</i>" {
		t.Errorf("across a tag: %s", got)
	}
}

func TestHighlightLinesClosesSpans(t *testing.T) {
	got := highlightLines(lexers.Get("sql"), []string{"select 1 /* a", "b", "c */ from t"})
	if len(got) != 3 {
		t.Fatalf("got %d lines", len(got))
	}
	for i, l := range got {
		if o, c := strings.Count(string(l), "<span"), strings.Count(string(l), "</span>"); o != c {
			t.Errorf("line %d unbalanced: %s", i, l)
		}
		if !strings.Contains(string(l), `class="hl-c"`) {
			t.Errorf("line %d lost the comment colour: %s", i, l)
		}
	}
}
