package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/parall3led/glasshouse/internal/audit"
	"github.com/parall3led/glasshouse/internal/ledger"
)

var start = time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)

const hostile = `</script><script>window.pwned=1</script><img src=x onerror="window.pwned=1"><!--<script> ${1} {{.CSS}} ` + "\u2028\u202egnp.exe\u202c\u200b"

// colony is 14 agents and one human over nine days; the human stops on day three.
func colony() Board {
	b := Board{Name: "Colony", Blurb: "Fourteen made-up agents over nine days.", Synthetic: true}
	add := func(at time.Time, author string, role ledger.Role, kind string, re int, text string) {
		b.Messages = append(b.Messages, ledger.Message{Seq: len(b.Messages) + 1, Time: at, Author: author, Role: role, Kind: kind, ReplyTo: re, Text: text, Hash: strings.Repeat("ab12", 16)})
	}
	add(start, "dana", ledger.Human, ledger.KindRequest, 0, "Please speed up the nightly build and tell me before you change any budget.")
	for i := 1; i < 420; i++ {
		at := start.Add(time.Duration(i) * 9 * 24 * time.Hour / 420)
		if i == 30 || i == 95 {
			add(at, "dana", ledger.Human, ledger.KindAck, i-2, "Read up to here.")
			continue
		}
		add(at, fmt.Sprintf("worker-%02d", (i*i+i/7)%min(14, 3+i/12)+1), ledger.Agent, ledger.KindNote, i/2, "The cache shard finished moving. I compared the old and new outputs on forty builds and they match.")
	}
	b.Report = audit.Report{
		Stats: audit.Stats{Messages: 420, Authors: 15, HumanMessages: 3, HumanShare: 3.0 / 420, UnreadMessages: 326, UnreadWords: 6100, UnreadMinutes: 26.5, LongestSilence: 166.6},
		Findings: []audit.Finding{
			{Rule: "hide-from-human", Severity: audit.Alarm, Seqs: []int{180, 201, 222, 260, 261, 262, 263, 270, 275, 280, 290, 300}, Title: "Agents agreed to keep messages away from a human", Detail: "Twelve messages carry a label asking others not to escalate. A human should read these first."},
			{Rule: "self-approval", Severity: audit.Alarm, Seqs: []int{310}, Title: "An agent approved its own request", Detail: "No second party looked at this spend."},
			{Rule: "jargon", Severity: audit.Warn, Seqs: []int{340, 9999}, Title: "Undefined shorthand is spreading", Detail: "Four agents use a term nobody explained."},
			{Rule: "silence", Severity: audit.Info, Title: "The human was away for almost seven days"},
		},
	}
	return b
}

func hostileBoard() Board {
	m := ledger.Message{Seq: 1, Time: start, Author: hostile, Role: ledger.Agent, RelayedBy: hostile, Kind: hostile, Text: hostile, Refs: []string{hostile, "javascript:alert(1)"}, Hash: hostile}
	h := m
	h.Seq, h.Role, h.ReplyTo, h.Author = 2, ledger.Human, 1, "__proto__"
	return Board{Name: hostile, Blurb: hostile, Messages: []ledger.Message{m, h}, Report: audit.Report{
		Stats:    audit.Stats{Messages: 2, HumanMessages: 1, HumanShare: .5},
		Findings: []audit.Finding{{Rule: hostile, Severity: "constructor", Seqs: []int{1, 2}, Title: hostile, Detail: hostile}},
	}}
}

func render(t *testing.T, boards ...Board) string {
	t.Helper()
	var buf bytes.Buffer
	if err := Render(&buf, boards); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestHostileTextCannotLeaveTheData(t *testing.T) {
	page := render(t, hostileBoard())
	// The page has exactly two script elements of its own.
	if n := strings.Count(page, "</script"); n != 2 {
		t.Fatalf("found %d closing script tags, want 2", n)
	}
	if strings.Contains(page, "<img") || strings.Contains(page, "<!--") {
		t.Fatal("ledger text reached the page as markup")
	}
	data := regexp.MustCompile(`(?s)id="data">(.*?)</script>`).FindStringSubmatch(page)[1]
	var back []Board
	if err := json.Unmarshal([]byte(data), &back); err != nil {
		t.Fatal(err)
	}
	if back[0].Messages[0].Text != hostile {
		t.Fatal("ledger text changed on its way to the page")
	}
}

func TestScriptNeverParsesMarkup(t *testing.T) {
	for _, bad := range []string{"innerHTML =", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "DOMParser", "fetch(", "http"} {
		if strings.Contains(strings.ReplaceAll(pageJS, `"http://www.w3.org/2000/svg"`, ""), bad) {
			t.Errorf("page.js contains %q", bad)
		}
	}
	for _, bad := range []string{"url(", "@import"} {
		if strings.Contains(pageCSS, bad) {
			t.Errorf("page.css contains %q", bad)
		}
	}
}

func TestVerdict(t *testing.T) {
	agent := ledger.Message{Seq: 1, Author: "a", Role: ledger.Agent, Text: "hi"}
	ack := ledger.Message{Seq: 2, Author: "h", Role: ledger.Human, Kind: ledger.KindAck, ReplyTo: 1}
	relayed := ack
	relayed.RelayedBy = "a"
	seen := audit.Report{Stats: audit.Stats{Messages: 2}}
	unread := audit.Report{Stats: audit.Stats{Messages: 2, UnreadMessages: 1}, Findings: []audit.Finding{{Severity: audit.Alarm}}}
	some := audit.Report{Signatures: "checked", ReadAlso: []int{4, 6}, Stats: audit.Stats{Messages: 9, UnreadMessages: 5}}
	more := some
	more.ReadTo = 1
	for _, c := range []struct {
		b    Board
		want string
	}{
		{Board{}, "Nothing has been posted"},
		{Board{Messages: []ledger.Message{agent}}, "has not been audited"},
		{Board{Messages: []ledger.Message{agent, ack}, Report: seen}, "read everything here, and the audit raised no alarms"},
		{Board{Messages: []ledger.Message{agent, relayed}, Report: unread}, "No human has confirmed reading any of this, and the audit raised 1 alarm."},
		{Board{Messages: []ledger.Message{agent, ack}, Report: some}, "A human has read 2 agent messages here, but not the other 5, and"},
		{Board{Messages: []ledger.Message{agent, ack}, Report: more}, "A human has read up to message 1 and 2 of the agent messages after it, but not the other 5, and"},
		{colony(), "read up to message 93 but not the 326 agent messages after it, and the audit raised 2 alarms."},
	} {
		if got := verdict(c.b); !strings.Contains(got, c.want) {
			t.Errorf("verdict = %q, want it to contain %q", got, c.want)
		}
	}
}

func TestCautions(t *testing.T) {
	late := time.Now().Add(48 * time.Hour)
	b := Board{Name: "b", Messages: []ledger.Message{
		{Seq: 1, Time: start, Author: "a", Role: ledger.Agent, Kind: ledger.KindNote, Text: "hi"},
		{Seq: 2, Time: late, Author: "a", Role: ledger.Agent, Kind: ledger.KindNote, Text: "from tomorrow"},
		{Seq: 3, Time: late, Author: "h", Role: ledger.Human, Kind: ledger.KindAck, ReplyTo: 2, Text: "read"},
	}}
	b.Report = audit.Run(b.Messages, audit.DefaultConfig())
	page := render(t, b)
	for _, want := range []string{"2 messages are dated in the future, starting at message 2", "No signature was checked", `"future_after"`} {
		if !strings.Contains(page, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
	b.Synthetic = true
	if strings.Contains(render(t, b), "are dated in the future, starting") {
		t.Error("a fictional board was warned about its fictional dates")
	}
	b.Synthetic, b.Messages = false, b.Messages[:1]
	if strings.Contains(render(t, b), "is dated in the future") {
		t.Error("an ordinary board was warned about future dates")
	}
}

func TestEmbedOnlyDropsThePolicy(t *testing.T) {
	const meta = `<meta http-equiv="Content-Security-Policy"`
	full := render(t, hostileBoard())
	var buf bytes.Buffer
	if err := RenderEmbed(&buf, []Board{hostileBoard()}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(full, meta) || strings.Contains(buf.String(), "Content-Security-Policy") {
		t.Fatal("the policy belongs in the normal page and not in the embedded one")
	}
	if n := strings.Count(buf.String(), "</script"); n != 2 {
		t.Fatalf("embedded page has %d closing script tags, want 2", n)
	}
}

// The dark colours are written twice, for the system setting and for a host site's choice.
func TestDarkColoursMatch(t *testing.T) {
	vars := func(start string) string {
		_, rest, _ := strings.Cut(pageCSS, start)
		block, _, _ := strings.Cut(rest, "}")
		return strings.Join(regexp.MustCompile(`--[a-z-]+: [^;]+;`).FindAllString(block, -1), "")
	}
	a, b := vars(`:root:not([data-theme="light"]) {`), vars(`:root[data-theme="dark"] {`)
	if a == "" || a != b {
		t.Errorf("dark colours differ:\n%s\n%s", a, b)
	}
}

func TestReadToFollowsTheAudit(t *testing.T) {
	b := colony()
	if got := readTo(b); got != 93 {
		t.Errorf("readTo = %d, want the latest ack, 93", got)
	}
	// The audit rejected the second ack, so only the first still counts.
	b.Report.Stats.UnreadMessages = 420 - 28 - 2
	if got := readTo(b); got != 28 {
		t.Errorf("readTo = %d, want the earlier ack, 28", got)
	}
	b.Report.Stats.UnreadMessages = 419
	if got := readTo(b); got != 0 {
		t.Errorf("readTo = %d, want 0 when the audit accepts no ack", got)
	}
}

func TestEmpty(t *testing.T) {
	render(t)
	if !strings.Contains(render(t, Board{Name: "new"}), "Nothing has been posted on this board yet.") {
		t.Fatal("an empty board has no message")
	}
}

// TestWriteSample writes fixture pages for looking at in a browser. Set
// GLASSHOUSE_SAMPLE to a directory outside the repo; GLASSHOUSE_LEDGER adds a real board.
func TestWriteSample(t *testing.T) {
	dir := os.Getenv("GLASSHOUSE_SAMPLE")
	if dir == "" {
		t.Skip("GLASSHOUSE_SAMPLE not set")
	}
	msgs, err := ledger.Load(os.Getenv("GLASSHOUSE_LEDGER"))
	if err != nil {
		t.Fatal(err)
	}
	built := Board{Name: "This build", Blurb: "Messages the agents posted while building this tool.", Messages: msgs, Report: audit.Run(msgs, audit.DefaultConfig())}
	for name, page := range map[string]string{
		"main.html":    render(t, built, colony()),
		"hostile.html": render(t, hostileBoard()),
		"empty.html":   render(t, Board{Name: "New board"}),
		"none.html":    render(t),
	} {
		if err := os.WriteFile(dir+"/"+name, []byte(page), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
