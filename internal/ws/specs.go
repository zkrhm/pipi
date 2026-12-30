package ws

import "github.com/zkrhm/pipi/internal/schema"

func str(name string, req bool) schema.Field {
	return schema.Field{Name: name, Kind: schema.Str, Required: req}
}

func listOf(name string, req bool, elem schema.Field) schema.Field {
	return schema.Field{Name: name, Kind: schema.List, Required: req, Elem: &elem}
}

var workspaceSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("title", false),
	{Name: "sites", Kind: schema.Dict, Required: true, Elem: &schema.Field{Kind: schema.Map, Fields: []schema.Field{
		str("path", true), str("url", false),
	}}},
	{Name: "refs", Kind: schema.Dict, Elem: &schema.Field{Kind: schema.Any}},
	{Name: "embed_source", Kind: schema.Bool},
}}

var siteSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("title", true),
	str("theme", true),
	{Name: "lang", Kind: schema.Str, Enum: []string{"en", "id"}},
	{Name: "palette", Kind: schema.Str, Enum: PaletteNames()},
	listOf("pages", true, str("", false)),
	{Name: "id_prefixes", Kind: schema.Map, Fields: []schema.Field{listOf("card", false, str("", false))}},
	{Name: "rev", Kind: schema.Int},
}}

var themeSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	{Name: "statuses", Kind: schema.Dict, Required: true, Elem: &schema.Field{Kind: schema.Map, Fields: []schema.Field{
		str("symbol", true), str("label", true),
	}}},
	{Name: "systems", Kind: schema.Dict, Required: true, Elem: &schema.Field{Kind: schema.Str}},
	{Name: "types", Kind: schema.Dict, Required: true, Elem: &schema.Field{Kind: schema.Str}},
	listOf("owners", true, str("", false)),
	listOf("machines", false, str("", false)),
	{Name: "fields", Kind: schema.Dict, Required: true, Elem: &schema.Field{Kind: schema.Str}},
	listOf("closed", false, str("", false)),
}}

var pageSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("title", true), str("eyebrow", false), str("sub", false),
}}

// Values of kind/type/status/system/owners are checked against the theme
// separately, so they report unknown_value rather than schema. Which kind may
// have type, parent or relates is also checked there.
var cardSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("id", true),
	str("kind", true),
	str("type", false),
	str("parent", false),
	listOf("relates", false, str("", false)),
	str("system", true),
	str("status", true),
	str("label", false),
	listOf("owners", false, str("", false)),
	str("section", true),
	{Name: "src", Kind: schema.Map, Fields: []schema.Field{
		str("tag", true),
		{Name: "change", Kind: schema.Str, Enum: []string{"new", "updated"}},
		{Name: "date", Kind: schema.Date},
	}},
	listOf("widgets", false, schema.Field{Kind: schema.Int}),
	listOf("depends_on", false, str("", false)),
}}

var tileSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("num", true), str("lab", true), str("sub", false), {Name: "accent", Kind: schema.Bool},
}}

var kpiSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	listOf("tiles", true, tileSpec), str("caption", false),
}}

var optionsSpec = listOf("", false, schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("title", true), str("what", false), str("risk", false), {Name: "rec", Kind: schema.Bool},
}})

var cardsBlockSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	{Name: "kind", Kind: schema.Str, Required: true, Enum: Kinds},
	listOf("type", false, str("", false)),
	listOf("filter", false, schema.Field{Kind: schema.Str, Enum: []string{"owner", "src", "status", "system", "type"}}),
}}

var tableHeadSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("caption", false), {Name: "fold", Kind: schema.Bool}, {Name: "header", Kind: schema.Int},
}}

var diffHeadSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("caption", false), {Name: "start", Kind: schema.Int},
}}

// A row has value or values; barsRules checks which one and how they match series.
var barSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("label", true), {Name: "value", Kind: schema.Num}, listOf("values", false, schema.Field{Kind: schema.Num}),
	str("text", false), {Name: "highlight", Kind: schema.Bool},
}}

var barsSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	listOf("rows", true, barSpec), listOf("series", false, str("", false)),
	{Name: "layout", Kind: schema.Str, Enum: []string{"stacked", "grouped"}},
	str("caption", false), str("unit", false),
}}

var flowStepSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("title", true), str("text", false), str("edge", false), str("status", false), {Name: "unknown", Kind: schema.Bool},
}}

// steps and lanes are checked together in flow: exactly one, not empty.
var flowSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("caption", false),
	listOf("steps", false, flowStepSpec),
	listOf("lanes", false, schema.Field{Kind: schema.Map, Fields: []schema.Field{
		str("name", true), listOf("steps", true, flowStepSpec),
	}}),
}}

var progressSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	{Name: "kind", Kind: schema.Str, Required: true, Enum: Kinds},
	{Name: "by", Kind: schema.Str, Enum: []string{"system", "owner", "type"}},
	listOf("type", false, str("", false)),
	str("prefix", false), str("caption", false),
}}

var tasksSpec = schema.Field{Kind: schema.Map, Fields: []schema.Field{
	{Name: "view", Kind: schema.Str, Required: true, Enum: []string{"dag"}},
	str("section", false), str("system", false), str("focus", false), str("caption", false),
}}

// Each row needs a task and a status; the status and agent values are checked
// against the theme in markdown.go, so they report unknown_value.
var subtasksSpec = listOf("", false, schema.Field{Kind: schema.Map, Fields: []schema.Field{
	str("id", false), str("task", true), str("agent", false), str("status", true), str("result", false), str("detail", false),
}})
