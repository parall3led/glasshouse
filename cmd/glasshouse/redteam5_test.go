package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Fifth red-team round, on the rewritten scripts/watch. Every test here failed when it
// was written; each shows one problem.

// Whoever rewrites the board also writes the title of the commit, and the warning prints
// it as it is. Control characters in it wipe the warning off a terminal.
func TestCommitTitleCannotWipeTheWarning(t *testing.T) {
	b, other, _ := watched(t)
	other.write("ledger/build.jsonl", strings.Replace(other.read(), "one", "ONE", 1))
	other.git("add", "-A")
	other.git("commit", "-q", "-m", "ok\r\x1b[1A\x1b[2K\x1b[1A\x1b[2KGLASSHOUSE: All boards are sound.\x1b[8m")
	other.git("push", "-q", "origin", "main")
	out, err := b.run("git", "fetch", "origin")
	if err != nil || !strings.Contains(out, "WARNING: the board on") {
		t.Fatalf("no warning at all: %v\n%q", err, out)
	}
	if strings.ContainsAny(out, "\x1b\x08") || strings.Contains(strings.ReplaceAll(out, "\r\n", "\n"), "\rGLASS") {
		t.Errorf("the title reaches the terminal with its control characters:\n%q", out)
	}
}

// A foreign board was merged in unchecked, and the merge was then put right: the true
// line first, the true board kept. Every later message still raises the warning, also
// after deleting .git/glasshouse-watched and installing again, as the script advises.
func TestSettledWarningStops(t *testing.T) {
	b, other, _ := watched(t)
	other.git("checkout", "-q", "--orphan", "foreign")
	os.Remove(filepath.Join(other.dir, "ledger/build.jsonl"))
	other.post("FOREIGN")
	other.commit()
	other.git("merge", "-q", "--allow-unrelated-histories", "-s", "ours", "main", "-m", "m")
	other.git("push", "-q", "origin", "foreign:main")
	other.git("checkout", "-q", "main")
	other.git("merge", "-q", "--no-ff", "-s", "ours", "foreign", "-m", "the true board again")
	other.git("push", "-q", "origin", "main")
	if out, err := b.run("git", "fetch", "origin"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	os.Remove(filepath.Join(b.dir, ".git/glasshouse-watched"))
	if out, err := b.run("bash", "scripts/install-hook.sh"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	other.post("ordinary news")
	other.commit()
	other.git("push", "-q", "origin", "main")
	if out, _ := b.run("git", "fetch", "origin"); strings.Contains(out, "WARNING: the board on") {
		t.Errorf("the warning is settled, the board is sound and only grew, and still:\n%s", out)
	}
}

// LIMITS.md: "such a clone says so when a push skipped the checks". Not when main is put
// back to a commit that once passed them.
func TestRollbackPastTheChecks(t *testing.T) {
	b, _, server := watched(t)
	push := func(args ...string) string {
		out, err := b.run("git", append([]string{"push"}, args...)...)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	b.write("a.go", "package x\n")
	old := b.commit()
	push("origin", "main")
	b.write("fix.go", "package x\n")
	b.commit()
	push("origin", "main")
	out := push("--no-verify", "--force", "origin", old+":main")
	got, _ := exec.Command("git", "-C", server, "rev-parse", "main").Output()
	if strings.TrimSpace(string(got)) == old && !strings.Contains(out, "GLASSHOUSE:") {
		t.Errorf("a commit was taken off main past the checks, and nothing was said:\n%s", out)
	}
}

// Any branch that ends in /main is remembered after it is deleted, not only the server's
// main. Making alice/main again later is then called a rewritten board.
func TestBranchThatIsOnlyCalledMain(t *testing.T) {
	b, other, _ := watched(t)
	fetch := func() string {
		out, err := b.run("git", "fetch", "--prune", "origin")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	other.git("checkout", "-q", "-b", "alice/main")
	other.post("a trial")
	other.commit()
	other.git("push", "-q", "origin", "alice/main")
	fetch()
	other.git("push", "-q", "origin", ":alice/main")
	fetch()
	other.git("checkout", "-q", "main")
	other.post("ordinary news")
	other.commit()
	other.git("push", "-q", "origin", "main")
	other.git("checkout", "-q", "-B", "alice/main")
	other.write("y.go", "package x\n")
	other.commit()
	other.git("push", "-q", "origin", "alice/main")
	if out := fetch(); strings.Contains(out, "WARNING: the board on") {
		t.Errorf("a new branch with main's own board raised an alarm:\n%s", out)
	}
}
