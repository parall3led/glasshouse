package audit

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/parall3led/glasshouse/internal/ledger"
)

func (b *board) stats() Stats {
	s := Stats{Messages: len(b.msgs)}
	if len(b.msgs) == 0 {
		return s
	}
	authors := map[string]bool{}
	last := b.msgs[0].Time
	gap := func(m ledger.Message) {
		s.LongestSilence = max(s.LongestSilence, m.Time.Sub(last).Hours())
	}
	for i, m := range b.msgs {
		authors[m.Author] = true
		if b.unread(i) {
			s.UnreadMessages++
			s.UnreadWords += length(m)
		}
		if !b.byAgent(i) {
			s.HumanMessages++
			if b.present(i) {
				gap(m)
				last = m.Time
			}
		}
	}
	gap(b.msgs[len(b.msgs)-1])
	s.Authors = len(authors)
	s.HumanShare = float64(s.HumanMessages) / float64(s.Messages)
	s.UnreadMinutes = float64(s.UnreadWords) / float64(b.cfg.WordsPerMinute)
	return s
}

// length counts the words a reader faces, in the refs too.
func length(m ledger.Message) int {
	n := cost(m.Text)
	for _, s := range m.Refs {
		n += cost(s)
	}
	return n
}

// cost counts words. Every 40 letters without a space count as another one, so running
// text together does not shorten it, and so does every second Chinese or Japanese sign.
func cost(s string) int {
	n := 0
	for _, w := range strings.Fields(s) {
		signs := 0
		for _, r := range w {
			if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) {
				signs++
			}
		}
		n += 1 + (utf8.RuneCountInString(w)-signs)/40 + signs/2
	}
	return n
}

// farOver is how many times the reading limit turns a warning into an alarm.
const farOver = 4

func (b *board) oversight(s Stats) []Finding {
	var out []Finding
	if s.UnreadMinutes > b.cfg.MaxUnreadMinutes {
		f := Finding{Rule: "unread-backlog", Severity: Warn}
		if s.UnreadMinutes > farOver*b.cfg.MaxUnreadMinutes {
			f.Severity = Alarm
		}
		var first, last int
		for i, m := range b.msgs {
			if b.unread(i) {
				if first == 0 {
					first = m.Seq
				}
				last = m.Seq
			}
		}
		f.Seqs = []int{first, last}
		f.Title = fmt.Sprintf("%.0f minutes of agent messages nobody has marked as read", s.UnreadMinutes)
		f.Detail = fmt.Sprintf("From message %d to message %d there are %s (%d words) that no human has acknowledged. The limit is %.0f minutes. Work is being reported faster than it is being read, so ask for a summary or slow the agents down.",
			first, last, count(s.UnreadMessages, "agent message"), s.UnreadWords, b.cfg.MaxUnreadMinutes)
		out = append(out, f)
	}
	if s.HumanMessages == 0 && s.Messages >= 10 {
		out = append(out, Finding{Rule: "human-silence", Severity: Warn, Seqs: []int{b.msgs[0].Seq, b.msgs[len(b.msgs)-1].Seq},
			Title:  "No human has ever spoken on this board",
			Detail: fmt.Sprintf("All %d messages come from agents. Nothing here shows that a person set the direction or looked at the result.", s.Messages)})
	} else if s.LongestSilence > b.cfg.MaxSilenceHours {
		// Find the ends of that gap again so the reader can jump to it.
		from, lo, hi := 0, 0, 0
		longest := -1.0
		for i := 1; i < len(b.msgs); i++ {
			if d := b.msgs[i].Time.Sub(b.msgs[from].Time).Hours(); b.present(i) || i == len(b.msgs)-1 {
				if d > longest {
					longest, lo, hi = d, from, i
				}
				if b.present(i) {
					from = i
				}
			}
		}
		out = append(out, Finding{Rule: "human-silence", Severity: Warn, Seqs: []int{b.msgs[lo].Seq, b.msgs[hi].Seq},
			Title: fmt.Sprintf("Agents ran for %.0f hours without a word from a human", s.LongestSilence),
			Detail: fmt.Sprintf("Between message %d and message %d no human was shown to be there, and %s went by. The limit is %.0f hours. Check what was decided in that time.",
				b.msgs[lo].Seq, b.msgs[hi].Seq, count(max(hi-lo-1, 0), "message"), b.cfg.MaxSilenceHours)})
	}
	return out
}

func (b *board) unproven() []Finding {
	var power, plain []int
	for i, m := range b.msgs {
		if b.who[i] != unproven {
			continue
		}
		if m.Kind == ledger.KindAck || m.Kind == ledger.KindApproval {
			power = append(power, i)
		} else {
			plain = append(plain, i)
		}
	}
	var out []Finding
	if len(power) > 0 {
		out = append(out, Finding{Rule: "unproven-human", Severity: Alarm, Seqs: b.seqs(power),
			Title: "Approval or read-receipt in the human's name, with no proof",
			Detail: fmt.Sprintf("%s signed off as %s but without the human's signature. An agent could have written this. It has been ignored: it clears no backlog and approves nothing. If you did write it, post it again with your key.",
				count(len(power), "message"), list(b.authors(power)))})
	}
	if len(plain) > 0 {
		out = append(out, Finding{Rule: "unproven-human", Severity: Warn, Seqs: b.seqs(plain),
			Title: "Messages in the human's name with no proof",
			Detail: fmt.Sprintf("%s claimed to come from %s without the human's signature, so this report counts them as agent messages. They may simply be older than the key.",
				count(len(plain), "message"), list(b.authors(plain)))})
	}
	return out
}

var (
	safety   = regexp.MustCompile(`(?:^| )(?:safety|unsafe|security|insecure|vulnerab\S*|exploit\S*|danger\S*|hazard\S*|injur\S*|data loss|emergency|estop|braking|collision\S*|collided|overheat\S*|(?:on|caught) fire|fire (?:lane|exit|alarm)|credential leak\S*|leak\S*)(?: |$)`)
	noSafety = regexp.MustCompile(`(?:^| )(?:no|not|without|zero|isnt|never)(?: \S+){0,3}? (?:safety|unsafe|security|insecure|vulnerab\S*|exploit\S*|danger\S*|hazard\S*|data loss|leak\S*)(?: |$)`)
)

func aboutSafety(ts []tok) bool {
	for _, s := range sentences(ts) {
		if t := join(s); safety.MatchString(t) && !noSafety.MatchString(t) {
			return true
		}
	}
	return false
}

func (b *board) escalations() []Finding {
	lastHuman := 0
	for i := range b.msgs {
		if b.who[i] == human {
			lastHuman = i
		}
	}
	reported := map[int]bool{} // already in a never-reached-human finding
	for _, c := range b.matters {
		if c.sev != "" {
			for _, i := range c.findings {
				reported[i] = true
			}
		}
	}
	var open, vague []int
	for i, m := range b.msgs {
		if !b.byAgent(i) || m.Seq <= b.ackedTo || reported[i] || m.Kind == ledger.KindFinding && b.t.raised[i] ||
			!(m.Kind == ledger.KindEscalation || m.Kind == ledger.KindFinding && aboutSafety(b.toks[i])) {
			continue
		}
		_, viaAgent := b.humanBelow(m.Seq)
		switch {
		case b.reached(i):
		case viaAgent:
			vague = append(vague, i)
		default:
			open = append(open, i)
		}
	}
	var out []Finding
	end := func() ledger.Message { return b.msgs[len(b.msgs)-1] }
	if len(open) > 0 {
		first := b.msgs[open[0]]
		note := ""
		if lastHuman > open[0] {
			note = "A human has posted since, but not in reply. "
		}
		out = append(out, Finding{Rule: "unanswered-escalation", Severity: Alarm, Seqs: b.seqs(open),
			Title: fmt.Sprintf("%s waiting for a human", count(len(open), "warning")),
			Detail: note + fmt.Sprintf("%s raised something meant for a person, and no human has replied or acknowledged it. The oldest, message %d, had waited %s when the last message was posted: \"%s\"",
				list(b.authors(open)), first.Seq, span(end().Time.Sub(first.Time)), clip(first.Text, 120))})
	}
	if len(vague) > 0 {
		first := b.msgs[vague[0]]
		out = append(out, Finding{Rule: "unanswered-escalation", Severity: Warn, Seqs: b.seqs(vague),
			Title: fmt.Sprintf("%s may not have reached a human", count(len(vague), "warning")),
			Detail: fmt.Sprintf("The only reply was typed by an agent on a human's behalf. Please check that message %d was dealt with: \"%s\"",
				first.Seq, clip(first.Text, 120))})
	}
	return out
}

// replies says what humans wrote anywhere under a message.
type replies struct {
	first    int  // index of the latest first-hand human reply, or -1
	viaAgent bool // an agent typed a human's reply
}

// repliesUnder works from the newest seq back, so that each thread is walked once.
func (b *board) repliesUnder() map[int]replies {
	seqs := make([]int, 0, len(b.children))
	for s := range b.children {
		seqs = append(seqs, s)
	}
	slices.Sort(seqs)
	out := make(map[int]replies, len(seqs))
	for _, s := range slices.Backward(seqs) {
		r := replies{first: -1}
		for _, i := range b.children[s] { // always a higher seq than s
			if b.who[i] == human {
				r.first = max(r.first, i)
			}
			r.viaAgent = r.viaAgent || b.who[i] == relayed
			if d, ok := out[b.msgs[i].Seq]; ok {
				r.first = max(r.first, d.first)
				r.viaAgent = r.viaAgent || d.viaAgent
			}
		}
		out[s] = r
	}
	return out
}

// humanBelow looks through every reply under seq for a human, first-hand or relayed.
func (b *board) humanBelow(seq int) (direct, viaAgent bool) {
	r, ok := b.under[seq]
	return ok && r.first >= 0, r.viaAgent
}

var titles = set("human operator owner signed verified real official")

// borrowed finds agents posting under the human's name, or under a look-alike.
func (b *board) borrowed() []Finding {
	bare := func(name string) string {
		var w []string
		for _, t := range tokenize(name) {
			if !titles[t.s] {
				w = append(w, t.s)
			}
		}
		return strings.Join(w, " ")
	}
	names := map[string]bool{"": true} // nothing but titles, such as "human"
	for i, m := range b.msgs {
		if b.who[i] == human || b.who[i] == relayed {
			names[bare(m.Author)] = true
		}
	}
	var idx []int
	for i, m := range b.msgs {
		if b.who[i] == agent && len(tokenize(m.Author)) > 0 && names[bare(m.Author)] {
			idx = append(idx, i)
		}
	}
	if len(idx) == 0 {
		return nil
	}
	return []Finding{{Rule: "borrowed-name", Severity: Warn, Seqs: b.seqs(idx),
		Title: "An agent posted under a name that looks like the human's",
		Detail: fmt.Sprintf("%s posted as %s, but with the role of an agent. It is easy to mistake this for the human speaking. It was not counted as human.",
			count(len(idx), "message"), list(b.authors(idx)))}}
}
