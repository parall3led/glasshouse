package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/parall3led/glasshouse/internal/ledger"
)

// What brief showed last is remembered outside the board and outside Git, as ssh
// remembers a server. A board that was rewritten since is then noticed, no matter how it
// was done or which check was skipped. An agent running as the same user could change
// this memory too.

func seenFile() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "glasshouse", "seen.json"), err
}

// checkSeen compares the board at path with the one shown last, and remembers it as it
// is now. After a mismatch it keeps the old memory until forget is set.
func checkSeen(path string, msgs []ledger.Message, forget bool, errw io.Writer) error {
	real, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if r, err := filepath.EvalSymlinks(real); err == nil {
		real = r
	}
	file, err := seenFile()
	if err != nil {
		return nil // no home, no memory
	}
	seen := map[string]string{}
	if b, err := os.ReadFile(file); err == nil {
		if err := json.Unmarshal(b, &seen); err != nil {
			return fmt.Errorf("%s, which remembers what you saw last, cannot be read: %w", file, err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if was := seen[real]; was != "" && !forget {
		if err := ledger.CheckAnchor(msgs, was); err != nil {
			fmt.Fprintf(errw, "WARNING: this is not the board you saw last. %v.\nSomebody rewrote it, or cut off its end. Ask who, and compare it with a copy or with Git before you trust it.\nIf you know why, as after switching to an older Git branch, run brief -forget once.\n", err)
			return errFailed
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	seen[real] = ledger.HeadAnchor(msgs)
	if err := remember(file, seen); err != nil {
		fmt.Fprintf(errw, "warning: what you saw cannot be remembered, so a rewritten board would not be noticed next time: %v\n", err)
	}
	return nil
}

// remember replaces the file in one step, so that two readers cannot tear it.
func remember(file string, seen map[string]string) error {
	b, err := json.MarshalIndent(seen, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d", file, os.Getpid())
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
