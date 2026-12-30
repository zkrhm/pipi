package render

import (
	"fmt"
	"strings"

	"github.com/zkrhm/pipi/internal/metrics"
)

// workCSS styles the logged-work line. It is added only to a page that has
// some, so a page without metrics is byte-for-byte what it was.
func workCSS(on bool) string {
	if !on {
		return ""
	}
	return "\n.work{margin:4px 0 0;font-size:12.5px;color:var(--ink2);font-variant-numeric:tabular-nums}"
}

// workLine is the one line a card shows for its logged work, or "" when it has none:
// "⏱ 1h40m active", then "in progress" while a span is open.
func workLine(s metrics.Summary) string {
	if s.Spans == 0 && !s.Open {
		return ""
	}
	var parts []string
	if s.Spans > 0 {
		parts = append(parts, "⏱ "+duration(s.ActiveMS)+" active")
	}
	if s.Open {
		if len(parts) == 0 {
			parts = append(parts, "⏱")
		}
		parts = append(parts, "in progress")
	}
	return strings.Join(parts, " · ")
}

func duration(ms int64) string {
	if ms > 0 && ms < 60000 {
		return "<1m"
	}
	m := ms / 60000
	if m >= 60 {
		return fmt.Sprintf("%dh%02dm", m/60, m%60)
	}
	return fmt.Sprintf("%dm", m)
}
