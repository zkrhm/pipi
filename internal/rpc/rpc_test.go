package rpc

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/zkrhm/pipi/internal/api"
	pipiv1 "github.com/zkrhm/pipi/internal/gen/pipi/v1"
	"github.com/zkrhm/pipi/internal/gen/pipi/v1/pipiv1connect"
	"github.com/zkrhm/pipi/internal/guide"
)

const fixture = "../../testdata/dirjen-slice"

func workspace(t *testing.T) *api.API {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(fixture, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(fixture, p)
		if d.IsDir() {
			if d.Name() == "out" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return api.New(dst)
}

// client starts the Connect handler and returns a generated client for it.
func client(t *testing.T, a *api.API) pipiv1connect.PipiServiceClient {
	t.Helper()
	mux := http.NewServeMux()
	path, h := pipiv1connect.NewPipiServiceHandler(NewService(a))
	mux.Handle(path, h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return pipiv1connect.NewPipiServiceClient(srv.Client(), srv.URL)
}

func TestConnectReads(t *testing.T) {
	c := client(t, workspace(t))
	ctx := context.Background()

	w, err := c.GetWorkspace(ctx, connect.NewRequest(&pipiv1.GetWorkspaceRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if len(w.Msg.GetSites()) != 1 || w.Msg.GetSites()[0].GetAlias() != "dirjen" {
		t.Fatalf("sites = %+v", w.Msg.GetSites())
	}
	if w.Msg.GetCards() != 21 || w.Msg.GetOpen() != 14 {
		t.Errorf("totals: cards=%d open=%d", w.Msg.GetCards(), w.Msg.GetOpen())
	}
	th := w.Msg.GetSites()[0].GetTheme()
	if th == nil || len(th.GetStatuses()) == 0 || len(th.GetTypes()) == 0 {
		t.Error("theme vocabulary did not cross the wire")
	}

	ch, err := c.Check(ctx, connect.NewRequest(&pipiv1.CheckRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if ch.Msg.GetErrors() != 0 {
		t.Errorf("clean fixture: %+v", ch.Msg.GetDiagnostics())
	}

	ls, err := c.ListCards(ctx, connect.NewRequest(&pipiv1.ListCardsRequest{OpenOnly: true, Limit: 5}))
	if err != nil {
		t.Fatal(err)
	}
	if ls.Msg.GetTotal() != 14 || len(ls.Msg.GetCards()) != 5 {
		t.Errorf("open cards: total=%d returned=%d", ls.Msg.GetTotal(), len(ls.Msg.GetCards()))
	}

	g, err := c.GetCard(ctx, connect.NewRequest(&pipiv1.GetCardRequest{Id: "PBPH-A43"}))
	if err != nil {
		t.Fatal(err)
	}
	if g.Msg.GetMeta().GetStatus() != "ok" || g.Msg.GetRevision() == "" {
		t.Errorf("card = %+v", g.Msg.GetMeta())
	}
	if !strings.Contains(g.Msg.GetContent(), "id: PBPH-A43") {
		t.Error("content missing")
	}
}

func TestConnectErrorCodes(t *testing.T) {
	a := workspace(t)
	c := client(t, a)
	ctx := context.Background()

	_, err := c.GetCard(ctx, connect.NewRequest(&pipiv1.GetCardRequest{Id: "NOPE-1"}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("missing card: %v (%v)", err, connect.CodeOf(err))
	}

	cur, _ := a.GetCard("PBPH-A43", "")
	_, err = c.WriteCard(ctx, connect.NewRequest(&pipiv1.WriteCardRequest{
		Id: "PBPH-A43", Content: cur.Content, Revision: "0000000000000000",
	}))
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("stale revision: %v (%v)", err, connect.CodeOf(err))
	}

	_, err = c.CreateCard(ctx, connect.NewRequest(&pipiv1.CreateCardRequest{
		Site: "dirjen", Page: "pbph", Id: "PBPH-A43", Content: "---\nid: PBPH-A43\n---\n",
	}))
	if connect.CodeOf(err) != connect.CodeAlreadyExists {
		t.Errorf("duplicate create: %v (%v)", err, connect.CodeOf(err))
	}

	_, err = c.PatchCard(ctx, connect.NewRequest(&pipiv1.PatchCardRequest{Id: "PBPH-A43"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("empty patch: %v (%v)", err, connect.CodeOf(err))
	}
}

func TestConnectPatchCard(t *testing.T) {
	a := workspace(t)
	c := client(t, a)
	ctx := context.Background()

	status, parent := "warn", "PBPH-A44"
	r, err := c.PatchCard(ctx, connect.NewRequest(&pipiv1.PatchCardRequest{
		Id:  "PBPH-A43",
		Set: &pipiv1.CardPatch{Status: &status, Parent: &parent, Owners: &pipiv1.StringList{Values: []string{"BI"}}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Msg.GetOk() || r.Msg.GetReverted() {
		t.Fatalf("patch refused: %+v", r.Msg)
	}
	got, _ := a.GetCard("PBPH-A43", "")
	if got.Meta.Status != "warn" || got.Meta.Parent != "PBPH-A44" || strings.Join(got.Meta.Owners, ",") != "BI" {
		t.Errorf("meta = %+v", got.Meta)
	}

	// An empty StringList clears the field; absence would leave it alone.
	r, err = c.PatchCard(ctx, connect.NewRequest(&pipiv1.PatchCardRequest{
		Id:  "PBPH-A43",
		Set: &pipiv1.CardPatch{Relates: &pipiv1.StringList{Values: []string{}}},
	}))
	if err != nil || !r.Msg.GetOk() {
		t.Fatalf("clearing an absent field should be a no-op write: %v %+v", err, r.Msg)
	}
}

func TestConnectInvalidWriteComesBackReverted(t *testing.T) {
	a := workspace(t)
	c := client(t, a)
	bad := "Terbuka"
	r, err := c.PatchCard(context.Background(), connect.NewRequest(&pipiv1.PatchCardRequest{
		Id: "PBPH-A43", Set: &pipiv1.CardPatch{Status: &bad},
	}))
	if err != nil {
		t.Fatalf("a refused write is a result, not a transport error: %v", err)
	}
	if r.Msg.GetOk() || !r.Msg.GetReverted() {
		t.Fatalf("unknown status accepted: %+v", r.Msg)
	}
	if len(r.Msg.GetIntroduced()) == 0 || r.Msg.GetIntroduced()[0].GetCode() != "unknown_value" {
		t.Errorf("introduced = %+v", r.Msg.GetIntroduced())
	}
	if r.Msg.GetIntroduced()[0].GetText() == "" {
		t.Error("diagnostic text not filled in")
	}
}

func TestConnectBodyEditAndPage(t *testing.T) {
	a := workspace(t)
	c := client(t, a)
	ctx := context.Background()

	r, err := c.PatchCard(ctx, connect.NewRequest(&pipiv1.PatchCardRequest{
		Id:   "PBPH-A43",
		Body: &pipiv1.BodyEdit{Op: &pipiv1.BodyEdit_Append{Append: "Catatan dari gRPC."}},
	}))
	if err != nil || !r.Msg.GetOk() {
		t.Fatalf("append: %v %+v", err, r.Msg)
	}
	got, _ := a.GetCard("PBPH-A43", "")
	if !strings.Contains(got.Content, "Catatan dari gRPC.") {
		t.Error("append did not land")
	}

	p, err := c.GetPage(ctx, connect.NewRequest(&pipiv1.GetPageRequest{Site: "dirjen", Page: "pbph"}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Msg.GetInfo().GetTitle() != "PBPH" || len(p.Msg.GetInfo().GetSections()) == 0 {
		t.Errorf("page info = %+v", p.Msg.GetInfo())
	}
	next := strings.Replace(p.Msg.GetContent(), "title: PBPH", "title: PBPH v2", 1)
	wr, err := c.WritePage(ctx, connect.NewRequest(&pipiv1.WritePageRequest{
		Site: "dirjen", Page: "pbph", Content: next, Revision: p.Msg.GetRevision(),
	}))
	if err != nil || !wr.Msg.GetOk() {
		t.Fatalf("page write: %v %+v", err, wr.Msg)
	}
}

func TestConnectCreateAndDelete(t *testing.T) {
	a := workspace(t)
	c := client(t, a)
	ctx := context.Background()
	content := "---\nid: PBPH-A98\nkind: work\ntype: action\nsystem: pbph\nstatus: wait\nowners: [BI]\nsection: s03\n---\n\n### Dibuat lewat gRPC.\n\n**problem** Uji coba.\n"
	r, err := c.CreateCard(ctx, connect.NewRequest(&pipiv1.CreateCardRequest{
		Site: "dirjen", Page: "pbph", Id: "PBPH-A98", Content: content,
	}))
	if err != nil || !r.Msg.GetOk() {
		t.Fatalf("create: %v %+v", err, r.Msg)
	}
	if r.Msg.GetFile() != "dirjen/pbph/items/PBPH-A98.md" {
		t.Errorf("file = %q", r.Msg.GetFile())
	}
	created, _ := a.GetCard("PBPH-A98", "")
	d, err := c.DeleteCard(ctx, connect.NewRequest(&pipiv1.DeleteCardRequest{Id: "PBPH-A98", Revision: created.Revision}))
	if err != nil || !d.Msg.GetOk() {
		t.Fatalf("delete: %v %+v", err, d.Msg)
	}
	if _, err := a.GetCard("PBPH-A98", ""); err == nil {
		t.Error("card survived the delete")
	}
}

// ---------- MCP ----------

// mcpCall posts one JSON-RPC message and returns the decoded response.
func TestConnectGetGuide(t *testing.T) {
	c := client(t, workspace(t))
	res, err := c.GetGuide(context.Background(), connect.NewRequest(&pipiv1.GetGuideRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if res.Msg.GetMarkdown() != guide.Cards {
		t.Error("GetGuide markdown differs from guide.Cards")
	}
}

func TestMCPGuideTool(t *testing.T) {
	text, isErr := callTool(t, NewMCP(workspace(t)), "pipi_guide", `{}`)
	if isErr || text != guide.Cards {
		t.Errorf("pipi_guide: isError=%v, text differs from guide.Cards", isErr)
	}
}

func mcpCall(t *testing.T, h http.Handler, body string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/mcp", strings.NewReader(body))
	h.ServeHTTP(rec, req)
	raw, _ := io.ReadAll(rec.Result().Body)
	var out map[string]any
	if len(bytes.TrimSpace(raw)) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return rec.Code, out
}

// callTool runs a tools/call and returns the text payload plus isError.
func callTool(t *testing.T, h http.Handler, name, argsJSON string) (string, bool) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"` + name + `","arguments":` + argsJSON + `}}`
	code, resp := mcpCall(t, h, body)
	if code != 200 {
		t.Fatalf("%s: HTTP %d", name, code)
	}
	if e, ok := resp["error"]; ok {
		t.Fatalf("%s: protocol error %v", name, e)
	}
	res, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("%s: no result in %v", name, resp)
	}
	isErr, _ := res["isError"].(bool)
	content, _ := res["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("%s: empty content", name)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	return text, isErr
}

func TestMCPHandshakeAndToolList(t *testing.T) {
	h := NewMCP(workspace(t))

	code, resp := mcpCall(t, h, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{}}}`)
	if code != 200 {
		t.Fatalf("initialize: HTTP %d", code)
	}
	res := resp["result"].(map[string]any)
	if res["protocolVersion"] != mcpVersion {
		t.Errorf("protocolVersion = %v", res["protocolVersion"])
	}
	if caps, ok := res["capabilities"].(map[string]any); !ok || caps["tools"] == nil {
		t.Errorf("capabilities = %v", res["capabilities"])
	}
	if si := res["serverInfo"].(map[string]any); si["name"] != "pipi" {
		t.Errorf("serverInfo = %v", si)
	}
	if ins, _ := res["instructions"].(string); !strings.Contains(ins, "pipi_guide") || !strings.Contains(ins, "pipi_workspace") {
		t.Errorf("instructions do not name pipi_workspace and pipi_guide: %q", ins)
	}

	// A notification carries no id and must get no body.
	if code, resp := mcpCall(t, h, `{"jsonrpc":"2.0","method":"notifications/initialized"}`); code != http.StatusAccepted || resp != nil {
		t.Errorf("notification: %d %v", code, resp)
	}

	code, resp = mcpCall(t, h, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if code != 200 {
		t.Fatalf("tools/list: HTTP %d", code)
	}
	tools, _ := resp["result"].(map[string]any)["tools"].([]any)
	want := map[string]bool{
		"pipi_workspace": false, "pipi_guide": false, "pipi_check": false, "pipi_list_cards": false,
		"pipi_get_card": false, "pipi_patch_card": false, "pipi_write_card": false,
		"pipi_create_card": false, "pipi_delete_card": false, "pipi_get_page": false,
		"pipi_write_page": false, "pipi_list_feedback": false, "pipi_resolve_feedback": false,
	}
	for _, raw := range tools {
		tl := raw.(map[string]any)
		name, _ := tl["name"].(string)
		if _, ok := want[name]; !ok {
			t.Errorf("unexpected tool %q", name)
			continue
		}
		want[name] = true
		if d, _ := tl["description"].(string); d == "" {
			t.Errorf("%s has no description", name)
		}
		sch, ok := tl["inputSchema"].(map[string]any)
		if !ok || sch["type"] != "object" {
			t.Errorf("%s inputSchema = %v", name, tl["inputSchema"])
		}
	}
	for name, seen := range want {
		if !seen {
			t.Errorf("tool %s missing", name)
		}
	}
}

func TestMCPProtocolErrors(t *testing.T) {
	h := NewMCP(workspace(t))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/mcp", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /mcp = %d, want 405", rec.Code)
	}

	if _, resp := mcpCall(t, h, `{not json`); resp["error"] == nil {
		t.Error("bad JSON should be a JSON-RPC error")
	}
	_, resp := mcpCall(t, h, `{"jsonrpc":"2.0","id":1,"method":"nope/nope"}`)
	e, ok := resp["error"].(map[string]any)
	if !ok || e["code"].(float64) != codeNoSuchMethod {
		t.Errorf("unknown method = %v", resp["error"])
	}
	_, resp = mcpCall(t, h, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"pipi_nope","arguments":{}}}`)
	if e, ok := resp["error"].(map[string]any); !ok || e["code"].(float64) != codeBadParams {
		t.Errorf("unknown tool = %v", resp["error"])
	}
	if _, resp := mcpCall(t, h, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); resp["result"] == nil {
		t.Error("ping had no result")
	}
}

func TestMCPToolCalls(t *testing.T) {
	a := workspace(t)
	h := NewMCP(a)

	text, isErr := callTool(t, h, "pipi_workspace", `{}`)
	if isErr || !strings.Contains(text, "dirjen") || !strings.Contains(text, `"statuses"`) {
		t.Errorf("workspace: isErr=%v\n%s", isErr, text)
	}

	text, isErr = callTool(t, h, "pipi_get_card", `{"id":"pbph-a43"}`)
	if isErr || !strings.Contains(text, "PBPH-A43") {
		t.Errorf("get_card: isErr=%v\n%s", isErr, text)
	}

	text, isErr = callTool(t, h, "pipi_list_cards", `{"open_only":true,"limit":2}`)
	if isErr || !strings.Contains(text, `"total": 14`) {
		t.Errorf("list_cards: isErr=%v\n%s", isErr, text)
	}
	if !strings.Contains(text, `"revision"`) || strings.Contains(text, `"ID"`) {
		t.Errorf("list_cards should serve snake_case fields:\n%s", text)
	}

	text, isErr = callTool(t, h, "pipi_check", `{}`)
	if isErr || !strings.Contains(text, `"ok": true`) {
		t.Errorf("check: isErr=%v\n%s", isErr, text)
	}

	text, isErr = callTool(t, h, "pipi_patch_card", `{"id":"PBPH-A43","status":"warn","owners":["BI","sysfo"]}`)
	if isErr || !strings.Contains(text, `"ok": true`) {
		t.Errorf("patch_card: isErr=%v\n%s", isErr, text)
	}
	if got, _ := a.GetCard("PBPH-A43", ""); got.Meta.Status != "warn" {
		t.Errorf("status = %q", got.Meta.Status)
	}
}

func TestMCPToolFailuresAreResults(t *testing.T) {
	h := NewMCP(workspace(t))

	text, isErr := callTool(t, h, "pipi_get_card", `{"id":"NOPE-1"}`)
	if !isErr || !strings.Contains(text, "not_found") {
		t.Errorf("missing card: isErr=%v\n%s", isErr, text)
	}

	text, isErr = callTool(t, h, "pipi_get_card", `{}`)
	if !isErr || !strings.Contains(text, "invalid_argument") {
		t.Errorf("missing id: isErr=%v\n%s", isErr, text)
	}

	text, isErr = callTool(t, h, "pipi_write_card", `{"id":"PBPH-A43","content":"---\nid: PBPH-A43\n---\n","revision":"0000000000000000"}`)
	if !isErr || !strings.Contains(text, "conflict") {
		t.Errorf("stale revision: isErr=%v\n%s", isErr, text)
	}

	// A validation refusal is a successful call that reports ok=false.
	text, isErr = callTool(t, h, "pipi_patch_card", `{"id":"PBPH-A43","status":"Terbuka"}`)
	if isErr {
		t.Errorf("a reverted write is not a tool error:\n%s", text)
	}
	if !strings.Contains(text, `"ok": false`) || !strings.Contains(text, "unknown_value") {
		t.Errorf("patch result:\n%s", text)
	}
}

// The feedback tools list what the user left and tick a line once it is addressed.
func TestMCPFeedbackTools(t *testing.T) {
	a := workspace(t)
	h := NewMCP(a)

	text, isErr := callTool(t, h, "pipi_list_feedback", `{}`)
	if isErr || !strings.Contains(text, `"count": 1`) || !strings.Contains(text, `"id": "PBPH-A43"`) {
		t.Fatalf("open feedback: isErr=%v\n%s", isErr, text)
	}
	if strings.Contains(text, "Owner di kartu") {
		t.Errorf("resolved line listed as open:\n%s", text)
	}
	text, _ = callTool(t, h, "pipi_list_feedback", `{"all":true,"site":"dirjen"}`)
	if !strings.Contains(text, `"count": 2`) || !strings.Contains(text, `"done": true`) {
		t.Errorf("all feedback:\n%s", text)
	}
	text, _ = callTool(t, h, "pipi_list_feedback", `{"since":"2026-12-04 09:15","limit":1}`)
	if !strings.Contains(text, `"count": 1`) || !strings.Contains(text, `"at": "2026-12-04 09:15"`) {
		t.Errorf("since and limit:\n%s", text)
	}
	text, isErr = callTool(t, h, "pipi_list_feedback", `{"since":"04.12.2026"}`)
	if !isErr || !strings.Contains(text, "invalid_argument") {
		t.Errorf("bad since: isErr=%v\n%s", isErr, text)
	}

	items, _ := a.ListFeedback(api.FeedbackQuery{})
	argsJSON, _ := json.Marshal(map[string]string{"id": "PBPH-A43", "line": items[0].Line, "revision": items[0].Revision})
	text, isErr = callTool(t, h, "pipi_resolve_feedback", string(argsJSON))
	if isErr || !strings.Contains(text, `"ok": true`) {
		t.Fatalf("resolve: isErr=%v\n%s", isErr, text)
	}
	if open, _ := a.ListFeedback(api.FeedbackQuery{}); len(open) != 0 {
		t.Errorf("still open after resolve: %+v", open)
	}

	// The revision is required, and a stale one is a conflict, not a silent overwrite.
	text, isErr = callTool(t, h, "pipi_resolve_feedback", `{"id":"PBPH-A43","line":"x"}`)
	if !isErr || !strings.Contains(text, "invalid_argument") {
		t.Errorf("no revision: isErr=%v\n%s", isErr, text)
	}
	stale, _ := json.Marshal(map[string]string{"id": "PBPH-A43", "line": items[0].Line, "revision": items[0].Revision})
	text, isErr = callTool(t, h, "pipi_resolve_feedback", string(stale))
	if !isErr || !strings.Contains(text, "conflict") {
		t.Errorf("stale revision: isErr=%v\n%s", isErr, text)
	}
	cur, _ := a.GetCard("PBPH-A43", "")
	again, _ := json.Marshal(map[string]string{"id": "PBPH-A43", "line": items[0].Line, "revision": cur.Revision})
	text, isErr = callTool(t, h, "pipi_resolve_feedback", string(again))
	if !isErr || !strings.Contains(text, "not_found") {
		t.Errorf("already resolved: isErr=%v\n%s", isErr, text)
	}
}

// An absent patch field must be left alone, while an empty one clears it.
func TestMCPPatchPresenceSemantics(t *testing.T) {
	a := workspace(t)
	h := NewMCP(a)

	if _, isErr := callTool(t, h, "pipi_patch_card", `{"id":"PBPH-A43","parent":"PBPH-A44"}`); isErr {
		t.Fatal("setting parent failed")
	}
	// Patching only the status must not disturb parent or owners.
	if _, isErr := callTool(t, h, "pipi_patch_card", `{"id":"PBPH-A43","status":"prog"}`); isErr {
		t.Fatal("status patch failed")
	}
	got, _ := a.GetCard("PBPH-A43", "")
	if got.Meta.Parent != "PBPH-A44" {
		t.Errorf("parent was lost: %+v", got.Meta)
	}
	if len(got.Meta.Owners) == 0 {
		t.Error("owners were lost")
	}
	// An empty string clears it.
	if _, isErr := callTool(t, h, "pipi_patch_card", `{"id":"PBPH-A43","parent":""}`); isErr {
		t.Fatal("clearing parent failed")
	}
	if got, _ := a.GetCard("PBPH-A43", ""); got.Meta.Parent != "" {
		t.Errorf("parent still %q", got.Meta.Parent)
	}
}

func TestMCPBatchStillWorks(t *testing.T) {
	h := NewMCP(workspace(t))
	rec := httptest.NewRecorder()
	body := `[{"jsonrpc":"2.0","id":1,"method":"ping"},{"jsonrpc":"2.0","id":2,"method":"tools/list"}]`
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/mcp", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("batch: HTTP %d", rec.Code)
	}
	var out []map[string]any
	raw, _ := io.ReadAll(rec.Result().Body)
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("batch response: %v\n%s", err, raw)
	}
	if len(out) != 2 {
		t.Errorf("batch returned %d responses", len(out))
	}
}

func TestConnectOwnerKind(t *testing.T) {
	c := client(t, workspace(t))
	ctx := context.Background()

	w, err := c.GetWorkspace(ctx, connect.NewRequest(&pipiv1.GetWorkspaceRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := w.Msg.GetSites()[0].GetTheme().GetMachines(); len(got) != 1 || got[0] != "agent" {
		t.Errorf("machines in vocabulary = %v", got)
	}

	ls, err := c.ListCards(ctx, connect.NewRequest(&pipiv1.ListCardsRequest{OwnerKind: "machine"}))
	if err != nil {
		t.Fatal(err)
	}
	if ls.Msg.GetTotal() != 11 {
		t.Errorf("machine total = %d, want 11", ls.Msg.GetTotal())
	}
	for _, m := range ls.Msg.GetCards() {
		if len(m.GetMachineOwners()) == 0 {
			t.Errorf("%s has no machine_owners", m.GetId())
		}
	}

	_, err = c.ListCards(ctx, connect.NewRequest(&pipiv1.ListCardsRequest{OwnerKind: "robot"}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("unknown owner_kind: %v", err)
	}
}

func TestMCPOwnerKind(t *testing.T) {
	h := NewMCP(workspace(t))

	text, isErr := callTool(t, h, "pipi_list_cards", `{"owner_kind":"machine","limit":1}`)
	if isErr || !strings.Contains(text, `"total": 11`) || !strings.Contains(text, `"machine_owners"`) {
		t.Errorf("owner_kind machine: isErr=%v\n%s", isErr, text)
	}

	text, isErr = callTool(t, h, "pipi_list_cards", `{"owner_kind":"robot"}`)
	if !isErr || !strings.Contains(text, "owner_kind") {
		t.Errorf("owner_kind robot should fail: isErr=%v\n%s", isErr, text)
	}

	text, isErr = callTool(t, h, "pipi_workspace", `{}`)
	if isErr || !strings.Contains(text, `"machines"`) {
		t.Errorf("workspace lacks machines: isErr=%v", isErr)
	}
}
