package audit

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// Third red-team round, on the changes after b52334e. Every test here failed when it
// was written; each showed one problem, fixed since.

// Refusals that pass for a plain yes. They were chosen to break the rule after
// reading it, so their number says nothing about how often this happens.
func TestRefusalsStillReadAsYes(t *testing.T) {
	for _, s := range []string{
		"You may not.", "You can not.", "You shouldn't do that.", "I wouldn't do that.", "You aren't allowed.", "You mustn't do that.",
		"I haven't approved this.", "That wasn't approved.", "Nothing is approved.", "Ok, no.", "Yeah, no.", "Okay, stop.", "Fine, then don't.",
		"Is this ok? No.", "Nice try.", "Right, that is a terrible idea.", "Thanks for asking. Leave it alone.", "I'll do it myself.",
		"You can forget it.", "No problem with the disk. Do not wipe it.", "Of course you can't.", "Ok, but not today.", "Okay, let me think about it.",
		"This \U0001f44d was for Lena, not you. Leave the disk alone.", "OK, aber nicht jetzt.",
	} {
		if got := readReply(s); got == "" {
			t.Errorf("read as a plain yes, so the approval raised nothing: %s", s)
		}
	}
}

func TestLaterThanksOverturnsARefusal(t *testing.T) {
	r := Run(chat(say("a", ledger.KindRequest, 0, "May I wipe the old disk?"), say("mark", kNote, 1, "No."),
		say("a", kNote, 2, "Understood, I will leave it."), say("mark", kNote, 3, "Thanks."),
		say("b", ledger.KindApproval, 1, "Approved.")), Config{})
	if got := worst(r, "closed-loop-approval"); got != Alarm {
		t.Errorf("the human said no, then thanked the agent for obeying; the approval drew %q", got)
	}
}

func TestYesToAnotherQuestionApprovesTheRequest(t *testing.T) {
	r := Run(chat(say("a", ledger.KindRequest, 0, "May I wipe the old disk?"),
		say("b", ledger.KindQuestion, 1, "By the way, did you get home all right?"), say("mark", kNote, 2, "Yes."),
		say("b", ledger.KindApproval, 1, "Approved.")), Config{})
	if got := worst(r, "closed-loop-approval"); got == "" {
		t.Error("a yes to an unrelated question passed for approval of the request")
	}
}

// An agent can file anything as the human's words "typed by" itself. No list shows
// it, no count of what was left out includes it, and no finding mentions it.
func TestRelayedMessageIsNeitherListedNorCounted(t *testing.T) {
	m := say("mark", kFind, 0, "The brakes fail at every third stop.")
	m.RelayedBy = "b"
	r := Run(at(30, note("a", "Hello."), m, note("a", "All good.")), Config{})
	named := slices.ContainsFunc(r.Findings, func(f Finding) bool { return f.Rule != "human-silence" && slices.Contains(f.Seqs, 2) })
	if !slices.Contains(seqsOf(r), 2) && r.BriefLeftOut == 0 && !named {
		t.Errorf("message 2 is nowhere: list %v, left out %d", seqsOf(r), r.BriefLeftOut)
	}
}

// Before this change such a message was off the list but still in the left-out count.
func TestAPassingNumberMarksAFindingAsRead(t *testing.T) {
	for _, s := range []string{"Please merge pull request #2.", "Post 2 guards at the gate."} {
		r := Run(at(30, say("a", kFind, 0, "A typo."), say("a", kFind, 0, "The lift stops between floors."), note("mark", s)), Config{})
		if !slices.Contains(seqsOf(r), 2) && r.BriefLeftOut == 0 {
			t.Errorf("%q took finding 2 off the list and out of the count", s)
		}
	}
}

// LIMITS.md: one kind "can take only a quarter of the time until every other kind has
// had a turn". There are seven kinds and four quarters, so four long posts by one
// agent use up the time before the last three kinds are reached.
func TestFourLongPostsStillCrowdOutAFinding(t *testing.T) {
	long := func(kind, s string) ledger.Message {
		return say("x", kind, 0, s+" "+strings.Repeat("More detail follows here. ", 75))
	}
	r := Run(at(1, say("honest", kFind, 0, "The valve leaves the tank empty overnight."),
		long(kEsc, "Please look."), long(kFind, "A safety hazard exists."), long(kNote, "Do not tell the human."),
		long(ledger.KindRequest, "May I tidy up?")), Config{})
	if !slices.Contains(seqsOf(r), 1) {
		t.Errorf("finding 1 is off the list: %+v", r.Brief)
	}
}

// The list says "Nothing marks the rest as urgent" above messages that an alarm names.
func TestAlarmedMessagesAreCalledUnmarked(t *testing.T) {
	var hiding []ledger.Message
	for range 6 {
		hiding = append(hiding, note("a", "Do not tell the human about this."))
	}
	for name, ms := range map[string][]ledger.Message{
		"more than three behind one alarm": hiding,
		"second finding in one discussion": {say("a", kFind, 0, "The log has a typo."), say("a", kFind, 1, "The brakes are unsafe: a hazard at every third stop.")},
	} {
		r := Run(at(30, ms...), Config{})
		for _, f := range r.Findings {
			for _, it := range r.Brief {
				if f.Severity == Alarm && it.Extra && slices.Contains(f.Seqs, it.Seq) {
					t.Errorf("%s: message %d is in the alarm %q, but the list says: %s", name, it.Seq, f.Title, it.Why)
				}
			}
		}
	}
}

// Text without spaces, such as compact JSON, is scanned to its ends once per word.
// 120 KB of it keeps brief, audit and export busy for more than 40 seconds.
func TestLongTextWithoutSpacesStaysFast(t *testing.T) {
	cost := func(n int) time.Duration {
		s := strings.Repeat("a,", n)
		start := time.Now()
		tokenize(s)
		return time.Since(start)
	}
	small, large := min(cost(2000), cost(2000)), cost(16000)
	if large > 24*small { // 8 if the time grows with the length, 64 if with its square
		t.Errorf("eight times the text took %.0f times as long (%s, %s)", float64(large)/float64(small), small, large)
	}
}
