package ledger

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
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

// VerifyFile returns every readable message in the file and everything wrong with
// it: what Verify finds, damaged lines, and lines that are not exactly what Append
// would write, so nothing can hide in fields that readers ignore. The error is
// only for a file that cannot be opened. A missing file is an empty ledger.
func VerifyFile(path string) ([]Message, []Problem, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil, nil
	} else if err != nil {
		return nil, nil, err
	}
	msgs, bad := parse(raw)

	// Where a damaged line took the place of a message, stand in a blank one, so
	// that one bad line is not reported again for every message after it.
	var full []Message
	blank := map[int]bool{} // positions in full, counting from 1
	var probs []Problem
	for i := 0; i <= len(msgs); i++ {
		n := 0
		for ; len(bad) > 0 && bad[0].after == i; bad = bad[1:] {
			n++
			probs = append(probs, Problem{len(full) + n, bad[0].reason()})
		}
		if i == len(msgs) {
			break
		}
		if n > 0 && msgs[i].Seq == len(full)+n+1 {
			for range n {
				b := Message{Kind: KindRequest, Time: msgs[i].Time, Hash: msgs[i].Prev}
				if len(full) > 0 {
					b.Time = full[len(full)-1].Time
				}
				full = append(full, b)
				blank[len(full)] = true
			}
		}
		full = append(full, msgs[i])
	}
	for _, p := range Verify(full) {
		if !blank[p.Seq] {
			probs = append(probs, p)
		}
	}

	i := 0
	for line := range bytes.Lines(raw) {
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 || json.Unmarshal(line, new(Message)) != nil {
			continue
		}
		if want, err := json.Marshal(msgs[i]); err != nil || !bytes.Equal(line, want) {
			probs = append(probs, Problem{msgs[i].Seq, "the line in the file holds extra or reformatted data that readers do not see"})
		}
		i++
	}
	slices.SortStableFunc(probs, func(a, b Problem) int { return a.Seq - b.Seq })
	return msgs, probs, nil
}

// CheckExtends reports whether the ledger file cur is the file old, byte for
// byte, plus lines added at the end. Any other difference is an error, even one
// that leaves the messages alike. It does not verify the added lines.
func CheckExtends(old, cur []byte) error {
	if rest, ok := bytes.CutPrefix(cur, old); ok {
		if len(old) == 0 || len(rest) == 0 || old[len(old)-1] == '\n' || rest[0] == '\n' {
			return nil
		}
		return errors.New("text was added to the end of the last earlier line")
	}
	a, b := bytes.Split(bytes.TrimRight(old, "\n"), []byte("\n")), bytes.Split(bytes.TrimRight(cur, "\n"), []byte("\n"))
	for i := range a {
		if len(cur) == 0 || i >= len(b) {
			if len(cur) == 0 {
				i = 0
			}
			return fmt.Errorf("the end was cut off: line %d and everything after it is gone (%d of %d earlier lines are missing)", i+1, len(a)-i, len(a))
		}
		if bytes.Equal(a[i], b[i]) {
			continue
		}
		var x, y Message
		if json.Unmarshal(a[i], &x) == nil && json.Unmarshal(b[i], &y) == nil {
			if x.Seq == y.Seq && x.ComputeHash() == y.ComputeHash() {
				return fmt.Errorf("line %d (message #%d) says the same thing but its bytes were changed", i+1, x.Seq)
			}
			return fmt.Errorf("line %d was changed: it held message #%d by %s and now holds message #%d by %s", i+1, x.Seq, x.Author, y.Seq, y.Author)
		}
		return fmt.Errorf("line %d was changed", i+1)
	}
	return errors.New("blank lines at the end of the earlier file were removed")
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
