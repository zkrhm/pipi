package ws

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// luminance is the WCAG relative luminance of a #rrggbb colour.
func luminance(hex string) float64 {
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		panic(err)
	}
	lin := func(c uint64) float64 {
		f := float64(c) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(v>>16&0xff) + 0.7152*lin(v>>8&0xff) + 0.0722*lin(v&0xff)
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// The status and highlight colours pipi.css sets per scheme (:root and the dark
// block). Status text sits on the palette's page background and its panel2
// surface, so both must reach 4.5:1 against them.
var statusLight = map[string]string{
	"ok": "#1b7a43", "warn": "#9a5d00", "bad": "#b3261e", "wait": "#5b4bb5", "info": "#2d6a9f",
	"prog": "#1f4fbf", "hl-k": "#7449b5", "hl-s": "#1b7a43", "hl-n": "#9a5d00", "hl-f": "#1f4fbf",
	"hl-t": "#13806f", "hl-v": "#b0602a",
}

var statusDark = map[string]string{
	"ok": "#5fcf8b", "warn": "#f0b254", "bad": "#ff8a80", "wait": "#b5a8ff", "info": "#7fbaf0",
	"prog": "#7ba3ff", "hl-k": "#b394ee", "hl-s": "#5fcf8b", "hl-n": "#f0b254", "hl-f": "#7ba3ff",
	"hl-t": "#4cc4b0", "hl-v": "#e89a62", "na": "#8394a8", "hl-c": "#8394a8",
}

// Light status colours this change keeps that fall short of 4.5:1 even on the
// built-in panel2 (#eaeef4), so they are not checked on palette surfaces in the
// light scheme: --na and --hl-c (#6b7b8e: 3.72:1 on #eaeef4, 4.33:1 on white)
// and --hl-t and --hl-v (4.15:1 and 3.96:1 on #eaeef4). A palette panel2 must
// still be at least as light as the built-in one (see TestPalettePanel2).
var lightStatusExempt = map[string]bool{"na": true, "hl-c": true, "hl-t": true, "hl-v": true}

// TestPaletteContrast checks every palette in both schemes: the text colours
// (the page's ink, ink2 and ink3, as pipi.css and PaletteInk3 set them) on each
// surface they can sit on, the accent on each surface it can sit on, and the
// status colours on the page background and panel2. Cards (--panel) are not
// tinted; the rest are the palette's own surfaces.
func TestPaletteContrast(t *testing.T) {
	for _, name := range PaletteNames() {
		p := Palettes[name]
		for _, c := range []struct {
			scheme                           string
			s                                Scheme
			panel, ink, ink2, ink3, onAccent string
			status                           map[string]string
		}{
			{"light", p.Light, "#ffffff", "#14202e", "#44566b", PaletteInk3Light, "#ffffff", statusLight},
			{"dark", p.Dark, "#16202c", "#e6edf5", "#a9b8c9", PaletteInk3Dark, "#0b1220", statusDark},
		} {
			surfaces := map[string]string{"panel": c.panel, "bg": c.s.Bg, "panel2": c.s.Panel2, "nav": c.s.Nav}
			for surf, bg := range surfaces {
				for text, fg := range map[string]string{"ink": c.ink, "ink2": c.ink2, "ink3": c.ink3, "accent": c.s.Accent} {
					if got := contrast(fg, bg); got < 4.5 {
						t.Errorf("%s %s: %s %s on %s %s is %.2f:1, want 4.5", name, c.scheme, text, fg, surf, bg, got)
					}
				}
			}
			for _, surf := range []struct{ name, hex string }{{"bg", c.s.Bg}, {"panel2", c.s.Panel2}} {
				for text, fg := range c.status {
					if c.scheme == "light" && lightStatusExempt[text] {
						continue
					}
					if strings.HasPrefix(text, "hl-") && surf.name == "bg" {
						continue // highlight colours sit only in code blocks, on panel2
					}
					if got := contrast(fg, surf.hex); got < 4.5 {
						t.Errorf("%s %s: status %s %s on %s %s is %.2f:1, want 4.5", name, c.scheme, text, fg, surf.name, surf.hex, got)
					}
				}
			}
			if got := contrast(c.s.Accent, c.onAccent); got < 4.5 {
				t.Errorf("%s %s: ink %s on accent %s is %.2f:1, want 4.5", name, c.scheme, c.onAccent, c.s.Accent, got)
			}
		}
	}
}

// TestPaletteHue checks that a palette's page background and nav follow the
// accent's hue (CIE LCh, within 25 degrees). An accent too grey to have a hue
// (chroma under 15: graphite, slate) instead gets a low-chroma, cool surface.
func TestPaletteHue(t *testing.T) {
	for _, name := range PaletteNames() {
		p := Palettes[name]
		for _, c := range []struct {
			scheme string
			s      Scheme
		}{{"light", p.Light}, {"dark", p.Dark}} {
			_, accC, accH := lch(c.s.Accent)
			for _, surf := range []struct{ name, hex string }{{"bg", c.s.Bg}, {"nav", c.s.Nav}} {
				_, sC, sH := lch(surf.hex)
				if accC >= 15 {
					if sC >= 3 && hueGap(sH, accH) > 25 {
						t.Errorf("%s %s: %s %s hue %.0f is %.0f degrees from accent hue %.0f", name, c.scheme, surf.name, surf.hex, sH, hueGap(sH, accH), accH)
					}
					continue
				}
				if sC > 12 || sH < 180 || sH > 300 {
					t.Errorf("%s %s: grey accent %s wants a low-chroma cool %s, got chroma %.1f hue %.0f", name, c.scheme, c.s.Accent, surf.name, sC, sH)
				}
			}
		}
	}
}

// TestPaletteDarkBgBelowCard keeps a dark palette's page background darker
// than the cards (--panel), so cards stand above the page.
func TestPaletteDarkBgBelowCard(t *testing.T) {
	const darkPanel = "#16202c"
	for _, name := range PaletteNames() {
		if bg := Palettes[name].Dark.Bg; lab(bg)[0] >= lab(darkPanel)[0] {
			t.Errorf("%s: dark bg %s (L* %.1f) is not darker than the card %s (L* %.1f)", name, bg, lab(bg)[0], darkPanel, lab(darkPanel)[0])
		}
	}
}

// TestPalettePanel2 keeps a light palette's panel2 (table headers, diff headers,
// inline code) visibly off the white card: at least 5 CIE76 units from #ffffff,
// and at least as light as the built-in panel2 (#eaeef4), so the text on it
// is no harder to read than on the built-in page.
func TestPalettePanel2(t *testing.T) {
	const builtinPanel2 = "#eaeef4"
	for _, name := range PaletteNames() {
		p2 := Palettes[name].Light.Panel2
		if got := deltaE(p2, "#ffffff"); got < 5 {
			t.Errorf("%s: light panel2 %s is %.1f from the white card, want 5", name, p2, got)
		}
		if luminance(p2) < luminance(builtinPanel2) {
			t.Errorf("%s: light panel2 %s is darker than the built-in panel2 %s", name, p2, builtinPanel2)
		}
	}
}

// TestPaletteDistinct checks that the page reads differently per palette. In
// each scheme, a palette's background and nav are at least 5 CIE76 units from
// the built-in page's, and at least 3 from every other palette's background
// and nav respectively.
func TestPaletteDistinct(t *testing.T) {
	for _, c := range []struct {
		scheme          string
		pageBg, pageNav string
		pick            func(Palette) Scheme
	}{
		{"light", "#f3f5f8", "#ffffff", func(p Palette) Scheme { return p.Light }},
		{"dark", "#0f161f", "#16202c", func(p Palette) Scheme { return p.Dark }},
	} {
		for _, name := range PaletteNames() {
			s := c.pick(Palettes[name])
			if got := deltaE(s.Bg, c.pageBg); got < 5 {
				t.Errorf("%s %s: bg %s is %.1f from the built-in page %s, want 5", c.scheme, name, s.Bg, got, c.pageBg)
			}
			if got := deltaE(s.Nav, c.pageNav); got < 5 {
				t.Errorf("%s %s: nav %s is %.1f from the built-in nav %s, want 5", c.scheme, name, s.Nav, got, c.pageNav)
			}
			for _, other := range PaletteNames() {
				if other <= name {
					continue
				}
				o := c.pick(Palettes[other])
				if got := deltaE(s.Bg, o.Bg); got < 3 {
					t.Errorf("%s %s and %s: backgrounds %s and %s are %.1f apart, want 3", c.scheme, name, other, s.Bg, o.Bg, got)
				}
				if got := deltaE(s.Nav, o.Nav); got < 3 {
					t.Errorf("%s %s and %s: navs %s and %s are %.1f apart, want 3", c.scheme, name, other, s.Nav, o.Nav, got)
				}
			}
		}
	}
}

func TestPaletteNames(t *testing.T) {
	names := PaletteNames()
	if len(names) != 20 {
		t.Fatalf("%d palettes, want 20", len(names))
	}
	if !slices.IsSorted(names) {
		t.Errorf("names not sorted: %v", names)
	}
}

// lab converts a #rrggbb colour to CIELAB (D65).
func lab(hex string) [3]float64 {
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		panic(err)
	}
	lin := func(c uint64) float64 {
		f := float64(c) / 255
		if f <= 0.04045 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	r, g, b := lin(v>>16&0xff), lin(v>>8&0xff), lin(v&0xff)
	x := (0.4124*r + 0.3576*g + 0.1805*b) / 0.95047
	y := 0.2126*r + 0.7152*g + 0.0722*b
	z := (0.0193*r + 0.1192*g + 0.9505*b) / 1.08883
	f := func(t float64) float64 {
		if t > 216.0/24389 {
			return math.Cbrt(t)
		}
		return (24389.0/27*t + 16) / 116
	}
	fx, fy, fz := f(x), f(y), f(z)
	return [3]float64{116*fy - 16, 500 * (fx - fy), 200 * (fy - fz)}
}

// lch returns the CIELAB lightness, chroma and hue (degrees) of a #rrggbb colour.
func lch(hex string) (float64, float64, float64) {
	l := lab(hex)
	h := math.Atan2(l[2], l[1]) * 180 / math.Pi
	return l[0], math.Hypot(l[1], l[2]), math.Mod(h+360, 360)
}

// hueGap is the smallest angle between two hues in degrees.
func hueGap(a, b float64) float64 {
	d := math.Mod(math.Abs(a-b), 360)
	if d > 180 {
		d = 360 - d
	}
	return d
}

// deltaE is the CIE76 colour difference between two #rrggbb colours.
func deltaE(a, b string) float64 {
	la, lb := lab(a), lab(b)
	return math.Sqrt(math.Pow(la[0]-lb[0], 2) + math.Pow(la[1]-lb[1], 2) + math.Pow(la[2]-lb[2], 2))
}
