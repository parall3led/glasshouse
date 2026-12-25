package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/parall3led/glasshouse/internal/audit"
	"github.com/parall3led/glasshouse/internal/ledger"
)

func TestPrintBrief(t *testing.T) {
	msgs := []ledger.Message{{Seq: 1, Author: "bot", Time: time.Unix(0, 0).UTC(), Text: "The brakes\n#9 are late."}}
	var out bytes.Buffer
	printBrief(&out, msgs, []audit.BriefItem{{Seq: 1, Why: "Nobody answered this.", Words: 345, Read: 345}, {Seq: 7, Why: "Gone."}}, 230)
	contains(t, out.String(), "2 messages to read, about 1.5 minutes.")
	contains(t, out.String(), "#1: Nobody answered this.\n  bot, 1970-01-01 00:00:\n  The brakes\n  #9 are late.")
	contains(t, out.String(), "not in the ledger")
	out.Reset()
	printBrief(&out, msgs, nil, 230)
	contains(t, out.String(), "not proof")
}
