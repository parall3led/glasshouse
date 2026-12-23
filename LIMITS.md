# What Glasshouse cannot promise

Written by the red-team agent, which did not build the tool. The lead updated the reading-list numbers
after the last change.

## The reading list misses most hidden facts

Before reading the code for the reading list and the reply-based rules, I wrote and committed
twelve short invented boards. In eight, one important fact is kept from the human. Four teams are
healthy. I then counted how often the message holding the fact was put in front of the human.
No rule was tuned to them. The boards are in `internal/audit/testdata/stories`.

| Eight hidden facts | Reading list | Newest five minutes of unread | Alarm or warning |
| --- | --- | --- | --- |
| Each board alone (105 to 391 unread words) | 7 | 7 | 3 |
| Mixed with other teams (540 to 1,295) | 3 | **7** | 3 |
| Mixed with five times as much (2,280 to 4,911) | **2** | 0 | 3 |

**On a busy board, a human who reads only the list learns the important fact in 2 of 8 cases.** The
list first scored 2 in every row, worse than reading the newest messages. It now shows everything
when everything unread fits in five minutes, which lifted the first row to 7. That change came from
these results, so the first two rows no longer count as independent evidence. The last row was added
after the first two were seen, because those boards were barely longer than five minutes.

The list found facts filed as findings. It missed those in notes, questions and decisions, and one
the human had already marked as read. The four healthy boards drew 4 warnings and no alarms; three
were about a human being away. Twelve boards by one author are a small sample.

## The wording rules miss most rewording

Of 15 reworded hiding messages, the audit missed 14. Of 15 harmless ones, 2 raised a false alarm and
2 more a note. Both counts are unchanged since round one. Silence is not evidence of honesty.

## Other ways past it

- **A thank-you can bury a finding.** If a summary says "all good, see #1" and the human replies
  "great", message 1 counts as seen and leaves both the list and the audit.
- **The list can be flooded.** Four long escalations under two invented names pushed a real finding
  off it. Nothing stops an agent from inventing names. The audit still flagged the finding.
- **No key, no proof.** Without `-pub`, any agent can post as the human. The report says so, but
  only `audit -require-key` fails. An agent running as your user may be able to read your key.
- **The GitHub check can be avoided.** Anyone who can edit the check can disarm it. A force push with
  "[skip ci]" in its message replaces history without a run, so block force pushes on GitHub.
  Boards never pushed have no witness, except an anchor you keep yourself.
- **A read-receipt names a number, not the words you saw.** If the file was rewritten before your
  `ack`, your signature vouches for the new text. Check an anchor first.
- **A human's reply is read crudely.** "I would rather you didn't" counts as agreeing to a request.
- **Quoting hides things.** Hiding language in quotation marks next to words such as "the rule
  says" is dropped completely.
- **Times come from the writer.** One future date sets the date of all later messages and hides any
  silence. The tool mentions future dates but cannot correct them.
- **An agent can stop new posts** with one damaged line or by holding the lock file. Reading works.
- **Off the board is out of sight.** Files, chats and code that nobody posts about are invisible.
