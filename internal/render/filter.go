package render

import (
	"html/template"
	"slices"
	"strconv"
	"strings"

	"github.com/zkrhm/pipi/internal/ws"
)

type filterOpt struct {
	Value, Label string
	N            int
}

type filter struct {
	Key, Label string
	Opts       []filterOpt
	Multi      bool // toggle buttons, several may be pressed (OR); else one <select>
}

// none is the filter value of a card without an owner or a dated src.
const none = "-"

// filterValues are the values a card has for one filter dimension; owner may
// have several, the others exactly one.
func filterValues(c *ws.Card, key string) []string {
	switch key {
	case "owner":
		if len(c.Owners) == 0 {
			return []string{none}
		}
		return c.Owners
	case "src":
		if c.Src == nil || c.Src.Date == "" {
			return []string{none}
		}
		return []string{strings.TrimSpace(c.Src.Date + " " + c.Src.Change)}
	case "status":
		return []string{c.Status}
	case "system":
		return []string{c.System}
	case "type":
		if c.Type == "" {
			return []string{none}
		}
		return []string{c.Type}
	}
	return nil
}

// filterAttrs are the data-f-* attributes pipi.js matches the filter bar against.
// Values are |-delimited so a card with several owners matches each.
func filterAttrs(c *ws.Card) string {
	var b strings.Builder
	for _, k := range []string{"owner", "src", "status", "system", "type"} {
		b.WriteString(` data-f-` + k + `="|` + template.HTMLEscapeString(strings.Join(filterValues(c, k), "|")) + `|"`)
	}
	return b.String()
}

// filters builds the bar for a ```cards block: one select per listed dimension
// (system: a group of toggle buttons), with the values present in cs and how
// many cards carry each.
func (r *pageRenderer) filters(keys []string, cs []*ws.Card) []filter {
	if len(cs) == 0 {
		return nil
	}
	th := r.p.Site.Theme
	var out []filter
	for _, k := range keys {
		n := map[string]int{}
		var vals []string
		for _, c := range cs {
			for _, v := range filterValues(c, k) {
				if n[v] == 0 {
					vals = append(vals, v)
				}
				n[v]++
			}
		}
		f := filter{Key: k}
		var rank func(string) int
		switch k {
		case "owner":
			f.Label = r.t.FOwner
			rank = func(v string) int { return indexOr(slices.Index(th.Owners, v), len(th.Owners)) }
		case "src":
			f.Label = r.t.FSrc
		case "status":
			f.Label = r.t.FStatus
			rank = func(v string) int {
				return indexOr(slices.IndexFunc(th.Statuses, func(s ws.Status) bool { return s.Key == v }), len(th.Statuses))
			}
		case "system":
			f.Label = r.t.FSystem
			f.Multi = true
			rank = func(v string) int {
				return indexOr(slices.IndexFunc(th.Systems, func(e ws.Entry) bool { return e.Key == v }), len(th.Systems))
			}
		case "type":
			f.Label = r.t.FType
			rank = func(v string) int {
				return indexOr(slices.IndexFunc(th.Types, func(e ws.Entry) bool { return e.Key == v }), len(th.Types))
			}
		}
		if rank == nil {
			// Newest update first; cards without a date last.
			slices.SortFunc(vals, func(a, b string) int {
				if a == none || b == none {
					return boolInt(a == none) - boolInt(b == none)
				}
				return strings.Compare(b, a)
			})
		} else {
			slices.SortStableFunc(vals, func(a, b string) int {
				if a == none || b == none {
					return boolInt(a == none) - boolInt(b == none)
				}
				return rank(a) - rank(b)
			})
		}
		for _, v := range vals {
			f.Opts = append(f.Opts, filterOpt{Value: v, Label: r.filterLabel(k, v), N: n[v]})
		}
		out = append(out, f)
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func indexOr(i, fallback int) int {
	if i < 0 {
		return fallback
	}
	return i
}

func (r *pageRenderer) filterLabel(key, v string) string {
	th := r.p.Site.Theme
	switch {
	case key == "owner" && v == none:
		return r.t.NoOwner
	case key == "owner" && th.Machine(v):
		return machineGlyph + " " + v + " · " + r.t.Machine
	case key == "src" && v == none:
		return r.t.NoSrc
	case key == "src":
		date, change, _ := strings.Cut(v, " ")
		l := r.date(date)
		switch change {
		case "new":
			l += " · " + r.t.New
		case "updated":
			l += " · " + r.t.Updated
		}
		return l
	case key == "status":
		st, _ := th.Status(v)
		return st.Symbol + " " + st.Label
	case key == "system":
		return th.SystemLabel(v)
	case key == "type" && v == none:
		return r.t.NoType
	case key == "type" && th.TypeLabel(v) != "":
		return th.TypeLabel(v)
	}
	return v
}

// date writes 2026-10-26 as "26 Okt 2026" in the page's language.
func (r *pageRenderer) date(iso string) string {
	p := strings.Split(iso, "-")
	if len(p) != 3 {
		return iso
	}
	m, err1 := strconv.Atoi(p[1])
	d, err2 := strconv.Atoi(p[2])
	if err1 != nil || err2 != nil || m < 1 || m > 12 {
		return iso
	}
	return strconv.Itoa(d) + " " + r.t.Months[m-1] + " " + p[0]
}
