package ws

import (
	"errors"
	"regexp"
	"strings"

	"oss.terrastruct.com/d2/d2compiler"
	"oss.terrastruct.com/d2/d2parser"

	"github.com/zkrhm/pipi/internal/diag"
)

// d2Pos is the "path:line:col: " prefix d2 puts on every error message; the
// diagnostic carries the line itself, so the prefix is dropped.
var d2Pos = regexp.MustCompile(`^(?:[^:\s]*:)?\d+:\d+: `)

// d2 reads a ```d2 block. It compiles the source (parse and graph checks, no
// layout) so a syntax error is a check diagnostic on its own line, not a
// render failure. The rest of the fence line is the caption.
func (d *doc) d2(caption string, body []byte, fence int) Block {
	src := string(body)
	if strings.TrimSpace(src) == "" {
		d.add(diag.D{Code: diag.Schema, Line: fence, Field: "d2", Message: "d2 block is empty",
			Hint: "write the diagram in d2, e.g. a -> b: label"})
		return nil
	}
	_, _, err := d2compiler.Compile("", strings.NewReader(src), nil)
	if err == nil {
		return D2{Caption: caption, Src: src}
	}
	var pe *d2parser.ParseError
	if !errors.As(err, &pe) || len(pe.Errors) == 0 {
		d.add(diag.D{Code: diag.Schema, Line: fence, Field: "d2", Message: "d2: " + err.Error()})
		return nil
	}
	for _, e := range pe.Errors {
		d.add(diag.D{Code: diag.Schema, Line: fence + 1 + e.Range.Start.Line, Field: "d2",
			Message: "d2: " + d2Pos.ReplaceAllString(e.Message, "")})
	}
	return nil
}
