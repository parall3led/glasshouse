package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// These tests push for real, from a scratch repository to a scratch server.
func TestPrePushHook(t *testing.T) {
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

	// start returns a tiny Go program with a board and the hook, pushed once.
	start := func(t *testing.T) (b board, server string) {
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
		b.git("push", "-q", "origin", "main") // before the hook, to save time
		if out, err := b.run("bash", "scripts/install-hook.sh"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return b, server
	}
	push := func(b board, wantOK bool, want string, args ...string) {
		b.t.Helper()
		out, err := b.run("git", append([]string{"push"}, args...)...)
		if (err == nil) != wantOK || !strings.Contains(out, want) {
			b.t.Fatalf("pushed=%v, want pushed=%v and %q in:\n%s", err == nil, wantOK, want, out)
		}
		if left := b.git("worktree", "list"); strings.Count(left, "\n") != 0 {
			b.t.Fatalf("copies were left behind:\n%s", left)
		}
	}
	onServer := func(b board, server, branch string) string {
		out, _ := exec.Command("git", "-C", server, "rev-parse", "--verify", "-q", branch).Output()
		return strings.TrimSpace(string(out))
	}
	hookEnv = []string{"HOME=" + t.TempDir(), "GOCACHE=" + strings.TrimSpace(string(cache)), "GOFLAGS=" + os.Getenv("GOFLAGS"), "GOTOOLCHAIN=local"}
	defer func() { hookEnv = nil }()

	t.Run("good and broken commits", func(t *testing.T) {
		b, server := start(t)
		before := b.git("rev-parse", "HEAD")
		b.post("two")
		good := b.commit()
		push(b, true, "Comparing with the board in commit "+before, "origin", "main") // not with itself

		b.write("x_test.go", "package x\n\nimport \"testing\"\n\nfunc TestX(t *testing.T) { t.Fatal(\"broken\") }\n")
		b.commit()
		b.git("rm", "-q", "--cached", "x_test.go")
		os.Remove(filepath.Join(b.dir, "x_test.go")) // the files on disk are fine, the commit is not
		push(b, false, "the checks failed for main", "origin", "main")
		push(b, false, "the checks failed for other", "origin", "main:other")
		if got := onServer(b, server, "main"); got != good {
			t.Errorf("server has %s, want %s", got, good)
		}
	})
	t.Run("a mess on disk does not matter", func(t *testing.T) {
		b, _ := start(t)
		b.post("two")
		b.commit()
		b.write("mess.go", "this is not Go")
		push(b, true, "All checks passed", "origin", "main")
	})
	t.Run("rewritten board", func(t *testing.T) {
		b, server := start(t)
		before := onServer(b, server, "main")
		b.write("ledger/build.jsonl", strings.Replace(b.read(), "one", "ONE", 1))
		b.commit()
		push(b, false, "the board check failed", "origin", "main")
		b.git("reset", "-q", "--hard", "HEAD~1")
		b.git("commit", "-q", "--amend", "-m", "other history")
		push(b, false, "a force push", "--force", "origin", "main")
		if got := onServer(b, server, "main"); got != before {
			t.Errorf("server has %s, want %s", got, before)
		}
	})
	t.Run("a post taken back again", func(t *testing.T) {
		b, _ := start(t)
		b.post("posted by mistake")
		mistake := b.commit()
		b.git("revert", "--no-edit", "HEAD")
		push(b, false, "git checkout "+mistake+" -- ledger/build.jsonl", "origin", "main")
		b.git("checkout", mistake, "--", "ledger/build.jsonl") // what the message says to do
		b.post("message 2 was a mistake")
		b.commit()
		push(b, true, "All checks passed", "origin", "main")
	})
	t.Run("copies of a killed run are removed", func(t *testing.T) {
		b, _ := start(t)
		old := hookEnv
		defer func() { hookEnv = old }()
		dir := t.TempDir()
		hookEnv = append(slices.Clone(old), "TMPDIR="+dir)
		dead, alive := filepath.Join(dir, "glasshouse-push.dead"), filepath.Join(dir, "glasshouse-push.alive")
		for d, pid := range map[string]int{dead: 1 << 30, alive: os.Getpid()} {
			os.Mkdir(d, 0o755)
			os.WriteFile(filepath.Join(d, "pid"), []byte(fmt.Sprint(pid)), 0o644)
		}
		b.git("worktree", "add", "-q", "--detach", filepath.Join(dead, "tree"))
		b.post("two")
		b.commit()
		push(b, true, "All checks passed", "origin", "main")
		if left, _ := os.ReadDir(dir); len(left) != 1 || left[0].Name() != "glasshouse-push.alive" {
			t.Errorf("left: %v", left)
		}
	})
	t.Run("a merge the wrong way round, put right as told", func(t *testing.T) {
		b, server := start(t)
		b.post("server news")
		b.commit()
		b.git("push", "-q", "--no-verify", "origin", "main") // sound, only to save time
		b.git("checkout", "-q", "-B", "main", "HEAD~1")
		b.post("mine")
		b.commit()
		b.write("work.go", "package x\n")
		b.commit()
		b.run("git", "merge", "origin/main") // the boards conflict
		b.git("checkout", "--theirs", "ledger/build.jsonl")
		b.post("mine, posted again")
		b.commit()
		out, err := b.run("git", "push", "origin", "main")
		m := regexp.MustCompile(`git checkout (\S+), then git merge --no-ff (\S+), then git push origin (\S+)\.`).FindStringSubmatch(out)
		if err == nil || m == nil {
			t.Fatalf("no advice, or not refused:\n%s", out)
		}
		b.git("checkout", "-q", m[1])
		b.git("merge", "-q", "--no-ff", "--no-edit", m[2])
		push(b, true, "All checks passed", "origin", m[3])
		got, _ := exec.Command("git", "-C", server, "show", "main:ledger/build.jsonl").Output()
		work, _ := exec.Command("git", "-C", server, "show", "main:work.go").Output()
		if !strings.Contains(string(got), "server news") || !strings.Contains(string(got), "mine, posted again") || len(work) == 0 {
			t.Errorf("something was lost:\n%s\n%s", got, work)
		}
		b.post("ordinary news")
		b.commit()
		push(b, true, "All checks passed", "origin", m[3])
	})
	t.Run("a board that began as an empty file", func(t *testing.T) {
		b, _ := start(t)
		b.git("checkout", "-q", "--orphan", "fresh")
		b.write("ledger/build.jsonl", "")
		b.commit()
		b.post("first")
		b.commit()
		push(b, true, "All checks passed", "origin", "fresh")
	})
	t.Run("several branches, a new one and a deleted one", func(t *testing.T) {
		b, server := start(t)
		b.post("two")
		b.commit()
		b.git("branch", "extra")
		push(b, true, "to main", "origin", "main", "extra")
		push(b, true, "nothing to check", "origin", ":extra")
		if got := onServer(b, server, "extra"); got != "" {
			t.Errorf("extra is still there: %s", got)
		}
	})
	t.Run("a branch without the scripts is refused", func(t *testing.T) {
		b, _ := start(t)
		b.git("rm", "-rq", "scripts")
		b.commit()
		push(b, false, "has no scripts/pre-push", "origin", "main")
	})
	t.Run("from another worktree", func(t *testing.T) {
		b, server := start(t)
		side := filepath.Join(t.TempDir(), "side")
		b.git("worktree", "add", "-q", "-b", "side", side)
		w := b
		w.dir = side
		w.write("y.go", "package  x\n")
		w.commit()
		out, err := w.run("git", "push", "origin", "side")
		if err == nil || !strings.Contains(out, "Run gofmt") || onServer(b, server, "side") != "" {
			t.Errorf("%v\n%s", err, out)
		}

		// The commit that is pushed counts, not the one this worktree stands on. Git
		// tells a hook in a worktree to look at the worktree.
		before := onServer(b, server, "main")
		b.write("ledger/build.jsonl", strings.Replace(b.read(), "one", "ONE", 1))
		b.commit()
		out, err = w.run("git", "push", "origin", "main")
		if err == nil || !strings.Contains(out, "the board check failed") || onServer(b, server, "main") != before {
			t.Errorf("a rewritten board got through: %v\n%s", err, out)
		}
	})
	t.Run("a push that skips the checks is noticed", func(t *testing.T) {
		b, server := start(t)
		quiet := func(out string) {
			t.Helper()
			if strings.Contains(out, "GLASSHOUSE") {
				t.Errorf("should have stayed quiet:\n%s", out)
			}
		}
		b.post("two")
		b.commit()
		out, _ := b.run("git", "push", "origin", "main")
		quiet(out)
		other := b
		other.dir = filepath.Join(t.TempDir(), "other")
		b.git("clone", "-q", server, other.dir)
		if out, err := other.run("bash", "scripts/install-hook.sh"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}

		b.post("three")
		b.commit()
		out, _ = b.run("git", "push", "--no-verify", "origin", "main")
		contains(t, out, "origin/main was pushed without the checks")
		lacks(t, out, "WARNING")
		out, _ = other.run("git", "pull", "-q") // sound news from someone else
		quiet(out)

		b.write("ledger/build.jsonl", strings.Replace(b.read(), "two", "TWO", 1))
		b.commit()
		out, _ = b.run("git", "push", "--no-verify", "origin", "main")
		contains(t, out, "the board on origin/main is not the one before it")
		out, _ = other.run("git", "fetch")
		contains(t, out, "the board on origin/main is not the one before it")
		contains(t, out, "by t, ") // who
		contains(t, out, "line 2 was changed")
		out, _ = other.run("git", "fetch")
		quiet(out) // once is enough

		b.git("reset", "-q", "--hard", "HEAD~2") // back to two messages, and other news
		b.write("ledger/build.jsonl", strings.Replace(b.read(), "one", "ONE", 1))
		b.commit()
		b.run("git", "push", "--no-verify", "--force", "origin", "main")
		out, _ = other.run("git", "fetch")
		contains(t, out, "the board on origin/main is not the one before it")
		contains(t, out, "forced update")
		out, _ = other.run("git", "commit", "--allow-empty", "-m", "own work goes on")
		quiet(out)
	})
	t.Run("what could not be looked at is looked at later", func(t *testing.T) {
		b, server := start(t)
		other := b
		other.dir = filepath.Join(t.TempDir(), "other")
		b.git("clone", "-q", server, other.dir)
		if out, err := other.run("bash", "scripts/install-hook.sh"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		// rewrite pushes a changed board past the checks.
		rewrite := func(from, to string) {
			b.write("ledger/build.jsonl", strings.Replace(b.read(), from, to, 1))
			b.commit()
			b.run("git", "push", "--no-verify", "origin", "main")
		}
		again := func(want string) {
			t.Helper()
			out, err := other.run("bash", "scripts/watch")
			if err != nil || (want == "") != (out == "") || !strings.Contains(out, want) {
				t.Errorf("%v, want %q in:\n%s", err, want, out)
			}
		}
		again("")
		sound := b.read()

		// The checker does not build here. That is no reason to accuse anybody.
		good := other.git("rev-parse", "HEAD")
		other.write("cmd/glasshouse/main.go", "package main\n\nfunc main() { half")
		other.commit()
		rewrite("one", "ONE")
		out, _ := other.run("git", "fetch")
		contains(t, out, "could not be compared, because the checker cannot be built here")
		lacks(t, out, "WARNING")
		again("could not be compared")
		other.git("reset", "-q", "--hard", good)
		again("the board on origin/main is not the one before it")
		again("")

		// A branch without the script is checked out while more of it arrives.
		other.git("rm", "-rq", "scripts")
		other.commit()
		b.post("two")
		b.commit()
		b.run("git", "push", "--no-verify", "origin", "main")
		out, _ = other.run("git", "fetch")
		contains(t, out, "this branch has no scripts/watch")
		other.git("reset", "-q", "--hard", good)
		again("the board on origin/main is not the one before it") // still

		// Put right, it is quiet again, and the last sound board is the measure.
		b.write("ledger/build.jsonl", sound)
		b.post("three")
		b.commit()
		b.run("git", "push", "--no-verify", "origin", "main")
		out, _ = other.run("git", "fetch")
		lacks(t, out, "GLASSHOUSE")

		// main is deleted and comes back with another past.
		b.git("--git-dir", server, "config", "receive.denyDeleteCurrent", "ignore")
		b.git("push", "-q", "--no-verify", "origin", "main:side", ":main")
		out, _ = other.run("git", "fetch", "--prune")
		lacks(t, out, "GLASSHOUSE")
		b.git("checkout", "-q", "--orphan", "fresh")
		os.Remove(filepath.Join(b.dir, "ledger/build.jsonl"))
		b.post("another past")
		b.commit()
		b.run("git", "push", "--no-verify", "origin", "fresh:main")
		out, _ = other.run("git", "fetch")
		contains(t, out, "the board on origin/main is not the one before it")
	})
	t.Run("other servers, strange branches and a damaged memory", func(t *testing.T) {
		b, server := start(t)
		second := t.TempDir()
		b.git("clone", "-q", "--bare", server, second)
		other := b
		other.dir = filepath.Join(t.TempDir(), "other")
		b.git("clone", "-q", server, other.dir)
		if out, err := other.run("bash", "scripts/install-hook.sh"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}

		// A copy of the project elsewhere holds the same board, and later a rewritten one.
		b.git("remote", "add", "team/copy", second)
		out, err := b.run("git", "fetch", "team/copy")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		lacks(t, out, "GLASSHOUSE")
		b.post("two")
		b.commit()
		out, _ = b.run("git", "push", "team/copy", "main") // checked
		contains(t, out, "All checks passed")
		lacks(t, out, "GLASSHOUSE")
		b.write("ledger/build.jsonl", strings.Replace(b.read(), "one", "ONE", 1))
		b.commit()
		b.run("git", "push", "--no-verify", "team/copy", "main")
		other.git("remote", "add", "copy", second)
		out, _ = other.run("git", "fetch", "copy")
		contains(t, out, "the board on copy/main is not the one before it")

		// A new branch with another past.
		b.git("checkout", "-q", "--orphan", "fresh")
		os.Remove(filepath.Join(b.dir, "ledger/build.jsonl"))
		b.post("another past")
		b.commit()
		b.run("git", "push", "--no-verify", "origin", "fresh")
		out, _ = other.run("git", "fetch", "origin")
		contains(t, out, "origin/fresh shares no history with main and brings a board of its own")

		// Rubbish in the memory is not blamed on whoever pushed.
		watched := filepath.Join(other.dir, ".git/glasshouse-watched")
		os.WriteFile(watched, []byte("refs/remotes/origin/main rubbish rubbish\nhalf a\n\n"), 0o644)
		b.git("checkout", "-q", "-B", "main", "origin/main")
		b.post("sound news")
		b.commit()
		b.run("git", "push", "--no-verify", "origin", "main")
		out, _ = other.run("git", "fetch", "origin", "main")
		contains(t, out, "is damaged")
		lacks(t, out, "the board on origin/main")
		out, _ = other.run("bash", "scripts/watch")
		if strings.Contains(out, "origin/main") {
			t.Errorf("not once and for all:\n%s", out)
		}
	})
	t.Run("branches made and deleted are no news", func(t *testing.T) {
		b, server := start(t)
		other := b
		other.dir = filepath.Join(t.TempDir(), "other")
		b.git("clone", "-q", server, other.dir)
		if out, err := other.run("bash", "scripts/install-hook.sh"); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		for _, text := range []string{"tried this", "tried that"} { // the same name, made afresh from main
			b.git("checkout", "-q", "-B", "try", "main")
			b.post(text)
			b.commit()
			b.git("push", "-q", "--no-verify", "origin", "try", "main:plain")
			out, _ := other.run("git", "fetch")
			lacks(t, out, "GLASSHOUSE")
			b.git("push", "-q", "--no-verify", "origin", ":try", ":plain")
			out, _ = other.run("git", "fetch", "--prune")
			lacks(t, out, "GLASSHOUSE")
		}
	})
	t.Run("installing", func(t *testing.T) {
		b, _ := start(t)
		if out, err := b.run("bash", "scripts/install-hook.sh"); err != nil {
			t.Errorf("a second time: %v\n%s", err, out)
		}
		b.write(".git/hooks/pre-push", "#!/bin/sh\nexit 0\n")
		if out, err := b.run("bash", "scripts/install-hook.sh"); err == nil || !strings.Contains(out, "already exists") {
			t.Errorf("replaced somebody's hook: %v\n%s", err, out)
		}
		os.Remove(filepath.Join(b.dir, ".git/hooks/pre-push"))
		b.write(".git/hooks/reference-transaction", "#!/bin/sh\nexit 0\n")
		if out, err := b.run("bash", "scripts/install-hook.sh"); err == nil || !strings.Contains(out, "reference-transaction already exists") {
			t.Errorf("replaced somebody's hook: %v\n%s", err, out)
		}
		b.git("config", "core.hooksPath", "elsewhere")
		if out, err := b.run("bash", "scripts/install-hook.sh"); err == nil || !strings.Contains(out, "elsewhere") {
			t.Errorf("installed where Git does not look: %v\n%s", err, out)
		}
	})
}

// program makes b a small Go module. The hook builds the board checker from the commit
// it checks, so there is one that calls the real program.
func (b board) program() {
	b.write("go.mod", "module x\n\ngo 1.27\n")
	b.write("x.go", "package x\n")
	b.write("cmd/glasshouse/main.go", fmt.Sprintf(`package main

import (
	"os"
	"os/exec"
)

func main() {
	c := exec.Command(%q, os.Args[1:]...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if c.Run() != nil {
		os.Exit(1)
	}
}
`, b.bin))
}

// hookEnv lets the checks inside the hook find Go's build cache.
var hookEnv []string

func (b board) run(name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Dir, c.Env = b.dir, b.env(hookEnv...)
	out, err := c.CombinedOutput()
	return string(out), err
}
