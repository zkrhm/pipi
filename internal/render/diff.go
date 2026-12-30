package render

import (
	"html/template"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"

	"github.com/zkrhm/pipi/internal/ws"
)

// diffContext is how many unchanged lines stay visible next to a change; a longer
// unchanged run folds, unless folding would hide fewer than diffMinFold lines.
const (
	diffContext = 3
	diffMinFold = 4
)

type diffOp struct {
	Kind     byte // ' ' unchanged, '-' removed, '+' added
	Old, New int  // 0-based index into before / after; -1 when the line is not on that side
}

// diffCell is one side of a row. Class is "del" or "add" for a changed line,
// "gap" for the blank opposite an added or removed line, "" when unchanged.
type diffCell struct {
	Class, Sign string
	No          int // 1-based line number; 0 on a gap
	Code        template.HTML
}

type diffRow struct {
	Same bool
	L, R diffCell
}

type diffSeg struct {
	Fold bool
	Rows []diffRow
}

// diff renders a ```diff block side by side, like an editor's diff view: the
// before text on the left, the after text on the right, unchanged lines level
// with each other. Within a change the removed and added lines pair up row by
// row, and the words that differ in a pair are marked.
func (r *pageRenderer) diff(d ws.Diff) template.HTML {
	lang := strings.ToLower(d.Lang)
	code := strings.Join(d.After, "\n") + strings.Join(d.Before, "\n")
	if lang == "" && sqlStart.MatchString(code) {
		lang = "sql"
	}
	lx := lexer(lang, code)
	label := ""
	if lx != nil {
		label = strings.ToUpper(lang)
	}
	before, after := highlightLines(lx, d.Before), highlightLines(lx, d.After)

	ops := lineDiff(d.Before, d.After)
	var rows []diffRow
	adds, dels := 0, 0
	for i := 0; i < len(ops); {
		if op := ops[i]; op.Kind == ' ' {
			rows = append(rows, diffRow{Same: true,
				L: diffCell{No: d.Start + op.Old, Code: before[op.Old]},
				R: diffCell{No: d.Start + op.New, Code: after[op.New]}})
			i++
			continue
		}
		var del, add []int
		for ; i < len(ops) && ops[i].Kind != ' '; i++ {
			if ops[i].Kind == '-' {
				del = append(del, ops[i].Old)
			} else {
				add = append(add, ops[i].New)
			}
		}
		dels, adds = dels+len(del), adds+len(add)
		for k := 0; k < max(len(del), len(add)); k++ {
			row := diffRow{L: diffCell{Class: "gap"}, R: diffCell{Class: "gap"}}
			var lm, rm [][2]int
			if k < len(del) && k < len(add) {
				lm, rm = wordChanges(d.Before[del[k]], d.After[add[k]])
			}
			if k < len(del) {
				o := del[k]
				row.L = diffCell{Class: "del", Sign: "−", No: d.Start + o, Code: markRanges(before[o], lm)}
			}
			if k < len(add) {
				n := add[k]
				row.R = diffCell{Class: "add", Sign: "+", No: d.Start + n, Code: markRanges(after[n], rm)}
			}
			rows = append(rows, row)
		}
	}
	bl, al := d.BeforeLabel, d.AfterLabel
	if bl == "" {
		bl = r.t.Before
	}
	if al == "" {
		al = r.t.After
	}
	return r.exec("diff", map[string]any{"Caption": d.Caption, "Label": label, "Before": bl, "After": al,
		"Adds": adds, "Dels": dels, "Segs": foldRows(rows), "T": r.t})
}

// foldRows splits rows into visible runs and folded runs of unchanged lines.
func foldRows(rows []diffRow) []diffSeg {
	var segs []diffSeg
	show := func(rs []diffRow) {
		if len(rs) == 0 {
			return
		}
		if n := len(segs); n > 0 && !segs[n-1].Fold {
			segs[n-1].Rows = append(segs[n-1].Rows, rs...)
			return
		}
		segs = append(segs, diffSeg{Rows: rs})
	}
	for i := 0; i < len(rows); {
		j := i
		for j < len(rows) && rows[j].Same == rows[i].Same {
			j++
		}
		if !rows[i].Same {
			show(rows[i:j])
			i = j
			continue
		}
		lead, trail := diffContext, diffContext // kept after the change above, before the one below
		if i == 0 {
			lead = 0
		}
		if j == len(rows) {
			trail = 0
		}
		if j-i-lead-trail < diffMinFold {
			show(rows[i:j])
		} else {
			show(rows[i : i+lead])
			segs = append(segs, diffSeg{Fold: true, Rows: rows[i+lead : j-trail]})
			show(rows[j-trail : j])
		}
		i = j
	}
	return segs
}

// wordRe splits at underscores too, so PBPH_DB_CDC_USER → PBPH_DB_USER marks only CDC_.
var wordRe = regexp.MustCompile(`[A-Za-z0-9]+|\s+|[^A-Za-z0-9\s]`)

// wordChanges diffs two lines by word and returns, per side, the rune ranges
// that differ. Lines that share less than 40% of their non-space text are a
// rewrite, not an edit: nothing is marked and the row colour says enough.
func wordChanges(a, b string) (am, bm [][2]int) {
	ta, tb := wordRe.FindAllString(a, -1), wordRe.FindAllString(b, -1)
	ops := lineDiff(ta, tb)
	solid := func(t string) int {
		if strings.TrimSpace(t) == "" {
			return 0
		}
		return utf8.RuneCountInString(t)
	}
	same, na, nb := 0, 0, 0
	for _, t := range ta {
		na += solid(t)
	}
	for _, t := range tb {
		nb += solid(t)
	}
	pa, pb := 0, 0
	add := func(rs [][2]int, from, to int) [][2]int {
		if n := len(rs); n > 0 && rs[n-1][1] == from {
			rs[n-1][1] = to
			return rs
		}
		return append(rs, [2]int{from, to})
	}
	for _, op := range ops {
		switch op.Kind {
		case ' ':
			same += solid(ta[op.Old])
			pa += utf8.RuneCountInString(ta[op.Old])
			pb += utf8.RuneCountInString(tb[op.New])
		case '-':
			n := utf8.RuneCountInString(ta[op.Old])
			am = add(am, pa, pa+n)
			pa += n
		case '+':
			n := utf8.RuneCountInString(tb[op.New])
			bm = add(bm, pb, pb+n)
			pb += n
		}
	}
	if same*10 < max(na, nb)*4 {
		return nil, nil
	}
	return am, bm
}

// markRanges wraps the text runes [from, to) of highlighted HTML in <mark>,
// counting an entity as one rune and closing the mark around every tag so the
// result stays well nested.
func markRanges(h template.HTML, rs [][2]int) template.HTML {
	if len(rs) == 0 {
		return h
	}
	s := string(h)
	var b strings.Builder
	pos, ri, open := 0, 0, false
	for i := 0; i < len(s); {
		if s[i] == '<' {
			end := i + strings.IndexByte(s[i:], '>') + 1
			if open {
				b.WriteString("</mark>" + s[i:end] + "<mark>")
			} else {
				b.WriteString(s[i:end])
			}
			i = end
			continue
		}
		for ri < len(rs) && pos >= rs[ri][1] {
			ri++
		}
		in := ri < len(rs) && pos >= rs[ri][0]
		if in != open {
			if in {
				b.WriteString("<mark>")
			} else {
				b.WriteString("</mark>")
			}
			open = in
		}
		n := 1
		if s[i] == '&' {
			n = strings.IndexByte(s[i:], ';') + 1
		} else {
			_, n = utf8.DecodeRuneInString(s[i:])
		}
		b.WriteString(s[i : i+n])
		i += n
		pos++
	}
	if open {
		b.WriteString("</mark>")
	}
	return template.HTML(strings.ReplaceAll(b.String(), "<mark></mark>", ""))
}

// lineDiff returns the edit script from a to b: a longest common subsequence of
// lines, removals before additions within each change. Common head and tail are
// matched first, so the quadratic table only covers the changed middle.
func lineDiff(a, b []string) []diffOp {
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	ops := make([]diffOp, 0, len(a)+len(b))
	for i := 0; i < pre; i++ {
		ops = append(ops, diffOp{' ', i, i})
	}
	ma, mb := a[pre:len(a)-suf], b[pre:len(b)-suf]
	n, m := len(ma), len(mb)
	if n*m > 4_000_000 { // too big to align: show the middle as replaced
		for i := range ma {
			ops = append(ops, diffOp{'-', pre + i, -1})
		}
		for j := range mb {
			ops = append(ops, diffOp{'+', -1, pre + j})
		}
	} else {
		// lcs[i*(m+1)+j] is the LCS length of ma[i:] and mb[j:].
		lcs := make([]int32, (n+1)*(m+1))
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if ma[i] == mb[j] {
					lcs[i*(m+1)+j] = lcs[(i+1)*(m+1)+j+1] + 1
				} else {
					lcs[i*(m+1)+j] = max(lcs[(i+1)*(m+1)+j], lcs[i*(m+1)+j+1])
				}
			}
		}
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && ma[i] == mb[j]:
				ops = append(ops, diffOp{' ', pre + i, pre + j})
				i, j = i+1, j+1
			case i < n && (j == m || lcs[(i+1)*(m+1)+j] >= lcs[i*(m+1)+j+1]):
				ops = append(ops, diffOp{'-', pre + i, -1})
				i++
			default:
				ops = append(ops, diffOp{'+', -1, pre + j})
				j++
			}
		}
	}
	for k := suf; k > 0; k-- {
		ops = append(ops, diffOp{' ', len(a) - k, len(b) - k})
	}
	return ops
}

// highlightLines highlights the text as a whole, so multi-line comments and
// strings keep their colour, and returns it split into lines.
func highlightLines(lx chroma.Lexer, lines []string) []template.HTML {
	if len(lines) == 0 {
		return nil
	}
	out := strings.Split(string(highlight(lx, strings.Join(lines, "\n"))), "\n")
	for i, l := range out {
		// A token spanning lines has its <span> opened on one line and closed on a
		// later one: close it at each line end and reopen it on the next line.
		if open := strings.LastIndex(l, `<span class="`); open >= 0 && !strings.Contains(l[open:], "</span>") {
			out[i] += "</span>"
			if i+1 < len(out) {
				end := strings.IndexByte(l[open:], '>')
				out[i+1] = l[open:open+end+1] + out[i+1]
			}
		}
	}
	res := make([]template.HTML, len(lines))
	for i := range res {
		res[i] = template.HTML(out[i])
	}
	return res
}
