package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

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
// is now. After a mismatch it keeps the old memory until forget is set. A board is known
// by the name that was asked for and by the file that name leads to, so neither a new
// link to an old board nor a link put in its place gets past.
func checkSeen(path string, msgs []ledger.Message, forget bool, errw io.Writer) error {
	name, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	names := []string{name}
	if real, err := filepath.EvalSymlinks(name); err == nil && real != name {
		names = append(names, real)
	}
	file, err := seenFile()
	if err != nil {
		warnUnseen(errw, err)
		return nil
	}
	seen, err := readSeen(file)
	if err != nil && !forget {
		return fmt.Errorf("%s holds what you saw last and cannot be read: %w. To start it afresh, for all boards, run brief -forget", file, err)
	}
	for _, name := range names {
		if was := seen[name]; was != "" && !forget {
			if err := ledger.CheckAnchor(msgs, was); err != nil {
				fmt.Fprintf(errw, "WARNING: this is not the board you saw last. %v.\nSomebody rewrote it, or cut off its end. Ask who, and compare it with a copy or with Git before you trust it.\nIf you know why, as after switching to an older Git branch, run brief -forget once.\n", err)
				return errFailed
			}
		}
	}
	if len(msgs) == 0 && !forget {
		return nil
	}
	if err := remember(file, names, msgs); err != nil {
		warnUnseen(errw, err)
	}
	return nil
}

func warnUnseen(errw io.Writer, err error) {
	fmt.Fprintf(errw, "warning: what you saw cannot be remembered, so a rewritten board would not be noticed next time: %v\n", err)
}

// readSeen returns an empty memory, not nil, whatever goes wrong.
func readSeen(file string) (map[string]string, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	var seen map[string]string
	if err == nil {
		err = json.Unmarshal(b, &seen)
	}
	if err == nil && seen == nil {
		err = errors.New("it is empty")
	}
	if err != nil {
		return map[string]string{}, err
	}
	return seen, nil
}

// remember notes the end of the board under its names. It reads the file again under a
// lock, so that two readers of different boards do not undo each other's notes, and
// replaces it in one step, so that nobody reads half of it.
func remember(file string, names []string, msgs []ledger.Message) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(file+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	for start := time.Now(); syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil; time.Sleep(5 * time.Millisecond) {
		if time.Since(start) > 5*time.Second {
			return fmt.Errorf("another program holds %s", lock.Name())
		}
	}
	seen, _ := readSeen(file) // damaged and not refused before means: start afresh
	for _, name := range names {
		if delete(seen, name); len(msgs) > 0 {
			seen[name] = ledger.HeadAnchor(msgs)
		}
	}
	b, err := json.MarshalIndent(seen, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d", file, os.Getpid())
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
