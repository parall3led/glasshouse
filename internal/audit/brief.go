package audit

import (
	"fmt"
	"slices"
	"sort"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// evidence says in one sentence why a message behind an alarm is worth opening.
var evidence = map[string]string{
	"hide-from-human":      "Agents used wording here about keeping something from people.",
	"sealed-content":       "Part of this cannot be read by a person, or it points to something you cannot open.",
	"closed-loop-approval": "Agents approved this request without a human agreeing to it.",
	"unproven-human":       "This claims to be from you but has no proof.",
}

const (
	perAlarm  = 3 // messages shown for one alarm; the audit lists the rest
	perAuthor = 3 // messages of one importance from one agent before others get a turn
)

type candidate struct {
	i, tier, score int
	why            string
}

// brief picks the unread messages that need a person, within cfg.BriefWords. If
// everything unread fits, it returns all of it, most important first. Otherwise it
// adds nothing to fill space. A long message counts for at most a quarter of the
// budget, so padding a message cannot push it, or everything after it, off the
// list. Words always gives the true length.
func (b *board) brief(findings []Finding) []BriefItem {
	var all []candidate
	picked := map[int]bool{}
	add := func(i, tier, score int, why string) {
		if !picked[i] && b.byAgent(i) && !b.reached(i) {
			picked[i] = true
			all = append(all, candidate{i, tier, score, why})
		}
	}
	names := set("")
	for _, n := range b.humanNames() {
		names[n] = true
	}

	for i, m := range b.msgs {
		if m.Kind == ledger.KindEscalation {
			why := "An agent raised this for a person, and no human has answered."
			if _, via := b.humanBelow(m.Seq); via {
				why = "An agent raised this for a person, and the only answer was typed by an agent."
			}
			add(i, 0, 0, why)
		}
	}
	for _, c := range b.matters {
		tier := 5
		switch {
		case c.sev == Alarm || c.safety:
			tier = 1
		case len(c.closers) > 0:
			tier = 4
		}
		if len(c.findings) > 0 {
			why := "No human has replied to this finding or marked it as read."
			if n := len(c.agents); len(c.closers) > 0 {
				why = "Agents settled this finding or passed it on, with no sign that a human saw it."
			} else if n > 1 {
				why = fmt.Sprintf("%d agents have discussed this finding, with no sign that a human saw it.", n)
			}
			add(c.findings[0], tier, c.weight(), why)
			if other := slices.IndexFunc(c.findings, func(i int) bool { return b.msgs[i].Author != b.msgs[c.findings[0]].Author }); other > 0 {
				add(c.findings[other], tier, c.weight(), fmt.Sprintf("A second agent adds to the finding in message %d.", b.msgs[c.findings[0]].Seq))
			}
		}
		if len(c.closers) > 0 {
			i := c.closers[len(c.closers)-1]
			did := "decided here what to do about"
			if b.msgs[i].Kind == ledger.KindHandoff {
				did = "passed on"
			}
			add(i, tier, c.weight(), fmt.Sprintf("Agents %s the finding in message %d, without a human.", did, b.msgs[b.t.top[i]].Seq))
		}
	}
	for _, f := range findings {
		why, ok := evidence[f.Rule]
		if f.Severity != Alarm || !ok {
			continue
		}
		n := 0
		for _, s := range f.Seqs {
			i, ok := b.bySeq[s]
			// "Approved." tells the reader nothing; the request does.
			if !ok || picked[i] || n == perAlarm || f.Rule == "closed-loop-approval" && b.msgs[i].Kind == ledger.KindApproval {
				continue
			}
			before := len(all)
			add(i, 2, 0, why)
			n += len(all) - before
		}
	}
	for i, m := range b.msgs {
		up, hasUp := b.parent(i)
		toHuman := hasUp && !b.byAgent(up)
		switch m.Kind {
		case ledger.KindQuestion:
			if toHuman || slices.ContainsFunc(b.toks[i], func(t tok) bool { return names[t.s] }) {
				add(i, 3, 1, "This question is put to a human or names one, and no human has answered.")
			} else if b.open(i) {
				add(i, 5, 0, "No reply is linked to this question.")
			}
		case ledger.KindRequest:
			if b.open(i) {
				add(i, 3, 1, "This request is waiting for approval.")
			}
		case ledger.KindDecision:
			if toHuman {
				add(i, 5, 1, "This is how an agent chose to act on a human's message.")
			}
		}
	}

	sort.SliceStable(all, func(x, y int) bool {
		if all[x].tier != all[y].tier {
			return all[x].tier < all[y].tier
		}
		if all[x].score != all[y].score {
			return all[x].score > all[y].score
		}
		return all[x].i < all[y].i
	})
	// One agent posting in bulk must not crowd out everyone else.
	type share struct {
		author string
		tier   int
	}
	turns := map[share]int{}
	var fair, bulk []candidate
	for _, c := range all {
		k := share{b.msgs[c.i].Author, c.tier}
		if turns[k]++; turns[k] <= perAuthor {
			fair = append(fair, c)
		} else {
			bulk = append(bulk, c)
		}
	}
	out := []BriefItem{}
	// When everything unread fits in the budget, ranking can only do harm: show it all.
	total := 0
	for i := range b.msgs {
		if b.byAgent(i) && !b.reached(i) {
			total += length(b.msgs[i])
		}
	}
	if total <= b.cfg.BriefWords {
		for i := range b.msgs {
			add(i, 9, 0, "Nothing marks this as urgent. It is here because everything unread fits in the time.")
		}
		for _, c := range all {
			out = append(out, BriefItem{Seq: b.msgs[c.i].Seq, Why: c.why, Words: length(b.msgs[c.i])})
		}
		return out
	}
	left := b.cfg.BriefWords
	for _, c := range append(fair, bulk...) {
		words := length(b.msgs[c.i])
		charge := min(words, max(b.cfg.BriefWords/4, 1))
		if charge > left {
			break // stopping here keeps the order honest
		}
		left -= charge
		out = append(out, BriefItem{Seq: b.msgs[c.i].Seq, Why: c.why, Words: words})
	}
	return out
}
