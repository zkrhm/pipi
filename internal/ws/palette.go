package ws

import "sort"

// Palette is the colours a site takes from `palette:` in site.yaml, one Scheme
// per colour scheme. The accent drives links, the open-work badge and the
// chrome stripe; the surfaces tint the page background, the side nav, the hover
// and the rules so the whole page reads as this project. Cards and status
// colours keep the built-in neutrals.
type Palette struct{ Light, Dark Scheme }

// Scheme is one colour scheme of a palette. Nav is the side nav's background.
type Scheme struct{ Accent, Bg, Panel2, Line, Line2, Nav string }

// Muted text on a palette site. The built-in ink3 is 3.97:1 on the light page
// background, so palette sites use these instead; they keep 4.5:1 on every
// tinted surface (see palette_test.go).
const (
	PaletteInk3Light = "#4f5e70"
	PaletteInk3Dark  = "#97a7bb"
)

// Palettes is the closed list of names a site may pick. Each accent passes
// 4.5:1 against the page panel and the tinted surfaces in its scheme, with
// white text on the light accent and the dark ink on the dark one. The
// surfaces are literal values, so palette_test.go checks the colours that
// ship: each background and nav is at least 5 CIE76 units from the built-in
// page and at least 3 from every other palette's, with its hue within 25
// degrees of the accent's; panel2 is light enough for the status colours.
// The light panel2 is a light tint (at least as light as the built-in one, and
// at least 5 units from white) so the status colours on it reach 4.5:1.
var Palettes = map[string]Palette{
	"amber": {
		Scheme{Accent: "#8a5300", Bg: "#feeace", Panel2: "#f5ede2", Line: "#f5e1c6", Line2: "#e4d0b5", Nav: "#f2dec3"},
		Scheme{Accent: "#f5b84a", Bg: "#1d1300", Panel2: "#28231d", Line: "#362d20", Line2: "#41382a", Nav: "#1e1504"}},
	"coral": {
		Scheme{Accent: "#b8400f", Bg: "#f6ece3", Panel2: "#f9ebe5", Line: "#eee4da", Line2: "#ddd3ca", Nav: "#f0e6dd"},
		Scheme{Accent: "#ff9a7a", Bg: "#291913", Panel2: "#2b221f", Line: "#3c2a24", Line2: "#47352f", Nav: "#2d1d17"}},
	"copper": {
		Scheme{Accent: "#8f4a1c", Bg: "#ffe8de", Panel2: "#f7ede4", Line: "#f6dfd5", Line2: "#e5cec4", Nav: "#f9e2d8"},
		Scheme{Accent: "#d9a066", Bg: "#241c00", Panel2: "#27231d", Line: "#362d17", Line2: "#423821", Nav: "#261e03"}},
	"crimson": {
		Scheme{Accent: "#b00f36", Bg: "#fff4f1", Panel2: "#faebe6", Line: "#f6ece9", Line2: "#e5dbd8", Nav: "#f9efec"},
		Scheme{Accent: "#ff8a9a", Bg: "#240d18", Panel2: "#2a2125", Line: "#402732", Line2: "#4b323d", Nav: "#260f1a"}},
	"ember": {
		Scheme{Accent: "#a8421a", Bg: "#f5eae9", Panel2: "#fbeae9", Line: "#ece1e0", Line2: "#dbd1d0", Nav: "#efe4e3"},
		Scheme{Accent: "#ff9d70", Bg: "#211b18", Panel2: "#29221f", Line: "#332d29", Line2: "#3f3834", Nav: "#251f1c"}},
	"forest": {
		Scheme{Accent: "#2b6e2f", Bg: "#eaf4e6", Panel2: "#e9f0e7", Line: "#e1ebdd", Line2: "#d0dacc", Nav: "#e4eee0"},
		Scheme{Accent: "#7fd38a", Bg: "#061811", Panel2: "#1d2622", Line: "#23312b", Line2: "#2d3c36", Nav: "#0a1a13"}},
	"graphite": {
		Scheme{Accent: "#374151", Bg: "#d4f3ff", Panel2: "#e3f0f5", Line: "#cbeaf6", Line2: "#bbd9e5", Nav: "#ceedf9"},
		Scheme{Accent: "#c9d1dc", Bg: "#001d26", Panel2: "#1c2529", Line: "#16323c", Line2: "#213d48", Nav: "#011f28"}},
	"indigo": {
		Scheme{Accent: "#3949a6", Bg: "#eceafe", Panel2: "#eeedf8", Line: "#e4e2f5", Line2: "#d3d1e4", Nav: "#e1dff2"},
		Scheme{Accent: "#a5b4fc", Bg: "#23182d", Panel2: "#262229", Line: "#35293f", Line2: "#41344b", Nav: "#251a2f"}},
	"lime": {
		Scheme{Accent: "#4d6410", Bg: "#f5f8d8", Panel2: "#eeefe3", Line: "#ecefd0", Line2: "#dbdebf", Nav: "#eff2d3"},
		Scheme{Accent: "#cdd66a", Bg: "#151c00", Panel2: "#22251e", Line: "#28311b", Line2: "#333c25", Nav: "#161e04"}},
	"mint": {
		Scheme{Accent: "#047857", Bg: "#defdf4", Panel2: "#e2f1ed", Line: "#d5f5eb", Line2: "#c5e3da", Nav: "#d8f8ee"},
		Scheme{Accent: "#6fe3b5", Bg: "#001e0f", Panel2: "#1e2521", Line: "#173425", Line2: "#223f30", Nav: "#022012"}},
	"moss": {
		Scheme{Accent: "#4a6b1c", Bg: "#dbf5db", Panel2: "#e8f1e7", Line: "#d3ecd3", Line2: "#c2dbc2", Nav: "#d0e9d0"},
		Scheme{Accent: "#b5d96a", Bg: "#1c1e12", Panel2: "#23241d", Line: "#2d2f24", Line2: "#383a2e", Nav: "#202216"}},
	"navy": {
		Scheme{Accent: "#1e3a8a", Bg: "#f9f1ff", Panel2: "#f2ecf6", Line: "#f1e8f6", Line2: "#dfd7e5", Nav: "#f3ebf9"},
		Scheme{Accent: "#93b4ff", Bg: "#0e1426", Panel2: "#22232a", Line: "#282d42", Line2: "#33384d", Nav: "#101628"}},
	"ocean": {
		Scheme{Accent: "#0b6e99", Bg: "#deeeff", Panel2: "#e6eff9", Line: "#d6e6f6", Line2: "#c5d5e5", Nav: "#d8e9f9"},
		Scheme{Accent: "#5ccaf0", Bg: "#111f21", Panel2: "#1b2527", Line: "#233033", Line2: "#2e3c3e", Nav: "#152325"}},
	"plum": {
		Scheme{Accent: "#7b2d6b", Bg: "#fee5fe", Panel2: "#f5ebf4", Line: "#f5dcf6", Line2: "#e4cbe4", Nav: "#f8dff8"},
		Scheme{Accent: "#e58fd0", Bg: "#1b111d", Panel2: "#272228", Line: "#352b38", Line2: "#403643", Nav: "#1d131f"}},
	"rose": {
		Scheme{Accent: "#be185d", Bg: "#fde7e9", Panel2: "#fbeaeb", Line: "#f5dfe0", Line2: "#e3cecf", Nav: "#f2dcdd"},
		Scheme{Accent: "#f58fbf", Bg: "#311318", Panel2: "#2b2122", Line: "#452529", Line2: "#513034", Nav: "#33151a"}},
	"sky": {
		Scheme{Accent: "#0369a1", Bg: "#e8ecf8", Panel2: "#eaeef9", Line: "#dfe4ef", Line2: "#ced3de", Nav: "#e2e7f2"},
		Scheme{Accent: "#7fcaf5", Bg: "#021e32", Panel2: "#1f242a", Line: "#173045", Line2: "#233b51", Nav: "#042034"}},
	"slate": {
		Scheme{Accent: "#475569", Bg: "#dfeff4", Panel2: "#e1f1f6", Line: "#d7e7ec", Line2: "#c6d6db", Nav: "#d4e4e9"},
		Scheme{Accent: "#a3b4c9", Bg: "#111516", Panel2: "#202426", Line: "#2b2f30", Line2: "#363a3b", Nav: "#131718"}},
	"teal": {
		Scheme{Accent: "#0f766e", Bg: "#c8f8fa", Panel2: "#e1f2f3", Line: "#c0f0f1", Line2: "#afdee0", Nav: "#c2f2f4"},
		Scheme{Accent: "#5fd6c9", Bg: "#01201e", Panel2: "#1b2625", Line: "#153331", Line2: "#203e3c", Nav: "#032220"}},
	"violet": {
		Scheme{Accent: "#6d28d9", Bg: "#fbe7f5", Panel2: "#f6ebf3", Line: "#f2deec", Line2: "#e1cedb", Nav: "#f5e1ef"},
		Scheme{Accent: "#c4a5ff", Bg: "#1f1b20", Panel2: "#262228", Line: "#312d32", Line2: "#3c383d", Nav: "#211d22"}},
	"wine": {
		Scheme{Accent: "#8a1538", Bg: "#fef0f6", Panel2: "#f7ebf1", Line: "#f5e7ed", Line2: "#e4d6dc", Nav: "#f8eaf0"},
		Scheme{Accent: "#f08aa8", Bg: "#1f1012", Panel2: "#2b2122", Line: "#3a2a2c", Line2: "#463537", Nav: "#211314"}},
}

// PaletteNames is the sorted list of Palettes keys, the allowed values of `palette:`.
func PaletteNames() []string {
	names := make([]string, 0, len(Palettes))
	for n := range Palettes {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}
