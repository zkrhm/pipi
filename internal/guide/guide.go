// Package guide holds the card-writing guide. The Markdown file is the only copy
// of the text: the CLI, the MCP tools and both HTTP servers all serve Cards.
package guide

import _ "embed"

// Cards is the guide to writing a card: what each kind must contain.
//
//go:embed cards.md
var Cards string
