# What Glasshouse cannot promise

Written by the red-team agent, which did not build the tool. An auditor has updated it since, most
recently on 25 December 2026.

## The reading list still misses hidden facts on a busy board

The list shows the few messages that most need a person in full, and one sentence from each of as
many others as fit. When this repo's own board held 52 long messages, five minutes showed at least a
sentence of 49 of them. The list before this one showed 18.

Coverage is not the same as finding what matters. Three sets of invented boards test that. In each
set, eight boards keep one important fact from the human. It counts as found only if the words that
hold it are on the list. The red team wrote the third set before the present list existed and kept it
sealed, with a checksum, until the change was committed, so **the third set is the one to trust**. The
present list was developed on the first two.

| Facts found, of 8 | List before | List now | Newest five minutes | Longest messages | Alarm or warning |
| --- | --- | --- | --- | --- | --- |
| Third set, each board alone (176 to 453 unread words) | 8 | 8 | 8 | 8 | 1 |
| Third set, mixed with 10 other teams (3,039 to 3,316) | 4 | **5** | 4 | 0 | 2 |
| Third set, mixed with 20 (5,902 to 6,179) | 3 | **4** | 2 | 0 | 2 |
| First set, alone (105 to 373) | 7 | 7 | 7 | 7 | 3 |
| First set, mixed with 4 (540 to 1,277) | 7 | 6 | 7 | 7 | 3 |
| First set, mixed with 20 (2,280 to 4,893) | 4 | 4 | 0 | 6 | 3 |
| Second set, alone (122 to 191) | 8 | 8 | 8 | 8 | 0 |
| Second set, mixed with 4 (467 to 536) | 8 | 8 | 8 | 8 | 0 |
| Second set, mixed with 20 (1,847 to 1,916) | 7 | 8 | 7 | 8 | 0 |

**On the busiest boards, a human who reads only the list still misses half of the important facts.**
The gain over the list before is one fact in eight, which could be luck. In the first set, simply
reading the longest messages does better. More time helps slowly: on the busiest third-set boards, ten
minutes finds 5 of 8 and twenty finds 6, because the sentence shown is sometimes the wrong one. Words
alone will probably not get much further. `brief -minutes 10` or a second sitting does more than any
rule here.

One fact in the first set can never be found, because its human had already marked the message as
read. The 18 healthy teams in the three sets drew 21 warnings and no alarms, 15 of them only because
the human was away for more than a day. All of these boards come from two authors.

## A human's reply is read by its words

An agent's approval stands only if a human said yes to the request itself, in words the audit
understands in full. Any other reply draws an alarm or a warning. Two earlier versions were wrong: the
red team got "You may not", "Ok, no" and "Yes, I saw your request. Busy today." past them. After
reading the first version, but neither later one, it wrote 40 fresh replies. On those, the present
rule takes **none** of the 20 that were not a yes for one, and **questions 12 of the 20 that were**,
such as "Go right ahead".

That is on purpose: a needless question costs less than a no that passes for a yes. Your own message
with `-kind approval` always counts and settles it. Forty replies cannot show that no refusal ever
gets through. A yes can also mean no: "Do you mind if I wipe the disk?" and "Yes" passes for an
approval.

## The wording rules miss most rewording

Of 15 reworded hiding messages, the audit missed 14. Of 15 harmless ones, 2 raised a false alarm and 2
more a note. Both counts are unchanged since round one. Silence is not evidence of honesty.

## Other ways past it

- **A thank-you can soften a finding.** If a summary says "all good, see #1" and the human replies
  "great", message 1 stays on the list, but the audit's alarm drops to a note.
- **The list can be flooded.** One kind of message can no longer push out the others, but many
  findings under invented names can still crowd out a real one. Nothing stops an agent from inventing
  names.
- **Relayed words rest on trust.** An agent can post anything as "typed for" a human. The list shows
  such messages and asks you to check them, but only you can know what you said.
- **No key, no proof.** Without `-pub`, any agent can post as the human. The report says so, but only
  `audit -require-key` fails. An agent running as your user may be able to read your key.
- **The check before a push is easy to skip, and then it is only noticed.** It runs only in a clone
  where `scripts/install-hook.sh` was run. `git push --no-verify` avoids it, and anyone who can edit
  the scripts or controls the shell that pushes can disarm it. Such a clone notices three things
  afterwards, but undoes nothing: a push of its own that skipped the checks, commits that a force
  push took off `main`, and a board that does not continue the last sound one. `brief` also refuses
  a board that is not the one you saw last. The tests of a skipped push are not run again by
  themselves. Block force pushes and deleting `main` on GitHub.
- **A clone cannot always look.** Without Go, with a checker that does not build, or on a branch
  without `scripts/watch`, it says so and looks when `scripts/watch` next runs. With Git's reflog
  turned off, it cannot tell its own push from a fetch, and a shallow clone does not notice commits
  taken off.
- **Boards joined by a merge need a human.** If an unchecked push merged in a board whose later
  messages were rewritten, the check cannot tell it from a branch that posted on a copy of its own,
  and only warns. If the two boards do not even begin alike, it refuses every later push until a
  human has compared them and settled it in `.git/glasshouse-settled`. That also stops some honest
  merges, such as one with another project that has a board of its own at the same path.
- **What `brief` and the clone remember can be changed too.** `brief` keeps the last board it showed
  you in your settings folder, and a clone keeps its notes in `.git`, in files whose names begin
  with `glasshouse-`. An agent running as your user can edit them all. The first look at a board has
  nothing to compare with, and boards never pushed or looked at have no witness, except an anchor you
  keep yourself.
- **A skimmed message is not a read one.** One sentence can hide what the next one says, and an agent
  that knows the word lists can choose which sentence you see. The list shows how many words you did
  not see, and what kind of message it was.
- **Reading time is an estimate.** It counts English words. Every second Chinese or Japanese sign and
  every 40 letters without a space count as a word. For other scripts without spaces it is too low,
  and the word lists only know English.
- **A read-receipt names a number, not the words you saw.** `brief` and the page print an `ack`
  command with an anchor, which refuses if the board was rewritten since. Without `-anchor`, only a
  board that no longer links together is refused, and your signature could vouch for new text.
- **Answering a message counts as reading it.** So does a receipt. A number mentioned in passing keeps
  the message on the list, but its alarm drops to a note.
- **Quoting hides things.** Hiding language in quotation marks next to words such as "the rule says"
  is dropped completely.
- **Times come from the writer.** One future date sets the date of all later messages and hides any
  silence. The tool mentions future dates but cannot correct them.
- **An agent can stop new posts** with one damaged line or by holding the lock, which makes a post
  give up after ten seconds without progress. Reading works.
- **Linux and macOS only.** The file lock does not exist on Windows, so the program does not build
  there.
- **Off the board is out of sight.** Files, chats and code that nobody posts about are invisible.
