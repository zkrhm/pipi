package render

import (
	"context"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"sync"

	"oss.terrastruct.com/d2/d2graph"
	"oss.terrastruct.com/d2/d2layouts/d2dagrelayout"
	"oss.terrastruct.com/d2/d2lib"
	"oss.terrastruct.com/d2/d2renderers/d2svg"
	"oss.terrastruct.com/d2/lib/log"
	"oss.terrastruct.com/d2/lib/textmeasure"

	"github.com/zkrhm/pipi/internal/ws"
)

// d2 themes for the two renders: Neutral Default in light, Dark Mauve in dark.
// Both SVGs are in the page and CSS shows the one matching the page theme, so
// the reader's light/dark toggle works (d2's own dark mode follows only the OS).
const (
	d2Light int64 = 0
	d2Dark  int64 = 200
)

var (
	d2RulerOnce sync.Once
	d2Ruler     *textmeasure.Ruler
	d2RulerErr  error
)

// d2 renders a ```d2 block as two inline SVGs, light and dark. Each render
// gets its own salt so the two diagrams' CSS classes never collide: SVG <style>
// in an HTML page applies to the whole document.
func (r *pageRenderer) d2(b ws.D2) template.HTML {
	light, err := d2SVG(b.Src, d2Light, "light")
	if err == nil {
		var dark []byte
		if dark, err = d2SVG(b.Src, d2Dark, "dark"); err == nil {
			return r.exec("d2", map[string]any{
				"Light": template.HTML(light), "Dark": template.HTML(dark), "Caption": b.Caption})
		}
	}
	if r.err == nil {
		r.err = fmt.Errorf("d2 block: %w", err)
	}
	return ""
}

func d2SVG(src string, theme int64, salt string) ([]byte, error) {
	d2RulerOnce.Do(func() { d2Ruler, d2RulerErr = textmeasure.NewRuler() })
	if d2RulerErr != nil {
		return nil, d2RulerErr
	}
	// Scale 1 gives the SVG its natural pixel size, so text is the same size in
	// every diagram; CSS (max-width:100%) only shrinks diagrams wider than the
	// column. Unset, d2 stretches each diagram to the full width.
	pad, noXML, omit, scale := int64(8), true, true, 1.0
	ro := &d2svg.RenderOpts{Pad: &pad, ThemeID: &theme, NoXMLTag: &noXML, OmitVersion: &omit,
		Salt: &salt, Scale: &scale}
	co := &d2lib.CompileOptions{
		Ruler: d2Ruler,
		LayoutResolver: func(string) (d2graph.LayoutGraph, error) {
			return d2dagrelayout.DefaultLayout, nil
		},
	}
	// d2 logs layout chatter through the context logger; keep stdout clean.
	ctx := log.With(context.Background(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	diagram, _, err := d2lib.Compile(ctx, src, co, ro)
	if err != nil {
		return nil, err
	}
	return d2svg.Render(diagram, ro)
}
