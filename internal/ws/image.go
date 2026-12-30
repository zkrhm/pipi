package ws

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/yuin/goldmark/ast"

	"github.com/zkrhm/pipi/internal/diag"
)

// ImageDir is the folder under a project's items/ that holds the pictures a card
// or page links as ![alt](img/<name>).
const ImageDir = "img"

// ImageTypes maps the picture extensions pipi serves to their media types.
var ImageTypes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".webp": "image/webp",
	".gif":  "image/gif",
	".svg":  "image/svg+xml",
}

// imageRef is a picture link in a card or page body: its destination and file line.
type imageRef struct {
	dest string
	line int
}

// imageDest strips the "./" and "img/" prefixes of a Markdown image destination.
// ok is false for any other destination.
func imageDest(dest string) (string, bool) {
	return strings.CutPrefix(strings.TrimPrefix(dest, "./"), ImageDir+"/")
}

// validImageName reports whether name is a plain file name of a served picture type.
func validImageName(name string) bool {
	if name == "" || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return false
	}
	_, ok := ImageTypes[strings.ToLower(filepath.Ext(name))]
	return ok
}

// ImageName returns the picture file name that a Markdown image destination
// names: img/<name> (or ./img/<name>), with the destination's %XX escapes decoded.
func ImageName(dest string) (string, bool) {
	esc, ok := imageDest(dest)
	if !ok {
		return "", false
	}
	name, err := url.PathUnescape(esc)
	if err != nil || !validImageName(name) {
		return "", false
	}
	return name, true
}

// ImagePath is where a project keeps the picture called name: items/img/<name>.
func (s *Site) ImagePath(name string) string {
	return filepath.Join(s.Dir, "items", ImageDir, name)
}

// ImageFile returns the real path of the picture name in the project's image
// folder. ok is false when name is not a served picture, the file is missing or
// not a regular file, or its real path, after following symlinks, is not under
// the workspace root.
func (s *Site) ImageFile(root, name string) (string, bool) {
	if !validImageName(name) {
		return "", false
	}
	file, err := filepath.EvalSymlinks(s.ImagePath(name))
	base, baseErr := filepath.EvalSymlinks(root)
	if err != nil || baseErr != nil || !strings.HasPrefix(file, base+string(filepath.Separator)) {
		return "", false
	}
	if fi, err := os.Stat(file); err != nil || !fi.Mode().IsRegular() {
		return "", false
	}
	return file, true
}

// ImageNames lists the served pictures in the project's image folder, sorted.
func (s *Site) ImageNames(root string) []string {
	entries, _ := os.ReadDir(filepath.Join(s.Dir, "items", ImageDir))
	var out []string
	for _, e := range entries {
		if _, ok := s.ImageFile(root, e.Name()); ok {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// imageLinks collects the picture links under root: destinations that start img/,
// with the line of the block that holds each.
func imageLinks(root ast.Node, d *doc) []imageRef {
	var out []imageRef
	line := d.base
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if n.Type() == ast.TypeBlock && n.Lines().Len() > 0 {
			line = d.line(n.Lines().At(0).Start)
		}
		if img, ok := n.(*ast.Image); ok && isImageDest(string(img.Destination)) {
			out = append(out, imageRef{dest: string(img.Destination), line: line})
		}
		return ast.WalkContinue, nil
	})
	return out
}

func isImageDest(dest string) bool {
	_, ok := imageDest(dest)
	return ok
}

// checkImages reports each picture link in the site that does not resolve to a
// served file in its image folder.
func checkImages(root string, s *Site, diags *diag.List) {
	for _, p := range s.Pages {
		checkRefs(root, s, p.File, "", p.images, diags)
		for _, c := range p.Cards {
			checkRefs(root, s, c.File, c.ID, c.images, diags)
		}
	}
}

func checkRefs(root string, s *Site, file, card string, refs []imageRef, diags *diag.List) {
	for _, r := range refs {
		name, ok := ImageName(r.dest)
		if ok {
			if _, ok := s.ImageFile(root, name); ok {
				continue
			}
		}
		d := diag.D{Code: diag.MissingFile, File: file, Line: r.line, Card: card, Field: "image", Value: r.dest,
			Message: fmt.Sprintf("image %q is not a picture in %s", r.dest, filepath.ToSlash(filepath.Join("items", ImageDir))),
			Hint:    "put the file in items/img/ as png, jpg, webp, gif or svg, and link it as img/<name>"}
		if fi, err := os.Stat(s.ImagePath(name)); ok && err == nil && fi.Mode().IsRegular() {
			d.Message = fmt.Sprintf("image %q links a file outside the workspace", r.dest)
			d.Hint = "copy the picture into items/img/ instead of linking it"
		}
		diags.Add(d)
	}
}
