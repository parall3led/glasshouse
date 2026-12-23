package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const zeros = "0000000000000000000000000000000000000000"

// board is a scratch Git repository holding a ledger, with a bare "origin".
type board struct {
	t                *testing.T
	dir, bin, script string
}

func newBoard(t *testing.T, bin string) board {
	script, err := filepath.Abs("../../scripts/check-board.sh")
	if err != nil {
		t.Fatal(err)
	}
	b := board{t, t.TempDir(), bin, script}
	b.git("init", "-q", "-b", "main")
	b.write("a.txt", "x")
	return b
}

func (b board) env(extra ...string) []string {
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + b.dir, "GIT_CONFIG_NOSYSTEM=1", "GLASSHOUSE_BIN=" + b.bin,
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"}
	return append(env, extra...)
}

func (b board) git(args ...string) string {
	b.t.Helper()
	c := exec.Command("git", args...)
	c.Dir, c.Env = b.dir, b.env()
	out, err := c.CombinedOutput()
	if err != nil {
		b.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (b board) write(name, text string) {
	b.t.Helper()
	p := filepath.Join(b.dir, name)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		b.t.Fatal(err)
	}
}

func (b board) read() string {
	x, err := os.ReadFile(filepath.Join(b.dir, "ledger/build.jsonl"))
	if err != nil {
		b.t.Fatal(err)
	}
	return string(x)
}

func (b board) post(text string) {
	b.t.Helper()
	b.t.Setenv("GLASSHOUSE_LEDGER", filepath.Join(b.dir, "ledger/build.jsonl"))
	cli(b.t, 0, "post", "-as", "bot", text)
}

func (b board) commit() string {
	b.t.Helper()
	b.git("add", "-A")
	b.git("commit", "-q", "--allow-empty", "-m", "c")
	return b.git("rev-parse", "HEAD")
}

func (b board) check(wantOK bool, want string, env ...string) {
	b.t.Helper()
	c := exec.Command("bash", b.script)
	c.Dir, c.Env = b.dir, b.env(env...)
	out, err := c.CombinedOutput()
	if (err == nil) != wantOK || !strings.Contains(string(out), want) {
		b.t.Fatalf("ok=%v, want ok=%v and %q in:\n%s", err == nil, wantOK, want, out)
	}
}

func TestCheckBoardScript(t *testing.T) {
	for _, tool := range []string{"bash", "git", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool, "is not installed")
		}
	}
	bin := filepath.Join(t.TempDir(), "glasshouse")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// start returns a repository with a two-message board, committed.
	start := func(t *testing.T) (board, string) {
		b := newBoard(t, bin)
		b.post("one")
		b.post("two")
		return b, b.commit()
	}
	firstLine := func(s string) string { return s[:strings.Index(s, "\n")+1] }

	t.Run("append", func(t *testing.T) {
		b, before := start(t)
		b.post("three")
		b.commit()
		b.check(true, "Board check passed", "BEFORE="+before)
		b.check(true, "Board check passed", "PR_BASE="+before)
	})
	t.Run("edit", func(t *testing.T) {
		b, before := start(t)
		b.write("ledger/build.jsonl", strings.Replace(b.read(), "one", "ONE", 1))
		b.commit()
		b.check(false, "line 1 was changed", "BEFORE="+before)
		b.check(false, "line 1 was changed", "PR_BASE="+before)
	})
	t.Run("rewrite with a valid chain", func(t *testing.T) {
		b, before := start(t)
		os.Remove(filepath.Join(b.dir, "ledger/build.jsonl"))
		b.post("a different one")
		b.post("two")
		b.post("three")
		b.commit()
		b.check(false, "line 1 was changed", "BEFORE="+before)
	})
	// A commit message with "[skip ci]" keeps the check from ever seeing the rewrite,
	// so the next push arrives with the rewritten board as its BEFORE.
	t.Run("rewrite in a push that was never checked", func(t *testing.T) {
		b, _ := start(t)
		b.write("ledger/build.jsonl", "")
		b.post("a different one")
		unchecked := b.commit()
		b.post("three")
		b.commit()
		b.check(false, "line 1 was changed", "BEFORE="+unchecked)
		b.check(false, "line 1 was changed", "PR_BASE="+unchecked)
	})
	t.Run("truncation", func(t *testing.T) {
		b, before := start(t)
		b.write("ledger/build.jsonl", firstLine(b.read()))
		b.commit()
		b.check(false, "the end was cut off", "BEFORE="+before)
	})
	t.Run("emptied", func(t *testing.T) {
		b, before := start(t)
		b.write("ledger/build.jsonl", "")
		b.commit()
		b.check(false, "2 of 2 earlier lines are missing", "BEFORE="+before)
	})
	t.Run("deletion, then a fresh board", func(t *testing.T) {
		b, before := start(t)
		os.Remove(filepath.Join(b.dir, "ledger/build.jsonl"))
		gone := b.commit()
		b.check(false, "There is no board", "BEFORE="+before)
		b.post("nothing happened before this")
		b.commit()
		b.check(false, "line 1 was changed", "BEFORE="+gone)
	})
	t.Run("deletion, then restored", func(t *testing.T) {
		b, _ := start(t)
		old := b.read()
		os.Remove(filepath.Join(b.dir, "ledger/build.jsonl"))
		gone := b.commit()
		b.write("ledger/build.jsonl", old)
		b.commit()
		b.check(true, "missing just before this change", "BEFORE="+gone)
	})
	t.Run("damaged line added", func(t *testing.T) {
		b, before := start(t)
		b.write("ledger/build.jsonl", b.read()+"{oops\n")
		b.commit()
		b.check(false, "line 3 of the file is damaged", "BEFORE="+before)
	})
	t.Run("only on disk", func(t *testing.T) {
		b, before := start(t)
		b.write("ledger/build.jsonl", firstLine(b.read()))
		b.commit()
		b.post("back to two lines on disk, not committed")
		b.check(false, "the end was cut off", "BEFORE="+before)
	})
	t.Run("force push, old commit still here", func(t *testing.T) {
		b, root := start(t)
		b.post("three")
		before := b.commit()
		b.git("reset", "-q", "--hard", root)
		b.write("a.txt", "y")
		b.commit()
		b.check(false, "the end was cut off", "BEFORE="+before)
		b.write("ledger/build.jsonl", b.git("show", before+":ledger/build.jsonl")+"\n")
		b.commit()
		b.check(true, "replaced history", "BEFORE="+before)
	})
	t.Run("force push, old commit only on the server", func(t *testing.T) {
		b, root := start(t)
		b.post("three")
		before := b.commit()
		origin := t.TempDir()
		b.git("clone", "-q", "--bare", b.dir, origin)
		// GitHub allows fetching a commit by name; a plain repository must opt in.
		b.git("-C", origin, "config", "uploadpack.allowAnySHA1InWant", "true")
		b.git("-C", origin, "update-ref", "refs/heads/main", root)
		fresh := b
		fresh.dir = t.TempDir()
		b.git("clone", "-q", "file://"+origin, fresh.dir)
		fresh.check(false, "the end was cut off", "BEFORE="+before)
	})
	t.Run("force push, old commit gone", func(t *testing.T) {
		b, _ := start(t)
		b.check(false, "cannot be fetched", "BEFORE="+strings.Repeat("ab", 20))
		b.check(false, "cannot be found", "PR_BASE="+strings.Repeat("ab", 20))
		b.check(false, "not a valid commit name", "BEFORE=--help")
	})
	t.Run("first push", func(t *testing.T) {
		b, _ := start(t)
		b.check(true, "no earlier push", "BEFORE="+zeros, "DEFAULT_BRANCH=main", "BRANCH=main")
		b.write("ledger/build.jsonl", firstLine(b.read()))
		b.commit()
		b.check(false, "the end was cut off", "BEFORE="+zeros, "DEFAULT_BRANCH=main", "BRANCH=main")
	})
	t.Run("new branch", func(t *testing.T) {
		b, before := start(t)
		b.git("update-ref", "refs/remotes/origin/main", before)
		b.git("checkout", "-q", "-b", "side")
		b.post("three")
		b.commit()
		env := []string{"BEFORE=" + zeros, "DEFAULT_BRANCH=main", "BRANCH=side"}
		b.check(true, "point where it left main", env...)
		b.write("ledger/build.jsonl", firstLine(b.read()))
		b.commit()
		b.check(false, "the end was cut off", env...)
	})
	t.Run("board added to an old repository", func(t *testing.T) {
		b := newBoard(t, bin)
		before := b.commit()
		b.check(false, "There is no board", "BEFORE="+before)
		b.post("one")
		b.commit()
		b.check(true, "accepted as new", "BEFORE="+before)
	})
}

func TestVerifyExtends(t *testing.T) {
	dir, led := tempLedger(t)
	old := filepath.Join(dir, "old.jsonl")
	cli(t, 0, "post", "-as", "bot", "one")
	contains(t, cli(t, 1, "verify", "-extends", old), "missing or empty")
	contains(t, cli(t, 0, "verify", "-extends", old, "-allow-new"), "accepted as new")
	b, _ := os.ReadFile(led)
	os.WriteFile(old, b, 0o644)
	cli(t, 0, "post", "-as", "bot", "two")
	contains(t, cli(t, 0, "verify", "-extends", old), "Nothing in the earlier copy")
	os.WriteFile(old, bytes.Replace(b, []byte(`{"seq"`), []byte(`{ "seq"`), 1), 0o644)
	contains(t, cli(t, 1, "verify", "-extends", old, "-allow-new"), "bytes were changed")
}
