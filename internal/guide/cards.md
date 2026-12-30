# Writing pipi work items

A card is one Markdown file in a page's `items/` folder: YAML frontmatter, a `### title`, then a body.
pipi validates the format. This guide covers what it can't check: what each kind of card is for and what
a reader needs to find in it.

The reader is someone who did not see the work: a manager scanning the page, the owner of a source system,
the next agent. Every card has to answer **what is wrong or wanted, why it matters, and who does what next**
without the reader opening anything else.

## Before you write

1. **Learn the vocabulary.** Through MCP call `pipi_workspace`; on disk read `themes/<theme>.yaml`. `type`,
   `status`, `system` and `owners` must be keys from the project's theme, and `section` must be a section id
   on the page. Anything else is refused.
2. **Look for an existing card first.** `pipi_list_cards` (filter by system, type, status) or grep the
   `items/` folder. Update the card that already tracks the thing instead of opening a second one.
3. **Copy the id pattern of the page.** Ids are `<PREFIX>-<letter><n>`: `A` action, `I` issue, `T` task,
   `D` decision, for example `PUHH-A5`, `PBPH-I71`, `DIRJEN-T25`, `PUHH-D8`. Take the next free number for
   that prefix and letter.
4. **Write in the project's language** (`lang` in `site.yaml`: `id` = Indonesian, `en` = English). Field
   markers and frontmatter keys stay in English (`**problem**`, `status:`); the theme renders their labels.
5. **Validate.** Writes through `pipi rpc` / MCP are checked and refused with diagnostics. If you edit files
   directly, run `pipi check` in the workspace before you finish.

## Frontmatter

~~~~yaml
id: PUHH-A5                 # required, unique in the workspace, same as the file name
kind: work                  # required: work | decision
type: action                # required for work: a key from the theme's types
system: puhh                # required: theme system key; na = cross-cutting
status: warn                # required: theme status key (see Statuses)
label: "Waiting for sysfo since 2026-10-21"   # optional one-line state shown on the card
owners: ["sysfo"]           # who must move next; theme owner keys, people or machines
section: s03                # required: section id on the page
depends_on: ["PUHH-T15"]    # optional: work items that must finish first (drawn in view: dag)
parent: PUHH-T14            # optional: nests this work item under another
relates: ["PUHH-I5"]        # decisions only: the work items this decision settles
src: {tag: rev0, change: updated, date: 2026-11-03}   # optional: where the latest content came from
widgets: [638]              # optional: dashboard widget ids this card concerns
~~~~

### Statuses

Keys come from the theme. The usual set:

- `todo`: nobody has started.
- `prog`: someone is working on it now.
- `wait`: blocked on someone outside the team. Say who in `label` or the body.
- `warn`: open problem that needs attention or an answer.
- `info`: done by us, under review or waiting for confirmation.
- `ok`: done. Add how it was closed (see Updating a card).
- `na`: no longer applies. Say why.

`closed` in the theme lists the statuses that count as done (usually `ok`, `na`). Everything else counts as
open in the nav badges.

## Which kind and type

Ask in this order:

1. **Has a choice already been made, and do people need to know why?** That's a `decision`.
2. **Is it a fault or a finding: something is wrong, missing or surprising in data, code or a system?**
   That's an `issue`, even when you don't yet know who fixes it.
3. **Do we need something from someone outside the team: an answer, an access, a change on their side?**
   That's an `action`. The defining part is the `ask` addressed to that owner.
4. **Is it a unit of our own work with a scope and a done condition?** That's a `task`. Use `parent` for
   subtasks and `depends_on` for order.

Themes may add other types (`bug`, `regression`, `limitation`, `gap`, `question`, `widget`, `pipeline` …).
Use the shape of the closest one below: faults and gaps like an issue, questions to others like an action,
units of work like a task. Look at an existing card of that type first.

An issue often produces actions and tasks. Keep them as separate cards and link them with `[[ID]]`, so each
one can close on its own.

## The title

The `### title` is one full sentence that states the finding, the request or the decision. A reader who
sees only titles should know what is going on.

- Weak: `PHAT production`. Strong: `The SIPUHH owner needs to explain why private-forest (PHAT) production
  dropped sharply from December 2025.`
- Weak: `sk_wilayah_kph rows`. Strong: `Two invalid rows in sk_wilayah_kph are kept as they are, but
  the current join still drops both.`
- Weak: `Realtime decision`. Strong: `SIPUHH F1 and F2 load daily on purpose, with no realtime path.`

## Action: we need something from someone else

**Must contain**

- `**problem**`: the observation, with numbers and dates. What we can see from our side.
- `**impact**`: what goes wrong or stays unknown until they answer, and why we can't settle it ourselves.
- `**ask**`: starts with the owner, then one concrete thing to do or answer. It goes last in the body
  (see Questions for a person).
- Evidence the owner can check: a chart, table or query of what we saw.
- When it is done (`Done when:`), what it blocks, and links to the related issue or task.

**Example**

~~~~markdown
---
id: PUHH-A5
kind: work
type: action
system: puhh
status: warn
owners: ["sysfo"]
section: s03
widgets: [638]
---

### The SIPUHH owner needs to explain why private-forest (PHAT) production dropped sharply from December 2025.

**problem** PHAT production was steady through 2025 (18,402.50 m³ per month on average, Jan–Nov), then fell
from December 2025: no reports at all for Jan–May 2026.

**impact** The drop starts before the July 2026 source cut-off, so the cut-off does not explain it. No
reports does not prove zero production. Only the system owner can tell a real drop from a reporting change.
Until then widget 638 must not show the 2026 PHAT trend as fact.

```bars
unit: m³
caption: PHAT production per month (jenis_izin_kode 3). First bar is the Jan–Nov 2025 average.
rows:
  - {label: "Jan–Nov 2025 (average)", value: 18402.50}
  - {label: "Dec 2025", value: 212.40, highlight: true}
  - {label: "Jan–May 2026", value: 0, text: "0 m³ each month", highlight: true}
```

```options
- title: "Real drop"
  what: "The PHAT trend can be shown."
- title: "Reports stopped"
  what: "The PHAT trend is misleading and must be hidden."
```

```details text
Owner: SIPUHH system owner
Why an agent can't do it: needs an answer from the source side; our database access is read-only.
Blocks: interpreting widget 638 for 2026.
Done when: the answer is recorded on PUHH-I5.
Related: PUHH-T15 PUHH-I5
Raised: 2026-10-21
```

**ask** System owner: explain why PHAT reports stopped, and whether reporting moved elsewhere.
~~~~

**Avoid:** an ask with no owner ("needs checking"), several unrelated asks in one card, or asking for
something an agent could find out with a query.

## Issue: something is wrong, missing or surprising

**Must contain**

- `**problem**`: what is wrong, where (database, table, file:line, widget), and since when.
- `**impact**`: who or what is affected, with numbers. What a user sees, or what silently goes wrong.
- `**ask**`: the fix, or the decision needed, and who does it.
- **Evidence that someone else can re-run:** the query with the database and the date it ran, its result,
  or the source line. Mark read-only queries as such.
- A dated note whenever the situation changes ("Decided 2026-11-02 …", "Re-measured 2026-11-03 …").

**Example**

~~~~markdown
---
id: PBPH-I71
kind: work
type: issue
system: pbph
status: todo
label: "Decided 2026-11-02 · pipeline change not done yet"
owners: ["agent"]
section: s03
---

### Two invalid rows in sk_wilayah_kph are kept as they are, but the current join still drops both.

**problem** Two rows in `perizinan.public.sk_wilayah_kph` are invalid. Both were still in the source
on 2026-11-02.

```table
id,id_sk_wilayah,kode_kph,Problem
17,23,#REF!,Code and name are spreadsheet errors
88,95,0103KPHP,No matching sk_wilayah.id = 95
```

**User decision 2026-11-02.** Don't delete them; load both as they are, `#REF!` and orphan included. This
replaces the earlier clean-up proposal.

**impact** Both rows are still dropped by the join, so no number changes until the decision is applied.

**ask** Our team: change the join so both rows come through. Row 88 has no parent, so decide where it
appears.

```details sql
-- perizinan, read-only, 2026-11-03: returns 2 rows, id 17 and 88
select x.id, x.id_sk_wilayah, x.kode_kph
from public.sk_wilayah_kph x
left join public.sk_wilayah s on s.id = x.id_sk_wilayah
where x.kode_kph like '%#REF%' or s.id is null;
```
~~~~

**A strong issue also shows the mechanism.** MED-I02 (medallion) is the reference: it quotes the library
source that causes the fault, walks one real case through it, and compares the possible fixes in a table.
Do that whenever the cause is not obvious from the symptom.

**Avoid:** "data looks wrong" without the query, numbers without a date, an impact of "may cause issues".

## Task: a unit of our own work

**Must contain**

- Who does it (`owners`), and what it waits on (`depends_on`, `[[ID]]` links).
- **Scope:** exactly what changes, and what is out of scope.
- **Acceptance:** an observable check. A query, a test or a page that shows it is done, not "works".
- Where the work lives: branch, MR, files.
- Constraints the worker must respect (whose system it is, what not to touch).

Use a bullet list. A task is read as a checklist, not as prose.

**When a task is split among agents**, record the split in one ```` ```subtasks ```` block. Do not paste a
breakdown as prose or as a long `details text` block.

- `task` (one line) and `status` (a theme status key) for each sub-task. `agent` is the owner key of the agent that
  does it.
- `result`: one line, filled in once the sub-task is checked (for example `Passed 2026-12-06 · 9c8b7a6`).
- Steps, files, branch and the validation command go in `detail`. It is folded, so the reader sees the rows first.
- When a sub-task is checked, update its `status` and `result`. Don't append a paragraph for the result.

**Example**

~~~~markdown
---
id: DIRJEN-T25
kind: work
type: task
system: na
status: wait
label: "Blocked on BI"
owners: ["BI"]
section: sdash-lintas
depends_on: ["DIRJEN-T23"]
---

### BI deletes the tables and virtual datasets it created

> [!notice] BI answer 2026-11-03 (items C8, C11).
> Order: (1) bundle imported and dev verified, (2) 7 days with no reads, (3) BI deletes the datasets and
> charts, (4) only then the tables.

- **Assignee:** BI
- **Depends on:** [[DIRJEN-T23]]
- **Branch:** feature/retire-legacy
- **Scope:** delete `bi_legacy.dim_*`, `bi_legacy.dict_*` and the `vw_*` datasets, only after
  [[DIRJEN-T23]] passes. Not `obt_kinerja` or `obt_sk_kph`: still in use.
- **Acceptance:** re-running [[DIRJEN-T23]] finds no reference to any of them.
- **Note:** that database belongs to BI; we don't touch it.
~~~~

**Example: a task split among agents**

~~~~markdown
---
id: DIRJEN-T26
kind: work
type: task
system: na
status: prog
owners: ["agent"]
section: sdash-lintas
depends_on: ["DIRJEN-T23"]
---

### Retire the legacy BI datasets after DIRJEN-T23 passes.

```subtasks
- id: DIRJEN-T26-1
  task: "Verify the retire bundle in dev"
  agent: agent
  status: ok
  result: "Passed 2026-12-06 · 9c8b7a6"
  detail: |
    Branch feature/retire-legacy, worktree ../dirjen-retire.
    Validate: re-run DIRJEN-T23 in dev and expect no reference to the legacy datasets.
- id: DIRJEN-T26-2
  task: "Delete the datasets after 7 days with no reads"
  agent: agent
  status: wait
  result: "Waiting for the BI answer"
```
~~~~

**Avoid:** a task with no acceptance check, a task that is really a question to someone else (make it an
action), or one card covering several branches (split it and use `parent`).

## Decision: a settled choice and why

**Must contain**

- A title that states the decision itself, not the topic.
- `status: ok` once decided, and `label` with the date ("Decided 2026-10-22 · …").
- The reasons, numbered, each one checkable.
- The alternatives that were rejected (`options` block), so nobody proposes them again without new facts.
- `relates:` the work items this decision settles, and what would reopen it.
- Warnings about what must not be done because of it (`> [!warn]`).

**Example**

~~~~markdown
---
id: PUHH-D8
kind: decision
system: puhh
status: ok
label: "Decided 2026-10-22 · exception to the Lambda rule"
relates: ["PUHH-T12"]
section: s06
---

### SIPUHH F1 and F2 load daily on purpose, with no realtime path.

1. Nothing reads them in realtime: the dashboard tables are rebuilt every night from the source tables.
2. Realtime report numbers would be wrong: RPT_DAILY_* is rebuilt per day (delete the day, reload it) with no
   key, so a recomputed day would be counted twice.
3. An outbox would add trigger load and risk on the source team's live database without changing any dashboard
   number.

```options
- title: "Rejected alternative"
  what: "Install the outbox contract to satisfy the Lambda rule formally."
```

**Reopen when:** widget 640 needs realtime data. That is a new design with a new ticket.

> [!warn] The Outbox Configurator step stays installed but disabled. Do NOT run it.
~~~~

**Avoid:** recording a decision nobody made (ask first), or a decision with no reasons.

## Evidence blocks

Pick the block that matches the evidence. Inline code and `[[ID]]` work anywhere in the body.

- ```` ```details sql ```` / `python` / `dbt` …: a query or source excerpt. First line is a comment saying
  where it ran, read-only or not, the date, and what it returned.
- ```` ```details text ````: `Key: value` lines for metadata (Owner, Raised, Done when, Related, Blocks).
  Card ids in it become chips.
- ```` ```table ````: CSV rows; optional `caption:` above a `---` line.
- ```` ```bars ````: a trend or comparison; `highlight: true` on the bars that matter.
- ```` ```kpi ````: two to four headline numbers; `accent: true` on the one to look at.
- ```` ```options ````: choices with `title`, `what`, optional `risk`, `rec: true` on the recommended one.
- ```` ```subtasks ````: a task split among agents, one row each: `task` and `status` (required), `id`, `agent` (an
  owner key), `result` (one line, shown under the row) and `detail` (multi-line, folded). See Task.
- ```` ```diff <lang> ````: before and after of a file (`--- old`, `+++ new`).
- ```` ```flow ```` / ```` ```d2 ````: a pipeline or a mechanism, when the order of steps is the point.
- `> [!notice]`, `> [!warn]`: an answer or a rule the reader must not miss.

Numbers carry units and dates. Say what a number is ("18,402.50 m³ per month, Jan–Nov 2025 average"), not
just the number.

## Pictures

A card can show a picture, such as a UI mockup. Put the file in `<project>/items/img/` and link it with
standard Markdown, in the card body:

    ![Mockup halaman login](img/sn-a14-login.png)

- Name the file `<card id lowercase>-<name>.png`: for card SN-A14, `sn-a14-login.png`.
- Use png, jpg, webp, gif or svg. A link to a file that is not in `items/img/` fails `pipi check`.
- Write the link as `img/<name>`. Every page of the project resolves it, so a card on any page shows its picture.
- Two or more pictures in a row show side by side, in one strip that scrolls sideways. Put each picture in its own paragraph; the one text paragraph right after a picture becomes its caption.

## Owners: people and machines

An owner is a person or team, or a machine: an AI agent that does work for the team. Call `pipi_workspace`
and read the theme's `machines`; every owner key listed there is a machine, and every other owner is human.

- Assign a **machine** owner when an agent will make the next move: it drafts, checks a query or updates a
  page. Assign a **human** owner when a person must act or answer. An `action`'s `ask` is normally to a human,
  so its owner is the person or team who must do or decide the thing.
- Use `owner_kind` on `pipi_list_cards` to find what waits on people (`human`) or what an agent holds
  (`machine`). A card matches if any of its owners has that kind. `machine_owners` on each card lists its
  machine owners, so a card whose owners are all machines is with an agent, not a person.
- An agent working for a team takes a card under its own machine owner key, not the team's key, so the card
  shows which agent holds it. Do not put a person's name in `owners`; use the theme's key.

## Updating a card

- Don't rewrite history. Add a dated paragraph ("**Re-measured 2026-11-03.** …", "**BI answer
  2026-11-03.** …") and update `label` and `status` to match.
- Change `owners` when the next move passes to someone else.
- Closing: set `status: ok` (or `na`) and add one line saying what closed it: the MR, the answer, the
  decision card. A reader must be able to tell *why* it is closed.
- Change cards only through the MCP tools, never by editing the Markdown files: other agents write to the
  same workspace at the same time, and a hand edit bypasses every check.
- Prefer `pipi_patch_card` for status, label or owner changes. For `pipi_write_card`, `pipi_delete_card`
  and `pipi_create_card` with `overwrite`, always pass back the `revision` you read with `pipi_get_card`.
  A conflict means someone else changed the card first: read it again, merge your change and retry.

## Questions for a person

When a card asks a person something (an action, or a task that waits on an answer), put those questions
last in the body. The reader then sees the question and the reply form, which pipi adds under `## Feedback`
at the end of the card, next to each other.

- Above the questions go the material for agents: plans, facts, logs, long analysis.
- Long parts go in folded blocks: ```` ```details ```` for queries and text, and the `detail` of a subtask.
- Keep the visible text for the person short: the question, the choice they need to make, and a link to the
  evidence.

## Feedback from the user

The user leaves feedback on work item cards on the page `pipi serve` shows. It is stored on the card, under
`## Feedback` at the end of the body, one checklist item per comment: `- [ ] 2026-12-05 14:02 · text`. The text is
Markdown; a comment of several lines has its further lines indented two spaces under the item, and the listed text
keeps those line breaks.

- To find feedback, call `pipi_list_feedback` (on `pipi serve`, `GET /_pipi/feedback`). Never scan the card
  files for `## Feedback`. Lines come back newest first, each with the card `id`, `site`, `at` (the time stamp)
  and `line`. To get only new lines, pass `since` as the newest `at` you have already seen (`YYYY-MM-DD HH:MM`).
  Do not use your own clock: stamps are the server's local time. `since` includes that minute, so lines with
  that exact stamp come back again; skip the ones you already handled. `limit` gives the newest few, and `all`
  adds the resolved lines. `pipi_list_feedback` covers the one workspace its server serves.
- `GET /_pipi/feedback` takes the same `since`, `limit` and `all=1`, plus `workspace` and `site`. Without
  `workspace` it lists every served workspace. Each item carries `workspace` and `url`, the card's page with its
  `#w-<id>` anchor. A bad parameter is a 400; an unknown workspace or site is a 404.
- When asked to act on feedback, check the list first: open lines are the ones to act on.
- Once a line is addressed, make the change it asks for and tick the line with `pipi_resolve_feedback`,
  passing the line text exactly as listed and the card's `revision`.
- Never delete a feedback line or rewrite the `## Feedback` section. A ticked line is the record of what was
  asked and answered.

## Logging your work on a card

Log the time you spend on a card. Call `start` when you begin work on it and `stop` when you finish or switch; `session` is your `$CLAUDE_CODE_SESSION_ID`. Starting another card closes the one you had open, so `stop` is only needed when you stop for good. A `stop` for a card with no open span answers 409.

    curl -X POST http://127.0.0.1:8099/_pipi/work -H 'Content-Type: application/json' -d '{"workspace":"phl","site":"dirjen","id":"PBPH-A44","action":"start","session":"'"$CLAUDE_CODE_SESSION_ID"'"}'

    curl -X POST http://127.0.0.1:8099/_pipi/work -H 'Content-Type: application/json' -d '{"workspace":"phl","site":"dirjen","id":"PBPH-A44","action":"stop","session":"'"$CLAUDE_CODE_SESSION_ID"'"}'

To read a card's totals (active time in milliseconds, number of spans, and whether a span is open):

    curl 'http://127.0.0.1:8099/_pipi/metrics?workspace=phl&site=dirjen&id=PBPH-A44'

The numbers come from your transcript, which pipi reads itself. Never type a time in by hand.

## Checklist before saving

- [ ] The title is a full sentence a reader can act on.
- [ ] Every number has a unit, a date and a source.
- [ ] The `ask` names an owner and one concrete next step.
- [ ] A card with questions for a person has them last in the body, and the long parts are folded.
- [ ] Evidence can be re-run by someone else (query with database and date, or a file:line).
- [ ] Related cards are linked with `[[ID]]`, `depends_on`, `parent` or `relates`, not just mentioned.
- [ ] No duplicate: you searched for an existing card first.
- [ ] `pipi check` is clean (automatic through rpc/MCP).
