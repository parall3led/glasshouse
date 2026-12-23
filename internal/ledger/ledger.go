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
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return m, err
	}
	lk, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return m, err
	}
	defer lk.Close()
	if err := syscall.Flock(int(lk.Fd()), syscall.LOCK_EX); err != nil {
		return m, err
	}
	msgs, err := Load(path)
	if err != nil {
		return m, fmt.Errorf("nothing was posted: %w. Reading still works; a human should run verify and repair the file before anyone posts again", err)
	}
	if m, err = Next(msgs, m, key); err != nil {
		return m, err
	}
	b, err := json.Marshal(m)
	if err != nil {
		return m, err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return m, err
	}
	// If the last line lost its newline, don't glue this message onto it.
	if st, err := f.Stat(); err != nil {
		f.Close()
		return m, err
	} else if st.Size() > 0 {
		end := make([]byte, 1)
		if _, err := f.ReadAt(end, st.Size()-1); err != nil {
			f.Close()
			return m, err
		}
		if end[0] != '\n' {
			b = append([]byte{'\n'}, b...)
		}
	}
	_, err = f.Write(append(b, '\n'))
	return m, errors.Join(err, f.Close())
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
