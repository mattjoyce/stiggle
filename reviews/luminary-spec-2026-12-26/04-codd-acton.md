# Codd × Acton — logical × physical

Artifact: `SPEC.md` (Stiggle, Draft 4), plus the question "SQLite for data?". Pass: Before — design review.

## Codd — what may a caller depend on?

- 🔴 **C1. Insertion order has become part of the contract.** §10.3 places registers "in the sequence of their creation". That makes a storage artifact visible on screen. A JSON object or a Go map does not preserve it, so the layout can shuffle after a restart (§12 rule 6). Writers will also learn to post in a chosen order to steer position, which defeats §3 rule 4. If order matters it must be an explicit, stored attribute.
- 🟠 **C2. Log lines have no identity (§7).** Without a key the page cannot de-duplicate after a reconnect.
- 🟠 **C3. One fact, two homes.** Progress keeps its value and also 20 samples of that value (§5 rule 5). If events are stored, a register's current value is the newest event; keeping both needs one transaction or one derivation.
- 🟡 **C4. Group membership is parsed from the name (§4).** This is acceptable because the server stores one string and only the page splits it. Keep it that way: no server behaviour should ever branch on the group.

## Acton — what is the data, and what does it cost?

- 🟠 **N1. The spec never states the volumes.** An estimate: 10 to 30 tabs, up to 32 registers each, 500 log lines per tab. That is under 1,000 registers and about 15,000 lines, a few megabytes. Storage engine choice is not a performance question at this size.
- 🔴 **N2. The real cost is in the client, and it is per call.** `stiggle progress …` inside a loop is one process start and one HTTP request per item. Where there is one, there are many: a 100,000-item pipeline pays that 100,000 times, and on Windows process creation is slow. The spec needs a stated update rate (about once a second is plenty for a human watcher), client-side throttling, and a streaming mode that reads updates from standard input for tight loops.
- 🟠 **N3. "Write the file after a change" (§12 rule 6) scales with update rate, not with need.** On a NAS, constant small writes keep disks awake. Flush on a timer of a second or more, and keep the data on solid-state storage.
- 🟡 **N4. Fan-out to the page.** Coalesce updates per register to a few per second; the eye cannot use more.

## On SQLite

- **Codd:** yes, and for logical reasons. It gives each log line and event a key, makes order an explicit column, and lets "current registers" be defined as a query over events instead of a second copy.
- **Acton:** yes, with the costs named. Keep the in-memory state as the read path. Commit in groups on a timer, in write-ahead-log mode. Use a driver that needs no C toolchain, or the single cross-compiled binary is lost.
- **Joint:** nothing above the storage layer may depend on it: no row ids in the API, no SQL-shaped ordering leaking to the page.

## Converge

C1 and N3 are both about §12 rule 6: one rewritten JSON file is the wrong shape logically (no order, no keys) and physically (write cost tied to update rate).

## Pull apart

Codd wants the stored model normalised: events only, everything else derived. Acton wants the hot read (full state on page load, every stream update) served from memory without a query. The resolution is a location: normalised on disk, denormalised in memory, one place responsible for keeping them in step.
