package ws

import (
	"bytes"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Ref is a `[[target]]` or `[[target|text]]` reference. Resolution happens at
// render time; this build resolves only cards on the same page.
type Ref struct {
	ast.BaseInline
	Target string
	Label  string // empty: render as a chip
}

var KindRef = ast.NewNodeKind("Ref")

func (n *Ref) Kind() ast.NodeKind { return KindRef }

func (n *Ref) Dump(src []byte, level int) {
	ast.DumpHelper(n, src, level, map[string]string{"Target": n.Target, "Label": n.Label}, nil)
}

type refParser struct{}

func (refParser) Trigger() []byte { return []byte{'['} }

func (refParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, _ := block.PeekLine()
	if !bytes.HasPrefix(line, []byte("[[")) {
		return nil
	}
	end := bytes.Index(line, []byte("]]"))
	if end < 3 {
		return nil
	}
	body := line[2:end]
	if bytes.ContainsAny(body, "[]\n") {
		return nil
	}
	target, txt, _ := bytes.Cut(body, []byte("|"))
	block.Advance(end + 2)
	return &Ref{Target: string(bytes.TrimSpace(target)), Label: string(bytes.TrimSpace(txt))}
}

// refPriority runs before goldmark's link parser (200), which also triggers on '['.
const refPriority = 199

var refParserOpt = parser.WithInlineParsers(util.Prioritized(refParser{}, refPriority))
