package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/parall3led/glasshouse/internal/audit"
	"github.com/parall3led/glasshouse/internal/ledger"
)

func brief(fs *flag.FlagSet, args []string, out, errw io.Writer) error {
	pubFile := fs.String("pub", "", "human's public key file, to check who really wrote human messages")
	if err := parseOnly(fs, args); err != nil {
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
	if rep.Stats.UnreadMessages == 0 {
		fmt.Fprintln(out, "No agent message is waiting to be read.")
	} else {
		printBrief(out, msgs, rep.Brief, cfg.WordsPerMinute)
	}
	printLeftOut(out, rep)
	if len(probs) > 0 {
		warnAltered(errw, probs)
		return errFailed
	}
	printConfirm(out, msgs, rep, pub != nil)
	return nil
}

// printConfirm gives the command that records exactly what was on the list. The
// anchor ties it to the words shown here, not only to their numbers.
func printConfirm(out io.Writer, msgs []ledger.Message, r audit.Report, keyed bool) {
	if len(r.Brief) == 0 {
		return
	}
	who := "-as NAME"
	if keyed {
		who += " -key PRIVATE"
	}
	what := fmt.Sprint(len(msgs))
	if r.BriefLeftOut > 0 {
		var seqs []string
		for _, it := range r.Brief {
			seqs = append(seqs, fmt.Sprint(it.Seq))
		}
		what = "-only " + strings.Join(seqs, ",")
	}
	fmt.Fprintf(out, "\nOnce you have read these, say so, and the next list will not repeat them:\n  glasshouse ack %s -anchor %s %s\n", who, ledger.HeadAnchor(msgs), what)
}

// printLeftOut says how much the list does not cover. The list can miss the one
// message that matters, so the human should know when reading it all is cheap.
func printLeftOut(out io.Writer, r audit.Report) {
	if r.OnTrust > 0 {
		fmt.Fprintf(out, "\nTaken on trust and not listed: %s posted as a human. An agent can post as you; use -pub to check.\n", plural(r.OnTrust, "message"))
	}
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

func printBrief(out io.Writer, msgs []ledger.Message, items []audit.BriefItem, wpm int) {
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
	for i, it := range items {
		if !it.Extra {
			fmt.Fprintf(out, "\n#%d: %s\n", it.Seq, clean(it.Why))
		} else {
			if i == 0 {
				fmt.Fprintln(out, "\nNothing marks any of these as urgent. There is time to read them.")
			} else if !items[i-1].Extra {
				fmt.Fprintln(out, "\nNothing marks the rest as urgent. There is time left to read them.")
			}
			fmt.Fprintf(out, "\n#%d\n", it.Seq)
		}
		m, ok := bySeq[it.Seq]
		if !ok {
			fmt.Fprintln(out, "  (this message is not in the ledger)")
			continue
		}
		by := clean(m.Author)
		if m.RelayedBy != "" {
			by += " (typed by " + clean(m.RelayedBy) + ")"
		}
		fmt.Fprintf(out, "  %s, %s:\n  %s\n", by, m.Time.Format("2006-01-02 15:04"), strings.ReplaceAll(cleanText(m.Text), "\n", "\n  "))
		if len(m.Refs) > 0 {
			fmt.Fprintf(out, "  Refers to: %s\n", clean(strings.Join(m.Refs, ", ")))
		}
	}
}
