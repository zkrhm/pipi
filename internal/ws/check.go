package ws

import (
	"fmt"
	"slices"
	"strings"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/schema"
)

// check runs the cross-file rules: theme values, section placement, and
// workspace-wide ID uniqueness.
func check(w *Workspace, diags *diag.List) {
	byID := map[string][]*Card{}
	for _, s := range w.Sites {
		for _, p := range s.Pages {
			sections := map[string]bool{}
			for _, sec := range p.Sections {
				sections[sec.ID] = true
			}
			for _, c := range p.Cards {
				checkValues(c, s.Theme, diags)
				if c.Section != "" && !sections[c.Section] {
					ids := make([]string, len(p.Sections))
					for i, sec := range p.Sections {
						ids[i] = sec.ID
					}
					diags.Add(diag.D{Code: diag.SectionMissing, File: c.File, Line: c.line("section"), Card: c.ID,
						Field: "section", Value: c.Section, Allowed: ids,
						Message: fmt.Sprintf("section %q is not a heading on page %s", c.Section, p.File)})
				}
				if c.ID != "" {
					byID[c.ID] = append(byID[c.ID], c)
				}
			}
		}
	}
	for _, s := range w.Sites {
		checkLinks(s, diags)
		checkImages(w.Root, s, diags)
	}
	for id, cs := range byID {
		if len(cs) < 2 {
			continue
		}
		for _, c := range cs {
			var others []string
			for _, o := range cs {
				if o != c {
					others = append(others, o.File)
				}
			}
			diags.Add(diag.D{Code: diag.DuplicateID, File: c.File, Line: c.line("id"), Card: id, Field: "id", Value: id,
				Message: fmt.Sprintf("id %q is also used in %s", id, strings.Join(others, ", ")),
				Hint:    "IDs are unique across the workspace; allocate a new one with pipi new"})
		}
	}
}

func (c *Card) line(key string) int {
	if n := schema.Key(c.fm, key); n != nil {
		return c.fmBase + n.Line
	}
	return 1
}

func checkValues(c *Card, th *Theme, diags *diag.List) {
	unknown := func(field, value string, line int, allowed []string, hint string) {
		noun := field
		if field == "owners" {
			noun = "owner"
		}
		diags.Add(diag.D{Code: diag.UnknownValue, File: c.File, Line: line, Card: c.ID, Field: field, Value: value,
			Allowed: allowed, Message: fmt.Sprintf("unknown %s %q", noun, value), Hint: hint})
	}
	if c.Kind != "" && !slices.Contains(Kinds, c.Kind) {
		hint := nearest(c.Kind, Kinds)
		if slices.ContainsFunc(th.Types, func(e Entry) bool { return e.Key == c.Kind }) {
			hint = fmt.Sprintf("%s is a work item type: write kind: work and type: %s", c.Kind, c.Kind)
		}
		unknown("kind", c.Kind, c.line("kind"), Kinds, hint)
	}
	switch c.Kind {
	case "work":
		switch {
		case schema.Key(c.fm, "type") == nil || c.Type == "":
			diags.Add(diag.D{Code: diag.Schema, File: c.File, Line: c.line("kind"), Card: c.ID, Field: "type",
				Allowed: typeKeys(th), Message: "work item has no type", Hint: "add type: with one of the allowed values"})
		case c.Type != "" && !slices.Contains(typeKeys(th), c.Type):
			unknown("type", c.Type, c.line("type"), typeKeys(th), typeHint(th, c.Type))
		}
		if schema.Key(c.fm, "relates") != nil {
			diags.Add(diag.D{Code: diag.Schema, File: c.File, Line: c.line("relates"), Card: c.ID, Field: "relates",
				Message: "only a decision has relates", Hint: "relates links a decision to the work items it concerns"})
		}
	case "decision":
		if schema.Key(c.fm, "type") != nil {
			diags.Add(diag.D{Code: diag.Schema, File: c.File, Line: c.line("type"), Card: c.ID, Field: "type",
				Message: "a decision has no type", Hint: "type is for work items; remove it, or make this kind: work"})
		}
		if schema.Key(c.fm, "parent") != nil {
			diags.Add(diag.D{Code: diag.Schema, File: c.File, Line: c.line("parent"), Card: c.ID, Field: "parent",
				Message: "a decision has no parent", Hint: "parent is for work items; a decision names the work it concerns in relates"})
		}
	}
	if c.Status != "" {
		if _, ok := th.Status(c.Status); !ok {
			keys, hint := statusHint(th, c.Status, "cards")
			unknown("status", c.Status, c.line("status"), keys, hint)
		}
	}
	if c.System != "" {
		keys := make([]string, len(th.Systems))
		hint := ""
		for i, s := range th.Systems {
			keys[i] = s.Key
			if strings.EqualFold(s.Label, c.System) {
				hint = fmt.Sprintf("%s is system: %s", s.Label, s.Key)
			}
		}
		if !slices.Contains(keys, c.System) {
			if hint == "" {
				hint = nearest(c.System, keys)
			}
			unknown("system", c.System, c.line("system"), keys, hint)
		}
	}
	if owners := schema.Key(c.fm, "owners"); owners != nil {
		for i, o := range c.Owners {
			if slices.Contains(th.Owners, o) {
				continue
			}
			hint := nearest(o, th.Owners)
			for _, k := range th.Owners {
				if strings.EqualFold(k, o) {
					hint = fmt.Sprintf("owner names are case-sensitive: use %s", k)
				}
			}
			line := c.fmBase + owners.Line
			if i < len(owners.Content) {
				line = c.fmBase + owners.Content[i].Line
			}
			unknown("owners", o, line, th.Owners, hint)
		}
	}
}

// statusHint lists the theme's status keys for an unknown status v. The hint
// names the key when v is a status label, else the nearest key. who names the
// users in that hint ("cards", "flow steps").
func statusHint(th *Theme, v, who string) ([]string, string) {
	keys := make([]string, len(th.Statuses))
	hint := ""
	for i, s := range th.Statuses {
		keys[i] = s.Key
		if strings.EqualFold(s.Label, v) {
			hint = fmt.Sprintf("%q %s use status: %s", s.Label, who, s.Key)
		}
	}
	if hint == "" {
		hint = nearest(v, keys)
	}
	return keys, hint
}

// typeKeys lists the theme's work item types, declaration order.
func typeKeys(th *Theme) []string {
	keys := make([]string, len(th.Types))
	for i, t := range th.Types {
		keys[i] = t.Key
	}
	return keys
}

// typeHint names the type v means: its key when v is a type label, else the nearest key.
func typeHint(th *Theme, v string) string {
	for _, t := range th.Types {
		if strings.EqualFold(t.Label, v) {
			return fmt.Sprintf("%s is type: %s", t.Label, t.Key)
		}
	}
	return nearest(v, typeKeys(th))
}

// nearest suggests the closest allowed value within edit distance 2.
func nearest(v string, allowed []string) string {
	best, bestD := "", 3
	for _, a := range allowed {
		if d := editDistance(strings.ToLower(v), strings.ToLower(a)); d < bestD {
			best, bestD = a, d
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf("did you mean %q?", best)
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// checkLinks reports depends_on, parent and relates targets that are not the
// cards the field needs in the site, and cycles in depends_on and parent,
// which a dependency graph and a tree cannot lay out.
func checkLinks(s *Site, diags *diag.List) {
	cards := map[string]*Card{}
	var all []*Card
	for _, p := range s.Pages {
		for _, c := range p.Cards {
			cards[c.ID] = c
			all = append(all, c)
		}
	}
	for _, c := range all {
		for _, dep := range c.DependsOn {
			if cards[dep] == nil {
				diags.Add(diag.D{Code: diag.BrokenRef, File: c.File, Line: c.line("depends_on"), Card: c.ID,
					Field: "depends_on", Value: dep, Message: fmt.Sprintf("depends_on %q is not a card in project %s", dep, s.Alias)})
			}
		}
		if c.Parent != "" {
			if p := cards[c.Parent]; p == nil || p.Kind != "work" {
				diags.Add(diag.D{Code: diag.BrokenRef, File: c.File, Line: c.line("parent"), Card: c.ID,
					Field: "parent", Value: c.Parent, Message: fmt.Sprintf("parent %q is not a work item in project %s", c.Parent, s.Alias)})
			}
		}
		for _, r := range c.Relates {
			if t := cards[r]; t == nil || t.Kind != "work" {
				diags.Add(diag.D{Code: diag.BrokenRef, File: c.File, Line: c.line("relates"), Card: c.ID,
					Field: "relates", Value: r, Message: fmt.Sprintf("relates %q is not a work item in project %s", r, s.Alias)})
			}
		}
	}
	cycles(all, cards, func(c *Card) []string { return c.DependsOn }, "depends_on", "dependency", diags)
	cycles(all, cards, func(c *Card) []string {
		if c.Parent == "" {
			return nil
		}
		return []string{c.Parent}
	}, "parent", "parent", diags)
}

// cycles reports each cycle that following next from the cards leads back into.
// field is the key the diagnostic points at; what names the cycle in its message.
func cycles(all []*Card, cards map[string]*Card, next func(*Card) []string, field, what string, diags *diag.List) {
	// Depth-first search; a gray node reached again closes a cycle.
	const white, gray, black = 0, 1, 2
	color := map[string]int{}
	var path []string
	var visit func(c *Card)
	visit = func(c *Card) {
		color[c.ID] = gray
		path = append(path, c.ID)
		for _, to := range next(c) {
			d := cards[to]
			switch {
			case d == nil:
			case color[to] == gray:
				i := slices.Index(path, to)
				cyc := append(slices.Clone(path[i:]), to)
				diags.Add(diag.D{Code: diag.DepCycle, File: c.File, Line: c.line(field), Card: c.ID,
					Field: field, Value: to, Message: what + " cycle: " + strings.Join(cyc, " → ")})
			case color[to] == white:
				visit(d)
			}
		}
		path = path[:len(path)-1]
		color[c.ID] = black
	}
	for _, c := range all {
		if color[c.ID] == white {
			visit(c)
		}
	}
}
