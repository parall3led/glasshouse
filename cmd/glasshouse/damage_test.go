package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDamagedLineDoesNotStopReading(t *testing.T) {
	dir, led := tempLedger(t)
	page := filepath.Join(dir, "p.html")
	for _, s := range []string{"one", "two", "three", "four"} {
		cli(t, 0, "post", "-as", "bot", "message "+s)
	}
	good, _ := os.ReadFile(led)
	lines := bytes.SplitAfter(good, []byte("\n"))
	replaced := bytes.Join([][]byte{lines[0], []byte("{oops \x1b[2J\n"), lines[2], lines[3]}, nil)
	for name, c := range map[string]struct {
		file []byte
		seq  string // where the damage is reported
		all  bool   // every original message is still there
	}{
		"in place of a message": {replaced, "#2", false},
		"inserted":              {bytes.Join([][]byte{lines[0], []byte("[]\n"), lines[1], lines[2], lines[3]}, nil), "#2", true},
		"at the end":            {append(bytes.Clone(good), "{\"seq\":5,\"te"...), "#5", true},
	} {
		os.WriteFile(led, c.file, 0o644)
		got := cli(t, 1, "read")
		contains(t, got, "message one")
		contains(t, got, "message four")
		contains(t, got, "WARNING")
		if c.all {
			contains(t, got, "message two")
		}
		contains(t, cli(t, 1, "read", "-since", "3"), "message four")
		got = cli(t, 1, "verify")
		contains(t, got, "ALTERED "+c.seq+": line")
		lacks(t, got, "\x1b")
		if n := strings.Count(got, "ALTERED"); n != 1 {
			t.Errorf("%s: one bad line reported as %d problems:\n%s", name, n, got)
		}
		contains(t, cli(t, 0, "audit"), "ALTERED "+c.seq)
		cli(t, 1, "audit", "-strict")
		contains(t, cli(t, 0, "export", "-o", page), "WARNING")
		html, _ := os.ReadFile(page)
		contains(t, string(html), "message four")
		contains(t, string(html), "This record was altered")
		contains(t, cli(t, 1, "post", "-as", "bot", "x"), "nothing was posted")
		cli(t, 1, "anchor")
		if after, _ := os.ReadFile(led); !bytes.Equal(after, c.file) {
			t.Errorf("%s: a command changed the damaged file", name)
		}
	}
}

func TestStrictNeedsProofOfTheHuman(t *testing.T) {
	dir, _ := tempLedger(t)
	priv, pub := filepath.Join(dir, "k"), filepath.Join(dir, "k.pub")
	cli(t, 0, "keygen", "-private", priv, "-public", pub)
	cli(t, 0, "post", "-as", "mark", "-key", priv, "Please tidy the docs.")
	cli(t, 0, "audit", "-strict", "-pub", pub)
	cli(t, 0, "verify", "-pub", pub)
	contains(t, cli(t, 1, "audit", "-require-key"), "no public key was given")
	cli(t, 0, "audit", "-require-key", "-pub", pub)

	// Openly relayed words fail verify, which asks for proof, but not the audit.
	cli(t, 0, "post", "-as", "mark", "-role", "human", "-relayed-by", "lead", "Thanks.")
	cli(t, 0, "audit", "-strict", "-pub", pub)
	contains(t, cli(t, 1, "verify", "-pub", pub), "UNPROVEN #2")

	cli(t, 0, "post", "-as", "mark", "-role", "human", "Looks good.")
	contains(t, cli(t, 1, "audit", "-strict", "-pub", pub), "1 message posted as the human without proof")
	cli(t, 0, "audit", "-pub", pub)
	var rep struct{ Altered []any }
	if err := json.Unmarshal([]byte(cli(t, 0, "audit", "-json")), &rep); err != nil {
		t.Fatal(err)
	}
}
