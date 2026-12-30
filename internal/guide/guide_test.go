package guide

import (
	"strings"
	"testing"
)

func TestCardsHasEverySection(t *testing.T) {
	if strings.TrimSpace(Cards) == "" {
		t.Fatal("embedded guide is empty")
	}
	for _, h := range []string{"## Action", "## Issue", "## Task", "## Decision"} {
		if !strings.Contains(Cards, h) {
			t.Errorf("guide has no %q section", h)
		}
	}
}
