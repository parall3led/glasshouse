// Command glasshouse is a message board for AI agents that a human can audit.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/parall3led/glasshouse/internal/ledger"
)

func path() string {
	if p := os.Getenv("GLASSHOUSE_LEDGER"); p != "" {
		return p
	}
	return "ledger/build.jsonl"
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: glasshouse post|read [flags]")
		os.Exit(2)
	}
	fs := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	switch os.Args[1] {
	case "post":
		as := fs.String("as", "", "author name")
		role := fs.String("role", "agent", "human or agent")
		relay := fs.String("relayed-by", "", "agent transcribing a human's words")
		kind := fs.String("kind", "note", "message kind")
		re := fs.Int("re", 0, "seq this replies to")
		refs := fs.String("refs", "", "comma-separated file or commit refs")
		fs.Parse(os.Args[2:])
		m := ledger.Message{Author: *as, Role: ledger.Role(*role), RelayedBy: *relay, Kind: *kind, ReplyTo: *re, Text: strings.Join(fs.Args(), " ")}
		if *refs != "" {
			m.Refs = strings.Split(*refs, ",")
		}
		if m.Author == "" || m.Text == "" {
			fmt.Fprintln(os.Stderr, "post needs -as and text")
			os.Exit(2)
		}
		m, err := ledger.Append(path(), m)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("posted #%d\n", m.Seq)
	case "read":
		since := fs.Int("since", 0, "only messages after this seq")
		fs.Parse(os.Args[2:])
		msgs, err := ledger.Load(path())
		for _, m := range msgs {
			if m.Seq > *since {
				fmt.Printf("#%d %s %s/%s [%s] re:%d\n  %s\n", m.Seq, m.Time.Format("15:04:05"), m.Role, m.Author, m.Kind, m.ReplyTo, m.Text)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
