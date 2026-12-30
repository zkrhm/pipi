package ws

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/schema"
)

// Workspaces lists the workspace folders directly under root, those holding a
// workspace.yaml, sorted by name.
func Workspaces(root string) []string {
	entries, _ := os.ReadDir(root)
	var out []string
	for _, e := range entries {
		dir := filepath.Join(root, e.Name())
		if _, err := os.Stat(filepath.Join(dir, "workspace.yaml")); err == nil {
			out = append(out, dir)
		}
	}
	return out
}

// Find walks up from dir to the nearest folder holding workspace.yaml.
func Find(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "workspace.yaml")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no workspace.yaml in this directory or any parent")
		}
		dir = parent
	}
}

type loader struct {
	root   string
	diags  diag.List
	themes map[string]*Theme
}

func (l *loader) rel(p string) string {
	r, err := filepath.Rel(l.root, p)
	if err != nil {
		return filepath.ToSlash(p)
	}
	return filepath.ToSlash(r)
}

func (l *loader) read(p string) ([]byte, bool) {
	b, err := os.ReadFile(p)
	if err != nil {
		msg := err.Error()
		var pe *fs.PathError
		if errors.As(err, &pe) {
			msg = pe.Err.Error()
		}
		l.diags.Add(diag.D{Code: diag.MissingFile, File: l.rel(p), Message: "cannot read file: " + msg})
		return nil, false
	}
	return []byte(strings.ReplaceAll(string(b), "\r\n", "\n")), true
}

func (l *loader) yamlFile(p string) (*yaml.Node, bool) {
	b, ok := l.read(p)
	if !ok {
		return nil, false
	}
	return parseYAML(b, l.rel(p), 0, &l.diags, "")
}

// Load reads and validates the whole workspace at root. Themes come from
// root/themes, then from the shared themes folder beside the workspace folders.
// The returned workspace is usable for rendering only when diags has no errors.
func Load(root string) (*Workspace, diag.List) {
	l := &loader{root: root, themes: map[string]*Theme{}}
	w := &Workspace{Root: root}
	wsFile := filepath.Join(root, "workspace.yaml")
	n, ok := l.yamlFile(wsFile)
	if ok && validate(n, workspaceSpec, l.rel(wsFile), 0, &l.diags, "") {
		var cfg struct {
			Title string `yaml:"title"`
			Sites map[string]struct {
				Path string `yaml:"path"`
				URL  string `yaml:"url"`
			} `yaml:"sites"`
		}
		_ = n.Decode(&cfg)
		w.Title = cfg.Title
		aliases := make([]string, 0, len(cfg.Sites))
		for a := range cfg.Sites {
			aliases = append(aliases, a)
		}
		sort.Strings(aliases)
		for _, a := range aliases {
			s := &Site{Alias: a, Dir: filepath.Join(root, cfg.Sites[a].Path), URL: cfg.Sites[a].URL}
			if l.site(s) {
				w.Sites = append(w.Sites, s)
			}
		}
	}
	check(w, &l.diags)
	checkMetrics(w, &l.diags)
	l.diags.Sort()
	return w, l.diags
}

func (l *loader) site(s *Site) bool {
	f := filepath.Join(s.Dir, "site.yaml")
	n, ok := l.yamlFile(f)
	if !ok || !validate(n, siteSpec, l.rel(f), 0, &l.diags, "") {
		return false
	}
	var cfg struct {
		Title   string   `yaml:"title"`
		Theme   string   `yaml:"theme"`
		Lang    string   `yaml:"lang"`
		Palette string   `yaml:"palette"`
		Pages   []string `yaml:"pages"`
		Rev     int      `yaml:"rev"`
	}
	_ = n.Decode(&cfg)
	s.Title, s.Lang, s.Rev, s.Palette = cfg.Title, cfg.Lang, cfg.Rev, cfg.Palette
	if s.Lang == "" {
		s.Lang = "en"
	}
	if s.Theme = l.theme(cfg.Theme); s.Theme == nil {
		return false
	}
	for _, name := range cfg.Pages {
		file, items := filepath.Join(s.Dir, name, "page.md"), filepath.Join(s.Dir, name, "items")
		if name == "index" {
			file, items = filepath.Join(s.Dir, "index.md"), filepath.Join(s.Dir, "items")
		}
		raw, ok := l.read(file)
		if !ok {
			continue
		}
		p := &Page{Name: name, File: l.rel(file), Site: s}
		parsePage(p, raw, &l.diags)
		paths, _ := filepath.Glob(filepath.Join(items, "*.md"))
		sort.Strings(paths)
		for _, cp := range paths {
			raw, ok := l.read(cp)
			if !ok {
				continue
			}
			c := &Card{File: l.rel(cp)}
			parseCard(c, raw, s.Theme, &l.diags)
			p.Cards = append(p.Cards, c)
		}
		s.Pages = append(s.Pages, p)
	}
	return true
}

func (l *loader) theme(name string) *Theme {
	if t, ok := l.themes[name]; ok {
		return t
	}
	f := filepath.Join(l.root, "themes", name+".yaml")
	if shared := filepath.Join(filepath.Dir(l.root), "themes", name+".yaml"); !exists(f) && exists(shared) {
		f = shared
	}
	n, ok := l.yamlFile(f)
	if !ok || !validate(n, themeSpec, l.rel(f), 0, &l.diags, "") {
		l.themes[name] = nil
		return nil
	}
	t := &Theme{Name: name}
	_ = schema.Key(n, "owners").Decode(&t.Owners)
	for _, kv := range pairs(schema.Key(n, "statuses")) {
		var st struct{ Symbol, Label string }
		_ = kv[1].Decode(&st)
		t.Statuses = append(t.Statuses, Status{Key: kv[0].Value, Symbol: st.Symbol, Label: st.Label})
	}
	for _, kv := range pairs(schema.Key(n, "systems")) {
		t.Systems = append(t.Systems, Entry{kv[0].Value, kv[1].Value})
	}
	for _, kv := range pairs(schema.Key(n, "types")) {
		t.Types = append(t.Types, Entry{kv[0].Value, kv[1].Value})
	}
	for _, kv := range pairs(schema.Key(n, "fields")) {
		t.Fields = append(t.Fields, Entry{kv[0].Value, kv[1].Value})
	}
	if m := schema.Key(n, "machines"); m != nil {
		_ = m.Decode(&t.Machines)
		for i, k := range t.Machines {
			switch {
			case slices.Contains(t.Machines[:i], k):
				l.diags.Add(diag.D{Code: diag.Schema, File: l.rel(f), Line: m.Content[i].Line, Field: "machines", Value: k,
					Message: fmt.Sprintf("machine owner %q is listed twice", k)})
			case !slices.Contains(t.Owners, k):
				l.diags.Add(diag.D{Code: diag.UnknownValue, File: l.rel(f), Line: m.Content[i].Line, Field: "machines",
					Value: k, Allowed: t.Owners, Message: fmt.Sprintf("unknown machine owner %q", k), Hint: nearest(k, t.Owners)})
			}
		}
	}
	if c := schema.Key(n, "closed"); c != nil {
		_ = c.Decode(&t.Closed)
		for i, k := range t.Closed {
			if _, ok := t.Status(k); !ok {
				keys := make([]string, len(t.Statuses))
				for j, s := range t.Statuses {
					keys[j] = s.Key
				}
				l.diags.Add(diag.D{Code: diag.UnknownValue, File: l.rel(f), Line: c.Content[i].Line, Field: "closed",
					Value: k, Allowed: keys, Message: fmt.Sprintf("closed status %q is not in statuses", k)})
			}
		}
	}
	l.themes[name] = t
	return t
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// pairs returns a mapping's key/value nodes in document order.
func pairs(n *yaml.Node) [][2]*yaml.Node {
	var out [][2]*yaml.Node
	for i := 0; i+1 < len(n.Content); i += 2 {
		out = append(out, [2]*yaml.Node{n.Content[i], n.Content[i+1]})
	}
	return out
}
