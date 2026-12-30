// Package ws loads a pipi workspace (workspace.yaml → sites → pages → cards),
// parses its Markdown records and validates them.
package ws

import (
	"slices"
	"sort"
	"strconv"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"gopkg.in/yaml.v3"
)

// MD is the one Markdown configuration: CommonMark plus `{#id}` on headings,
// `[[…]]` references and `- [ ]` task lists (the feedback checklist).
var MD = goldmark.New(goldmark.WithExtensions(extension.TaskList), goldmark.WithParserOptions(parser.WithHeadingAttribute(), refParserOpt))

// Kinds is the card vocabulary: a work item (typed by the theme) or a decision.
var Kinds = []string{"work", "decision"}

type Workspace struct {
	Root  string
	Title string  // workspace.yaml title; empty when unset
	Sites []*Site // sorted by alias
}

type Site struct {
	Alias   string
	Dir     string // absolute
	URL     string
	Title   string
	Lang    string
	Palette string // a Palettes key; empty keeps the built-in colours
	Rev     int
	Theme   *Theme
	Pages   []*Page
}

type Theme struct {
	Name     string   `json:"name"`
	Statuses []Status `json:"statuses"` // declaration order; also the card sort order
	Systems  []Entry  `json:"systems,omitempty"`
	Types    []Entry  `json:"types,omitempty"` // work item types, declaration order
	Owners   []string `json:"owners,omitempty"`
	Machines []string `json:"machines,omitempty"` // owner keys that are machines (AI agents); every other owner is human
	Fields   []Entry  `json:"fields,omitempty"`   // field markers and their labels, declaration order
	Closed   []string `json:"closed,omitempty"`   // statuses that count as done; every other status is open
}

type Status struct {
	Key    string `json:"key"`
	Symbol string `json:"symbol,omitempty"`
	Label  string `json:"label,omitempty"`
}

type Entry struct {
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
}

func (t *Theme) Status(key string) (Status, bool) {
	for _, s := range t.Statuses {
		if s.Key == key {
			return s, true
		}
	}
	return Status{}, false
}

// Open reports whether a card with this status still needs someone.
func (t *Theme) Open(status string) bool { return !slices.Contains(t.Closed, status) }

func (t *Theme) statusRank(key string) int {
	for i, s := range t.Statuses {
		if s.Key == key {
			return i
		}
	}
	return len(t.Statuses)
}

func label(es []Entry, key string) (string, bool) {
	for _, e := range es {
		if e.Key == key {
			return e.Label, true
		}
	}
	return "", false
}

// Machine reports whether an owner key is a machine rather than a person or team.
func (t *Theme) Machine(owner string) bool { return slices.Contains(t.Machines, owner) }

func (t *Theme) SystemLabel(key string) string { l, _ := label(t.Systems, key); return l }
func (t *Theme) TypeLabel(key string) string   { l, _ := label(t.Types, key); return l }
func (t *Theme) FieldLabel(key string) string  { l, _ := label(t.Fields, key); return l }

type Page struct {
	Name     string
	File     string // relative to workspace root
	Site     *Site
	Title    string
	Eyebrow  string
	Sub      string
	Source   []byte // Markdown body; AST nodes below point into it
	Intro    []Block
	Sections []*Section
	Cards    []*Card
	images   []imageRef
}

type Section struct {
	ID      string
	Heading *ast.Heading
	Sub     bool // `{#id .sub}`: nested under the nearest section above without .sub
	Blocks  []Block
}

// CardsFor returns the cards placed by a `cards` block: same section and kind,
// sorted by theme status order, then by ID.
func (p *Page) CardsFor(section, kind string) []*Card {
	var out []*Card
	for _, c := range p.Cards {
		if c.Section == section && c.Kind == kind {
			out = append(out, c)
		}
	}
	th := p.Site.Theme
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := th.statusRank(out[i].Status), th.statusRank(out[j].Status)
		if ri != rj {
			return ri < rj
		}
		return idLess(out[i].ID, out[j].ID)
	})
	return out
}

type Card struct {
	File      string // relative to workspace root
	ID        string
	Kind      string   // "work" or "decision"
	Type      string   // work items: a key of the theme's types
	Parent    string   // work items: the work item this one belongs to
	Relates   []string // decisions: the work items they concern
	System    string
	Status    string
	Label     string
	Owners    []string
	Section   string
	Src       *Src
	Widgets   []int
	DependsOn []string
	Title     *ast.Heading
	Body      []Block
	Source    []byte
	images    []imageRef

	fm     *yaml.Node // frontmatter, for diagnostic line numbers
	fmBase int        // file line of the first frontmatter line
}

type Src struct {
	Tag    string `yaml:"tag"`
	Change string `yaml:"change"`
	Date   string `yaml:"date"`
}

// Block is one rendered unit of a page or card body.
type Block interface{ block() }

// Prose is plain CommonMark rendered as-is.
type Prose struct{ Node ast.Node }

// Callout is `> [!kind] Title` followed by body text.
type Callout struct {
	Kind  string
	Title []ast.Node // inline nodes of the first line
	Rest  []ast.Node // remaining inline nodes of the first paragraph
	More  []Block    // further children; may nest callouts and components
}

// Field is a `**key** text` paragraph in a card; the marker is already removed.
type Field struct {
	Key  string
	Para *ast.Paragraph
}

type KPI struct {
	Tiles   []Tile `yaml:"tiles"`
	Caption string `yaml:"caption"`
}

type Tile struct {
	Num    string `yaml:"num"`
	Lab    string `yaml:"lab"`
	Sub    string `yaml:"sub"`
	Accent bool   `yaml:"accent"`
}

type Options struct{ Items []Option }

type Option struct {
	Title string `yaml:"title"`
	What  string `yaml:"what"`
	Risk  string `yaml:"risk"`
	Rec   bool   `yaml:"rec"`
}

type Details struct{ Lang, Code string }

// Diff is a ```diff block: an optional YAML header, then the before text after a
// `--- <label>` line and the after text after a `+++ <label>` line. The renderer
// computes the line diff; Start numbers the first line of both sides.
type Diff struct {
	Lang          string
	Caption       string
	Start         int
	BeforeLabel   string
	AfterLabel    string
	Before, After []string // lines; empty means the side has no lines (a new or deleted file)
}

type CardsBlock struct {
	Kind   string   `yaml:"kind"`
	Type   []string `yaml:"type"` // narrows a work block to these types
	Filter []string `yaml:"filter"`
}

// Table is a ```table block: optional YAML header, `---`, then CSV whose cells
// are inline Markdown.
type Table struct {
	Caption string
	Fold    bool
	Header  int      // number of header rows
	Rows    [][]Cell // ragged rows are padded to the widest
}

type Cell struct {
	Src    []byte
	Inline []ast.Node
	Symbol string // `*✓*Selesai`: a status symbol shown as a chip before the text
}

// Bars is a ```bars block. With Series set, rows carry Values, one per series,
// and Layout is "stacked" (the default) or "grouped".
type Bars struct {
	Series  []string `yaml:"series"`
	Layout  string   `yaml:"layout"`
	Rows    []Bar    `yaml:"rows"`
	Caption string   `yaml:"caption"`
	Unit    string   `yaml:"unit"`
}

type Bar struct {
	Label     string    `yaml:"label"`
	Value     float64   `yaml:"value"`
	Values    []float64 `yaml:"values"`
	Text      string    `yaml:"text"` // shown instead of the number, e.g. "13,7 juta"
	Highlight bool      `yaml:"highlight"`
}

// Tasks is a ```tasks block: a view over task cards and their depends_on.
type Tasks struct {
	View    string `yaml:"view"`
	Section string `yaml:"section"`
	System  string `yaml:"system"`
	Focus   string `yaml:"focus"`
	Caption string `yaml:"caption"`
}

// Progress is a ```progress block: how many cards of one kind on the page are
// done, overall and per system or owner, counted from card statuses.
type Progress struct {
	Kind    string   `yaml:"kind"`
	By      string   `yaml:"by"`
	Type    []string `yaml:"type"`   // narrows the counted work items to these types
	Prefix  string   `yaml:"prefix"` // only cards whose ID starts with this
	Caption string   `yaml:"caption"`
}

// D2 is a ```d2 block: a diagram written in the d2 language, laid out and
// drawn as inline SVG at render time. Caption is the rest of the fence line.
type D2 struct{ Caption, Src string }

// Flow is a ```flow block: steps joined by arrows, as one chain or as lanes.
// A chain is a single unnamed lane.
type Flow struct {
	Caption string
	Lanes   []FlowLane
}

type FlowLane struct {
	Name  string
	Steps []FlowStep
}

type FlowStep struct {
	Title, Text, Edge Cell   // Edge labels the arrow into this step
	Status            string // theme status key, "" for none
	Unknown           bool
}

// Subtasks is a ```subtasks block: a list of rows that split a card's work among
// owners, each with a status, an optional agent (an owner key) and a result line.
type Subtasks struct{ Items []Subtask }

type Subtask struct {
	ID     string
	Task   Cell   // inline Markdown
	Agent  string // owner key, "" for none
	Status string // theme status key
	Result Cell   // inline Markdown; empty for none
	Detail string // plain text, shown folded
}

func (Prose) block()      {}
func (Callout) block()    {}
func (Field) block()      {}
func (KPI) block()        {}
func (Options) block()    {}
func (Details) block()    {}
func (Diff) block()       {}
func (CardsBlock) block() {}
func (Table) block()      {}
func (Bars) block()       {}
func (Tasks) block()      {}
func (Progress) block()   {}
func (Flow) block()       {}
func (D2) block()         {}
func (Subtasks) block()   {}

// CompareID is idLess as a cmp function, for slices.SortFunc.
func CompareID(a, b string) int {
	switch {
	case idLess(a, b):
		return -1
	case idLess(b, a):
		return 1
	}
	return 0
}

// idLess orders IDs by prefix, then by trailing number: PBPH-A9 < PBPH-A53.
func idLess(a, b string) bool {
	pa, na := splitID(a)
	pb, nb := splitID(b)
	if pa != pb {
		return pa < pb
	}
	if na != nb {
		return na < nb
	}
	return a < b
}

func splitID(id string) (string, int) {
	i := len(id)
	for i > 0 && id[i-1] >= '0' && id[i-1] <= '9' {
		i--
	}
	n, err := strconv.Atoi(id[i:])
	if err != nil {
		return id, -1
	}
	return id[:i], n
}
