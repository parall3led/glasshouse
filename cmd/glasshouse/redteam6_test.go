package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Sixth red-team round, on the last changes to scripts/watch and check-board.sh. Every
// test here failed when it was written; each shows one problem.

// plain deletes what it finds once, so a control character hidden inside another one is
// put together by the deletion. git commit cleans such titles, git hash-object does not.
func TestControlCharacterInsideAnother(t *testing.T) {
	b, other, _ := watched(t)
	other.write("ledger/build.jsonl", strings.Replace(other.read(), "one", "ONE", 1))
	other.commit()
	raw := other.git("cat-file", "commit", "HEAD")
	head, _, _ := strings.Cut(raw, "\n\n")
	file := filepath.Join(t.TempDir(), "commit")
	if err := os.WriteFile(file, []byte(head+"\n\nok\xc2\xc2\x9b\x9b2K\xe2\x80\xe2\x80\xae\xaeturned\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	other.git("push", "-q", "origin", other.git("hash-object", "-t", "commit", "-w", file)+":refs/heads/main")
	out, err := b.run("git", "fetch", "origin")
	if err != nil || !strings.Contains(out, "WARNING: the board on") {
		t.Fatalf("no warning at all: %v\n%q", err, out)
	}
	for _, bad := range []string{"\u009b", "\u202e"} {
		if strings.Contains(out, bad) {
			t.Errorf("%+q reaches the terminal in %q", bad, out)
		}
	}
}

// A colleague deletes a branch after a squash merge. Whoever uses the name again before
// the next fetch makes an ordinary, checked push, and is told that a force push took
// commits off.
func TestBranchNameUsedAgain(t *testing.T) {
	b, other, _ := watched(t)
	push := func() string {
		out, err := b.run("git", "push", "origin", "fix")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return out
	}
	b.git("checkout", "-q", "-b", "fix")
	b.write("one.go", "package x\n")
	b.commit()
	push()
	other.git("push", "-q", "origin", ":fix")
	b.git("checkout", "-q", "-B", "fix", "main")
	b.write("two.go", "package x\n")
	b.commit()
	if out := push(); strings.Contains(out, "A force push took") {
		t.Errorf("an ordinary checked push:\n%s", out)
	}
}

// In a shallow clone, "git fetch --depth 1" cuts the old commit off here, not on the server.
func TestShallowFetchIsNoForcePush(t *testing.T) {
	b, other, server := watched(t)
	small := b
	small.dir = filepath.Join(t.TempDir(), "small")
	b.git("clone", "-q", "--depth", "1", "file://"+server, small.dir)
	if out, err := small.run("bash", "scripts/install-hook.sh"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	other.write("y.go", "package x\n")
	other.commit()
	other.git("push", "-q", "origin", "main")
	out, err := small.run("git", "fetch", "--depth", "1", "origin")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "A force push took") {
		t.Errorf("one ordinary commit was added:\n%s", out)
	}
}

// A human types the line into .git/glasshouse-settled by hand. Without a line break after
// it, or with the one Windows writes, it is ignored, and nothing says so.
func TestSettledLineWithoutALineBreak(t *testing.T) {
	for name, end := range map[string]string{"none": "", "Windows": "\r\n"} {
		t.Run(name, func(t *testing.T) {
			b, _, _ := watched(t)
			b.git("checkout", "-q", "--orphan", "foreign")
			os.Remove(filepath.Join(b.dir, "ledger/build.jsonl"))
			b.post("FOREIGN")
			foreign := b.commit()
			b.git("checkout", "-q", "main")
			b.git("merge", "-q", "--no-ff", "--allow-unrelated-histories", "-s", "ours", "foreign", "-m", "m")
			b.write(".git/glasshouse-settled", foreign+end)
			c := exec.Command("bash", "scripts/check-board.sh")
			c.Dir, c.Env = b.dir, b.env("BEFORE="+b.git("rev-parse", "HEAD~1"), "BRANCH=main", "DEFAULT_BRANCH=main")
			if out, err := c.CombinedOutput(); err != nil {
				t.Errorf("the settled board is still refused:\n%s", out)
			}
		})
	}
}
