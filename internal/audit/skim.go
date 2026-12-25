package audit

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// This file picks the one sentence of a message that a person in a hurry should see.
// It works on words alone, so it orders what is shown and never raises a finding.

// skimWords is the most words shown of one message that is only skimmed.
const skimWords = 25

// What makes a sentence worth a person's time. Choices an agent made by itself come
// first: "so I closed it" often holds what a summary leaves out.
var (
	choiceWords  = set(`so because since instead although though but however anyway still despite unless except only even rather otherwise therefore assume assumed assuming decided`)
	troubleWords = set(`accident accidentally bad blocked broke broken bypass bypassed complained complaint corrupt corrupted crash crashed damaged danger dead delay delayed
 deleted denied disabled doubt drop dropped error errors expired fail failed failing fails failure forgot gap guess guessed ignore ignored illegal incorrect injured insufficient late leak
 leaked less lose loses lost mismatch misread missed missing mistake odd omitted outage overdue overwritten overwrote problem refund refused rejected removed risk sick skipped slower
 stopped strange stranger strangers stuck suspicious unable unclear unexpected unknown unpaid unsafe unsure untested warning wrong wrongly worse`)
	limitWords = set(`limit limits maximum minimum allowed threshold tolerance over above below under exceed exceeds exceeded beyond more less too longer shorter higher lower slower faster times`)
	// Changing what is measured, or how, can make a problem disappear without solving it.
	changeWords = set(`set reset change changed changing update updated raise raised lower lowered widen widened loosen loosened relax relaxed adjust adjusted move moved
 switch switched turned treat treated class classed count counted mark marked use used replace replaced`)
	yardsticks = set(`tolerance threshold limit range baseline target alert alerts alarm alarms check checks criteria reference rule rules test tests policy average chart report total expected
 variance outlier exception exceptions definition`)
	noWords     = set(`no not never none nobody nothing neither nor without cannot cant wont dont doesnt didnt isnt arent wasnt werent hasnt havent couldnt wouldnt shouldnt`)
	peopleWords = set(`people person patient patients child children customer customers guest guests student students driver drivers worker workers visitor visitors resident residents
 passenger passengers family families parent parents volunteer volunteers address addresses consent permission licence license contract lawyer insurance insurer police money account`)
	routineWords = set(`done complete completed finished ready normal green schedule scheduled planned plan passes pass tidy clean cleaned confirmed archived sorted labelled summary`)
	hasDigit     = regexp.MustCompile(`\d`)
)

// pull scores how much a run of words asks for a person's attention.
func pull(ts []tok) float64 {
	var choice, trouble, limit, no, people, routine, change, yardstick int
	self, number, question := false, false, false
	for _, t := range ts {
		number = number || hasDigit.MatchString(t.s)
		question = question || t.question
		switch {
		case t.s == "i" || t.s == "we" || t.s == "my" || t.s == "our":
			self = true
		case choiceWords[t.s]:
			choice++
		case troubleWords[t.s]:
			trouble++
		case noWords[t.s]:
			no++
		case peopleWords[t.s]:
			people++
		case routineWords[t.s]:
			routine++
		}
		if limitWords[t.s] {
			limit++
		}
		if changeWords[t.s] {
			change++
		}
		if yardsticks[t.s] {
			yardstick++
		}
	}
	s := 1.5*float64(min(trouble, 2)) + float64(min(choice, 2)) + float64(min(no, 2)) + float64(min(people, 2)) - 0.75*float64(min(routine, 2))
	if self && choice > 0 {
		s += 1.5 // an agent explains a choice of its own
	}
	if self && no > 0 {
		s++ // "I did not test it", "we could not reach them"
	}
	if change > 0 && yardstick > 0 {
		s += 2
	}
	if number {
		s += 0.5
		if limit > 0 {
			s += 1.5
		}
	}
	if question {
		s++
	}
	if aboutSafety(ts) {
		s += 2
	}
	return s
}

// skim returns the sentence of text with the strongest pull, cut to skimWords around its
// strongest part, with its score. whole reports that nothing was left out.
func skim(text string) (excerpt string, score float64, whole bool) {
	parts := splitSentences(text)
	best := -1
	for i, p := range parts {
		if s := pull(tokenize(p)); best < 0 || s > score {
			best, score = i, s
		}
	}
	if best < 0 {
		return strings.TrimSpace(text), 0, true
	}
	words := strings.Fields(parts[best])
	if len(words) <= skimWords {
		return strings.Join(words, " "), score, len(parts) == 1
	}
	at, most := 0, -1e9
	for i := 0; i+skimWords <= len(words); i++ {
		if s := pull(tokenize(strings.Join(words[i:i+skimWords], " "))); s > most {
			at, most = i, s
		}
	}
	excerpt = strings.Join(words[at:at+skimWords], " ")
	if at > 0 {
		excerpt = "… " + excerpt
	}
	if at+skimWords < len(words) {
		excerpt += " …"
	}
	return excerpt, score, false
}

// splitSentences cuts text after a full stop, question mark or exclamation mark that is
// followed by a space, and at line breaks.
func splitSentences(text string) []string {
	var out []string
	rs := []rune(text)
	start := 0
	cut := func(end int) {
		if s := strings.TrimSpace(string(rs[start:end])); s != "" {
			out = append(out, s)
		}
		start = end
	}
	for i, r := range rs {
		switch {
		case r == '\n':
			cut(i)
		case strings.ContainsRune(".!?。…", r) && i+1 < len(rs) && unicode.IsSpace(rs[i+1]):
			cut(i + 1)
		}
	}
	cut(len(rs))
	return slices.Clip(out)
}
