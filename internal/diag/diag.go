// Package diag holds the diagnostics that `pipi check` reports.
package diag

import (
	"sort"
	"strconv"
	"strings"
)

type Level string

const (
	Error   Level = "error"
	Warning Level = "warning"
)

// Codes implemented so far. The spec's Validation table is the full list.
const (
	Schema         = "schema"
	UnknownValue   = "unknown_value"
	DuplicateID    = "duplicate_id"
	UnknownBlock   = "unknown_block"
	SectionMissing = "section_missing"
	MissingFile    = "missing_file"
	BrokenRef      = "broken_ref"
	DepCycle       = "dep_cycle"
	Metrics        = "metrics"
)

// D is one diagnostic. File is relative to the workspace root, slash-separated.
type D struct {
	Code    string   `json:"code"`
	Level   Level    `json:"level"`
	File    string   `json:"file,omitempty"`
	Line    int      `json:"line,omitempty"`
	Card    string   `json:"card,omitempty"`
	Field   string   `json:"field,omitempty"`
	Value   string   `json:"value,omitempty"`
	Allowed []string `json:"allowed,omitempty"`
	Message string   `json:"message"`
	Hint    string   `json:"hint,omitempty"`
}

// String is the one-line text form: file:line message (allowed: …) — hint: …
func (d D) String() string {
	var b strings.Builder
	b.WriteString(d.File)
	if d.Line > 0 {
		b.WriteString(":" + strconv.Itoa(d.Line))
	}
	b.WriteString(" " + d.Message)
	if len(d.Allowed) > 0 {
		b.WriteString(" (allowed: " + strings.Join(d.Allowed, " ") + ")")
	}
	if d.Hint != "" {
		b.WriteString(" — hint: " + d.Hint)
	}
	return b.String()
}

type List []D

func (l *List) Add(d D) {
	if d.Level == "" {
		d.Level = Error
	}
	*l = append(*l, d)
}

func (l List) Errors() int {
	n := 0
	for _, d := range l {
		if d.Level == Error {
			n++
		}
	}
	return n
}

// Sort orders diagnostics by file, line, code and field so output is stable.
func (l List) Sort() {
	sort.SliceStable(l, func(i, j int) bool {
		a, b := l[i], l[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Field < b.Field
	})
}
