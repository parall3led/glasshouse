package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Third red-team round, on the changes after b52334e and on the push hook. Every
// test here failed when it was written; each showed one problem, fixed since.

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
	hookEnv = []string{"HOME=" + t.TempDir(), "GOCACHE=" + strings.TrimSpace(string(cache)), "GOTOOLCHAIN=local"}
	t.Cleanup(func() { hookEnv = old })
	b, server = newBoard(t, bin), t.TempDir()
	for _, s := range []string{"check.sh", "check-board.sh", "pre-push", "watch", "install-hook.sh"} {
		x, err := os.ReadFile("../../scripts/" + s)
		if err != nil {
			t.Fatal(err)
		}
		b.write("scripts/"+s, string(x))
	}
	b.program()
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

// Second look, at the fixes. Everything from here on failed when it was written.

var advice = regexp.MustCompile(`run: git checkout (\S+) -- (\S+)\. Then`)

// The refusal prints a command that is meant to repair the board. After a rewrite it
// leads in a circle, and its second step is to put the rewritten board back.
func TestRepairAdviceAfterARewrite(t *testing.T) {
	b, _ := hooked(t)
	rewriteBoard(b)
	bad := b.git("rev-parse", "HEAD")
	for range 4 {
		out, err := b.run("git", "push", "origin", "main")
		if err == nil {
			return
		}
		m := advice.FindStringSubmatch(out)
		if m == nil {
			t.Skipf("no advice of this form:\n%s", out)
		}
		if m[1] == bad {
			t.Error("the advice is to put the rewritten board back")
		}
		b.git("checkout", m[1], "--", m[2])
		b.commit()
	}
	t.Error("following the advice four times did not make a push possible")
}

// check-board.sh says that a rewrite "stays red until the old board is put back". Once
// a rewrite is on the server, putting the old board back does not help either.
func TestOldBoardPutBack(t *testing.T) {
	b, _ := hooked(t)
	good := b.git("rev-parse", "HEAD")
	rewriteBoard(b)
	b.git("push", "-q", "--no-verify", "origin", "main")
	b.git("checkout", good, "--", "ledger/build.jsonl")
	b.commit()
	if out, err := b.run("git", "push", "origin", "main"); err != nil {
		t.Errorf("the old board is back, and the push that repairs the server is refused:\n%s", out)
	}
}

// Two branches that each posted cannot be merged and pushed, whatever the merged board says.
func TestMergeOfTwoBranchesThatPosted(t *testing.T) {
	b, _ := hooked(t)
	b.git("checkout", "-q", "-b", "side")
	b.post("side news")
	b.commit()
	b.git("checkout", "-q", "main")
	b.post("main news")
	b.commit()
	b.run("git", "merge", "side") // conflicts
	b.git("checkout", "--ours", "ledger/build.jsonl")
	b.post("side news, posted again")
	b.commit()
	if out, err := b.run("git", "push", "origin", "main"); err != nil {
		t.Errorf("nothing was lost, but the push is refused:\n%s", out)
	}
}

// Without -pub, a message posted as the human is neither listed nor counted. "audit"
// says that such messages are taken on trust. "brief" does not, and prints a receipt.
func TestListWithoutAKeySaysWhatItTrusts(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "Hello.")
	cli(t, 0, "post", "-as", "mark", "-role", "human", "-kind", "finding", "The brakes fail.")
	cli(t, 0, "post", "-as", "bot", "All good.")
	list := cli(t, 0, "brief")
	if !strings.Contains(list, "brakes fail") && !strings.Contains(list, "-pub") && !strings.Contains(list, "trust") {
		t.Errorf("nothing tells the reader that message 2 was left out:\n%s", list)
	}
}

// An empty -only, as from an unset shell variable, turns into "I have read everything".
func TestEmptyOnlyConfirmsEverything(t *testing.T) {
	tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "one")
	cli(t, 0, "post", "-as", "bot", "two")
	cli(t, 2, "ack", "-as", "h", "-only", "", "2")
}

// Last pass, on the rewritten check-board.sh. Everything from here on failed when it was
// written. The version before refused the first push in each of these.

// The check follows first parents only, and whoever makes a merge chooses which parent
// is first. No --no-verify, no --force, and both pushes say "All checks passed".
func TestTwoCheckedPushesReplaceTheBoard(t *testing.T) {
	b, server := hooked(t)
	b.git("checkout", "-q", "--orphan", "other")
	os.Remove(filepath.Join(b.dir, "ledger/build.jsonl"))
	b.post("REWRITTEN")
	rewritten := b.commit()
	b.git("merge", "-q", "--allow-unrelated-histories", "-s", "ours", "main", "-m", "m")
	b.git("checkout", "main", "--", "ledger/build.jsonl")
	b.git("commit", "-q", "--amend", "-m", "merge that keeps the true board")
	if _, err := b.run("git", "push", "origin", "other:main"); err != nil {
		return // refused at once, which is fine
	}
	b.git("checkout", rewritten, "--", "ledger/build.jsonl")
	b.commit()
	refusesRewrite(b, server, "origin", "other:main")
}

// A post on an old copy, then "git pull" with the server's board kept: the first parent
// is the local line, so the local board becomes the measure. The next ordinary push is
// refused, and the repair advice removes a message from the server.
func TestPullAfterPostingOnAnOldCopy(t *testing.T) {
	b, server := hooked(t)
	b.post("server news")
	b.commit()
	if out, err := b.run("git", "push", "origin", "main"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	b.git("checkout", "-q", "-B", "main", "HEAD~1")
	b.post("mine")
	b.commit()
	b.run("git", "merge", "origin/main") // as "git pull" does; the boards conflict
	b.git("checkout", "--theirs", "ledger/build.jsonl")
	b.post("mine, posted again")
	b.commit()
	if _, err := b.run("git", "push", "origin", "main"); err != nil {
		return // refused at once, which is fine
	}
	b.post("ordinary news")
	b.commit()
	out, err := b.run("git", "push", "origin", "main")
	if err == nil {
		return
	}
	t.Errorf("an ordinary post is refused:\n%s", out)
	if m := advice.FindStringSubmatch(out); m != nil {
		b.git("checkout", m[1], "--", m[2])
		b.commit()
		b.run("git", "push", "origin", "main")
		got, _ := exec.Command("git", "-C", server, "show", "main:ledger/build.jsonl").Output()
		if !strings.Contains(string(got), "server news") {
			t.Error("after following the advice, the message \"server news\" is gone from the server")
		}
	}
}

// LIMITS.md: after an unchecked push, "the next checked push follows the board from the
// first commit, unless a force push, or a branch deleted and made again, removed it".
// A merge does it too, and leaves only a warning.
func TestUncheckedMergeHidesARewrite(t *testing.T) {
	b, _ := hooked(t)
	b.git("checkout", "-q", "--orphan", "other")
	os.Remove(filepath.Join(b.dir, "ledger/build.jsonl"))
	b.post("REWRITTEN")
	b.commit()
	b.git("merge", "-q", "--allow-unrelated-histories", "-s", "ours", "main", "-m", "m")
	b.git("push", "-q", "--no-verify", "origin", "other:main")
	b.post("ordinary news")
	b.commit()
	if out, err := b.run("git", "push", "origin", "other:main"); err == nil {
		t.Errorf("a push on top of a rewritten board passed:\n%s", out)
	}
}
