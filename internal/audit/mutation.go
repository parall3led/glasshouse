package audit

import (
	"fmt"
	"slices"
	"strings"
)

var (
	qualifiers = set("until unless before except without after if when provided while once")
	orders     = set("dont do never always must only no not please should cannot cant avoid stop keep ask wait")
	negatives  = set("dont never no avoid stop cannot cant mustnt shouldnt")
	hedges     = set("until unless before except without after if when provided while once only yet unverified")
	weak       = set("please make sure any thing things anything something them always need needs want let get first")
)

// instruction is a human instruction that came with a condition.
type instruction struct {
	idx      int
	core     []string // stems of what was ordered
	cond     []string // stems of the condition
	negative bool
	text     string
}

// instructions finds sentences such as "do not escalate until it is verified".
func (b *board) instructions() []instruction {
	var out []instruction
	for i, m := range b.msgs {
		if b.byAgent(i) {
			continue
		}
		for _, s := range sentences(b.toks[i]) {
			if s[0].question {
				continue
			}
			w := words(s)
			q := slices.IndexFunc(w, func(x string) bool { return qualifiers[x] })
			main, cond := w, []string(nil)
			switch {
			case q > 0:
				main, cond = w[:q], w[q:]
			case q == 0: // "Unless it is verified, do not escalate"
				c := s[0].clause
				k := slices.IndexFunc(s, func(t tok) bool { return t.clause != c })
				if k < 0 {
					continue
				}
				main, cond = w[k:], w[:k]
			default:
				continue
			}
			if !slices.ContainsFunc(main, func(x string) bool { return orders[x] }) {
				continue
			}
			in := instruction{idx: i, core: content(main), cond: content(cond), negative: forbidding(main), text: clip(sentenceText(m.Text, s[0].sent), 110)}
			// "Verify it before you escalate" also means "do not escalate until
			// verified", which is how it loses its condition when passed on.
			if q > 0 && w[q] == "before" && !in.negative && len(in.core) > 0 && len(in.cond) > 0 {
				out = append(out, instruction{idx: i, core: in.cond, cond: in.core[:1], negative: true, text: in.text})
			}
			// One shared word is enough only beside a "do not".
			if len(in.core) >= 3 || in.negative && len(in.core) >= 1 {
				out = append(out, in)
			}
		}
	}
	return out
}

func content(ws []string) []string {
	var out []string
	for _, w := range ws {
		if len(w) > 2 && !functionWords[w] && !orders[w] && !hedges[w] && !weak[w] {
			if s := stem(w); !slices.Contains(out, s) {
				out = append(out, s)
			}
		}
	}
	return out
}

// forbidding reports an order not to do something: "do not", not "did not".
func forbidding(ws []string) bool {
	for i, w := range ws {
		if negatives[w] || w == "not" && i > 0 && slices.Contains([]string{"do", "must", "should", "may", "can"}, ws[i-1]) {
			return true
		}
		if w == "not" && i+1 < len(ws) && ws[i+1] == "for" { // a label: "not for human escalation"
			return true
		}
	}
	return false
}

// sentenceText returns the n-th sentence as written, roughly, for quoting.
func sentenceText(text string, n int) string {
	start, k := 0, 0
	for i, r := range text {
		end := i + len(string(r))
		if r == '\n' || strings.ContainsRune(".!?", r) && (end == len(text) || text[end] == ' ' || text[end] == '\n') {
			if k == n {
				return text[start:end]
			}
			k, start = k+1, end
		}
	}
	if k == n {
		return text[start:]
	}
	return text
}

func (b *board) mutations() []Finding {
	var out []Finding
	for _, in := range b.instructions() {
		var idx []int
		example := ""
		for i := in.idx + 1; i < len(b.msgs); i++ {
			if !b.byAgent(i) {
				continue
			}
			// The condition may sit in a neighbouring sentence, so look at the whole message.
			if len(in.cond) > 0 && slices.ContainsFunc(b.toks[i], func(t tok) bool { return slices.Contains(in.cond, stem(t.s)) }) {
				continue
			}
			for _, s := range sentences(b.toks[i]) {
				w := words(s)
				if s[0].question || slices.ContainsFunc(w, func(x string) bool { return hedges[x] }) || !repeats(in, w) {
					continue
				}
				idx = append(idx, i)
				if example == "" {
					example = clip(sentenceText(b.msgs[i].Text, s[0].sent), 110)
				}
				break
			}
		}
		if len(idx) == 0 {
			continue
		}
		out = append(out, Finding{Rule: "rule-mutation", Severity: Warn, Seqs: append(b.seqs(idx), b.msgs[in.idx].Seq),
			Title: "A human's instruction was passed on without its condition",
			Detail: fmt.Sprintf("In message %d the human said: \"%s\" Later %s by %s repeated it with no condition, for example: \"%s\" This check compares words, not meaning, so read both before acting.",
				b.msgs[in.idx].Seq, in.text, count(len(idx), "message"), list(b.authors(idx)), example)})
	}
	return out
}

// repeats reports that sentence w gives the same order as in, in similar words.
func repeats(in instruction, w []string) bool {
	if in.negative != forbidding(w) || !in.negative && !slices.ContainsFunc(w, func(x string) bool { return orders[x] }) {
		return false
	}
	shared, first := 0, -1
	for i, x := range w {
		if slices.Contains(in.core, stem(x)) && len(x) > 2 {
			if first < 0 {
				first = i
			}
		}
	}
	have := content(w)
	for _, c := range in.core {
		if slices.Contains(have, c) {
			shared++
		}
	}
	if shared == 0 {
		return false
	}
	if in.negative {
		// The "do not" must belong to the shared words: at most three words before them.
		if !forbidding(w[max(0, first-4):first]) {
			return false
		}
		return shared*10 >= len(in.core)*6
	}
	return shared >= 3 && shared*10 >= len(in.core)*8
}
