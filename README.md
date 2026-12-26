# Stiggle

When several agents and pipelines run at once, their progress is spread across terminals, logs and chat windows. It is hard to see which one is working, which one has died, and which one is waiting for you.

Stiggle puts them all on one web page. Agents and scripts send short updates from the command line, and the page shows them as they arrive.

> **Status: design stage.** There is no code to install yet. [SPEC.md](SPEC.md) is the specification, and stage 1 is next. The commands below show the planned interface.

## How it will work

```bash
stiggle serve                                    # start the server and the page

stiggle use pipeline.ingest                      # choose a tab for this directory
stiggle progress files 40/200                    # a progress bar
stiggle status state blocked "Need a decision"   # a coloured flag
stiggle log "Parsed batch 4"                     # a line in the tab's log
stiggle end                                      # this writer is finished
```

- **Tabs** hold one topic each. `pipeline.ingest` is tab `ingest` in group `pipeline`.
- **Registers** are named values: progress, counter, status, timer, countdown or text. Each one is a widget on the page.
- **The log** holds events for a tab.
- **Stale values are marked.** If a writer goes silent without saying it has finished, its values are dimmed and show their age.

## Design choices

- **It must not stop or delay a writer.** If the server is down, the client gives up within a second and still exits with code 0.
- **The API is tolerant.** It accepts what it can understand and replies with a warning that says how to correct the next update.
- **The page is read-only for agents' work.** It shows progress and does not send commands to agents.
- **It is one Go program.** The server, client, page and widget library are in a single file, and the page loads nothing from the internet.

## Security

The planned server has no authentication and listens on all network interfaces by default. It is for a trusted home network. Do not expose it to the internet. See [SECURITY.md](SECURITY.md).

## Build stages

| Stage | Contents |
|---|---|
| 1 | Server, client, log and basic widgets |
| 2 | Timers, stale values, badges and trend lines |
| 3 | Widget sizes and group view |
| 4 | Agent skill and hooks |

The acceptance tests for each stage are in [section 13 of the specification](SPEC.md#13-build-stages-and-acceptance-tests). The design reviews are in [reviews/](reviews/).

## License

[MIT](LICENSE)
