package audit

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// Fourth red-team round, on the list that skims. Every test here failed when it was
// written; each shows one problem.

// Before this change, the receipt that brief prints also ended the alarm. Now a human
// who confirms these two messages one by one is told for ever that nobody has.
func TestReceiptStillEndsTheAlarm(t *testing.T) {
	r := Run(at(30, say("a", kFind, 0, "The brakes are unsafe."), say("a", kEsc, 0, "The door is open."),
		note("mark", Receipt([]int{1, 2}, nil))), Config{})
	for _, f := range r.Findings {
		if f.Rule == "never-reached-human" || f.Rule == "unanswered-escalation" {
			t.Errorf("both messages are confirmed as read, but: %s %s %v: %s", f.Severity, f.Rule, f.Seqs, f.Detail)
		}
	}
}

// "A sentence of everything takes about N minutes (glasshouse brief -minutes N)". With
// more time, more messages are opened in full, and that is not counted.
func TestPromisedMinutesShowEverything(t *testing.T) {
	rnd := rand.New(rand.NewSource(4))
	broken, boards := 0, 0
	for range 10 {
		var ms []ledger.Message
		for range 60 + rnd.Intn(120) {
			text := ""
			for range 1 + rnd.Intn(8) {
				text += strings.Repeat("shelf ", 3+rnd.Intn(28)) + "moved. "
			}
			kind := []string{kNote, kFind, kDec}[rnd.Intn(3)]
			ms = append(ms, say(fmt.Sprint("a", rnd.Intn(12)), kind, 0, strings.TrimSpace(text)))
		}
		msgs := at(1, ms...)
		r := Run(msgs, Config{})
		if r.BriefLeftOut == 0 {
			continue
		}
		boards++
		n := int(math.Ceil(r.SkimMinutes))
		if again := Run(msgs, Config{BriefWords: n * DefaultConfig().WordsPerMinute}); again.BriefLeftOut > 0 {
			if broken++; broken == 1 {
				t.Errorf("%d minutes were promised to be enough, but %d messages are still left out", n, again.BriefLeftOut)
			}
		}
	}
	t.Logf("the promise broke on %d of %d boards", broken, boards)
}

// A run without spaces is charged as one word, so everything "fits" and is shown whole.
func TestTextWithoutSpacesKeepsToTheTime(t *testing.T) {
	for name, text := range map[string]string{
		"compact JSON": strings.Repeat(`{"id":1,"ok":true},`, 800),
		"Chinese":      strings.Repeat("第三号阀门昨晚又漏水了，我们把它关上了。", 60),
	} {
		var ms []ledger.Message
		for i := range 60 {
			ms = append(ms, note(fmt.Sprint("a", i%9), text))
		}
		words := 0
		for _, it := range Run(at(1, ms...), Config{}).Brief {
			words += it.Read
		}
		if budget := DefaultConfig().BriefWords; words > budget*5/4 {
			t.Errorf("%s: a list for 5 minutes takes %.0f", name, float64(words)/230)
		}
	}
}

// Sentences are cut after any full stop, and the list gives no sign of what stood before.
func TestExcerptDoesNotChangeANumber(t *testing.T) {
	got, _, _ := skim("We shipped the new version to all the shops today. No. 4 failed the test because of dust.")
	if strings.HasPrefix(got, "4 failed") {
		t.Errorf("one failure, number 4, became four: %q", got)
	}
}
