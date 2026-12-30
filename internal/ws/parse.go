package ws

import (
	"fmt"
	"slices"
	"strings"

	"github.com/yuin/goldmark/ast"

	"github.com/zkrhm/pipi/internal/diag"
)

// parsePage reads a page file: frontmatter, then `## Title {#id}` sections.
func parsePage(p *Page, raw []byte, diags *diag.List) {
	fm, body, bodyLine, ok := splitFrontmatter(raw)
	if !ok {
		diags.Add(diag.D{Code: diag.Schema, File: p.File, Line: 1, Message: "missing frontmatter",
			Hint: "start the page with ---, title: …, ---"})
	} else if n, ok := parseYAML(fm, p.File, 1, diags, ""); ok && validate(n, pageSpec, p.File, 1, diags, "") && n != nil {
		_ = n.Decode(&struct {
			Title   *string `yaml:"title"`
			Eyebrow *string `yaml:"eyebrow"`
			Sub     *string `yaml:"sub"`
		}{&p.Title, &p.Eyebrow, &p.Sub})
	}

	p.Source = body
	d := &doc{file: p.File, src: body, base: bodyLine, theme: p.Site.Theme, diags: diags}
	seen := map[string]bool{}
	var cur *Section
	root := d.parse()
	p.images = imageLinks(root, d)
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok && h.Level == 2 {
			id, _ := h.AttributeString("id")
			ids, _ := id.([]byte)
			cur = &Section{ID: string(ids), Heading: h}
			if cls, ok := h.AttributeString("class"); ok {
				cur.Sub = slices.Contains(strings.Fields(string(cls.([]byte))), "sub")
			}
			switch {
			case cur.Sub && len(p.Sections) == 0:
				d.add(diag.D{Code: diag.Schema, Line: d.nodeLine(h), Field: "section", Value: cur.ID,
					Message: "the first section cannot be .sub", Hint: ".sub nests a section under the one above it"})
			case cur.ID == "":
				d.add(diag.D{Code: diag.Schema, Line: d.nodeLine(h), Field: "section",
					Message: "section heading has no {#id}", Hint: "write ## Title {#s01}; the id must stay stable"})
			case seen[cur.ID]:
				d.add(diag.D{Code: diag.Schema, Line: d.nodeLine(h), Field: "section", Value: cur.ID,
					Message: fmt.Sprintf("section id %q is used twice on this page", cur.ID)})
			}
			seen[cur.ID] = true
			p.Sections = append(p.Sections, cur)
			continue
		}
		b := d.block(n, true)
		if b == nil {
			continue
		}
		if cur == nil {
			if _, isCards := b.(CardsBlock); isCards {
				d.add(diag.D{Code: diag.Schema, Line: d.nodeLine(n), Field: "cards",
					Message: "cards block must be inside a ## section", Hint: "cards are placed by their section: field"})
				continue
			}
			p.Intro = append(p.Intro, b)
			continue
		}
		cur.Blocks = append(cur.Blocks, b)
	}
}

// parseCard reads a card file: frontmatter, `### title`, field paragraphs and blocks.
func parseCard(c *Card, raw []byte, th *Theme, diags *diag.List) {
	fm, body, bodyLine, ok := splitFrontmatter(raw)
	if !ok {
		diags.Add(diag.D{Code: diag.Schema, File: c.File, Line: 1, Message: "missing frontmatter",
			Hint: "start the card with ---, id: …, kind: …, ---"})
	} else if n, ok := parseYAML(fm, c.File, 1, diags, ""); ok {
		c.fm, c.fmBase = n, 1
		if n != nil {
			// Decode before validating so the card ID is known for diagnostics;
			// type errors are reported by validate.
			_ = n.Decode(&struct {
				ID        *string   `yaml:"id"`
				Kind      *string   `yaml:"kind"`
				Type      *string   `yaml:"type"`
				Parent    *string   `yaml:"parent"`
				Relates   *[]string `yaml:"relates"`
				System    *string   `yaml:"system"`
				Status    *string   `yaml:"status"`
				Label     *string   `yaml:"label"`
				Owners    *[]string `yaml:"owners"`
				Section   *string   `yaml:"section"`
				Src       **Src     `yaml:"src"`
				Widgets   *[]int    `yaml:"widgets"`
				DependsOn *[]string `yaml:"depends_on"`
			}{&c.ID, &c.Kind, &c.Type, &c.Parent, &c.Relates, &c.System, &c.Status, &c.Label, &c.Owners, &c.Section, &c.Src, &c.Widgets, &c.DependsOn})
		}
		validate(n, cardSpec, c.File, 1, diags, c.ID)
	}

	c.Source = body
	d := &doc{file: c.File, card: c.ID, src: body, base: bodyLine, theme: th, diags: diags}
	root := d.parse()
	c.images = imageLinks(root, d)
	n := root.FirstChild()
	if h, ok := n.(*ast.Heading); ok && h.Level == 3 {
		c.Title = h
		n = n.NextSibling()
	} else {
		d.add(diag.D{Code: diag.Schema, Line: bodyLine, Field: "title",
			Message: "card has no title", Hint: "the body starts with ### <title>"})
	}

	keys := make([]string, len(th.Fields))
	for i, f := range th.Fields {
		keys[i] = f.Key
	}
	have := map[string]bool{}
	for ; n != nil; n = n.NextSibling() {
		if p, ok := n.(*ast.Paragraph); ok {
			if key, ok := fieldMarker(p, body); ok {
				switch {
				case !slices.Contains(keys, key):
					d.add(diag.D{Code: diag.Schema, Line: d.nodeLine(p), Field: key, Value: key, Allowed: keys,
						Message: fmt.Sprintf("unknown field marker **%s**", key)})
				case have[key]:
					d.add(diag.D{Code: diag.Schema, Line: d.nodeLine(p), Field: key,
						Message: fmt.Sprintf("field **%s** appears twice", key)})
				default:
					have[key] = true
					c.Body = append(c.Body, Field{Key: key, Para: p})
				}
				continue
			}
		}
		if b := d.block(n, false); b != nil {
			c.Body = append(c.Body, b)
		}
	}
}
