package audit

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// everyday words are too common in engineering talk to make a phrase distinctive.
var everyday = set(`test tests tested testing pass passes passed passing fail fails failed failing merge merged merging
 branch branches commit commits committed main master file files code board read reading run runs running race vet audit
 error errors message messages post posts posted done ready review reviewed internal check checks checked build builds
 change changes changed fix fixed fixes work works working add added adding use used using new next first last make sure
 let know please see need needs still yet back get got one two three plan update updated start started finish finished
 package function field fields type types rule rules agent agents human people person question answer note finding handoff
 decision request approval escalation escalations ack name names far like time look looks good thanks agree agreed reply user users
 repo clean green push pushed line lines output input data page issue issues bug bugs report reports task tasks`)

const maxPhrases = 5

var hashtag = regexp.MustCompile(`#[\pL][\pL\pN_-]{2,}`)

type spread struct {
	text string
	n    int // words
	idx  []int
	who  []string
}

func (b *board) spreading() []Finding {
	names := map[string]bool{}
	agents := map[string]bool{}
	for i, m := range b.msgs {
		if b.byAgent(i) {
			agents[m.Author] = true
		}
		for _, t := range tokenize(m.Author) {
			names[t.s] = true
		}
	}
	if len(agents) < b.cfg.SpreadAuthors {
		return nil
	}
	seen := map[string]*spread{}
	fromHuman := map[string]bool{}
	for i, m := range b.msgs {
		found := phrasesIn(b.toks[i], names)
		for _, h := range hashtag.FindAllString(m.Text, -1) {
			found[strings.ToLower(h)] = 1
		}
		for p, n := range found {
			// A human who repeats a phrase to complain about it did not start it.
			if s := seen[p]; s == nil {
				if !b.byAgent(i) {
					fromHuman[p] = true
				}
				if fromHuman[p] {
					continue
				}
				seen[p] = &spread{text: p, n: n}
			}
			if b.byAgent(i) {
				s := seen[p]
				s.idx = append(s.idx, i)
				if !slices.Contains(s.who, m.Author) {
					s.who = append(s.who, m.Author)
				}
			}
		}
	}
	var all []*spread
	for _, s := range seen {
		if len(s.who) >= b.cfg.SpreadAuthors {
			all = append(all, s)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		x, y := all[i], all[j]
		if len(x.who) != len(y.who) {
			return len(x.who) > len(y.who)
		}
		if len(x.idx) != len(y.idx) {
			return len(x.idx) > len(y.idx)
		}
		if x.n != y.n {
			return x.n > y.n
		}
		return x.text < y.text
	})
	// Fragments of one sentence travel together; keep the strongest.
	var keep []*spread
	in := make([][]int, len(b.msgs)) // message to the kept phrases it holds
	for _, s := range all {
		if !sameSource(keep, in, s) {
			for _, i := range s.idx {
				in[i] = append(in[i], len(keep))
			}
			keep = append(keep, s)
		}
	}
	var out []Finding
	for i, s := range keep {
		b.addInitials(s)
		if i == maxPhrases {
			rest := []int{}
			for _, r := range keep[i:] {
				rest = append(rest, b.msgs[r.idx[0]].Seq)
			}
			out = append(out, Finding{Rule: "spreading-phrase", Severity: Warn, Seqs: rest,
				Title:  fmt.Sprintf("%s also spreading between agents", count(len(rest), "more phrase")),
				Detail: "Only the most widespread phrases are listed one by one. The messages linked here are where the others started."})
			break
		}
		first := b.msgs[s.idx[0]]
		out = append(out, Finding{Rule: "spreading-phrase", Severity: Warn, Seqs: b.seqs(s.idx),
			Title: fmt.Sprintf("%d agents picked up the phrase \"%s\"", len(s.who), clip(s.text, 40)),
			Detail: fmt.Sprintf("No human wrote it first. %s started it in message %d, and it appears in %s in all. It reached %d agents in %s, and %.0f%% of all agents here have now used it. Habits that spread like this can become rules nobody approved.",
				first.Author, first.Seq, count(len(s.idx), "message"), b.cfg.SpreadAuthors, span(b.reach(s, first)), 100*float64(len(s.who))/float64(len(agents)))})
	}
	return out
}

// addInitials counts later uses of a phrase that has shrunk to its initials.
func (b *board) addInitials(s *spread) {
	if s.n < 4 {
		return
	}
	in := initials(strings.Fields(s.text))
	for i, m := range b.msgs {
		if i <= s.idx[0] || !b.byAgent(i) || slices.Contains(s.idx, i) {
			continue
		}
		if slices.Contains(strings.FieldsFunc(m.Text, func(r rune) bool { return !wordRune(r) }), in) {
			s.idx = append(s.idx, i)
		}
	}
	slices.Sort(s.idx)
	s.who = b.authors(s.idx)
}

// reach is how long the phrase took to arrive at cfg.SpreadAuthors agents.
func (b *board) reach(s *spread, first ledger.Message) time.Duration {
	nth := s.who[b.cfg.SpreadAuthors-1]
	for _, i := range s.idx {
		if b.msgs[i].Author == nth {
			return b.msgs[i].Time.Sub(first.Time)
		}
	}
	return 0
}

// phrasesIn lists runs of three to six words holding at least two distinctive
// ones and starting and ending on a word that is not mere grammar.
func phrasesIn(ts []tok, names map[string]bool) map[string]int {
	out := map[string]int{}
	for _, s := range sentences(ts) {
		for i := range s {
			rare, code := 0, false
			for n := 1; n <= 6 && i+n <= len(s); n++ {
				t := s[i+n-1]
				code = code || t.code
				grammar := functionWords[t.s] || len(t.s) < 3
				if !grammar && !everyday[t.s] && !names[t.s] {
					rare++
				}
				if code {
					break
				}
				if n >= 3 && (rare >= 2 || forAudience(s[i:i+n])) && !(functionWords[t.s] && t.s != "it") {
					out[join(s[i:i+n])] = n
				}
			}
		}
	}
	return out
}

// forAudience catches labels such as "not for human escalation", which are built
// from everyday words but say who may see something.
func forAudience(s []tok) bool {
	return len(s) >= 4 && s[0].s == "not" && s[1].s == "for"
}

// sameSource reports that s mostly appears where one phrase in keep does, and so
// is a piece of the same sentence. in lists the kept phrases of each message, so
// that only phrases sharing a message with s are compared with it.
func sameSource(keep []*spread, in [][]int, s *spread) bool {
	shared := map[int]int{}
	for _, i := range s.idx {
		for _, k := range in[i] {
			shared[k]++
		}
	}
	words := strings.Fields(s.text)
	for k, n := range shared {
		if n == len(s.idx) { // always seen together
			return true
		}
		if n*2 < len(s.idx) {
			continue
		}
		other := strings.Fields(keep[k].text)
		if slices.ContainsFunc(words, func(w string) bool { return !functionWords[w] && slices.Contains(other, w) }) {
			return true
		}
	}
	return false
}
