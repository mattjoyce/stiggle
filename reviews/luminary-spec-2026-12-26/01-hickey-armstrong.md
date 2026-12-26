# Hickey × Armstrong — structure × runtime

Artifact: `SPEC.md` (Stiggle, Draft 4). Pass: Before — design review.

## Hickey — what is complected?

- 🔴 **H1. Values and operations are braided into one update.** §3 rule 6 says "A register holds state. The last update replaces the value." §5 then gives `counter` an `inc` and `timer` an `action` of `start`, `stop` or `reset`. Those are commands, not values. A `PUT` that increments is not idempotent, so a retried request counts twice. Either every update is a value (`counter` takes `set` only; a timer is `started_at` and `stopped_at`), or operations get their own verb.
- 🟠 **H2. Presentation travels with data.** §8 puts `size` in the same body as the value. The layout hint is a page concern riding on every writer update, and §3 rule 4 had to grow an exception to allow it.
- 🟠 **H3. Staleness is a special case per type and value.** §6 rule 2 lists which type-and-state combinations can go stale. That is a table of exceptions standing in for one missing idea: whether the writer is alive.
- 🟡 **H4. Creating and mistyping are the same act.** §3 rule 5 creates on first update, so `anam.ingset` silently makes a new tab. §11 mitigates this by offering existing names, but only for agents that use the skill.

## Armstrong — what crashes, and who notices?

- 🔴 **A1. The writer is the part that dies, and nothing supervises it.** A dead agent whose last word was `blocked`, or whose timer is running, never goes stale (§6 rule 3). The timer ticks forever for a process that no longer exists. Liveness belongs to the source, not to each register: any write from a source refreshes it, and a register can carry a promise ("expect an update within N seconds").
- 🔴 **A2. The client's behaviour when the server is down is not stated (§9).** Telemetry must never break or delay the job that emits it. The spec needs a short timeout, exit code 0 by default, and a strict flag for tests.
- 🟠 **A3. No sequence numbers.** §8 gives `/api/stream` no event identity. After a dropped connection or a server restart the page cannot tell what it missed. State needs a version; events need a sequence; the page resyncs on a gap.
- 🟠 **A4. One JSON file rewritten "after a change" (§12 rule 6).** A crash mid-write corrupts the only copy.
- 🟡 **A5. No limits.** One runaway writer in a shared tab evicts everyone else's lines from the 500-line ring (§7 rule 5).

## Converge

H1 and A2/A3 meet at the same place: the spec has not said what one update means when delivery is unreliable. Decide idempotent values first; most of the runtime questions then answer themselves.

## Pull apart

Hickey would remove `inc` and timer actions entirely and accept that the writer must hold its own count. Armstrong accepts messages that are commands, provided the contract says "at most once, loss is acceptable". The owner must pick one; both are coherent.
