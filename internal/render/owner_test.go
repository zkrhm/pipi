package render

import (
	"strings"
	"testing"

	"github.com/zkrhm/pipi/internal/ws"
)

const fixture = "../../testdata/dirjen-slice"

// pbph loads the fixture and returns its pbph page.
func pbph(t *testing.T) *ws.Page {
	t.Helper()
	w, diags := ws.Load(fixture)
	if diags.Errors() != 0 {
		t.Fatalf("fixture has errors: %v", diags)
	}
	for _, p := range w.Sites[0].Pages {
		if p.Name == "pbph" {
			return p
		}
	}
	t.Fatal("no pbph page")
	return nil
}

const (
	machineChip = `<span class="own mach"><i class="mk" role="img" aria-label="mesin" title="mesin">⚙︎</i> agent</span>`
	humanChip   = `<span class="own">BI</span>`
)

func TestMachineOwnerIsMarked(t *testing.T) {
	p := pbph(t)
	out, err := Page(p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if !strings.Contains(s, machineChip) {
		t.Error("card chip for the machine owner is not marked")
	}
	if !strings.Contains(s, humanChip) {
		t.Error("human owner chip changed")
	}
	if !strings.Contains(s, "<option value=\"agent\">⚙\ufe0e agent · mesin (") {
		t.Error("owner filter option for the machine owner is not marked")
	}
	if !strings.Contains(s, "⚙\ufe0e agent · Dikerjakan") && !strings.Contains(s, "⚙\ufe0e agent · Terbuka") {
		t.Error("dag node subtitle is not marked")
	}
	if !strings.Contains(s, "· agent (mesin)</title>") {
		t.Error("dag node tooltip does not name the machine owner")
	}
}

func TestThemeWithoutMachinesRendersAsBefore(t *testing.T) {
	p := pbph(t)
	p.Site.Theme.Machines = nil
	out, err := Page(p, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Contains(s, `class="own mach"`) || strings.Contains(s, `class="mk"`) || strings.Contains(s, "⚙") {
		t.Error("a theme without machines marks an owner")
	}
	if !strings.Contains(s, `<span class="own">agent</span>`) {
		t.Error("agent is no longer a plain owner chip")
	}
}

func TestProgressByOwnerMarksMachineRow(t *testing.T) {
	p := pbph(t)
	r := &pageRenderer{p: p, t: i18n["id"]}
	out := string(r.progress(ws.Progress{Kind: "work", By: "owner"}))
	if !strings.Contains(out, `<span class="plab"><i class="mk" role="img" aria-label="mesin" title="mesin">⚙︎</i> agent</span>`) {
		t.Error("progress row for the machine owner is not marked")
	}
	if !strings.Contains(out, `<span class="plab">BI</span>`) {
		t.Error("progress row for a human owner changed")
	}
}
