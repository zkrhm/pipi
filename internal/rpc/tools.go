package rpc

import (
	"encoding/json"
	"fmt"

	"github.com/zkrhm/pipi/internal/api"
	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/guide"
)

// tool is one MCP tool: its JSON Schema and the call that runs it.
type tool struct {
	name, desc string
	schema     map[string]any
	call       func(args args) (any, error)
}

// markdown is a tool result that goes back as plain text, not as JSON.
type markdown string

// args is a decoded `arguments` object. Keeping the raw values lets a patch
// tell "field absent" (leave alone) from "field set to empty" (clear it).
type args map[string]json.RawMessage

func (a args) has(key string) bool { _, ok := a[key]; return ok }

func (a args) str(key string) string {
	var s string
	if raw, ok := a[key]; ok {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

func (a args) strs(key string) []string {
	var v []string
	if raw, ok := a[key]; ok {
		_ = json.Unmarshal(raw, &v)
	}
	return v
}

func (a args) bool(key string) bool {
	var b bool
	if raw, ok := a[key]; ok {
		_ = json.Unmarshal(raw, &b)
	}
	return b
}

func (a args) int(key string) int {
	var n int
	if raw, ok := a[key]; ok {
		_ = json.Unmarshal(raw, &n)
	}
	return n
}

// optStr is nil when the key is absent, so a present empty string can mean
// "remove this field".
func (a args) optStr(key string) *string {
	if !a.has(key) {
		return nil
	}
	s := a.str(key)
	return &s
}

func (a args) optStrs(key string) *[]string {
	if !a.has(key) {
		return nil
	}
	v := a.strs(key)
	if v == nil {
		v = []string{}
	}
	return &v
}

// require reports a missing argument the same way for every tool.
func (a args) require(keys ...string) error {
	for _, k := range keys {
		if a.str(k) == "" {
			return fmt.Errorf("%w: %s is required", api.ErrInvalid, k)
		}
	}
	return nil
}

// resultView renders a write result for a model: the one-line diagnostic form
// is easier to act on than the structured record, and a refusal says what to do
// next.
func resultView(r *api.Result, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	v := map[string]any{"ok": r.OK, "file": r.File, "reverted": r.Reverted}
	if r.Revision != "" {
		v["revision"] = r.Revision
	}
	if len(r.Introduced) > 0 {
		v["introduced"] = codedTexts(r.Introduced)
		v["hint"] = "the write was reverted and the file is unchanged; fix these and retry, or pass force true to keep it anyway"
	}
	if n := r.Diagnostics.Errors(); n > 0 {
		v["workspace_errors"] = n
	}
	return v, nil
}

// codedTexts names the rule each diagnostic broke, so a refusal can be
// classified and not just read.
func codedTexts(l diag.List) []string {
	out := make([]string, 0, len(l))
	for _, d := range l {
		out = append(out, d.Code+": "+d.String())
	}
	return out
}

func texts(l diag.List) []string {
	out := make([]string, 0, len(l))
	for _, d := range l {
		out = append(out, d.String())
	}
	return out
}

// ---------- schema helpers ----------

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	} else {
		s["required"] = []string{}
	}
	return s
}

func str(desc string) map[string]any   { return map[string]any{"type": "string", "description": desc} }
func boolp(desc string) map[string]any { return map[string]any{"type": "boolean", "description": desc} }
func intp(desc string) map[string]any  { return map[string]any{"type": "integer", "description": desc} }

func list(desc string) map[string]any {
	return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
}

// common argument descriptions, written once
const (
	descSite      = "Site alias from workspace.yaml. Optional; needed only when two sites use the same card id."
	descRevision  = "Required. The revision you read with pipi_get_card or pipi_get_page; the write fails with a conflict if the file changed since, which is how two editors avoid overwriting each other."
	descPatchRev  = "The revision you read. If the card changed since, the patch fails with a conflict. Omit to patch the card as it is now."
	descCreateRev = "Required only to overwrite: the revision of the existing file, from pipi_get_card. Leave it out to create a new file."
	descForce     = "Keep the write even when it introduces pipi check errors. Default false, which reverts such a write."
)

func (m *MCP) toolTable() []tool {
	a := m.a
	return []tool{
		{
			name: "pipi_workspace",
			desc: "The shape of the workspace: sites, their pages and section ids, and each theme's vocabulary " +
				"(statuses, types, systems, owners, machines: the owner keys that are AI agents, and which statuses " +
				"count as closed). Call this first: a card field must use a value from its theme, or the write is refused.",
			schema: obj(map[string]any{}),
			call: func(args) (any, error) {
				return a.Workspace()
			},
		},
		{
			name:   "pipi_guide",
			desc:   "The card-writing guide as Markdown: what each kind of card (action, issue, task, decision) must contain and what a reader needs to find in it. Read it before writing a card.",
			schema: obj(map[string]any{}),
			call: func(args) (any, error) {
				return markdown(guide.Cards), nil
			},
		},
		{
			name:   "pipi_check",
			desc:   "Run pipi check and return the diagnostics, as the CLI would. Use it to confirm the workspace is clean.",
			schema: obj(map[string]any{"site": str("Limit to one site. Omit to check the whole workspace.")}),
			call: func(ar args) (any, error) {
				diags, summary, err := a.Check(ar.str("site"))
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"ok": diags.Errors() == 0, "errors": diags.Errors(),
					"warnings": len(diags) - diags.Errors(),
					"summary":  summary, "diagnostics": texts(diags),
				}, nil
			},
		},
		{
			name: "pipi_list_cards",
			desc: "List cards with their frontmatter and revision. Filters combine; a list filter matches any of its values.",
			schema: obj(map[string]any{
				"site":       str(descSite),
				"page":       str("Page name, e.g. pbph."),
				"kind":       str("work or decision."),
				"type":       list("Work item types, e.g. action, issue, ticket, task, subtask, bug."),
				"status":     list("Theme status keys."),
				"system":     list("Theme system keys."),
				"owner":      list("Owners; a card matches if it has any of them."),
				"owner_kind": str("human or machine: a card matches if any of its owners is that kind. Machine owners are the theme's machines list (AI agents); use machine to find what an agent holds and human to find what waits on a person."),
				"id_prefix":  str("Only cards whose id starts with this, case-insensitive."),
				"open_only":  boolp("Only open work items: kind work with a status the theme does not count as closed."),
				"limit":      intp("Maximum cards to return. 0 means no limit."),
			}),
			call: func(ar args) (any, error) {
				cards, total, err := a.ListCards(api.Filter{
					Site: ar.str("site"), Page: ar.str("page"), Kind: ar.str("kind"),
					IDPrefix: ar.str("id_prefix"), Type: ar.strs("type"), Status: ar.strs("status"),
					System: ar.strs("system"), Owner: ar.strs("owner"), OwnerKind: ar.str("owner_kind"),
					OpenOnly: ar.bool("open_only"), Limit: ar.int("limit"),
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"total": total, "returned": len(cards), "cards": cards}, nil
			},
		},
		{
			name:   "pipi_get_card",
			desc:   "Read one card: its whole Markdown file, its parsed frontmatter and its revision. Pass the revision back to a write to make the write conditional.",
			schema: obj(map[string]any{"id": str("Card id, case-insensitive, e.g. PBPH-A44."), "site": str(descSite)}, "id"),
			call: func(ar args) (any, error) {
				if err := ar.require("id"); err != nil {
					return nil, err
				}
				return a.GetCard(ar.str("id"), ar.str("site"))
			},
		},
		{
			name: "pipi_patch_card",
			desc: "Change a card without resending its body: set frontmatter fields, replace the title, or append to " +
				"the body. This is the usual edit. A field you omit is left alone; a field set to an empty string " +
				"or empty list is removed, which is how an optional one like parent is cleared. Owners may be human " +
				"or machine keys from the theme.",
			schema: obj(map[string]any{
				"id":           str("Card id, case-insensitive."),
				"site":         str(descSite),
				"status":       str("New status; must be a key of the card's theme."),
				"type":         str("New work item type; must be a key of the theme's types."),
				"kind":         str("work or decision."),
				"system":       str("New system; must be a key of the theme's systems."),
				"section":      str("Section id of the page the card sits in, e.g. s03."),
				"parent":       str("Work item this one belongs to. Empty string removes the field."),
				"owners":       list("Replaces the owners list. Empty list removes the field. Each owner is a key from the theme's owners: a person or team, or a machine (listed in the theme's machines) such as an agent."),
				"relates":      list("For a decision, the work items it concerns. Empty list removes the field."),
				"depends_on":   list("Work items this one waits for. Empty list removes the field."),
				"title":        str("Replaces the card's ### heading."),
				"body_append":  str("Markdown appended after the body. Do not repeat a **field** the card already has: that is a validation error and the write is reverted."),
				"body_replace": str("Markdown that replaces the whole body after the frontmatter."),
				"revision":     str(descPatchRev),
				"force":        boolp(descForce),
			}, "id"),
			call: func(ar args) (any, error) {
				if err := ar.require("id"); err != nil {
					return nil, err
				}
				p := api.Patch{
					Kind: ar.optStr("kind"), Type: ar.optStr("type"), Status: ar.optStr("status"),
					System: ar.optStr("system"), Section: ar.optStr("section"), Parent: ar.optStr("parent"),
					Owners: ar.optStrs("owners"), Relates: ar.optStrs("relates"),
					DependsOn: ar.optStrs("depends_on"), Title: ar.optStr("title"),
					BodyReplace: ar.optStr("body_replace"), BodyAppend: ar.optStr("body_append"),
				}
				return resultView(a.PatchCard(ar.str("id"), ar.str("site"), p, ar.str("revision"), ar.bool("force")))
			},
		},
		{
			name: "pipi_write_card",
			desc: "Replace a card's whole Markdown file, frontmatter included. Read it first and pass the revision back, " +
				"or prefer pipi_patch_card for a field change. The content's id must match the card you name. " +
				"See pipi_guide for what each kind of card must contain.",
			schema: obj(map[string]any{
				"id":       str("Card id of the card to replace."),
				"content":  str("The whole file: --- frontmatter ---, then the ### heading and body."),
				"site":     str(descSite),
				"revision": str(descRevision),
				"force":    boolp(descForce),
			}, "id", "content", "revision"),
			call: func(ar args) (any, error) {
				if err := ar.require("id", "content"); err != nil {
					return nil, err
				}
				return resultView(a.WriteCard(ar.str("id"), ar.str("site"), ar.str("content"), ar.str("revision"), ar.bool("force")))
			},
		},
		{
			name: "pipi_create_card",
			desc: "Add a new card to a page. The file is named after the id in that page's items folder. The content's " +
				"frontmatter needs id, kind, a type for a work item, status and the section id it belongs to. Owners are " +
				"keys from the theme: a person or team, or a machine such as an agent (see pipi_workspace). " +
				"See pipi_guide for what each kind of card must contain.",
			schema: obj(map[string]any{
				"site":      str("Site alias from workspace.yaml."),
				"page":      str("Page name the card belongs to, e.g. pbph."),
				"id":        str("New card id. Letters, digits, dot, dash and underscore only."),
				"content":   str("The whole file: --- frontmatter ---, then the ### heading and body."),
				"overwrite": boolp("Replace the file if one with this id already exists. Default false."),
				"revision":  str(descCreateRev),
				"force":     boolp(descForce),
			}, "site", "page", "id", "content"),
			call: func(ar args) (any, error) {
				if err := ar.require("site", "page", "id", "content"); err != nil {
					return nil, err
				}
				return resultView(a.CreateCard(ar.str("site"), ar.str("page"), ar.str("id"), ar.str("content"), ar.str("revision"), ar.bool("overwrite"), ar.bool("force")))
			},
		},
		{
			name: "pipi_delete_card",
			desc: "Remove a card file. If other cards point at it through parent, relates or depends_on, the delete " +
				"introduces broken_ref errors and is reverted unless force is set.",
			schema: obj(map[string]any{
				"id": str("Card id to delete."), "site": str(descSite),
				"revision": str(descRevision), "force": boolp(descForce),
			}, "id", "revision"),
			call: func(ar args) (any, error) {
				if err := ar.require("id"); err != nil {
					return nil, err
				}
				return resultView(a.DeleteCard(ar.str("id"), ar.str("site"), ar.str("revision"), ar.bool("force")))
			},
		},
		{
			name:   "pipi_get_page",
			desc:   "Read a page file: its Markdown, its title and its section ids, plus the revision for a conditional write.",
			schema: obj(map[string]any{"site": str("Site alias."), "page": str("Page name; defaults to index.")}, "site"),
			call: func(ar args) (any, error) {
				if err := ar.require("site"); err != nil {
					return nil, err
				}
				return a.GetPage(ar.str("site"), ar.str("page"))
			},
		},
		{
			name: "pipi_write_page",
			desc: "Replace a page's Markdown file. Removing a section that cards still name is a validation error, so " +
				"such a write is reverted.",
			schema: obj(map[string]any{
				"site": str("Site alias."), "page": str("Page name."),
				"content":  str("The whole page file."),
				"revision": str(descRevision), "force": boolp(descForce),
			}, "site", "page", "content", "revision"),
			call: func(ar args) (any, error) {
				if err := ar.require("site", "page", "content"); err != nil {
					return nil, err
				}
				return resultView(a.WritePage(ar.str("site"), ar.str("page"), ar.str("content"), ar.str("revision"), ar.bool("force")))
			},
		},
		{
			name: "pipi_list_feedback",
			desc: "Feedback the user left on cards, from the ## Feedback section of each card, newest first. Open lines " +
				"by default; all true includes the resolved ones. Each line gives the card id, its site, its time " +
				"stamp (at) and the line text, which pipi_resolve_feedback takes back. To find new feedback, pass the " +
				"newest at you have already seen as since instead of scanning cards; since includes that minute, so " +
				"lines with that exact stamp come back again, and skip the ones you already handled. Check this when " +
				"asked to act on feedback.",
			schema: obj(map[string]any{
				"site": str("Site alias. Omit to list every site."),
				"all":  boolp("Include resolved lines too. Default false: open lines only."),
				"since": str("Only lines stamped at or after this time: \"YYYY-MM-DD\" (from midnight) or " +
					"\"YYYY-MM-DD HH:MM\". Stamps use the server's clock, so pass the newest at you have seen, not your own time. " +
					"Omit for all."),
				"limit": intp("Return only the newest this many lines. Omit or 0 for all."),
			}),
			call: func(ar args) (any, error) {
				items, err := a.ListFeedback(api.FeedbackQuery{Site: ar.str("site"), All: ar.bool("all"),
					Since: ar.str("since"), Limit: ar.int("limit")})
				if err != nil {
					return nil, err
				}
				return map[string]any{"count": len(items), "feedback": items}, nil
			},
		},
		{
			name: "pipi_resolve_feedback",
			desc: "Tick one open feedback line once it is addressed. Lines are never deleted: the line stays on the " +
				"card as - [x]. Give the line text exactly as pipi_list_feedback returned it, and the card's revision.",
			schema: obj(map[string]any{
				"id":       str("Card id, case-insensitive."),
				"site":     str(descSite),
				"line":     str("The line text after the checkbox, exactly as pipi_list_feedback returned it."),
				"revision": str(descRevision),
			}, "id", "line", "revision"),
			call: func(ar args) (any, error) {
				if err := ar.require("id", "line", "revision"); err != nil {
					return nil, err
				}
				return resultView(a.ResolveFeedback(ar.str("id"), ar.str("site"), ar.str("line"), ar.str("revision")))
			},
		},
	}
}
