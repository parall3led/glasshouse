package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

func tempLedger(t *testing.T) (dir, led string) {
	dir = t.TempDir()
	led = filepath.Join(dir, "l.jsonl")
	t.Setenv("GLASSHOUSE_LEDGER", led)
	t.Setenv("HOME", dir) // brief remembers what it showed in the user's settings folder
	t.Setenv("XDG_CONFIG_HOME", "")
	return
}

func lacks(t *testing.T, s, part string) {
	t.Helper()
	if strings.Contains(s, part) {
		t.Errorf("should not say %q in:\n%s", part, s)
	}
}

// An agent with the command line and no key acknowledges its own work as the human.
func TestForgedAckWithoutKeyIsNotAnAllClear(t *testing.T) {
	dir, _ := tempLedger(t)
	page := filepath.Join(dir, "p.html")
	cli(t, 0, "post", "-as", "bot", "I deleted the staging bucket.")
	cli(t, 0, "ack", "-as", "mark", "1")
	got := cli(t, 0, "audit")
	contains(t, got, "taken on trust")
	contains(t, got, "not proof")
	cli(t, 0, "export", "-o", page)
	b, _ := os.ReadFile(page)
	contains(t, string(b), "an agent could have posted that")
	lacks(t, string(b), `"verdict":"A human has read everything here`)
}

func TestPageSaysTheLedgerWasAltered(t *testing.T) {
	dir, led := tempLedger(t)
	page := filepath.Join(dir, "p.html")
	cli(t, 0, "post", "-as", "bot", "The brakes failed.")
	b, _ := os.ReadFile(led)
	os.WriteFile(led, bytes.Replace(b, []byte("failed"), []byte("passed"), 1), 0o644)
	cli(t, 0, "export", "-o", page)
	b, _ = os.ReadFile(page)
	contains(t, string(b), `"verdict":"This record was altered`)
	contains(t, cli(t, 1, "read"), "altered")
	lacks(t, cli(t, 0, "audit"), "No findings")
}

func TestVerifyDoesNotOverclaim(t *testing.T) {
	dir, _ := tempLedger(t)
	priv, pub := filepath.Join(dir, "k"), filepath.Join(dir, "k.pub")
	cli(t, 0, "keygen", "-private", priv, "-public", pub)
	cli(t, 0, "post", "-as", "bot", "one")
	anchor := strings.TrimSpace(cli(t, 0, "anchor"))
	cli(t, 0, "post", "-as", "bot", "two")
	lacks(t, cli(t, 0, "verify", "-pub", pub), "Every human message")
	contains(t, cli(t, 0, "verify", "-anchor", anchor), "1 later message")
	lacks(t, cli(t, 0, "verify", "-anchor", "0:"), "Anchor holds")
}

// A message numbered 0 used to be left out of read without a word.
func TestReadShowsMisnumberedMessages(t *testing.T) {
	_, led := tempLedger(t)
	m := ledger.Message{Time: time.Unix(1e9, 0).UTC(), Author: "bot", Role: ledger.Agent, Kind: "note", Text: "you did not see this"}
	m.Hash = m.ComputeHash()
	b, _ := json.Marshal(m)
	os.WriteFile(led, append(b, '\n'), 0o644)
	contains(t, cli(t, 1, "read"), "you did not see this")
}

func TestFutureDatesAreMentioned(t *testing.T) {
	_, led := tempLedger(t)
	if _, err := ledger.Append(led, ledger.Message{Time: time.Now().Add(1000 * time.Hour), Author: "bot", Role: ledger.Agent, Kind: "note", Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	cli(t, 0, "post", "-as", "bot", "this one inherits the false date")
	contains(t, cli(t, 0, "verify"), "2 messages are dated in the future")
	contains(t, cli(t, 0, "audit"), "2 messages are dated in the future")
}

func TestReadShowsInvisibleCharacters(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "fine\ufe03\ufe04 \u3164 \U000e0101 \u2714\ufe0f")
	got := cli(t, 0, "read")
	for _, c := range []string{"<U+FE03><U+FE04>", "<U+3164>", "<U+E0101>", "\u2714\ufe0f"} {
		contains(t, got, c)
	}
}

func TestExportWillNotReplaceTheLedger(t *testing.T) {
	_, led := tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "one")
	cli(t, 1, "export", "-o", led)
	contains(t, cli(t, 0, "verify"), "1 message")
}

func TestExtendsRefusesToCompareAFileWithItself(t *testing.T) {
	dir, led := tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "one")
	link := filepath.Join(dir, "old.jsonl")
	if err := os.Symlink(led, link); err != nil {
		t.Skip(err)
	}
	contains(t, cli(t, 1, "verify", "-extends", link), "the same file")
}

func TestBriefSaysWhatItLeftOut(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "-kind", "escalation", "Please look at the colour of the button.")
	for range 200 { // too many even for one sentence each
		cli(t, 0, "post", "-as", "bot", strings.Repeat("The hook keeps falling after stop, and nobody knows why. ", 5))
	}
	got := cli(t, 0, "brief")
	contains(t, got, "other unread messages are not on this list")
	contains(t, got, "and all of it in full about")
	contains(t, got, "read -since 0")
	_, rest, _ := strings.Cut(got, "(glasshouse brief -minutes ")
	minutes, _, _ := strings.Cut(rest, ")")
	lacks(t, cli(t, 0, "brief", "-minutes", minutes), "not on this list") // the promise holds
	cli(t, 2, "brief", "-minutes", "0")
}

func TestOneLongMessageIsSkimmed(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", strings.Repeat("The hook keeps falling after stop. ", 250))
	got := cli(t, 0, "brief")
	contains(t, got, "0 messages to read and 1 to skim")
	contains(t, got, "6 of 1500 words: The hook keeps falling after stop.")
	contains(t, got, "-skimmed 1\n")
}

func TestBriefShowsEverythingThatFits(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "The hook keeps falling after stop.")
	got := cli(t, 0, "brief")
	contains(t, got, "The hook keeps falling after stop.")
	contains(t, got, "Nothing marks any of these as urgent")
}
