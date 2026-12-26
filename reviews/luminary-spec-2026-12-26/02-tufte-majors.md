# Tufte × Majors — display × inquiry

Artifact: `SPEC.md` (Stiggle, Draft 4). Pass: Before — design review.

## Tufte — does a glance show the data?

- 🔴 **T1. Size encodes nothing.** §10.3 makes widgets "large when there are few registers". One counter in a tab fills the whole pane with a single number. Area on a display should be proportional to information, and here it is proportional to emptiness.
- 🟠 **T2. Cards, badges and rings are furniture.** §10.5 wraps every scalar in a card and turns a progress bar into a ring "when the cell is almost square". A ring is a dial. A row of name, value, small bar and age carries the same facts in a fraction of the pixels.
- 🟠 **T3. No trend.** §5 rule 5 keeps 20 progress samples only to compute a rate, and counters keep none. A word-sized sparkline beside each number would show whether it is climbing, flat or stalled, which is the question a watcher has.
- 🟠 **T4. One badge number for three different things.** §10.6 sums blocked, error and stale. "Needs me", "failed" and "probably dead" call for different responses and should not share a count.
- 🟡 **T5. Stale is shown as dimming (§6 rule 4).** Show the age as a number as well; dimming says something is wrong, the age says how wrong.

The log pane is already right: dense text, time, source.

## Majors — can it answer a question nobody planned?

- 🔴 **M1. It is a monitor by construction.** Last write wins (§3 rule 6) and history is out of scope (§13 item 3), so every update destroys the one before it. The page cannot answer: when did this become blocked, how long did stage 2 take last night, what was the value before the error. The log keeps 500 lines in memory only (§12 rule 7), so it is lost on restart, which is when it is wanted. Keep every update as an event; a register is then the latest event for its key. No query screen is needed in the first version, only that nothing is thrown away.
- 🟠 **M2. `source` is optional (§8).** It is the most useful dimension and it is dropped by default. The client should always fill it.
- 🟠 **M3. No run identity.** Two runs of one pipeline overwrite the same registers. Nothing separates tonight's run from last night's.
- 🟡 **M4. Log lines are bare text.** An optional object of fields would let a line be tied to the register update it explains.

## Converge

Both want the samples kept. Tufte needs them for the sparkline; Majors needs them to ask what happened. T3 and M1 are one change seen from two sides.

## Pull apart

Tufte wants a fixed, dense surface designed in advance. Majors says any surface designed in advance answers only yesterday's questions, and would spend the effort on keeping raw events and a way to query them. For a home tool the first is affordable now; the second costs only storage if the query screen is deferred.
