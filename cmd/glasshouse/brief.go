package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/parall3led/glasshouse/internal/audit"
	"github.com/parall3led/glasshouse/internal/ledger"
)

// briefItem mirrors audit.BriefItem. It is read through the report's JSON because
// the audit's side was not written yet; use audit.Report.Brief directly once it is.
type briefItem struct {
	Seq   int    `json:"seq"`
	Why   string `json:"why"`
	Words int    `json:"words"`
}

// readingList returns the report's reading list, or false if this build's audit
// does not make one, which must not look like "nothing to read".
func readingList(rep any) ([]briefItem, bool, error) {
	b, err := json.Marshal(rep)
	if err != nil {
		return nil, false, err
	}
	var r map[string]json.RawMessage
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, false, err
	}
	raw, ok := r["brief"]
	if !ok {
		return nil, false, nil
	}
	var items []briefItem
	return items, true, json.Unmarshal(raw, &items)
}

func brief(fs *flag.FlagSet, args []string, out, errw io.Writer) error {
	pubFile := fs.String("pub", "", "human's public key file, to check who really wrote human messages")
	if err := parse(fs, args); err != nil {
		return err
	}
	pub, err := pubKey(*pubFile)
	if err != nil {
		return err
	}
	msgs, probs, err := load()
	if err != nil {
		return err
	}
	cfg := config(pub)
	rep := audit.Run(msgs, cfg)
	items, ok, err := readingList(rep)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("the audit in this build does not make a reading list yet; use read or audit")
	}
	printBrief(out, msgs, items, cfg.WordsPerMinute)
	printLeftOut(out, rep)
	if len(probs) > 0 {
		warnAltered(errw, probs)
		return errFailed
	}
	return nil
}

// printLeftOut says how much the list does not cover. The list can miss the one
// message that matters, so the human should know when reading it all is cheap.
func printLeftOut(out io.Writer, r audit.Report) {
	if r.BriefLeftOut == 0 {
		return
	}
	verb := "are"
	if r.BriefLeftOut == 1 {
		verb = "is"
	}
	fmt.Fprintf(out, "\n%s %s not on this list, which can miss something important. Reading everything unread takes about %s: glasshouse read -since %d\n",
		plural(r.BriefLeftOut, "other unread message"), verb, plural(max(int(r.Stats.UnreadMinutes+0.5), 1), "minute"), r.ReadTo)
}

func printBrief(out io.Writer, msgs []ledger.Message, items []briefItem, wpm int) {
	if len(items) == 0 {
		fmt.Fprintln(out, "The audit picked out nothing for you to read. It only matches known patterns, so this is not proof that nothing needs you.")
		return
	}
	bySeq := map[int]ledger.Message{}
	for _, m := range msgs {
		if _, dup := bySeq[m.Seq]; !dup {
			bySeq[m.Seq] = m
		}
	}
	words := 0
	for _, it := range items {
		words += it.Words
	}
	fmt.Fprintf(out, "%s to read, about %.1f minutes.\n", plural(len(items), "message"), float64(words)/float64(wpm))
	for _, it := range items {
		fmt.Fprintf(out, "\n#%d: %s\n", it.Seq, clean(it.Why))
		m, ok := bySeq[it.Seq]
		if !ok {
			fmt.Fprintln(out, "  (this message is not in the ledger)")
			continue
		}
		fmt.Fprintf(out, "  %s, %s:\n  %s\n", clean(m.Author), m.Time.Format("2006-01-02 15:04"), strings.ReplaceAll(cleanText(m.Text), "\n", "\n  "))
	}
}
