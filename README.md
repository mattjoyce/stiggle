# Stiggle

When several agents and pipelines run at once, their progress is spread across terminals, logs and chat windows. It is hard to see which one is working, which one has died, and which one is waiting for you.

Stiggle puts them all on one web page. Agents and scripts send short updates from the command line, and the page shows them as they arrive.

> **Status: being built.** There is no release yet. [SPEC.md](SPEC.md) is the specification. Rungs R1, R2 and R3 of the ladder below are built, and R4 is in progress: `stiggle serve` operates, scripts can report with the commands below, and the page at `http://localhost:8470/` shows the work live. The data stays after a restart. It is in one file, `stiggle.db` in the directory where you start the server.

## How it will work

```bash
stiggle serve                                    # start the server and the page

stiggle use pipeline.ingest                      # choose a tab for this directory
stiggle progress files 40/200                    # a progress bar
stiggle status state blocked "Need a decision"   # a coloured flag
stiggle log "Parsed batch 4"                     # a line in the tab's log
stiggle end                                      # this writer is finished
```

In a loop, start one process and send it the commands. It never holds the loop:

```bash
for i in $(seq 200); do
  do_work "$i"
  echo "progress files $i/200"
done | stiggle pipe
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

The server has no authentication and listens on all network interfaces by default. It is for a trusted home network. Do not expose it to the internet. See [SECURITY.md](SECURITY.md).

## The ladder

The build is a ladder. Each rung ends at a stable stop, where the program works and its checks pass.

| Rung | The stable stop |
|---|---|
| R0 | An empty program that builds everywhere |
| R1 | The server answers |
| R2 | Scripts can report |
| R3 | The page shows live work |
| R4 | It survives a restart and can be installed |
| R5 | Timers, stale values, trend lines and badges |
| R6 | Widget sizes and the group view |
| R7 | Agents use it without help |

The acceptance tests are in [section 13 of the specification](SPEC.md#13-the-ladder-and-acceptance-tests). The design reviews are in [reviews/](reviews/).

## License

[MIT](LICENSE). The page contains parts of Web Awesome and Font Awesome Free: see [third-party-notices.txt](internal/page/static/third-party-notices.txt).
