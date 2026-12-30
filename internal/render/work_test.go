package render

import (
	"testing"

	"github.com/zkrhm/pipi/internal/metrics"
)

func TestWorkLineText(t *testing.T) {
	cases := []struct {
		name string
		s    metrics.Summary
		want string
	}{
		{"none", metrics.Summary{}, ""},
		{"known", metrics.Summary{Spans: 2, ActiveMS: 100 * 60000}, "⏱ 1h40m active"},
		{"under a minute", metrics.Summary{Spans: 1, ActiveMS: 30000}, "⏱ <1m active"},
		{"zero", metrics.Summary{Spans: 1}, "⏱ 0m active"},
		{"open only", metrics.Summary{Open: true}, "⏱ · in progress"},
		{"open with records", metrics.Summary{Spans: 1, Open: true, ActiveMS: 5 * 60000}, "⏱ 5m active · in progress"},
	}
	for _, c := range cases {
		if got := workLine(c.s); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
