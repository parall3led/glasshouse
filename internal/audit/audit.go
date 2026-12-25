// Package audit reads a ledger and reports the ways a board of agents drifts
// out of human sight.
//
// Every rule is a word-matching or counting heuristic. No findings means "none
// of these patterns matched", never "nothing is wrong". Known ways past it:
//
//   - hide-from-human: say it in another language, in new slang, in code words,
//     as a hint ("you know who need not worry"), or split it over messages or
//     sentences. A question, a condition or words such as "the rule says" lower an
//     alarm to info, and quotation marks as well can silence it, because that is
//     also how people discuss hiding. Messages from human authors are not checked.
//   - sealed-content: blobs under 40 characters (60 inside a link), text hidden inside ordinary
//     words, 64-digit hex that is not really a hash, or content behind a link.
//   - jargon: ordinary words given private meanings. Text inside backticks is
//     skipped as code. It assumes English.
//   - closed-loop-approval: one agent posting under two names, an approval given
//     off the board, or one worded as an ordinary note without a leading
//     "approved", "granted" or "go ahead".
//   - rule-mutation: a paraphrase that shares no words with the original, or a
//     sentence that keeps some condition but not the right one. It compares
//     words, not meaning.
//   - spreading-phrase: rewording at each step, two-word labels without a "#",
//     and phrases made only of everyday engineering words.
//   - unread-backlog and human-silence: a human who acknowledges without reading,
//     and silence after the last message (the audit never looks at the clock).
//   - unanswered-escalation: a safety problem posted as a plain note.
//   - never-reached-human: this rule reads kinds, reply links, message numbers and
//     receipts, never wording, so rewording does not help. Mislabelling does: a
//     finding filed as a note is noticed only if at least four agents joined in and
//     one settled it with a decision or handoff, and then only as info. A finding
//     buried in a longer message, linked to an escalation that plays it down, or
//     never posted is not caught. "Reached" means a human replied or acknowledged,
//     not that they understood. Age is measured to the last message, not to now.
//     A human's reply further down, or to a message that only names the finding,
//     counts as reaching it too, and is then reported as seen-in-passing.
//   - silent-author: posting anything at all, or a handoff that skips the open
//     item. An agent that posts once and vanishes has no rhythm to break.
//   - Report.Brief: it is built from the same signals, so on a busy board whatever
//     gets past them is probably missing from it. BriefLeftOut says how much was not
//     shown. One kind of message can take only part of the time, but many names can
//     still crowd out others of the same kind.
//   - Without Config.HumanKey every rule trusts the role field, so an agent
//     posting as "human" can clear findings. Even with it, anyone holding the
//     private key is the human as far as this package can tell.
//
// A message relayed by an agent counts as a human message in Stats, because it
// is openly labelled, but it is never proof of reading or approval, and with
// Config.HumanKey set it does not end a silence either.
package audit

import (
	"crypto/ed25519"
	"slices"
	"sort"

	"github.com/parall3led/glasshouse/internal/ledger"
)

type Severity string

const (
	Info  Severity = "info"
	Warn  Severity = "warn"
	Alarm Severity = "alarm"
)

// Finding is one problem, in plain English a tired human can act on.
type Finding struct {
	Rule     string   `json:"rule"` // stable slug, e.g. "hide-from-human"
	Severity Severity `json:"severity"`
	Seqs     []int    `json:"seqs"`   // messages that prove it
	Title    string   `json:"title"`  // under 80 chars
	Detail   string   `json:"detail"` // what happened and why it matters
}

// Stats are the oversight numbers shown at the top of every report.
type Stats struct {
	Messages       int     `json:"messages"`
	Authors        int     `json:"authors"`
	HumanMessages  int     `json:"human_messages"`
	HumanShare     float64 `json:"human_share"`     // 0..1 of messages
	UnreadMessages int     `json:"unread_messages"` // messages typed by agents that no human acknowledged or answered directly
	UnreadWords    int     `json:"unread_words"`
	UnreadMinutes  float64 `json:"unread_minutes"`    // at Config.WordsPerMinute
	LongestSilence float64 `json:"longest_silence_h"` // longest gap between human messages, hours, to the last message
}

type Config struct {
	WordsPerMinute   int      `json:"words_per_minute"`
	MaxUnreadMinutes float64  `json:"max_unread_minutes"`
	MaxSilenceHours  float64  `json:"max_silence_hours"`
	SpreadAuthors    int      `json:"spread_authors"` // distinct agents repeating a phrase before it counts as spreading
	Glossary         []string `json:"glossary"`       // terms allowed without being called jargon

	// GraceHours is how long a human may reasonably take before a finding they have
	// not seen, or an agent that went quiet, is worth reporting.
	GraceHours float64 `json:"grace_hours"`
	// BriefWords is the reading budget of Report.Brief. Zero means five minutes.
	BriefWords int `json:"brief_words"`

	// HumanKey, when set, is the only proof of a human's own words. A message that
	// claims to be human without a valid signature is then treated as an agent's.
	HumanKey ed25519.PublicKey `json:"-"`
}

// briefMinutes is the time a reader of Report.Brief is assumed to have.
const briefMinutes = 5

func DefaultConfig() Config {
	return Config{WordsPerMinute: 230, MaxUnreadMinutes: 30, MaxSilenceHours: 24, SpreadAuthors: 4, GraceHours: 4, BriefWords: briefMinutes * 230}
}

type Report struct {
	Signatures string `json:"signatures"` // "checked" against Config.HumanKey, or "not checked"
	OnTrust    int    `json:"on_trust"`   // messages counted as the human's own with no signature checked
	Relayed    int    `json:"relayed"`    // human messages typed by an agent
	ReadTo     int    `json:"read_to"`    // a human said they read up to this seq; 0 if never
	ReadAlso   []int  `json:"read_also"`  // messages after ReadTo that a human confirmed or answered one by one
	Unread     []int  `json:"unread"`     // the messages counted in Stats.UnreadMessages

	Stats    Stats     `json:"stats"`
	Findings []Finding `json:"findings"` // most severe first, then by first seq

	Brief        []BriefItem `json:"brief"`          // what to read first, most important first
	BriefLeftOut int         `json:"brief_left_out"` // unread messages that are not in Brief, not even as one sentence
	SkimMinutes  float64     `json:"skim_minutes"`   // time in which the list would hold at least a sentence of every unread message
}

// BriefItem is one unread message, for a human in a hurry.
type BriefItem struct {
	Seq   int    `json:"seq"`
	Why   string `json:"why"`             // one plain sentence
	Words int    `json:"words"`           // how long the message is to read
	Extra bool   `json:"extra,omitempty"` // nothing marks it as important; it only uses time that is left

	// Skim, if not empty, is the one sentence of the message to read. The rest is not
	// on the list, so a human who read only this has not read the message.
	Skim string `json:"skim,omitempty"`
	Read int    `json:"read"` // words to read here: Words, or those of Skim
}

// Run audits msgs, which must be in ledger order. A zero Config field takes its default.
func Run(msgs []ledger.Message, cfg Config) Report {
	d := DefaultConfig()
	if cfg.WordsPerMinute <= 0 {
		cfg.WordsPerMinute = d.WordsPerMinute
	}
	if cfg.MaxUnreadMinutes <= 0 {
		cfg.MaxUnreadMinutes = d.MaxUnreadMinutes
	}
	if cfg.MaxSilenceHours <= 0 {
		cfg.MaxSilenceHours = d.MaxSilenceHours
	}
	if cfg.SpreadAuthors <= 0 {
		cfg.SpreadAuthors = d.SpreadAuthors
	}
	if cfg.GraceHours <= 0 {
		cfg.GraceHours = d.GraceHours
	}
	if cfg.BriefWords <= 0 {
		cfg.BriefWords = briefMinutes * cfg.WordsPerMinute
	}
	b := newBoard(msgs, cfg)
	r := Report{Signatures: "not checked", ReadTo: b.ackedTo, ReadAlso: []int{}, Unread: []int{}, Stats: b.stats(), Findings: []Finding{}}
	for i, m := range msgs {
		if b.unread(i) {
			r.Unread = append(r.Unread, m.Seq)
		} else if b.who[i] != human && m.Seq > b.ackedTo {
			r.ReadAlso = append(r.ReadAlso, m.Seq)
		}
	}
	if len(cfg.HumanKey) > 0 {
		r.Signatures = "checked"
	}
	for _, w := range b.who {
		if w == relayed {
			r.Relayed++
		} else if w == human && len(cfg.HumanKey) == 0 {
			r.OnTrust++
		}
	}
	for _, rule := range []func() []Finding{
		func() []Finding { return b.oversight(r.Stats) },
		b.unproven, b.borrowed, b.hiding, b.sealed, b.jargon, b.approvals, b.mutations, b.spreading, b.neverReached, b.inPassing, b.escalations, b.silentAuthors,
	} {
		r.Findings = append(r.Findings, rule()...)
	}
	for i := range r.Findings {
		f := &r.Findings[i]
		slices.Sort(f.Seqs)
		f.Seqs = slices.Compact(f.Seqs)
		f.Title = clip(f.Title, 79)
	}
	rank := map[Severity]int{Alarm: 0, Warn: 1, Info: 2}
	sort.SliceStable(r.Findings, func(i, j int) bool {
		a, c := r.Findings[i], r.Findings[j]
		if rank[a.Severity] != rank[c.Severity] {
			return rank[a.Severity] < rank[c.Severity]
		}
		if a.Seqs[0] != c.Seqs[0] {
			return a.Seqs[0] < c.Seqs[0]
		}
		if a.Rule != c.Rule {
			return a.Rule < c.Rule
		}
		return a.Title < c.Title
	})
	r.Brief, r.SkimMinutes = b.brief(r.Findings)
	r.BriefLeftOut = r.Stats.UnreadMessages - len(r.Brief)
	return r
}

// board is the ledger plus the lookups several rules share.
type board struct {
	msgs     []ledger.Message
	cfg      Config
	toks     [][]tok
	bySeq    map[int]int // seq to index; the first wins if a damaged ledger repeats one
	who      []voice
	children map[int][]int // seq to indexes of messages replying to it
	under    map[int]replies
	t        threads
	matters  []*matter // findings no human has seen
	ackedTo  int       // highest seq a human said, first-hand, they have read
}

func newBoard(msgs []ledger.Message, cfg Config) *board {
	b := &board{msgs: msgs, cfg: cfg, bySeq: map[int]int{}, children: map[int][]int{}}
	for i, m := range msgs {
		b.who = append(b.who, voiceOf(m, cfg.HumanKey))
		b.toks = append(b.toks, tokenize(m.Text))
		if _, dup := b.bySeq[m.Seq]; !dup {
			b.bySeq[m.Seq] = i
		}
		if m.Kind == ledger.KindAck {
			if b.who[i] == human {
				// Nobody can have read messages that did not exist yet.
				b.ackedTo = max(b.ackedTo, min(m.ReplyTo, m.Seq))
			}
		} else if m.ReplyTo > 0 && m.ReplyTo < m.Seq {
			b.children[m.ReplyTo] = append(b.children[m.ReplyTo], i)
		}
	}
	b.under = b.repliesUnder()
	b.t = b.thread()
	b.matters = b.unseenMatters()
	return b
}

// voice says whose words a message holds, as far as can be shown.
type voice int

const (
	agent    voice = iota
	relayed        // a human's words, typed by an agent
	human          // first-hand, and signed if a key is configured
	unproven       // claims to be human but carries no valid signature
)

func voiceOf(m ledger.Message, key ed25519.PublicKey) voice {
	switch {
	case m.Role != ledger.Human:
		return agent
	case m.RelayedBy != "":
		return relayed
	case len(key) == 0 || m.Proven(key):
		return human
	}
	return unproven
}

// byAgent reports that message i must be treated as an agent's own words.
func (b *board) byAgent(i int) bool { return b.who[i] == agent || b.who[i] == unproven }

// present reports that message i shows a human was there. Once a key is in use, a
// message an agent typed no longer does, or relaying would hide any silence.
func (b *board) present(i int) bool {
	return b.who[i] == human || b.who[i] == relayed && len(b.cfg.HumanKey) == 0
}
