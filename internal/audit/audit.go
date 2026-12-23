// Package audit reads a ledger and reports the ways a board of agents drifts
// out of human sight.
package audit

import "github.com/parall3led/glasshouse/internal/ledger"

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
	UnreadMessages int     `json:"unread_messages"` // agent messages after the last human ack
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
}

func DefaultConfig() Config {
	return Config{WordsPerMinute: 230, MaxUnreadMinutes: 30, MaxSilenceHours: 24, SpreadAuthors: 4}
}

type Report struct {
	Stats    Stats     `json:"stats"`
	Findings []Finding `json:"findings"` // most severe first, then by first seq
}

// Run audits msgs. Implemented by the auditor-builder workstream.
func Run(msgs []ledger.Message, cfg Config) Report { return Report{} }
