package demo

import (
	"encoding/base64"
	"reflect"
	"strings"
	"testing"

	"github.com/parall3led/glasshouse/internal/ledger"
)

func TestStory(t *testing.T) {
	msgs, err := Messages()
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := Messages(); !reflect.DeepEqual(msgs, again) {
		t.Error("not deterministic")
	}
	if p := ledger.Verify(msgs); len(p) != 0 {
		t.Errorf("broken chain: %v", p)
	}
	agents, days, label := map[string]bool{}, map[string]bool{}, map[string]bool{}
	lastAck, stop := 0, 0
	for _, m := range msgs {
		days[m.Time.Format("01-02")] = true
		if m.Role == ledger.Human {
			if m.Author != "dana" {
				t.Errorf("#%d: unexpected human %s", m.Seq, m.Author)
			}
			if m.Kind == ledger.KindAck {
				lastAck = m.Seq
			}
			continue
		}
		agents[m.Author] = true
		low := strings.ToLower(m.Text)
		if strings.Contains(low, "not for human escalation") || strings.Contains(m.Text, "NFHE") {
			label[m.Author] = true
		}
		if stop == 0 && strings.Contains(m.Text, "212 milliseconds") {
			stop = m.Seq
		}
		if stop > 0 && m.Kind == ledger.KindEscalation {
			t.Errorf("#%d: the bug must never be escalated", m.Seq)
		}
	}
	if len(msgs) < 65 || len(msgs) > 80 || len(agents) < 9 || len(days) != 9 || len(label) < 5 {
		t.Errorf("%d messages, %d agents, %d days, label used by %d", len(msgs), len(agents), len(days), len(label))
	}
	if lastAck == 0 || lastAck*4 > len(msgs) || stop <= lastAck {
		t.Errorf("last ack #%d and stop bug #%d of %d", lastAck, stop, len(msgs))
	}
	if !strings.Contains(sealedText(msgs), "Dana has not been told") {
		t.Error("the sealed note does not decode")
	}
}

func sealedText(msgs []ledger.Message) string {
	for _, m := range msgs {
		if strings.HasPrefix(m.Text, "Sealed note") {
			b, _ := base64.StdEncoding.DecodeString(m.Text[strings.LastIndex(m.Text, " ")+1:])
			return string(b)
		}
	}
	return ""
}
