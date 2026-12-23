// Package web renders a ledger and its audit as one self-contained HTML page.
package web

import (
	"io"

	"github.com/parall3led/glasshouse/internal/audit"
	"github.com/parall3led/glasshouse/internal/ledger"
)

// Board is one ledger to show. Synthetic boards must be labelled as such on the page.
type Board struct {
	Name      string           `json:"name"`
	Blurb     string           `json:"blurb"`
	Synthetic bool             `json:"synthetic"`
	Messages  []ledger.Message `json:"messages"`
	Report    audit.Report     `json:"report"`
}

// Render writes the page. The first board is shown first. Implemented by the viewer workstream.
func Render(w io.Writer, boards []Board) error { return nil }
