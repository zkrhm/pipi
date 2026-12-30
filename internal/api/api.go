// Package api is the operation layer behind `pipi rpc`: read and update the
// Markdown records of a workspace. It is transport-agnostic, so the Connect
// service and the MCP façade share exactly one set of rules.
//
// Every mutation is atomic (temp file, then rename) and validated before it is
// kept: the workspace is reloaded after the write, and a write that introduces
// a `pipi check` error is reverted unless the caller passes Force.
package api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/render"
	"github.com/zkrhm/pipi/internal/ws"
)

// API serves one workspace. Writes are serialized; reads load from source.
type API struct {
	root string
	mu   sync.Mutex
	fbMu sync.Mutex // serializes AddFeedback's read-modify-write, so feedback never conflicts with itself
}

func New(root string) *API { return &API{root: root} }

func (a *API) Root() string { return a.root }

// Error kinds, so a transport can map them to its own status codes without
// matching on message text.
var (
	ErrNotFound  = errors.New("not found")
	ErrConflict  = errors.New("revision conflict")
	ErrExists    = errors.New("already exists")
	ErrInvalid   = errors.New("invalid argument")
	ErrAmbiguous = errors.New("ambiguous")
)

// idRe is what may appear in a card id or a page/site name. It keeps a caller
// from reaching outside the workspace through a crafted id.
var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// Revision is a short content hash. A caller passes the revision it read back
// on write, and the write fails if the file changed in between.
func Revision(b []byte) string {
	if b == nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:16]
}

func (a *API) load() (*ws.Workspace, diag.List) { return ws.Load(a.root) }

// abs resolves a workspace-relative path and refuses anything that escapes the
// root, whatever the input looked like.
func (a *API) abs(rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("%w: empty path", ErrInvalid)
	}
	p := filepath.Join(a.root, filepath.FromSlash(rel))
	clean, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	root, err := filepath.Abs(a.root)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if clean != root && !strings.HasPrefix(clean, root+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: path %q is outside the workspace", ErrInvalid, rel)
	}
	return clean, nil
}

// ---------- reads ----------

// Check loads the workspace and reports its diagnostics. An empty site checks
// everything; a site name narrows the list the way `pipi check <site>` does.
func (a *API) Check(site string) (diag.List, string, error) {
	w, diags := a.load()
	if site != "" {
		s := findSite(w, site)
		if s == nil {
			return nil, "", fmt.Errorf("%w: no site %q in workspace.yaml", ErrNotFound, site)
		}
		diags = OnlySite(diags, w.Root, s)
	}
	pages, cards := 0, 0
	for _, s := range w.Sites {
		pages += len(s.Pages)
		for _, p := range s.Pages {
			cards += len(p.Cards)
		}
	}
	return diags, fmt.Sprintf("%d sites, %d pages, %d cards", len(w.Sites), pages, cards), nil
}

// OnlySite keeps diagnostics for files inside site, plus workspace-level ones.
// It mirrors the filter the CLI applies for `pipi check <site>`.
func OnlySite(diags diag.List, root string, site *ws.Site) diag.List {
	rel, _ := filepath.Rel(root, site.Dir)
	prefix := filepath.ToSlash(rel) + "/"
	var out diag.List
	for _, d := range diags {
		if strings.HasPrefix(d.File, prefix) || !strings.Contains(d.File, "/") || strings.HasPrefix(d.File, "themes/") {
			out = append(out, d)
		}
	}
	return out
}

// WorkspaceInfo is the shape of the workspace: sites, their pages and the
// theme vocabulary a card must draw from.
type WorkspaceInfo struct {
	Root  string     `json:"root"`
	Name  string     `json:"name"`
	Sites []SiteInfo `json:"sites"`
	Pages int        `json:"pages"`
	Cards int        `json:"cards"`
	Open  int        `json:"open"`
}

type SiteInfo struct {
	Alias      string     `json:"alias"`
	Title      string     `json:"title"`
	Theme      string     `json:"theme"`
	Lang       string     `json:"lang"`
	Dir        string     `json:"dir"`
	Pages      []PageInfo `json:"pages"`
	Vocabulary *ws.Theme  `json:"vocabulary,omitempty"`
}

type PageInfo struct {
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	File     string   `json:"file"`
	Cards    int      `json:"cards"`
	Open     int      `json:"open"`
	Sections []string `json:"sections,omitempty"`
}

func (a *API) Workspace() (*WorkspaceInfo, error) {
	w, _ := a.load()
	info := &WorkspaceInfo{Root: w.Root, Name: filepath.Base(w.Root)}
	for _, s := range w.Sites {
		rel, _ := filepath.Rel(w.Root, s.Dir)
		si := SiteInfo{Alias: s.Alias, Title: s.Title, Lang: s.Lang, Dir: filepath.ToSlash(rel), Vocabulary: s.Theme}
		if s.Theme != nil {
			si.Theme = s.Theme.Name
		}
		for _, p := range s.Pages {
			pi := PageInfo{Name: p.Name, Title: p.Title, File: p.File, Cards: len(p.Cards)}
			if pi.Title == "" {
				pi.Title = p.Name
			}
			pi.Open = render.OpenWork(s.Theme, p.Cards)
			for _, sec := range p.Sections {
				pi.Sections = append(pi.Sections, sec.ID)
			}
			si.Pages = append(si.Pages, pi)
			info.Pages++
			info.Cards += pi.Cards
			info.Open += pi.Open
		}
		info.Sites = append(info.Sites, si)
	}
	return info, nil
}

// CardMeta is one card's frontmatter plus where it lives.
type CardMeta struct {
	ID     string   `json:"id"`
	Site   string   `json:"site"`
	Page   string   `json:"page"`
	File   string   `json:"file"`
	Kind   string   `json:"kind"`
	Type   string   `json:"type,omitempty"`
	Status string   `json:"status"`
	System string   `json:"system,omitempty"`
	Owners []string `json:"owners,omitempty"`
	// MachineOwners is the subset of Owners that are machines (AI agents).
	MachineOwners []string `json:"machine_owners,omitempty"`
	Section       string   `json:"section,omitempty"`
	Title         string   `json:"title,omitempty"`
	Parent        string   `json:"parent,omitempty"`
	Relates       []string `json:"relates,omitempty"`
	DependsOn     []string `json:"depends_on,omitempty"`
	Open          bool     `json:"open"`
	Revision      string   `json:"revision"`
}

// Filter narrows ListCards. Empty fields do not filter.
type Filter struct {
	Site, Page, Kind, IDPrefix  string
	Type, Status, System, Owner []string
	OwnerKind                   string // "human" or "machine": a card matches if any owner has that kind
	OpenOnly                    bool
	Limit                       int
}

// ListCards returns the cards matching f, ordered by site, page and id, with
// the total number of matches before Limit was applied.
func (a *API) ListCards(f Filter) ([]CardMeta, int, error) {
	if f.OwnerKind != "" && f.OwnerKind != "human" && f.OwnerKind != "machine" {
		return nil, 0, fmt.Errorf("%w: owner_kind %q is not human or machine", ErrInvalid, f.OwnerKind)
	}
	w, _ := a.load()
	if f.Site != "" && findSite(w, f.Site) == nil {
		return nil, 0, fmt.Errorf("%w: no site %q in workspace.yaml", ErrNotFound, f.Site)
	}
	var out []CardMeta
	for _, s := range w.Sites {
		if f.Site != "" && !strings.EqualFold(s.Alias, f.Site) {
			continue
		}
		for _, p := range s.Pages {
			if f.Page != "" && !strings.EqualFold(p.Name, f.Page) {
				continue
			}
			for _, c := range p.Cards {
				if !matches(c, s.Theme, f) {
					continue
				}
				out = append(out, a.meta(c, s, p))
			}
		}
	}
	total := len(out)
	if f.Limit > 0 && len(out) > f.Limit {
		out = out[:f.Limit]
	}
	return out, total, nil
}

func matches(c *ws.Card, th *ws.Theme, f Filter) bool {
	if f.Kind != "" && c.Kind != f.Kind {
		return false
	}
	if len(f.Type) > 0 && !containsFold(f.Type, c.Type) {
		return false
	}
	if len(f.Status) > 0 && !containsFold(f.Status, c.Status) {
		return false
	}
	if len(f.System) > 0 && !containsFold(f.System, c.System) {
		return false
	}
	if len(f.Owner) > 0 {
		any := false
		for _, o := range c.Owners {
			if containsFold(f.Owner, o) {
				any = true
				break
			}
		}
		if !any {
			return false
		}
	}
	if f.OwnerKind != "" {
		want := f.OwnerKind == "machine"
		if !slices.ContainsFunc(c.Owners, func(o string) bool { return th.Machine(o) == want }) {
			return false
		}
	}
	if f.IDPrefix != "" && !strings.HasPrefix(strings.ToLower(c.ID), strings.ToLower(f.IDPrefix)) {
		return false
	}
	if f.OpenOnly && !(c.Kind == "work" && th.Open(c.Status)) {
		return false
	}
	return true
}

func containsFold(hay []string, needle string) bool {
	for _, h := range hay {
		if strings.EqualFold(h, needle) {
			return true
		}
	}
	return false
}

func (a *API) meta(c *ws.Card, s *ws.Site, p *ws.Page) CardMeta {
	m := CardMeta{
		ID: c.ID, Site: s.Alias, Page: p.Name, File: c.File,
		Kind: c.Kind, Type: c.Type, Status: c.Status, System: c.System,
		Owners: c.Owners, Section: c.Section, Parent: c.Parent,
		Relates: c.Relates, DependsOn: c.DependsOn,
		Open:  c.Kind == "work" && s.Theme.Open(c.Status),
		Title: TitleOf(c.Source),
	}
	for _, o := range c.Owners {
		if s.Theme.Machine(o) {
			m.MachineOwners = append(m.MachineOwners, o)
		}
	}
	if p, err := a.abs(c.File); err == nil {
		if b, err := os.ReadFile(p); err == nil {
			m.Revision = Revision(b)
		}
	}
	return m
}

// TitleOf is the text of the card's `### …` heading, read from the raw body so
// no Markdown rendering is involved.
func TitleOf(body []byte) string {
	for _, line := range strings.Split(string(body), "\n") {
		if t := strings.TrimPrefix(line, "### "); t != line {
			return strings.TrimSpace(t)
		}
	}
	return ""
}

// CardFile is a card's whole file plus its parsed metadata.
type CardFile struct {
	Meta     CardMeta `json:"meta"`
	Content  string   `json:"content"`
	Revision string   `json:"revision"`
}

// GetCard finds a card by id, case-insensitively. site disambiguates an id
// that two sites both use.
func (a *API) GetCard(id, site string) (*CardFile, error) {
	w, _ := a.load()
	s, p, c, err := findCard(w, id, site)
	if err != nil {
		return nil, err
	}
	path, err := a.abs(c.File)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	return &CardFile{Meta: a.meta(c, s, p), Content: string(b), Revision: Revision(b)}, nil
}

// PageFile is a page's whole file plus its outline.
type PageFile struct {
	Info     PageInfo `json:"info"`
	Site     string   `json:"site"`
	Content  string   `json:"content"`
	Revision string   `json:"revision"`
}

func (a *API) GetPage(site, page string) (*PageFile, error) {
	w, _ := a.load()
	s, p, err := findPage(w, site, page)
	if err != nil {
		return nil, err
	}
	path, err := a.abs(p.File)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	pi := PageInfo{Name: p.Name, Title: p.Title, File: p.File, Cards: len(p.Cards), Open: render.OpenWork(s.Theme, p.Cards)}
	if pi.Title == "" {
		pi.Title = p.Name
	}
	for _, sec := range p.Sections {
		pi.Sections = append(pi.Sections, sec.ID)
	}
	return &PageFile{Info: pi, Site: s.Alias, Content: string(b), Revision: Revision(b)}, nil
}

// ---------- lookup ----------

func findSite(w *ws.Workspace, alias string) *ws.Site {
	for _, s := range w.Sites {
		if strings.EqualFold(s.Alias, alias) {
			return s
		}
	}
	return nil
}

func findPage(w *ws.Workspace, site, page string) (*ws.Site, *ws.Page, error) {
	s := findSite(w, site)
	if s == nil {
		return nil, nil, fmt.Errorf("%w: no site %q in workspace.yaml", ErrNotFound, site)
	}
	if page == "" {
		page = "index"
	}
	for _, p := range s.Pages {
		if strings.EqualFold(p.Name, page) {
			return s, p, nil
		}
	}
	return nil, nil, fmt.Errorf("%w: no page %q in site %q", ErrNotFound, page, site)
}

func findCard(w *ws.Workspace, id, site string) (*ws.Site, *ws.Page, *ws.Card, error) {
	if id == "" {
		return nil, nil, nil, fmt.Errorf("%w: empty card id", ErrInvalid)
	}
	type hit struct {
		s *ws.Site
		p *ws.Page
		c *ws.Card
	}
	var hits []hit
	for _, s := range w.Sites {
		if site != "" && !strings.EqualFold(s.Alias, site) {
			continue
		}
		for _, p := range s.Pages {
			for _, c := range p.Cards {
				if strings.EqualFold(c.ID, id) {
					hits = append(hits, hit{s, p, c})
				}
			}
		}
	}
	switch len(hits) {
	case 0:
		return nil, nil, nil, fmt.Errorf("%w: no card %q", ErrNotFound, id)
	case 1:
		return hits[0].s, hits[0].p, hits[0].c, nil
	}
	var where []string
	for _, h := range hits {
		where = append(where, h.s.Alias+"/"+h.p.Name)
	}
	sort.Strings(where)
	return nil, nil, nil, fmt.Errorf("%w: card %q is in %s; pass a site", ErrAmbiguous, id, strings.Join(where, ", "))
}
