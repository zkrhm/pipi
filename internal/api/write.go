package api

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/ws"
)

// Result is the outcome of a mutation. OK is false when the write was refused
// and reverted, which is an answer, not a transport error: Introduced says what
// broke and Diagnostics is the state of the workspace afterwards.
type Result struct {
	OK          bool      `json:"ok"`
	File        string    `json:"file"`
	Revision    string    `json:"revision,omitempty"`
	Introduced  diag.List `json:"introduced,omitempty"`
	Diagnostics diag.List `json:"diagnostics,omitempty"`
	Reverted    bool      `json:"reverted"`
}

// existPolicy says what the target file must look like before the write.
type existPolicy int

const (
	// mustExist is an overwrite, a delete or a patch: the file must be there
	// and the caller must say which revision it is replacing.
	mustExist existPolicy = iota
	// mustNotExist is a create.
	mustNotExist
	// replaceOrCreate is a create that may overwrite: an existing file needs a
	// revision, a new one needs none.
	replaceOrCreate
)

// testHook, when set, runs at the two points where an edit made outside the
// process could land: "before-write", after the pre-write load, and
// "before-revert", after the post-write load. Tests use it to make such an edit
// deterministic. It is nil in production.
var testHook func(stage string)

// apply is the one write path: check preconditions, reload to learn the errors
// the workspace already had, write atomically, reload again and revert when the
// write introduced an error. The file is re-read before the write and before a
// revert, so an edit made outside the process (an editor, git, a script) is
// never overwritten: the in-process mutex does not cover those.
func (a *API) apply(rel string, content []byte, expectRev string, force bool, policy existPolicy) (*Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	path, err := a.abs(rel)
	if err != nil {
		return nil, err
	}
	old, readErr := os.ReadFile(path)
	existed := readErr == nil
	needRev := fmt.Errorf("%w: revision is required: read %s first and pass back its revision", ErrInvalid, rel)

	switch policy {
	case mustExist:
		if expectRev == "" {
			return nil, needRev
		}
		if !existed {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, rel)
		}
	case mustNotExist:
		if existed {
			return nil, fmt.Errorf("%w: %s", ErrExists, rel)
		}
	case replaceOrCreate:
		// An empty revision creates a new file; a revision sent for a file that
		// is gone is a conflict, not a create.
		if existed && expectRev == "" {
			return nil, needRev
		}
	}
	if expectRev != "" {
		if cur := Revision(old); cur != expectRev {
			if !existed {
				return nil, fmt.Errorf("%w: %s no longer exists", ErrConflict, rel)
			}
			return nil, fmt.Errorf("%w: %s is at revision %s, not %s", ErrConflict, rel, cur, expectRev)
		}
	}

	_, pre := a.load()

	if testHook != nil {
		testHook("before-write")
	}
	if !sameFile(path, old, existed) {
		return nil, fmt.Errorf("%w: %s was changed outside pipi after it was read; nothing written", ErrConflict, rel)
	}
	if content == nil {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	} else {
		if err := writeAtomic(path, content); err != nil {
			return nil, err
		}
	}

	_, post := a.load()
	if bad := introduced(pre, post); len(bad) > 0 && !force {
		if testHook != nil {
			testHook("before-revert")
		}
		// Revert only what this call wrote. If someone changed the file since,
		// their edit stays.
		if !sameFile(path, content, content != nil) {
			return nil, fmt.Errorf("%w: write refused by check, and %s has since been changed by someone else; left as is", ErrConflict, rel)
		}
		if existed {
			err = writeAtomic(path, old)
		} else {
			err = os.Remove(path)
			if os.IsNotExist(err) {
				err = nil
			}
		}
		if err != nil {
			return nil, fmt.Errorf("write refused and could not be reverted: %w", err)
		}
		_, after := a.load()
		return &Result{File: rel, Reverted: true, Introduced: bad, Diagnostics: after}, nil
	}
	r := &Result{OK: true, File: rel, Diagnostics: post}
	if content != nil {
		r.Revision = Revision(content)
	}
	return r, nil
}

// sameFile reports whether path still holds want, or is still absent when
// wantExists is false.
func sameFile(path string, want []byte, wantExists bool) bool {
	cur, err := os.ReadFile(path)
	if !wantExists {
		return os.IsNotExist(err)
	}
	return err == nil && bytes.Equal(cur, want)
}

// writeAtomic writes through a temp file in the same directory, so a reader
// never sees a half-written record. The temp name does not end in .md, so the
// loader cannot pick it up as a card while it exists.
func writeAtomic(path string, content []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".pipi-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(content); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// diagKey identifies a diagnostic for set comparison.
func diagKey(d diag.D) string {
	return strings.Join([]string{d.Code, string(d.Level), d.File, strconv.Itoa(d.Line), d.Field, d.Value, d.Message}, "\x00")
}

// introduced returns the errors in post that post has more of than pre, so a
// write is judged only on the problems it adds, never on ones already there.
func introduced(pre, post diag.List) diag.List {
	have := map[string]int{}
	for _, d := range pre {
		if d.Level == diag.Error {
			have[diagKey(d)]++
		}
	}
	var out diag.List
	for _, d := range post {
		if d.Level != diag.Error {
			continue
		}
		k := diagKey(d)
		if have[k] > 0 {
			have[k]--
			continue
		}
		out = append(out, d)
	}
	return out
}

// ---------- card and page mutations ----------

// WriteCard replaces the whole file of an existing card. The revision is
// required: the write fails unless the file still matches it.
func (a *API) WriteCard(id, site, content, revision string, force bool) (*Result, error) {
	w, _ := a.load()
	_, _, c, err := findCard(w, id, site)
	if err != nil {
		return nil, err
	}
	if err := checkFrontmatterID(content, c.ID); err != nil {
		return nil, err
	}
	return a.apply(c.File, normalize(content), revision, force, mustExist)
}

// CreateCard adds a new card to a page's items folder. The file is named after
// the id, which is also where the loader expects to find it. Overwrite replaces
// an existing file only when revision is the one the caller read.
func (a *API) CreateCard(site, page, id, content, revision string, overwrite, force bool) (*Result, error) {
	if !idRe.MatchString(id) {
		return nil, fmt.Errorf("%w: card id %q may hold only letters, digits, dot, dash and underscore", ErrInvalid, id)
	}
	if strings.TrimSpace(content) == "" {
		return nil, fmt.Errorf("%w: content is empty", ErrInvalid)
	}
	w, _ := a.load()
	s, p, err := findPage(w, site, page)
	if err != nil {
		return nil, err
	}
	if err := checkFrontmatterID(content, id); err != nil {
		return nil, err
	}
	rel, err := a.itemsRel(s, p, id)
	if err != nil {
		return nil, err
	}
	policy := mustNotExist
	if overwrite {
		policy = replaceOrCreate
	}
	return a.apply(rel, normalize(content), revision, force, policy)
}

// itemsRel is the workspace-relative path of a card file: <site>/<page>/items,
// or <site>/items for the index page, as the loader resolves them.
func (a *API) itemsRel(s *ws.Site, p *ws.Page, id string) (string, error) {
	dir := filepath.Join(s.Dir, p.Name, "items")
	if p.Name == "index" {
		dir = filepath.Join(s.Dir, "items")
	}
	rel, err := filepath.Rel(a.root, filepath.Join(dir, id+".md"))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return filepath.ToSlash(rel), nil
}

// DeleteCard removes a card file, given the revision the caller read. Deleting a
// card others point at introduces broken_ref errors, so it is reverted unless
// force is set.
func (a *API) DeleteCard(id, site, revision string, force bool) (*Result, error) {
	w, _ := a.load()
	_, _, c, err := findCard(w, id, site)
	if err != nil {
		return nil, err
	}
	return a.apply(c.File, nil, revision, force, mustExist)
}

// WritePage replaces a page file. The revision is required, as for WriteCard.
func (a *API) WritePage(site, page, content, revision string, force bool) (*Result, error) {
	w, _ := a.load()
	_, p, err := findPage(w, site, page)
	if err != nil {
		return nil, err
	}
	return a.apply(p.File, normalize(content), revision, force, mustExist)
}

// checkFrontmatterID refuses content whose frontmatter names a different card,
// which would otherwise write one card's text into another's file.
func checkFrontmatterID(content, want string) error {
	fm, _, ok := ws.SplitFrontmatter([]byte(content))
	if !ok {
		return fmt.Errorf("%w: content has no --- frontmatter block", ErrInvalid)
	}
	for _, line := range strings.Split(string(fm), "\n") {
		rest, found := cutKey(line, "id")
		if !found {
			continue
		}
		got := strings.Trim(strings.TrimSpace(rest), `"'`)
		if got != "" && !strings.EqualFold(got, want) {
			return fmt.Errorf("%w: content declares id %q but the target card is %q", ErrInvalid, got, want)
		}
		return nil
	}
	return nil
}

// cutKey matches a top-level `key:` line and returns what follows it.
func cutKey(line, key string) (string, bool) {
	if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
		return "", false
	}
	rest, ok := strings.CutPrefix(line, key+":")
	return rest, ok
}

// normalize keeps files newline-terminated, the way the fixtures are written.
func normalize(content string) []byte {
	s := strings.ReplaceAll(content, "\r\n", "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return []byte(s)
}
