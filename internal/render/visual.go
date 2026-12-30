package render

import (
	"cmp"
	"fmt"
	"html/template"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/util"

	"github.com/zkrhm/pipi/internal/ws"
)

func (r *pageRenderer) table(t ws.Table) template.HTML {
	rows := make([][]template.HTML, len(t.Rows))
	for i, row := range t.Rows {
		rows[i] = make([]template.HTML, len(row))
		for j, c := range row {
			rows[i][j] = r.inline(c.Src, c.Inline)
			if c.Symbol != "" {
				rows[i][j] = r.statusChip(c.Symbol, rows[i][j])
			}
		}
	}
	return r.exec("table", map[string]any{
		"Caption": t.Caption, "Fold": t.Fold, "Head": rows[:t.Header], "Body": rows[t.Header:]})
}

// statusChip shows a table cell's `*sym*` prefix as a chip, coloured by the
// first theme status with that symbol; an unknown symbol gets a neutral chip.
func (r *pageRenderer) statusChip(sym string, text template.HTML) template.HTML {
	class := "chip"
	for _, s := range r.p.Site.Theme.Statuses {
		if s.Symbol == sym {
			class += " " + s.Key
			break
		}
	}
	return template.HTML(`<span class="` + class + `"><i aria-hidden="true">` + template.HTMLEscapeString(sym) + `</i>` + string(text) + `</span>`)
}

func (r *pageRenderer) bars(b ws.Bars) template.HTML {
	if len(b.Series) > 0 {
		return r.seriesBars(b)
	}
	top := 0.0
	for _, x := range b.Rows {
		top = math.Max(top, x.Value)
	}
	type row struct {
		Label, Text string
		Width       template.CSS
		Highlight   bool
	}
	rows := make([]row, len(b.Rows))
	for i, x := range b.Rows {
		rows[i] = row{Label: x.Label, Text: r.barText(x.Text, x.Value, b.Unit), Highlight: x.Highlight,
			Width: barWidth(x.Value, top)}
	}
	return r.exec("bars", map[string]any{"Rows": rows, "Caption": b.Caption})
}

// flow renders a ```flow block: each lane is a row of boxes joined by arrows,
// wrapping on wide pages and stacked downward on phones (see the CSS).
func (r *pageRenderer) flow(f ws.Flow) template.HTML {
	type step struct {
		Edge, Title, Text template.HTML
		Status, Symbol    string
		Unknown           bool
	}
	type lane struct {
		Name  string
		Steps []step
	}
	th := r.p.Site.Theme
	lanes := make([]lane, len(f.Lanes))
	for i, l := range f.Lanes {
		lanes[i].Name = l.Name
		for _, s := range l.Steps {
			st, _ := th.Status(s.Status)
			lanes[i].Steps = append(lanes[i].Steps, step{
				Edge:  r.inline(s.Edge.Src, s.Edge.Inline),
				Title: r.inline(s.Title.Src, s.Title.Inline),
				Text:  r.inline(s.Text.Src, s.Text.Inline),
				// Status is the theme key when known, so only styled keys get a class.
				Status: st.Key, Symbol: st.Symbol, Unknown: s.Unknown,
			})
		}
	}
	return r.exec("flow", map[string]any{"Lanes": lanes, "Caption": f.Caption})
}

// subtasks renders a ```subtasks block: a header counting the rows whose status the
// theme closes, then one row per sub-task with its status chip, id, task and agent.
// The result sits on a muted line under the row, and the detail is folded.
func (r *pageRenderer) subtasks(b ws.Subtasks) template.HTML {
	type row struct {
		ID, Status, Symbol, StatusLabel string
		Task, Result                    template.HTML
		Owners                          []ownerChip
		Detail                          string
	}
	th := r.p.Site.Theme
	rows := make([]row, len(b.Items))
	done := 0
	for i, s := range b.Items {
		st, known := th.Status(s.Status)
		label := st.Label
		if !known {
			label = s.Status // an unknown status is reported by check; show it as written
		}
		var owners []ownerChip
		if s.Agent != "" {
			owners = r.owners([]string{s.Agent})
		}
		if !th.Open(s.Status) {
			done++
		}
		rows[i] = row{ID: s.ID, Status: st.Key, Symbol: st.Symbol, StatusLabel: label,
			Task: r.inline(s.Task.Src, s.Task.Inline), Result: r.inline(s.Result.Src, s.Result.Inline),
			Owners: owners, Detail: s.Detail}
	}
	return r.exec("subtasks", map[string]any{"Rows": rows, "Done": done, "N": len(rows), "T": r.t})
}

// seriesColours is how many ser<N> colour classes pipi.css defines; series past
// that reuse them in order.
const seriesColours = 6

// seriesBars renders a ```bars block with series: stacked rows made of one
// segment per series, or grouped rows with one thin bar per series.
func (r *pageRenderer) seriesBars(b ws.Bars) template.HTML {
	stacked := b.Layout != "grouped"
	class := func(i int) string { return "ser" + strconv.Itoa(i%seriesColours) }
	type legend struct{ Class, Name string }
	type seg struct {
		Class, Title, Text string
		Width              template.CSS
	}
	type row struct {
		Label, Text string
		Width       template.CSS
		Segs        []seg
	}
	var key []legend
	for i, s := range b.Series {
		key = append(key, legend{Class: class(i), Name: s})
	}
	// Stacked bars share the largest row total; grouped bars the largest single value.
	top := 0.0
	for _, x := range b.Rows {
		if stacked {
			top = math.Max(top, sum(x.Values))
			continue
		}
		for _, v := range x.Values {
			top = math.Max(top, v)
		}
	}
	rows := make([]row, len(b.Rows))
	for i, x := range b.Rows {
		rw := row{Label: x.Label}
		if stacked {
			// Segment widths share the bar's own length, so they add up to it.
			pos := 0.0
			for _, v := range x.Values {
				pos += math.Max(v, 0)
			}
			rw.Text = r.barText(x.Text, sum(x.Values), b.Unit)
			rw.Width = barWidth(sum(x.Values), top)
			for j, v := range x.Values {
				rw.Segs = append(rw.Segs, seg{Class: class(j), Title: b.Series[j] + ": " + r.number(v),
					Width: barWidth(v, pos)})
			}
		} else {
			for j, v := range x.Values {
				rw.Segs = append(rw.Segs, seg{Class: class(j), Title: b.Series[j] + ": " + r.number(v),
					Width: barWidth(v, top), Text: r.barText("", v, b.Unit)})
			}
		}
		rows[i] = rw
	}
	return r.exec("seriesbars", map[string]any{"Legend": key, "Rows": rows, "Caption": b.Caption, "Stacked": stacked})
}

// barText is the number a bar shows: its text if set, else v with the unit.
func (r *pageRenderer) barText(text string, v float64, unit string) string {
	if text != "" {
		return text
	}
	text = r.number(v)
	if unit != "" {
		text += " " + unit
	}
	return text
}

// barWidth is v's share of top as a CSS width; non-positive values get none.
func barWidth(v, top float64) template.CSS {
	w := 0.0
	if top > 0 && v > 0 {
		w = v / top * 100
	}
	return template.CSS("width:" + strconv.FormatFloat(w, 'f', 1, 64) + "%")
}

// sum adds xs, rounded to 9 decimals so float noise (0.1+0.2) prints as 0,3.
func sum(xs []float64) float64 {
	t := 0.0
	for _, x := range xs {
		t += x
	}
	return math.Round(t*1e9) / 1e9
}

// number formats v the way the page's language writes it (decimal comma for id).
func (r *pageRenderer) number(v float64) string {
	s := strconv.FormatFloat(v, 'f', -1, 64)
	if r.p.Site.Lang == "id" {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// DAG geometry, in SVG user units.
const (
	nodeW, nodeH = 172, 46
	colGap       = 56
	rowGap       = 14
	pad          = 8
	bandHead     = 22 // label strip above a system band's rows
	bandPad      = 6  // space between a band's edges and its rows
	bandGap      = 10
	// idMax is the longest ID drawn on a node. At 11.5px mono a character is
	// about 7 units. Pill nodes (every work item but type task) lose their rounded ends, so 16
	// IDs with the glyphs fit inside them; an 18-character ID touched the
	// pill edge when rendered. Longer IDs show a number and the legend maps it.
	idMax = 16
)

// typeGlyph marks a work item's type on its DAG node; other types show none.
var typeGlyph = map[string]string{"action": "●", "issue": "▲"}

type dagNode struct {
	c            *ws.Card
	ghost        bool // a dependency outside the selection, drawn dashed
	layer, order int
	deps         []*dagNode
	band         int // index of the node's system in the diagram's bands
	row          int // place among the nodes of its band in its layer
	num          int // 1-based number drawn instead of an ID that is longer than idMax
}

// tasks renders `view: dag`: the selected work items in dependency layers,
// left to right, plus their direct dependencies outside the selection.
func (r *pageRenderer) tasks(t ws.Tasks, section string) template.HTML {
	byID := map[string]*ws.Card{}
	for _, c := range r.p.Cards {
		byID[c.ID] = c
	}
	var sel []*ws.Card
	for _, c := range r.p.Cards {
		if c.Kind == "work" && (t.Section == "" || c.Section == t.Section) && (t.System == "" || c.System == t.System) {
			sel = append(sel, c)
		}
	}
	if t.Focus != "" {
		sel = focus(sel, t.Focus)
	}
	nodes := map[string]*dagNode{}
	var all []*dagNode
	add := func(c *ws.Card, ghost bool) *dagNode {
		n := &dagNode{c: c, ghost: ghost}
		nodes[c.ID] = n
		all = append(all, n)
		return n
	}
	for _, c := range sel {
		add(c, false)
	}
	// Dependencies outside the selection are ghosts: dashed, with no edges of their own.
	for _, c := range sel {
		for _, d := range c.DependsOn {
			if nodes[d] == nil && byID[d] != nil {
				add(byID[d], true)
			}
		}
	}
	for _, n := range all {
		if n.ghost {
			continue
		}
		for _, d := range n.c.DependsOn {
			if dn := nodes[d]; dn != nil {
				n.deps = append(n.deps, dn)
			}
		}
	}
	// Tasks without any edge say nothing in a dependency graph; their cards
	// are listed anyway.
	linked := map[*dagNode]bool{}
	for _, n := range all {
		for _, d := range n.deps {
			linked[n], linked[d] = true, true
		}
	}
	all = slices.DeleteFunc(all, func(n *dagNode) bool { return !linked[n] && n.c.ID != t.Focus })
	slices.SortStableFunc(all, func(a, b *dagNode) int { return ws.CompareID(a.c.ID, b.c.ID) })

	// Longest-path layering. check rejects cycles; the depth guard keeps a
	// broken workspace in serve mode from recursing forever.
	var layer func(n *dagNode, depth int) int
	done := map[*dagNode]bool{}
	layer = func(n *dagNode, depth int) int {
		if done[n] || depth > len(all) {
			return n.layer
		}
		l := 0
		for _, d := range n.deps {
			l = max(l, layer(d, depth+1)+1)
		}
		n.layer, done[n] = l, true
		return l
	}
	cols := 0
	for _, n := range all {
		cols = max(cols, layer(n, 0)+1)
	}
	layers := make([][]*dagNode, cols)
	for _, n := range all {
		n.order = len(layers[n.layer])
		layers[n.layer] = append(layers[n.layer], n)
	}

	// One band per system, in theme order, once the nodes span more than one
	// system. Unknown systems (only seen in serve mode, where check problems
	// do not stop the page) follow the theme's.
	th := r.p.Site.Theme
	var keys []string
	for _, n := range all {
		if !slices.Contains(keys, n.c.System) {
			keys = append(keys, n.c.System)
		}
	}
	slices.SortStableFunc(keys, func(a, b string) int {
		return cmp.Or(sysRank(th, a)-sysRank(th, b), strings.Compare(a, b))
	})
	for _, n := range all {
		n.band = slices.Index(keys, n.c.System)
	}
	multi := len(keys) > 1
	num := 0
	for _, n := range all {
		if len(n.c.ID) > idMax {
			num++
			n.num = num
		}
	}
	order(layers, all)

	// A node's row is its place among the nodes of its band in its layer. A
	// band is as tall as its busiest layer, so the columns stay shared.
	count := map[[2]int]int{}
	bandRows := make([]int, len(keys))
	for _, l := range layers {
		for _, n := range l {
			k := [2]int{n.band, n.layer}
			n.row = count[k]
			count[k]++
			bandRows[n.band] = max(bandRows[n.band], count[k])
		}
	}
	head, inset := 0, 0
	if multi {
		head, inset = bandHead, bandPad
	}
	type band struct {
		Y, H, LY int
		Label    string
		Sys      string
	}
	var bands []band
	innerY := make([]int, len(keys))
	y := pad
	for b, k := range keys {
		h := head + 2*inset + bandRows[b]*nodeH + (bandRows[b]-1)*rowGap
		innerY[b] = y + head + inset
		if multi {
			label := th.SystemLabel(k)
			if label == "" {
				label = k
			}
			bands = append(bands, band{Y: y, H: h, LY: y + 15, Label: label, Sys: sysClass(k)})
		}
		y += h + bandGap
	}
	h := y - bandGap + pad
	pos := func(n *dagNode) (x, y int) {
		return pad + n.layer*(nodeW+colGap), innerY[n.band] + n.row*(nodeH+rowGap)
	}

	type node struct {
		X, Y, TX, TY, T2Y, RX int
		Label, Glyph, Type    string
		Sub, Symbol, Status   string
		Sys, Anchor, Title    string
		Ghost                 bool
	}
	type edge struct {
		D    string
		Done bool
	}
	// The legend lists every node in ID order, under its band when there are bands.
	type item struct {
		Num, ID, Anchor, Symbol, Status, StatusLabel, Title string
	}
	type group struct {
		Label, Sys string
		Items      []item
	}
	groups := make([]group, len(keys))
	if multi {
		for b, bd := range bands {
			groups[b] = group{Label: bd.Label, Sys: bd.Sys}
		}
	}
	var ns []node
	var es []edge
	for _, n := range all {
		x, y := pos(n)
		st, _ := th.Status(n.c.Status)
		full := plain(n.c.Source, n.c.Title)
		title := n.c.ID + " · " + full
		if len(n.c.Owners) > 0 && th.Machine(n.c.Owners[0]) {
			// The gear in the subtitle has no words; the tooltip names the owner's kind.
			title += " · " + n.c.Owners[0] + " (" + r.t.Machine + ")"
		}
		nd := node{X: x, Y: y, TX: x + 10, TY: y + 18, T2Y: y + 36, RX: 7, Label: n.c.ID,
			Sub: nodeSub(n.c, st, th), Symbol: st.Symbol, Status: n.c.Status, Sys: sysClass(n.c.System),
			Ghost: n.ghost, Anchor: anchor(n.c), Title: title}
		if n.num > 0 {
			nd.Label = strconv.Itoa(n.num)
		}
		if g, ok := typeGlyph[n.c.Type]; ok {
			nd.Type, nd.Glyph = n.c.Type, g
		}
		if n.c.Type != "task" {
			nd.RX, nd.TX = nodeH/2, x+16
		}
		ns = append(ns, nd)
		it := item{ID: n.c.ID, Anchor: nd.Anchor, Symbol: st.Symbol, Status: n.c.Status, StatusLabel: st.Label, Title: full}
		if n.num > 0 {
			it.Num = strconv.Itoa(n.num)
		}
		groups[n.band].Items = append(groups[n.band].Items, it)
		for _, d := range n.deps {
			dx, dy := pos(d)
			x1, y1, x2, y2 := dx+nodeW, dy+nodeH/2, x, y+nodeH/2
			mid := (x1 + x2) / 2
			es = append(es, edge{D: fmt.Sprintf("M%d %dC%d %d %d %d %d %d", x1, y1, mid, y1, mid, y2, x2-2, y2),
				Done: !th.Open(d.c.Status)})
		}
	}
	w := 2*pad + cols*nodeW + max(cols-1, 0)*colGap

	// The SVG's label says what the figure holds, so a screen reader gets the
	// same counts per system as the sighted reader gets from the bands.
	aria := strings.TrimSpace(t.Caption + " " + strconv.Itoa(len(all)) + " " + r.t.Cards)
	if multi {
		var parts []string
		for _, g := range groups {
			parts = append(parts, g.Label+" "+strconv.Itoa(len(g.Items)))
		}
		aria += ": " + strings.Join(parts, ", ")
	}
	return r.exec("dag", map[string]any{"W": w, "H": h, "Nodes": ns, "Edges": es, "Bands": bands,
		"Groups": groups, "Aria": aria, "Caption": t.Caption, "Empty": len(all) == 0, "T": r.t})
}

// sysRank is a system's place in the theme; unknown systems sort after all of them.
func sysRank(th *ws.Theme, key string) int {
	for i, s := range th.Systems {
		if s.Key == key {
			return i
		}
	}
	return len(th.Systems)
}

// sysClass is the class that colours a system's nodes and band label. It is
// the same key the card's system pill uses (`.sys.c-<key>`), so a node matches
// its card. na has no pill colour and gets no class; a system pipi.css has no
// colour for (silk, or an unknown key) falls through to the grey default.
func sysClass(key string) string {
	if key == "na" || key == "" {
		return ""
	}
	return "c-" + key
}

// nodeSub is a node's second line: its first owner and status label, whichever exist.
// A machine owner gets a gear in front, as the card chip does.
func nodeSub(c *ws.Card, st ws.Status, th *ws.Theme) string {
	var parts []string
	if len(c.Owners) > 0 {
		o := c.Owners[0]
		if th.Machine(o) {
			o = machineGlyph + " " + o
		}
		parts = append(parts, o)
	}
	if st.Label != "" {
		parts = append(parts, st.Label)
	}
	return strings.Join(parts, " · ")
}

// order reduces edge crossings with a few barycenter sweeps, keeping ID order
// as the tie-break so the layout is deterministic. Nodes of one band stay
// together within a layer.
func order(layers [][]*dagNode, all []*dagNode) {
	dependents := map[*dagNode][]*dagNode{}
	for _, n := range all {
		for _, d := range n.deps {
			dependents[d] = append(dependents[d], n)
		}
	}
	bary := func(ns []*dagNode, fallback float64) float64 {
		if len(ns) == 0 {
			return fallback
		}
		s := 0.0
		for _, n := range ns {
			s += float64(n.order)
		}
		return s / float64(len(ns))
	}
	sweep := func(l []*dagNode, neighbours func(*dagNode) []*dagNode) {
		key := map[*dagNode]float64{}
		for _, n := range l {
			key[n] = bary(neighbours(n), float64(n.order))
		}
		slices.SortStableFunc(l, func(a, b *dagNode) int {
			switch {
			case a.band != b.band:
				return a.band - b.band
			case key[a] < key[b]:
				return -1
			case key[a] > key[b]:
				return 1
			}
			return 0
		})
		for i, n := range l {
			n.order = i
		}
	}
	for range 4 {
		for i := 1; i < len(layers); i++ {
			sweep(layers[i], func(n *dagNode) []*dagNode { return n.deps })
		}
		for i := len(layers) - 2; i >= 0; i-- {
			sweep(layers[i], func(n *dagNode) []*dagNode { return dependents[n] })
		}
	}
}

// focus keeps id plus everything upstream and downstream of it.
func focus(cs []*ws.Card, id string) []*ws.Card {
	by := map[string]*ws.Card{}
	down := map[string][]string{}
	for _, c := range cs {
		by[c.ID] = c
		for _, d := range c.DependsOn {
			down[d] = append(down[d], c.ID)
		}
	}
	keep := map[string]bool{}
	var walk func(id string, next func(string) []string)
	walk = func(id string, next func(string) []string) {
		for _, n := range next(id) {
			if !keep[n] {
				keep[n] = true
				walk(n, next)
			}
		}
	}
	keep[id] = true
	walk(id, func(s string) []string {
		if c := by[s]; c != nil {
			return c.DependsOn
		}
		return nil
	})
	walk(id, func(s string) []string { return down[s] })
	var out []*ws.Card
	for _, c := range cs {
		if keep[c.ID] {
			out = append(out, c)
		}
	}
	return out
}

// plain is the text of an inline subtree, with refs as their target IDs.
func plain(src []byte, n ast.Node) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch c := c.(type) {
		case *ast.Text:
			t := util.UnescapePunctuations(c.Segment.Value(src))
			b.Write(util.ResolveEntityNames(util.ResolveNumericReferences(t)))
			if c.SoftLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(c.Value)
		case *ast.CodeSpan:
			for t := c.FirstChild(); t != nil; t = t.NextSibling() {
				if tx, ok := t.(*ast.Text); ok {
					b.Write(tx.Segment.Value(src))
				}
			}
			return ast.WalkSkipChildren, nil
		case *ws.Ref:
			b.WriteString(c.Target)
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

type progSeg struct {
	Status, Label, Symbol string
	N                     int
	Width                 template.CSS
}

type progRow struct {
	Label                string
	Mark                 template.HTML // marks a machine owner's row
	Done, Open, Pct, All int
	Segs                 []progSeg
}

// progress renders a ```progress block: one bar for every card of the kind on
// the page, then one per system or owner, each split by status with done first.
func (r *pageRenderer) progress(p ws.Progress) template.HTML {
	th := r.p.Site.Theme
	// Done statuses first, then open ones from nearest-done to most urgent.
	var order []ws.Status
	for _, s := range th.Statuses {
		if !th.Open(s.Key) {
			order = append(order, s)
		}
	}
	for i := len(th.Statuses) - 1; i >= 0; i-- {
		if th.Open(th.Statuses[i].Key) {
			order = append(order, th.Statuses[i])
		}
	}
	row := func(label string, cs []*ws.Card) progRow {
		n := map[string]int{}
		for _, c := range cs {
			n[c.Status]++
		}
		pr := progRow{Label: label, All: len(cs)}
		for _, s := range order {
			if n[s.Key] == 0 {
				continue
			}
			if th.Open(s.Key) {
				pr.Open += n[s.Key]
			} else {
				pr.Done += n[s.Key]
			}
			w := float64(n[s.Key]) / float64(len(cs)) * 100
			pr.Segs = append(pr.Segs, progSeg{Status: s.Key, Label: s.Label, Symbol: s.Symbol, N: n[s.Key],
				Width: template.CSS("width:" + strconv.FormatFloat(w, 'f', 2, 64) + "%")})
		}
		if len(cs) > 0 {
			pr.Pct = pr.Done * 100 / len(cs)
		}
		return pr
	}
	var all []*ws.Card
	for _, c := range r.p.Cards {
		if c.Kind == p.Kind && strings.HasPrefix(c.ID, p.Prefix) && (len(p.Type) == 0 || slices.Contains(p.Type, c.Type)) {
			all = append(all, c)
		}
	}
	groups := map[string][]*ws.Card{}
	var keys []string
	put := func(k string, c *ws.Card) {
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], c)
	}
	for _, c := range all {
		switch {
		case p.By == "owner" && len(c.Owners) == 0:
			put(r.t.NoOwner, c)
		case p.By == "owner":
			// A card shared by two owners waits on both, so it counts in each row.
			for _, o := range c.Owners {
				put(o, c)
			}
		case p.By == "type":
			put(th.TypeLabel(c.Type), c)
		default:
			put(th.SystemLabel(c.System), c)
		}
	}
	rank := func(k string) int {
		if p.By == "owner" {
			if i := slices.Index(th.Owners, k); i >= 0 {
				return i
			}
			return len(th.Owners)
		}
		es := th.Systems
		if p.By == "type" {
			es = th.Types
		}
		for i, e := range es {
			if e.Label == k {
				return i
			}
		}
		return len(es)
	}
	slices.SortStableFunc(keys, func(a, b string) int { return rank(a) - rank(b) })
	rows := make([]progRow, len(keys))
	for i, k := range keys {
		rows[i] = row(k, groups[k])
		if p.By == "owner" {
			rows[i].Mark = r.ownerMark(k)
		}
	}
	return r.exec("progress", map[string]any{"Total": row("", all), "Rows": rows, "Caption": p.Caption, "T": r.t})
}
