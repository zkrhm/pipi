package render

import (
	"strings"
	"testing"
)

func TestLexerPick(t *testing.T) {
	for _, c := range []struct {
		lang, code string
		want       string
	}{
		{"", "select 1", ""},
		{"text", "{{ x }}", ""},
		{"sql", "select 1", "SQL"},
		{"sql", "select * from {{ ref('a') }}", "dbt"},
		{"sql", "{# note #} select 1", "dbt"},
		{"dbt", "select 1", "dbt"},
		{"yaml", "a: {{ b }}", "YAML"},
	} {
		got := ""
		if lx := lexer(c.lang, c.code); lx == dbtLexer {
			got = "dbt"
		} else if lx != nil {
			got = lx.Config().Name
		}
		if got != c.want {
			t.Errorf("lexer(%q, %q) = %q, want %q", c.lang, c.code, got, c.want)
		}
	}
}

func TestHighlightDbt(t *testing.T) {
	src := `{{ config(materialized='incremental') }}
{# model notes,
   two lines #}
/* block with {{ var('x') }}
   inside */
select id -- trailing
from {{ ref('stg_orders') }}
{%- if is_incremental() %}
where note = '{{ var("n") | upper }}'
{%- endif %}`
	lines := strings.Split(src, "\n")
	got := highlightLines(dbtLexer, lines)
	if len(got) != len(lines) {
		t.Fatalf("got %d lines, want %d", len(got), len(lines))
	}
	for i, want := range []string{
		`<span class="hl-t">{{</span> <span class="hl-v">config</span>(<span class="hl-v">materialized</span>=<span class="hl-s">&#39;incremental&#39;</span>) <span class="hl-t">}}</span>`,
		`<span class="hl-c">{# model notes,</span>`,
		`<span class="hl-c">   two lines #}</span>`,
		`<span class="hl-c">/* block with </span><span class="hl-t">{{</span> <span class="hl-v">var</span>(<span class="hl-s">&#39;x&#39;</span>) <span class="hl-t">}}</span>`,
		`<span class="hl-c">   inside */</span>`,
		`<span class="hl-k">select</span> id <span class="hl-c">-- trailing</span>`,
		`<span class="hl-k">from</span> <span class="hl-t">{{</span> <span class="hl-v">ref</span>(<span class="hl-s">&#39;stg_orders&#39;</span>) <span class="hl-t">}}</span>`,
		`<span class="hl-t">{%</span>- <span class="hl-k">if</span> <span class="hl-v">is_incremental</span>() <span class="hl-t">%}</span>`,
		`<span class="hl-k">where</span> note = <span class="hl-s">&#39;</span><span class="hl-t">{{</span> <span class="hl-v">var</span>(<span class="hl-s">&#34;n&#34;</span>) | <span class="hl-f">upper</span> <span class="hl-t">}}</span><span class="hl-s">&#39;</span>`,
		`<span class="hl-t">{%</span>- <span class="hl-k">endif</span> <span class="hl-t">%}</span>`,
	} {
		// A comment ending at a line break leaves an empty span; it shows nothing.
		if l := strings.ReplaceAll(string(got[i]), `<span class="hl-c"></span>`, ""); l != want {
			t.Errorf("line %d:\ngot  %s\nwant %s", i, l, want)
		}
	}
}
