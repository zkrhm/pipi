package ws

import (
	"path/filepath"

	"github.com/zkrhm/pipi/internal/diag"
	"github.com/zkrhm/pipi/internal/metrics"
)

// checkMetrics reads each project's work log and open spans. A file that does not parse
// is a warning: pipi check reports it and exits 1, while render and serve go on without
// that project's work lines.
func checkMetrics(w *Workspace, diags *diag.List) {
	for _, s := range w.Sites {
		log := filepath.Join(s.Dir, metrics.LogFile)
		if _, err := metrics.ReadLog(log); err != nil {
			diags.Add(metricsDiag(w, log, err, "fix the line named above, or move the file aside"))
		}
		state := filepath.Join(s.Dir, metrics.StateFile)
		if _, err := metrics.ReadOpen(state); err != nil {
			diags.Add(metricsDiag(w, state, err, "fix the JSON, or move the file aside"))
		}
	}
}

func metricsDiag(w *Workspace, path string, err error, hint string) diag.D {
	rel, rerr := filepath.Rel(w.Root, path)
	if rerr != nil {
		rel = path
	}
	return diag.D{Code: diag.Metrics, Level: diag.Warning, File: filepath.ToSlash(rel), Message: err.Error(), Hint: hint}
}
