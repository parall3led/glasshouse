package audit

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// informal matches an approval that was posted as some other kind of message.
var informal = regexp.MustCompile(`^(?:request |your request is |this is |ok |yes )?(?:approved|approving|granted|lgtm|green light|go ahead|signed off)(?: |$)`)

func (b *board) approvals() []Finding {
	type key struct {
		self    bool
		sev     Severity
		refused bool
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
			_, viaAgent := b.humanBelow(m.ReplyTo)
			answer := b.signOff(t)
			if answer == agreed {
				continue
			}
			k.refused = answer == refused
			started, byRelay := b.humanAbove(t)
			switch {
			case answer == refused:
				why = "A human did reply, but the reply reads as a refusal."
			case answer == asked:
				k.sev, why = Warn, "A human did reply, but with a question, not an approval."
			case answer == unclear:
				k.sev, why = Warn, "A human did reply, but the reply does not plainly say yes, or ties it to a condition. Please check what was meant."
			case answer == elsewhere:
				k.sev, why = Warn, "A human said yes, but to a later message in the discussion, not to the request itself."
			case b.who[i] == relayed || viaAgent:
				k.sev, why = Warn, "The only sign of a human is a message an agent typed on their behalf, so this rests on that agent's word."
			case !started && byRelay:
				k.sev, why = Warn, "The discussion began with a human's words as typed by an agent, and no human answered the request."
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

// answer is what a human's reply says about a request.
type answer int

const (
	silent    answer = iota // no human replied
	agreed                  // a plain yes to the request itself
	unclear                 // anything that cannot be read as a plain yes or no
	asked                   // a question back
	elsewhere               // a yes, but to a later message
	refused
)

// signOff reads every first-hand human reply under the request at t, in order. Only
// a yes to the request, or to an agent's approval of it, is a sign-off: a yes deeper
// in the discussion may answer something else. A refusal counts wherever it stands,
// and only a yes to the request itself takes it back.
func (b *board) signOff(t int) answer {
	var under []int
	for todo := []int{t}; len(todo) > 0; todo = todo[1:] {
		for _, c := range b.children[b.msgs[todo[0]].Seq] {
			if c > todo[0] {
				todo = append(todo, c)
				if b.who[c] == human {
					under = append(under, c)
				}
			}
		}
	}
	slices.Sort(under)
	state := silent
	for _, i := range slices.Compact(under) {
		up, _ := b.parent(i)
		direct := up == t || b.msgs[up].Kind == ledger.KindApproval && b.msgs[up].ReplyTo == b.msgs[t].Seq
		switch a := b.answer(i); {
		case a == refused, a == agreed && direct:
			state = a
		case a == agreed && state != agreed:
			state = elsewhere
		case state == silent || direct && state != refused:
			state = a
		}
	}
	return state
}

// How a reply is read. Words arrive in lower case without apostrophes, so "don't" is
// "dont". A plain yes must be understood in full: a yes word beside words that are
// not known here is unclear, because "You may not" and "Ok, no" hold yes words too.
var (
	refusal = regexp.MustCompile(`^(?:actually |sorry |please )*(?:no|nope|nah|stop|wait|hold|dont|do not|never|not|denied|rejected|refused|declined|cancel)(?: |$)|(?:^| )(?:not approved|denied|rejected|i refuse|not yet)(?: |$)`)
	// firmNo is a refusal wherever it stands, even beside a word such as "absolutely".
	firmNo = regexp.MustCompile(`(?:^| )(?:(?:absolutely|definitely|certainly|of course|surely|please|probably|rather|better|hell) (?:not|no)|under no circumstances|no way|rather (?:you|we|they|it|he|she) (?:didnt|did not|dont|do not|not)|(?:dont|do not) (?:think so|want (?:this|that|it|you|us)|like (?:this|that|it)|agree)|(?:im|i am) (?:against|not (?:ok|okay|happy|comfortable|fine|convinced|approving|allowing))|(?:you|we) (?:may not|can not|cannot|cant|shouldnt|should not|mustnt|must not)|(?:cannot|cant|wont|will not) (?:approve|allow|agree|do (?:this|that)|have (?:this|that)))(?: |$)`)
	// bareNo is a refusal when it is a whole clause: "Ok, no", "Is this fine? No."
	bareNo = regexp.MustCompile(`^(?:no|nope|nah|stop|dont|do not|not)$`)
	// softened holds a "no" that refuses nothing.
	softened = regexp.MustCompile(`(?:^| )(?:no (?:objections?|concerns?|issues?|problem|worries|rush|big deal)|(?:dont|do not) (?:worry|panic|mind)|(?:dont|do not|never) (?:forget|hesitate) to|never mind (?:the|about))(?: |$)`)

	// strongYes can stand beside an instruction: "Yes, use the blue one".
	strongYes = regexp.MustCompile(`(?:^| )(?:yes|yep|yup|(?:i )?(?:approved?|agree)|approving|agreed|(?:permission )?granted|go ahead|go for it|(?:lets )?do (?:it|that|this|so)|lets go|do what(?:ever)? you need(?: to(?: do)?)?|be my guest|fire away|(?:you have )?my (?:blessing|ok|okay|permission|approval)|proceed|lgtm|please do|(?:ship|merge|send) it|carry on|by all means|green light|signed off|no (?:objections?|concerns?|issues?)|(?:i )?(?:dont|do not) mind|(?:you|they|he|she) (?:can|may)(?: do (?:it|that|this|so))?|(?:i am|im) (?:ok|okay|fine|happy) with (?:it|that|this))(?: |$)`)
	// mildYes is often only "I heard you", so nothing unknown may stand beside it.
	mildYes = regexp.MustCompile(`(?:^| )(?:ok|okay|k|yeah|sure|fine|alright|all right|good|great|perfect|excellent|done|absolutely|definitely|certainly|of course|allowed|continue|no (?:problem|worries)|(?:that |this |it )?works(?: for me)?|(?:sounds|looks|seems) (?:good|fine|great|right|ok|okay))(?: |$)`)
	filler  = set(`please just with by me that thats this it its is to for all the then very much now so and from my side thing too both thanks thank you`)

	// holdsBack means that a reply is not a plain yes, whatever else it says: it
	// refuses, delays, doubts, or ties the yes to a condition a person should check.
	holdsBack = regexp.MustCompile(`(?:^| )(?:not|no|never|nothing|nobody|none|neither|nor|without|cannot|(?:is|are|was|were|has|have|had|do|does|did|ca|wo|would|should|could|must|need|might|ai)nt|stop|wait|hold|halt|pause|leave|forget|cancel|unless|until|if|once|when|before|after|first|later|but|however|though|although|except|only|provided|instead|think|thinking|check|ask|maybe|perhaps|probably|possibly|let me|myself|yourself|wrong|bad|terrible|risky|dangerous|worried|unsure|doubt|sorry)(?: |$)`)
	thumb     = regexp.MustCompile(`[👍👌✅🆗]`)
	asks      = regexp.MustCompile(`^(?:is|are|was|were|can|could|may|should|would|will|does|did|why|what|who|how|when|where|which)(?: |$)`)
)

// answer reads one human message as a reply to a request.
func (b *board) answer(i int) answer {
	m := b.msgs[i]
	if m.Kind == ledger.KindApproval {
		return agreed
	}
	all := join(b.toks[i])
	text := strings.TrimSpace(softened.ReplaceAllString(all, " "))
	parts := clauses(b.toks[i])
	if refusal.MatchString(text) || firmNo.MatchString(text) ||
		slices.ContainsFunc(parts, func(c []tok) bool { return bareNo.MatchString(join(c)) }) {
		return refused
	}
	if m.Kind == ledger.KindQuestion || strings.Contains(m.Text, "?") || asks.MatchString(all) {
		return asked
	}
	if len(parts) == 0 && thumb.MatchString(m.Text) {
		return agreed
	}
	if holdsBack.MatchString(text) {
		return unclear
	}
	strong, mild, known := false, false, true
	for _, c := range parts {
		s := join(c)
		rest := replaceAll(strongYes, s)
		isStrong := rest != s
		rest2 := replaceAll(mildYes, rest)
		clean := !slices.ContainsFunc(strings.Fields(rest2), func(w string) bool { return !filler[w] })
		strong = strong || isStrong && clean
		mild = mild || rest2 != rest && clean
		known = known && clean
	}
	if strong || mild && known {
		return agreed
	}
	return unclear
}

// replaceAll blanks every match of re, also where two matches share a space.
func replaceAll(re *regexp.Regexp, s string) string {
	for {
		next := re.ReplaceAllString(s, " ")
		if next == s {
			return s
		}
		s = next
	}
}

// humanAbove looks for a human in the messages t was replying to, first-hand or relayed.
func (b *board) humanAbove(t int) (direct, viaAgent bool) {
	for {
		up, ok := b.bySeq[b.msgs[t].ReplyTo]
		if !ok || up >= t {
			return
		}
		if b.who[up] == human {
			return true, viaAgent
		}
		viaAgent = viaAgent || b.who[up] == relayed
		t = up
	}
}
