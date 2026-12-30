// Package schema checks YAML nodes against small declarative field specs,
// keeping line numbers so diagnostics can point at the offending key.
package schema

import (
	"fmt"
	"regexp"
	"slices"

	"gopkg.in/yaml.v3"
)

type Kind int

const (
	Str  Kind = iota // any non-null scalar, read as text
	Int              // !!int
	Num              // !!int or !!float
	Bool             // !!bool
	Date             // YYYY-MM-DD
	List             // sequence of Elem
	Map              // mapping with the fixed keys in Fields
	Dict             // mapping with free keys, values are Elem
	Any              // not checked
)

var kindNames = map[Kind]string{
	Str: "text", Int: "integer", Num: "number", Bool: "true/false", Date: "date (YYYY-MM-DD)",
	List: "list", Map: "mapping", Dict: "mapping", Any: "value",
}

type Field struct {
	Name     string
	Kind     Kind
	Required bool
	Enum     []string
	Fields   []Field // Map
	Elem     *Field  // List, Dict
}

// Problem is one schema violation. Path is dotted ("src.change", "tiles[1].num").
type Problem struct {
	Line    int
	Path    string
	Value   string
	Allowed []string
	Msg     string
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// Validate checks n against f. A nil n is treated as an empty mapping.
func Validate(n *yaml.Node, f Field) []Problem {
	var ps []Problem
	if n == nil {
		n = &yaml.Node{Kind: yaml.MappingNode, Line: 1}
	}
	check(n, f, f.Name, &ps)
	return ps
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func check(n *yaml.Node, f Field, path string, ps *[]Problem) {
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	bad := func(msg string, a ...any) {
		*ps = append(*ps, Problem{Line: n.Line, Path: path, Value: n.Value, Msg: fmt.Sprintf(msg, a...)})
	}
	if n.Kind == yaml.ScalarNode && n.Tag == "!!null" && f.Kind != Any {
		bad("%s has no value; expected %s", path, kindNames[f.Kind])
		return
	}
	switch f.Kind {
	case Any:
		return
	case Map:
		if n.Kind != yaml.MappingNode {
			bad("%s must be a mapping", orTop(path))
			return
		}
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			sub, ok := lookup(f.Fields, k.Value)
			if !ok {
				*ps = append(*ps, Problem{Line: k.Line, Path: join(path, k.Value), Value: k.Value,
					Allowed: names(f.Fields), Msg: fmt.Sprintf("unknown field %q", join(path, k.Value))})
				continue
			}
			seen[k.Value] = true
			check(v, sub, join(path, k.Value), ps)
		}
		for _, sub := range f.Fields {
			if sub.Required && !seen[sub.Name] {
				*ps = append(*ps, Problem{Line: n.Line, Path: join(path, sub.Name),
					Msg: fmt.Sprintf("missing required field %q", join(path, sub.Name))})
			}
		}
	case Dict:
		if n.Kind != yaml.MappingNode {
			bad("%s must be a mapping", orTop(path))
			return
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			check(n.Content[i+1], *f.Elem, join(path, n.Content[i].Value), ps)
		}
	case List:
		if n.Kind != yaml.SequenceNode {
			bad("%s must be a list", orTop(path))
			return
		}
		for i, e := range n.Content {
			check(e, *f.Elem, fmt.Sprintf("%s[%d]", path, i), ps)
		}
	case Str, Int, Num, Bool, Date:
		if n.Kind != yaml.ScalarNode {
			bad("%s must be %s", orTop(path), kindNames[f.Kind])
			return
		}
		switch {
		case f.Kind == Num && n.Tag != "!!int" && n.Tag != "!!float",
			f.Kind == Int && n.Tag != "!!int",
			f.Kind == Bool && n.Tag != "!!bool",
			f.Kind == Date && !dateRe.MatchString(n.Value):
			bad("%s must be %s, got %q", path, kindNames[f.Kind], n.Value)
			return
		}
		if len(f.Enum) > 0 && !slices.Contains(f.Enum, n.Value) {
			*ps = append(*ps, Problem{Line: n.Line, Path: path, Value: n.Value, Allowed: f.Enum,
				Msg: fmt.Sprintf("%s: %q is not allowed", path, n.Value)})
		}
	}
}

func orTop(path string) string {
	if path == "" {
		return "document"
	}
	return path
}

func lookup(fs []Field, name string) (Field, bool) {
	for _, f := range fs {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

func names(fs []Field) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.Name
	}
	return out
}

// Key returns the value node for key in mapping n, or nil.
func Key(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}
