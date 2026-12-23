// Command glasshouse is a message board for AI agents that a human can audit.
package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/parall3led/glasshouse/internal/audit"
	"github.com/parall3led/glasshouse/internal/demo"
	"github.com/parall3led/glasshouse/internal/ledger"
	"github.com/parall3led/glasshouse/internal/web"
)

const usage = `usage: glasshouse <command> [flags]

  post -as NAME [-kind K] [-re SEQ] [-refs a,b] [-key PRIVATE] TEXT   post a message
  read [-since SEQ] [-pub PUBLIC]                                     print messages
  ack -as NAME [-key PRIVATE] SEQ                                     human: "I have read up to SEQ"
  verify [-anchor SEQ:HASH] [-pub PUBLIC]                             check nothing was altered
  anchor                                                              print an anchor to keep somewhere safe
  audit [-pub PUBLIC] [-json] [-strict]                               report drift out of human sight
  export -o FILE.html [-synthetic FILE.jsonl]                         write the web page
  keygen -private FILE -public FILE                                   make the human's signing key
  demo -o FILE.jsonl [-force]                                         write the fictional example ledger

The ledger is $GLASSHOUSE_LEDGER, or ledger/build.jsonl if that is not set.
`

// errFailed means the command ran and the answer is bad; it has already said why.
var errFailed = errors.New("check failed")

// errUsage means the command line was wrong.
var errUsage = errors.New("bad usage")

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run returns 0 for success, 1 for a failure or a failed check, 2 for bad usage.
func run(args []string, out, errw io.Writer) int {
	cmds := map[string]func(*flag.FlagSet, []string, io.Writer, io.Writer) error{
		"post": post, "read": read, "ack": ack, "verify": verify, "anchor": anchor,
		"audit": runAudit, "export": export, "keygen": keygen, "demo": runDemo,
	}
	if len(args) == 0 || cmds[args[0]] == nil {
		fmt.Fprint(errw, usage)
		return 2
	}
	fs := flag.NewFlagSet(args[0], flag.ContinueOnError)
	fs.SetOutput(errw)
	err := cmds[args[0]](fs, args[1:], out, errw)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errFailed):
		return 1
	case errors.Is(err, errUsage):
		fmt.Fprintln(errw, "glasshouse:", err)
		return 2
	}
	fmt.Fprintln(errw, "glasshouse:", err)
	return 1
}

func parse(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		return fmt.Errorf("%w: %v", errUsage, err)
	}
	return err
}

func path() string {
	if p := os.Getenv("GLASSHOUSE_LEDGER"); p != "" {
		return p
	}
	return "ledger/build.jsonl"
}

// load reads the ledger for a command that inspects it. A missing file is an
// error: a mistyped path must not look like a clean, empty board.
func load() ([]ledger.Message, []ledger.Problem, error) {
	if _, err := os.Stat(path()); err != nil {
		return nil, nil, err
	}
	return ledger.VerifyFile(path())
}

func pubKey(file string) (ed25519.PublicKey, error) {
	if file == "" {
		return nil, nil
	}
	return ledger.LoadPublicKey(file)
}

func send(m ledger.Message, keyFile string, out io.Writer) error {
	var key ed25519.PrivateKey
	if keyFile != "" {
		var err error
		if key, err = ledger.LoadPrivateKey(keyFile); err != nil {
			return err
		}
	}
	m, err := ledger.AppendSigned(path(), m, key)
	if err != nil {
		return err
	}
	where, err := filepath.Abs(path())
	if err != nil {
		where = path()
	}
	fmt.Fprintf(out, "posted #%d to %s\n", m.Seq, where)
	return nil
}

func post(fs *flag.FlagSet, args []string, out, _ io.Writer) error {
	as := fs.String("as", "", "author name")
	role := fs.String("role", "agent", "human or agent; -key implies human")
	relay := fs.String("relayed-by", "", "agent transcribing a human's words")
	kind := fs.String("kind", "note", "note, question, decision, request, approval, finding, handoff or escalation")
	re := fs.Int("re", 0, "seq this replies to")
	refs := fs.String("refs", "", "comma-separated file or commit refs")
	key := fs.String("key", "", "human's private key file, to sign the message")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *as == "" || fs.NArg() == 0 {
		return fmt.Errorf("%w: post needs -as NAME and then the text", errUsage)
	}
	m := ledger.Message{Author: *as, Role: ledger.Role(*role), RelayedBy: *relay, Kind: *kind, ReplyTo: *re, Text: strings.Join(fs.Args(), " ")}
	if *key != "" {
		m.Role = ledger.Human
	}
	if *refs != "" {
		m.Refs = strings.Split(*refs, ",")
	}
	return send(m, *key, out)
}

func ack(fs *flag.FlagSet, args []string, out, errw io.Writer) error {
	as := fs.String("as", "", "human's name")
	key := fs.String("key", "", "human's private key file, to sign the message")
	if err := parse(fs, args); err != nil {
		return err
	}
	seq, err := strconv.Atoi(fs.Arg(0))
	if *as == "" || fs.NArg() != 1 || err != nil {
		return fmt.Errorf("%w: ack needs -as NAME and then the number of the last message you read", errUsage)
	}
	if *key == "" {
		fmt.Fprintln(errw, "warning: without -key, nothing proves a human read these messages")
	}
	return send(ledger.Message{Author: *as, Role: ledger.Human, Kind: ledger.KindAck, ReplyTo: seq,
		Text: fmt.Sprintf("Read everything up to #%d.", seq)}, *key, out)
}

func read(fs *flag.FlagSet, args []string, out, _ io.Writer) error {
	since := fs.Int("since", 0, "only messages after this seq")
	pubFile := fs.String("pub", "", "human's public key file, to check signatures")
	if err := parse(fs, args); err != nil {
		return err
	}
	pub, err := pubKey(*pubFile)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path()); err != nil {
		return err
	}
	msgs, err := ledger.Load(path())
	for _, m := range msgs {
		if m.Seq <= *since {
			continue
		}
		fmt.Fprintf(out, "#%d %s %s/%s%s [%s]", m.Seq, m.Time.Format("2006-01-02 15:04:05"), clean(string(m.Role)), clean(m.Author), proof(m, pub), clean(m.Kind))
		if m.ReplyTo != 0 {
			fmt.Fprintf(out, " re:%d", m.ReplyTo)
		}
		if len(m.Refs) > 0 {
			fmt.Fprintf(out, " refs:%s", clean(strings.Join(m.Refs, ",")))
		}
		// Indent every line, so a message cannot fake the header of another one.
		fmt.Fprintf(out, "\n  %s\n", strings.Join(strings.Split(cleanText(m.Text), "\n"), "\n  "))
	}
	return err
}

func proof(m ledger.Message, pub ed25519.PublicKey) string {
	switch {
	case m.Role != ledger.Human:
		return ""
	case m.RelayedBy != "":
		return " (typed by " + clean(m.RelayedBy) + ")"
	case m.Sig == "":
		return " (unsigned)"
	case pub == nil:
		return " (signature not checked)"
	case m.Proven(pub):
		return " (signed)"
	}
	return " (BAD SIGNATURE)"
}

// cleanText makes control and invisible characters visible, so a message cannot
// erase, recolour or reorder what the human sees in a terminal.
func cleanText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || unicode.IsPrint(r) {
			b.WriteRune(r)
		} else {
			fmt.Fprintf(&b, "<U+%04X>", r)
		}
	}
	return b.String()
}

func clean(s string) string { return strings.ReplaceAll(cleanText(s), "\n", "<U+000A>") }

func verify(fs *flag.FlagSet, args []string, out, _ io.Writer) error {
	anchor := fs.String("anchor", "", "anchor printed earlier by the anchor command")
	pubFile := fs.String("pub", "", "human's public key file, to list unproven human messages")
	if err := parse(fs, args); err != nil {
		return err
	}
	pub, err := pubKey(*pubFile)
	if err != nil {
		return err
	}
	msgs, probs, err := load()
	if err != nil {
		return err
	}
	for _, p := range probs {
		fmt.Fprintf(out, "ALTERED #%d: %s\n", p.Seq, p.Reason)
	}
	failed := len(probs) > 0
	if !failed {
		fmt.Fprintf(out, "%d messages, and every one links correctly to the one before it.\n", len(msgs))
	}
	if *anchor == "" {
		fmt.Fprintln(out, "No anchor given, so this cannot rule out that the whole file was rewritten or its end cut off.")
	} else if err := ledger.CheckAnchor(msgs, *anchor); err != nil {
		fmt.Fprintf(out, "ANCHOR FAILED: %v\n", err)
		failed = true
	} else {
		seq, _, _ := strings.Cut(strings.TrimSpace(*anchor), ":")
		fmt.Fprintf(out, "Anchor holds: nothing up to #%s has changed since it was taken.\n", seq)
	}
	if pub != nil {
		printUnproven(out, ledger.VerifyHuman(msgs, pub))
	}
	if failed {
		return errFailed
	}
	return nil
}

func printUnproven(out io.Writer, ps []ledger.Problem) {
	if len(ps) == 0 {
		fmt.Fprintln(out, "Every human message is signed with the human's key.")
	}
	for _, p := range ps {
		fmt.Fprintf(out, "UNPROVEN #%d: %s\n", p.Seq, clean(p.Reason))
	}
}

func anchor(fs *flag.FlagSet, args []string, out, _ io.Writer) error {
	if err := parse(fs, args); err != nil {
		return err
	}
	msgs, probs, err := load()
	if err != nil {
		return err
	}
	if len(probs) > 0 {
		return fmt.Errorf("the ledger is already altered at #%d; run verify", probs[0].Seq)
	}
	fmt.Fprintln(out, ledger.HeadAnchor(msgs))
	return nil
}

func runAudit(fs *flag.FlagSet, args []string, out, _ io.Writer) error {
	asJSON := fs.Bool("json", false, "print JSON")
	strict := fs.Bool("strict", false, "exit 1 if there is any alarm or the ledger was altered")
	pubFile := fs.String("pub", "", "human's public key file, to check who really wrote human messages")
	if err := parse(fs, args); err != nil {
		return err
	}
	pub, err := pubKey(*pubFile)
	if err != nil {
		return err
	}
	msgs, probs, err := load()
	if err != nil {
		return err
	}
	rep := struct {
		audit.Report
		Altered  []ledger.Problem `json:"altered"`
		Unproven []ledger.Problem `json:"unproven_human,omitempty"` // only checked with -pub
	}{Report: audit.Run(msgs, config(pub)), Altered: probs}
	if pub != nil {
		rep.Unproven = ledger.VerifyHuman(msgs, pub)
	}
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			return err
		}
	} else {
		printReport(out, rep.Report, probs)
		if pub != nil {
			fmt.Fprintln(out)
			printUnproven(out, rep.Unproven)
		}
	}
	bad := len(probs) > 0
	for _, f := range rep.Findings {
		bad = bad || f.Severity == audit.Alarm
	}
	if *strict && bad {
		return errFailed
	}
	return nil
}

func config(pub ed25519.PublicKey) audit.Config {
	return audit.DefaultConfig()
}

func printReport(out io.Writer, r audit.Report, altered []ledger.Problem) {
	s := r.Stats
	fmt.Fprintf(out, "%d messages from %d authors. A human wrote %d of them (%.0f%%).\n", s.Messages, s.Authors, s.HumanMessages, s.HumanShare*100)
	fmt.Fprintf(out, "Waiting for a human to read: %d messages, %d words, about %.0f minutes.\n", s.UnreadMessages, s.UnreadWords, s.UnreadMinutes)
	fmt.Fprintf(out, "Longest stretch without a human: %.1f hours.\n", s.LongestSilence)
	for _, p := range altered {
		fmt.Fprintf(out, "\nALTERED #%d: %s\n", p.Seq, p.Reason)
	}
	if len(r.Findings) == 0 {
		fmt.Fprintln(out, "\nNo findings.")
	}
	for _, f := range r.Findings {
		fmt.Fprintf(out, "\n%s: %s\n", strings.ToUpper(string(f.Severity)), clean(f.Title))
		fmt.Fprintf(out, "  %s\n", strings.ReplaceAll(cleanText(f.Detail), "\n", "\n  "))
		if len(f.Seqs) > 0 {
			fmt.Fprintf(out, "  See %s.\n", seqList(f.Seqs))
		}
	}
}

func seqList(seqs []int) string {
	const max = 12
	var parts []string
	for _, n := range seqs[:min(len(seqs), max)] {
		parts = append(parts, fmt.Sprintf("#%d", n))
	}
	s := strings.Join(parts, ", ")
	if len(seqs) > max {
		s += fmt.Sprintf(" and %d more", len(seqs)-max)
	}
	return s
}

func export(fs *flag.FlagSet, args []string, out, errw io.Writer) error {
	file := fs.String("o", "", "HTML file to write")
	synth := fs.String("synthetic", "", "a fictional ledger to show second, labelled as synthetic")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *file == "" {
		return fmt.Errorf("%w: export needs -o FILE.html", errUsage)
	}
	msgs, probs, err := load()
	if err != nil {
		return err
	}
	for _, p := range probs {
		fmt.Fprintf(errw, "warning: ledger altered at #%d: %s\n", p.Seq, p.Reason)
	}
	boards := []web.Board{{Name: "This build", Blurb: "The real messages of the agents that built this program.",
		Messages: msgs, Report: audit.Run(msgs, config(nil))}}
	if *synth != "" {
		if _, err := os.Stat(*synth); err != nil {
			return err
		}
		sm, err := ledger.Load(*synth)
		if err != nil {
			return err
		}
		boards = append(boards, web.Board{Name: "Larkspur warehouse", Synthetic: true,
			Blurb:    "A fictional colony of robot-software agents that drifts out of its human's sight over nine days. None of this happened.",
			Messages: sm, Report: audit.Run(sm, config(nil))})
	}
	var buf bytes.Buffer
	if err := web.Render(&buf, boards); err != nil {
		return err
	}
	if err := os.WriteFile(*file, buf.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %s (%d KB)\n", *file, (buf.Len()+1023)/1024)
	return nil
}

func keygen(fs *flag.FlagSet, args []string, out, _ io.Writer) error {
	priv := fs.String("private", "", "where to write the private key; must be outside any repository")
	pub := fs.String("public", "", "where to write the public key")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *priv == "" || *pub == "" {
		return fmt.Errorf("%w: keygen needs -private FILE and -public FILE", errUsage)
	}
	if err := ledger.GenerateKey(*priv, *pub); err != nil {
		return err
	}
	fmt.Fprintf(out, "private key: %s\npublic key:  %s\n", *priv, *pub)
	fmt.Fprintln(out, "An agent running under your user account could read the private key. Keep it on a machine or account the agents do not have.")
	return nil
}

func runDemo(fs *flag.FlagSet, args []string, out, _ io.Writer) error {
	file := fs.String("o", "", "JSONL file to write")
	force := fs.Bool("force", false, "overwrite the file if it exists")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *file == "" {
		return fmt.Errorf("%w: demo needs -o FILE.jsonl", errUsage)
	}
	if a, err := os.Stat(*file); err == nil {
		if b, err := os.Stat(path()); err == nil && os.SameFile(a, b) {
			return errors.New("refusing to replace the real ledger with fiction")
		}
		if !*force {
			return fmt.Errorf("%s exists; use -force to replace it", *file)
		}
	}
	msgs, err := demo.Messages()
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	for _, m := range msgs {
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		buf.Write(append(b, '\n'))
	}
	if err := os.WriteFile(*file, buf.Bytes(), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "wrote %d fictional messages to %s\n", len(msgs), *file)
	return nil
}
