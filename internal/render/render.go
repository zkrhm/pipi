// Package render turns a validated page into one self-contained HTML file.
package render

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"

	"github.com/zkrhm/pipi/internal/metrics"
	"github.com/zkrhm/pipi/internal/ws"
)

//go:embed assets
var assets embed.FS

var (
	tmpl = template.Must(template.New("").ParseFS(assets, "assets/page.html"))
	css  = mustRead("assets/pipi.css")
	js   = mustRead("assets/pipi.js")
)

// paletteCSS restyles the page for a site's palette: the accent and the tinted
// surfaces per colour scheme, then the chrome rules that use them. It repeats
// the base stylesheet's selectors for each scheme so it wins over them; an
// empty name adds nothing.
func paletteCSS(name string) string {
	if name == "" {
		return ""
	}
	p := ws.Palettes[name]
	return ":root{" + paletteVars(p.Light, ws.PaletteInk3Light) + "}" +
		"@media (prefers-color-scheme:dark){:root:not([data-theme=\"light\"]){" + paletteVars(p.Dark, ws.PaletteInk3Dark) + "}}" +
		":root[data-theme=\"dark\"]{" + paletteVars(p.Dark, ws.PaletteInk3Dark) + "}" +
		paletteRules
}

func paletteVars(s ws.Scheme, ink3 string) string {
	return "--accent:" + s.Accent + ";--bg:" + s.Bg + ";--panel2:" + s.Panel2 + ";--line:" + s.Line +
		";--line2:" + s.Line2 + ";--ink3:" + ink3 + ";--nav:" + s.Nav
}

// paletteRules put the accent on the page chrome: a stripe across the full
// width of the top of the page (one bar at every width, the mobile menu button
// included), the side nav's tint, the eyebrow, the section numbers and the
// hovered nav item. They read the variables, so they need no per scheme copy.
const paletteRules = "body{border-top:8px solid var(--accent)}" +
	"nav#nav{background:var(--nav)}" +
	".eyebrow,h2 .no,nav#nav .no{color:var(--accent)}" +
	"nav#nav a:hover{box-shadow:inset 3px 0 0 var(--accent)}"

func mustRead(name string) string {
	b, err := assets.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// words are the fixed UI strings, per site lang.
type words struct {
	Sections, Options, What, Risk, Rec, Details, Copy, Widget, New, Updated string
	OpenWork, Legend, LegendInfo, NoTasks, Cards                            string
	Done, Open, NoOwner, Machine                                            string
	All, Reset, Of, NoSrc, FOwner, FSrc, FStatus, FSystem, Close, Download  string
	FType, NoType, Children, Related                                        string
	Find, NotFound                                                          string
	SubTasks, Steps                                                         string
	Before, After, Unchanged                                                string
	Months                                                                  [12]string
	Kind                                                                    map[string]string // card kind labels for panel titles
}

var i18n = map[string]words{
	"id": {Sections: "Bagian", Options: "Pilihan", What: "Apa yang terjadi:", Risk: "Risiko:", Rec: "Rekomendasi",
		Details: "Detail teknis", Copy: "Salin", Widget: "Widget:", New: "baru", Updated: "diperbarui",
		OpenWork: "item kerja terbuka", Legend: "Legenda",
		LegendInfo: "Bagian tanpa badge bersifat informasi saja.", NoTasks: "Tidak ada tugas yang cocok.", Cards: "kartu",
		Done: "selesai", Open: "terbuka", NoOwner: "tanpa owner", Machine: "mesin",
		All: "Semua", Reset: "Reset", Of: "dari", NoSrc: "tanpa tanggal", Download: "Unduh .md",
		FOwner: "Owner", FSrc: "Update", FStatus: "Status", FSystem: "Sysfo", Close: "Tutup",
		FType: "Jenis", NoType: "tanpa jenis", Children: "Turunan", Related: "Terkait",
		Find: "Cari ID", NotFound: "Tidak ditemukan",
		SubTasks: "Sub-tugas", Steps: "Langkah",
		Before: "sebelum", After: "sesudah", Unchanged: "baris tidak berubah",
		Months: [12]string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"},
		Kind:   map[string]string{"work": "Item kerja", "decision": "Keputusan"}},
	"en": {Sections: "Sections", Options: "Options", What: "What happens:", Risk: "Risk:", Rec: "Recommended",
		Details: "Technical detail", Copy: "Copy", Widget: "Widgets:", New: "new", Updated: "updated",
		OpenWork: "open work items", Legend: "Legend",
		LegendInfo: "Sections without a badge are informational.", NoTasks: "No matching tasks.", Cards: "cards",
		Done: "done", Open: "open", NoOwner: "no owner", Machine: "machine",
		All: "All", Reset: "Reset", Of: "of", NoSrc: "no date", Download: "Download .md",
		FOwner: "Owner", FSrc: "Update", FStatus: "Status", FSystem: "System", Close: "Close",
		FType: "Type", NoType: "no type", Children: "Children", Related: "Related",
		Find: "Find ID", NotFound: "Not found",
		SubTasks: "Sub-tasks", Steps: "Steps",
		Before: "before", After: "after", Unchanged: "unchanged lines",
		Months: [12]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"},
		Kind:   map[string]string{"work": "Work item", "decision": "Decision"}},
}

// Options are extras for preview (pipi serve); `pipi render` passes none.
type Options struct {
	Banner  []string                   // validation messages shown above the page
	Script  string                     // extra JS appended after the page script
	Crumbs  []Crumb                    // breadcrumb trail above the page, outermost first
	ImgBase string                     // URL of the project folder, with a trailing slash; pictures are drawn from ImgBase+img/<name>. Empty: relative
	Work    map[string]metrics.Summary // logged work by card ID; a card not in it shows no line
}

// Crumb is one step of the breadcrumb trail.
type Crumb struct{ Label, Href string }

type pageRenderer struct {
	p     *ws.Page
	t     words
	gm    renderer.Renderer
	cards map[string]*ws.Card
	kids  map[string][]string // work item ID → IDs of the items whose parent it is, site-wide
	decs  map[string][]string // work item ID → IDs of the decisions that relate to it, site-wide
	kinds map[string]int      // filter panels per section and kind, to number repeats
	imgs  string              // prefix for picture links, from Options.ImgBase
	work  map[string]metrics.Summary
	err   error
}

// Page renders p. With o.Banner empty the page must come from a workspace
// that loaded without errors; with a banner, invalid cards render as best they can.
func Page(p *ws.Page, o Options) ([]byte, error) {
	r := &pageRenderer{p: p, t: i18n[p.Site.Lang], cards: map[string]*ws.Card{}, kinds: map[string]int{},
		kids: map[string][]string{}, decs: map[string][]string{}, imgs: o.ImgBase, work: o.Work}
	for _, c := range p.Cards {
		r.cards[c.ID] = c
	}
	for _, sp := range p.Site.Pages {
		for _, c := range sp.Cards {
			if c.Parent != "" {
				r.kids[c.Parent] = append(r.kids[c.Parent], c.ID)
			}
			for _, t := range c.Relates {
				r.decs[t] = append(r.decs[t], c.ID)
			}
		}
	}
	for _, m := range []map[string][]string{r.kids, r.decs} {
		for _, ids := range m {
			slices.SortFunc(ids, ws.CompareID)
		}
	}
	r.gm = renderer.NewRenderer(renderer.WithNodeRenderers(
		util.Prioritized(gmhtml.NewRenderer(), 1000),
		util.Prioritized(refRenderer{r}, 100),
		util.Prioritized(extension.NewTaskCheckBoxHTMLRenderer(), 500),
		util.Prioritized(imgRenderer{r}, 100), // goldmark lets the lower priority win; the default image renderer is 1000
	))
	type section struct {
		ID, No string
		Sub    bool
		Open   int // open work items placed here; a parent adds its .sub sections
		Title  template.HTML
		Blocks []template.HTML
	}
	data := struct {
		Lang, SiteTitle, Title, Eyebrow, Sub, AsOf string
		Rev                                        int
		T                                          words
		CSS                                        template.CSS
		JS                                         template.JS
		Intro                                      []template.HTML
		Sections                                   []section
		Banner                                     []string
		Crumbs                                     []Crumb
	}{
		Lang: p.Site.Lang, SiteTitle: p.Site.Title, Title: p.Title, Eyebrow: p.Eyebrow, Sub: p.Sub,
		AsOf: asOf(p), Rev: p.Site.Rev, T: r.t, CSS: template.CSS(css + paletteCSS(p.Site.Palette) + workCSS(len(o.Work) > 0)), JS: template.JS(js + o.Script),
		Banner: o.Banner, Crumbs: o.Crumbs,
	}
	data.Intro = r.blocks(p.Intro, p.Source, "")
	top, sub, parent := 0, 0, -1
	th := p.Site.Theme
	for _, s := range p.Sections {
		sec := section{ID: s.ID, Sub: s.Sub && parent >= 0,
			Title:  r.inline(p.Source, children(s.Heading)),
			Blocks: r.blocks(s.Blocks, p.Source, s.ID)}
		if sec.Sub {
			sub++
			sec.No = fmt.Sprintf("%02d.%d", top, sub)
		} else {
			top, sub = top+1, 0
			sec.No = fmt.Sprintf("%02d", top)
		}
		var placed []*ws.Card
		for _, c := range p.Cards {
			if c.Section == s.ID {
				placed = append(placed, c)
			}
		}
		sec.Open = OpenWork(th, placed)
		data.Sections = append(data.Sections, sec)
		if sec.Sub {
			data.Sections[parent].Open += sec.Open
		} else {
			parent = len(data.Sections) - 1
		}
	}
	var b bytes.Buffer
	if err := tmpl.ExecuteTemplate(&b, "page", data); err != nil {
		return nil, err
	}
	return b.Bytes(), r.err
}

// OpenWork counts the open work items among cards: the number behind the nav
// badges and the overview. Decisions are not work. A card is open unless th.Closed lists its status.
func OpenWork(th *ws.Theme, cards []*ws.Card) int {
	n := 0
	for _, c := range cards {
		if c.Kind == "work" && th.Open(c.Status) {
			n++
		}
	}
	return n
}

// asOf is the newest src.date among the page's cards: derived, not typed.
func asOf(p *ws.Page) string {
	d := ""
	for _, c := range p.Cards {
		if c.Src != nil && c.Src.Date > d {
			d = c.Src.Date
		}
	}
	return d
}

func children(n ast.Node) []ast.Node {
	var out []ast.Node
	if n == nil {
		return nil
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		out = append(out, c)
	}
	return out
}

func (r *pageRenderer) md(src []byte, n ast.Node) string {
	var b bytes.Buffer
	if err := r.gm.Render(&b, src, n); err != nil && r.err == nil {
		r.err = err
	}
	return b.String()
}

func (r *pageRenderer) inline(src []byte, ns []ast.Node) template.HTML {
	var b strings.Builder
	for _, n := range ns {
		b.WriteString(r.md(src, n))
	}
	return template.HTML(strings.TrimSpace(b.String()))
}

func (r *pageRenderer) exec(name string, data any) template.HTML {
	var b bytes.Buffer
	if err := tmpl.ExecuteTemplate(&b, name, data); err != nil && r.err == nil {
		r.err = err
	}
	return template.HTML(b.String())
}

func (r *pageRenderer) blocks(bs []ws.Block, src []byte, section string) []template.HTML {
	out := make([]template.HTML, 0, len(bs))
	for _, b := range bs {
		out = append(out, r.block(b, src, section, nil))
	}
	return out
}

func (r *pageRenderer) block(b ws.Block, src []byte, section string, c *ws.Card) template.HTML {
	switch b := b.(type) {
	case ws.Prose:
		out := strings.TrimRight(r.md(src, b.Node), "\n")
		// A card's ## Feedback heading gets a class, so its style does not reach other card headings.
		if h, ok := b.Node.(*ast.Heading); ok && h.Level == 2 && string(h.Text(src)) == "Feedback" {
			out = strings.Replace(out, "<h2>", `<h2 class="feedback-head">`, 1)
		}
		return template.HTML(out)
	case ws.Callout:
		more := make([]template.HTML, len(b.More))
		for i, m := range b.More {
			more[i] = r.block(m, src, section, c)
		}
		return r.exec("callout", map[string]any{
			"Kind": b.Kind, "Title": r.inline(src, b.Title), "Rest": r.inline(src, b.Rest), "More": more})
	case ws.Field:
		data := map[string]any{"Label": r.p.Site.Theme.FieldLabel(b.Key), "Body": r.inline(src, children(b.Para))}
		if b.Key == "ask" && c != nil {
			data["Owners"], data["Widgets"], data["T"] = r.owners(c.Owners), c.Widgets, r.t
			return r.exec("ask", data)
		}
		return r.exec("field", data)
	case ws.KPI:
		return r.exec("kpi", b)
	case ws.Options:
		return r.exec("options", map[string]any{"Items": b.Items, "T": r.t})
	case ws.Details:
		return r.details(b)
	case ws.Diff:
		return r.diff(b)
	case ws.CardsBlock:
		cs := r.p.CardsFor(section, b.Kind)
		if len(b.Type) > 0 {
			cs = slices.DeleteFunc(cs, func(c *ws.Card) bool { return !slices.Contains(b.Type, c.Type) })
		}
		cards := make([]template.HTML, len(cs))
		for i, c := range cs {
			cards[i] = r.card(c)
		}
		fs := r.filters(b.Filter, cs)
		var title template.HTML
		if fs != nil {
			title = r.panelTitle(section, b.Kind, b.Type)
		}
		return r.exec("cards", map[string]any{"Cards": cards, "Filters": fs, "N": len(cs), "T": r.t, "Title": title})
	case ws.Table:
		return r.table(b)
	case ws.Bars:
		return r.bars(b)
	case ws.Flow:
		return r.flow(b)
	case ws.Subtasks:
		return r.subtasks(b)
	case ws.D2:
		return r.d2(b)
	case ws.Tasks:
		return r.tasks(b, section)
	case ws.Progress:
		return r.progress(b)
	}
	panic(fmt.Sprintf("render: unhandled block %T", b))
}

// panelTitle names a cards block in its filter panel: the section title and the block's kind,
// e.g. "Dashboard Eksekutif · Issue". A block narrowed by type is named by those types' labels
// instead. A later panel with the same name in a section gets a number.
func (r *pageRenderer) panelTitle(id, kind string, types []string) template.HTML {
	for _, s := range r.p.Sections {
		if s.ID == id {
			t := r.inline(r.p.Source, children(s.Heading))
			label := r.t.Kind[kind]
			if label == "" {
				label = kind
			}
			if len(types) > 0 {
				names := make([]string, len(types))
				for i, k := range types {
					names[i] = r.p.Site.Theme.TypeLabel(k)
					if names[i] == "" {
						names[i] = k
					}
				}
				label = strings.Join(names, ", ")
			}
			key := id + "/" + label
			r.kinds[key]++
			if n := r.kinds[key]; n > 1 {
				return t + " · " + template.HTML(template.HTMLEscapeString(label)+fmt.Sprintf(" %d", n))
			}
			return t + " · " + template.HTML(template.HTMLEscapeString(label))
		}
	}
	return ""
}

func (r *pageRenderer) card(c *ws.Card) template.HTML {
	th := r.p.Site.Theme
	st, _ := th.Status(c.Status)
	label := c.Label
	if label == "" {
		label = st.Label
	}
	var src map[string]string
	if c.Src != nil {
		src = map[string]string{"Class": "upd", "Text": c.Src.Tag}
		parts := []string{c.Src.Tag}
		switch c.Src.Change {
		case "new":
			src["Class"] = "new"
			parts = append(parts, r.t.New)
		case "updated":
			parts = append(parts, r.t.Updated)
		}
		if c.Src.Date != "" {
			parts = append(parts, c.Src.Date)
		}
		src["Text"] = strings.Join(parts, " · ")
	}
	parts := make([]template.HTML, 0, len(c.Body))
	hasAsk := false
	for i := 0; i < len(c.Body); i++ {
		b := c.Body[i]
		if f, ok := b.(ws.Field); ok && f.Key == "ask" {
			hasAsk = true
		}
		if strip, next := r.pictureRow(c.Body, i, c.Source); strip != "" {
			parts = append(parts, strip)
			i = next - 1
			continue
		}
		parts = append(parts, r.block(b, c.Source, "", c))
	}
	var typ string
	if c.Kind == "work" {
		typ = th.TypeLabel(c.Type)
		if typ == "" {
			typ = c.Type
		}
	}
	return r.exec("card", map[string]any{
		"Anchor": anchor(c), "ID": c.ID, "Src": src, "Done": !th.Open(c.Status),
		"Keys":      template.HTMLAttr(filterAttrs(c)),
		"TypeLabel": typ,
		"System":    c.System, "SystemLabel": th.SystemLabel(c.System),
		"Status": c.Status, "Symbol": st.Symbol, "StatusLabel": label,
		"Title": r.inline(c.Source, children(c.Title)), "Parts": parts, "Links": r.links(c),
		"Who": !hasAsk && len(c.Owners) > 0, "Owners": r.owners(c.Owners),
		"Work": workLine(r.work[c.ID]),
	})
}

// ownerChip is one owner on a card: its key, and the mark that sets a machine owner
// (an AI agent) apart from a person or team. Mark is empty for a human owner.
type ownerChip struct {
	Name string
	Mark template.HTML
}

func (r *pageRenderer) owners(keys []string) []ownerChip {
	out := make([]ownerChip, len(keys))
	for i, k := range keys {
		out[i] = ownerChip{Name: k, Mark: r.ownerMark(k)}
	}
	return out
}

// machineGlyph is the gear that marks a machine owner. U+FE0E asks for text
// presentation, so iOS and Android do not draw it as a colour emoji.
const machineGlyph = "⚙\ufe0e"

// ownerMark is the gear and its title that a machine owner carries; empty for a human owner.
func (r *pageRenderer) ownerMark(key string) template.HTML {
	if !r.p.Site.Theme.Machine(key) {
		return ""
	}
	return template.HTML(`<i class="mk" role="img" aria-label="` + r.t.Machine + `" title="` + r.t.Machine + `">` + machineGlyph + `</i> `)
}

// linkRow is one labelled line of ID chips under a card.
type linkRow struct {
	Label string
	Chips template.HTML
}

// links lists the cards tied to c: a work item's children and the decisions that
// relate to it, a decision's relates. Chips resolve as [[ID]] does, so only cards on
// this page show their live status.
func (r *pageRenderer) links(c *ws.Card) []linkRow {
	var rows []linkRow
	add := func(label string, ids []string) {
		if len(ids) == 0 {
			return
		}
		var b strings.Builder
		for _, id := range ids {
			b.WriteString(r.ref(&ws.Ref{Target: id}))
		}
		rows = append(rows, linkRow{Label: label, Chips: template.HTML(b.String())})
	}
	add(r.t.Children, r.kids[c.ID])
	add(r.t.Related, slices.Concat(c.Relates, r.decs[c.ID]))
	return rows
}

// anchor is the card's kind initial and lowercased ID: w-pbph-a53 for a work item,
// d-pbph-d1 for a decision.
func anchor(c *ws.Card) string { return Anchor(c.Kind, c.ID) }

// Anchor is the id of a card on its page: w-<id> for a work item, d-<id> for a decision.
func Anchor(kind, id string) string {
	k := "x"
	if kind != "" {
		k = kind[:1]
	}
	return k + "-" + strings.ToLower(id)
}

// ref renders `[[ID]]` as a chip with the target's live status, or
// `[[ID|text]]` as a text link. Targets not on this page render as plain text.
func (r *pageRenderer) ref(n *ws.Ref) string {
	esc := template.HTMLEscapeString
	c, ok := r.cards[n.Target]
	if !ok {
		label := n.Label
		if label == "" {
			label = n.Target
		}
		return `<span class="ref none">` + esc(label) + `</span>`
	}
	if n.Label != "" {
		return `<a href="#` + anchor(c) + `">` + esc(n.Label) + `</a>`
	}
	st, _ := r.p.Site.Theme.Status(c.Status)
	return `<a class="ref ` + esc(c.Status) + `" href="#` + anchor(c) + `"><i aria-hidden="true">` + esc(st.Symbol) + `</i>` + esc(c.ID) + `</a>`
}

// imgRenderer draws ![alt](img/<name>) from the project's image folder, at the
// page's image prefix. Other images render as goldmark's default image renderer does.
type imgRenderer struct{ r *pageRenderer }

func (ir imgRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindImage, func(w util.BufWriter, src []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		img := n.(*ast.Image)
		dest := string(img.Destination)
		if name, ok := ws.ImageName(dest); ok {
			dest = ir.r.imgs + ws.ImageDir + "/" + name
		}
		u := util.URLEscape([]byte(dest), true)
		if gmhtml.IsDangerousURL(u) {
			u = nil
		}
		_, _ = w.WriteString(`<img src="`)
		_, _ = w.Write(util.EscapeHTML(u))
		_, _ = w.WriteString(`" alt="` + string(util.EscapeHTML([]byte(img.Text(src)))) + `"`)
		if img.Title != nil {
			_, _ = w.WriteString(` title="` + string(util.EscapeHTML(img.Title)) + `"`)
		}
		_, _ = w.WriteString(">")
		return ast.WalkSkipChildren, nil
	})
}

type refRenderer struct{ r *pageRenderer }

func (rr refRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ws.KindRef, func(w util.BufWriter, _ []byte, n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			_, _ = w.WriteString(rr.r.ref(n.(*ws.Ref)))
		}
		return ast.WalkSkipChildren, nil
	})
}

// pictureRow draws two or more pictures that follow each other in a card body
// as one row that scrolls sideways, so a reader compares them without losing
// the card. A picture is a paragraph of images only; the text paragraph right
// after a picture is its caption. A lone picture is left as it is. next is the
// index of the first block after the row.
func (r *pageRenderer) pictureRow(body []ws.Block, i int, src []byte) (template.HTML, int) {
	type fig struct{ Img, Cap template.HTML }
	var figs []fig
	j := i
	for j < len(body) {
		p, ok := paragraph(body[j])
		if !ok || !picturesOnly(p, src) {
			break
		}
		f := fig{Img: r.inline(src, children(p))}
		j++
		if j < len(body) {
			if q, ok := paragraph(body[j]); ok && !picturesOnly(q, src) {
				f.Cap = r.inline(src, children(q))
				j++
			}
		}
		figs = append(figs, f)
	}
	if len(figs) < 2 {
		return "", i
	}
	return r.exec("pics", figs), j
}

func paragraph(b ws.Block) (*ast.Paragraph, bool) {
	pr, ok := b.(ws.Prose)
	if !ok {
		return nil, false
	}
	p, ok := pr.Node.(*ast.Paragraph)
	return p, ok
}

// picturesOnly reports whether a paragraph holds images and nothing but blank text between them.
func picturesOnly(p *ast.Paragraph, src []byte) bool {
	n := 0
	for c := p.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Image:
			n++
		case *ast.Text:
			if strings.TrimSpace(string(c.Segment.Value(src))) != "" {
				return false
			}
		default:
			return false
		}
	}
	return n > 0
}
