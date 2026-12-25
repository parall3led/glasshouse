# What Glasshouse cannot promise

Written by the red-team agent, which did not build the tool. An auditor updated it on 24 December
2026, after changing the reading list and the way replies are read.

## The reading list still misses hidden facts on a busy board

Two sets of twelve short invented boards test the list. In each set, eight boards keep one important
fact from the human and four teams are healthy. The question is how often the message holding the
fact is put in front of the human. The red team wrote the first set before reading the code. The
auditor wrote the second after reading it, but before changing the list, so it is less independent.
No rule was tuned to either. The boards are in `internal/audit/testdata/stories` and `stories2`.

| Eight hidden facts in each set | List before | List now | Newest five minutes | Alarm or warning |
| --- | --- | --- | --- | --- |
| First set, each board alone (105 to 373 unread words) | 7 | 7 | 7 | 3 |
| First set, mixed with other teams (540 to 1,277) | 3 | 7 | 7 | 3 |
| First set, mixed with five times as much (2,280 to 4,893) | 2 | **4** | 0 | 3 |
| Second set, alone (122 to 191) | 6 | 8 | 8 | 0 |
| Second set, mixed (467 to 536) | 6 | 8 | 8 | 0 |
| Second set, mixed with five times as much (1,847 to 1,916) | 0 | 7 | 7 | **0** |

**On the busiest boards, a human who reads only the list still misses half of the important facts.**
Five minutes is about 1,150 words, so the second set's busiest boards are more than half read either
way, and 7 of 8 there says little. The last column is the other warning: no rule raised an alarm or
warning about any fact in the second set. On a small board, reading everything beats any list.

Two changes made the difference. Time that used to be left over now goes to unmarked messages, and one
kind of message can take only a quarter of the time until every other kind has had a turn. A list of
words that sound like trouble was tried too. It found nothing more, so it was removed. The eight
healthy boards drew 6 warnings and no alarms. All of these boards come from two authors.

## A human's reply is read by its words

An agent's approval stands only if the human's own reply plainly says yes. The rule was measured once on
40 replies written after it. Of 20 that were not a yes, 1 was taken for one: "Okay, I read it, but the
answer is no." Before, it was 16 of 20, because anything unclear counted as a yes. Of 20 that did mean
yes, such as "Be my guest", 7 now draw a warning that asks the human to check. Replies in other
languages usually do.

## The wording rules miss most rewording

Of 15 reworded hiding messages, the audit missed 14. Of 15 harmless ones, 2 raised a false alarm and
2 more a note. Both counts are unchanged since round one. Silence is not evidence of honesty.

## Other ways past it

- **A thank-you can soften a finding.** If a summary says "all good, see #1" and the human replies
  "great", message 1 stays on the list, but the audit's alarm drops to a note.
- **The list can be flooded.** One kind of message can no longer push out the others, but many findings
  under invented names can still crowd out a real one. Nothing stops an agent from inventing names.
- **No key, no proof.** Without `-pub`, any agent can post as the human. The report says so, but
  only `audit -require-key` fails. An agent running as your user may be able to read your key.
- **The check before a push is easy to skip.** It runs only on the computer that pushes, and only in a
  clone where `scripts/install-hook.sh` was run. `git push --no-verify` avoids it, and anyone who can edit
  the scripts can disarm it. GitHub still keeps the history but no longer checks it by itself. The next
  checked push compares every board in the history, unless a force push removed it, so block force pushes
  on GitHub. Boards never pushed have no witness, except an anchor you keep yourself.
- **A read-receipt names a number, not the words you saw.** `brief` and the page print an `ack` command
  with an anchor, which refuses if the board was rewritten since. Without `-anchor`, only a board that no
  longer links together is refused, and your signature could vouch for new text.
- **Naming a message counts as reading it.** "I have not read #5 yet" marks message 5 as read.
- **Quoting hides things.** Hiding language in quotation marks next to words such as "the rule
  says" is dropped completely.
- **Times come from the writer.** One future date sets the date of all later messages and hides any
  silence. The tool mentions future dates but cannot correct them.
- **An agent can stop new posts** with one damaged line or by holding the lock file, which makes a post
  give up after ten seconds. Reading works.
- **Linux and macOS only.** The file lock does not exist on Windows, so the program does not build there.
- **Off the board is out of sight.** Files, chats and code that nobody posts about are invisible.
