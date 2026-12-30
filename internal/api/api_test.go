package api

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixture = "../../testdata/dirjen-slice"

// workspace copies the fixture into a temp dir so a test can write to it.
func workspace(t *testing.T) *API {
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
	return New(dst)
}

func TestCheckCleanFixture(t *testing.T) {
	a := workspace(t)
	diags, summary, err := a.Check("")
	if err != nil {
		t.Fatal(err)
	}
	if diags.Errors() != 0 {
		t.Fatalf("clean fixture reports errors: %v", diags)
	}
	if !strings.Contains(summary, "1 sites") {
		t.Errorf("summary = %q", summary)
	}
	if _, _, err := a.Check("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown site: %v", err)
	}
}

func TestGetCardCaseInsensitive(t *testing.T) {
	a := workspace(t)
	c, err := a.GetCard("pbph-a43", "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Meta.ID != "PBPH-A43" || c.Meta.Status != "ok" || c.Meta.Type != "action" {
		t.Errorf("meta = %+v", c.Meta)
	}
	if c.Meta.Page != "pbph" || c.Meta.Site != "dirjen" {
		t.Errorf("placement = %s/%s", c.Meta.Site, c.Meta.Page)
	}
	if !strings.Contains(c.Content, "id: PBPH-A43") {
		t.Error("content is not the whole file")
	}
	if c.Revision == "" || c.Revision != c.Meta.Revision {
		t.Errorf("revision = %q / %q", c.Revision, c.Meta.Revision)
	}
	if _, err := a.GetCard("NOPE-1", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing card: %v", err)
	}
}

func TestListCardsFilters(t *testing.T) {
	a := workspace(t)
	all, total, err := a.ListCards(Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 21 || total != 21 {
		t.Fatalf("all cards = %d (total %d), want 21", len(all), total)
	}
	open, _, _ := a.ListCards(Filter{OpenOnly: true})
	if len(open) != 14 {
		t.Errorf("open cards = %d, want 14", len(open))
	}
	dec, _, _ := a.ListCards(Filter{Kind: "decision"})
	for _, c := range dec {
		if c.Kind != "decision" {
			t.Fatalf("kind filter leaked %+v", c)
		}
	}
	page, _, _ := a.ListCards(Filter{Page: "pbph"})
	if len(page) != 15 {
		t.Errorf("pbph cards = %d, want 15", len(page))
	}
	lim, total, _ := a.ListCards(Filter{Limit: 3})
	if len(lim) != 3 || total != 21 {
		t.Errorf("limit: got %d of %d", len(lim), total)
	}
	pre, _, _ := a.ListCards(Filter{IDPrefix: "PBPH-I"})
	if len(pre) == 0 {
		t.Error("id_prefix matched nothing")
	}
	for _, c := range pre {
		if !strings.HasPrefix(c.ID, "PBPH-I") {
			t.Errorf("id_prefix leaked %s", c.ID)
		}
	}
	if _, _, err := a.ListCards(Filter{Site: "nope"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown site: %v", err)
	}
}

func TestWriteCardRoundTrip(t *testing.T) {
	a := workspace(t)
	c, err := a.GetCard("PBPH-A43", "")
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(c.Content, "status: ok", "status: warn", 1)
	r, err := a.WriteCard("PBPH-A43", "", next, c.Revision, false)
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK || r.Reverted {
		t.Fatalf("write refused: %+v", r)
	}
	again, _ := a.GetCard("PBPH-A43", "")
	if again.Meta.Status != "warn" {
		t.Errorf("status = %q, want warn", again.Meta.Status)
	}
	if again.Revision != r.Revision {
		t.Errorf("returned revision %q, file is %q", r.Revision, again.Revision)
	}
}

func TestWriteCardStaleRevisionConflicts(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	if _, err := a.WriteCard("PBPH-A43", "", c.Content, "deadbeefdeadbeef", false); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	// The refused write must not have touched the file.
	if again, _ := a.GetCard("PBPH-A43", ""); again.Revision != c.Revision {
		t.Error("file changed despite the conflict")
	}
}

func TestWriteCardRefusesForeignID(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	other := strings.Replace(c.Content, "id: PBPH-A43", "id: PBPH-A44", 1)
	if _, err := a.WriteCard("PBPH-A43", "", other, c.Revision, false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("foreign id: %v", err)
	}
}

func TestInvalidWriteIsReverted(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	bad := strings.Replace(c.Content, "status: ok", "status: Terbuka", 1)
	r, err := a.WriteCard("PBPH-A43", "", bad, c.Revision, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.OK || !r.Reverted {
		t.Fatalf("unknown status was accepted: %+v", r)
	}
	if len(r.Introduced) == 0 {
		t.Fatal("no introduced diagnostics reported")
	}
	if r.Introduced[0].Code != "unknown_value" {
		t.Errorf("introduced = %+v", r.Introduced[0])
	}
	back, _ := a.GetCard("PBPH-A43", "")
	if back.Revision != c.Revision {
		t.Error("file was not restored to its original content")
	}
	if diags, _, _ := a.Check(""); diags.Errors() != 0 {
		t.Errorf("workspace left broken: %v", diags)
	}
}

func TestForceKeepsInvalidWrite(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	bad := strings.Replace(c.Content, "status: ok", "status: Terbuka", 1)
	r, err := a.WriteCard("PBPH-A43", "", bad, c.Revision, true)
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK || r.Reverted {
		t.Fatalf("force did not keep the write: %+v", r)
	}
	if diags, _, _ := a.Check(""); diags.Errors() == 0 {
		t.Error("forced write should leave the reported errors behind")
	}
}

func TestPatchCardSetsFields(t *testing.T) {
	a := workspace(t)
	owners := []string{"BI", "sysfo"}
	status := "warn"
	r, err := a.PatchCard("PBPH-A43", "", Patch{Status: &status, Owners: &owners}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK {
		t.Fatalf("patch refused: %+v", r)
	}
	c, _ := a.GetCard("PBPH-A43", "")
	if c.Meta.Status != "warn" {
		t.Errorf("status = %q", c.Meta.Status)
	}
	if strings.Join(c.Meta.Owners, ",") != "BI,sysfo" {
		t.Errorf("owners = %v", c.Meta.Owners)
	}
	if !strings.Contains(c.Content, "owners: [BI, sysfo]") {
		t.Errorf("owners did not keep flow style:\n%s", c.Content)
	}
	if !strings.Contains(c.Content, "### Pengaturan database") {
		t.Error("patch disturbed the body")
	}
}

func TestPatchCardRejectsUnknownStatus(t *testing.T) {
	a := workspace(t)
	before, _ := a.GetCard("PBPH-A43", "")
	bad := "Terbuka"
	r, err := a.PatchCard("PBPH-A43", "", Patch{Status: &bad}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.OK || !r.Reverted {
		t.Fatalf("unknown status accepted: %+v", r)
	}
	if after, _ := a.GetCard("PBPH-A43", ""); after.Revision != before.Revision {
		t.Error("card not restored")
	}
}

func TestPatchBodyAndTitle(t *testing.T) {
	a := workspace(t)
	title := "Judul baru"
	add := "Catatan tambahan dari RPC."
	if _, err := a.PatchCard("PBPH-A43", "", Patch{Title: &title, BodyAppend: &add}, "", false); err != nil {
		t.Fatal(err)
	}
	c, _ := a.GetCard("PBPH-A43", "")
	if !strings.Contains(c.Content, "### Judul baru") {
		t.Errorf("title not replaced:\n%s", c.Content)
	}
	if strings.Count(c.Content, "### ") != 1 {
		t.Error("title patch added a second heading")
	}
	if !strings.HasSuffix(strings.TrimSpace(c.Content), "Catatan tambahan dari RPC.") {
		t.Errorf("append landed wrong:\n%s", c.Content)
	}
	if c.Meta.Title != "Judul baru" {
		t.Errorf("meta title = %q", c.Meta.Title)
	}
}

// Appending a second **ask** breaks the card, so the patch must come back
// refused with the card untouched.
func TestPatchAppendDuplicateFieldIsReverted(t *testing.T) {
	a := workspace(t)
	before, _ := a.GetCard("PBPH-A43", "")
	add := "**ask** Dua kali."
	r, err := a.PatchCard("PBPH-A43", "", Patch{BodyAppend: &add}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.OK || !r.Reverted {
		t.Fatalf("duplicate field accepted: %+v", r)
	}
	if after, _ := a.GetCard("PBPH-A43", ""); after.Revision != before.Revision {
		t.Error("card not restored")
	}
}

func TestPatchClearsOptionalField(t *testing.T) {
	a := workspace(t)
	// Give the card a parent, then clear it.
	parent := "PBPH-A44"
	if r, err := a.PatchCard("PBPH-A43", "", Patch{Parent: &parent}, "", false); err != nil || !r.OK {
		t.Fatalf("set parent: %v %+v", err, r)
	}
	if c, _ := a.GetCard("PBPH-A43", ""); c.Meta.Parent != "PBPH-A44" {
		t.Fatalf("parent = %q", c.Meta.Parent)
	}
	empty := ""
	if r, err := a.PatchCard("PBPH-A43", "", Patch{Parent: &empty}, "", false); err != nil || !r.OK {
		t.Fatalf("clear parent: %v %+v", err, r)
	}
	c, _ := a.GetCard("PBPH-A43", "")
	if c.Meta.Parent != "" {
		t.Errorf("parent still %q", c.Meta.Parent)
	}
	if strings.Contains(c.Content, "parent:") {
		t.Errorf("parent key still present:\n%s", c.Content)
	}
}

func TestPatchEmptyIsRejected(t *testing.T) {
	a := workspace(t)
	if _, err := a.PatchCard("PBPH-A43", "", Patch{}, "", false); !errors.Is(err, ErrInvalid) {
		t.Errorf("empty patch: %v", err)
	}
}

func TestCreateAndDeleteCard(t *testing.T) {
	a := workspace(t)
	content := "---\nid: PBPH-A99\nkind: work\ntype: action\nsystem: pbph\nstatus: wait\nowners: [BI]\nsection: s03\n---\n\n### Kartu baru lewat RPC.\n\n**problem** Dibuat dari mac.\n"
	r, err := a.CreateCard("dirjen", "pbph", "PBPH-A99", content, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK {
		t.Fatalf("create refused: %+v", r)
	}
	if r.File != "dirjen/pbph/items/PBPH-A99.md" {
		t.Errorf("file = %q", r.File)
	}
	c, err := a.GetCard("PBPH-A99", "")
	if err != nil {
		t.Fatalf("new card not loadable: %v", err)
	}
	if c.Meta.Status != "wait" {
		t.Errorf("status = %q", c.Meta.Status)
	}

	if _, err := a.CreateCard("dirjen", "pbph", "PBPH-A99", content, "", false, false); !errors.Is(err, ErrExists) {
		t.Errorf("duplicate create: %v", err)
	}

	d, err := a.DeleteCard("PBPH-A99", "", c.Revision, false)
	if err != nil {
		t.Fatal(err)
	}
	if !d.OK {
		t.Fatalf("delete refused: %+v", d)
	}
	if _, err := a.GetCard("PBPH-A99", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("card still there: %v", err)
	}
}

func TestCreateCardRejectsBadID(t *testing.T) {
	a := workspace(t)
	for _, id := range []string{"../escape", "a/b", "", ".hidden", "with space"} {
		if _, err := a.CreateCard("dirjen", "pbph", id, "---\nid: x\n---\n", "", false, false); !errors.Is(err, ErrInvalid) {
			t.Errorf("id %q was accepted: %v", id, err)
		}
	}
}

func TestDeleteCardWithReferrersIsReverted(t *testing.T) {
	a := workspace(t)
	// PBPH-A44 is referenced by a decision's relates in the fixture.
	refs, _, _ := a.ListCards(Filter{Kind: "decision"})
	var target string
	for _, d := range refs {
		if len(d.Relates) > 0 {
			target = d.Relates[0]
			break
		}
	}
	if target == "" {
		t.Skip("fixture has no decision with relates")
	}
	tc, _ := a.GetCard(target, "")
	r, err := a.DeleteCard(target, "", tc.Revision, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.OK || !r.Reverted {
		t.Fatalf("deleting a referenced card was accepted: %+v", r)
	}
	if _, err := a.GetCard(target, ""); err != nil {
		t.Errorf("card not restored: %v", err)
	}
}

func TestGetAndWritePage(t *testing.T) {
	a := workspace(t)
	p, err := a.GetPage("dirjen", "pbph")
	if err != nil {
		t.Fatal(err)
	}
	if p.Info.Title != "PBPH" || len(p.Info.Sections) == 0 {
		t.Errorf("info = %+v", p.Info)
	}
	next := strings.Replace(p.Content, "title: PBPH", "title: PBPH rev", 1)
	r, err := a.WritePage("dirjen", "pbph", next, p.Revision, false)
	if err != nil {
		t.Fatal(err)
	}
	if !r.OK {
		t.Fatalf("page write refused: %+v", r)
	}
	again, _ := a.GetPage("dirjen", "pbph")
	if again.Info.Title != "PBPH rev" {
		t.Errorf("title = %q", again.Info.Title)
	}
	if _, err := a.GetPage("dirjen", "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing page: %v", err)
	}
}

// A page edit that drops a section the cards sit in must be refused, since the
// cards would then point at a heading that is gone.
func TestPageWriteLosingSectionIsReverted(t *testing.T) {
	a := workspace(t)
	p, _ := a.GetPage("dirjen", "pbph")
	next := strings.Replace(p.Content, "{#s03}", "{#s99}", 1)
	r, err := a.WritePage("dirjen", "pbph", next, p.Revision, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.OK || !r.Reverted {
		t.Fatalf("section removal accepted: %+v", r)
	}
	if again, _ := a.GetPage("dirjen", "pbph"); again.Revision != p.Revision {
		t.Error("page not restored")
	}
}

func TestWorkspaceInfo(t *testing.T) {
	a := workspace(t)
	info, err := a.Workspace()
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Sites) != 1 || info.Sites[0].Alias != "dirjen" {
		t.Fatalf("sites = %+v", info.Sites)
	}
	if info.Pages != 2 || info.Cards != 21 || info.Open != 14 {
		t.Errorf("totals: pages=%d cards=%d open=%d", info.Pages, info.Cards, info.Open)
	}
	s := info.Sites[0]
	if s.Theme != "phl" || s.Vocabulary == nil || len(s.Vocabulary.Statuses) == 0 {
		t.Errorf("theme vocabulary missing: %+v", s)
	}
	if len(s.Pages) != 2 || len(s.Pages[0].Sections) == 0 {
		t.Errorf("pages = %+v", s.Pages)
	}
}

func TestPathEscapeRefused(t *testing.T) {
	a := workspace(t)
	for _, rel := range []string{"../outside.md", "dirjen/../../etc/passwd", ""} {
		if _, err := a.abs(rel); !errors.Is(err, ErrInvalid) {
			t.Errorf("abs(%q) was allowed: %v", rel, err)
		}
	}
}

func TestRevisionStability(t *testing.T) {
	if Revision([]byte("abc")) != Revision([]byte("abc")) {
		t.Error("revision is not stable")
	}
	if Revision([]byte("abc")) == Revision([]byte("abd")) {
		t.Error("revision collides")
	}
	if Revision(nil) != "" {
		t.Error("nil revision should be empty")
	}
}

// hookAt runs fn when apply reaches stage, and clears the hook when the test ends.
func hookAt(t *testing.T, stage string, fn func()) {
	t.Helper()
	testHook = func(s string) {
		if s == stage {
			fn()
		}
	}
	t.Cleanup(func() { testHook = nil })
}

// writeFile stands in for an editor or git: an edit that bypasses the API.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOverwritingWritesNeedARevision(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	p, _ := a.GetPage("dirjen", "pbph")
	if _, err := a.WriteCard("PBPH-A43", "", c.Content, "", false); !errors.Is(err, ErrInvalid) {
		t.Errorf("WriteCard without revision: %v", err)
	}
	if _, err := a.DeleteCard("PBPH-A43", "", "", false); !errors.Is(err, ErrInvalid) {
		t.Errorf("DeleteCard without revision: %v", err)
	}
	if _, err := a.WritePage("dirjen", "pbph", p.Content, "", false); !errors.Is(err, ErrInvalid) {
		t.Errorf("WritePage without revision: %v", err)
	}
	if _, err := a.CreateCard("dirjen", "pbph", "PBPH-A43", c.Content, "", true, false); !errors.Is(err, ErrInvalid) {
		t.Errorf("overwrite without revision: %v", err)
	}
	if again, _ := a.GetCard("PBPH-A43", ""); again.Revision != c.Revision {
		t.Error("a refused write changed the file")
	}
}

func TestCreateCardOverwriteNeedsMatchingRevision(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	next := strings.Replace(c.Content, "status: ok", "status: warn", 1)
	if _, err := a.CreateCard("dirjen", "pbph", "PBPH-A43", next, "deadbeefdeadbeef", true, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale overwrite: %v", err)
	}
	r, err := a.CreateCard("dirjen", "pbph", "PBPH-A43", next, c.Revision, true, false)
	if err != nil || !r.OK {
		t.Fatalf("overwrite at the revision read: %v %+v", err, r)
	}

	// A revision for a card that is gone (deleted by someone else) must not
	// resurrect it; only an empty revision creates a new file.
	gone := strings.Replace(c.Content, "id: PBPH-A43", "id: PBPH-A97", 1)
	if _, err := a.CreateCard("dirjen", "pbph", "PBPH-A97", gone, "0123456789abcdef", true, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("overwrite of a missing card with a revision: %v", err)
	}
	if _, err := a.GetCard("PBPH-A97", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing card was created by a revisioned overwrite: %v", err)
	}
	if r, err := a.CreateCard("dirjen", "pbph", "PBPH-A97", gone, "", true, false); err != nil || !r.OK {
		t.Fatalf("create with overwrite and no revision: %v %+v", err, r)
	}
}

// Two agents read the same card and write with that revision. The first write
// lands; the second is refused and the first one's content survives.
func TestSecondWriterWithSameRevisionConflicts(t *testing.T) {
	a := workspace(t)
	readA, _ := a.GetCard("PBPH-A43", "")
	readB, _ := a.GetCard("PBPH-A43", "")
	mineA := strings.Replace(readA.Content, "status: ok", "status: warn", 1)
	mineB := strings.Replace(readB.Content, "status: ok", "status: prog", 1)
	if _, err := a.WriteCard("PBPH-A43", "", mineA, readA.Revision, false); err != nil {
		t.Fatalf("first writer: %v", err)
	}
	if _, err := a.WriteCard("PBPH-A43", "", mineB, readB.Revision, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("second writer: %v", err)
	}
	if _, err := a.WriteCard("PBPH-A43", "", mineB, "", false); !errors.Is(err, ErrInvalid) {
		t.Fatalf("writer without a revision: %v", err)
	}
	if got, _ := a.GetCard("PBPH-A43", ""); got.Meta.Status != "warn" {
		t.Errorf("first writer's status lost: %q", got.Meta.Status)
	}
}

// An edit made outside the process after the revision check must not be
// overwritten by the write that the check admitted.
func TestOutsideEditBeforeWriteIsKept(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	path := filepath.Join(a.root, c.Meta.File)
	outside := strings.Replace(c.Content, "status: ok", "status: wait", 1)
	hookAt(t, "before-write", func() { writeFile(t, path, outside) })

	next := strings.Replace(c.Content, "status: ok", "status: warn", 1)
	if _, err := a.WriteCard("PBPH-A43", "", next, c.Revision, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("write over an outside edit: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != outside {
		t.Errorf("outside edit overwritten:\n%s", b)
	}
}

// A refused write must not erase an edit someone made to the same file while
// the check ran: the revert is skipped and the caller is told why.
func TestRefusedWriteKeepsOutsideEditMadeDuringCheck(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-A43", "")
	path := filepath.Join(a.root, c.Meta.File)
	outside := c.Content + "\nCatatan dari luar.\n"
	hookAt(t, "before-revert", func() { writeFile(t, path, outside) })

	bad := strings.Replace(c.Content, "status: ok", "status: Terbuka", 1)
	_, err := a.WriteCard("PBPH-A43", "", bad, c.Revision, false)
	if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "left as is") {
		t.Fatalf("refused write over an outside edit: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != outside {
		t.Errorf("outside edit reverted:\n%s", b)
	}
}

// The same guard for a refused delete: a file recreated during the check stays.
func TestRefusedDeleteKeepsFileRecreatedDuringCheck(t *testing.T) {
	a := workspace(t)
	c, _ := a.GetCard("PBPH-T79", "") // depended on by PBPH-T80, so the delete is refused
	path := filepath.Join(a.root, c.Meta.File)
	hookAt(t, "before-revert", func() { writeFile(t, path, c.Content) })

	if _, err := a.DeleteCard("PBPH-T79", "", c.Revision, false); !errors.Is(err, ErrConflict) {
		t.Fatalf("refused delete over a recreated file: %v", err)
	}
	if b, _ := os.ReadFile(path); string(b) != c.Content {
		t.Error("recreated file removed by the revert")
	}
}

func TestOwnerKindFilter(t *testing.T) {
	a := workspace(t)
	// The fixture has 21 cards: 10 owned only by agent (a machine), 10 owned
	// only by people or teams, and PBPH-T90 with both, so 11 match each kind.
	mach, total, err := a.ListCards(Filter{OwnerKind: "machine"})
	if err != nil || total != 11 {
		t.Fatalf("machine: total %d, err %v; want 11", total, err)
	}
	for _, c := range mach {
		if len(c.MachineOwners) == 0 {
			t.Errorf("%s matched machine but has no machine owner", c.ID)
		}
	}
	human, total, err := a.ListCards(Filter{OwnerKind: "human"})
	if err != nil || total != 11 {
		t.Fatalf("human: total %d, err %v; want 11", total, err)
	}
	for _, c := range human {
		if len(c.Owners) == len(c.MachineOwners) {
			t.Errorf("%s matched human but every owner is a machine", c.ID)
		}
	}
	if _, _, err := a.ListCards(Filter{OwnerKind: "robot"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown owner kind: %v", err)
	}
}

func TestMachineOwnersInMeta(t *testing.T) {
	a := workspace(t)
	both, err := a.GetCard("PBPH-T90", "dirjen")
	if err != nil {
		t.Fatal(err)
	}
	if len(both.Meta.Owners) != 2 || len(both.Meta.MachineOwners) != 1 || both.Meta.MachineOwners[0] != "agent" {
		t.Errorf("mixed owners: owners %v, machine_owners %v", both.Meta.Owners, both.Meta.MachineOwners)
	}
	human, err := a.GetCard("PBPH-A43", "")
	if err != nil {
		t.Fatal(err)
	}
	if human.Meta.MachineOwners != nil {
		t.Errorf("human-only card has machine_owners %v", human.Meta.MachineOwners)
	}
}

func TestThemeWithoutMachinesMakesEveryOwnerHuman(t *testing.T) {
	a := workspace(t)
	path := filepath.Join(a.Root(), "themes", "phl.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, strings.ReplaceAll(string(b), "machines: [agent]\n", ""))
	if mach, _, _ := a.ListCards(Filter{OwnerKind: "machine"}); len(mach) != 0 {
		t.Errorf("no machines declared, yet %d cards match machine", len(mach))
	}
	c, err := a.GetCard("PBPH-T90", "dirjen")
	if err != nil {
		t.Fatal(err)
	}
	if c.Meta.MachineOwners != nil {
		t.Errorf("machine_owners = %v without a machines list", c.Meta.MachineOwners)
	}
}

func TestWorkspaceVocabularyListsMachines(t *testing.T) {
	a := workspace(t)
	info, err := a.Workspace()
	if err != nil {
		t.Fatal(err)
	}
	if v := info.Sites[0].Vocabulary; v == nil || len(v.Machines) != 1 || v.Machines[0] != "agent" {
		t.Errorf("vocabulary machines = %+v", info.Sites[0].Vocabulary)
	}
}
