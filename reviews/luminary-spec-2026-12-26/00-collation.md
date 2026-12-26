# Luminary panel — Stiggle SPEC.md (Draft 4)

Date: 2026-12-26. Stage: Before — design review.

Four pairs were applied to the spec, each on a distinct axis: Hickey × Armstrong (structure × runtime, the default), Tufte × Majors (display × inquiry, because the subject is a console), Ousterhout × Liskov (surface × substitution, for the API and skill boundary), and Codd × Acton (logical × physical, for the storage question). The question judged: is this spec ready to build from?

Method note: the workflow asks for one independent agent per pair. These four passes were run by one reviewer in sequence, so the lenses were not blind to each other. Treat convergence as somewhat weaker evidence than a true fan-out would give.

## Verdict table

| Pair | Axis | One-line verdict |
|---|---|---|
| **Hickey × Armstrong** | structure × runtime | Updates mix values with commands, and nothing notices when a writer dies. |
| **Tufte × Majors** | display × inquiry | Widget area is spent on emptiness, and every update destroys the history a watcher would ask about. |
| **Ousterhout × Liskov** | surface × substitution | Two endpoints is a deep interface; `size` and the unwritten update contract are where it turns shallow. |
| **Codd × Acton** | logical × physical | Creation order has leaked into the contract; SQLite is right, for keys and order more than for speed. |

## The shared meta-finding

**The spec defines the nouns well and leaves the verb undefined.** Tabs, registers, widgets and panes are specified. What one update means is not: whether it is a value or a command (Hickey), whether it replaces or merges (Liskov), whether the previous value survives anywhere (Majors), and whether the order of updates is something callers may rely on (Codd). All four lenses reached §3 rule 6 and §5 from different directions.

## Where the pairs converge

- **C1 🔴 Define the update.** Found by Hickey (H1), Liskov (L1, L2), Armstrong (A3), Codd (C2). *Unified fix:* in §5, state for each type whether an update replaces or merges, and its pre- and postconditions. Make updates idempotent values where possible. In §8, define the state and stream shapes, with a sequence number on every event and an id on every log line.
- **C2 🔴 The halving layout is the weakest section.** Found by Ousterhout (O1), Liskov (L3), Tufte (T1), Hickey (H2), Codd (C1). Five findings from four pairs on §10.3 and the `size` field. *Unified fix:* build the first version with a plain dense grid. If halving stays, replace numeric levels with named sizes, store an explicit order, fix the longer-side contradiction, and cap the largest automatic size.
- **C3 🔴 Model the writer's liveness.** Found by Armstrong (A1), Hickey (H3), Majors (M2), Tufte (T5). *Unified fix:* make `source` mandatory from the client; track last-seen per source; let a register carry an expected update interval; replace the per-type stale table in §6 with that one rule; show age as a number.
- **C4 🟠 Keep the samples.** Found by Tufte (T3), Majors (M1), Codd (C3). *Unified fix:* store each update as an event; derive current value, rate and sparkline from events.
- **C5 🟠 Replace the single JSON file.** Found by Armstrong (A4), Codd (C1), Acton (N3). *Unified fix:* SQLite in write-ahead-log mode behind an in-memory read path, grouped commits on a timer, a driver with no C dependency.

## The genuine cross-pair tensions

- **T1. Keep history, or keep the scope?** Majors: last-write-wins makes this a monitor, so keep every event. Hickey, and §13 item 3: history is out of scope and each feature is a braid. *Majors' pole buys* answers to unplanned questions and costs a table plus a retention rule. *Hickey's pole buys* a smaller system and costs the ability to ask "when" about anything. A middle position exists (store events, build no screen for them), but it is still a decision to hold data the spec says it does not want.
- **T2. Strict or forgiving API?** Liskov: state the contract and reject violations (400, 409). Armstrong and Ousterhout: telemetry must never fail the job, so design the errors away. *Strict buys* early detection while building agents and costs silent data loss when agents ignore error codes. *Forgiving buys* robustness at runtime and costs registers that quietly change type.
- **T3. Normalised or laid out for the read?** Codd: events only, everything derived. Acton: serve the hot read from memory. Both are right; the answer is a location (normalised on disk, denormalised in memory), and the spec must name the one component that keeps them in step.

## Single-lens signals

- **Hickey × Armstrong:** the client's behaviour when the server is down is unspecified (A2). A status board must not be able to stall a pipeline.
- **Tufte × Majors:** one badge count merges blocked, failed and stale, which call for three different responses (T4).
- **Ousterhout × Liskov:** the skill makes every agent carry protocol the client could hide, such as remembering the tab for a working directory (O2).
- **Codd × Acton:** the dominant cost is one process start per update in a tight loop; the spec needs a rate, a throttle and a streaming mode (N2).

## Build verdict

**Hold for one more draft, then ship in stages.** The model is sound and nothing found requires a redesign. The gate is:

1. Define update semantics per type, and the state and stream shapes (C1).
2. State the client failure contract (A2) and the update-rate guidance (N2).
3. Replace the stale table with source liveness (C3).
4. Decide T1 and T2.
5. Move the halving layout out of the first build stage (C2).
6. Specify SQLite as the store, with the conditions in C5.
