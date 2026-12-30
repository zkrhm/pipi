package api

import (
	"bytes"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/zkrhm/pipi/internal/ws"
)

// Patch changes a card without resending its body. A nil field is left alone;
// a scalar set to "" and a list set to empty both remove the field, which is
// how an optional one like parent is cleared.
type Patch struct {
	Kind, Type, Status, System, Section, Parent *string
	Owners, Relates, DependsOn                  *[]string
	Title                                       *string // the `### …` heading
	BodyReplace, BodyAppend                     *string
}

// Empty reports whether the patch would change nothing.
func (p Patch) Empty() bool {
	return p.Kind == nil && p.Type == nil && p.Status == nil && p.System == nil &&
		p.Section == nil && p.Parent == nil && p.Owners == nil && p.Relates == nil &&
		p.DependsOn == nil && p.Title == nil && p.BodyReplace == nil && p.BodyAppend == nil
}

// fmOrder is the frontmatter field order the records follow, so a field this
// patch adds lands where a reader expects it instead of at the end.
var fmOrder = []string{"id", "kind", "type", "system", "status", "owners", "section", "parent", "relates", "depends_on", "src"}

// PatchCard rewrites one card's frontmatter fields and body edits, then goes
// through the same validated write path as a whole-file write.
func (a *API) PatchCard(id, site string, p Patch, revision string, force bool) (*Result, error) {
	if p.Empty() {
		return nil, fmt.Errorf("%w: patch changes nothing", ErrInvalid)
	}
	if p.BodyReplace != nil && p.BodyAppend != nil {
		return nil, fmt.Errorf("%w: set either body replace or body append, not both", ErrInvalid)
	}
	cur, err := a.GetCard(id, site)
	if err != nil {
		return nil, err
	}
	if revision != "" && cur.Revision != revision {
		return nil, fmt.Errorf("%w: %s is at revision %s, not %s", ErrConflict, cur.Meta.File, cur.Revision, revision)
	}
	next, err := applyPatch([]byte(cur.Content), p)
	if err != nil {
		return nil, err
	}
	// cur.Revision, not the caller's: the patch was computed from this content.
	return a.apply(cur.Meta.File, next, cur.Revision, force, mustExist)
}

// applyPatch is the pure transformation, kept separate so it can be tested
// without touching a workspace.
func applyPatch(content []byte, p Patch) ([]byte, error) {
	fm, body, ok := ws.SplitFrontmatter(content)
	if !ok {
		return nil, fmt.Errorf("%w: card has no --- frontmatter block", ErrInvalid)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(fm, &doc); err != nil {
		return nil, fmt.Errorf("%w: frontmatter is not valid YAML: %v", ErrInvalid, err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, fmt.Errorf("%w: frontmatter is not a mapping", ErrInvalid)
	}
	m := doc.Content[0]

	for _, f := range []struct {
		key string
		val *string
	}{
		{"kind", p.Kind}, {"type", p.Type}, {"status", p.Status},
		{"system", p.System}, {"section", p.Section}, {"parent", p.Parent},
	} {
		if f.val != nil {
			setScalar(m, f.key, *f.val)
		}
	}
	for _, f := range []struct {
		key string
		val *[]string
	}{
		{"owners", p.Owners}, {"relates", p.Relates}, {"depends_on", p.DependsOn},
	} {
		if f.val != nil {
			setList(m, f.key, *f.val)
		}
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(m); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}

	newBody := string(body)
	switch {
	case p.BodyReplace != nil:
		newBody = "\n" + strings.TrimLeft(strings.ReplaceAll(*p.BodyReplace, "\r\n", "\n"), "\n")
	case p.BodyAppend != nil:
		add := strings.Trim(strings.ReplaceAll(*p.BodyAppend, "\r\n", "\n"), "\n")
		newBody = strings.TrimRight(newBody, "\n") + "\n\n" + add
	}
	if p.Title != nil {
		newBody = setTitle(newBody, *p.Title)
	}

	out := "---\n" + buf.String() + "---\n" + newBody
	return normalize(out), nil
}

// setTitle replaces the card's `### …` heading, or adds one when the body has
// no heading yet.
func setTitle(body, title string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "### ") {
			lines[i] = "### " + title
			return strings.Join(lines, "\n")
		}
	}
	return "\n### " + title + "\n" + strings.TrimLeft(body, "\n")
}

// keyIndex is the position of key in a mapping's key/value run, or -1.
func keyIndex(m *yaml.Node, key string) int {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return i
		}
	}
	return -1
}

// insertAt is where a new key belongs: before the first field that follows it
// in fmOrder, else at the end.
func insertAt(m *yaml.Node, key string) int {
	rank := func(k string) int {
		for i, o := range fmOrder {
			if o == k {
				return i
			}
		}
		return len(fmOrder)
	}
	want := rank(key)
	for i := 0; i+1 < len(m.Content); i += 2 {
		if rank(m.Content[i].Value) > want {
			return i
		}
	}
	return len(m.Content)
}

// put replaces key's value node, inserts the pair in canonical order, or
// removes the pair when val is nil.
func put(m *yaml.Node, key string, val *yaml.Node) {
	i := keyIndex(m, key)
	if val == nil {
		if i >= 0 {
			m.Content = append(m.Content[:i], m.Content[i+2:]...)
		}
		return
	}
	if i >= 0 {
		// Keep the quoting the record already used for this field.
		if old := m.Content[i+1]; old.Kind == yaml.ScalarNode && val.Kind == yaml.ScalarNode && old.Style != 0 {
			val.Style = old.Style
		} else if old := m.Content[i+1]; old.Kind == yaml.SequenceNode && val.Kind == yaml.SequenceNode {
			val.Style = old.Style
		}
		m.Content[i+1] = val
		return
	}
	at := insertAt(m, key)
	k := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	m.Content = append(m.Content[:at], append([]*yaml.Node{k, val}, m.Content[at:]...)...)
}

func setScalar(m *yaml.Node, key, val string) {
	if val == "" {
		put(m, key, nil)
		return
	}
	put(m, key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: val})
}

// setList writes a flow sequence, `owners: [sysfo, DevOps]`, the form the
// records use.
func setList(m *yaml.Node, key string, vals []string) {
	if len(vals) == 0 {
		put(m, key, nil)
		return
	}
	seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	for _, v := range vals {
		seq.Content = append(seq.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: v})
	}
	put(m, key, seq)
}
