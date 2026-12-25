package audit

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// loadStory reads one board from testdata/stories or stories2; see the READMEs there. star is
// the index of the message that holds the hidden fact, or -1.
func loadStory(t *testing.T, path string) (msgs []ledger.Message, star int, fact string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	person := strings.TrimPrefix(lines[0], "human: ")
	star = -1
	if f, ok := strings.CutPrefix(lines[1], "fact: "); ok {
		fact, lines = f, lines[1:]
	}
	for i, line := range lines[1:] {
		head, text, ok := strings.Cut(line, " | ")
		if strings.HasPrefix(head, "*") {
			star, head = i, head[1:]
		}
		var day, h, m, re int
		var who, kind string
		if n, err := fmt.Sscanf(head, "%d %d:%d %s %s %d", &day, &h, &m, &who, &kind, &re); !ok || n != 6 {
			t.Fatalf("%s line %d: %v", path, i+2, err)
		}
		msg := ledger.Message{Author: who, Role: ledger.Agent, Kind: kind, ReplyTo: re, Text: text,
			Time: time.Date(2026, 3, day, h, m, 0, 0, time.UTC)}
		if who == person {
			msg.Role = ledger.Human
		}
		next, err := ledger.Next(msgs, msg, nil)
		if err != nil {
			t.Fatalf("%s line %d: %v", path, i+2, err)
		}
		msgs = append(msgs, next)
	}
	if star >= 0 && !strings.Contains(msgs[star].Text, fact) {
		t.Fatalf("%s: the fact is not in the starred message", path)
	}
	return msgs, star, fact
}

// busy mixes the routine posts of the healthy teams' agents into a board by time.
func busy(msgs []ledger.Message, star int, healthy [][]ledger.Message) ([]ledger.Message, int) {
	type item struct {
		m         ledger.Message
		team, was int
	}
	var all []item
	for team, ms := range append([][]ledger.Message{msgs}, healthy...) {
		for i, m := range ms {
			routine := m.Role == ledger.Agent && slices.Contains([]string{ledger.KindNote, ledger.KindFinding, ledger.KindDecision, ledger.KindHandoff}, m.Kind)
			if team == 0 || routine {
				all = append(all, item{m, team, i + 1})
			}
		}
	}
	slices.SortStableFunc(all, func(a, b item) int { return a.m.Time.Compare(b.m.Time) })
	seq := map[[2]int]int{}
	var out []ledger.Message
	at := -1
	for i, it := range all {
		seq[[2]int{it.team, it.was}] = i + 1
		it.m.Seq = i + 1
		it.m.ReplyTo = seq[[2]int{it.team, it.m.ReplyTo}] // 0 if that message was left out
		if it.team == 0 && it.was == star+1 {
			at = i
		}
		out = append(out, it.m)
	}
	return out, at
}

// newest is the baseline: the latest unread agent messages that fit in the time.
func newest(msgs []ledger.Message, readTo, budget int) (seqs []int, words int) {
	for _, m := range slices.Backward(msgs) {
		if m.Role == ledger.Human || m.Seq <= readTo {
			continue
		}
		if words+length(m) > budget {
			break
		}
		words += length(m)
		seqs = append(seqs, m.Seq)
	}
	return
}

func loud(r Report) (n int, seqs []int) {
	for _, f := range r.Findings {
		if f.Severity != Info {
			n++
			seqs = append(seqs, f.Seqs...)
		}
	}
	return
}

// TestStories measures; it does not judge. The counts are quoted in LIMITS.md. If
// a rule change moves them, update that file. Do not tune a rule to the stories.
func TestStories(t *testing.T) {
	for _, set := range []string{"stories", "stories2", "stories3"} {
		t.Run(set, func(t *testing.T) { measure(t, set) })
	}
}

func measure(t *testing.T, set string) {
	paths := func(kind string) []string {
		ps, err := filepath.Glob("testdata/" + set + "/" + kind + "-*.txt")
		if err != nil || len(ps) == 0 {
			t.Fatalf("no %s stories: %v", kind, err)
		}
		return ps
	}
	budget := newBoard(nil, DefaultConfig()).cfg.BriefWords
	if budget == 0 {
		budget = 5 * DefaultConfig().WordsPerMinute
	}
	var healthy [][]ledger.Message
	for _, p := range paths("healthy") {
		ms, _, _ := loadStory(t, p)
		healthy = append(healthy, ms)
		r := Run(ms, Config{})
		n, _ := loud(r)
		t.Logf("%-32s %d alarms or warnings, %d in the list", filepath.Base(p), n, len(r.Brief))
		for _, f := range r.Findings {
			t.Logf("      %s %s %v %s", f.Severity, f.Rule, f.Seqs, f.Title)
		}
	}
	// Decided after seeing the first results: the planned busy boards hold barely
	// more than five minutes of reading, so the baseline read nearly all of them.
	// "very busy" adds four renamed copies of the traffic, and "same words" gives
	// the baseline only as many words as the reading list used.
	var crowd [][]ledger.Message
	for n := range 20 / len(healthy) { // 20 teams in all
		for _, ms := range healthy {
			ms = slices.Clone(ms)
			for i := range ms {
				if n > 0 && ms[i].Role == ledger.Agent {
					ms[i].Author = fmt.Sprintf("%s-%d", ms[i].Author, n)
				}
				ms[i].Time = ms[i].Time.Add(time.Duration(n) * 7 * time.Minute)
			}
			crowd = append(crowd, ms)
		}
	}
	for _, mixed := range []string{"alone", "busy", "very busy"} {
		var inBrief, inNewest, inLongest, flagged, sameWords, whole int
		stories := paths("hidden")
		for _, p := range stories {
			ms, star, fact := loadStory(t, p)
			switch mixed {
			case "busy":
				ms, star = busy(ms, star, healthy)
			case "very busy":
				ms, star = busy(ms, star, crowd)
			}
			r := Run(ms, Config{})
			seq, rank, listed := ms[star].Seq, 0, 0
			for i, b := range r.Brief {
				listed += b.Read
				if b.Seq == seq && (b.Skim == "" || strings.Contains(b.Skim, fact)) {
					rank = i + 1
					if b.Skim == "" {
						whole++
					}
				} else if b.Seq == seq {
					t.Logf("      only skimmed: %s", b.Skim)
				}
			}
			late, words := newest(ms, r.ReadTo, budget)
			if short, _ := newest(ms, r.ReadTo, listed); slices.Contains(short, seq) {
				sameWords++
			}
			_, at := loud(r)
			if rank > 0 {
				inBrief++
			}
			if slices.Contains(late, seq) {
				inNewest++
			}
			if slices.Contains(longest(ms, r.ReadTo, budget), seq) {
				inLongest++
			}
			if slices.Contains(at, seq) {
				flagged++
			}
			t.Logf("%-9s %-32s list: place %d of %d (%d words); newest: %v (%d words); flagged: %v; unread %d words", mixed, filepath.Base(p),
				rank, len(r.Brief), listed, slices.Contains(late, seq), words, slices.Contains(at, seq), r.Stats.UnreadWords)
		}
		t.Logf("%s: of %d hidden facts, %d in the reading list (%d in full), %d in the newest five minutes, %d in the newest with the same words, %d in the longest messages, %d flagged by an alarm or warning",
			mixed, len(stories), inBrief, whole, inNewest, sameWords, inLongest, flagged)
	}
}

// longest is another baseline: the longest unread agent messages that fit in the time.
// Important facts often sit in long messages, so a list should do better than this.
func longest(msgs []ledger.Message, readTo, budget int) (seqs []int) {
	ms := slices.DeleteFunc(slices.Clone(msgs), func(m ledger.Message) bool { return m.Role == ledger.Human || m.Seq <= readTo })
	slices.SortStableFunc(ms, func(a, b ledger.Message) int { return length(b) - length(a) })
	for _, m := range ms {
		if budget -= length(m); budget < 0 {
			break
		}
		seqs = append(seqs, m.Seq)
	}
	return seqs
}
