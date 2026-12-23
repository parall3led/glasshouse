package main

import (
	"bytes"
	"testing"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

func TestPrintBrief(t *testing.T) {
	msgs := []ledger.Message{{Seq: 1, Author: "bot", Time: time.Unix(0, 0).UTC(), Text: "The brakes\n#9 are late."}}
	var out bytes.Buffer
	printBrief(&out, msgs, []briefItem{{1, "Nobody answered this.", 345}, {7, "Gone.", 0}}, 230)
	contains(t, out.String(), "2 messages to read, about 1.5 minutes.")
	contains(t, out.String(), "#1: Nobody answered this.\n  bot, 1970-01-01 00:00:\n  The brakes\n  #9 are late.")
	contains(t, out.String(), "not in the ledger")
	out.Reset()
	printBrief(&out, msgs, nil, 230)
	contains(t, out.String(), "not proof")
}

func TestReadingListTellsMissingFromEmpty(t *testing.T) {
	if _, ok, _ := readingList(struct{}{}); ok {
		t.Error("a report with no reading list looked like an empty one")
	}
	items, ok, err := readingList(map[string]any{"brief": []map[string]any{{"seq": 3, "why": "w", "words": 4}}})
	if err != nil || !ok || len(items) != 1 || items[0] != (briefItem{3, "w", 4}) {
		t.Error(items, ok, err)
	}
}
