package ws

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// theme is a minimal valid theme whose one status label names its source.
func theme(label string) string {
	return "statuses: {ok: {symbol: \"✓\", label: " + label + "}}\nsystems: {}\ntypes: {}\nowners: []\nfields: {}\n"
}

// A workspace's own themes/ shadows the shared themes/ beside it.
func TestThemeLookupPrefersWorkspace(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "themes", "t.yaml"), theme("Shared"))
	writeFile(t, filepath.Join(root, "ws", "workspace.yaml"), "sites:\n  p: {path: ./p}\n")
	writeFile(t, filepath.Join(root, "ws", "p", "site.yaml"), "title: P\ntheme: t\npages: []\n")
	ws := filepath.Join(root, "ws")

	w, diags := Load(ws)
	if len(diags) != 0 || len(w.Sites) != 1 || w.Sites[0].Theme.Statuses[0].Label != "Shared" {
		t.Fatalf("shared theme: diags %v", diags)
	}
	writeFile(t, filepath.Join(ws, "themes", "t.yaml"), theme("Local"))
	w, _ = Load(ws)
	if len(w.Sites) != 1 || w.Sites[0].Theme.Statuses[0].Label != "Local" {
		t.Fatal("workspace theme does not shadow the shared one")
	}
}

// Workspaces lists the folders holding workspace.yaml, by name.
func TestWorkspacesListsFolders(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "zeta", "workspace.yaml"), "sites: {}\n")
	writeFile(t, filepath.Join(root, "alpha", "workspace.yaml"), "sites: {}\n")
	writeFile(t, filepath.Join(root, "themes", "t.yaml"), theme("Shared"))
	writeFile(t, filepath.Join(root, "notes.txt"), "not a workspace")
	got := Workspaces(root)
	if len(got) != 2 || filepath.Base(got[0]) != "alpha" || filepath.Base(got[1]) != "zeta" {
		t.Fatalf("Workspaces = %v", got)
	}
}
