package render

import (
	"strings"
	"testing"

	"github.com/zkrhm/pipi/internal/ws"
)

// A page with no palette gets the base stylesheet and nothing after it; a page
// with one gets the palette's surfaces and chrome rules after the base.
func TestPaletteOnlyWhenSet(t *testing.T) {
	p := pbph(t)
	p.Site.Palette = ""
	plain, err := Page(p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plain), "<style>"+css+"</style>") {
		t.Error("page without palette: stylesheet is not the base stylesheet alone")
	}

	p.Site.Palette = "indigo"
	coloured, err := Page(p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := "<style>" + css + paletteCSS("indigo") + "</style>"
	if !strings.Contains(string(coloured), want) {
		t.Error("page with palette: stylesheet does not end with the palette override")
	}
	if !strings.Contains(paletteCSS("indigo"), "--nav:"+ws.Palettes["indigo"].Light.Nav) {
		t.Error("palette override lacks the side nav surface")
	}
}
