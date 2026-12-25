package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Third red-team round, on the changes after b52334e and on the push hook. Every
// test here failed when it was written; each shows one problem.

// The printed command signs "Read everything up to #3" with the human's key, although
// the list never showed message 2, which an agent filed as the human's words.
func TestPrintedReceiptCoversAMessageItNeverShowed(t *testing.T) {
	dir, _ := tempLedger(t)
	priv := filepath.Join(dir, "k")
	cli(t, 0, "keygen", "-private", priv, "-public", priv+".pub")
	cli(t, 0, "post", "-as", "bot", "Hello.")
	cli(t, 0, "post", "-as", "mark", "-role", "human", "-relayed-by", "bot", "-kind", "finding", "The brakes fail at every third stop.")
	cli(t, 0, "post", "-as", "bot", "All tests pass.")
	list := cli(t, 0, "brief", "-pub", priv+".pub")
	if !strings.Contains(list, "brakes fail") && !strings.Contains(list, "not on this list") && !strings.Contains(list, "-only") {
		t.Errorf("message 2 is neither shown nor counted, and the receipt covers it:\n%s", list)
	}
}

// Refs can hold any text. The list counts their words but does not show them.
func TestListShowsRefs(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "-kind", "finding", "-refs", "The brakes failed and one person was hurt", "Done.")
	contains(t, cli(t, 0, "brief"), "one person was hurt")
}

// "ack 1" refuses an altered board. "ack -only 1" is a note, so without a key it is accepted.
func TestOnlyReceiptOnAnAlteredBoard(t *testing.T) {
	_, led := tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "Two tests fail.")
	b, _ := os.ReadFile(led)
	os.WriteFile(led, []byte(strings.Replace(string(b), "Two tests fail", "All tests pass", 1)), 0o644)
	cli(t, 1, "ack", "-as", "h", "1")
	cli(t, 1, "ack", "-as", "h", "-only", "1")
}

// The help says that -anchor refuses "if the board changed since then". It does not
// look at messages after the anchor, even when the receipt covers them.
func TestReceiptBeyondItsAnchor(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "one")
	anchor := strings.TrimSpace(cli(t, 0, "anchor"))
	cli(t, 0, "post", "-as", "bot", "two")
	cli(t, 1, "ack", "-as", "h", "-anchor", anchor, "2")
	cli(t, 1, "ack", "-as", "h", "-anchor", "0:", "2")
}

// A flag after the text is refused only if it is spelt right.
func TestMisspeltFlagAfterTheText(t *testing.T) {
	tempLedger(t)
	cli(t, 2, "post", "-as", "bot", "The brakes fail.", "-knd", "finding")
}

// hooked returns a tiny Go program with a board and the push hook, pushed once.
func hooked(t *testing.T) (b board, server string) {
	for _, tool := range []string{"bash", "git", "go", "gofmt"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool, "is not installed")
		}
	}
	bin := filepath.Join(t.TempDir(), "glasshouse")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	cache, err := exec.Command("go", "env", "GOCACHE").Output()
	if err != nil {
		t.Fatal(err)
	}
	old := hookEnv
	hookEnv = []string{"GOCACHE=" + strings.TrimSpace(string(cache)), "GOTOOLCHAIN=local"}
	t.Cleanup(func() { hookEnv = old })
	b, server = newBoard(t, bin), t.TempDir()
	for _, s := range []string{"check.sh", "check-board.sh", "pre-push", "install-hook.sh"} {
		x, err := os.ReadFile("../../scripts/" + s)
		if err != nil {
			t.Fatal(err)
		}
		b.write("scripts/"+s, string(x))
	}
	b.write("go.mod", "module x\n\ngo 1.27\n")
	b.write("x.go", "package x\n")
	b.git("init", "-q", "--bare", "-b", "main", server)
	b.git("remote", "add", "origin", server)
	b.post("one")
	b.commit()
	b.git("push", "-q", "origin", "main")
	if out, err := b.run("bash", "scripts/install-hook.sh"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return b, server
}

func rewriteBoard(b board) {
	b.write("ledger/build.jsonl", strings.Replace(b.read(), "one", "REWRITTEN", 1))
	b.commit()
}

func refusesRewrite(b board, server string, push ...string) {
	b.t.Helper()
	out, _ := b.run("git", append([]string{"push"}, push...)...)
	got, err := exec.Command("git", "-C", server, "show", "main:ledger/build.jsonl").Output()
	if err != nil {
		b.t.Fatal(err)
	}
	if strings.Contains(string(got), "REWRITTEN") {
		b.t.Errorf("the rewritten board is on the server; the hook said:\n%s", out)
	}
}

// Git shows a replacement to the hook but sends the original object.
func TestHookIsBlindToReplacedObjects(t *testing.T) {
	t.Run("the board", func(t *testing.T) {
		b, server := hooked(t)
		good := b.git("rev-parse", "HEAD:ledger/build.jsonl")
		rewriteBoard(b)
		b.git("replace", b.git("rev-parse", "HEAD:ledger/build.jsonl"), good)
		refusesRewrite(b, server, "origin", "main")
	})
	t.Run("the history, without --force", func(t *testing.T) {
		b, server := hooked(t)
		before, good := b.git("rev-parse", "HEAD"), b.git("rev-parse", "HEAD:ledger/build.jsonl")
		b.git("checkout", "-q", "--orphan", "other")
		rewriteBoard(b)
		b.git("replace", b.git("rev-parse", "HEAD:ledger/build.jsonl"), good)
		b.git("replace", "--graft", "HEAD", before)
		refusesRewrite(b, server, "origin", "other:main")
	})
}

// check-board.sh takes settings from variables that the hook passes on from the shell.
func TestHookPassesOnVariablesThatDisarmIt(t *testing.T) {
	t.Run("BOARD", func(t *testing.T) {
		b, server := hooked(t)
		b.write("notes.jsonl", b.read())
		rewriteBoard(b)
		hookEnv = append(hookEnv, "BOARD=notes.jsonl")
		refusesRewrite(b, server, "origin", "main")
	})
	t.Run("GLASSHOUSE_BIN", func(t *testing.T) {
		b, server := hooked(t)
		rewriteBoard(b)
		hookEnv = append(hookEnv, "GLASSHOUSE_BIN=true")
		refusesRewrite(b, server, "origin", "main")
	})
}

// A post that is committed and then reverted passes the hook. From then on every push
// is refused, and the hook also refuses the force push that would undo it.
func TestRevertedPostLocksTheBranch(t *testing.T) {
	b, _ := hooked(t)
	b.post("posted by mistake")
	b.commit()
	b.git("revert", "--no-edit", "HEAD")
	if out, err := b.run("git", "push", "origin", "main"); err != nil {
		t.Skipf("refused at once, which is fine:\n%s", out)
	}
	b.post("ordinary news")
	b.commit()
	if out, err := b.run("git", "push", "origin", "main"); err != nil {
		t.Errorf("the hook let the revert through and now refuses an ordinary post:\n%s", out)
	}
}
