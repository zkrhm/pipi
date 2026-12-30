package ws

// SplitFrontmatter returns the YAML frontmatter and the Markdown body of a
// record. ok is false when the file does not start with a `---` block, in
// which case body is the whole input.
func SplitFrontmatter(b []byte) (fm, body []byte, ok bool) {
	fm, body, _, ok = splitFrontmatter(b)
	return fm, body, ok
}
