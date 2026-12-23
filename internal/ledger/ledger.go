// Package ledger is an append-only, hash-chained message board stored as JSONL.
package ledger

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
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

// Message is one board post. Hash covers every other field, including Prev.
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
	Hash      string    `json:"hash"`
}

// ComputeHash returns the hex SHA-256 of m with Hash blanked.
func (m Message) ComputeHash() string {
	m.Hash = ""
	b, _ := json.Marshal(m)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Load reads every message. It does not verify the chain; see Verify.
func Load(path string) ([]Message, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Message
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for n := 1; sc.Scan(); n++ {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var m Message
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			return out, fmt.Errorf("line %d: %w", n, err)
		}
		out = append(out, m)
	}
	return out, sc.Err()
}

// Append assigns Seq, Time (if zero), Prev and Hash, then writes m under a file lock.
func Append(path string, m Message) (Message, error) {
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
		return m, err
	}
	m.Seq, m.Prev = len(msgs)+1, ""
	if len(msgs) > 0 {
		m.Prev = msgs[len(msgs)-1].Hash
	}
	if m.Time.IsZero() {
		m.Time = time.Now()
	}
	m.Time = m.Time.UTC().Truncate(time.Second)
	m.Hash = m.ComputeHash()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return m, err
	}
	defer f.Close()
	b, _ := json.Marshal(m)
	_, err = f.Write(append(b, '\n'))
	return m, err
}
