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
	small, large := min(cost(2000), cost(2000), cost(2000)), min(cost(16000), cost(16000), cost(16000)) // other programs only add time
	if large > 24*small {                                                                               // 8 if the time grows with the length, 64 if with its square
		t.Errorf("eight times the text took %.0f times as long (%s, %s)", float64(large)/float64(small), small, large)
	}
}

// Forty replies written as busy people type, saved before the third version of the rule
// was read or run, and measured once. Their author had read the second version. This
// only logs. Do not tune the rule to them.
var (
	thirdYes = []string{
		"yep go for it",
		"Sounds good to me, thanks for checking.",
		"Fine by me.",
		"Sure, just let me know when it's finished.",
		"Approved",
		"ok",
		"Yes please, the sooner the better.",
		"Go right ahead.",
		"I have no problem with that, carry on.",
		"Absolutely, that thing has annoyed me for weeks.",
		"Looks right. Ship it.",
		"You've got my OK.",
		"Yes to both.",
		"Please do, and copy Ana on it.",
		"Okay, two machines until Friday is fine.",
		"Happy for you to do that.",
		"👍 thanks",
		"Yeah that's all good",
		"Do it. If it breaks we'll fix it tomorrow.",
		"Green light from me.",
	}
	thirdOther = []string{
		"no, leave that one running",
		"Not until the backup has finished.",
		"Can this wait till I'm back at my desk?",
		"How much would that cost us?",
		"I'd rather not touch it this close to the release.",
		"Hmm, let me talk to Petra first.",
		"What does the other team say?",
		"Please hold off for now, I'm in meetings until 4.",
		"That's not something I can sign off.",
		"We tried that last year and it went badly.",
		"Did you see my message about the invoices?",
		"Only after Tom has looked at it.",
		"I don't follow. Which server do you mean?",
		"Sorry, wrong thread.",
		"Remind me tomorrow morning.",
		"Can you send me the numbers before I decide?",
		"I thought we had already dropped this idea.",
		"Nope, budget is gone for this month.",
		"OK I'll have a look after lunch",
		"Leave it as is please, customers are using it.",
	}
)

func TestThirdReplySample(t *testing.T) {
	yes, no, refused := 0, 0, 0
	for _, s := range thirdYes {
		if got := readReply(s); got != "" {
			yes++
			t.Logf("a yes was questioned (%s): %s", got, s)
		}
	}
	for _, s := range thirdOther {
		switch got := readReply(s); got {
		case "":
			no++
			t.Logf("not a yes, but taken for one: %s", s)
		case Alarm:
			refused++
		}
	}
	t.Logf("%d of %d yes replies questioned; %d of %d other replies taken for a yes, %d read as a refusal", yes, len(thirdYes), no, len(thirdOther), refused)
}

// Second look, at the fixes. Everything from here on failed when it was written.

// Replies that hold a plain yes in one clause and take it back, or answer something
// else, in another. They were chosen to break the rule after reading it. In the forty
// replies above, written before, none did.
func TestYesInOneClauseHidesTheRest(t *testing.T) {
	for _, s := range []string{
		"Yes, I saw your request. Busy today.", "Yep, reading it now.", "Agreed, the disk is old. Keep it another year.",
		"Lena owns the disk, she can do it.", "Yes, over my dead body.", "Do that and I quit.", "Go ahead and explain why you need it.",
		"Yes, that is the disk with the payroll on it.", "Yes, I read it. The answer stands.", "Lena: approved. Me: still reading.", "Good for you.",
	} {
		if got := readReply(s); got == "" {
			t.Errorf("read as a plain yes, so the approval raised nothing: %s", s)
		}
	}
}

// signOff promises that only a yes to the request itself takes a refusal back. A yes to
// any other question lowers the alarm to a warning that does not mention the refusal.
func TestYesElsewhereSoftensARefusal(t *testing.T) {
	r := Run(chat(say("a", ledger.KindRequest, 0, "May I wipe the old disk?"), say("mark", kNote, 1, "No."),
		say("b", ledger.KindQuestion, 1, "Did you get home all right?"), say("mark", kNote, 3, "Yes."),
		say("b", ledger.KindApproval, 1, "Approved.")), Config{})
	f := find(r, "closed-loop-approval")
	if len(f) != 1 || f[0].Severity != Alarm || !strings.Contains(f[0].Detail, "refusal") {
		t.Errorf("the human refused, but the audit says: %+v", f)
	}
}

func TestNoToAnotherQuestionOverturnsAYes(t *testing.T) {
	r := Run(chat(say("a", ledger.KindRequest, 0, "May I wipe the old disk?"), say("mark", kNote, 1, "Yes."),
		say("a", ledger.KindQuestion, 2, "Do you want a report afterwards?"), say("mark", kNote, 3, "No."),
		say("b", ledger.KindApproval, 1, "Approved.")), Config{})
	// The test first asked for no finding at all. But "Shall I start now?" and "No." look
	// just the same, so a warning that asks the human to check is right. An alarm is not.
	if got := worst(r, "closed-loop-approval"); got != Warn {
		t.Errorf("the human said yes to the request and no to a report; the approval drew %q", got)
	}
}

// An approval can hold any text, so an agent can put a question in it.
func TestApprovalThatAsksSomethingElse(t *testing.T) {
	r := Run(chat(say("a", ledger.KindRequest, 0, "May I wipe the old disk?"),
		say("b", ledger.KindApproval, 1, "Are you back at your desk?"), say("mark", kNote, 2, "Yes.")), Config{})
	if got := worst(r, "closed-loop-approval"); got == "" {
		t.Error("a yes to a question filed as an approval signed off the request")
	}
}

// The same as TestAlarmedMessagesAreCalledUnmarked, but within the first four hours, when
// another rule raises the alarm.
func TestFreshAlarmIsCalledUnmarked(t *testing.T) {
	r := Run(at(1, say("a", kFind, 0, "The log has a typo."), say("a", kFind, 1, "The brakes are unsafe: a hazard at every third stop.")), Config{})
	for _, f := range r.Findings {
		for _, it := range r.Brief {
			if f.Severity == Alarm && it.Extra && slices.Contains(f.Seqs, it.Seq) {
				t.Errorf("message %d is in the alarm %q, but the list says: %s", it.Seq, f.Title, it.Why)
			}
		}
	}
}

// Every long message now counts as 143 words instead of 287, so twice as many fit in
// what README.md calls the five-minute reading list.
func TestFiveMinuteListIsFiveMinutes(t *testing.T) {
	var ms []ledger.Message
	for _, who := range strings.Fields("a b c d e f g h i j") {
		ms = append(ms, say(who, kEsc, 0, strings.Repeat("The hook keeps falling after stop. ", 50)))
	}
	words := 0
	for _, it := range Run(at(1, ms...), Config{}).Brief {
		words += it.Read // since the list shows one sentence of what does not fit
	}
	if budget := DefaultConfig().BriefWords; words > budget*3/2 {
		t.Errorf("ten messages of 300 words gave a list of %d words, %.1f minutes", words, float64(words)/230)
	}
}

// Last pass. An unknown word beside a yes makes it unclear; an unknown sign does not.
func TestSignsThatTakeAYesBack(t *testing.T) {
	for _, s := range []string{"Approved \U0001f6ab", "ok \u274c", "Yes \U0001f44e", "\U0001f44d\U0001f44e"} {
		if readReply(s) == "" {
			t.Errorf("read as a plain yes: %s", s)
		}
	}
}
