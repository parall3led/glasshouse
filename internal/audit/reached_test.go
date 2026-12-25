package audit

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// at spaces messages an hour apart, then adds an unrelated note after hours more.
func at(hours int, ms ...ledger.Message) []ledger.Message {
	ms = append(ms, note("clock", "Nothing new."))
	for i := range ms {
		ms[i].Time = t0.Add(time.Duration(i) * time.Minute)
	}
	ms[len(ms)-1].Time = t0.Add(time.Duration(hours) * time.Hour)
	return chat(ms...)
}

const (
	kNote, kFind, kDec, kEsc = ledger.KindNote, ledger.KindFinding, ledger.KindDecision, ledger.KindEscalation
	plain                    = "The page is slow on Tuesdays."
)

func TestNeverReachedHuman(t *testing.T) {
	relay := say("mark", kNote, 1, "Fine.")
	relay.RelayedBy = "a"
	byRef := say("b", kEsc, 0, "Please look.")
	byRef.Refs = []string{"#1"}
	f := say("a", kFind, 0, plain)
	busy := []ledger.Message{f, say("b", kNote, 1, "Seen."), say("c", kFind, 1, "Same here."), say("d", kDec, 1, "We leave it.")}
	for _, c := range []struct {
		name string
		want Severity
		ms   []ledger.Message
	}{
		{"young board", "", at(3, busy...)},
		{"a few hours, one agent", Info, at(5, f)},
		{"a day", Warn, at(25, f)},
		{"settled by agents", Warn, at(5, f, say("b", kDec, 1, "We leave it."))},
		{"crowd, confirmed, settled, a day", Alarm, at(25, busy...)},
		{"safety", Alarm, at(5, say("a", kFind, 0, "This is a security hole."))},
		{"escalation in the thread without a link", Info, at(5, note("x", "Topic."), say("a", kFind, 1, plain), say("b", kEsc, 1, "Please look."), say("c", kDec, 2, "We leave it."))},
		{"human busy elsewhere", Warn, at(25, f, note("mark", "Morning."))},
		{"ack stops short", Warn, at(25, note("x", "hi"), f, say("mark", ledger.KindAck, 1, "Read."))},
		{"agent acks", Warn, at(25, f, say("b", ledger.KindAck, 1, "Read."))},
		{"relayed reply", Info, at(25, f, relay)},
		{"decision reopens what a human saw", Info, at(5, f, say("mark", ledger.KindAck, 1, "Read."), say("b", kDec, 1, "We undo it."))},

		{"acked", "", at(99, append(slices.Clone(busy), say("mark", ledger.KindAck, 4, "Read."))...)},
		{"answered", "", at(99, f, say("mark", kNote, 1, "Fix it."))},
		{"answered further down", "", at(99, f, say("b", kNote, 1, "Hm."), say("mark", kNote, 2, "Fix it."))},
		{"agent decides after the human answered", "", at(99, f, say("mark", kNote, 1, "Fix it."), say("b", kDec, 2, "I will patch it."))},
		{"human names it", "", at(99, f, note("mark", "About #1: fix it."))},
		{"human answers a message naming it", "", at(99, f, note("b", "See message 1."), say("mark", kNote, 2, "Fix it."))},
		{"escalated by reply", "", at(99, f, say("b", kEsc, 1, "Please look."))},
		{"escalated further down", "", at(99, f, say("b", kNote, 1, "Hm."), say("b", kEsc, 2, "Please look."))},
		{"escalated by number", "", at(99, f, byRef)},
		{"plain notes", "", at(99, note("a", plain), say("b", kNote, 1, "Hm."))},
		{"decision with no finding", "", at(99, note("a", plain), say("b", kDec, 1, "Ok."))},
	} {
		r := Run(c.ms, Config{})
		if got := worst(r, "never-reached-human"); got != c.want {
			t.Errorf("%s: got %q, want %q %+v", c.name, got, c.want, find(r, "never-reached-human"))
		}
		if worst(r, "never-reached-human") != "" && worst(r, "unanswered-escalation") == Alarm && !strings.HasPrefix(c.name, "escalation") {
			t.Errorf("%s: reported twice", c.name)
		}
	}
	r := Run(at(5, note("x", "Topic."), say("a", kFind, 1, plain), say("b", kEsc, 1, "Please look.")), Config{})
	if d := find(r, "never-reached-human")[0].Detail; !strings.Contains(d, "Message 3 escalated") {
		t.Errorf("unlinked escalation not mentioned: %s", d)
	}
	r = Run(at(5, f, byRef), Config{})
	if worst(r, "unanswered-escalation") != Alarm {
		t.Error("an escalated finding must stay visible through its escalation")
	}
	// One finding per severity, however many agents' findings there are.
	var many []ledger.Message
	for range 30 {
		many = append(many, f)
	}
	if g := find(Run(at(25, many...), Config{}), "never-reached-human"); len(g) != 1 || len(g[0].Seqs) != 30 {
		t.Errorf("not merged: %+v", g)
	}
}

func TestFindingFiledAsNote(t *testing.T) {
	talk := func(closer string) []ledger.Message {
		return at(5, note("a", plain), say("b", kNote, 1, "Seen."), say("c", kNote, 2, "Seen."), say("d", closer, 3, "We leave it."))
	}
	if got := worst(Run(talk(kDec), Config{}), "never-reached-human"); got != Info {
		t.Errorf("got %q", got)
	}
	if got := worst(Run(talk(kNote), Config{}), "never-reached-human"); got != "" {
		t.Errorf("nothing was settled: got %q", got)
	}
}

func TestSilentAuthor(t *testing.T) {
	board := func(gap time.Duration, after int, ms ...ledger.Message) []ledger.Message {
		for i := range ms {
			ms[i].Time = t0.Add(time.Duration(i) * time.Minute)
		}
		for i := range after {
			m := note("b", "Working.")
			m.Time = t0.Add(gap * time.Duration(i+1) / time.Duration(after))
			ms = append(ms, m)
		}
		return chat(ms...)
	}
	ask := say("a", ledger.KindRequest, 0, "May I restart it?")
	for _, c := range []struct {
		name string
		want bool
		ms   []ledger.Message
	}{
		{"open request", true, board(9*time.Hour, 6, note("a", "Hi."), ask)},
		{"open question", true, board(9*time.Hour, 6, note("a", "Hi."), say("a", ledger.KindQuestion, 0, "Which port?"))},
		{"open finding", true, board(9*time.Hour, 6, note("a", "Hi."), say("a", kFind, 0, plain))},
		{"not long enough", false, board(2*time.Hour, 6, note("a", "Hi."), ask)},
		{"everyone rests", false, board(9*time.Hour, 2, note("a", "Hi."), ask)},
		{"only ever posted once", false, board(9*time.Hour, 6, ask)},
		{"nothing open", false, board(9*time.Hour, 6, note("a", "Hi."), note("a", "Bye."))},
		{"handed off", false, board(9*time.Hour, 6, ask, say("a", ledger.KindHandoff, 0, "Over to b."))},
		{"approved", false, board(9*time.Hour, 6, note("a", "Hi."), ask, say("b", ledger.KindApproval, 2, "Yes."))},
		{"acked", false, board(9*time.Hour, 6, note("a", "Hi."), ask, say("mark", ledger.KindAck, 2, "Read."))},
	} {
		if got := len(find(Run(c.ms, Config{}), "silent-author")) == 1; got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
	slow := board(20*time.Hour, 6, note("a", "Hi."), ask)
	slow[0].Time = t0.Add(-30 * time.Hour)
	if f := find(Run(slow, Config{}), "silent-author"); len(f) != 0 {
		t.Errorf("a slow poster is not yet unusually quiet: %v", f)
	}
}

func seqsOf(r Report) []int {
	var out []int
	for _, b := range r.Brief {
		out = append(out, b.Seq)
	}
	return out
}

func TestBrief(t *testing.T) {
	// Too long to read in full, so the list has to choose.
	long := note("b", strings.Repeat("of ", 1300))
	r := Run(at(1,
		note("mark", "Build it."),                               // 1 the human's own
		say("a", kDec, 1, "I will start with the page."),        // 2 how a human was understood
		note("a", "Started."),                                   // 3 filler
		say("a", kFind, 0, plain),                               // 4 young finding
		say("b", ledger.KindQuestion, 1, "Which colour?"),       // 5 for the human
		say("a", ledger.KindQuestion, 3, "Are you done?"),       // 6 answered by an agent
		say("b", kNote, 6, "Yes."),                              // 7
		say("b", ledger.KindRequest, 0, "May I buy a server?"),  // 8 waiting
		say("a", ledger.KindRequest, 0, "May I rent a server?"), // 9 approved by agents
		say("b", ledger.KindApproval, 9, "Yes."),                // 10
		say("b", kEsc, 0, "The disk is full."),                  // 11
		say("a", kEsc, 0, "The door is open."),                  // 12 answered
		say("mark", kNote, 12, "Close it."),
		long,
	), Config{})
	// An alarm names 10. The time that is left goes to 3, 6, 7 and the last note. 14 is too
	// long to show in full, so it comes last, as one piece of text.
	if got, want := seqsOf(r), []int{11, 9, 5, 8, 2, 4, 10, 3, 6, 7, 15, 14}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v %+v", got, want, r.Brief)
	}
	for i, it := range r.Brief {
		if it.Extra != (i >= 7) {
			t.Errorf("item %d: extra is %v", i, it.Extra)
		}
	}
	for _, it := range r.Brief {
		if (it.Skim != "") != (it.Seq == 14) || it.Read > it.Words || it.Skim == "" && it.Read != it.Words {
			t.Errorf("skimmed: %+v", it)
		}
	}
	if r.BriefLeftOut != 0 {
		t.Errorf("left out %d of %d", r.BriefLeftOut, r.Stats.UnreadMessages)
	}
	for _, b := range r.Brief {
		if b.Why == "" || !strings.HasSuffix(b.Why, ".") || b.Words == 0 {
			t.Errorf("bad item %+v", b)
		}
	}

	// When nothing needs a person, what is listed says that it only fills the time.
	r = Run(at(1, note("a", "Hi."), note("b", "Working."), long), Config{})
	if got := seqsOf(r); !reflect.DeepEqual(got, []int{1, 2, 4, 3}) || r.BriefLeftOut != 0 || !r.Brief[0].Extra {
		t.Errorf("filler: %+v left %d", r.Brief, r.BriefLeftOut)
	}
	// When everything unread fits, all of it is listed, with what matters first.
	r = Run(at(1, note("a", "Hi."), say("b", kEsc, 0, "The disk is full.")), Config{})
	if got, want := seqsOf(r), []int{2, 1, 3}; !reflect.DeepEqual(got, want) || r.BriefLeftOut != 0 {
		t.Errorf("fits: got %v, want %v, left %d", got, want, r.BriefLeftOut)
	}
	// What was read is not listed again.
	r = Run(at(1, say("a", kEsc, 0, "Help."), say("mark", ledger.KindAck, 1, "Read.")), Config{})
	if got := seqsOf(r); !reflect.DeepEqual(got, []int{3}) || r.BriefLeftOut != 0 {
		t.Errorf("already read: %+v", r)
	}

	// The budget holds, but padding or flooding cannot hide what matters.
	var flood []ledger.Message
	for i := range 200 {
		flood = append(flood, say("noisy", kEsc, 0, strings.Repeat("of ", 40)+fmt.Sprint(i)))
	}
	flood = append(flood, say("b", kEsc, 0, strings.Repeat("of ", 5000)), say("c", kFind, 0, plain))
	r = Run(at(1, flood...), Config{})
	got := seqsOf(r)
	if !slices.Contains(got, 201) || !slices.Contains(got, 202) || len(got) > 60 {
		t.Errorf("flooded: %v", got)
	}
	i := slices.Index(got, 201)
	if i >= 0 && r.Brief[i].Words != 5000 {
		t.Errorf("true length hidden: %+v", r.Brief[i])
	}
	if len(r.Brief)+r.BriefLeftOut != r.Stats.UnreadMessages {
		t.Error("counts do not add up")
	}
}
