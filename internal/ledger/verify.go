package ledger

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Problem is one reason not to trust the ledger as written.
type Problem struct {
	Seq    int    `json:"seq"` // the message's position in the file, counting from 1
	Reason string `json:"reason"`
}

// Verify checks that the chain is internally consistent. It cannot detect a
// rewrite in which every later hash was recomputed; for that, see CheckAnchor.
func Verify(msgs []Message) []Problem {
	var out []Problem
	for i, m := range msgs {
		n := i + 1
		add := func(f string, a ...any) { out = append(out, Problem{n, fmt.Sprintf(f, a...)}) }
		if m.Seq != n {
			add("numbered #%d but it is message %d in the file", m.Seq, n)
		}
		prev := ""
		if i > 0 {
			prev = msgs[i-1].Hash
			if m.Time.Before(msgs[i-1].Time) {
				add("dated earlier than the message before it")
			}
		}
		if m.Prev != prev {
			add("does not link to the message before it")
		}
		if m.Hash != m.ComputeHash() {
			add("contents do not match its hash, so it was changed after posting")
		}
		if err := validate(msgs[:i], m); err != nil {
			add("holds something the post command would have refused: %v", err)
		}
	}
	return out
}

// VerifyFile is Verify plus a check of the raw file: every line must be exactly
// what Append would write, so nothing can hide in fields that Load ignores.
func VerifyFile(path string) ([]Message, []Problem, error) {
	msgs, err := Load(path)
	if err != nil {
		return msgs, Verify(msgs), err
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil, nil
	} else if err != nil {
		return msgs, nil, err
	}
	probs := Verify(msgs)
	n := 0
	for line := range bytes.Lines(raw) {
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 || n >= len(msgs) {
			continue
		}
		if want, err := json.Marshal(msgs[n]); err != nil || !bytes.Equal(line, want) {
			probs = append(probs, Problem{n + 1, "the line in the file holds extra or reformatted data that readers do not see"})
		}
		n++
	}
	return msgs, probs, nil
}

// HeadAnchor returns "seq:hash" for the last message, or "0:" for an empty
// ledger. It is only worth anything if kept where the ledger's writers cannot
// change it: whoever holds the file can recompute the whole chain.
func HeadAnchor(msgs []Message) string {
	if len(msgs) == 0 {
		return "0:"
	}
	return fmt.Sprintf("%d:%s", len(msgs), msgs[len(msgs)-1].Hash)
}

// CheckAnchor reports whether history up to the anchor is still what it was when
// the anchor was taken. It says nothing about messages posted after the anchor.
func CheckAnchor(msgs []Message, anchor string) error {
	num, hash, ok := strings.Cut(strings.TrimSpace(anchor), ":")
	seq, err := strconv.Atoi(num)
	if !ok || err != nil || seq < 0 || (seq == 0) != (hash == "") {
		return errors.New(`anchor should look like "seq:hash"`)
	}
	if seq == 0 {
		return nil
	}
	if len(msgs) < seq {
		return fmt.Errorf("messages are missing: the anchor was taken at #%d but the ledger ends at #%d", seq, len(msgs))
	}
	if msgs[seq-1].Hash != hash {
		return fmt.Errorf("history was rewritten: #%d is not the message it was when the anchor was taken", seq)
	}
	if p := Verify(msgs[:seq]); len(p) > 0 {
		return fmt.Errorf("history before the anchor was changed: #%d %s", p[0].Seq, p[0].Reason)
	}
	return nil
}
