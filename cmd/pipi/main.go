// Command pipi keeps polished HTML pages from Markdown records.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/guide"
	"github.com/zkrhm/pipi/internal/render"
	"github.com/zkrhm/pipi/internal/ws"
)

// Exit codes from the spec.
const (
	exitOK      = 0
	exitInvalid = 1
	exitUsage   = 2
)

const usage = `usage:
  pipi check [project] [--json]
  pipi render <project> [-o dir] [--json]
  pipi serve [root] [--port 8080] [--host 127.0.0.1] [--public-host <name>]... [--transcripts <dir>[,<dir>]]
  pipi rpc   [workspace] [--port 8090] [--host <tailnet addr>] [--insecure-bind-any]
  pipi guide
`

func main() {
	wd, _ := os.Getwd()
	os.Exit(run(os.Args[1:], wd, os.Stdout, os.Stderr))
}

type opts struct {
	json        bool
	out         string
	port        string
	host        string
	bindAny     bool
	publicHosts []string
	transcripts []string
	args        []string
}

func parseArgs(in []string) (opts, error) {
	// port and host stay empty here: each command picks its own default.
	var o opts
	for i := 0; i < len(in); i++ {
		a := in[i]
		switch {
		case a == "--port" || a == "--host":
			if i+1 == len(in) {
				return o, fmt.Errorf("%s needs a value", a)
			}
			i++
			if a == "--port" {
				o.port = in[i]
			} else {
				o.host = in[i]
			}
		case a == "--json" || a == "-json":
			o.json = true
		case a == "--insecure-bind-any":
			o.bindAny = true
		case a == "--public-host":
			if i+1 == len(in) {
				return o, fmt.Errorf("%s needs a name", a)
			}
			i++
			o.publicHosts = append(o.publicHosts, in[i])
		case a == "--transcripts":
			if i+1 == len(in) {
				return o, fmt.Errorf("%s needs a folder", a)
			}
			i++
			for _, d := range strings.Split(in[i], ",") {
				if d != "" {
					o.transcripts = append(o.transcripts, d)
				}
			}
		case a == "-o" || a == "--out":
			if i+1 == len(in) {
				return o, fmt.Errorf("%s needs a directory", a)
			}
			i++
			o.out = in[i]
		case strings.HasPrefix(a, "-o=") || strings.HasPrefix(a, "--out="):
			_, o.out, _ = strings.Cut(a, "=")
		case strings.HasPrefix(a, "-"):
			return o, fmt.Errorf("unknown flag %s", a)
		default:
			o.args = append(o.args, a)
		}
	}
	return o, nil
}

func run(argv []string, wd string, stdout, stderr io.Writer) int {
	if len(argv) == 0 {
		fmt.Fprint(stderr, usage)
		return exitUsage
	}
	cmd := argv[0]
	o, err := parseArgs(argv[1:])
	if err != nil {
		fmt.Fprintf(stderr, "pipi %s: %v\n%s", cmd, err, usage)
		return exitUsage
	}
	switch cmd {
	case "guide":
		if len(argv) != 1 {
			fmt.Fprint(stderr, usage)
			return exitUsage
		}
		fmt.Fprint(stdout, guide.Cards)
		return exitOK
	case "check":
		if len(o.args) > 1 || o.out != "" {
			fmt.Fprint(stderr, usage)
			return exitUsage
		}
	case "render":
		if len(o.args) != 1 {
			fmt.Fprint(stderr, usage)
			return exitUsage
		}
	case "serve", "rpc":
		if len(o.args) > 1 || o.out != "" || o.json {
			fmt.Fprint(stderr, usage)
			return exitUsage
		}
		if len(o.publicHosts) > 0 && cmd != "serve" {
			fmt.Fprintf(stderr, "pipi %s: --public-host is only for pipi serve\n%s", cmd, usage)
			return exitUsage
		}
		if len(o.transcripts) > 0 && cmd != "serve" {
			fmt.Fprintf(stderr, "pipi %s: --transcripts is only for pipi serve\n%s", cmd, usage)
			return exitUsage
		}
		if o.bindAny && cmd != "rpc" {
			fmt.Fprintf(stderr, "pipi %s: --insecure-bind-any is only for pipi rpc\n%s", cmd, usage)
			return exitUsage
		}
		if cmd == "rpc" {
			root, err := rpcRoot(o.args, wd)
			if err != nil {
				fmt.Fprintf(stderr, "pipi: %v\n", err)
				return exitUsage
			}
			return serveRPC(root, o.host, orElse(o.port, "8090"), o.bindAny, stdout, stderr)
		}
		root, only, err := serveTarget(wd, o.args)
		if err != nil {
			fmt.Fprintf(stderr, "pipi: %v\n", err)
			return exitUsage
		}
		return serve(root, only, net.JoinHostPort(orElse(o.host, "127.0.0.1"), orElse(o.port, "8080")), o.publicHosts, o.transcripts, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "pipi: unknown command %q\n%s", cmd, usage)
		return exitUsage
	}

	dirs, alias, err := workspacesFor(wd, o.args)
	if err != nil {
		fmt.Fprintf(stderr, "pipi: %v\n", err)
		return exitUsage
	}
	if cmd == "render" && alias == "" {
		fmt.Fprintf(stderr, "pipi: render needs a project name\n%s", usage)
		return exitUsage
	}
	var all []*ws.Workspace
	var diags diag.List
	for _, dir := range dirs {
		w, ds := ws.Load(dir)
		if len(dirs) > 1 {
			// Several workspaces: name each problem by its workspace folder.
			for i := range ds {
				ds[i].File = filepath.Base(dir) + "/" + ds[i].File
			}
		}
		all = append(all, w)
		diags = append(diags, ds...)
	}
	diags.Sort()

	var site *ws.Site
	if alias != "" {
		for _, s := range all[0].Sites {
			if s.Alias == alias {
				site = s
			}
		}
		if site == nil && diags.Errors() == 0 {
			fmt.Fprintf(stderr, "pipi: no project %q in workspace.yaml\n", alias)
			return exitUsage
		}
	}
	if site != nil {
		diags = onlySite(diags, all[0].Root, site)
	}

	if cmd == "check" || diags.Errors() > 0 {
		return report(stdout, o.json, diags, nil, summary(all), true)
	}

	if site == nil {
		fmt.Fprintf(stderr, "pipi: no project %q in workspace.yaml\n", alias)
		return exitUsage
	}
	outDir := filepath.Join(site.Dir, "out")
	if o.out != "" {
		outDir = o.out
		if !filepath.IsAbs(outDir) {
			outDir = filepath.Join(wd, outDir)
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(stderr, "pipi: %v\n", err)
		return exitInvalid
	}
	var files []string
	for _, p := range site.Pages {
		html, err := render.Page(p, render.Options{})
		if err != nil {
			fmt.Fprintf(stderr, "pipi: render %s: %v\n", p.File, err)
			return exitInvalid
		}
		f := filepath.Join(outDir, p.Name+".html")
		if err := os.WriteFile(f, html, 0o644); err != nil {
			fmt.Fprintf(stderr, "pipi: %v\n", err)
			return exitInvalid
		}
		if r, err := filepath.Rel(wd, f); err == nil && !strings.HasPrefix(r, "..") {
			f = r
		}
		files = append(files, filepath.ToSlash(f))
	}
	// Pictures the pages link as img/<name> sit beside them in out/img/.
	if names := site.ImageNames(all[0].Root); len(names) > 0 {
		imgDir := filepath.Join(outDir, ws.ImageDir)
		if err := os.MkdirAll(imgDir, 0o755); err != nil {
			fmt.Fprintf(stderr, "pipi: %v\n", err)
			return exitInvalid
		}
		for _, n := range names {
			b, err := os.ReadFile(site.ImagePath(n))
			if err == nil {
				err = os.WriteFile(filepath.Join(imgDir, n), b, 0o644)
			}
			if err != nil {
				fmt.Fprintf(stderr, "pipi: %v\n", err)
				return exitInvalid
			}
		}
	}
	return report(stdout, o.json, diags, files, "", false)
}

// rpcRoot is the one workspace pipi rpc serves: the path given, else the
// nearest workspace above the working directory.
func rpcRoot(args []string, wd string) (string, error) {
	if len(args) == 1 {
		dir := args[0]
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(wd, dir)
		}
		return ws.Find(dir)
	}
	return ws.Find(wd)
}

func orElse(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

// onlySite keeps diagnostics for files inside site, plus workspace-level ones.
func onlySite(diags diag.List, root string, site *ws.Site) diag.List {
	prefix := sitePrefix(root, site)
	var out diag.List
	for _, d := range diags {
		if strings.HasPrefix(d.File, prefix) || !strings.Contains(d.File, "/") || strings.HasPrefix(d.File, "themes/") {
			out = append(out, d)
		}
	}
	return out
}

func summary(all []*ws.Workspace) string {
	projects, pages, cards := 0, 0, 0
	for _, w := range all {
		projects += len(w.Sites)
		for _, s := range w.Sites {
			pages += len(s.Pages)
			for _, p := range s.Pages {
				cards += len(p.Cards)
			}
		}
	}
	return fmt.Sprintf("ok: %d projects, %d pages, %d cards", projects, pages, cards)
}

// report prints the diagnostics and returns the exit code. Errors always fail. With
// warnFails (pipi check) any diagnostic fails, so a warning is still a visible result.
func report(stdout io.Writer, asJSON bool, diags diag.List, files []string, okLine string, warnFails bool) int {
	code := exitOK
	if diags.Errors() > 0 || warnFails && len(diags) > 0 {
		code = exitInvalid
	}
	if asJSON {
		if diags == nil {
			diags = diag.List{}
		}
		out := struct {
			OK          bool      `json:"ok"`
			Files       []string  `json:"files,omitempty"`
			Diagnostics diag.List `json:"diagnostics"`
		}{code == exitOK, files, diags}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		_ = enc.Encode(out)
		return code
	}
	for _, d := range diags {
		fmt.Fprintln(stdout, d.String())
	}
	for _, f := range files {
		fmt.Fprintln(stdout, f)
	}
	if code == exitOK && okLine != "" && len(diags) == 0 {
		fmt.Fprintln(stdout, okLine)
	}
	return code
}

// pipiRoot is ~/.pipi, the folder of workspace folders used outside any workspace.
func pipiRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".pipi"), nil
}

// workspacesFor picks what check and render work on. Inside a workspace that is
// the nearest one, and an argument names a project in it. Outside one, ~/.pipi
// holds workspace folders: check covers all of them, and a project is named
// <workspace>/<project>.
func workspacesFor(wd string, args []string) (dirs []string, project string, err error) {
	arg := ""
	if len(args) == 1 {
		arg = strings.TrimSuffix(args[0], "/") // tab completion adds a trailing slash
	}
	if dir, err := ws.Find(wd); err == nil {
		return []string{dir}, arg, nil
	}
	root, rerr := pipiRoot()
	if rerr != nil {
		return nil, "", rerr
	}
	found := ws.Workspaces(root)
	if len(found) == 0 {
		return nil, "", fmt.Errorf("no workspace.yaml in this directory or any parent, and no workspace folders in ~/.pipi")
	}
	if len(args) == 0 {
		return found, "", nil
	}
	name, project, ok := strings.Cut(arg, "/")
	if !ok || project == "" {
		return nil, "", errors.New("outside a workspace, name the project as <workspace>/<project>")
	}
	for _, dir := range found {
		if filepath.Base(dir) == name {
			return []string{dir}, project, nil
		}
	}
	return nil, "", fmt.Errorf("no workspace %q in ~/.pipi", name)
}

// serveTarget is the folder of workspace folders to serve, and the one workspace
// to show when the argument is a workspace folder itself. The default is ~/.pipi.
func serveTarget(wd string, args []string) (root, only string, err error) {
	dir := ""
	if len(args) == 1 {
		dir = args[0]
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(wd, dir)
		}
	} else if dir, err = pipiRoot(); err != nil {
		return "", "", err
	}
	dir = filepath.Clean(dir)
	if _, err := os.Stat(filepath.Join(dir, "workspace.yaml")); err == nil {
		return filepath.Dir(dir), filepath.Base(dir), nil
	}
	if len(ws.Workspaces(dir)) == 0 {
		return "", "", fmt.Errorf("no workspace folders in %s", dir)
	}
	return dir, "", nil
}
