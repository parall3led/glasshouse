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

// tierPlain is the first tier of messages that nothing marks as important.
const tierPlain = 6

// share is the part of budget that a tier may take before every other kind of message
// has had a turn, so that a flood of one kind cannot hide the rest. Together, all
// unmarked messages get a quarter, because an important fact may be posted as a plain
// note. The six marked tiers split what remains.
func share(tier, budget int) int {
	if tier >= tierPlain {
		return max(budget/4, 1)
	}
	return max(budget*3/4/tierPlain, 1)
}

type candidate struct {
	i, tier, score int
	why            string
}

// brief picks unread messages to read within cfg.BriefWords, the ones that need a
// person first. Time that is left goes to the other messages, marked Extra. A long
// message that needs a person counts for at most a quarter of the time, and the first of
// each kind for at most its share, so padding cannot push it, or what comes after it,
// off the list. Words is the true length.
func (b *board) brief(findings []Finding) []BriefItem {
	var all []candidate
	picked := map[int]bool{}
	add := func(i, tier, score int, why string) {
		if !picked[i] && b.unread(i) {
			picked[i] = true
			all = append(all, candidate{i, tier, score, why})
		}
	}
	names := set("")
	for _, n := range b.humanNames() {
		names[n] = true
	}

	for i, m := range b.msgs {
		if m.Kind == ledger.KindEscalation && !b.reached(i) {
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
		if b.who[i] == relayed {
			add(i, 5, 1, "An agent typed this in a human's name. Check that you really said it.")
			continue
		}
		if b.reached(i) {
			if m.Kind == ledger.KindEscalation || m.Kind == ledger.KindFinding {
				add(i, 4, 0, "A human answered a later message or mentioned this number, but never answered this.")
			}
			continue
		}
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

	// Messages behind an alarm that found no place above compete like unmarked ones, or
	// a long alarm would fill the list. But they must not be called unmarked.
	named := map[int]bool{}
	for _, f := range findings {
		if f.Severity != Info && f.Rule != "unread-backlog" && f.Rule != "human-silence" { // these name no single message
			for _, s := range f.Seqs {
				named[b.bySeq[s]] = true
			}
		}
	}
	for i, m := range b.msgs {
		// Decisions and questions first, then summaries, then the rest; newest first.
		tier := tierPlain + 2
		switch m.Kind {
		case ledger.KindDecision, ledger.KindQuestion:
			tier = tierPlain
		case ledger.KindHandoff:
			tier = tierPlain + 1
		}
		add(i, tier, i, "Nothing marks this as urgent. It is here because there is time left to read it.")
	}

	sort.SliceStable(all, func(x, y int) bool { return before(all[x], all[y]) })
	// One agent posting in bulk must not crowd out everyone else.
	type turn struct {
		author string
		tier   int
	}
	turns := map[turn]int{}
	var fair, bulk []candidate
	for _, c := range all {
		k := turn{b.msgs[c.i].Author, c.tier}
		if turns[k]++; turns[k] <= perAuthor {
			fair = append(fair, c)
		} else {
			bulk = append(bulk, c)
		}
	}
	// First every kind may use its share, then the rest goes to the top tiers.
	left := b.cfg.BriefWords
	spent := map[int]int{}
	taken := map[int]bool{}
	var list []candidate
	queue := append(fair, bulk...)
	for _, second := range []bool{false, true} {
		for _, c := range queue {
			kind := min(c.tier, tierPlain) // everything unmarked counts as one kind
			charge, limit := length(b.msgs[c.i]), share(c.tier, b.cfg.BriefWords)
			switch {
			case kind == tierPlain:
			case spent[kind] == 0:
				charge = min(charge, limit) // the first of its kind always fits
			default:
				charge = min(charge, max(b.cfg.BriefWords/4, 1))
			}
			if second {
				limit = b.cfg.BriefWords
			}
			if taken[c.i] || charge > left || spent[kind]+charge > limit {
				continue
			}
			taken[c.i] = true
			spent[kind] += charge
			left -= charge
			list = append(list, c)
		}
	}
	for i, c := range list {
		if c.tier >= tierPlain && named[c.i] {
			list[i].tier, list[i].why = tierPlain-1, "The audit names this message in an alarm or warning."
			list[i].score = -1 // after everything that was picked for a reason of its own
		}
	}
	sort.SliceStable(list, func(x, y int) bool {
		if min(list[x].tier, list[y].tier) >= tierPlain {
			return list[x].i < list[y].i // the rest reads best in the order it was written
		}
		return before(list[x], list[y])
	})
	out := []BriefItem{}
	for _, c := range list {
		out = append(out, BriefItem{Seq: b.msgs[c.i].Seq, Why: c.why, Words: length(b.msgs[c.i]), Extra: c.tier >= tierPlain})
	}
	return out
}

// before puts the candidate a person should read first in front.
func before(x, y candidate) bool {
	if x.tier != y.tier {
		return x.tier < y.tier
	}
	if x.score != y.score {
		return x.score > y.score
	}
	return x.i < y.i
}
