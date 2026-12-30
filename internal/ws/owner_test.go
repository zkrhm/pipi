package ws

import (
	"slices"
	"testing"
)

func TestLoadThemeMachines(t *testing.T) {
	w, diags := Load("../../testdata/dirjen-slice")
	if diags.Errors() != 0 {
		t.Fatalf("fixture has errors: %v", diags)
	}
	th := w.Sites[0].Theme
	if !slices.Equal(th.Machines, []string{"agent"}) {
		t.Errorf("machines = %v", th.Machines)
	}
	if !th.Machine("agent") || th.Machine("BI") || th.Machine("agnet") {
		t.Error("Machine() does not match the machines list")
	}
}

func TestThemeWithoutMachinesHasNoMachineOwners(t *testing.T) {
	var th Theme
	if th.Machine("agent") {
		t.Error("a theme without machines has a machine owner")
	}
}
