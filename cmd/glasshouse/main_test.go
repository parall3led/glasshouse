package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cli runs one command and checks its exit code.
func cli(t *testing.T, want int, args ...string) string {
	t.Helper()
	var out, errw bytes.Buffer
	if got := run(args, &out, &errw); got != want {
		t.Fatalf("%v: exit %d, want %d\n%s%s", args, got, want, &out, &errw)
	}
	return out.String() + errw.String()
}

func contains(t *testing.T, s, part string) {
	t.Helper()
	if !strings.Contains(s, part) {
		t.Errorf("missing %q in:\n%s", part, s)
	}
}

func TestEndToEnd(t *testing.T) {
	dir := t.TempDir()
	led := filepath.Join(dir, "l.jsonl")
	priv, pub := filepath.Join(dir, "k"), filepath.Join(dir, "k.pub")
	t.Setenv("GLASSHOUSE_LEDGER", led)

	cli(t, 1, "verify") // a missing ledger is not a clean one
	cli(t, 0, "keygen", "-private", priv, "-public", pub)
	contains(t, cli(t, 0, "post", "-as", "bot", "first"), "posted #1 to "+led)
	cli(t, 0, "post", "-as", "bot", "-kind", "request", "may I?")
	cli(t, 0, "post", "-as", "h", "-key", priv, "-kind", "approval", "-re", "2", "yes")
	cli(t, 0, "ack", "-as", "h", "-key", priv, "3")
	contains(t, cli(t, 0, "ack", "-as", "h", "3"), "warning")
	cli(t, 1, "ack", "-as", "h", "99")
	cli(t, 2, "ack", "-as", "h")
	cli(t, 2, "post", "text")
	cli(t, 2, "nonsense")

	anchor := strings.TrimSpace(cli(t, 0, "anchor"))
	cli(t, 0, "post", "-as", "bot", "\x1b[2Jgone\n#9 fake header")
	got := cli(t, 0, "read", "-pub", pub, "-since", "2")
	contains(t, got, "human/h (signed) [approval] re:2")
	contains(t, got, "human/h (unsigned) [ack] re:3")
	contains(t, got, "<U+001B>[2Jgone\n  #9 fake header")
	got = cli(t, 1, "verify", "-anchor", anchor, "-pub", pub) // #5 is not signed
	contains(t, got, "Anchor holds")
	contains(t, got, "UNPROVEN #5")

	var rep map[string]any
	if err := json.Unmarshal([]byte(cli(t, 0, "audit", "-json", "-pub", pub)), &rep); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"stats", "findings", "altered"} {
		if _, ok := rep[k]; !ok {
			t.Errorf("audit JSON lacks %q", k)
		}
	}

	contains(t, cli(t, 0, "audit", "-pub", pub), "#5")

	b, _ := os.ReadFile(led)
	lines := bytes.SplitAfter(b, []byte("\n"))
	os.WriteFile(led, bytes.Join(lines[:4], nil), 0o644) // drop the end: chain is fine, anchor is not
	cli(t, 0, "verify")
	contains(t, cli(t, 1, "verify", "-anchor", anchor), "messages are missing")
	os.WriteFile(led, bytes.Replace(b, []byte("first"), []byte("other"), 1), 0o644)
	contains(t, cli(t, 1, "verify"), "ALTERED #1")
	contains(t, cli(t, 1, "audit", "-strict"), "ALTERED #1")
	cli(t, 1, "anchor")
}

func TestDemoAndExport(t *testing.T) {
	dir := t.TempDir()
	led, syn := filepath.Join(dir, "l.jsonl"), filepath.Join(dir, "s.jsonl")
	t.Setenv("GLASSHOUSE_LEDGER", led)
	cli(t, 0, "post", "-as", "bot", "real message")
	cli(t, 1, "demo", "-force", "-o", led)
	cli(t, 0, "demo", "-o", syn)
	cli(t, 1, "demo", "-o", syn)
	cli(t, 0, "demo", "-force", "-o", syn)
	page := filepath.Join(dir, "p.html")
	cli(t, 0, "export", "-o", page, "-synthetic", syn)
	if _, err := os.Stat(page); err != nil {
		t.Error(err)
	}
	cli(t, 0, "export", "-embed", "-o", page)
	if b, _ := os.ReadFile(page); len(b) == 0 || strings.Contains(string(b), "Content-Security-Policy") {
		t.Error("export -embed kept the page's own policy or wrote nothing")
	}
	t.Setenv("GLASSHOUSE_LEDGER", syn)
	contains(t, cli(t, 0, "verify"), "links correctly")
	contains(t, cli(t, 1, "audit", "-strict"), "ALARM")
}

// Go stops reading flags at the first word that is not one, so a finding posted as
// TEXT -kind finding used to become a note that ended in "-kind finding".
func TestFlagsAfterTheTextAreRefused(t *testing.T) {
	_, led := tempLedger(t)
	contains(t, cli(t, 2, "post", "-as", "bot", "The brakes fail.", "-kind", "finding"), "-kind comes after the text")
	cli(t, 2, "post", "-as", "bot", "The brakes fail.", "--re=1")
	if _, err := os.Stat(led); err == nil {
		t.Error("a refused message was posted")
	}
	cli(t, 0, "post", "-as", "bot", "It", "is", "-5", "degrees", "-", "cold.")
	cli(t, 0, "post", "-as", "bot", "--", "The flag", "-kind", "is odd.")
	contains(t, cli(t, 0, "read"), "The flag -kind is odd.")
	cli(t, 2, "ack", "-as", "h", "1", "-key", "k")
	cli(t, 2, "post", "-as", "bot", "-", "see") // would have dropped the piped text
	cli(t, 2, "post", "-as", "bot", "see", "-")
}

// "audit other.jsonl" used to report on the usual board as if it were the other one.
func TestCommandsRefuseWhatTheyWouldIgnore(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "hello")
	for _, c := range []string{"read", "verify", "anchor", "audit", "brief", "export", "keygen", "demo"} {
		contains(t, cli(t, 2, c, "other.jsonl"), "GLASSHOUSE_LEDGER")
	}
}

func TestPostReadsStandardInputAndTidiesRefs(t *testing.T) {
	_, led := tempLedger(t)
	old := stdin
	defer func() { stdin = old }()
	stdin = strings.NewReader("Run `rm -r build` and pay $5.\nThen stop.\n")
	contains(t, cli(t, 0, "post", "-as", "bot", "-refs", " a.go, b.go,,", "-"), "This started a new board")
	contains(t, cli(t, 0, "read"), "refs:a.go,b.go\n  Run `rm -r build` and pay $5.\n  Then stop.")
	stdin = strings.NewReader("")
	cli(t, 1, "post", "-as", "bot", "-")
	stdin = strings.NewReader(strings.Repeat("a", maxText+1))
	cli(t, 1, "post", "-as", "bot", "-")
	if b, _ := os.ReadFile(led); bytes.Count(b, []byte("\n")) != 1 {
		t.Error("an empty or huge message was posted")
	}
	lacks(t, cli(t, 0, "post", "-as", "bot", "again"), "new board")
}

func TestConfirmingOnlyTheList(t *testing.T) {
	tempLedger(t)
	for range 5 {
		cli(t, 0, "post", "-as", "bot", strings.Repeat("The hook keeps falling after stop. ", 80))
	}
	cli(t, 0, "post", "-as", "bot", "-kind", "escalation", "The door is open.")
	first := cli(t, 0, "brief")
	_, args, _ := strings.Cut(first, "  glasshouse ")
	args, _, _ = strings.Cut(args, "\n")
	contains(t, args, "-only 6,4,5 -skimmed ")

	cli(t, 0, "post", "-as", "bot", "Posted after the list was printed.")
	cli(t, 0, strings.Fields(args)...)
	contains(t, cli(t, 0, "read"), "I have read only #4, #5 and #6. I have only skimmed #1, #2 and #3.")
	second := cli(t, 0, "brief")
	lacks(t, second, "The door is open.")
	contains(t, second, "#7")
	cli(t, 0, "ack", "-as", "h", "8")
	contains(t, cli(t, 0, "brief"), "No agent message is waiting to be read.")
	cli(t, 1, "ack", "-as", "h", "-only", "99")
	cli(t, 2, "ack", "-as", "h", "-only", "1", "2")
	cli(t, 2, "ack", "-as", "h", "-only", "one")
	cli(t, 2, "ack", "-as", "h", "-skimmed", "", "3")
	got := cli(t, 0, "read", "-only", "6,#7")
	contains(t, got, "The door is open.")
	contains(t, got, "Posted after")
	lacks(t, got, "The hook")
	cli(t, 2, "read", "-only", "x")
}

// A receipt names a number. The anchor ties it to the words that were shown.
func TestAckRefusesABoardThatChanged(t *testing.T) {
	dir, led := tempLedger(t)
	priv := filepath.Join(dir, "k")
	cli(t, 0, "keygen", "-private", priv, "-public", priv+".pub")
	cli(t, 0, "post", "-as", "bot", "The disk is failing.")
	anchor := strings.TrimSpace(cli(t, 0, "anchor"))

	os.Remove(led)
	cli(t, 0, "post", "-as", "bot", "The disk is fine.") // a clean board with other words
	contains(t, cli(t, 1, "ack", "-as", "h", "-key", priv, "-anchor", anchor, "1"), "history was rewritten")

	b, _ := os.ReadFile(led)
	os.WriteFile(led, bytes.Replace(b, []byte("fine"), []byte("dead"), 1), 0o644)
	contains(t, cli(t, 1, "ack", "-as", "h", "-key", priv, "1"), "altered at #1")
	contains(t, cli(t, 1, "ack", "-as", "h", "1"), "altered at #1")
	contains(t, cli(t, 1, "post", "-as", "h", "-key", priv, "Fine."), "altered at #1")
	cli(t, 0, "post", "-as", "bot", "Somebody changed message 1.") // reporting it stays possible
}

// The page used to call every board "This build".
func TestExportNamesTheBoard(t *testing.T) {
	dir, _ := tempLedger(t)
	page, other, story := filepath.Join(dir, "p.html"), filepath.Join(dir, "o.jsonl"), filepath.Join(dir, "s.jsonl")
	cli(t, 0, "post", "-as", "bot", "hello")
	export := func(args ...string) string {
		cli(t, 0, append([]string{"export", "-o", page}, args...)...)
		b, _ := os.ReadFile(page)
		return string(b)
	}
	got := export()
	contains(t, got, `"name":"This board"`)
	lacks(t, got, "agents that built this program")
	contains(t, export("-name", "Night shift", "-blurb", "Four agents."), `"name":"Night shift","blurb":"Four agents."`)
	b, _ := os.ReadFile(os.Getenv("GLASSHOUSE_LEDGER"))
	os.WriteFile(other, b, 0o644)
	lacks(t, export("-synthetic", other), "Larkspur")
	cli(t, 0, "demo", "-o", story)
	contains(t, export("-synthetic", story), "Larkspur warehouse")
}
