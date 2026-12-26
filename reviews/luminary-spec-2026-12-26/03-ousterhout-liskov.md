# Ousterhout × Liskov — surface × substitution

Artifact: `SPEC.md` (Stiggle, Draft 4). Pass: Before — design review.

## Ousterhout — deep or shallow?

- 🔴 **O1. `size` is a shallow interface over a complicated mechanism.** To choose a level from 0 to 4 (§8) a writer must understand §10.3: halving, longer-side splits, automatic levels, first-free-cell placement, the second pane. The interface is nearly as complex as the implementation. §10.3 also contradicts itself: cells split "across its longer side" (rule 3), so the layout depends on window shape, yet "the same registers always give the same layout" (position rule 6).
- 🟠 **O2. The skill pushes protocol up to every caller.** §11 asks each agent to fetch the tab list, ask the user, remember the answer, write it to project notes, and pass it to subagents. Most of that could live below the interface: the client can remember the tab for a working directory, so the agent only ever runs `stiggle …`.
- 🟠 **O3. Six types, six body shapes.** `text`, `status` and `counter` overlap. Each extra shape is something an agent can get wrong.
- 🟡 **O4. The 409 on a type mismatch (§5, §8) is an error that could be designed away,** for example by letting the newest type win. See the tension below.

The write side is otherwise deep: two endpoints carry the whole system.

## Liskov — what is promised?

- 🔴 **L1. Replace or merge is not stated.** A `status` update with `state` and `text`, followed by one with `state` only: is the text cleared? A `progress` update without `total`: does it keep the old total or fall back to 100? §5 says the update "replaces the value" and also gives defaults. Each type needs its preconditions, postconditions and invariants written down.
- 🔴 **L2. The largest contract is absent.** The shapes of `GET /api/state` and of stream events are not defined. Server and page are built against them.
- 🟠 **L3. The page is not substitutable.** §8 says the API contains no library names, which is the right instinct. But a level only has meaning on a page that halves a pane. A terminal view or a small screen could not honour it. Named intents (small, medium, large) would survive a different display.
- 🟠 **L4. Two clients, one contract?** §9 rule 2 says writers use the client and not HTTP, while plain HTTP remains possible. Anything the client adds (default source, timeout, tab memory) is behaviour that an HTTP caller silently lacks.
- 🟡 **L5. Unknown types.** Nothing says what an older page does with a newer register type. "Render as text" would make the type set extensible.

## Converge

Both land on `size` (O1, L3) and on the undefined update (O3, L1). The boundary is well cut in outline and unwritten in detail.

## Pull apart

Ousterhout would define errors out of existence: accept anything, never return 409, let the latest write win. Liskov would state the contract and reject what breaks it. For a system whose callers are agents that ignore error codes, forgiving is safer at runtime and strict is safer during development.
