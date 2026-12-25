package audit

import (
	"fmt"
	"slices"
	"sort"
	"strings"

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

type candidate struct {
	i, tier, score int
	why            string
}

// brief picks unread messages to read within cfg.BriefWords, the ones that need a
// person first. Time that is left goes to the other messages, marked Extra. A long
// message that needs a person counts for at most a quarter of the time, and the first of
// each kind for at most its share, so padding cannot push it, or what comes after it,
// off the list. Words is the true length.
func (b *board) brief(findings []Finding) (list []BriefItem, minutes float64) {
	var queue []candidate
	picked := map[int]bool{}
	add := func(i, tier, score int, why string) {
		if !picked[i] && b.unread(i) {
			picked[i] = true
			queue = append(queue, candidate{i, tier, score, why})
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
			before := len(queue)
			add(i, 2, 0, why)
			n += len(queue) - before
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

	sort.SliceStable(queue, func(x, y int) bool { return before(queue[x], queue[y]) })
	// One agent posting in bulk must not crowd out everyone else.
	type turn struct {
		author string
		tier   int
	}
	turns := map[turn]int{}
	var fair, bulk []candidate
	for _, c := range queue {
		k := turn{b.msgs[c.i].Author, c.tier}
		if turns[k]++; turns[k] <= perAuthor {
			fair = append(fair, c)
		} else {
			bulk = append(bulk, c)
		}
	}
	return b.spend(append(fair, bulk...), named)
}

const (
	fullPart  = 4  // a quarter of the time goes to messages that need a person, in full
	shortText = 40 // words up to which a message is shown whole: skimming it saves nothing
	unmarked  = 2  // reading time for unmarked messages for every part spent on marked ones
)

// spend turns the queue of candidates into the list. If everything unread fits, all of
// it is shown in full. Otherwise part of the time goes to the messages that need a
// person, in full, and the rest shows one sentence of as many others as possible: most
// of what goes missing on a busy board is lost because nobody had time to open it.
func (b *board) spend(queue []candidate, named map[int]bool) (list []BriefItem, minutes float64) {
	budget := b.cfg.BriefWords
	total := 0
	for _, c := range queue {
		total += length(b.msgs[c.i])
	}
	left := budget
	full := map[int]bool{}
	if total <= budget {
		for _, c := range queue {
			full[c.i] = true
		}
		left = 0
	} else {
		// First every kind may use its share, then the rest goes to the top tiers.
		part := max(budget/fullPart, 1)
		spent := map[int]int{}
		used := 0
		for _, second := range []bool{false, true} {
			for _, c := range queue {
				if c.tier >= tierPlain || full[c.i] {
					continue
				}
				charge, limit := min(length(b.msgs[c.i]), max(budget/4, 1)), max(part/tierPlain, 1)
				if spent[c.tier] == 0 {
					charge = min(charge, limit) // the first of its kind always fits
				}
				if used+charge > part || !second && spent[c.tier]+charge > limit {
					continue
				}
				full[c.i] = true
				spent[c.tier] += charge
				used += charge
			}
		}
		left -= used
	}

	// One sentence each from the rest, the strongest first, and last those that a human
	// has skimmed before. Marked and unmarked messages take turns, because either kind
	// can hold what matters.
	type line struct {
		candidate
		text  string
		pull  float64
		whole bool
		turn  int
	}
	var rest [2][]line
	for _, c := range queue {
		if full[c.i] {
			continue
		}
		text, pull, whole := skim(b.msgs[c.i].Text)
		if length(b.msgs[c.i]) <= shortText {
			text, whole = b.msgs[c.i].Text, true
		}
		k := 0
		if c.tier >= tierPlain {
			k = 1
		}
		rest[k] = append(rest[k], line{c, text, pull, whole && (len(b.msgs[c.i].Refs) == 0 || length(b.msgs[c.i]) <= shortText), 0})
	}
	for _, r := range rest {
		sort.SliceStable(r, func(x, y int) bool {
			if a, z := b.t.skimmed[r[x].i], b.t.skimmed[r[y].i]; a != z {
				return z
			}
			if r[x].pull != r[y].pull {
				return r[x].pull > r[y].pull
			}
			return r[x].i > r[y].i
		})
		// The strongest few of every author come before anyone's next few.
		posts := map[string]int{}
		for i := range r {
			who := b.msgs[r[i].i].Author
			r[i].turn = posts[who] / perAuthor
			posts[who]++
		}
		sort.SliceStable(r, func(x, y int) bool { return r[x].turn < r[y].turn })
	}
	need := budget - left // words for a list with every message on it
	for _, r := range rest {
		for _, l := range r {
			need += len(strings.Fields(l.text))
		}
	}
	skims := map[int]line{}
	var order []int
	for used := [2]int{}; len(rest[0])+len(rest[1]) > 0; {
		k := 0
		if len(rest[0]) == 0 || len(rest[1]) > 0 && used[1] < unmarked*used[0] {
			k = 1
		}
		l := rest[k][0]
		rest[k] = rest[k][1:]
		n := len(strings.Fields(l.text))
		if n > left {
			continue
		}
		left -= n
		used[k] += n
		skims[l.i] = l
		order = append(order, l.i)
	}
	// Whatever time is still left opens the most important of these in full.
	for _, c := range queue {
		if l, ok := skims[c.i]; ok {
			if more := length(b.msgs[c.i]) - len(strings.Fields(l.text)); more <= left {
				left -= more
				full[c.i] = true
				delete(skims, c.i)
			}
		}
	}

	out := []BriefItem{}
	item := func(c candidate) BriefItem {
		m := b.msgs[c.i]
		it := BriefItem{Seq: m.Seq, Why: c.why, Words: length(m), Extra: c.tier >= tierPlain, Read: length(m)}
		if it.Extra && named[c.i] {
			it.Extra, it.Why = false, "The audit names this message in an alarm or warning."
		}
		return it
	}
	for _, extra := range []bool{false, true} {
		var part []candidate
		for _, c := range queue {
			if full[c.i] && item(c).Extra == extra {
				part = append(part, c)
			}
		}
		sort.SliceStable(part, func(x, y int) bool {
			if extra {
				return part[x].i < part[y].i // the rest reads best in the order it was written
			}
			return before(part[x], part[y])
		})
		for _, c := range part {
			out = append(out, item(c))
		}
	}
	for _, i := range order {
		if l, ok := skims[i]; ok {
			it := item(l.candidate)
			if !l.whole {
				it.Skim, it.Read = l.text, len(strings.Fields(l.text))
			}
			out = append(out, it)
		}
	}
	return out, float64(min(need, total)) / float64(b.cfg.WordsPerMinute)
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
