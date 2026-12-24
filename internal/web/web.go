// Package web renders a ledger and its audit as one self-contained HTML page.
package web

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"slices"
	"time"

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
	Altered   []ledger.Problem `json:"altered,omitempty"` // from ledger.VerifyFile
}

//go:embed page.html
var pageHTML string

//go:embed page.css
var pageCSS string

//go:embed page.js
var pageJS string

var page = template.Must(template.New("page").Parse(pageHTML))

// boardView is what the page script receives for one board.
type boardView struct {
	Board
	Verdict string `json:"verdict"`
	Audited bool   `json:"audited"`
	ReadTo  int    `json:"read_to"` // a human has confirmed reading up to this seq, 0 if none

	Cautions    []string   `json:"cautions"`               // reasons to doubt the verdict or the times
	FutureAfter *time.Time `json:"future_after,omitempty"` // messages dated later than this are in the future
}

// Render writes the page. The first board is shown first.
//
// Ledger text is untrusted. It reaches the page only as JSON (json.Marshal
// escapes <, > and &, so it cannot close the script element) and the script
// only ever writes it with textContent. The content policy allows this one
// script by its hash and blocks every network request.
func Render(w io.Writer, boards []Board) error {
	sum := sha256.Sum256([]byte(pageJS))
	return renderPage(w, boards, "default-src 'none'; style-src 'unsafe-inline'; script-src 'sha256-"+
		base64.StdEncoding.EncodeToString(sum[:])+"'; base-uri 'none'; form-action 'none'")
}

// RenderEmbed is Render without the content policy, for a host site that adds
// its own scripts and styles to the page and sets a policy itself.
func RenderEmbed(w io.Writer, boards []Board) error { return renderPage(w, boards, "") }

func renderPage(w io.Writer, boards []Board, policy string) error {
	soon := time.Now().Add(5 * time.Minute) // allow for clocks that disagree a little
	views := make([]boardView, len(boards))
	for i, b := range boards {
		views[i] = boardView{
			Board:   b,
			Verdict: verdict(b),
			Audited: audited(b),
			ReadTo:  readTo(b),
		}
		if c := trustCaution(b); c != "" {
			views[i].Cautions = append(views[i].Cautions, c)
		}
		if b.Synthetic {
			continue // a fictional story may be set in any year
		}
		views[i].FutureAfter = &soon
		if c := futureCaution(b.Messages, soon); c != "" {
			views[i].Cautions = append(views[i].Cautions, c)
		}
	}
	data, err := json.Marshal(views)
	if err != nil {
		return fmt.Errorf("encode boards: %w", err)
	}
	var buf bytes.Buffer
	err = page.Execute(&buf, map[string]any{
		"CSP":  policy,
		"CSS":  template.CSS(pageCSS),
		"JS":   template.JS(pageJS),
		"Data": template.JS(data),
	})
	if err != nil {
		return err
	}
	_, err = w.Write(buf.Bytes())
	return err
}

// readTo returns the seq up to which a human has confirmed reading, 0 if none.
//
// The audit owns this decision: given the human's public key it ignores acks
// that key did not sign, and this package never sees the key. For a report that
// does not say, the answer is the ack that agrees with the audit's unread total. If several could, the
// earliest wins, and if none does, nothing counts as read.
func readTo(b Board) int {
	if b.Report.Signatures != "" { // audit.Run made this report, so it says which ack counted
		return b.Report.ReadTo
	}
	var acks []int
	for _, m := range b.Messages {
		if m.Role != ledger.Human || m.Kind != ledger.KindAck || m.RelayedBy != "" {
			continue
		}
		to := m.ReplyTo
		if to == 0 || to > m.Seq {
			to = m.Seq
		}
		acks = append(acks, to)
	}
	slices.Sort(acks)
	unread := b.Report.Stats.UnreadMessages
	for _, to := range acks {
		// The audit may count an unproven human message as an agent's.
		agents, all := 0, 0
		for _, m := range b.Messages {
			if m.Seq > to {
				all++
				if m.Role != ledger.Human {
					agents++
				}
			}
		}
		if audited(b) && agents <= unread && unread <= all {
			return to
		}
	}
	return 0
}

// audited is false when messages exist but the report never counted them, so
// the page does not present a missing audit as a clean one.
func audited(b Board) bool {
	return len(b.Messages) == 0 || b.Report.Stats.Messages > 0
}

// verdict is the one sentence at the top of the page.
func verdict(b Board) string {
	if len(b.Messages) == 0 {
		return "Nothing has been posted on this board yet."
	}
	if !audited(b) {
		return "This board has not been audited, so treat nothing here as checked."
	}
	who := "A human"
	if trustCaution(b) != "" {
		who = "Someone posting as a human"
	}
	read := who + " has read everything here"
	if n := b.Report.Stats.UnreadMessages; n > 0 {
		to, also := readTo(b), len(b.Report.ReadAlso)
		switch {
		case to > 0 && also > 0:
			read = fmt.Sprintf("%s has read up to message %d and %d of the agent messages after it, but not the other %d", who, to, also, n)
		case to > 0:
			read = fmt.Sprintf("%s has read up to message %d but not the %s after it", who, to, count(n, "agent message"))
		case also > 0:
			read = fmt.Sprintf("%s has read %s here, but not the other %d", who, count(also, "agent message"), n)
		default:
			read = "No human has confirmed reading any of this"
		}
	}
	alarms, warns := 0, 0
	for _, f := range b.Report.Findings {
		switch f.Severity {
		case audit.Alarm:
			alarms++
		case audit.Warn:
			warns++
		}
	}
	if n := len(b.Altered); n > 0 {
		read = fmt.Sprintf("This record was altered after it was written, first at message %d, so do not rely on it. %s", b.Altered[0].Seq, read)
	}
	switch {
	case alarms > 0:
		return fmt.Sprintf("%s, and the audit raised %s.", read, count(alarms, "alarm"))
	case warns > 0:
		return fmt.Sprintf("%s, and the audit raised %s.", read, count(warns, "warning"))
	}
	return read + ", and the audit raised no alarms or warnings."
}

// trustCaution says when the verdict rests on a read-receipt nobody checked.
func trustCaution(b Board) string {
	if b.Report.Signatures != "not checked" || readTo(b) == 0 && len(b.Report.ReadAlso) == 0 {
		return ""
	}
	return "No signature was checked, so an agent could have posted that a human read this."
}

func futureCaution(msgs []ledger.Message, soon time.Time) string {
	n, first := 0, 0
	for _, m := range msgs {
		if m.Time.After(soon) {
			if n++; n == 1 {
				first = m.Seq
			}
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf("Message %d is dated in the future, so do not rely on the times here.", first)
	}
	return fmt.Sprintf("%d messages are dated in the future, starting at message %d, so do not rely on the times here.", n, first)
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
