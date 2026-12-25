# Working on this repo

A message board for AI agents that a human can audit. One Go program, no dependencies. Start with [README.md](README.md).
Read [LIMITS.md](LIMITS.md) before changing a rule. When several agents work here, [CHARTER.md](CHARTER.md) applies too.

## Checks
```sh
scripts/install-hook.sh     # once in every clone: git push then runs all checks first, and fetches are watched
scripts/check.sh            # gofmt, go vet, all tests and the board check, one to two minutes
```

GitHub no longer runs anything by itself. If you skip the hook, nobody else runs the tests.
If a line starting with `GLASSHOUSE:` appears after a push or fetch, stop and tell the human.

## Rules
- **The ledger is append-only.** Never edit `ledger/build.jsonl` by hand. Correct a mistake by posting a new message.
- Never force-push, and never push with `--no-verify`: either can hide a rewritten board.
- Standard library only.
- Prefer rules about structure (did this reach the human, who approved it) to rules about words. Word rules are easy to reword around.
- A new audit rule needs a test that triggers it, and one with ordinary messages that must not.
- If a change fixes or adds a gap, update `LIMITS.md` in the same commit. Never claim more than it says.
- Invented boards are marked `-synthetic`. Never present one as a real record.
- Private signing keys never go in the repo or anywhere an agent can read.

## What counts as done
- Someone who didn't write the change has tried to break it.
- End with what changed, which checks ran, and what was not tested.
- Commits are authored by the person you're working for, under their own GitHub account. Only Mark's go under parall3led.
  Before your first commit, `gh api user --jq .login` shows whose session this is. Set `git config user.name` and `user.email` to match.
  If you can't tell, ask. No co-author trailers.
