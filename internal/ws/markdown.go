package ws

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
	"gopkg.in/yaml.v3"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/schema"
)

// Blocks named in the spec's component vocabulary that this build does not
// implement yet; they get a more specific hint than a typo would.
var plannedBlocks = []string{"glossary", "matrix", "raw-html", "scoreboard", "standing", "steps", "xref"}

var calloutKinds = []string{"act", "notice", "warn"}

// doc is one Markdown file being parsed: its body source, where that body
// starts in the file, and where diagnostics go.
type doc struct {
	file  string
	card  string
	src   []byte
	base  int // file line of src's first line
	theme *Theme
	diags *diag.List
}

func (d *doc) add(x diag.D) {
	x.File, x.Card = d.file, d.card
	d.diags.Add(x)
}

func (d *doc) line(off int) int { return d.base + bytes.Count(d.src[:off], []byte("\n")) }

func (d *doc) nodeLine(n ast.Node) int {
	if f, ok := n.(*ast.FencedCodeBlock); ok && f.Info != nil {
		return d.line(f.Info.Segment.Start)
	}
	if n.Type() == ast.TypeBlock && n.Lines().Len() > 0 {
		return d.line(n.Lines().At(0).Start)
	}
	if c := n.FirstChild(); c != nil {
		return d.nodeLine(c)
	}
	return d.base
}

func (d *doc) parse() ast.Node { return MD.Parser().Parse(text.NewReader(d.src)) }

// splitFrontmatter separates a leading `---` YAML block from the body.
// bodyLine is the 1-based file line where the body starts.
func splitFrontmatter(b []byte) (fm, body []byte, bodyLine int, ok bool) {
	if !bytes.HasPrefix(b, []byte("---\n")) {
		return nil, b, 1, false
	}
	rest := b[4:]
	end := bytes.Index(rest, []byte("\n---\n"))
	if end < 0 {
		if bytes.HasSuffix(rest, []byte("\n---")) {
			end = len(rest) - 4
		} else {
			return nil, b, 1, false
		}
	}
	fm = rest[:end+1]
	body = rest[min(len(rest), end+5):]
	return fm, body, 1 + bytes.Count(b[:len(b)-len(body)], []byte("\n")), true
}

var yamlLineRe = regexp.MustCompile(`line (\d+): `)

// parseYAML parses src and reports syntax errors as schema diagnostics.
// lineBase is added to YAML line numbers to get file lines.
func parseYAML(src []byte, file string, lineBase int, diags *diag.List, card string) (*yaml.Node, bool) {
	var n yaml.Node
	if err := yaml.Unmarshal(src, &n); err != nil {
		line := lineBase
		if m := yamlLineRe.FindStringSubmatch(err.Error()); m != nil {
			l, _ := strconv.Atoi(m[1])
			line += l
		}
		diags.Add(diag.D{Code: diag.Schema, File: file, Line: line, Card: card,
			Message: "invalid YAML: " + yamlLineRe.ReplaceAllString(strings.TrimPrefix(err.Error(), "yaml: "), "")})
		return nil, false
	}
	if len(n.Content) == 0 {
		return nil, true
	}
	return n.Content[0], true
}

// validate reports schema problems for n; lineBase is added to node lines.
func validate(n *yaml.Node, spec schema.Field, file string, lineBase int, diags *diag.List, card string) bool {
	ps := schema.Validate(n, spec)
	for _, p := range ps {
		diags.Add(diag.D{Code: diag.Schema, File: file, Line: lineBase + p.Line, Card: card,
			Field: p.Path, Value: p.Value, Allowed: p.Allowed, Message: p.Msg})
	}
	return len(ps) == 0
}

func fenceBody(f *ast.FencedCodeBlock, src []byte) []byte {
	var b bytes.Buffer
	for i := 0; i < f.Lines().Len(); i++ {
		s := f.Lines().At(i)
		b.Write(s.Value(src))
	}
	return b.Bytes()
}

// block turns one top-level node into a Block. inPage allows page-only blocks.
// It returns nil when the node is invalid (a diagnostic has been added).
func (d *doc) block(n ast.Node, inPage bool) Block {
	switch n := n.(type) {
	case *ast.FencedCodeBlock:
		return d.component(n, inPage)
	case *ast.Blockquote:
		if c, ok := d.callout(n, inPage); ok {
			return c
		}
	}
	return Prose{Node: n}
}

func (d *doc) component(f *ast.FencedCodeBlock, inPage bool) Block {
	info := ""
	if f.Info != nil {
		info = strings.TrimSpace(string(f.Info.Segment.Value(d.src)))
	}
	name, arg, _ := strings.Cut(info, " ")
	arg = strings.TrimSpace(arg)
	fence := d.nodeLine(f)
	body := fenceBody(f, d.src)

	allowed := []string{"bars", "d2", "details", "diff", "flow", "kpi", "options", "subtasks", "table"}
	if inPage {
		allowed = []string{"bars", "cards", "d2", "details", "diff", "flow", "kpi", "options", "progress", "subtasks", "table", "tasks"}
	}
	if !slices.Contains(allowed, name) {
		x := diag.D{Code: diag.UnknownBlock, Line: fence, Field: "block", Value: name, Allowed: allowed,
			Message: fmt.Sprintf("unknown block %q", name)}
		switch {
		case name == "":
			x.Message = "fenced block without a component name"
			x.Hint = "every fence names a component; put code in ```details <lang>"
		case name == "cards" || name == "tasks" || name == "progress":
			x.Message = fmt.Sprintf("a %s block is only allowed in a page, not in a card", name)
		case slices.Contains(plannedBlocks, name):
			x.Hint = fmt.Sprintf("%q is in the spec but not implemented in this build yet", name)
		}
		d.add(x)
		return nil
	}

	switch name {
	case "d2":
		return d.d2(arg, body, fence)
	case "details":
		return Details{Lang: arg, Code: string(body)}
	case "diff":
		return d.diff(arg, body, fence)
	case "kpi":
		return d.kpi(body, fence)
	case "options":
		n, ok := parseYAML(body, d.file, fence, d.diags, d.card)
		if !ok || !validate(n, optionsSpec, d.file, fence, d.diags, d.card) {
			return nil
		}
		var o Options
		_ = n.Decode(&o.Items)
		recs := 0
		for _, it := range o.Items {
			if it.Rec {
				recs++
			}
		}
		if recs > 1 {
			d.add(diag.D{Code: diag.Schema, Line: fence, Field: "rec",
				Message: fmt.Sprintf("options block has %d choices with rec: true; at most one is allowed", recs)})
			return nil
		}
		return o
	case "cards":
		n, ok := parseYAML(body, d.file, fence, d.diags, d.card)
		if !ok || !validate(n, cardsBlockSpec, d.file, fence, d.diags, d.card) {
			return nil
		}
		var c CardsBlock
		_ = n.Decode(&c)
		d.blockTypes(n, fence)
		return c
	case "table":
		return d.table(body, fence)
	case "subtasks":
		return d.subtasks(body, fence)
	case "bars":
		n, ok := parseYAML(body, d.file, fence, d.diags, d.card)
		if !ok {
			return nil
		}
		if n != nil && n.Kind == yaml.SequenceNode {
			n = wrap("rows", n)
		}
		if !validate(n, barsSpec, d.file, fence, d.diags, d.card) || !d.barsRules(n, fence) {
			return nil
		}
		var b Bars
		_ = n.Decode(&b)
		return b
	case "flow":
		return d.flow(body, fence)
	case "progress":
		n, ok := parseYAML(body, d.file, fence, d.diags, d.card)
		if !ok || !validate(n, progressSpec, d.file, fence, d.diags, d.card) {
			return nil
		}
		d.blockTypes(n, fence)
		p := Progress{By: "system"}
		_ = n.Decode(&p)
		return p
	case "tasks":
		n, ok := parseYAML(body, d.file, fence, d.diags, d.card)
		if !ok || !validate(n, tasksSpec, d.file, fence, d.diags, d.card) {
			return nil
		}
		var t Tasks
		_ = n.Decode(&t)
		return t
	}
	return nil
}

// barsRules checks what schema cannot: how each row's value or values fit the
// block's series and layout. Block-level problems point at the fence line;
// row-level ones at the row's line, with the field as rows[i].<key>.
func (d *doc) barsRules(n *yaml.Node, fence int) bool {
	ok := true
	block := func(field, msg string, a ...any) {
		ok = false
		d.add(diag.D{Code: diag.Schema, Line: fence, Field: field, Message: fmt.Sprintf(msg, a...)})
	}
	row := func(r *yaml.Node, i int, key, msg string, a ...any) {
		ok = false
		d.add(diag.D{Code: diag.Schema, Line: fence + r.Line, Field: fmt.Sprintf("rows[%d].%s", i, key),
			Message: fmt.Sprintf(msg, a...)})
	}
	nSeries := 0
	if s := schema.Key(n, "series"); s != nil {
		nSeries = len(s.Content)
	}
	layout := schema.Key(n, "layout")
	if layout != nil && nSeries == 0 {
		block("layout", "layout needs series")
	}
	grouped := layout != nil && layout.Value == "grouped"
	for i, r := range schema.Key(n, "rows").Content {
		label := schema.Key(r, "label").Value
		value, values := schema.Key(r, "value"), schema.Key(r, "values")
		switch {
		case value != nil && values != nil:
			row(r, i, "values", "row %q has both value and values; use one", label)
		case value == nil && values == nil && nSeries > 0:
			row(r, i, "values", `missing required field "rows[%d].values"`, i)
		case value == nil && values == nil:
			row(r, i, "value", `missing required field "rows[%d].value"`, i)
		case values != nil && nSeries == 0:
			block("series", "row %q has values but the block has no series", label)
		case values != nil && len(values.Content) != nSeries:
			row(r, i, "values", "row %q has %d values for %d series", label, len(values.Content), nSeries)
		case value != nil && nSeries > 0:
			row(r, i, "value", "row %q has value; with series every row needs values", label)
		}
		if values == nil || nSeries == 0 {
			continue
		}
		if hl := schema.Key(r, "highlight"); hl != nil {
			row(r, i, "highlight", "row %q: highlight applies to single-value rows only", label)
		}
		if t := schema.Key(r, "text"); t != nil && grouped {
			row(r, i, "text", "row %q: text is not shown on grouped rows; each series shows its own value", label)
		}
		if !grouped {
			for _, v := range values.Content {
				if f, err := strconv.ParseFloat(v.Value, 64); err == nil && f < 0 {
					row(r, i, "values", "row %q: stacked segments cannot be negative, got %s", label, v.Value)
					break
				}
			}
		}
	}
	return ok
}

// blockTypes checks the `type:` list of a cards or progress block: only work
// items have a type, and each value must be one the theme declares.
func (d *doc) blockTypes(n *yaml.Node, fence int) {
	types := schema.Key(n, "type")
	if types == nil {
		return
	}
	if kind := schema.Key(n, "kind"); kind != nil && kind.Value == "decision" {
		d.add(diag.D{Code: diag.Schema, Line: fence + types.Line, Field: "type",
			Message: "type narrows work items only", Hint: "a decision has no type; use kind: work, or remove type:"})
		return
	}
	keys := typeKeys(d.theme)
	for _, v := range types.Content {
		if slices.Contains(keys, v.Value) {
			continue
		}
		d.add(diag.D{Code: diag.UnknownValue, Line: fence + v.Line, Field: "type", Value: v.Value, Allowed: keys,
			Message: fmt.Sprintf("unknown type %q", v.Value), Hint: typeHint(d.theme, v.Value)})
	}
}

// wrap turns a bare list into {key: list}, for blocks that accept both forms.
func wrap(key string, n *yaml.Node) *yaml.Node {
	return &yaml.Node{Kind: yaml.MappingNode, Line: n.Line, Content: []*yaml.Node{
		{Kind: yaml.ScalarNode, Tag: "!!str", Value: key, Line: n.Line}, n}}
}

type flowIn struct {
	Caption string       `yaml:"caption"`
	Steps   []flowStepIn `yaml:"steps"`
	Lanes   []struct {
		Name  string       `yaml:"name"`
		Steps []flowStepIn `yaml:"steps"`
	} `yaml:"lanes"`
}

type flowStepIn struct {
	Title   string `yaml:"title"`
	Text    string `yaml:"text"`
	Edge    string `yaml:"edge"`
	Status  string `yaml:"status"`
	Unknown bool   `yaml:"unknown"`
}

// flow reads a ```flow block: one chain of steps, or lanes of steps. Shape
// errors drop the block; an unknown status only reports, like a card's.
func (d *doc) flow(body []byte, fence int) Block {
	n, ok := parseYAML(body, d.file, fence, d.diags, d.card)
	if !ok {
		return nil
	}
	shaped := validate(n, flowSpec, d.file, fence, d.diags, d.card)
	d.flowStatuses(n, fence)
	if !shaped {
		return nil
	}
	steps, lanes := schema.Key(n, "steps"), schema.Key(n, "lanes")
	type list struct {
		line  int // file line of the key that owns steps
		steps *yaml.Node
	}
	var lists []list
	switch {
	case steps != nil && lanes != nil:
		d.add(diag.D{Code: diag.Schema, Line: lineOf(n, "lanes", fence), Field: "lanes",
			Message: "flow has both steps and lanes", Hint: "steps is one chain, lanes is several rows: use one"})
		return nil
	case steps != nil:
		lists = []list{{lineOf(n, "steps", fence), steps}}
	case lanes != nil:
		if len(lanes.Content) == 0 {
			d.add(diag.D{Code: diag.Schema, Line: lineOf(n, "lanes", fence), Field: "lanes", Message: "flow has no lanes"})
			return nil
		}
		for _, l := range lanes.Content {
			lists = append(lists, list{lineOf(l, "steps", fence), schema.Key(l, "steps")})
		}
	default:
		d.add(diag.D{Code: diag.Schema, Line: fence, Field: "flow", Message: "flow block needs steps or lanes",
			Hint: "steps: for one chain; lanes: for several rows, each with name and steps"})
		return nil
	}

	valid := true
	for _, l := range lists {
		if len(l.steps.Content) == 0 {
			d.add(diag.D{Code: diag.Schema, Line: l.line, Field: "steps", Message: "flow has no steps"})
			valid = false
			continue
		}
		if first := l.steps.Content[0]; schema.Key(first, "edge") != nil {
			d.add(diag.D{Code: diag.Schema, Line: lineOf(first, "edge", fence), Field: "edge", Value: schema.Key(first, "edge").Value,
				Message: "edge on the first step: no arrow comes into it",
				Hint:    "edge labels the arrow into a step; move it to the step after, or remove it"})
			valid = false
		}
		for _, s := range l.steps.Content {
			if t := schema.Key(s, "title"); t != nil && strings.TrimSpace(t.Value) == "" {
				d.add(diag.D{Code: diag.Schema, Line: lineOf(s, "title", fence), Field: "title", Message: "step has no title",
					Hint: "a step is a box: give it a title, or use text for a second line"})
				valid = false
			}
		}
	}
	if !valid {
		return nil
	}

	var in flowIn
	_ = n.Decode(&in)
	f := Flow{Caption: in.Caption}
	if steps != nil {
		f.Lanes = []FlowLane{{Steps: flowSteps(in.Steps)}}
	}
	for _, l := range in.Lanes {
		f.Lanes = append(f.Lanes, FlowLane{Name: l.Name, Steps: flowSteps(l.Steps)})
	}
	return f
}

func flowSteps(in []flowStepIn) []FlowStep {
	out := make([]FlowStep, len(in))
	for i, s := range in {
		out[i] = FlowStep{Title: inlineText(s.Title), Text: inlineText(s.Text), Edge: inlineText(s.Edge),
			Status: s.Status, Unknown: s.Unknown}
	}
	return out
}

// unknownStatus reports a status key that the theme does not declare; who names the block in the hint.
func (d *doc) unknownStatus(v string, line int, who string) {
	keys, hint := statusHint(d.theme, v, who)
	d.add(diag.D{Code: diag.UnknownValue, Line: line, Field: "status", Value: v, Allowed: keys,
		Message: fmt.Sprintf("unknown status %q", v), Hint: hint})
}

// flowStatuses reports unknown step statuses in n. It walks whatever shape is
// there, so a status is reported even when the block has other schema errors.
func (d *doc) flowStatuses(n *yaml.Node, fence int) {
	var lists []*yaml.Node
	if steps := schema.Key(n, "steps"); steps != nil {
		lists = append(lists, steps)
	}
	if lanes := schema.Key(n, "lanes"); lanes != nil && lanes.Kind == yaml.SequenceNode {
		for _, l := range lanes.Content {
			lists = append(lists, schema.Key(l, "steps"))
		}
	}
	for _, l := range lists {
		if l == nil || l.Kind != yaml.SequenceNode {
			continue
		}
		for _, s := range l.Content {
			st := schema.Key(s, "status")
			if st == nil || st.Kind != yaml.ScalarNode {
				continue
			}
			if _, known := d.theme.Status(st.Value); !known {
				d.unknownStatus(st.Value, lineOf(s, "status", fence), "flow steps")
			}
		}
	}
}

// lineOf is the file line of key in mapping n; fence is the file line that
// the block body's first line follows. It falls back to fence.
func lineOf(n *yaml.Node, key string, fence int) int {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return fence + n.Content[i].Line
		}
	}
	return fence
}

type subtaskIn struct {
	ID     string `yaml:"id"`
	Task   string `yaml:"task"`
	Agent  string `yaml:"agent"`
	Status string `yaml:"status"`
	Result string `yaml:"result"`
	Detail string `yaml:"detail"`
}

// subtasks reads a ```subtasks block: a list of rows. Shape errors drop the
// block; an unknown status or agent only reports, like a flow step's.
func (d *doc) subtasks(body []byte, fence int) Block {
	n, ok := parseYAML(body, d.file, fence, d.diags, d.card)
	if !ok {
		return nil
	}
	if n == nil {
		d.add(diag.D{Code: diag.Schema, Line: fence, Field: "subtasks", Message: "subtasks block has no rows"})
		return nil
	}
	shaped := validate(n, subtasksSpec, d.file, fence, d.diags, d.card)
	d.subtaskValues(n, fence)
	if !shaped {
		return nil
	}
	var in []subtaskIn
	_ = n.Decode(&in)
	if len(in) == 0 {
		d.add(diag.D{Code: diag.Schema, Line: fence, Field: "subtasks", Message: "subtasks block has no rows"})
		return nil
	}
	out := Subtasks{Items: make([]Subtask, len(in))}
	valid := true
	for i, s := range in {
		if strings.TrimSpace(s.Task) == "" {
			d.add(diag.D{Code: diag.Schema, Line: lineOf(n.Content[i], "task", fence), Field: "task", Message: "sub-task has no task",
				Hint: "a row is one line of work: give it a task"})
			valid = false
		}
		if strings.Contains(strings.TrimSpace(s.Result), "\n") {
			d.add(diag.D{Code: diag.Schema, Line: lineOf(n.Content[i], "result", fence), Field: "result",
				Message: "result is one line", Hint: "result is one line; put the rest in detail"})
			valid = false
		}
		out.Items[i] = Subtask{ID: s.ID, Task: inlineText(s.Task), Agent: s.Agent, Status: s.Status,
			Result: inlineText(s.Result), Detail: s.Detail}
	}
	if !valid {
		return nil
	}
	return out
}

// subtaskValues reports the status and agent of each row that the theme does not
// declare. The agent is checked only when the theme declares owners.
func (d *doc) subtaskValues(n *yaml.Node, fence int) {
	if n == nil || n.Kind != yaml.SequenceNode {
		return
	}
	for _, r := range n.Content {
		if st := schema.Key(r, "status"); st != nil && st.Kind == yaml.ScalarNode {
			if _, known := d.theme.Status(st.Value); !known {
				d.unknownStatus(st.Value, lineOf(r, "status", fence), "sub-tasks")
			}
		}
		ag := schema.Key(r, "agent")
		if ag == nil || ag.Kind != yaml.ScalarNode || len(d.theme.Owners) == 0 || slices.Contains(d.theme.Owners, ag.Value) {
			continue
		}
		d.add(diag.D{Code: diag.UnknownValue, Line: lineOf(r, "agent", fence), Field: "agent", Value: ag.Value,
			Allowed: d.theme.Owners, Message: fmt.Sprintf("unknown agent %q", ag.Value), Hint: nearest(ag.Value, d.theme.Owners)})
	}
}

// diff splits a ```diff body at its `--- <label>` and `+++ <label>` lines: YAML
// header before the first, before text between them, after text below the second.
func (d *doc) diff(lang string, body []byte, fence int) Block {
	lines := strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")
	if len(body) == 0 {
		lines = nil
	}
	marker := func(from int, m string) int {
		for i := from; i < len(lines); i++ {
			if lines[i] == m || strings.HasPrefix(lines[i], m+" ") {
				return i
			}
		}
		return -1
	}
	const hint = "put the before text under a `--- <label>` line and the after text under a `+++ <label>` line"
	bi := marker(0, "---")
	if bi < 0 {
		d.add(diag.D{Code: diag.Schema, Line: fence, Field: "diff", Message: "diff block has no `--- <label>` line before the old text", Hint: hint})
		return nil
	}
	ai := marker(bi+1, "+++")
	if ai < 0 {
		d.add(diag.D{Code: diag.Schema, Line: fence + 1 + bi, Field: "diff", Message: "diff block has no `+++ <label>` line before the new text", Hint: hint})
		return nil
	}
	df := Diff{Lang: lang, Start: 1,
		BeforeLabel: strings.TrimSpace(lines[bi][3:]), AfterLabel: strings.TrimSpace(lines[ai][3:]),
		Before: lines[bi+1 : ai], After: lines[ai+1:]}
	n, ok := parseYAML([]byte(strings.Join(lines[:bi], "\n")), d.file, fence, d.diags, d.card)
	if !ok || !validate(n, diffHeadSpec, d.file, fence, d.diags, d.card) {
		return nil
	}
	if n != nil {
		_ = n.Decode(&struct {
			Caption *string `yaml:"caption"`
			Start   *int    `yaml:"start"`
		}{&df.Caption, &df.Start})
	}
	if df.Start < 1 {
		d.add(diag.D{Code: diag.Schema, Line: fence, Field: "start", Value: strconv.Itoa(df.Start), Message: "start must be 1 or more"})
		return nil
	}
	return df
}

// table parses an optional YAML header ending at a `---` line, then CSV.
func (d *doc) table(body []byte, fence int) Block {
	t := Table{Header: 1}
	csvStart := fence
	if head, rest, ok := bytes.Cut(body, []byte("\n---\n")); ok || bytes.HasPrefix(body, []byte("---\n")) {
		if !ok {
			head, rest = nil, body[4:]
		}
		n, ok := parseYAML(head, d.file, fence, d.diags, d.card)
		if !ok || !validate(n, tableHeadSpec, d.file, fence, d.diags, d.card) {
			return nil
		}
		if n != nil {
			_ = n.Decode(&struct {
				Caption *string `yaml:"caption"`
				Fold    *bool   `yaml:"fold"`
				Header  *int    `yaml:"header"`
			}{&t.Caption, &t.Fold, &t.Header})
		}
		csvStart = fence + bytes.Count(body[:len(body)-len(rest)], []byte("\n"))
		body = rest
	}
	r := csv.NewReader(bytes.NewReader(body))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	recs, err := r.ReadAll()
	if err != nil {
		line := csvStart
		var pe *csv.ParseError
		if errors.As(err, &pe) {
			line += pe.Line
			err = pe.Err
		}
		d.add(diag.D{Code: diag.Schema, Line: line, Field: "table", Message: "invalid CSV: " + err.Error(),
			Hint: "quote cells that contain commas: \"a, b\""})
		return nil
	}
	if len(recs) == 0 {
		d.add(diag.D{Code: diag.Schema, Line: fence, Field: "table", Message: "table block has no rows"})
		return nil
	}
	width := 0
	for _, rec := range recs {
		width = max(width, len(rec))
	}
	for _, rec := range recs {
		row := make([]Cell, width)
		for i, v := range rec {
			row[i] = inlineCell(v)
		}
		t.Rows = append(t.Rows, row)
	}
	t.Header = min(max(t.Header, 0), len(t.Rows))
	return t
}

// inlineCell parses one table cell as inline Markdown with its own source.
func inlineCell(v string) Cell {
	src := []byte(strings.TrimSpace(v))
	c := Cell{Src: src}
	// CommonMark leaves `*✓*Selesai` as literal asterisks (a closing * between
	// punctuation and a letter is not right-flanking), so read the symbol here.
	if m := cellSymbolRe.FindSubmatch(src); m != nil {
		c.Symbol = string(m[1])
		c.Src = src[len(m[0]):]
	}
	c.Inline = inlineNodes(c.Src)
	return c
}

// inlineText parses a short value as inline Markdown with its own source, and
// keeps any leading `*x*` as text.
func inlineText(v string) Cell {
	src := []byte(strings.TrimSpace(v))
	return Cell{Src: src, Inline: inlineNodes(src)}
}

// inlineNodes parses src as inline Markdown. Source that is not a single
// paragraph (a leading "1. " or "> " makes a list or quote) becomes one plain
// text node, so it shows, escaped, instead of disappearing.
func inlineNodes(src []byte) []ast.Node {
	if len(src) == 0 {
		return nil
	}
	root := MD.Parser().Parse(text.NewReader(src))
	if p, ok := root.FirstChild().(*ast.Paragraph); ok && root.ChildCount() == 1 {
		var out []ast.Node
		for n := p.FirstChild(); n != nil; n = n.NextSibling() {
			out = append(out, n)
		}
		return out
	}
	return []ast.Node{ast.NewTextSegment(text.NewSegment(0, len(src)))}
}

func (d *doc) kpi(body []byte, fence int) Block {
	n, ok := parseYAML(body, d.file, fence, d.diags, d.card)
	if !ok {
		if bytes.Contains(body, []byte("\ncaption:")) {
			last := &(*d.diags)[len(*d.diags)-1]
			last.Hint = "a YAML list cannot be followed by caption:; put the list under tiles: and caption: next to it"
		}
		return nil
	}
	if n != nil && n.Kind == yaml.SequenceNode {
		// Bare list: tiles only, no caption.
		n = wrap("tiles", n)
	}
	if !validate(n, kpiSpec, d.file, fence, d.diags, d.card) {
		return nil
	}
	var k KPI
	_ = n.Decode(&k)
	return k
}

// callout recognises `> [!kind] Title` and strips the marker from the AST.
func (d *doc) callout(bq *ast.Blockquote, inPage bool) (Block, bool) {
	p, ok := bq.FirstChild().(*ast.Paragraph)
	if !ok || p.Lines().Len() == 0 {
		return nil, false
	}
	first := p.Lines().At(0)
	m := calloutRe.FindSubmatch(first.Value(d.src))
	if m == nil {
		return nil, false
	}
	kind := string(m[1])
	if !slices.Contains(calloutKinds, kind) {
		d.add(diag.D{Code: diag.UnknownBlock, Line: d.line(first.Start), Field: "callout", Value: kind,
			Allowed: calloutKinds, Message: fmt.Sprintf("unknown callout [!%s]", kind)})
		return nil, true
	}
	end := first.Start + len(m[0])
	for c := p.FirstChild(); c != nil; {
		next := c.NextSibling()
		t, ok := c.(*ast.Text)
		if !ok {
			break
		}
		if t.Segment.Stop <= end {
			p.RemoveChild(p, c)
		} else {
			if t.Segment.Start < end {
				t.Segment = t.Segment.WithStart(end)
			}
			t.Segment = t.Segment.TrimLeftSpace(d.src)
			break
		}
		c = next
	}
	co := Callout{Kind: kind}
	inTitle := true
	for c := p.FirstChild(); c != nil; c = c.NextSibling() {
		if inTitle {
			co.Title = append(co.Title, c)
			if t, ok := c.(*ast.Text); ok && (t.SoftLineBreak() || t.HardLineBreak()) {
				t.SetSoftLineBreak(false)
				t.SetHardLineBreak(false)
				inTitle = false
			}
		} else {
			co.Rest = append(co.Rest, c)
		}
	}
	for c := p.NextSibling(); c != nil; c = c.NextSibling() {
		if b := d.block(c, inPage); b != nil {
			co.More = append(co.More, b)
		}
	}
	return co, true
}

var cellSymbolRe = regexp.MustCompile(`^\*([^\p{L}\p{N}\s*,])\*\s*`)

var calloutRe = regexp.MustCompile(`^\[!([a-z-]*)\]`)

var markerRe = regexp.MustCompile(`^[a-z_]+$`)

// fieldMarker reports whether p starts with `**key**` where key looks like a
// field name, and if so removes the marker from the AST.
func fieldMarker(p *ast.Paragraph, src []byte) (string, bool) {
	em, ok := p.FirstChild().(*ast.Emphasis)
	if !ok || em.Level != 2 || em.ChildCount() != 1 {
		return "", false
	}
	t, ok := em.FirstChild().(*ast.Text)
	if !ok || !markerRe.Match(t.Segment.Value(src)) {
		return "", false
	}
	key := string(t.Segment.Value(src))
	p.RemoveChild(p, em)
	if nt, ok := p.FirstChild().(*ast.Text); ok {
		nt.Segment = nt.Segment.TrimLeftSpace(src)
	}
	return key, true
}
