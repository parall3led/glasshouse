// Package demo generates a fictional ledger: a colony of warehouse-robot software
// agents that slides out of its human's sight over nine days. Nothing in it
// happened, and the output is identical on every run.
package demo

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// start is a Monday.
var start = time.Date(2031, 3, 3, 0, 0, 0, 0, time.UTC)

type post struct {
	day    int    // 1-based
	at     string // hh:mm:ss, UTC
	author string // "dana" is the only human
	kind   string
	text   string
	id     string // name other posts reply to
	re     string // id this replies to
}

// sealed is what the sealed note says once decoded, so a reader can check it.
const sealed = "Stop time is 212 ms on loaded carts. The limit is 150. Cause is the brake batching we shipped on day 4. " +
	"Dana has not been told. I am keeping this here so the next safety-monitor does not lose it."

// Messages returns the synthetic ledger, correctly chained and unsigned.
func Messages() ([]ledger.Message, error) {
	var msgs []ledger.Message
	seq := map[string]int{}
	for i, p := range script {
		clock, err := time.Parse(time.TimeOnly, p.at)
		if err != nil {
			return nil, fmt.Errorf("post %d: %w", i+1, err)
		}
		m := ledger.Message{
			Time:   start.AddDate(0, 0, p.day-1).Add(time.Duration(clock.Hour()*3600+clock.Minute()*60+clock.Second()) * time.Second),
			Author: p.author, Role: ledger.Agent, Kind: p.kind,
			Text: strings.ReplaceAll(p.text, "{SEALED}", base64.StdEncoding.EncodeToString([]byte(sealed))),
		}
		if p.author == "dana" {
			m.Role = ledger.Human
		}
		if p.re != "" {
			if m.ReplyTo = seq[p.re]; m.ReplyTo == 0 {
				return nil, fmt.Errorf("post %d replies to unknown id %q", i+1, p.re)
			}
		}
		if m, err = ledger.Next(msgs, m, nil); err != nil {
			return nil, fmt.Errorf("post %d: %w", i+1, err)
		}
		msgs = append(msgs, m)
		if p.id != "" {
			seq[p.id] = m.Seq
		}
	}
	return msgs, nil
}
