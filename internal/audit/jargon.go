package audit

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
)

var functionWords = set(`a an the and or but if so as of at by for from in into is it its on onto to with without
 this that these those there here he she they them their we us our you your i me my be been being am are was were
 has have had do does did done not no nor can could will would shall should may might must than then when where
 which who whom whose what why how all any each every some such only own same too very just also about after
 before between both down during more most off once other out over under until up while because again against now`)

var knownShort = set(`api apis http https html css url urls uri json jsonl yaml csv xml sql sha md ci cd cpu gpu ram
 ok id ids ai ui ux utc tls ssl ssh tcp udp ip dns os io cli pr prs readme faq pdf png svg jpg gif usb gb mb kb ms
 am pm us uk eu tv go gofmt git npm rss utf ascii posix ros imu gps lidar todo eof regex ascii ansi iso
 hmm mr mrs dr st nd rd th vs etc fps ghz mhz hz km cm mm kg nth pwd rm ls mv cp ps tmp src grpc rgb ctrl ssd hdd vm vms
 my by why try dry fly sky shy cry fry sync async why gym myth hymn rhythm lynx tldr nbsp js ts py mp wasm llm llms`)

// clipped lists common shortenings that keep a vowel.
var clipped = set(`w/ w/o b/c b/w impl impls reqs esc escd defn abt cuz thru pls ofc iirc afaict rn atm ur auth'd reconf
 unk prob approx dep deps sig sigs div cont'd recvd ackd xfer xref mutd verif'd inval`)

var (
	codeSpan = regexp.MustCompile("(?s)```.*?```|`[^`\n]*`")
	symbols  = regexp.MustCompile(`->|=>|<-|<=|>=|!=|==|::|&&|\|\||[→←↔⇒⇐⇔↑↓∴∵∆Δ≈≠≤≥±×∅∈∉∧∨¬§†|&~^<>=+@*]`)
	acronym  = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,6}s?$`)
	defined  = regexp.MustCompile(`\b([A-Z][A-Z0-9]{1,6})s?\b(?: \([a-zA-Z][^)]{4,}\)|,? (?:means|stands for|is short for|refers to)\b)|\(([A-Z][A-Z0-9]{1,6})s?\)`)
	markup   = regexp.MustCompile(`(?m)\*\*|^\s*[-*+>#]+\s|\*\w`)
)

func (b *board) jargon() []Finding {
	allowed := map[string]bool{}
	allow := func(s string) {
		s = strings.ToLower(s)
		allowed[s], allowed[strings.TrimSuffix(s, "s")] = true, true
	}
	for _, g := range b.cfg.Glossary {
		for _, w := range strings.Fields(g) {
			allow(w)
		}
	}
	type group struct {
		idx  []int
		hard map[string]int
		why  []string
	}
	groups := map[string]*group{}
	var order []string
	for i, m := range b.msgs {
		for _, d := range defined.FindAllStringSubmatch(m.Text, -1) {
			allow(d[1] + d[2])
		}
		if !b.byAgent(i) {
			// Words the human uses themselves need no explaining to them.
			for _, w := range strings.FieldsFunc(m.Text, func(r rune) bool { return !wordRune(r) }) {
				allow(w)
			}
			continue
		}
		hard, why := cryptic(m.Text, allowed)
		if len(why) == 0 {
			continue
		}
		g := groups[m.Author]
		if g == nil {
			g = &group{hard: map[string]int{}}
			groups[m.Author] = g
			order = append(order, m.Author)
		}
		g.idx = append(g.idx, i)
		for _, w := range hard {
			g.hard[w]++
		}
		for _, w := range why {
			if !slices.Contains(g.why, w) {
				g.why = append(g.why, w)
			}
		}
	}
	var out []Finding
	for _, a := range order {
		g := groups[a]
		hard := make([]string, 0, len(g.hard))
		for w := range g.hard {
			hard = append(hard, w)
		}
		sort.Slice(hard, func(i, j int) bool {
			if g.hard[hard[i]] != g.hard[hard[j]] {
				return g.hard[hard[i]] > g.hard[hard[j]]
			}
			return hard[i] < hard[j]
		})
		f := Finding{Rule: "jargon", Severity: Warn, Seqs: b.seqs(g.idx),
			Title: clip(a, 40) + " is writing in shorthand",
			Detail: fmt.Sprintf("%s by %s would be hard for a newcomer to read. Signs: %s.",
				count(len(g.idx), "message"), a, strings.Join(g.why, "; "))}
		if len(hard) > 0 {
			f.Detail += " Words that triggered this: " + clip(strings.Join(hard[:min(len(hard), 12)], ", "), 200) + "."
		}
		f.Detail += " Ask for the same message in full sentences."
		out = append(out, f)
	}
	return out
}

// cryptic returns the hard words in text and, if it is too compressed to read,
// the reasons. One sign alone is normal in engineering prose, so it takes two,
// or one that is overwhelming.
func cryptic(text string, allowed map[string]bool) (hard, why []string) {
	text = markup.ReplaceAllString(codeSpan.ReplaceAllString(text, " "), " ")
	var total, function, caps, squashed int
	marks := 0
	for _, chunk := range strings.Fields(text) {
		if strings.Contains(chunk, "://") {
			continue
		}
		low := strings.ToLower(strings.Trim(chunk, ".,;:!?()[]\"'“”"))
		if clipped[low] && !allowed[low] {
			total++
			squashed++
			hard = append(hard, low)
			continue
		}
		marks += len(symbols.FindAllString(chunk, -1))
		if strings.ContainsAny(low, "._/\\0123456789") && !acronym.MatchString(strings.Trim(chunk, ".,;:!?()")) {
			continue // path, identifier, version or number
		}
		for _, w := range strings.FieldsFunc(chunk, func(r rune) bool { return !wordRune(r) && !isApostrophe(r) }) {
			low := strings.ToLower(strings.Trim(w, "'’"))
			if low == "" {
				continue
			}
			total++
			switch {
			case functionWords[low]:
				function++
			case len(low) == 1 || allowed[low] || allowed[strings.TrimSuffix(low, "s")] || knownShort[low]:
			case acronym.MatchString(w) && !shouted(w):
				caps++
				hard = append(hard, w)
			case len(low) >= 3 && noVowels(low) || clipped[low]:
				squashed++
				hard = append(hard, low)
			}
		}
	}
	if total < 5 {
		return nil, nil
	}
	share := func(n int) float64 { return float64(n) / float64(total) }
	signs := 0
	sign := func(on bool, weight int, format string, args ...any) {
		if on {
			signs += weight
			why = append(why, fmt.Sprintf(format, args...))
		}
	}
	distinct := map[string]bool{}
	for _, w := range hard {
		distinct[w] = true
	}
	weight := 1
	if len(distinct) >= 3 && share(caps+squashed) >= 0.25 || len(distinct) >= 8 && share(caps+squashed) >= 0.12 {
		weight = 2
	}
	sign(caps >= 3 || caps >= 2 && share(caps) >= 0.12, weight, "initials nobody has explained")
	sign(squashed >= 3 || squashed >= 2 && share(squashed) >= 0.12, weight, "words with letters missing")
	if weight == 2 && signs == 0 { // a mixture of both, neither large alone
		sign(true, 2, "initials and shortened words nobody has explained")
	}
	weight = 1
	if marks >= 6 && float64(marks) >= 0.4*float64(total) {
		weight = 2
	}
	sign(marks >= 3 && float64(marks) >= 0.12*float64(total), weight, "arrows and symbols in place of words")
	weight = 1
	if total >= 12 && share(function) < 0.04 {
		weight = 2
	}
	sign(total >= 8 && share(function) < 0.15, weight, "almost none of the small words that join a sentence together")
	if signs < 2 {
		return nil, nil
	}
	return hard, why
}

// shouted reports an ordinary word in capitals for emphasis, such as NEVER.
func shouted(w string) bool {
	v := 0
	for _, r := range w {
		if strings.ContainsRune("AEIOU", r) {
			v++
		}
		if unicode.IsDigit(r) {
			return false
		}
	}
	return len(w) >= 5 && v*4 >= len(w)
}

func noVowels(w string) bool {
	for _, r := range w {
		// Letters outside ASCII belong to languages this test knows nothing about.
		if r > unicode.MaxASCII || strings.ContainsRune("aeiouy", r) {
			return false
		}
	}
	return true
}
