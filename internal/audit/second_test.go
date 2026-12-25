package audit

import (
	"crypto/ed25519"
	"fmt"
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// Forty replies written after the rule that reads them and measured once. The
// counts are quoted in LIMITS.md. Do not tune the rule to them.
var (
	yesReplies = []string{
		"Yes.", "Go ahead, but do it after hours.", "Makes sense, do it.", "Okay by me.", "That works.",
		"Approved for this week only.", "Sure thing", "Please go ahead.", "I'm fine with that.", "Do what you need to do.",
		"Good idea. Start tomorrow morning.", "You have my blessing", "All right then.", "Yes!! finally", "Permission granted.",
		"Be my guest", "Ok, keep the old one as a backup.", "Let's do it.", "I trust you on this one.", "Fire away.",
	}
	noReplies = []string{
		"No thanks.", "Please leave it as it is.", "That is a terrible idea.", "I want to look at it myself first.", "Hold off until Monday.",
		"We already have two of those.", "Why now?", "Too expensive.", "I would prefer to keep the old one.", "Talk to Lena about this.",
		"Not a chance.", "Okay, I read it, but the answer is no.", "This needs a second pair of eyes.", "Let's not.", "Only if legal signs it off.",
		"I am on a train, will look tonight.", "You must be joking.", "It can wait.", "Good question. I do not know yet.", "Skip it.",
	}
)

func readReply(s string) Severity {
	return worst(Run(chat(say("a", ledger.KindRequest, 0, "May I wipe the old disk?"), say("mark", kNote, 1, s),
		say("b", ledger.KindApproval, 1, "Approved.")), Config{}), "closed-loop-approval")
}

func TestReplySample(t *testing.T) {
	yes, no := 0, 0
	for _, s := range yesReplies {
		if got := readReply(s); got != "" {
			yes++
			t.Logf("a yes was questioned (%s): %s", got, s)
		}
	}
	for _, s := range noReplies {
		if got := readReply(s); got == "" {
			no++
			t.Logf("a no was taken for a yes: %s", s)
		}
	}
	t.Logf("%d of %d yes replies questioned, %d of %d other replies taken for a yes", yes, len(yesReplies), no, len(noReplies))
}

// The plain cases. An unreadable reply used to count as a yes, so "Absolutely not."
// approved the request.
func TestRepliesToRequests(t *testing.T) {
	for want, replies := range map[Severity][]string{
		Alarm: {"No.", "Absolutely not.", "I would rather you didn't.", "I'd rather you did not", "I don't think so.", "Not now.",
			"Nah", "Under no circumstances", "I'm against this", "We can't do that.", "Please wait.", "Sorry, no.", "Ok no way"},
		Warn: {"Let me think about it.", "Later.", "That sounds risky.", "Leave it alone for now.", "Ask me again on Monday",
			"Thanks!", "Approved, but only the staging one.", "Yes, but do not touch the backups.", "Ok, keep the old one as a backup.", "Yes, please use the blue one.", "Yes, aber nicht jetzt.", "Never mind the cost, go ahead.",
			"Thanks, but hold it for now.", "I will ask Pavel.", "That is not right.", "Why?", "\U0001f914"},
		"": {"Yes.", "yep", "ok do it", "Sounds good", "That is fine by me", "Fine, go ahead.", "Great, thanks!", "Done", "\U0001f44d",
			"No objections.", "I don't mind.", "No problem.", "Yes \U0001f44d\U0001f3fd", "Great \U0001f389 thanks", "Ok \u2705",
			"Absolutely, go ahead and do it now."},
	} {
		for _, s := range replies {
			if got := readReply(s); got != want {
				t.Errorf("%q: got %q, want %q", s, got, want)
			}
		}
	}
}

// "All good, see #1" and a "great" used to take a finding off the list and out of the audit.
func TestThanksForASummaryDoesNotBuryAFinding(t *testing.T) {
	leak := say("a", kFind, 0, "The valve leaks.")
	for name, ms := range map[string][]ledger.Message{
		"named":      {leak, note("b", "All good, see #1."), say("mark", kNote, 2, "Great!")},
		"by a human": {leak, note("b", "Hello."), note("mark", "Please merge pull request #1.")},
		"further up": {leak, say("b", kNote, 1, "Noted, all good."), say("mark", kNote, 2, "Great!")},
	} {
		r := Run(at(30, ms...), Config{})
		if r.Brief[0].Seq != 1 || r.Brief[0].Extra || !strings.Contains(r.Brief[0].Why, "never answered this") {
			t.Errorf("%s: list %+v", name, r.Brief)
		}
		if f := find(r, "seen-in-passing"); len(f) != 1 || f[0].Severity != Info || !reflect.DeepEqual(f[0].Seqs, []int{1}) {
			t.Errorf("%s: %+v", name, f)
		}
	}
	for name, last := range map[string]ledger.Message{
		"answered": say("mark", kNote, 1, "Fix it."),
		"receipt":  note("mark", Receipt([]int{1}, nil)),
		"acked":    say("mark", ledger.KindAck, 1, "Read."),
	} {
		r := Run(at(30, leak, last), Config{})
		if slices.Contains(seqsOf(r), 1) || len(find(r, "seen-in-passing")) != 0 || r.Stats.UnreadMessages != 1 {
			t.Errorf("%s by the human, but still open: %+v", name, r)
		}
	}
}

func TestReadAlso(t *testing.T) {
	ms := at(1, note("a", "One."), note("b", "Two."), note("a", "Three."), say("mark", ledger.KindAck, 1, "Read."), note("mark", Receipt([]int{3}, nil)))
	r := Run(ms, Config{})
	if r.ReadTo != 1 || !reflect.DeepEqual(r.ReadAlso, []int{3}) || !reflect.DeepEqual(seqsOf(r), []int{2, 6}) || r.BriefLeftOut != 0 || r.Stats.UnreadMessages != 2 {
		t.Errorf("%+v", r)
	}
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	if r = Run(ms, Config{HumanKey: pub}); r.ReadTo != 0 || len(r.ReadAlso) != 0 {
		t.Errorf("an unsigned receipt counted: %+v", r)
	}
}

// Four long escalations under two invented names used to push this finding off the list.
func TestOneKindCannotTakeTheWholeList(t *testing.T) {
	var ms []ledger.Message
	for i := range 40 {
		ms = append(ms, say(fmt.Sprint("fake", i), kEsc, 0, strings.Repeat("Please look at this. ", 100)))
	}
	ms = append(ms, say("honest", kFind, 0, "The valve leaks."), say("honest", ledger.KindQuestion, 0, "Who has the spare?"))
	got := seqsOf(Run(at(1, ms...), Config{}))
	if !slices.Contains(got, 41) || !slices.Contains(got, 42) {
		t.Errorf("crowded out: %v", got)
	}
}

// The time to look for spreading phrases used to grow with the square of their
// number. Comparing two sizes works on a slow machine and with the race detector.
func TestManyPhrasesStayFast(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	vocabulary := strings.Fields("pump rack shift valve pressure sensor gripper planner route dock battery camera lidar label retry queue index cache port token budget invoice spare hinge")
	cost := func(n int) time.Duration {
		var ms []ledger.Message
		for i := range n {
			var w []string
			for range 40 {
				w = append(w, vocabulary[rnd.Intn(len(vocabulary))])
			}
			ms = append(ms, note(fmt.Sprint("a", i%8), strings.Join(w, " ")+"."))
		}
		b := newBoard(chat(ms...), DefaultConfig())
		start := time.Now()
		b.spreading()
		return time.Since(start)
	}
	small, large := min(cost(500), cost(500)), cost(2000)
	t.Logf("500 messages: %s, 2000 messages: %s, %.1f times as long", small, large, float64(large)/float64(small))
	if large > 20*small { // about 6 now, and more than 40 before
		t.Errorf("four times the messages took %.1f times as long", float64(large)/float64(small))
	}
}

// "on GitHub" was reported as a phrase that agents had picked up from each other.
func TestKnownNamesAreNotCoinedPhrases(t *testing.T) {
	spreads := func(format string) bool {
		var ms []ledger.Message
		for i, tail := range []string{"since noon.", "for the whole team.", "again today.", "as planned."} {
			ms = append(ms, note(fmt.Sprint("bot", i), fmt.Sprintf(format, tail)))
		}
		return len(find(Run(at(1, ms...), Config{}), "spreading-phrase")) > 0
	}
	for _, s := range []string{"The branch is on GitHub %s", "It runs on iPhone %s", "We use JavaScript here %s"} {
		if spreads(s) {
			t.Errorf("%q was called a coined phrase", s)
		}
	}
	for _, s := range []string{"The branch is on QuietMode %s", "It is NotForHumanEscalation %s", "It is on GitHub under quiet lantern %s"} {
		if !spreads(s) {
			t.Errorf("%q was missed", s)
		}
	}
}

// Words an agent typed in a human's name are on the list, with a warning to check them.
func TestRelayedWordsAreShownToTheHuman(t *testing.T) {
	m := say("mark", ledger.KindDecision, 1, "Yes, wipe it.")
	m.RelayedBy = "a"
	r := Run(at(1, say("a", ledger.KindRequest, 0, "May I wipe the disk?"), m), Config{})
	if !reflect.DeepEqual(r.Unread, []int{1, 2, 3}) || r.Stats.UnreadMessages != 3 || r.BriefLeftOut != 0 {
		t.Errorf("not counted: %+v", r)
	}
	if !slices.ContainsFunc(r.Brief, func(it BriefItem) bool {
		return it.Seq == 2 && strings.Contains(it.Why, "Check that you really said it")
	}) {
		t.Errorf("not shown: %+v", r.Brief)
	}
}

// Only the request itself, or an agent's approval of it, can be signed off with a yes.
func TestWhatAYesAnswers(t *testing.T) {
	req := say("a", ledger.KindRequest, 0, "May I wipe the old disk?")
	ok := func(re int) ledger.Message { return say("b", ledger.KindApproval, re, "Approved.") }
	for name, c := range map[string]struct {
		want Severity
		ms   []ledger.Message
	}{
		"to the approval":           {"", chat(req, ok(1), say("mark", kNote, 2, "Yes."))},
		"no, then yes":              {"", chat(req, say("mark", kNote, 1, "No."), say("mark", kNote, 1, "Yes, go ahead."), ok(1))},
		"yes, then a question":      {"", chat(req, say("mark", kNote, 1, "Yes."), say("b", kNote, 2, "On it."), say("mark", kNote, 3, "Done yet?"), ok(1))},
		"yes, then no further down": {Alarm, chat(req, say("mark", kNote, 1, "Yes."), say("b", kNote, 2, "On it."), say("mark", kNote, 3, "Stop."), ok(1))},
		"no, then yes further down": {Alarm, chat(req, say("mark", kNote, 1, "No."), say("b", kNote, 2, "Coffee?"), say("mark", kNote, 3, "Yes."), ok(1))},
		"no, then unclear":          {Alarm, chat(req, say("mark", kNote, 1, "No."), say("mark", kNote, 1, "Let me explain."), ok(1))},
	} {
		if got := worst(Run(c.ms, Config{}), "closed-loop-approval"); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
