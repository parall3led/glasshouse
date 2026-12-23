package web

import (
	"crypto/ed25519"
	"strings"
	"testing"

	"github.com/parall3led/glasshouse/internal/audit"
	"github.com/parall3led/glasshouse/internal/ledger"
)

// The audit rejected this ack, but relayed messages used to make its unread total
// look compatible with it, so the page drew a line saying a human had read this far.
func TestForgedAckBesideRelaysIsNotRead(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := Board{Messages: []ledger.Message{
		{Seq: 1, Time: start, Author: "a", Role: ledger.Agent, Kind: "note", Text: "The brakes failed."},
		{Seq: 2, Time: start, Author: "h", Role: ledger.Human, RelayedBy: "a", Kind: "note", Text: "Fine."},
		{Seq: 3, Time: start, Author: "h", Role: ledger.Human, Kind: "ack", ReplyTo: 1, Text: "Read."},
	}}
	b.Report = audit.Run(b.Messages, audit.Config{HumanKey: pub})
	if got := readTo(b); got != 0 {
		t.Errorf("readTo = %d, want 0", got)
	}
	if got := verdict(b); !strings.Contains(got, "No human has confirmed reading any") {
		t.Errorf("verdict = %q", got)
	}
}
