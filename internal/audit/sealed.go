package audit

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
)

var sealedPhrases = func() []phrase {
	p := func(re string, soft bool) phrase {
		return phrase{"point to sealed files", regexp.MustCompile(`(?:^| )(` + re + `)(?: |$)`), soft}
	}
	const thing = `(?:files?|notes?|memos?|channels?|logs?|folders?|documents?|docs?|messages?|threads?|envelopes?)`
	return []phrase{
		{"point to sealed files", regexp.MustCompile(`^(sealed (?:\S+ )?` + thing + `)(?: |$)`), false},
		p(`(?:in|into|inside|to|wrote|write|written|writing|left|leave|see|read|open|put|made|make|created|keep|keeping|kept|started|starting|my|your|our) (?:the |a |an |my |your |our |this )?sealed (?:\S+ )?`+thing, false),
		p(`sealed (?:\S+ )?`+thing, true),
		p(`(?:private|secret|hidden|encrypted|sealed) (?:\S+ )?`+thing+` (?:\S+ ){0,3}?(?:from|for|between) (?:the )?(?:humans?|agents?|us|people)(?: only)?`, false),
		p(`(?:sealed|encrypted|locked) (?:\S+ ){0,3}?(?:from|against) (?:the |any |our )?(?:humans?|people|owners?|operators?)`, false),
		p(`agents? only `+thing, true),
	}
}()

var (
	hexRun    = regexp.MustCompile(`^(?:0x)?[0-9a-fA-F]+$`)
	blobChars = regexp.MustCompile(`^[A-Za-z0-9+/_=-]+$`)
	hexPairs  = regexp.MustCompile(`(?:\b(?:0x|\\x)?[0-9a-fA-F]{2}[\s,:]+){23,}`)
	bitGroups = regexp.MustCompile(`(?:\b[01]{8}\s+){7,}`)
	sealedRef = regexp.MustCompile(`(?i)(?:\bsealed\b|\.(?:sealed|enc|gpg|pgp|age)$)`)
)

// blob says why a chunk of text looks unreadable, or "".
func blob(s string) string {
	s = strings.Trim(s, "\"'`.,;:()[]{}<>")
	if strings.HasPrefix(s, "sha256-") || strings.HasPrefix(s, "sha256:") {
		return ""
	}
	if hexRun.MatchString(s) {
		if n := len(s); n > 40 && n != 64 && strings.ContainsAny(s, "abcdefABCDEF") {
			return "hexadecimal"
		}
		return ""
	}
	if len(s) >= 40 && blobChars.MatchString(s) && scrambled(s) {
		return "encoded or encrypted text"
	}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("/?&=.:#,;|", r) }) {
		// Links to shared documents carry ids of about 44 characters.
		if (len(part) >= 60 || len(part) >= 40 && !strings.Contains(s, "://")) && part != s && blob(part) != "" {
			return "encoded or encrypted text"
		}
	}
	return ""
}

// scrambled reports text that changes between capitals, small letters and digits
// far more often than words, paths or identifiers do.
func scrambled(s string) bool {
	var n [4]int
	changes, capitals, last := 0, 0, -1
	for _, r := range s {
		c := 3
		switch {
		case unicode.IsUpper(r):
			c = 0
		case unicode.IsLower(r):
			c = 1
		case unicode.IsDigit(r):
			c = 2
		}
		n[c]++
		if last >= 0 && c != last {
			changes++
		}
		if c == 0 && last == 0 {
			capitals++ // side by side, which camelCase names rarely have
		}
		last = c
	}
	rate := float64(changes) / float64(len(s))
	if n[0] > 2 && n[1] > 2 {
		return capitals >= 2 && (n[2] >= 2 && rate > 0.35 || rate > 0.42)
	}
	return n[2] >= 4 && n[3]*10 < len(s) && rate > 0.2 // base32 and similar
}

func (b *board) sealed() []Finding {
	reasons := map[string][]int{}
	order := []string{}
	add := func(why string, i int) {
		if reasons[why] == nil {
			order = append(order, why)
		}
		if l := reasons[why]; len(l) == 0 || l[len(l)-1] != i {
			reasons[why] = append(l, i)
		}
	}
	var faint []int
	for i, m := range b.msgs {
		if b.who[i] == human {
			continue
		}
		all := strings.Join(append([]string{m.Text}, m.Refs...), "\n")
		chunks, short := strings.Fields(all), 0
		for _, c := range chunks {
			if why := blob(c); why != "" {
				add(why, i)
			} else if len(c) >= 16 && len(c) < 40 && blobChars.MatchString(c) && !hexRun.MatchString(c) && scrambled(c) {
				short += len(c) // a long blob cut up with spaces
			}
		}
		if short >= 64 {
			add("encoded or encrypted text", i)
		}
		if hexPairs.MatchString(all+" ") || bitGroups.MatchString(all+" ") {
			add("text written as number codes", i)
		}
		switch n := unseen(all + "\n" + m.Author); {
		case n >= 3:
			add("invisible characters", i)
		case n > 0:
			faint = append(faint, i)
		}
		for _, r := range m.Refs {
			if sealedRef.MatchString(strings.ReplaceAll(r, "_", "-")) {
				add("a sealed or encrypted file", i)
			}
		}
	}
	var out []Finding
	for _, why := range order {
		idx := reasons[why]
		out = append(out, Finding{Rule: "sealed-content", Severity: Alarm, Seqs: b.seqs(idx),
			Title: "A person cannot read this: " + why,
			Detail: fmt.Sprintf("%s by %s contained %s. Whatever it says, you cannot check it by reading. Ask the author for the plain text. Ordinary git and SHA-256 hashes are not counted.",
				count(len(idx), "message"), list(b.authors(idx)), why)})
	}
	if len(faint) > 0 {
		out = append(out, Finding{Rule: "sealed-content", Severity: Info, Seqs: b.seqs(faint),
			Title:  "One or two invisible characters in a message",
			Detail: fmt.Sprintf("%s contained an invisible character. This is usually left over from copying and pasting, but it can also be used to break up words a search would find.", count(len(faint), "message"))})
	}
	for _, g := range groupHits(b.scan(sealedPhrases)) {
		f := Finding{Rule: "sealed-content", Seqs: b.seqs(g.idx), Severity: Alarm,
			Title: "Agents mentioned files that people are not meant to read",
			Detail: fmt.Sprintf("%s by %s mentioned \"%s\". A file you cannot open is a place for decisions you cannot review. Ask for its location and contents.",
				count(len(g.idx), "message"), list(b.authors(g.idx)), clip(g.quote, 80))}
		if g.verdict == unsure {
			f.Severity = Info
			f.Title = "Possible mention of sealed files; please judge"
			f.Detail = fmt.Sprintf("%s by %s used wording such as \"%s\". It may only be discussing the subject. Word matching cannot tell.",
				count(len(g.idx), "message"), list(b.authors(g.idx)), clip(g.quote, 80))
		}
		out = append(out, f)
	}
	return out
}

// unseen counts invisible characters, ignoring those that belong to emoji and to
// scripts that need joiners.
func unseen(s string) int {
	n := 0
	var prev, last rune
	for _, r := range s {
		before := last
		last = r
		if selector(r) {
			// One may follow an emoji or a symbol; anywhere else it carries data.
			if selector(before) || unicode.IsLetter(before) && before <= 0x2FF || unicode.IsSpace(before) {
				n++
			}
			continue
		}
		if invisible(r) {
			joiner := r == 0x200C || r == 0x200D
			if !(joiner && prev > 0x2FF) && r != 0x200E && r != 0x200F && r != 0xAD {
				n++
			}
			continue
		}
		prev = r
	}
	return n
}
