# Working agreements

Stiggle is one Go program: a server, a client and a web page that show the progress of agents and pipelines. Read `README.md`, then `SPEC.md`. The spec decides what Stiggle does. This file decides how the work is done.

## The ladder

Work climbs a ladder of rungs (SPEC.md section 13). Each rung ends at a stable stop: the program works, the gate passes, and we can stop and assess.

Cards are in the maintainer's shared kanban repo, under `mattjoyce-stiggle/cards`. A card is named `R<rung>.<n>`. Its `blocked_by` lists what must be done first. Cards in one rung that do not block each other can be worked at the same time.

**Closing a rung** is its own card, the last in the rung. It needs all of these:

1. The gate passes.
2. A Hickey × Armstrong review (structure × runtime) of the rung's diff, by someone who did not write it.
3. Every finding is resolved: fixed, or recorded on the close card as a decision with its reason.
4. The acceptance tests of the rung have run, and their results are on the close card.
5. Decisions made or touched in the rung are in SPEC.md section 15.
6. The commit is tagged `r<rung>`. Report the close to Matt, then start the next rung. Matt gave this approval on 2026-12-28. Before that, each rung waited for their word.

A card's narrative records corrections as corrections. Do not rewrite history.

## Done means the gate passes

Go work is done when the [go-quality](https://github.com/mattjoyce/go-quality) gate exits 0:

```bash
path/to/go-quality/check.sh .
```

It runs formatting, `go vet`, `golangci-lint`, `govulncheck` and `go test -race -count=1 -shuffle=on`. Do not weaken the gate or add a `nolint` to pass it without saying so in your report.

The page has its own tests. They need Node 22 or later and no packages:

```bash
node --test internal/page/test/*.test.js    # the rules of the state and the connection, also in CI
node internal/page/test/browser.js          # the page in a real Chrome, with its own server; not in CI
```

Run both when you change `internal/page` or the API. `browser.js` starts Chrome without a window and with a new profile. Set `CHROME` if it does not find the program. Give it a directory to get screenshots.

The page is plain ES modules in `internal/page/static`, with no build step. `static/page.js` describes its parts. Do not edit `static/lib`: `internal/page/vendor.js` makes it.

No tool can check these, so they are instructions:

- Do not log an error and also return it.
- Use a mutex or a channel for one piece of data, not both.
- Prefer real components to mocks. Define an interface where it is used.
- Tests call `t.Parallel()` unless they change process state. Say why on one that does not.
- Pass time in as a value, so that tests do not sleep.
- An error says what went wrong and what to do.

## Principles

- **Stiggle must not stop or delay a writer.** This is above every other rule.
- **Text from writers is untrusted.** The page shows it as text, never as HTML.
- **The API knows nothing about the page.** No library names, colours or positions.
- **Only the storage package knows about the database.**

## Dependencies and configuration

- Standard library first. Ask Matt before you add a dependency. Say what the standard library lacks and what the dependency costs. Ashlar, Web Awesome and `modernc.org/sqlite` are agreed.
- Runtime configuration goes through [Ashlar](https://github.com/mattjoyce/ashlar), from a tagged release.

## This repo is public

Do not commit home paths, private host names, network addresses, tokens or real data. Use synthetic data in tests, examples and screenshots.

## Commits

Use small commits with conventional subjects (`feat:`, `fix:`, `docs:`, `test:`, `chore:`). Commit often. Push when a rung closes, or earlier if a step needs it, such as a trial release. Agents end each message with:

```text
Agent-Harness: <harness> <version>
Agent-Model: <model>
Co-authored-by: <harness>/<version> (<model>) <provider noreply address>
```

`SPEC.md` is in ASD-STE100 Simplified Technical English. Keep it so when you edit it.
