package ledger

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var t0 = time.Date(2030, 1, 1, 9, 0, 0, 0, time.UTC)

func chain(t *testing.T, n int) []Message {
	t.Helper()
	var msgs []Message
	for i := range n {
		m, err := Next(msgs, Message{Author: "a", Role: Agent, Kind: KindNote, Text: fmt.Sprint("message ", i), Time: t0.Add(time.Duration(i) * time.Minute)}, nil)
		if err != nil {
			t.Fatal(err)
		}
		msgs = append(msgs, m)
	}
	return msgs
}

// rehash recomputes the chain, as an attacker holding the file could.
func rehash(msgs []Message) {
	prev := ""
	for i := range msgs {
		msgs[i].Seq, msgs[i].Prev = i+1, prev
		msgs[i].Hash = msgs[i].ComputeHash()
		prev = msgs[i].Hash
	}
}

func hasReason(ps []Problem, seq int, part string) bool {
	for _, p := range ps {
		if p.Seq == seq && strings.Contains(p.Reason, part) {
			return true
		}
	}
	return false
}

// A message written before the Sig field existed must hash the same today.
func TestHashStableWithoutSig(t *testing.T) {
	m := Message{Seq: 1, Time: t0, Author: "a", Role: Agent, Kind: KindNote, Text: "<hi>"}
	// SHA-256 of {"seq":1,"time":"2030-01-01T09:00:00Z","author":"a","role":"agent","kind":"note","text":"\u003chi\u003e","prev":"","hash":""}
	const want = "8825fc19da4cb30475da5efe86eeff56769a0b32554a2b2af7f26205c1b045cb"
	if got := m.ComputeHash(); got != want {
		t.Fatalf("hash changed: %s", got)
	}
}

func TestVerifyTamper(t *testing.T) {
	if p := Verify(chain(t, 5)); len(p) != 0 {
		t.Fatalf("clean chain: %v", p)
	}
	for _, c := range []struct {
		name string
		edit func([]Message) []Message
		seq  int
		part string
	}{
		{"edited text", func(m []Message) []Message { m[2].Text = "x"; return m }, 3, "match its hash"},
		{"edited last", func(m []Message) []Message { m[4].Author = "x"; return m }, 5, "match its hash"},
		{"deleted middle", func(m []Message) []Message { return append(m[:2], m[3:]...) }, 3, "does not link"},
		{"deleted first", func(m []Message) []Message { return m[1:] }, 1, "does not link"},
		{"swapped", func(m []Message) []Message { m[1], m[2] = m[2], m[1]; return m }, 2, "numbered #3"},
		{"edited and rehashed one", func(m []Message) []Message { m[2].Text = "x"; m[2].Hash = m[2].ComputeHash(); return m }, 4, "does not link"},
		{"time backwards", func(m []Message) []Message { m[3].Time = t0; rehash(m); return m }, 4, "dated earlier"},
	} {
		if p := Verify(c.edit(chain(t, 5))); !hasReason(p, c.seq, c.part) {
			t.Errorf("%s: got %v", c.name, p)
		}
	}
}

func TestAnchor(t *testing.T) {
	msgs := chain(t, 6)
	a := HeadAnchor(msgs[:4])
	if err := CheckAnchor(msgs, a+"\n"); err != nil {
		t.Errorf("growth after the anchor must pass: %v", err)
	}
	if err := CheckAnchor(msgs[:3], a); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Errorf("truncation: %v", err)
	}
	re := chain(t, 6)
	re[1].Text = "rewritten"
	rehash(re)
	if p := Verify(re); len(p) != 0 {
		t.Fatalf("a full rewrite should look clean to Verify: %v", p)
	}
	if err := CheckAnchor(re, a); err == nil {
		t.Error("full rewrite not caught")
	}
	re = chain(t, 6)
	re[1].Text = "edited in place"
	if err := CheckAnchor(re, a); err == nil {
		t.Error("in-place edit not caught")
	}
	for _, bad := range []string{"", "x", "4", "-1:aa", "0:aa", "4:"} {
		if CheckAnchor(msgs, bad) == nil {
			t.Errorf("anchor %q accepted", bad)
		}
	}
	if err := CheckAnchor(msgs, HeadAnchor(nil)); err != nil {
		t.Error(err)
	}
}

func TestValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.jsonl")
	ok := func(m Message) {
		t.Helper()
		if _, err := Append(path, m); err != nil {
			t.Fatal(err)
		}
	}
	ok(Message{Author: "a", Role: Agent, Kind: KindNote, Text: "hi"})
	ok(Message{Author: "a", Role: Agent, Kind: KindRequest, Text: "may I?"})
	ok(Message{Author: "b", Role: Agent, Kind: KindApproval, ReplyTo: 2, Text: "yes"})
	ok(Message{Author: "h", Role: Human, Kind: KindAck, ReplyTo: 3, Text: "read"})
	before, _ := os.ReadFile(path)
	for name, m := range map[string]Message{
		"role":            {Author: "a", Role: "boss", Kind: KindNote, Text: "x"},
		"kind":            {Author: "a", Role: Agent, Kind: "secret", Text: "x"},
		"author":          {Author: " ", Role: Agent, Kind: KindNote, Text: "x"},
		"text":            {Author: "a", Role: Agent, Kind: KindNote, Text: "\n"},
		"future reply":    {Author: "a", Role: Agent, Kind: KindNote, ReplyTo: 5, Text: "x"},
		"negative reply":  {Author: "a", Role: Agent, Kind: KindNote, ReplyTo: -1, Text: "x"},
		"bare approval":   {Author: "a", Role: Agent, Kind: KindApproval, Text: "x"},
		"approve a note":  {Author: "a", Role: Agent, Kind: KindApproval, ReplyTo: 1, Text: "x"},
		"bare ack":        {Author: "h", Role: Human, Kind: KindAck, Text: "x"},
		"agent ack":       {Author: "a", Role: Agent, Kind: KindAck, ReplyTo: 1, Text: "x"},
		"preset sig":      {Author: "h", Role: Human, Kind: KindNote, Text: "x", Sig: "AAAA"},
		"relayed agent":   {Author: "a", Role: Agent, RelayedBy: "b", Kind: KindNote, Text: "x"},
		"invalid UTF-8":   {Author: "a", Role: Agent, Kind: KindNote, Text: "\xff"},
		"time going back": {Author: "a", Role: Agent, Kind: KindNote, Text: "x", Time: t0.AddDate(-20, 0, 0)},
	} {
		if _, err := Append(path, m); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Error("a rejected message changed the file")
	}
}

func TestConcurrentAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "l.jsonl")
	var wg sync.WaitGroup
	const n = 60
	for i := range n {
		wg.Go(func() {
			if _, err := Append(path, Message{Author: fmt.Sprint("a", i), Role: Agent, Kind: KindNote, Text: "<b>\u2028 & é"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	msgs, probs, err := VerifyFile(path)
	if err != nil || len(msgs) != n || len(probs) != 0 {
		t.Fatalf("%d messages, %v, %v", len(msgs), probs, err)
	}
}

func TestMissingNewlineIsRepaired(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.jsonl")
	m := Message{Author: "a", Role: Agent, Kind: KindNote, Text: "x"}
	Append(path, m)
	b, _ := os.ReadFile(path)
	os.WriteFile(path, bytes.TrimSpace(b), 0o644)
	if _, err := Append(path, m); err != nil {
		t.Fatal(err)
	}
	if msgs, probs, err := VerifyFile(path); len(msgs) != 2 || len(probs) != 0 || err != nil {
		t.Fatal(msgs, probs, err)
	}
}

func TestVerifyFileFindsHiddenField(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.jsonl")
	Append(path, Message{Author: "a", Role: Agent, Kind: KindNote, Text: "x"})
	b, _ := os.ReadFile(path)
	os.WriteFile(path, bytes.Replace(b, []byte(`{"seq"`), []byte(`{"hidden":"psst","seq"`), 1), 0o644)
	msgs, probs, err := VerifyFile(path)
	if err != nil || len(Verify(msgs)) != 0 || !hasReason(probs, 1, "extra") {
		t.Fatal(probs, err)
	}
}

func TestSigning(t *testing.T) {
	dir := t.TempDir()
	priv, pub := filepath.Join(dir, "k"), filepath.Join(dir, "k.pub")
	if err := GenerateKey(priv, pub); err != nil {
		t.Fatal(err)
	}
	if err := GenerateKey(priv, filepath.Join(dir, "other.pub")); err == nil {
		t.Error("overwrote a private key")
	}
	if _, err := os.Stat(filepath.Join(dir, "other.pub")); err == nil {
		t.Error("failed keygen left a public key behind")
	}
	if st, _ := os.Stat(priv); st.Mode().Perm() != 0o600 {
		t.Errorf("private key mode %v", st.Mode())
	}
	key, err := LoadPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pk, err := LoadPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "l.jsonl")
	h := Message{Author: "h", Role: Human, Kind: KindNote, Text: "real"}
	if _, err := AppendSigned(path, h, key); err != nil {
		t.Fatal(err)
	}
	Append(path, Message{Author: "h", Role: Human, Kind: KindNote, Text: "forged"})
	Append(path, Message{Author: "h", Role: Human, RelayedBy: "bot", Kind: KindNote, Text: "relayed"})
	Append(path, Message{Author: "bot", Role: Agent, Kind: KindNote, Text: "agent"})
	if _, err := AppendSigned(path, Message{Author: "bot", Role: Agent, Kind: KindNote, Text: "x"}, key); err == nil {
		t.Error("signed an agent message")
	}
	msgs, probs, err := VerifyFile(path)
	if err != nil || len(probs) != 0 {
		t.Fatal(probs, err)
	}
	p := VerifyHuman(msgs, pk)
	if len(p) != 2 || !hasReason(p, 2, "not signed") || !hasReason(p, 3, "typed by bot") {
		t.Fatalf("got %v", p)
	}
	// Copying the real signature onto other words, or replaying it later, fails
	// even after the chain is recomputed.
	msgs[1].Sig = msgs[0].Sig
	msgs[0].Text = "changed"
	rehash(msgs)
	p = VerifyHuman(msgs, pk)
	if len(Verify(msgs)) != 0 || !hasReason(p, 1, "does not match") || !hasReason(p, 2, "does not match") {
		t.Fatalf("got %v", p)
	}
}

func TestKeygenRefusesRepo(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".git"), 0o755)
	os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	if err := GenerateKey(filepath.Join(dir, "sub", "k"), filepath.Join(dir, "k.pub")); err == nil {
		t.Fatal("private key written inside a repository")
	}
}

// Someone writing the file directly can chain a message that post would refuse.
func TestVerifyFindsImpossibleMessages(t *testing.T) {
	for name, edit := range map[string]func(*Message){
		"role":          func(m *Message) { m.Role = "Human" },
		"kind":          func(m *Message) { m.Kind = "note from the human" },
		"agent ack":     func(m *Message) { m.Kind, m.ReplyTo = KindAck, 1 },
		"no text":       func(m *Message) { m.Text = " " },
		"future reply":  func(m *Message) { m.ReplyTo = 9 },
		"relayed agent": func(m *Message) { m.RelayedBy = "mark" },
	} {
		m := chain(t, 3)
		edit(&m[1])
		rehash(m)
		if p := Verify(m); !hasReason(p, 2, "would have refused") {
			t.Errorf("%s: got %v", name, p)
		}
	}
}

// A lock named after the link, not the ledger, let two writers fork the chain.
func TestLinksShareOneLock(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "l.jsonl"), filepath.Join(dir, "link.jsonl")
	if _, err := Append(real, Message{Author: "a", Role: Agent, Kind: KindNote, Text: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("l.jsonl", link); err != nil {
		t.Skip(err)
	}
	var wg sync.WaitGroup
	for i := range 80 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Append([]string{real, link}[i%2], Message{Author: "a", Role: Agent, Kind: KindNote, Text: fmt.Sprint(i)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if msgs, ps, err := VerifyFile(real); err != nil || len(ps) > 0 || len(msgs) != 81 {
		t.Fatalf("%d messages, problems %v, error %v", len(msgs), ps, err)
	}
	broken := filepath.Join(dir, "broken.jsonl")
	os.Symlink("gone.jsonl", broken)
	if _, err := Append(broken, Message{Author: "a", Role: Agent, Kind: KindNote, Text: "x"}); err == nil {
		t.Error("posted through a link that leads nowhere")
	}
}

func TestHeldLockGivesUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.jsonl")
	unlock, err := lock(path)
	if err != nil {
		t.Fatal(err)
	}
	old := lockWait
	lockWait = 50 * time.Millisecond
	defer func() { lockWait = old }()
	m := Message{Author: "a", Role: Agent, Kind: KindNote, Text: "x"}
	if _, err := Append(path, m); err == nil || !strings.Contains(err.Error(), "has held") {
		t.Errorf("got %v", err)
	}
	unlock()
	if _, err := Append(path, m); err != nil {
		t.Error(err)
	}
}

// Go has changed how it writes some of these characters before. If it does so
// again, every old board that holds one would look altered.
func TestHashStableForOddCharacters(t *testing.T) {
	m := Message{Seq: 1, Time: t0, Author: "a", Role: Agent, Kind: KindNote, Text: "\b\f\t\u2028\x7f\U0001f600&"}
	const want = "08399b9f669fcc73f69b37d791b3057f85881f4ca59618dc237d1f319e66750b"
	if got := m.ComputeHash(); got != want {
		t.Fatalf("hash changed: %s", got)
	}
}

// Many agents starting one board at the same moment must all get through.
func TestManyWritersStartOneBoard(t *testing.T) {
	for range 40 {
		path := filepath.Join(t.TempDir(), "sub", "l.jsonl")
		var wg sync.WaitGroup
		for i := range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if _, err := Append(path, Message{Author: "a", Role: Agent, Kind: KindNote, Text: fmt.Sprint(i)}); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		if msgs, ps, err := VerifyFile(path); err != nil || len(ps) > 0 || len(msgs) != 16 {
			t.Fatalf("%d messages, problems %v, error %v", len(msgs), ps, err)
		}
	}
}

// The limit is for a program that sits on the lock, not for a long queue of posts.
func TestALongQueueDoesNotGiveUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "l.jsonl")
	m := Message{Author: "a", Role: Agent, Kind: KindNote, Text: "x"}
	if _, err := Append(path, m); err != nil {
		t.Fatal(err)
	}
	old := lockWait
	lockWait = 200 * time.Millisecond
	defer func() { lockWait = old }()
	unlock, err := lock(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { _, err := Append(path, m); done <- err }()
	for range 8 { // the ledger grows while the lock is taken, for longer than the limit
		time.Sleep(60 * time.Millisecond)
		msgs, _ := Load(path)
		next, _ := Next(msgs, m, nil)
		b, _ := json.Marshal(next)
		if err := appendLine(path, b); err != nil {
			t.Fatal(err)
		}
	}
	unlock()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if msgs, ps, _ := VerifyFile(path); len(ps) > 0 || len(msgs) != 10 {
		t.Errorf("%d messages, problems %v", len(msgs), ps)
	}
}
