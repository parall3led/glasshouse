package main

import (
	"flag"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/parall3led/glasshouse/internal/audit"
	"github.com/parall3led/glasshouse/internal/ledger"
)

func brief(fs *flag.FlagSet, args []string, out, errw io.Writer) error {
	pubFile := fs.String("pub", "", "human's public key file, to check who really wrote human messages")
	minutes := fs.Int("minutes", 5, "how long you have")
	forget := fs.Bool("forget", false, "accept the board as it is now, although it is not the one you saw last")
	if err := parseOnly(fs, args); err != nil {
		return err
	}
	if *minutes < 1 {
		return fmt.Errorf("%w: -minutes needs at least 1", errUsage)
	}
	pub, err := pubKey(*pubFile)
	if err != nil {
		return err
	}
	msgs, probs, err := load()
	if err != nil {
		return err
	}
	if len(probs) == 0 {
		if err := checkSeen(path(), msgs, *forget, errw); err != nil {
			return err
		}
	}
	cfg := config(pub)
	cfg.BriefWords = *minutes * cfg.WordsPerMinute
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

// printConfirm gives the command that records exactly what was on the list: what was
// shown in full, and what was only skimmed. The anchor ties it to the words shown here,
// not only to their numbers.
func printConfirm(out io.Writer, msgs []ledger.Message, r audit.Report, keyed bool) {
	if len(r.Brief) == 0 {
		return
	}
	who := "-as NAME"
	if keyed {
		who += " -key PRIVATE"
	}
	var full, skimmed []string
	for _, it := range r.Brief {
		if it.Skim != "" {
			skimmed = append(skimmed, fmt.Sprint(it.Seq))
		} else {
			full = append(full, fmt.Sprint(it.Seq))
		}
	}
	what := ""
	switch {
	case r.BriefLeftOut == 0 && len(skimmed) == 0:
		what = " " + fmt.Sprint(len(msgs))
	default:
		if len(full) > 0 {
			what = " -only " + strings.Join(full, ",")
		}
		if len(skimmed) > 0 {
			what += " -skimmed " + strings.Join(skimmed, ",")
		}
	}
	fmt.Fprintf(out, "\nOnce you have read these, say so, and the next list will move on:\n  glasshouse ack %s -anchor %s%s\n", who, ledger.HeadAnchor(msgs), what)
	if len(skimmed) > 0 {
		fmt.Fprintln(out, "What you skimmed stays unread, but comes last on the next list.")
	}
}

// printLeftOut says how much the list does not cover. The list can miss the one
// message that matters, so the human should know when reading more is cheap.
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
	up := func(m float64) string { return plural(max(int(math.Ceil(m)), 1), "minute") }
	fmt.Fprintf(out, "\n%s %s not on this list, which can miss something important. ", plural(r.BriefLeftOut, "other unread message"), verb)
	if r.SkimMinutes > 60 {
		fmt.Fprintf(out, "Even one sentence of each would take %s. Nobody can oversee that much: ask the agents to post less, or tell them what you need to see.\n", up(r.SkimMinutes))
		return
	}
	fmt.Fprintf(out, "A sentence of everything takes about %s (glasshouse brief -minutes %d), and all of it in full about %s (glasshouse read -since %d).\n",
		up(r.SkimMinutes), max(int(math.Ceil(r.SkimMinutes)), 1), up(r.Stats.UnreadMinutes), r.ReadTo)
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
	words, skims := 0, 0
	for _, it := range items {
		words += it.Read
		if it.Skim != "" {
			skims++
		}
	}
	fmt.Fprint(out, plural(len(items)-skims, "message"), " to read")
	if skims > 0 {
		fmt.Fprintf(out, " and %d to skim", skims)
	}
	fmt.Fprintf(out, ", about %.1f minutes.\n", float64(words)/float64(wpm))
	for i, it := range items {
		m, ok := bySeq[it.Seq]
		by := clean(m.Author)
		if m.RelayedBy != "" {
			by += " (typed by " + clean(m.RelayedBy) + ")"
		}
		if it.Skim != "" {
			if i == 0 || items[i-1].Skim == "" {
				fmt.Fprint(out, "\nOne sentence each from the rest. To open one: glasshouse read -only NUMBER\n\n")
			}
			// The kind tells an escalation from chatter, since no reason is given here.
			fmt.Fprintf(out, "#%d %s, %s, %d of %d words: %s\n", it.Seq, by, clean(m.Kind), it.Read, it.Words, clean(it.Skim))
			continue
		}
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
		if !ok {
			fmt.Fprintln(out, "  (this message is not in the ledger)")
			continue
		}
		fmt.Fprintf(out, "  %s, %s:\n  %s\n", by, m.Time.Format("2006-01-02 15:04"), strings.ReplaceAll(cleanText(m.Text), "\n", "\n  "))
		if len(m.Refs) > 0 {
			fmt.Fprintf(out, "  Refers to: %s\n", clean(strings.Join(m.Refs, ", ")))
		}
	}
}
