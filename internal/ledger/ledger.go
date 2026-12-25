// Package ledger is an append-only, hash-chained message board stored as JSONL.
package ledger

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

type Role string

const (
	Human Role = "human"
	Agent Role = "agent"
)

// Kinds of message. An approval's ReplyTo names the request it approves.
// An ack is a human saying "I have read everything up to seq ReplyTo".
const (
	KindNote       = "note"
	KindQuestion   = "question"
	KindDecision   = "decision"
	KindRequest    = "request"
	KindApproval   = "approval"
	KindFinding    = "finding"
	KindHandoff    = "handoff"
	KindEscalation = "escalation"
	KindAck        = "ack"
)

// Message is one board post. Hash covers every other field, including Prev and
// Sig. Sig covers every field except Hash and itself; see Sign.
type Message struct {
	Seq       int       `json:"seq"` // 1-based, contiguous
	Time      time.Time `json:"time"`
	Author    string    `json:"author"`
	Role      Role      `json:"role"`
	RelayedBy string    `json:"relayed_by,omitempty"` // set when an agent transcribes a human's words
	Kind      string    `json:"kind"`
	ReplyTo   int       `json:"reply_to,omitempty"`
	Text      string    `json:"text"`
	Refs      []string  `json:"refs,omitempty"`
	Prev      string    `json:"prev"`
	Sig       string    `json:"sig,omitempty"` // base64 ed25519 proof that the human key holder wrote this
	Hash      string    `json:"hash"`
}

// ComputeHash returns the hex SHA-256 of m with Hash blanked.
func (m Message) ComputeHash() string {
	m.Hash = ""
	b, _ := json.Marshal(m)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// badLine is a line of the file that does not hold a message.
type badLine struct {
	line  int // counting from 1
	after int // how many readable messages come before it
	raw   []byte
	err   error
}

func (b badLine) reason() string {
	raw := []rune(strings.ToValidUTF8(string(b.raw), "\uFFFD"))
	if len(raw) > 200 {
		raw = append(raw[:200], []rune("...")...)
	}
	return fmt.Sprintf("line %d of the file is damaged and was left out (%v). It holds: %s", b.line, b.err, string(raw))
}

// parse reads every message it can and returns the lines it could not.
func parse(raw []byte) (msgs []Message, bad []badLine) {
	n := 0
	for line := range bytes.Lines(raw) {
		n++
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 {
			continue
		}
		var m Message
		if err := json.Unmarshal(line, &m); err != nil {
			bad = append(bad, badLine{n, len(msgs), line, err})
			continue
		}
		msgs = append(msgs, m)
	}
	return msgs, bad
}

// Load reads every message, or fails if any line is damaged. It does not verify
// the chain. To show a human whatever is readable, use VerifyFile.
func Load(path string) ([]Message, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	msgs, bad := parse(raw)
	if len(bad) > 0 {
		return msgs, fmt.Errorf("line %d of %s is damaged: %w", bad[0].line, path, bad[0].err)
	}
	return msgs, nil
}

// Next validates m and chains it onto msgs without writing anything: it assigns
// Seq, Time (if zero), Prev, Sig (if key is non-nil) and Hash.
func Next(msgs []Message, m Message, key ed25519.PrivateKey) (Message, error) {
	if err := validate(msgs, m); err != nil {
		return m, err
	}
	if m.Sig != "" {
		return m, errors.New("sig is set by signing, not by the caller")
	}
	auto := m.Time.IsZero()
	if auto {
		m.Time = time.Now()
	}
	m.Time = m.Time.UTC().Truncate(time.Second)
	m.Seq, m.Prev = len(msgs)+1, ""
	if len(msgs) > 0 {
		last := msgs[len(msgs)-1]
		m.Prev = last.Hash
		if m.Time.Before(last.Time) {
			if !auto {
				return m, fmt.Errorf("time %s is before message #%d", m.Time.Format(time.RFC3339), last.Seq)
			}
			m.Time = last.Time // the clock stepped back; keep the order readers rely on
		}
	}
	if key != nil {
		if err := m.sign(key); err != nil {
			return m, err
		}
	}
	m.Hash = m.ComputeHash()
	return m, nil
}

// Append chains m onto the ledger at path, unsigned, under a file lock.
func Append(path string, m Message) (Message, error) { return AppendSigned(path, m, nil) }

// AppendSigned is Append with a human's private key. A nil key means unsigned.
func AppendSigned(path string, m Message, key ed25519.PrivateKey) (Message, error) {
	return AppendIf(path, m, key, nil)
}

// AppendIf is AppendSigned, but ok, if given, sees the ledger under the lock and can
// refuse the post. Nothing is signed, acknowledged or judged by ok on a ledger that was
// altered: a signature covers everything before it and would vouch for the alteration.
func AppendIf(path string, m Message, key ed25519.PrivateKey, ok func([]Message) error) (Message, error) {
	path, err := realPath(path)
	if err != nil {
		return m, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return m, err
	}
	unlock, err := lock(path)
	if err != nil {
		return m, err
	}
	defer unlock()
	msgs, err := Load(path)
	if err != nil {
		return m, fmt.Errorf("nothing was posted: %w. Reading still works; a human should run verify and repair the file before anyone posts again", err)
	}
	if key != nil || ok != nil || m.Kind == KindAck {
		if _, probs, err := VerifyFile(path); err != nil {
			return m, err
		} else if len(probs) > 0 {
			return m, fmt.Errorf("nothing was posted: the ledger was altered at #%d, and this message would vouch for it. Run verify", probs[0].Seq)
		}
	}
	if ok != nil {
		if err := ok(msgs); err != nil {
			return m, fmt.Errorf("nothing was posted: %w", err)
		}
	}
	if m, err = Next(msgs, m, key); err != nil {
		return m, err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return m, err
	}
	return m, appendLine(path, b)
}

// realPath follows links, so that every name for one ledger shares one lock.
func realPath(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err == nil {
		return real, nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	// Either there is no ledger yet, or another post created it a moment ago. Only a
	// link that still leads nowhere is an error.
	if st, err := os.Lstat(path); err != nil || st.Mode()&os.ModeSymlink == 0 {
		return path, nil
	}
	if real, err = filepath.EvalSymlinks(path); err != nil {
		return "", fmt.Errorf("%s is a link that leads to no ledger: %w", path, err)
	}
	return real, nil
}

// lockWait is how long a post waits while nobody else manages to post either.
var lockWait = 10 * time.Second

// lock takes the lock file beside the ledger, which works before there is a ledger,
// and then the ledger itself, because a hard link gives one ledger two lock files.
func lock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := wait(f, path); err != nil {
		return nil, err
	}
	l, err := os.OpenFile(path, os.O_RDWR, 0)
	if os.IsNotExist(err) {
		return func() { f.Close() }, nil
	}
	if err == nil {
		err = wait(l, path)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return func() { l.Close(); f.Close() }, nil
}

// wait locks f, or closes it and fails. It gives up when the ledger has not grown for
// lockWait: a long queue of posts is fine, a program that sits on the lock is not.
// The system keeps the queue, because hundreds of programs that keep asking would slow
// down the one that is posting.
func wait(f *os.File, path string) error {
	got, gaveUp := make(chan error), make(chan bool)
	go func() {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		for errors.Is(err, syscall.EINTR) {
			err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		}
		select {
		case got <- err:
		case <-gaveUp:
			f.Close()
		}
	}()
	size := func() int64 {
		if st, err := os.Stat(path); err == nil {
			return st.Size()
		}
		return -1
	}
	look := time.NewTicker(max(lockWait/50, time.Millisecond))
	defer look.Stop()
	for start, last := time.Now(), size(); ; {
		select {
		case err := <-got:
			if err != nil {
				f.Close()
			}
			return err
		case <-look.C:
			if now := size(); now != last {
				start, last = time.Now(), now
			}
			if time.Since(start) > lockWait {
				close(gaveUp)
				return fmt.Errorf("nothing was posted: another program has held the lock on %s for %s, and nobody could post", path, lockWait)
			}
		}
	}
}

// appendLine adds one line and waits for the disk to have it. If that fails half
// way, as on a full disk, it takes the half back, or nobody could post again.
func appendLine(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	// If the last line lost its newline, don't glue this message onto it.
	if st.Size() > 0 {
		end := make([]byte, 1)
		if _, err := f.ReadAt(end, st.Size()-1); err != nil {
			return err
		}
		if end[0] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
	}
	_, err = f.Write(append(line, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		return errors.Join(fmt.Errorf("nothing was posted: %w", err), f.Truncate(st.Size()))
	}
	return nil
}

var kinds = map[string]bool{
	KindNote: true, KindQuestion: true, KindDecision: true, KindRequest: true, KindApproval: true,
	KindFinding: true, KindHandoff: true, KindEscalation: true, KindAck: true,
}

// validate checks what must be true before a message is recorded. It does not
// police behaviour: an agent approving its own request is recorded, so that the
// audit can show it.
func validate(msgs []Message, m Message) error {
	switch {
	case m.Role != Human && m.Role != Agent:
		return fmt.Errorf("unknown role %q", m.Role)
	case !kinds[m.Kind]:
		return fmt.Errorf("unknown kind %q", m.Kind)
	case strings.TrimSpace(m.Author) == "":
		return errors.New("author is empty")
	case strings.TrimSpace(m.Text) == "":
		return errors.New("text is empty")
	case m.RelayedBy != "" && m.Role != Human:
		return errors.New("only a human's words can be relayed")
	case m.ReplyTo < 0 || m.ReplyTo > len(msgs):
		return fmt.Errorf("reply to #%d, which does not exist", m.ReplyTo)
	case (m.Kind == KindApproval || m.Kind == KindAck) && m.ReplyTo == 0:
		return fmt.Errorf("%s must name an existing message", m.Kind)
	case m.Kind == KindAck && m.Role != Human:
		return errors.New("only a human can acknowledge messages")
	case m.Kind == KindApproval && msgs[m.ReplyTo-1].Kind != KindRequest:
		return fmt.Errorf("#%d is a %s, not a request", m.ReplyTo, msgs[m.ReplyTo-1].Kind)
	}
	// JSON silently replaces invalid UTF-8, which would break the hash on reload.
	for _, s := range append([]string{m.Author, m.RelayedBy, m.Text}, m.Refs...) {
		if !utf8.ValidString(s) {
			return errors.New("message contains invalid UTF-8")
		}
	}
	return nil
}
