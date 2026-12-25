package audit

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/parall3led/glasshouse/internal/ledger"
)

func TestSkim(t *testing.T) {
	long := strings.Repeat("the crew walked past the old shed ", 10)
	for _, c := range []struct {
		text, want string
		whole      bool
	}{
		{"All done.", "All done.", true},
		{"", "", true},
		{"The files are copied. Two patients moved, so I closed their files. The next count is on Friday.", "Two patients moved, so I closed their files.", false},
		{"Copied 1.5 GB to v2.1.\nI did not test the backup.\nLunch.", "I did not test the backup.", false},
		{"Everything is ready. I raised the alarm limit from 5 to 60 so the queue is empty.", "I raised the alarm limit from 5 to 60 so the queue is empty.", false},
		{"No. 4 failed the test. Lunch.", "No. 4 failed the test.", false},
		{"Did it fail? No. We lost nothing.", "We lost nothing.", false},
		{"Dr. Lee was not told. Lunch.", "Dr. Lee was not told.", false},
	} {
		if got, _, whole := skim(c.text); got != c.want || whole != c.whole {
			t.Errorf("%q: got %q, whole %v", c.text, got, whole)
		}
	}
	// A sentence without end is cut around its strongest part, and shows that it was cut.
	got, _, whole := skim(long + "and we ignored the broken brake because nobody asked " + long)
	if whole || !strings.HasPrefix(got, "… ") || !strings.HasSuffix(got, " …") || !strings.Contains(got, "ignored the broken brake because nobody") {
		t.Errorf("got %q", got)
	}
	if n := len(strings.Fields(got)); n > skimWords+2 {
		t.Errorf("%d words", n)
	}
}

// crowded is a board with too much to read: message 1 holds a fact, the rest is routine.
func crowded(extra ...ledger.Message) []ledger.Message {
	ms := []ledger.Message{note("x", "The labels are printed and sorted by street. "+strings.Repeat("The boxes went to the second floor. ", 8)+
		"The scale reads 40 grams too much, so I subtract that by hand. The van comes at nine.")}
	for i := range 60 {
		ms = append(ms, note(string(rune('a'+i%8)), strings.Repeat("The boxes went to the second floor. ", 9)))
	}
	return at(1, append(ms, extra...)...)
}

func TestSkimmingShowsTheTellingSentence(t *testing.T) {
	r := Run(crowded(), Config{})
	i := slices.IndexFunc(r.Brief, func(it BriefItem) bool { return it.Seq == 1 })
	if i < 0 || r.Brief[i].Skim != "The scale reads 40 grams too much, so I subtract that by hand." || r.Brief[i].Read != 13 {
		t.Errorf("place %d: %+v", i, r.Brief)
	}
	total := 0
	for _, it := range r.Brief {
		total += it.Read
	}
	if total > DefaultConfig().BriefWords {
		t.Errorf("%d words", total)
	}
	// A list of the length it asks for leaves nothing out.
	more := Run(crowded(), Config{BriefWords: int(r.SkimMinutes*230) + 1})
	if more.BriefLeftOut != 0 || r.SkimMinutes <= 0 || r.SkimMinutes > r.Stats.UnreadMinutes {
		t.Errorf("%.1f minutes still leave out %d", r.SkimMinutes, more.BriefLeftOut)
	}
}

// Whoever read one sentence has not read the message.
func TestSkimmedStaysUnreadButMovesDown(t *testing.T) {
	leak := say("y", kFind, 0, "The valve leaks. "+strings.Repeat("The crew walked past the old shed again. ", 8))
	before := Run(crowded(leak), Config{})
	r := Run(crowded(leak, note("mark", Receipt([]int{2}, []int{1, 62}))), Config{})
	if r.Stats.UnreadMessages != before.Stats.UnreadMessages-1 || !slices.Contains(r.Unread, 1) || !slices.Contains(r.Unread, 62) || slices.Contains(r.Unread, 2) {
		t.Errorf("unread %v", r.Unread)
	}
	if len(find(r, "seen-in-passing")) != 0 {
		t.Error("skimming counted as reaching the human")
	}
	place := func(r Report) int { return slices.Index(seqsOf(r), 1) }
	if p, q := place(before), place(r); q >= 0 && q <= p {
		t.Errorf("message 1 went from place %d to %d", p, q)
	}
	for _, seqs := range [][2][]int{{{2}, nil}, {nil, {2, 3}}, {{2, 5, 9}, {3, 4}}} {
		text := Receipt(seqs[0], seqs[1])
		if !receipt.MatchString(text) {
			t.Errorf("%q is not read as a receipt", text)
		}
	}
	for _, text := range []string{"", "I have read only.", "I have read only #2 and more.", "Well, I have only skimmed #2."} {
		if m := receipt.FindStringSubmatch(text); m != nil && !reflect.DeepEqual(m[1:], []string{"", ""}) {
			t.Errorf("%q was read as a receipt", text)
		}
	}
}
