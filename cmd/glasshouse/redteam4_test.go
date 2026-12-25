package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Fourth red-team round, on what brief remembers and on scripts/watch. Every test here
// failed when it was written; each shows one problem.

// seen.go: "A board that was rewritten since is then noticed, no matter how it was done."
func TestBoardSwappedForALink(t *testing.T) {
	dir, led := tempLedger(t)
	cli(t, 0, "post", "-as", "bot", "The brakes failed.")
	cli(t, 0, "brief")
	os.Remove(led)
	other := filepath.Join(dir, "other.jsonl")
	t.Setenv("GLASSHOUSE_LEDGER", other)
	cli(t, 0, "post", "-as", "bot", "The brakes are fine.")
	if err := os.Symlink(other, led); err != nil {
		t.Skip(err)
	}
	t.Setenv("GLASSHOUSE_LEDGER", led)
	contains(t, cli(t, 1, "brief"), "not the board you saw last")
}

// A damaged memory stops brief for good. One form of it is a crash, and -forget does not
// help, nor does the message say that the file can be deleted.
func TestDamagedMemoryCanBeForgotten(t *testing.T) {
	for _, text := range []string{"null", "", "{"} {
		t.Run(text, func(t *testing.T) {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("brief crashed: %v", p)
				}
			}()
			tempLedger(t)
			cli(t, 0, "post", "-as", "bot", "hello")
			cli(t, 0, "brief")
			file, err := seenFile()
			if err != nil {
				t.Skip(err)
			}
			if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
			cli(t, 0, "brief", "-forget")
			cli(t, 0, "brief")
		})
	}
}

// Each brief writes back the whole memory, so briefs of different boards at the same
// time forget each other's.
func TestBriefsAtTheSameTimeRememberEveryBoard(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "glasshouse")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil { // before HOME changes, for the build cache
		t.Skipf("%v\n%s", err, out)
	}
	dir, _ := tempLedger(t)
	const boards = 30
	for i := range boards {
		t.Setenv("GLASSHOUSE_LEDGER", filepath.Join(dir, fmt.Sprintf("b%d.jsonl", i)))
		cli(t, 0, "post", "-as", "bot", "hello")
	}
	var wg sync.WaitGroup
	for i := range boards {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := exec.Command(bin, "brief")
			c.Env = append(os.Environ(), "GLASSHOUSE_LEDGER="+filepath.Join(dir, fmt.Sprintf("b%d.jsonl", i)))
			c.Run()
		}()
	}
	wg.Wait()
	file, err := seenFile()
	if err != nil {
		t.Skip(err)
	}
	b, _ := os.ReadFile(file)
	if n := strings.Count(string(b), ".jsonl"); n != boards {
		t.Errorf("%d of %d boards are remembered", n, boards)
	}
}

// watched is hooked with scripts/watch, and a second clone that pushes without hooks.
func watched(t *testing.T) (b, other board, server string) {
	b, server = hooked(t)
	x, err := os.ReadFile("../../scripts/watch")
	if err != nil {
		t.Fatal(err)
	}
	b.write("scripts/watch", string(x))
	b.commit()
	if out, err := b.run("git", "push", "-q", "--no-verify", "origin", "main"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	other = b
	other.dir = filepath.Join(t.TempDir(), "other")
	b.git("clone", "-q", server, other.dir)
	return b, other, server
}

// The checker is built from the files on disk. If they do not compile just then, or Go is
// not on the PATH, as in an editor that fetches by itself, honest news raises the warning
// "do not build on it, and tell a human".
func TestWatchWhileTheFilesOnDiskAreBroken(t *testing.T) {
	b, other, _ := watched(t)
	other.post("ordinary news")
	other.commit()
	other.git("push", "-q", "origin", "main")
	b.write("cmd/glasshouse/main.go", "package main\n\nfunc main() { half a line")
	// The real hook runs without GLASSHOUSE_BIN; watch removes it as well.
	out, err := b.run("git", "fetch", "origin")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "WARNING: the board on") {
		t.Errorf("honest news raised an alarm:\n%s", out)
	}
}

// A commit counts as checked once it was pushed anywhere. As a new branch, a rewritten
// board passes with a warning; after that the same commit can replace main in silence.
func TestCheckedOnAnotherBranch(t *testing.T) {
	b, _, server := watched(t)
	b.git("checkout", "-q", "--orphan", "other")
	os.Remove(filepath.Join(b.dir, "ledger/build.jsonl"))
	b.post("REWRITTEN")
	b.commit()
	if out, err := b.run("git", "push", "origin", "other:harmless"); err != nil {
		t.Skipf("refused at once, which is fine:\n%s", out)
	}
	out, _ := b.run("git", "push", "--no-verify", "--force", "origin", "other:main")
	got, _ := exec.Command("git", "-C", server, "show", "main:ledger/build.jsonl").Output()
	if strings.Contains(string(got), "REWRITTEN") && !strings.Contains(out, "GLASSHOUSE:") {
		t.Errorf("main was replaced past the checks, and nothing was said:\n%s", out)
	}
}

// LIMITS.md: "such a clone says so when a push skipped the checks". Not while a branch
// without scripts/watch is checked out, and nothing says that nobody is watching.
func TestWatchOnABranchWithoutTheScript(t *testing.T) {
	b, _, _ := watched(t)
	b.git("rm", "-rq", "scripts")
	b.commit()
	out, err := b.run("git", "push", "--no-verify", "origin", "main")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "GLASSHOUSE:") {
		t.Errorf("an unchecked push was not noticed:\n%s", out)
	}
}
