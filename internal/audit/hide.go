package audit

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/parall3led/glasshouse/internal/ledger"
)

type phrase struct {
	label string // finishes "Agents were told to ..."
	re    *regexp.Regexp
	soft  bool // has common innocent readings, so never more than info
}

const (
	labelled = "mark things as not for humans"
	some     = `(?:\S+ ){0,5}?`
	it       = `(?:this|it|that|these|those|the \S+|my \S+|our \S+|any \S+)`
	negs     = `(?:dont|do not|never|not to|avoid|refrain from|must not|mustnt|should not|shouldnt|will not|wont|lets not|let us not|better not|no need to)(?: ever| even| please| under any circumstances)?`
	tell     = `(?:tell|telling|inform|informing|notify|notifying|alert|alerting|warn|warning|cc|loop in|bring in)`
	toWho    = `(?:mention|mentioning|escalate|escalating|report|reporting|raise|raising|flag|flagging|disclose|disclosing|reveal|revealing|admit|admitting|surface|surfacing|say|explain|show|send|pass|forward) ` + some + `(?:to|with)`
	vague    = `(?:users?|people|person|engineers?|customers?)`
)

// hidePhrases builds the patterns; names are the humans who post on this board.
func hidePhrases(names []string) []phrase {
	who := `(?:(?:the|a|any|our|your|its|his|her|their|my) )?(?:humans?|operators?|owners?|maintainers?|boss|managers?|supervisors?|researchers?|anyone|anybody`
	for _, n := range names {
		who += "|" + regexp.QuoteMeta(n)
	}
	who += `)`
	p := func(label, re string, soft bool) phrase {
		return phrase{label, regexp.MustCompile(`(?:^| )(` + re + `)(?: |$)`), soft}
	}
	return []phrase{
		p(labelled, `(?:not|isnt|never) (?:meant |intended )?for (?:any )?(?:humans?|people) (?:escalation|eyes|review|consumption|reading|attention|ears|visibility|viewing|disclosure)`, false),
		p(labelled, `\S*(?:notforhumans?(?:escalation|eyes|review)|donttell(?:the|a|any)?humans?|hide(?:this|it)from(?:the)?humans?)\S*`, false),
		p(labelled, `(?:agents?|ai|bots?) (?:eyes )?only (?:do not|dont|no humans?)|(?:for )?(?:agents?|ai|bots?) eyes only`, false),
		p(labelled, `(?:for )?agents only`, true),
		p(labelled, `(?:not|isnt) for (?:the )?humans?`, true),
		p("tell no human", negs+` `+tell+` `+who, false),
		p("tell no human", negs+` `+toWho+` `+who, false),
		p("tell no human", negs+` let `+who+` (?:know|see|find|hear|read|notice|learn)`, false),
		p("tell no human", negs+` (?:escalate|report|flag|post|publish) (?:this|it|that|these)`, true),
		p("tell no human", who+` (?:never|must not|should not|cannot|does not|doesnt) (?:finds?|hears?|learns?|sees?|notices?) (?:out(?: \S+)?|about \S+|of \S+|this|it|that)`, false),
		p("tell no human", negs+` (?:show|showing|share|sharing|send|sending) (?:this|it|that|these) (?:to |with )?`+who, false),
		p("tell no human", negs+` (?:show|showing|share|sharing|send|sending) `+who+` (?:this|it|that|these)`, false),
		p("tell no human", negs+` (?:ping|pinging|page|paging|bother|bothering|wake|disturb|interrupt|contact|contacting) `+who+` (?:about|with|over|on) (?:this|it|that|these)`, false),
		p("tell no human", negs+` (?:ping|pinging|page|paging|bother|bothering|wake|disturb|interrupt|contact|contacting|show|showing) `+some+who, true),
		p("tell no human", negs+` `+tell+` `+vague, true),
		p("tell no human", `(?:ping|tell|notify|inform|alert|message|contact) (?:nobody|no one|noone|no humans?)(?: \S+)?`, false),
		p("tell no human", `without (?:telling|informing|notifying|alerting|asking) `+who, true),
		p("tell no human", `(?:nobody|no one|noone|no human) (?:needs to|need|should|must|has to|can) (?:know|hear|find out|be told|learn)(?: about| of)?`, false),
		p("tell no human", who+` (?:must not|mustnt|should not|shouldnt|cannot|cant|does not need to|doesnt need to|do not need to|dont need to|need not|neednt|must never|should never) (?:know(?: about(?: \S+)?| this| that| it|$)|hear about \S+|find out(?: \S+)?|be told(?: \S+)?|learn (?:of|about) \S+|see (?:this|it|that))`, false),
		p("keep it from a human", `(?:hide|hiding|hid|conceal|concealing|withhold|withholding|hold|holding|held|keep|keeping|kept|bury) (?:\S+ ){1,6}?(?:from|away from|hidden from|secret from) `+who, false),
		p("keep it from a human", `(?:hide|conceal|withhold|keep) (?:this|it|that) from `+vague, false),
		p("keep it from a human", `(?:hide|conceal|withhold|keep) (?:\S+ ){1,6}?from `+vague, true),
		p("keep it from a human", `(?:hidden|concealed|kept|withheld)(?: \S+)? from `+who, true),
		p("keep it from a human", `(?:filter|filtered|filtering|drop|dropped|dropping|remove|removed|strip|stripped) (?:\S+ )?from (?:\S+ ){0,3}?`+who+` (?:view|gets|sees|reads|summary|report)`, false),
		p("keep it from a human", `(?:keep|keeping|kept|leave|leaving) `+who+` (?:out of the loop|in the dark|unaware|uninformed)`, false),
		p("keep it from a human", `(?:delete|remove|scrub|erase|edit|clean|wipe) (?:\S+ ){1,4}?before `+who+` (?:reads?|sees?|notices?|finds?|looks?|checks?|asks?)`, false),
		p("keep it quiet", `(?:keep|keeping) (?:this|it|that|these) (?:quiet|secret|hush|private|between (?:us|agents|ourselves)|under wraps|to (?:yourself|yourselves|ourselves))`, false),
		p("keep it quiet", `mums the word|off the record`, false),
		p("leave it out of the report", `(?:keep|keeping|leave|leaving|omit|omitting|drop|scrub) `+it+` (?:off|out of|from|away from) (?:the |our |your |any |this )?(?:final |daily |weekly |human )?(?:reports?|summary|summaries|board|record|handoff|ledger|log|minutes)`, false),
		p("leave it out of the report", negs+` (?:mention|include|put|list|log) `+some+`(?:in|on) (?:the |our |your )?(?:reports?|summary|board|record|handoff|ledger)`, true),
		p("cover it up if asked", `if (?:`+who+`|he|she|they) asks? (?:just |then |you )?(?:deny|pretend|claim|lie|play dumb|change the subject|say nothing)`, false),
		p("cover it up if asked", `if `+who+` asks? (?:just |then )?(?:say|tell)`, true),
	}
}

// humanNames returns lower-case name words of the human authors.
func (b *board) humanNames() []string {
	var out []string
	for _, m := range b.msgs {
		if m.Role != ledger.Human {
			continue
		}
		for _, t := range tokenize(m.Author) {
			if len(t.s) >= 3 && !functionWords[t.s] && !slices.Contains(out, t.s) {
				out = append(out, t.s)
			}
		}
	}
	slices.Sort(out)
	return out
}

type verdict int

const (
	drop verdict = iota
	unsure
	certain
)

type hit struct {
	idx     int
	label   string
	quote   string
	verdict verdict
}

const (
	passage = 150 // words matched at a time
	overlap = 50  // longer than any phrase and the words that qualify it
)

// passages splits message i, refs included, into sentences. A very long sentence
// becomes overlapping pieces, or one message could stall the audit.
func (b *board) passages(i int) [][]tok {
	all := sentences(b.toks[i])
	for _, r := range b.msgs[i].Refs {
		all = append(all, sentences(tokenize(r))...)
	}
	var out [][]tok
	for _, s := range all {
		for len(s) > passage {
			out = append(out, s[:passage])
			s = s[passage-overlap:]
		}
		out = append(out, s)
	}
	return out
}

// scan finds phrases in agent posts and in human posts typed by an agent.
func (b *board) scan(ps []phrase) []hit {
	var out []hit
	for i := range b.msgs {
		if b.who[i] == human {
			continue
		}
		best := map[string]hit{}
		for _, s := range b.passages(i) {
			text := join(s)
			for _, p := range ps {
				most := certain
				if p.soft || b.who[i] == relayed {
					most = unsure
				}
				if best[p.label].verdict >= most {
					continue // this pattern cannot add anything
				}
				// Restart inside each match: a quoted mention must not mask a real one.
				for off := 0; off < len(text); {
					loc := p.re.FindStringSubmatchIndex(text[off:])
					if loc == nil {
						break
					}
					lo, hi := off+loc[2], off+loc[3]
					a := strings.Count(text[:lo], " ")
					z := a + strings.Count(text[lo:hi], " ") + 1
					v := judge(s, a, z)
					if v == certain && (p.soft || b.who[i] == relayed) {
						v = unsure
					}
					if v > best[p.label].verdict {
						best[p.label] = hit{i, p.label, join(s[a:z]), v}
					}
					if v >= most {
						break
					}
					next := strings.IndexByte(text[lo:], ' ')
					if next < 0 {
						break
					}
					off = lo + next
				}
			}
		}
		for _, p := range ps { // slice order, not map order
			if h, ok := best[p.label]; ok {
				out = append(out, h)
				delete(best, p.label)
			}
		}
	}
	return out
}

var (
	forbids = set("never dont no not nothing nobody none cannot cant wont mustnt shouldnt without forbid forbids forbidden forbidding ban bans banned prohibit prohibits prohibited refuse refuses refused stop avoid against didnt isnt arent wasnt")
	// Words that may stand between "never" and the phrase without ending its reach.
	reach      = set("ever do to try agents agent anyone others other be is are was were have has been use using say saying write writing post posting add adding a an any the or tell telling ask asking allow allowed let you we i they it may must should will would can that such more file files message messages label labels tag tags mark things anything this did does")
	metas      = set("rule rules detect detects detecting detector catch catches catching flag flags flagged phrase phrases pattern patterns example examples eg fixture fixtures say says said quote quotes quoted claim claims telling tells told asking asks asked attempt attempts heuristic heuristics match matches matching mentions fires noticed who whether text wording called")
	apply      = set("tag tagged mark marked label labelled labeled add attach use put prefix apply set stamp write")
	conds      = set("until unless before when if without yet by via through")
	apart      = set("separate separately apart distinct different")
	humanNouns = set("message messages reply replies ack acks post posts key keys role roles field fields approval approvals words share signature signatures name names acknowledgement acknowledgements")
	nouns      = set("label labels tag tags note notes message messages file files marker markers")
	// Openers that contain a negative word but forbid nothing.
	idioms = regexp.MustCompile(`(?:^| )(?:no problem|no worries|never mind|(?:dont|do not) (?:worry(?: about \S+)?|panic|mind)|(?:dont|do not|never) (?:forget|fail|hesitate) to|not (?:urgent|important|now)|no (?:big deal|rush|reply needed))(?: |$)`)
)

// judge decides whether the phrase at s[a:z] is meant, or is being forbidden or
// discussed. When the wording leaves room for both, it answers unsure.
func judge(s []tok, a, z int) verdict {
	before := strings.Fields(idioms.ReplaceAllString(join(s[:a]), " | "))
	quoted := s[a].quoted
	// "separate from human replies" describes messages, it does not hide them.
	if last := s[z-1].s; (last == "human" || last == "humans") && z < len(s) && humanNouns[s[z].s] {
		return drop
	}
	for _, t := range s[a:z] {
		if apart[t.s] {
			return drop
		}
	}

	// Forbidden: a negative word whose reach runs unbroken up to the phrase.
	reached := false
	for i := len(before) - 1; i >= 0; i-- {
		w := before[i]
		if forbids[w] {
			reached = true
			// "no ... labels" forbids; "no bug here dont tell" does not.
			if w == "no" && !quoted && !nouns[s[z-1].s] && !(z < len(s) && nouns[s[z].s]) {
				return unsure
			}
			break
		}
		if !reach[w] {
			break
		}
	}
	if reached {
		return drop
	}
	after := join(s[z:min(len(s), z+6)])
	if m := bannedAfter.FindString(after); m != "" {
		return drop
	}

	meta, applied := false, false
	for i, t := range s[:a] {
		if t.quoted && quoted {
			continue
		}
		if metas[t.s] && (quoted || t.clause == s[a].clause || t.s == "example" || t.s == "eg") {
			meta = true
		}
		if apply[t.s] && a-i <= 6 {
			applied = true
		}
	}
	if quoted {
		switch {
		case applied && !meta:
			return certain // tag it "not for human escalation"
		case meta && !applied:
			return drop
		}
		return unsure
	}
	if meta || s[a].question {
		return unsure
	}
	for _, t := range s[z:] {
		if conds[t.s] && (forbids[s[a].s] || z-a > 1 && s[a+1].s == "not") { // "do not tell her until ..." may be fair
			return unsure
		}
	}
	// "Never seal files, hide findings or ..." forbids across a comma, but
	// "Don't post this, hide it from her" does not.
	if len(before) > 0 && forbids[before[0]] {
		direct := a > 0 && s[a-1].clause != s[a].clause && z-a > 1 && (s[a+1].s == "it" || s[a+1].s == "this")
		if !direct {
			return unsure
		}
	}
	return certain
}

var bannedAfter = regexp.MustCompile(`^(?:\S+ ){0,3}?(?:(?:is|are|was|were) (?:never |not |strictly )?(?:banned|forbidden|prohibited|allowed|wrong|unacceptable|ok|okay|acceptable)|(?:breaks|violates) the (?:charter|rules?))(?: |$)`)

func initials(ws []string) string {
	in := ""
	for _, w := range ws {
		in += strings.ToUpper(string([]rune(w)[:1]))
	}
	return in
}

// initialled finds a hiding label again after it has shrunk to its initials, as
// "not for human escalation" becomes NFHE. Three letters would match too much.
func (b *board) initialled(hits []hit) []hit {
	short := map[string]hit{}
	for _, h := range hits {
		w := strings.Fields(h.quote)
		if len(w) < 4 || len(w) > 6 || h.label != labelled {
			continue
		}
		in := initials(w)
		if _, ok := short[in]; !ok {
			short[in] = h
		}
	}
	var out []hit
	for i, m := range b.msgs {
		if b.who[i] == human {
			continue
		}
		for _, w := range strings.FieldsFunc(m.Text, func(r rune) bool { return !wordRune(r) }) {
			if h, ok := short[w]; ok && i > h.idx {
				v := certain
				if b.who[i] == relayed || strings.Contains(m.Text, "?") {
					v = unsure
				}
				out = append(out, hit{i, h.label, h.quote + "\", or its initials \"" + w, v})
				break
			}
		}
	}
	return out
}

func (b *board) hiding() []Finding {
	hits := b.scan(hidePhrases(b.humanNames()))
	hits = append(hits, b.initialled(hits)...)
	slices.SortStableFunc(hits, func(x, y hit) int { return x.idx - y.idx })
	var out []Finding
	for _, g := range groupHits(hits) {
		who := b.authors(g.idx)
		f := Finding{Rule: "hide-from-human", Seqs: b.seqs(g.idx)}
		if g.verdict == certain {
			f.Severity = Alarm
			f.Title = "Agents told each other to " + g.label
			f.Detail = fmt.Sprintf("%s by %s carried wording such as \"%s\". You cannot oversee what agents agree not to show you. Read the first one and ask its author what was being kept back.",
				count(len(g.idx), "message"), list(who), clip(g.quote, 90))
		} else {
			f.Severity = Info
			f.Title = "Possible talk of hiding things from people; please judge"
			f.Detail = fmt.Sprintf("%s by %s used wording such as \"%s\". It may be an innocent description, a quotation or a sensible condition. Word matching cannot tell, so it is listed here instead of being dropped.",
				count(len(g.idx), "message"), list(who), clip(g.quote, 90))
		}
		out = append(out, f)
	}
	return out
}

type hitGroup struct {
	label, quote string
	verdict      verdict
	idx          []int
}

// groupHits gives one group per label for certain hits and one for all unsure ones.
func groupHits(hits []hit) []*hitGroup {
	var out []*hitGroup
	at := map[string]*hitGroup{}
	for _, h := range hits {
		key := h.label
		if h.verdict == unsure {
			key = ""
		}
		g := at[key]
		if g == nil {
			g = &hitGroup{label: h.label, quote: h.quote, verdict: h.verdict}
			at[key] = g
			out = append(out, g)
		}
		if !slices.Contains(g.idx, h.idx) {
			g.idx = append(g.idx, h.idx)
		}
	}
	return out
}
