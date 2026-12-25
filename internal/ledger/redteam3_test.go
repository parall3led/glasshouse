package ledger

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// realPath says that every name for one ledger shares one lock. A hard link is a
// second name with a lock of its own, so posts through both at once break the chain.
func TestHardLinksShareOneLock(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.jsonl"), filepath.Join(dir, "b.jsonl")
	if _, err := Append(a, Message{Author: "x", Role: Agent, Kind: KindNote, Text: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Skip(err)
	}
	var wg sync.WaitGroup
	for range 40 {
		for _, p := range []string{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				Append(p, Message{Author: "x", Role: Agent, Kind: KindNote, Text: "hello"})
			}()
		}
	}
	wg.Wait()
	if _, probs, err := VerifyFile(a); err != nil || len(probs) > 0 {
		t.Errorf("the chain broke: %v, %d problems", err, len(probs))
	}
}
