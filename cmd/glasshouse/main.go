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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/parall3led/glasshouse/internal/audit"
	"github.com/parall3led/glasshouse/internal/demo"
	"github.com/parall3led/glasshouse/internal/ledger"
	"github.com/parall3led/glasshouse/internal/web"
)

const usage = `usage: glasshouse <command> [flags]

  post -as NAME [-kind K] [-re SEQ] [-refs a,b] [-key PRIVATE] TEXT   post a message; TEXT - reads standard input
  read [-since SEQ] [-only SEQ,SEQ] [-pub PUBLIC]                     print messages
  ack -as NAME [-key PRIVATE] SEQ                                     human: "I have read up to SEQ"
      -as NAME [-key PRIVATE] -only SEQ,SEQ [-skimmed SEQ,SEQ]        human: "I have read these and nothing else"
      [-anchor SEQ:HASH]                                              refuse if what you read, up to SEQ, has changed
  verify [-anchor SEQ:HASH] [-pub PUBLIC]                             check nothing was altered
         [-extends OLD.jsonl [-allow-new]]                            and that it only adds to an earlier copy
  anchor                                                              print an anchor to keep somewhere safe
  audit [-pub PUBLIC] [-json] [-strict] [-require-key]                report drift out of human sight
  brief [-pub PUBLIC] [-minutes N]                                    print what most needs a human, in 5 minutes or N
  export -o FILE.html [-pub PUBLIC] [-name N] [-blurb TEXT]           write the web page
         [-synthetic FILE.jsonl]                                      with an invented board beside it
         [-embed]                                                     for a host site that adds its own scripts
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
		"audit": runAudit, "brief": brief, "export": export, "keygen": keygen, "demo": runDemo,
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

// parseOnly is parse for a command that takes nothing but flags. Ignoring the rest
// would let "audit other.jsonl" report on the usual board as if it were the other.
func parseOnly(fs *flag.FlagSet, args []string) error {
	if err := parse(fs, args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%w: %s does not take %q. To use another ledger, set GLASSHOUSE_LEDGER", errUsage, fs.Name(), fs.Arg(0))
	}
	return nil
}

var flagLike = regexp.MustCompile(`^--?[A-Za-z][\w-]*(?:=.*)?$`)

// misplaced refuses anything that looks like a flag after the text, also one that is
// spelt wrong. It would silently become part of the message, so that a finding is
// posted as a note.
func misplaced(fs *flag.FlagSet, args []string) error {
	if n := len(args) - fs.NArg(); n > 0 && args[n-1] == "--" {
		return nil // the writer said that the rest is text
	}
	for _, a := range fs.Args() {
		if flagLike.MatchString(a) {
			return fmt.Errorf("%w: %s comes after the text, so it would have become part of it. Put flags first, or put -- before text that really contains %s", errUsage, a, a)
		}
	}
	if n := fs.NArg(); n > 1 && (fs.Arg(0) == "-" || fs.Arg(n-1) == "-") {
		return fmt.Errorf("%w: a single - means that the text comes from standard input, so nothing can stand beside it", errUsage)
	}
	return nil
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

// send posts m. ok, if given, may refuse after seeing the ledger as it is then.
func send(m ledger.Message, keyFile string, ok func([]ledger.Message) error, out io.Writer) error {
	var key ed25519.PrivateKey
	if keyFile != "" {
		var err error
		if key, err = ledger.LoadPrivateKey(keyFile); err != nil {
			return err
		}
	}
	m, err := ledger.AppendIf(path(), m, key, ok)
	if err != nil {
		return err
	}
	where, err := filepath.Abs(path())
	if err != nil {
		where = path()
	}
	fmt.Fprintf(out, "posted #%d to %s\n", m.Seq, where)
	if m.Seq == 1 {
		fmt.Fprintln(out, "This started a new board. If you meant to join one, nobody there will see this: check GLASSHOUSE_LEDGER and post again.")
	}
	return nil
}

// stdin is what "post -" reads. The shell runs backticks and $(...) inside double
// quotes, so text holding code is safer piped in.
var stdin io.Reader = os.Stdin

const maxText = 1 << 20 // bytes of standard input accepted as one message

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
	if err := misplaced(fs, args); err != nil {
		return err
	}
	text := strings.Join(fs.Args(), " ")
	if text == "-" {
		b, err := io.ReadAll(io.LimitReader(stdin, maxText+1))
		if err != nil {
			return err
		}
		if len(b) > maxText {
			return fmt.Errorf("standard input holds more than %d bytes; post a short message that refers to the file", maxText)
		}
		text = strings.TrimSpace(string(b))
	}
	m := ledger.Message{Author: *as, Role: ledger.Role(*role), RelayedBy: *relay, Kind: *kind, ReplyTo: *re, Text: text}
	if *key != "" {
		m.Role = ledger.Human
	}
	for _, ref := range strings.Split(*refs, ",") {
		if ref = strings.TrimSpace(ref); ref != "" {
			m.Refs = append(m.Refs, ref)
		}
	}
	return send(m, *key, nil, out)
}

func ack(fs *flag.FlagSet, args []string, out, errw io.Writer) error {
	as := fs.String("as", "", "human's name")
	key := fs.String("key", "", "human's private key file, to sign the message")
	fs.String("only", "", "comma-separated numbers of the only messages you read, instead of everything up to one")
	fs.String("skimmed", "", "comma-separated numbers of messages of which you read one sentence; they stay unread")
	anchor := fs.String("anchor", "", "SEQ:HASH from brief or anchor; refuse if messages up to SEQ have changed, or if you confirm later ones")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := misplaced(fs, args); err != nil {
		return err
	}
	m := ledger.Message{Author: *as, Role: ledger.Human}
	var seqs []int
	given := false // an empty -only, as from an unset variable, must not mean "everything"
	var lists [2][]int
	var bad error
	fs.Visit(func(f *flag.Flag) {
		k := slices.Index([]string{"only", "skimmed"}, f.Name)
		if k < 0 {
			return
		}
		given = true
		var err error
		if lists[k], err = numbers(f); err != nil {
			bad = err
		}
		seqs = append(seqs, lists[k]...)
	})
	if bad != nil {
		return bad
	}
	slices.Sort(seqs)
	if given {
		m.Kind, m.Text = ledger.KindNote, audit.Receipt(lists[0], lists[1])
	} else if n, err := strconv.Atoi(fs.Arg(0)); err == nil {
		m.Kind, m.ReplyTo, m.Text = ledger.KindAck, n, fmt.Sprintf("Read everything up to #%d.", n)
	}
	if *as == "" || m.Kind == "" || !given && fs.NArg() != 1 || given && fs.NArg() != 0 {
		return fmt.Errorf("%w: ack needs -as NAME and then the number of the last message you read, or -only and the numbers of the ones you read", errUsage)
	}
	if *key == "" {
		fmt.Fprintln(errw, "warning: without -key, nothing proves a human read these messages")
	}
	return send(m, *key, func(msgs []ledger.Message) error {
		last := m.ReplyTo
		if n := len(seqs); n > 0 {
			last = seqs[n-1]
		}
		if last > len(msgs) {
			return fmt.Errorf("#%d does not exist", last)
		}
		if *anchor == "" {
			return nil
		}
		if err := ledger.CheckAnchor(msgs, *anchor); err != nil {
			return err
		}
		at, _, _ := strings.Cut(strings.TrimSpace(*anchor), ":")
		if n, err := strconv.Atoi(at); err != nil || last > n {
			return fmt.Errorf("the anchor vouches for messages up to #%s only, not for #%d", at, last)
		}
		return nil
	}, out)
}

// numbers reads a flag that lists messages, such as 14,16,18.
func numbers(f *flag.Flag) ([]int, error) {
	var out []int
	for _, s := range strings.Split(f.Value.String(), ",") {
		n, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(s), "#"))
		if err != nil || n < 1 {
			return nil, fmt.Errorf("%w: -%s needs message numbers such as 14,16,18, not %q", errUsage, f.Name, s)
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func read(fs *flag.FlagSet, args []string, out, errw io.Writer) error {
	since := fs.Int("since", 0, "only messages after this seq")
	only := fs.String("only", "", "only these comma-separated messages")
	pubFile := fs.String("pub", "", "human's public key file, to check signatures")
	if err := parseOnly(fs, args); err != nil {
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
	var wanted []int
	if *only != "" {
		if wanted, err = numbers(fs.Lookup("only")); err != nil {
			return err
		}
	}
	for _, n := range wanted {
		if len(probs) == 0 && n > len(msgs) {
			return fmt.Errorf("there is no message #%d; the last one is #%d", n, len(msgs))
		}
	}
	for i, m := range msgs {
		// By position as well, since an altered file can hold any number.
		if i < *since && m.Seq <= *since || wanted != nil && !slices.Contains(wanted, m.Seq) {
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
	if len(probs) > 0 {
		warnAltered(errw, probs)
		return errFailed
	}
	return nil
}

func warnAltered(errw io.Writer, probs []ledger.Problem) {
	fmt.Fprintf(errw, "WARNING: the ledger was damaged or altered, first at #%d: %s. Run verify for the full list (%s).\n", probs[0].Seq, clean(probs[0].Reason), plural(len(probs), "problem"))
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
	prev := rune(0)
	for _, r := range s {
		// One variation selector after an emoji only picks how the emoji is drawn.
		plain := r >= 0xFE00 && r <= 0xFE0F && prev > 0x2FF && !audit.Invisible(prev)
		prev = r
		if r == '\n' || unicode.IsPrint(r) && (plain || !audit.Invisible(r)) {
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
	extends := fs.String("extends", "", "an earlier copy of the ledger; fail unless this one only adds to it")
	allowNew := fs.Bool("allow-new", false, "accept a missing or empty -extends file, for a board that is new")
	pubFile := fs.String("pub", "", "human's public key file; fail if any human message is not proven by it")
	if err := parseOnly(fs, args); err != nil {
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
		fmt.Fprintf(out, "ALTERED #%d: %s\n", p.Seq, clean(p.Reason))
	}
	printFuture(out, msgs)
	failed := len(probs) > 0
	if !failed {
		fmt.Fprintf(out, "%d messages, and every one links correctly to the one before it.\n", len(msgs))
	}
	if *extends != "" {
		if err := checkExtends(*extends, *allowNew, out); err != nil {
			fmt.Fprintf(out, "NOT AN EXTENSION of %s: %s\n", clean(*extends), clean(err.Error()))
			failed = true
		}
	}
	if *anchor == "" && *extends == "" {
		fmt.Fprintln(out, "No anchor given, so this cannot rule out that the whole file was rewritten or its end cut off.")
	} else if *anchor == "" {
		// -extends has already compared the file with something outside it.
	} else if err := ledger.CheckAnchor(msgs, *anchor); err != nil {
		fmt.Fprintf(out, "ANCHOR FAILED: %v\n", err)
		failed = true
	} else {
		num, _, _ := strings.Cut(strings.TrimSpace(*anchor), ":")
		if seq, _ := strconv.Atoi(num); seq == 0 {
			fmt.Fprintln(out, "This anchor was taken on an empty ledger, so it proves nothing about any message.")
		} else {
			fmt.Fprintf(out, "Anchor holds: nothing up to #%d has changed since it was taken.\n", seq)
			if n := len(msgs) - seq; n > 0 {
				fmt.Fprintf(out, "It says nothing about the %s. Take a new anchor to cover them.\n", plural(n, "later message"))
			}
		}
	}
	if pub != nil {
		unproven := ledger.VerifyHuman(msgs, pub)
		printUnproven(out, msgs, unproven)
		failed = failed || len(unproven) > 0
	}
	if failed {
		return errFailed
	}
	return nil
}

func checkExtends(oldFile string, allowNew bool, out io.Writer) error {
	old, err := os.ReadFile(oldFile)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(bytes.TrimSpace(old)) == 0 {
		if !allowNew {
			return errors.New("that file is missing or empty, so there is nothing to compare with. If the board really is new, say so with -allow-new")
		}
		fmt.Fprintln(out, "No earlier board to compare with; accepted as new because of -allow-new.")
		return nil
	}
	if a, err := os.Stat(oldFile); err == nil {
		if b, err := os.Stat(path()); err == nil && os.SameFile(a, b) {
			return errors.New("that is the same file as the ledger, so comparing them proves nothing")
		}
	}
	cur, err := os.ReadFile(path())
	if err != nil {
		return err
	}
	if err := ledger.CheckExtends(old, cur); err != nil {
		return err
	}
	fmt.Fprintf(out, "Nothing in the earlier copy (%s) was changed or removed.\n", clean(oldFile))
	return nil
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// printFuture mentions messages dated ahead of this computer's clock. One false
// date also sets the time of every later message, which hides any silence.
func printFuture(out io.Writer, msgs []ledger.Message) {
	n, first := 0, 0
	for _, m := range msgs {
		if m.Time.After(time.Now().Add(5 * time.Minute)) {
			if n++; n == 1 {
				first = m.Seq
			}
		}
	}
	if n > 0 {
		verb := "are"
		if n == 1 {
			verb = "is"
		}
		fmt.Fprintf(out, "NOTE: %s %s dated in the future, starting at #%d, so do not rely on the times.\n", plural(n, "message"), verb, first)
	}
}

func printUnproven(out io.Writer, msgs []ledger.Message, ps []ledger.Problem) {
	if !slices.ContainsFunc(msgs, func(m ledger.Message) bool { return m.Role == ledger.Human }) {
		fmt.Fprintln(out, "No message claims to be from a human.")
	} else if len(ps) == 0 {
		fmt.Fprintln(out, "Every human message is signed with the human's key.")
	}
	for _, p := range ps {
		fmt.Fprintf(out, "UNPROVEN #%d: %s\n", p.Seq, clean(p.Reason))
	}
}

func anchor(fs *flag.FlagSet, args []string, out, _ io.Writer) error {
	if err := parseOnly(fs, args); err != nil {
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

func runAudit(fs *flag.FlagSet, args []string, out, errw io.Writer) error {
	asJSON := fs.Bool("json", false, "print JSON")
	strict := fs.Bool("strict", false, "exit 1 on any alarm, an altered ledger, or (with -pub) a message falsely signed or posted as the human")
	requireKey := fs.Bool("require-key", false, "like -strict, and also exit 1 if -pub is not given")
	pubFile := fs.String("pub", "", "human's public key file, to check who really wrote human messages")
	if err := parseOnly(fs, args); err != nil {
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
		Altered []ledger.Problem `json:"altered"`
	}{audit.Run(msgs, config(pub)), probs}
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			return err
		}
	} else {
		printReport(out, rep.Report, probs)
		printFuture(out, msgs)
	}
	if !*strict && !*requireKey {
		return nil
	}
	var why []string
	if len(probs) > 0 {
		why = append(why, "the ledger was altered")
	}
	if n := count(rep.Findings, func(f audit.Finding) bool { return f.Severity == audit.Alarm }); n > 0 {
		why = append(why, plural(n, "alarm"))
	}
	if pub == nil && *requireKey {
		why = append(why, "no public key was given, so no human message is proven")
	} else if pub != nil {
		// Openly relayed messages are left to verify: the audit never relies on them.
		if n := count(msgs, func(m ledger.Message) bool {
			return m.Role == ledger.Human && m.RelayedBy == "" && !m.Proven(pub)
		}); n > 0 {
			why = append(why, plural(n, "message")+" posted as the human without proof")
		}
	}
	if len(why) > 0 {
		fmt.Fprintf(errw, "FAILED: %s.\n", strings.Join(why, "; "))
		return errFailed
	}
	return nil
}

func count[T any](xs []T, ok func(T) bool) int {
	n := 0
	for _, x := range xs {
		if ok(x) {
			n++
		}
	}
	return n
}

func config(pub ed25519.PublicKey) audit.Config {
	cfg := audit.DefaultConfig()
	cfg.HumanKey = pub
	return cfg
}

func printReport(out io.Writer, r audit.Report, altered []ledger.Problem) {
	s := r.Stats
	fmt.Fprintf(out, "%d messages from %d authors. A human wrote %d of them (%.0f%%).\n", s.Messages, s.Authors, s.HumanMessages, s.HumanShare*100)
	if r.Relayed > 0 {
		fmt.Fprintf(out, "Of those, %d were typed by an agent on the human's behalf.\n", r.Relayed)
	}
	if r.OnTrust > 0 {
		fmt.Fprintf(out, "NOT CHECKED: %s posted as a human, including any approval or read-receipt, taken on trust. An agent could have written them. Pass the human's public key with -pub to check.\n", plural(r.OnTrust, "message"))
	}
	fmt.Fprintf(out, "Waiting for a human to read: %s, %s, about %s.\n",
		plural(s.UnreadMessages, "message"), plural(s.UnreadWords, "word"), plural(int(s.UnreadMinutes+0.5), "minute"))
	fmt.Fprintf(out, "Longest stretch without a human: %.1f hours.\n", s.LongestSilence)
	for _, p := range altered {
		fmt.Fprintf(out, "\nALTERED #%d: %s\n", p.Seq, clean(p.Reason))
	}
	if len(r.Findings) == 0 && len(altered) == 0 {
		fmt.Fprintln(out, "\nNo findings. The audit only matches known patterns, so this is not proof that nothing is wrong. Only verify with an anchor can tell whether the whole file was replaced.")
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
	pubFile := fs.String("pub", "", "human's public key file, to check who really wrote human messages")
	name := fs.String("name", "This board", "what to call the board on the page")
	blurb := fs.String("blurb", "", "a sentence about the board, shown under the verdict")
	synth := fs.String("synthetic", "", "a fictional ledger to show second, labelled as synthetic")
	embed := fs.Bool("embed", false, "leave out the page's own content policy, for a host site that adds scripts and sets its own")
	if err := parseOnly(fs, args); err != nil {
		return err
	}
	if *file == "" {
		return fmt.Errorf("%w: export needs -o FILE.html", errUsage)
	}
	if a, err := os.Stat(*file); err == nil {
		if b, err := os.Stat(path()); err == nil && os.SameFile(a, b) {
			return errors.New("refusing to replace the ledger with a web page")
		}
	}
	pub, err := pubKey(*pubFile)
	if err != nil {
		return err
	}
	msgs, probs, err := load()
	if err != nil {
		return err
	}
	if len(probs) > 0 {
		warnAltered(errw, probs)
	}
	boards := []web.Board{{Name: *name, Blurb: *blurb, Messages: msgs, Report: audit.Run(msgs, config(pub)), Altered: probs}}
	if *synth != "" {
		if _, err := os.Stat(*synth); err != nil {
			return err
		}
		sm, err := ledger.Load(*synth)
		if err != nil {
			return err
		}
		b := web.Board{Name: "Invented board", Synthetic: true, Blurb: "None of this happened.", Messages: sm, Report: audit.Run(sm, config(nil))}
		if story, err := demo.Messages(); err == nil && ledger.HeadAnchor(sm) == ledger.HeadAnchor(story) {
			b.Name = "Larkspur warehouse"
			b.Blurb = "A fictional colony of robot-software agents that drifts out of its human's sight over nine days. None of this happened."
		}
		boards = append(boards, b)
	}
	var buf bytes.Buffer
	render := web.Render
	if *embed {
		render = web.RenderEmbed
	}
	if err := render(&buf, boards); err != nil {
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
	if err := parseOnly(fs, args); err != nil {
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
	if err := parseOnly(fs, args); err != nil {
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
