package render

import (
	"html/template"
	"regexp"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"

	"github.com/zkrhm/pipi/internal/ws"
)

// details renders a ```details block. Code is highlighted at render time so the
// page needs no script for it; `text` made of `Key: value` lines becomes a list.
func (r *pageRenderer) details(d ws.Details) template.HTML {
	lang := strings.ToLower(d.Lang)
	if lang == "" && sqlStart.MatchString(d.Code) {
		lang = "sql"
	}
	if lang == "" || lang == "text" || lang == "txt" {
		if kv := keyValues(d.Code); kv != nil {
			for i := range kv {
				kv[i].Val = r.linkIDs(kv[i].Text)
			}
			return r.exec("details-kv", map[string]any{"Rows": kv, "T": r.t})
		}
	}
	lx := lexer(lang, d.Code)
	label := ""
	if lx != nil {
		label = strings.ToUpper(lang)
	}
	return r.exec("details", map[string]any{"Lang": lang, "Label": label, "Code": highlight(lx, d.Code), "T": r.t})
}

var sqlStart = regexp.MustCompile(`(?i)^\s*(select|with|insert|update|delete|create|alter|drop)\b`)

// lexer returns the lexer for a block's language, nil for plain text. dbt, and
// SQL that holds Jinja tags, get Jinja over SQL.
func lexer(lang, code string) chroma.Lexer {
	switch {
	case lang == "" || lang == "text":
		return nil
	case lang == "dbt", lang == "sql" && jinjaTag.MatchString(code):
		return dbtLexer
	}
	return lexers.Get(lang)
}

var jinjaTag = regexp.MustCompile(`\{[{%#]`)

// dbtLexer lexes {{ }}, {% %} and {# #} as Jinja and the rest as SQL. Jinja
// marks its delimiters CommentPreproc, which would colour them like comments;
// they get the tag colour instead.
var dbtLexer = chroma.DelegatingLexer(lexers.Get("sql"), chroma.TypeRemappingLexer(lexers.Get("jinja"),
	chroma.TypeMapping{{From: chroma.CommentPreproc, To: chroma.NameTag}}))

// kvKey is the start of a `Key: value` line: a capitalised label, then ": ".
var kvKey = regexp.MustCompile(`^([A-Z][^:\n]{0,40}): `)

type kvRow struct {
	Key, Text string
	Val       template.HTML
}

// keyValues splits text whose first line is `Key: value` into rows; lines that
// do not start a key continue the row above. It returns nil for other text.
func keyValues(s string) []kvRow {
	var rows []kvRow
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if m := kvKey.FindStringSubmatch(l); m != nil {
			rows = append(rows, kvRow{Key: m[1], Text: strings.TrimSpace(l[len(m[0]):])})
			continue
		}
		if len(rows) == 0 {
			return nil
		}
		if l = strings.TrimSpace(l); l != "" {
			rows[len(rows)-1].Text += "\n" + l
		}
	}
	return rows
}

var idRe = regexp.MustCompile(`\b[A-Z][A-Z0-9]*(?:-[A-Z0-9]+)+\b`)

// linkIDs escapes s and turns IDs of cards on this page into status chips.
func (r *pageRenderer) linkIDs(s string) template.HTML {
	var b strings.Builder
	last := 0
	for _, m := range idRe.FindAllStringIndex(s, -1) {
		if _, ok := r.cards[s[m[0]:m[1]]]; !ok {
			continue
		}
		b.WriteString(template.HTMLEscapeString(s[last:m[0]]))
		b.WriteString(r.ref(&ws.Ref{Target: s[m[0]:m[1]]}))
		last = m[1]
	}
	b.WriteString(template.HTMLEscapeString(s[last:]))
	return template.HTML(strings.ReplaceAll(b.String(), "\n", "<br>"))
}

// highlight wraps tokens in short classes (hl-k keyword, hl-s string, …) that
// pipi.css colours per theme. Without a lexer the code is only escaped.
func highlight(lx chroma.Lexer, code string) template.HTML {
	if lx == nil {
		return template.HTML(template.HTMLEscapeString(code))
	}
	it, err := chroma.Coalesce(lx).Tokenise(nil, code)
	if err != nil {
		return template.HTML(template.HTMLEscapeString(code))
	}
	var b strings.Builder
	for t := it(); t != chroma.EOF; t = it() {
		v := template.HTMLEscapeString(t.Value)
		if c := tokenClass(t.Type); c != "" && strings.TrimSpace(t.Value) != "" {
			b.WriteString(`<span class="hl-` + c + `">` + v + `</span>`)
		} else {
			b.WriteString(v)
		}
	}
	return template.HTML(b.String())
}

func tokenClass(t chroma.TokenType) string {
	switch {
	case t == chroma.KeywordType, t == chroma.NameClass, t == chroma.NameTag:
		return "t"
	case t.InCategory(chroma.Keyword), t == chroma.OperatorWord:
		return "k"
	case t.InCategory(chroma.Comment):
		return "c"
	case t.InSubCategory(chroma.LiteralString):
		return "s"
	case t.InSubCategory(chroma.LiteralNumber):
		return "n"
	case t == chroma.NameBuiltin, t == chroma.NameBuiltinPseudo, t == chroma.NameFunction, t == chroma.NameDecorator:
		return "f"
	case t == chroma.NameVariable, t == chroma.NameAttribute, t == chroma.NameConstant:
		return "v"
	}
	return ""
}
