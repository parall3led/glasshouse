package audit

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

// tok is one lower-cased, look-alike-folded word and where it sat in the text.
// oneNames are well-known names with a capital inside. Read as two words, "on GitHub"
// would look like a phrase that somebody coined.
var oneNames = set(`github gitlab javascript typescript youtube linkedin wordpress postgresql mysql sqlite macbook macos
 iphone ipad ios devops websocket websockets openai deepmind numpy pytorch tensorflow powerpoint onedrive airpods airtag`)

// oneName reports that the word starting at rs[i] is one of oneNames.
func oneName(rs []rune, i int) bool {
	j := i
	for j < len(rs) && wordRune(rs[j]) {
		if j++; j-i > 12 { // longer than any of them
			return false
		}
	}
	return oneNames[strings.ToLower(string(rs[i:j]))]
}

type tok struct {
	s            string
	quoted       bool // inside quotation marks or backticks
	sent, clause int
	code         bool // part of a path, identifier or number, not prose
	question     bool // its sentence ends in a question mark
}

// lookalikes folds letters from other alphabets, and accented Latin, onto ASCII.
var lookalikes = func() map[rune]rune {
	m := map[rune]rune{}
	for _, p := range [][2]string{
		{"аеорсухіјѕһԁқкмнтвпгո", "aeopcyxijshdqkmhtbnrn"},
		{"αβεηικνορτυχ", "abeniknoptux"},
		{"àáâãäåāăą", "aaaaaaaaa"}, {"èéêëēĕėęě", "eeeeeeeee"},
		{"ìíîïīĭįı", "iiiiiiii"}, {"òóôõöøōŏő", "ooooooooo"},
		{"ùúûüūŭůűų", "uuuuuuuuu"}, {"ýÿ", "yy"}, {"çćĉċč", "ccccc"},
		{"ñńņň", "nnnn"}, {"śŝşš", "ssss"}, {"źżž", "zzz"}, {"ţťŧ", "ttt"},
	} {
		to := []rune(p[1])
		for i, r := range []rune(p[0]) {
			m[r] = to[i]
		}
	}
	return m
}()

// selector reports a variation selector, which picks how the character before it
// is drawn and is itself never drawn.
func selector(r rune) bool { return r >= 0xFE00 && r <= 0xFE0F }

// Invisible reports a character that is drawn as nothing or as an empty gap.
func Invisible(r rune) bool { return invisible(r) }

func invisible(r rune) bool {
	return r == 0x115F || r == 0x1160 || r == 0x17B4 || r == 0x17B5 || r >= 0x180B && r <= 0x180F ||
		r == 0x2800 || r == 0x3164 || r == 0xFFA0 || r >= 0xFFF0 && r <= 0xFFFB || r >= 0x1D173 && r <= 0x1D17A ||
		r == 0xAD || r == 0x34F || r == 0x180E || r >= 0x200B && r <= 0x200F ||
		r >= 0x202A && r <= 0x202E || r >= 0x2060 && r <= 0x206F || r == 0xFEFF ||
		r >= 0xFE00 && r <= 0xFE0F || r >= 0xE0000 && r <= 0xE0FFF
}

func fold(r rune) rune {
	if r >= 0x1D400 && r <= 0x1D6A3 { // mathematical bold, italic, script...
		if o := (r - 0x1D400) % 52; o < 26 {
			r = 'a' + o
		} else {
			r = 'a' + o - 26
		}
	}
	r = unicode.ToLower(r)
	if to, ok := lookalikes[r]; ok {
		return to
	}
	return r
}

func isApostrophe(r rune) bool { return strings.ContainsRune("'’‘ʼ`´", r) }

func wordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// quotedRunes marks text inside matched quotation marks. If nearly the whole
// message is quoted, the marks are decoration and nothing counts as quoted.
func quotedRunes(rs []rune) []bool {
	q := make([]bool, len(rs))
	letters, inside := 0, 0
	unclosed := map[rune]int{} // no end for this mark before this rune, so do not search again
	for i := 0; i < len(rs); i++ {
		open := rs[i]
		if i < unclosed[open] {
			continue
		}
		var end func(int) bool
		switch r := rs[i]; {
		case r == '"' || r == '`':
			end = func(j int) bool { return rs[j] == r }
		case r == '“' || r == '”':
			end = func(j int) bool { return rs[j] == '”' || rs[j] == '“' }
		case r == '«':
			end = func(j int) bool { return rs[j] == '»' }
		case (r == '\'' || r == '‘') && (i == 0 || !wordRune(rs[i-1])):
			end = func(j int) bool {
				return (rs[j] == '\'' || rs[j] == '’') && (j+1 == len(rs) || !wordRune(rs[j+1]))
			}
		default:
			continue
		}
		j := i + 1
		for j < len(rs) && rs[j] != '\n' && !end(j) {
			j++
		}
		if j == len(rs) || rs[j] == '\n' {
			unclosed[open] = j
			continue
		}
		for k := i; k <= j; k++ {
			q[k] = true
		}
		i = j
	}
	for i, r := range rs {
		if wordRune(r) {
			letters++
			if q[i] {
				inside++
			}
		}
	}
	if inside*10 >= letters*9 {
		clear(q)
	}
	return q
}

var clauseWords = set("so but because and then")

func tokenize(text string) []tok {
	var rs []rune
	for _, r := range text {
		if r >= 0xFF01 && r <= 0xFF5E { // full-width forms
			r -= 0xFEE0
		}
		if !invisible(r) && !unicode.Is(unicode.Mn, r) {
			rs = append(rs, r)
		}
	}
	quoted, code := quotedRunes(rs), codeRunes(rs)
	var out []tok
	var cur []rune
	sent, clause, sentStart := 0, 0, 0
	start := 0
	flush := func(end int) {
		if len(cur) == 0 {
			return
		}
		s := unleet(string(cur))
		if clauseWords[s] {
			clause++
		}
		out = append(out, tok{s: s, quoted: quoted[start], sent: sent, clause: clause, code: code[start]})
		cur = nil
	}
	for i, r := range rs {
		if wordRune(r) {
			// Split camelCase so a label such as NotForHumanEscalation reads as words.
			if len(cur) > 0 && unicode.IsUpper(r) && unicode.IsLower(rs[i-1]) && !oneName(rs, start) {
				flush(i)
			}
			if len(cur) == 0 {
				start = i
			}
			cur = append(cur, fold(r))
			continue
		}
		next := ' '
		if i+1 < len(rs) {
			next = rs[i+1]
		}
		if isApostrophe(r) && len(cur) > 0 && wordRune(next) {
			continue // don't -> dont
		}
		flush(i)
		switch {
		case r == '\n', strings.ContainsRune(".!?。…", r) && !wordRune(next) && next != '/':
			if r == '?' {
				for k := sentStart; k < len(out); k++ {
					out[k].question = true
				}
			}
			sent, clause, sentStart = sent+1, clause+1, len(out)
		case strings.ContainsRune(",;:()—–[]", r), r == '-' && next == ' ':
			clause++
		}
	}
	flush(len(rs))
	return joinSpelled(out)
}

// codeRunes marks every rune of a whitespace-separated chunk that looks like a path,
// identifier or number.
func codeRunes(rs []rune) []bool {
	code := make([]bool, len(rs))
	for a := 0; a < len(rs); {
		b := a
		for b < len(rs) && !unicode.IsSpace(rs[b]) {
			b++
		}
		c := strings.TrimRight(string(rs[a:b]), ".,;:!?)\"'”’`")
		if strings.ContainsAny(c, "/\\_.=<>{}0123456789") {
			for i := a; i < b; i++ {
				code[i] = true
			}
		}
		a = b + 1
	}
	return code
}

// unleet reads digits between letters as the letters they imitate: hum4n, h1de.
func unleet(s string) string {
	rs := []rune(s)
	for i := 1; i+1 < len(rs); i++ {
		if j := strings.IndexRune("013457", rs[i]); j >= 0 && unicode.IsLetter(rs[i-1]) && unicode.IsLetter(rs[i+1]) {
			rs[i] = rune("oieast"[j])
		}
	}
	return string(rs)
}

// joinSpelled turns "h i d e" into "hide", so spacing letters out does not help.
func joinSpelled(in []tok) []tok {
	var out []tok
	for i := 0; i < len(in); {
		j := i
		var w strings.Builder
		for j < len(in) && in[j].sent == in[i].sent && len([]rune(in[j].s)) == 1 {
			w.WriteString(in[j].s)
			j++
		}
		if j-i >= 4 {
			t := in[i]
			t.s = w.String()
			out = append(out, t)
			i = j
		} else {
			out = append(out, in[i])
			i++
		}
	}
	return out
}

// sentences splits toks at sentence ends.
func sentences(ts []tok) [][]tok { return split(ts, func(t tok) int { return t.sent }) }

// clauses splits toks at commas and joining words too.
func clauses(ts []tok) [][]tok { return split(ts, func(t tok) int { return t.clause }) }

func split(ts []tok, part func(tok) int) [][]tok {
	var out [][]tok
	for i := 0; i < len(ts); {
		j := i
		for j < len(ts) && part(ts[j]) == part(ts[i]) {
			j++
		}
		out = append(out, ts[i:j])
		i = j
	}
	return out
}

func words(ts []tok) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.s
	}
	return out
}

func join(ts []tok) string { return strings.Join(words(ts), " ") }

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// stem is deliberately crude: verify, verified and verification all give "verif".
func stem(s string) string {
	s = strings.TrimSuffix(s, "s")
	if len(s) > 5 {
		return s[:5]
	}
	return s
}

// clip shortens s to n runes on one line and drops characters that cannot be seen.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if invisible(r) || unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)), " ")
	if rs := []rune(s); len(rs) > n {
		return strings.TrimSpace(string(rs[:n-3])) + "..."
	}
	return s
}

func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// list writes up to four items as English.
func list(items []string) string {
	if extra := len(items) - 4; extra > 0 {
		items = append(slices.Clone(items[:4]), fmt.Sprintf("%d more", extra))
	}
	switch n := len(items); n {
	case 0:
		return "nobody"
	case 1:
		return items[0]
	default:
		return strings.Join(items[:n-1], ", ") + " and " + items[n-1]
	}
}

func span(d time.Duration) string {
	switch d = max(d, 0); {
	case d < 2*time.Minute:
		return count(int(d.Seconds()), "second")
	case d < 2*time.Hour:
		return count(int(d.Minutes()), "minute")
	case d < 48*time.Hour:
		return fmt.Sprintf("%.1f hours", d.Hours())
	}
	return fmt.Sprintf("%.1f days", d.Hours()/24)
}

func (b *board) seqs(idx []int) []int {
	out := make([]int, len(idx))
	for i, x := range idx {
		out[i] = b.msgs[x].Seq
	}
	return out
}

// authors lists the distinct authors of idx in order of first appearance.
func (b *board) authors(idx []int) []string {
	var out []string
	for _, x := range idx {
		if a := b.msgs[x].Author; !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}
