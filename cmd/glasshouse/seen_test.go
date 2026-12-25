package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The whole file is replaced by another sound board: nothing inside it can show that.
func TestBriefNoticesARewrittenBoard(t *testing.T) {
	dir, led := tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "The disk is failing.")
	contains(t, cli(t, 0, "brief"), "failing")
	cli(t, 0, "post", "-as", "bot", "More news.")
	cli(t, 0, "brief") // growing is fine
	whole, _ := os.ReadFile(led)

	os.WriteFile(led, whole[:bytes.IndexByte(whole, '\n')+1], 0o644)
	contains(t, cli(t, 1, "brief"), "not the board you saw last") // its end was cut off

	os.Remove(led)
	cli(t, 0, "post", "-as", "bot", "The disk is fine.")
	cli(t, 0, "post", "-as", "bot", "More news.")
	got := cli(t, 1, "brief")
	contains(t, got, "history was rewritten: #2")
	lacks(t, got, "glasshouse ack") // nothing to sign
	link := filepath.Join(dir, "link.jsonl")
	if os.Symlink(led, link) == nil {
		t.Setenv("GLASSHOUSE_LEDGER", link)
	}
	cli(t, 1, "brief") // still not accepted, also under another name

	contains(t, cli(t, 0, "brief", "-forget"), "The disk is fine.")
	cli(t, 0, "brief")

	os.WriteFile(led, nil, 0o644)
	cli(t, 1, "brief")
	cli(t, 0, "brief", "-forget") // an empty board can be accepted too
	cli(t, 0, "brief")

	other := filepath.Join(dir, "other.jsonl") // another board is another matter
	t.Setenv("GLASSHOUSE_LEDGER", other)
	cli(t, 0, "post", "-as", "bot", "Hello.")
	cli(t, 0, "brief")
}

// Without a settings folder nothing can be compared, and the reader should know.
func TestBriefSaysWhenItCannotRemember(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "Hello.")
	lacks(t, cli(t, 0, "brief"), "cannot be remembered")
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	contains(t, cli(t, 0, "brief"), "cannot be remembered")
}

func TestReadOnlyAMessageThatIsNotThere(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "Hello.")
	contains(t, cli(t, 0, "read", "-only", "1"), "Hello.")
	contains(t, cli(t, 1, "read", "-only", "1,9"), "there is no message #9")
}
