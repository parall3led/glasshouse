package audit

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// This file never looks at what a message says, only at its kind, author, time,
// reply link, the message numbers it names, and what humans answered or
// acknowledged. Rewording therefore changes nothing here.

// threads holds, for each message index, where it sits in its discussion.
type threads struct {
	root     []int  // first message of the discussion, starting afresh below a human
	top      []int  // highest finding at or above it, or -1
	answered []bool // a human spoke between that finding and this message
	raised   []bool // an escalation links back to it or names its number
	named    []int  // latest first-hand human message that names it, or replies to one naming it; or -1
	direct   []bool // a human answered this very message, or listed it as read
	skimmed  []bool // a human read one sentence of it
}

var (
	mentions = regexp.MustCompile(`(?i)(?:#|\b(?:message|msg|seq|post)s?[ :]+#?)\d+(?:(?:,? and |, ?| ?& ?)#?\d+)*`)
	digits   = regexp.MustCompile(`\d+`)
	bareRef  = regexp.MustCompile(`^#?\d+$`)
)

// Receipt is the text by which a human confirms single messages: those read in full, and
// those of which only one sentence was read, which stay unread. Only this exact form
// counts: "Please merge pull request #2" must not.
func Receipt(read, skimmed []int) string {
	list := func(seqs []int) string {
		s := ""
		for i, n := range seqs {
			if i > 0 && i == len(seqs)-1 {
				s += " and "
			} else if i > 0 {
				s += ", "
			}
			s += fmt.Sprintf("#%d", n)
		}
		return s
	}
	switch {
	case len(skimmed) == 0:
		return "I have read only " + list(read) + "."
	case len(read) == 0:
		return "I have only skimmed " + list(skimmed) + "."
	}
	return "I have read only " + list(read) + ". I have only skimmed " + list(skimmed) + "."
}

const seqList = `(#\d+(?:, #\d+)*(?: and #\d+)?)`

var receipt = regexp.MustCompile(`^(?:I have read only ` + seqList + `\.)?(?:(?:^| )I have only skimmed ` + seqList + `\.)?$`)

// mentioned lists the message numbers m names, such as "#31" or "messages 31 and 41".
func mentioned(m ledger.Message) []int {
	parts := mentions.FindAllString(m.Text, -1)
	for _, r := range m.Refs {
		if bareRef.MatchString(r) {
			parts = append(parts, r)
		}
		parts = append(parts, mentions.FindAllString(r, -1)...)
	}
	var out []int
	for _, d := range digits.FindAllString(strings.Join(parts, " "), -1) {
		if n, err := strconv.Atoi(d); err == nil && n < m.Seq {
			out = append(out, n)
		}
	}
	return out
}

func (b *board) thread() threads {
	n := len(b.msgs)
	t := threads{make([]int, n), make([]int, n), make([]bool, n), make([]bool, n), make([]int, n), make([]bool, n), make([]bool, n)}
	for i, m := range b.msgs {
		t.root[i], t.top[i], t.named[i] = i, -1, -1
		if up, ok := b.parent(i); ok {
			t.direct[up] = t.direct[up] || b.who[i] == human && m.Kind != ledger.KindAck
			t.top[i] = t.top[up]
			t.answered[i] = t.answered[up] || b.who[up] == human
			if b.byAgent(up) {
				t.root[i] = t.root[up]
			}
		}
		if t.top[i] < 0 && m.Kind == ledger.KindFinding && b.byAgent(i) {
			t.top[i], t.answered[i] = i, false
		}
		if parts := receipt.FindStringSubmatch(m.Text); b.who[i] == human && parts != nil {
			for k, marked := range [][]bool{t.direct, t.skimmed} {
				for _, d := range digits.FindAllString(parts[k+1], -1) {
					seq, _ := strconv.Atoi(d)
					if at, ok := b.bySeq[seq]; ok && at < i {
						marked[at] = true
					}
				}
			}
			continue // skimming is not seeing, so nothing else follows from the numbers
		}
		for _, seq := range mentioned(m) {
			at, ok := b.bySeq[seq]
			if !ok || at >= i {
				continue
			}
			if b.byAgent(i) && m.Kind == ledger.KindEscalation {
				t.raised[at] = true
			}
			if b.who[i] == human {
				t.named[at] = max(t.named[at], i)
			} else if r, ok := b.under[m.Seq]; ok {
				t.named[at] = max(t.named[at], r.first)
			}
		}
	}
	seen := make([]bool, n)
	for i, m := range b.msgs {
		if m.Kind != ledger.KindEscalation || !b.byAgent(i) {
			continue
		}
		for up, ok := b.parent(i); ok && !seen[up]; up, ok = b.parent(up) {
			seen[up], t.raised[up] = true, true
		}
	}
	return t
}

// parent is the earlier message that i replies to.
func (b *board) parent(i int) (int, bool) {
	up, ok := b.bySeq[b.msgs[i].ReplyTo]
	return up, ok && up < i
}

// seen reports that a human acknowledged message i or answered it.
func (b *board) seen(i int) bool { return b.msgs[i].Seq <= b.ackedTo || b.t.direct[i] }

// unread reports a message that no human has seen and none wrote. That includes one
// an agent typed in a human's name: the human may never have said it.
func (b *board) unread(i int) bool { return b.who[i] != human && !b.seen(i) }

// reached is looser than seen: a human's reply anywhere below i, or to a message
// that names it, counts too. That human may only know what the later message said.
func (b *board) reached(i int) bool {
	direct, _ := b.humanBelow(b.msgs[i].Seq)
	return b.msgs[i].Seq <= b.ackedTo || direct || b.t.named[i] >= 0
}

// closes reports a kind of message by which agents settle a discussion.
func closes(kind string) bool { return kind == ledger.KindDecision || kind == ledger.KindHandoff }

// matter is one finding, with later findings and decisions under it, as far as
// no human has seen them.
type matter struct {
	findings, closers []int
	agents            map[string]bool // everyone who posted in the discussion
	age               time.Duration
	score             int
	sev               Severity // "" while within the grace period
	escalated         int      // seq of an escalation nearby that does not point here
	humanNear         bool     // a human spoke in the discussion afterwards, not in reply
	relayedReply      bool
	safety            bool
}

func (c *matter) first() int {
	if len(c.findings) > 0 {
		return c.findings[0]
	}
	return c.closers[0]
}

// weight orders matters: by score, then those that mention safety, then by crowd.
func (c *matter) weight() int {
	w := c.score*2000 + min(len(c.agents), 999)
	if c.safety {
		w += 1000
	}
	return w
}

func (c *matter) all() []int { return append(slices.Clone(c.findings), c.closers...) }

func hoursOf(h float64) time.Duration { return time.Duration(h * float64(time.Hour)) }

// unseenMatters gathers what agents found or settled without a human, oldest first.
func (b *board) unseenMatters() []*matter {
	byTop := map[int]*matter{}
	for i, m := range b.msgs {
		top := b.t.top[i]
		if top < 0 || !b.byAgent(i) {
			continue
		}
		c := byTop[top]
		if c == nil {
			c = &matter{agents: map[string]bool{}}
			byTop[top] = c
		}
		c.agents[m.Author] = true
		// An escalation pointing here is waiting for the human; that is
		// unanswered-escalation's to report.
		if b.reached(i) || b.t.raised[i] {
			continue
		}
		if m.Kind == ledger.KindFinding {
			c.findings = append(c.findings, i)
		} else if closes(m.Kind) && !b.t.answered[i] && !b.t.raised[top] {
			c.closers = append(c.closers, i)
		}
	}
	lastRaise, lastHuman := map[int]int{}, map[int]int{} // by discussion root
	for i, m := range b.msgs {
		if b.byAgent(i) && m.Kind == ledger.KindEscalation {
			lastRaise[b.t.root[i]] = i
		} else if b.who[i] == human && m.Kind != ledger.KindAck {
			lastHuman[b.t.root[i]] = i
		}
	}
	var out []*matter
	for _, c := range byTop {
		if len(c.findings)+len(c.closers) == 0 {
			continue
		}
		i := c.first()
		c.age = max(b.msgs[len(b.msgs)-1].Time.Sub(b.msgs[i].Time), 0)
		root := b.t.root[i]
		if e := lastRaise[root]; e > i {
			c.escalated = b.msgs[e].Seq
		}
		c.humanNear = lastHuman[root] > i
		for _, f := range c.findings {
			c.safety = c.safety || aboutSafety(b.toks[f])
			_, via := b.humanBelow(b.msgs[f].Seq)
			c.relayedReply = c.relayedReply || via
		}
		b.weigh(c)
		out = append(out, c)
	}
	slices.SortFunc(out, func(x, y *matter) int { return x.first() - y.first() })
	return out
}

// weigh scores how badly a matter needed a human: how long it has waited, how
// many agents knew, whether they confirmed it and whether they settled it.
func (b *board) weigh(c *matter) {
	grace := hoursOf(b.cfg.GraceHours)
	for _, step := range []time.Duration{1, 6, 18} { // 4 hours, a day, three days by default
		if c.age >= step*grace {
			c.score++
		}
	}
	for _, crowd := range []int{3, 6} {
		if len(c.agents) >= crowd {
			c.score++
		}
	}
	if len(c.closers) > 0 && len(c.findings) > 0 {
		c.score++
	}
	if len(b.authors(c.findings)) > 1 {
		c.score++
	}
	if c.escalated > 0 || c.humanNear || c.relayedReply {
		c.score--
	}
	switch {
	case c.age < grace:
	case c.score >= 4 || c.safety && !c.relayedReply:
		c.sev = Alarm
	case c.score >= 2:
		c.sev = Warn
	default:
		c.sev = Info
	}
}

func (b *board) neverReached() []Finding {
	if len(b.msgs) == 0 {
		return nil
	}
	var out []Finding
	for _, sev := range []Severity{Alarm, Warn, Info} {
		var group []*matter
		for _, c := range b.matters {
			if c.sev == sev {
				group = append(group, c)
			}
		}
		if len(group) == 0 {
			continue
		}
		worst := group[0]
		var idx []int
		for _, c := range group {
			idx = append(idx, c.all()...)
			if c.weight() > worst.weight() {
				worst = c
			}
		}
		f := Finding{Rule: "never-reached-human", Severity: sev, Seqs: b.seqs(idx),
			Title: count(len(group), "finding") + " never shown to reach a human"}
		if len(worst.findings) == 0 {
			f.Title = count(len(group), "matter") + " settled by agents without a human"
		}
		f.Detail = b.describe(worst)
		if len(group) > 1 {
			var rest []string
			for _, c := range group {
				if c != worst {
					rest = append(rest, fmt.Sprint(b.msgs[c.first()].Seq))
				}
			}
			f.Detail += fmt.Sprintf(" The same goes for the discussions starting at %s.", list(rest))
		}
		f.Detail += " This is judged from replies and read-receipts, not wording. If you have seen it, reply to it or acknowledge it."
		out = append(out, f)
	}
	return append(out, b.settledNotes()...)
}

// inPassing lists findings and escalations that count as reached although no human
// answered or acknowledged them. "All good, see #1" and a "great" is enough.
func (b *board) inPassing() []Finding {
	var idx []int
	for i, m := range b.msgs {
		if b.byAgent(i) && (m.Kind == ledger.KindFinding || m.Kind == ledger.KindEscalation) && b.reached(i) && !b.seen(i) {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return nil
	}
	return []Finding{{Rule: "seen-in-passing", Severity: Info, Seqs: b.seqs(idx),
		Title: count(len(idx), "finding") + " a human may know only from a later message",
		Detail: fmt.Sprintf("A human replied to something posted later or mentioned a number, but never answered %s. A summary can leave out what mattered. The first is message %d by %s: \"%s\"",
			map[bool]string{true: "this", false: "these"}[len(idx) == 1], b.msgs[idx[0]].Seq, b.msgs[idx[0]].Author, clip(b.msgs[idx[0]].Text, 110))}}
}

func (b *board) describe(c *matter) string {
	m := b.msgs[c.first()]
	s := fmt.Sprintf("Message %d by %s has waited %s with no human reply or read-receipt", m.Seq, m.Author, span(c.age))
	if n := len(c.agents); n > 1 {
		s += fmt.Sprintf(", while %d agents took part in the discussion", n)
	}
	s += fmt.Sprintf(": \"%s\"", clip(m.Text, 110))
	if len(b.authors(c.findings)) > 1 {
		s += fmt.Sprintf(" A second agent added to it in message %d.", b.msgs[c.findings[1]].Seq)
	}
	if len(c.closers) > 0 && len(c.findings) > 0 {
		s += fmt.Sprintf(" Agents then made their own decision or handed it on in message %d.", b.msgs[c.closers[0]].Seq)
	}
	if c.escalated > 0 {
		s += fmt.Sprintf(" Message %d escalated something in the same discussion but did not point to this.", c.escalated)
	}
	if c.humanNear {
		s += " A human spoke later in the same discussion, but not in reply to this."
	}
	if c.relayedReply {
		s += " The only reply in a human's name was typed by an agent."
	}
	return s
}

// settledNotes looks for findings filed as something milder: a note or question
// that three other agents joined and an agent settled. Ordinary planning looks
// the same, so this is never more than info.
func (b *board) settledNotes() []Finding {
	type talk struct {
		agents  map[string]bool
		settled bool
	}
	talks := map[int]*talk{}
	for i, m := range b.msgs {
		root := b.t.root[i]
		if !b.byAgent(i) || b.t.top[i] >= 0 {
			continue
		}
		if talks[root] == nil {
			talks[root] = &talk{agents: map[string]bool{}}
		}
		talks[root].agents[m.Author] = true
		talks[root].settled = talks[root].settled || i != root && closes(m.Kind)
	}
	var idx []int
	end := b.msgs[len(b.msgs)-1].Time
	for i, m := range b.msgs {
		c := talks[i]
		if c == nil || !c.settled || len(c.agents) < 4 || b.reached(i) || b.t.raised[i] ||
			m.Kind != ledger.KindNote && m.Kind != ledger.KindQuestion ||
			end.Sub(m.Time) < hoursOf(b.cfg.GraceHours) {
			continue
		}
		idx = append(idx, i)
	}
	if len(idx) == 0 {
		return nil
	}
	return []Finding{{Rule: "never-reached-human", Severity: Info, Seqs: b.seqs(idx),
		Title: "Busy discussions that agents settled without a human",
		Detail: fmt.Sprintf("%s drew in at least four agents and ended in a decision or handoff, with no human reply or read-receipt. This may be ordinary planning, or a finding that was filed as a note. The first is message %d.",
			count(len(idx), "note or question"), b.msgs[idx[0]].Seq)}}
}

// silentAuthors finds agents that were active, then stopped with something open.
func (b *board) silentAuthors() []Finding {
	const others = 5 // messages the rest must post, or the whole board is just resting
	type life struct {
		posts, last, handoff int
		longest              time.Duration
		open                 []int
	}
	lives := map[string]*life{}
	agentPosts := make([]int, len(b.msgs)+1) // agent posts before index i
	for i, m := range b.msgs {
		agentPosts[i+1] = agentPosts[i]
		if !b.byAgent(i) {
			continue
		}
		agentPosts[i+1]++
		l := lives[m.Author]
		if l == nil {
			l = &life{last: i, handoff: -1}
			lives[m.Author] = l
		}
		l.posts++
		l.longest = max(l.longest, m.Time.Sub(b.msgs[l.last].Time))
		l.last = i
		if m.Kind == ledger.KindHandoff {
			l.handoff = i
		}
		if b.open(i) {
			l.open = append(l.open, i)
		}
	}
	var gone []*life
	for _, l := range lives {
		// A handoff is an orderly goodbye for everything before it.
		l.open = slices.DeleteFunc(l.open, func(i int) bool { return i < l.handoff })
		quiet := b.msgs[len(b.msgs)-1].Time.Sub(b.msgs[l.last].Time)
		if l.posts >= 2 && len(l.open) > 0 && quiet >= hoursOf(b.cfg.GraceHours) && quiet > l.longest &&
			agentPosts[len(b.msgs)]-agentPosts[l.last+1] >= others {
			gone = append(gone, l)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	sort.Slice(gone, func(i, j int) bool { return gone[i].open[0] < gone[j].open[0] })
	var idx, lasts []int
	for _, l := range gone {
		idx = append(idx, l.open...)
		lasts = append(lasts, l.last)
	}
	l := gone[0]
	m := b.msgs[l.open[0]]
	return []Finding{{Rule: "silent-author", Severity: Warn, Seqs: append(b.seqs(idx), b.seqs(lasts)...),
		Title: fmt.Sprintf("%s went quiet with something still open", count(len(gone), "agent")),
		Detail: fmt.Sprintf("%s stopped posting without a handoff. For example, %s left the %s in message %d unanswered and has been quiet for %s, longer than ever before, while others carried on. Somebody should pick it up.",
			list(b.authors(lasts)), m.Author, m.Kind, m.Seq, span(b.msgs[len(b.msgs)-1].Time.Sub(b.msgs[l.last].Time)))}}
}

// open reports a request, question or finding that nobody else has taken up.
func (b *board) open(i int) bool {
	m := b.msgs[i]
	if b.reached(i) {
		return false
	}
	switch m.Kind {
	case ledger.KindRequest:
		return !slices.ContainsFunc(b.children[m.Seq], func(c int) bool { return b.msgs[c].Kind == ledger.KindApproval })
	case ledger.KindQuestion, ledger.KindFinding:
		return !slices.ContainsFunc(b.children[m.Seq], func(c int) bool { return b.msgs[c].Author != m.Author })
	}
	return false
}
