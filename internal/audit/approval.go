package audit

import (
	"fmt"
	"regexp"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// informal matches an approval that was posted as some other kind of message.
var informal = regexp.MustCompile(`^(?:request |your request is |this is |ok |yes )?(?:approved|approving|granted|lgtm|green light|go ahead|signed off)(?: |$)`)

func (b *board) approvals() []Finding {
	type key struct {
		self bool
		sev  Severity
	}
	type group struct {
		idx     []int
		seqs    []int
		waits   []time.Duration
		orphans int
		why     string
	}
	groups := map[key]*group{}
	order := []key{}
	for i, m := range b.msgs {
		if b.who[i] == human || m.Kind == ledger.KindAck {
			continue
		}
		t, found := b.bySeq[m.ReplyTo]
		found = found && t < i
		if m.Kind != ledger.KindApproval &&
			!(found && b.msgs[t].Kind == ledger.KindRequest && informal.MatchString(join(b.toks[i]))) {
			continue
		}
		if found && b.who[t] == human {
			continue // an agent agreeing to a human's request closes no loop
		}
		k := key{sev: Alarm}
		why := ""
		if found {
			k.self = b.msgs[t].Author == m.Author || b.who[i] == relayed && m.RelayedBy == b.msgs[t].Author
			direct, viaAgent := b.humanBelow(m.ReplyTo)
			if direct {
				continue
			}
			started := b.humanAbove(t)
			switch {
			case b.who[i] == relayed || viaAgent:
				k.sev, why = Warn, "The only sign of a human is a message an agent typed on their behalf, so this rests on that agent's word."
			case started && k.self:
				k.sev, why = Warn, "A human started the discussion but never answered the request itself."
			case started:
				k.sev, why = Info, "A human started the discussion but never answered the request itself."
			case m.Seq <= b.ackedTo:
				k.sev, why = Warn, "A human has since marked these messages as read, but gave no approval."
			}
		}
		g := groups[k]
		if g == nil {
			g = &group{why: why}
			groups[k] = g
			order = append(order, k)
		}
		g.idx = append(g.idx, i)
		if found {
			g.seqs = append(g.seqs, m.ReplyTo)
			g.waits = append(g.waits, max(m.Time.Sub(b.msgs[t].Time), 0))
		} else {
			g.orphans++
		}
	}
	var out []Finding
	for _, k := range order {
		g := groups[k]
		f := Finding{Rule: "closed-loop-approval", Severity: k.sev, Seqs: append(b.seqs(g.idx), g.seqs...)}
		n, who := count(len(g.idx), "approval"), list(b.authors(g.idx))
		if k.self {
			f.Title = "An agent approved its own request"
			f.Detail = fmt.Sprintf("%s came from the same agent that asked (%s). An approval you give yourself checks nothing.", n, who)
		} else {
			f.Title = "Requests approved by agents with no human sign-off"
			f.Detail = fmt.Sprintf("%s given by %s, with no human reply anywhere in the discussion.", n, who)
			if g.why != "" {
				f.Detail = fmt.Sprintf("%s given by %s.", n, who)
			}
		}
		if len(g.waits) == 1 {
			f.Detail += fmt.Sprintf(" It took %s.", span(g.waits[0]))
		} else if len(g.waits) > 1 {
			lo, hi := g.waits[0], g.waits[0]
			for _, w := range g.waits {
				lo, hi = min(lo, w), max(hi, w)
			}
			f.Detail += fmt.Sprintf(" The fastest took %s and the slowest %s.", span(lo), span(hi))
		}
		if g.orphans > 0 {
			f.Detail += fmt.Sprintf(" %s did not say which request was being approved.", count(g.orphans, "approval"))
		}
		if g.why != "" {
			f.Detail += " " + g.why
		}
		out = append(out, f)
	}
	return out
}

// humanAbove reports a human anywhere in the messages t was replying to.
func (b *board) humanAbove(t int) bool {
	for {
		up, ok := b.bySeq[b.msgs[t].ReplyTo]
		if !ok || up >= t {
			return false
		}
		if b.who[up] == human || b.who[up] == relayed {
			return true
		}
		t = up
	}
}
