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
