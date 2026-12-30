# pipi

Agents keep polished HTML pages up to date by editing Markdown records; pipi validates them and renders the HTML.
One static Go binary (no cgo).

## Status: thin vertical slice

- Layout: `<root>/<workspace>/workspace.yaml` (optional `title:`) lists that workspace's projects; `<root>/<workspace>/<project>/` holds `site.yaml`, pages and items; `<root>/themes/` is shared, and a workspace's own `themes/` is looked up first
- Palette: `palette: <name>` in `site.yaml` picks one of 20 named palettes (`amber`, `coral`, `indigo`, …; `pipi check` lists them) for the whole page: a stripe across the top of the page, the eyebrow, section numbers and links in the accent, and the page background, side nav, rules and hover tinted with its hue (cards stay neutral; status colours do not change); unset keeps the built-in blue
- Loads `workspace.yaml` → projects → `site.yaml` → pages → `themes/<theme>.yaml`
- Parses cards: frontmatter, `### title`, `**problem**` / `**impact**` / `**ask**` fields, ```` ```kpi ````, ```` ```options ````, ```` ```details ````, ```` ```table ```` (CSV, optional `caption`/`fold`/`header` before `---`), ```` ```bars ```` (one `value` per row; with `series: [...]` each row has `values: [...]`, drawn `layout: stacked` (default) or `grouped`); pages: sections `## Title {#id}` (`{#id .sub}` nests under the section above), `> [!notice]` callouts, ```` ```cards ````, ```` ```tasks ```` (`view: dag` from `depends_on`)
- Work model: a card is `kind: work` or `kind: decision`. A work item needs `type:` from the theme's `types` (Indonesian theme: action, issue, ticket, task, subtask, bug), shown as a chip on its card; optional `parent: ID` nests it under another work item, whose card lists its children; a decision has optional `relates: [ID…]` naming the work items it concerns, shown as chips on the decision and on each of those work items. Those chips, like `[[ID]]`, show live status and link only for cards on the same page; a card on another page appears as a plain ID. ```` ```cards ```` takes `kind: work` or `kind: decision` and an optional `type: [..]`; ```` ```progress ```` takes `by: system`, `owner` or `type`, and an optional `type: [..]` that narrows the counted work items
- ```` ```cards ```` with `filter: [type, owner, src, status, system]` gets a floating Filter button (bottom right, JS only) for the block in view; it opens a panel with that block's counted filter values (`src` groups by date and new/updated; `system` is toggle buttons where any pressed value matches, the others are selects) and a badge of active values; closed cards render dimmed; the panel's `Download .md` saves the block's cards that pass the filter as Markdown (IDs and metadata from the rendered card, body converted back from HTML) as `{system}-{owner}-export-YYYYMMDD.md`, `all` for an unset dimension; the panel's `Find ID` box takes a card ID (a leading `#` and case optional), clears that block's filter if it hides the card, scrolls to the card on the same page, and says `Not found` otherwise
- ```` ```details <lang> ```` is highlighted at render time (chroma); `dbt`, and `sql` that holds `{{ }}`, `{% %}` or `{# #}`, highlight those tags as Jinja and the rest as SQL (also in ```` ```diff ````); `text` made of `Key: value` lines renders as a list, with card IDs as chips
- ```` ```diff <lang> ```` shows a before and an after text side by side, like an editor's diff view: an optional YAML header (`caption`, `start` = line number of the first line, default 1), then the old text under a `--- <label>` line and the new text under a `+++ <label>` line (nothing between the two markers = a new file). pipi computes the line diff at render time: old text on the left, new on the right, unchanged lines level with each other, removed lines red and added lines green with a hatched gap opposite, and within a changed pair the differing words marked (identifiers split at `_`). It also shows a `+N −M` count and the same syntax highlighting as `details`. Long lines wrap, long unchanged runs fold, keeping 3 lines of context next to each change (click the fold to expand it), and on a phone the box scrolls sideways
- Table cells starting `*✓*`, `*!*`, … render as a status chip coloured by the theme status with that symbol
- `view: dag` draws the work items of its section with their `depends_on`; items outside the section are dashed; every type but `task` is a pill, action and issue get a glyph; nodes show the card ID, owner and status, a legend below lists full titles, and with several systems each gets a labelled band (border colour by system; IDs over 16 characters show a number)
- ```` ```flow ```` on cards and pages: steps joined by arrows, either `steps:` (one chain) or `lanes:` (rows of `name` + `steps`); a step has `title`, optional `text`, `edge` (label on the arrow into it), `status` (theme key), `unknown: true`; wraps on wide screens, stacks on phones
- ```` ```subtasks ```` on cards and pages: a list of sub-tasks (`task` and `status` required, then `id`, `agent` (an owner key), `result` and `detail`); each row shows its status chip, id, task and agent chip, the result under it, and the detail folded; a header counts the rows whose status the theme closes; `status` and `agent` are checked against the theme
- ```` ```d2 <caption> ```` on cards and pages: a diagram written in [d2](https://d2lang.com) (boxes, arrows that branch and join, containers, shapes such as `cylinder`, `queue`, `diamond`, `document`, `style` overrides); the rest of the fence line is the caption. pipi lays it out with dagre at render time and inlines two SVGs, light and dark, so the page theme toggle applies; no external tool or CDN. Diagrams keep their natural size and only shrink to fit the column, so prefer `direction: down` for long chains. `pipi check` compiles the source and reports d2 syntax errors as `schema` on the offending line
- Nav badges: open work items per section, rolled up into the parent; decisions are not counted; a theme's `closed: [ok, na]` says which statuses are done
- `pipi check [project] [--json]`: `schema`, `unknown_value`, `duplicate_id`, `unknown_block`, `section_missing`, `missing_file`, `broken_ref` and `dep_cycle` (for `depends_on` and `parent`), and `metrics` (a `metrics.jsonl` or `metrics.open.json` that does not parse); `parent` and `relates` targets must be work items
- Card anchors: `w-<id>` for work items, `d-<id>` for decisions
- `pipi render <project> [-o dir] [--json]`: writes one self-contained HTML file per page (default `<project>/out/`); no serve-only links
- `pipi serve [root] [--port 8080] [--host 127.0.0.1] [--public-host <name>]...`: local preview, renders on request from source,
  shows validation problems as a banner instead of refusing, reloads open tabs when files change;
  `/` lists the workspaces with their project count, open work items and problem count;
  `/<ws>/` is a workspace overview: totals, a card per project with open work items and problem count,
  its pages as tiles with open-item badges, and `pipi check` problems grouped per project;
  every page starts with a `root › workspace › project` breadcrumb
- `pipi rpc [workspace] [--port 8090] [--host <tailnet addr>] [--insecure-bind-any]`: the write API, so
  another machine can update the records. Reachable only from loopback and Tailscale addresses, and it
  binds this machine's Tailscale address by default. Serves the same operations twice: Connect/gRPC at
  `/pipi.v1.PipiService/` and MCP at `/mcp`. Every write is atomic and validated — a write that would
  introduce a `pipi check` error is reverted and answered `ok: false` with the diagnostics that caused it
- Card feedback: on `pipi serve`, each work item card has a Feedback control that posts to `POST /_pipi/feedback` (JSON `{workspace, site, id, text}`; the page sends the workspace and project from its own path). The request's Host must be a loopback name or one given with `--public-host` (repeatable; use the name your proxy forwards, e.g. `--public-host pipi.example`), and any Origin must match it; otherwise 403. The control is a small WYSIWYG editor (bold, italic, code, links, bulleted and numbered lists; Ctrl+B/I/E/K, toolbar, and Markdown typed by hand such as `**x**` or `- `), and `text` is the comment as Markdown; code blocks are refused. It adds a `- [ ] <time> · <text>` item under `## Feedback` at the end of the card, and a comment of several lines keeps its further lines indented under that item, so it stays one item; the page renders it as Markdown without raw HTML. `pipi render` output has no control. Agents list open items with `pipi_list_feedback` and tick one with `pipi_resolve_feedback`; items are never deleted
- Feedback list: `GET /_pipi/feedback` on `pipi serve` returns `{count, feedback}` newest first across every served workspace, with `workspace`, `site`, `since` (`YYYY-MM-DD` or `YYYY-MM-DD HH:MM`), `all=1` and `limit` as query parameters; each item has its stamp `at` and the card's page `url`. `pipi_list_feedback` takes `since` and `limit` too, so an agent asks for the new lines instead of scanning cards
- Pictures: `![alt](img/<name>)` in a card or page body draws `<project>/items/img/<name>` (png, jpg, webp, gif, svg); `pipi serve` serves it, `pipi render` copies it to `out/img/`, and `pipi check` reports a missing one as `missing_file`
- Card-writing guide (`internal/guide/cards.md`, embedded in the binary as the only copy): `pipi guide` prints it; the MCP tool `pipi_guide`, `GET /guide` and Connect `GetGuide` on `pipi rpc`, and `GET /_pipi/guide` on `pipi serve` serve the same text
- `pipi rpc` writes need a revision for every overwrite or delete, and refuse to clobber edits made outside the process
- Machine owners: a theme's optional `machines: [agent, …]` lists the owner keys that are machines (AI agents); every other owner key is human, and a theme without `machines:` has only human owners. A machine owner's chip gets a gear and a dashed border, with the title and aria text "mesin" (id) or "machine" (en). `pipi_workspace` returns `machines`, `pipi_list_cards` / `ListCards` take `owner_kind` (`human` or `machine`: a card matches if any owner has that kind), and each card's meta carries `machine_owners`. `pipi check` rejects a `machines` entry that is not an owner key, and a duplicate
- Work log: `pipi serve --transcripts <dir>[,<dir>]` (each a Claude Code `projects` folder) lets `POST /_pipi/work` start and stop a span on a card for a session; `stop` reads the session's transcript (and its subagents') and appends the card's active time to `<project>/metrics.jsonl`, with open spans in `metrics.open.json`; `GET /_pipi/metrics?workspace=&site=&id=` gives a card's time (`active_ms`, `spans`, `open`); a card with logged work shows its active time, as `⏱ 1h40m active`; `pipi render` does not show the work
- `[[ID]]` renders as a chip with the card's live status, `[[ID|text]]` as a link; only cards on the same page resolve so far

Exit codes: 0 ok, 1 validation errors, 2 usage.

`check` and `render` use the nearest `workspace.yaml` at or above the current directory. Outside one, `check`
covers every workspace under `~/.pipi`, and `render` takes `<workspace>/<project>`.
`pipi serve [root]` serves a folder of workspace folders (default `~/.pipi`); given a folder that holds
`workspace.yaml`, it serves that one workspace, with its parent as the root for shared themes.

## Try it

    go build -o pipi ./cmd/pipi
    cd testdata/dirjen-slice && ../../pipi check && ../../pipi render dirjen

## Install

    go build -o ~/.local/bin/pipi ./cmd/pipi

Puts `pipi` on the PATH (any directory on it works); rebuild after pulling.

To keep `pipi serve` running for `~/.pipi` on port 8099 as a systemd user service:

    cp contrib/pipi.service ~/.config/systemd/user/
    systemctl --user daemon-reload && systemctl --user enable --now pipi

After rebuilding the binary, `systemctl --user restart pipi`; logs with `journalctl --user -u pipi`.

## Updating records from another machine

`pipi serve` stays read-only. Writes live in `pipi rpc`, on its own port and its own systemd unit, so the
preview and the write API can be exposed differently. There is no token: the tailnet is the boundary, and
the service refuses to bind or answer anything that is not loopback or a Tailscale address. Binding
`0.0.0.0` takes an explicit `--insecure-bind-any`, which also turns the peer check off.

On the host that holds the workspace:

    cp contrib/pipi-rpc.service ~/.config/systemd/user/
    systemctl --user daemon-reload && systemctl --user enable --now pipi-rpc

One operation layer (`internal/api`) sits behind both transports, so the rules hold whichever one a caller
picks. Reads: `Check`, `GetWorkspace`, `ListCards`, `GetCard`, `GetPage`. Writes: `WriteCard`, `PatchCard`,
`CreateCard`, `DeleteCard`, `WritePage`.

### From an agent (MCP)

Point an MCP client at `http://<host>:8090/mcp` — thirteen tools, `pipi_guide`, `pipi_check`, `pipi_workspace`,
`pipi_list_cards`, `pipi_get_card`, `pipi_patch_card`, `pipi_write_card`, `pipi_create_card`,
`pipi_delete_card`, `pipi_get_page`, `pipi_write_page`, `pipi_list_feedback`, `pipi_resolve_feedback`. For Claude Code:

    claude mcp add --transport http pipi http://<host>:8090/mcp

`pipi_workspace` is the one to call first: it returns the sites, their pages and section ids, and each
theme's vocabulary, which is what a card field has to draw from. Its `machines` are the owner keys that are
AI agents. `pipi_list_cards` takes `owner_kind` (`human` or `machine`) to find the cards that wait on a person
or the ones an agent holds; every card meta carries `machine_owners`. Connect has the same as
`ListCardsRequest.owner_kind`, `Theme.machines` and `CardMeta.machine_owners`.

### From a script (Connect, gRPC or curl)

The service is protobuf, so a gRPC client gets binary framing over h2c — no TLS, since WireGuard already
encrypts the tailnet. The Connect protocol also accepts plain JSON over POST, which keeps `curl` useful:

    curl -X POST http://<host>:8090/pipi.v1.PipiService/PatchCard \
      -H 'Content-Type: application/json' \
      -d '{"id":"PBPH-A43","set":{"status":"prog","owners":{"values":["BI"]}}}'

    {"ok":true,"file":"dirjen/pbph/items/PBPH-A43.md","revision":"b9d3e56b3fc48754"}

`PatchCard` is the usual edit: it sets frontmatter fields without resending the body, keeping field order
and the `[a, b]` flow style the records use. An omitted field is left alone; a field set to an empty string
or empty list is removed, which is how an optional one like `parent` is cleared. `body` appends to or
replaces the Markdown, and `set.title` rewrites the `###` heading.

Reads return a `revision`, a short content hash. `WriteCard`, `DeleteCard`, `WritePage` and `CreateCard` with
`overwrite` must pass back the revision they read (`InvalidArgument` without it), and the write fails with
`FailedPrecondition` unless the file still matches, so two editors cannot silently overwrite each other.
`PatchCard` checks the card it read itself, so its revision is optional; creating a new file needs none.
A write also re-reads the file just before it lands, so an edit made outside pipi (an editor, git) is
never overwritten: the write is refused with a conflict instead.

A refused write is an answer, not an error: `ok: false`, `reverted: true`, and `introduced` listing the
`pipi check` errors the write would have added. The file is left as it was. `force: true` keeps such a
write anyway — `pipi serve` shows the problems as a banner rather than refusing to render.

### The proto contract

`proto/pipi/v1/pipi.proto` is the service definition; the generated Go in `internal/gen` is committed, so
a plain `go build` never needs protoc. After editing the proto:

    buf lint && buf generate

## Tests

    go test ./...            # golden HTML, broken fixtures, render-twice determinism,
                             # the write API, and both transports over it
    go test ./cmd/pipi -update   # rewrite goldens, then review the diff

Broken fixtures live in `testdata/broken/<code>[--case]/files/` and are laid over a copy of
`testdata/dirjen-slice`. `check` must report only `<code>` diagnostics, matching `want.json`.
