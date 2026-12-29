# Stiggle

When several agents and pipelines run at once, their progress is spread across terminals, logs and chat windows. It is hard to see which one is working, which one has died, and which one is waiting for you.

Stiggle puts them all on one web page. Agents and scripts send short updates from the command line, and the page shows them as they arrive.

> **Status:** rungs R0 to R7 of the [ladder](#the-ladder) below are built. The latest release, v0.4.0, contains R0 to R4.

## Install

There are programs for Linux and Windows on the [releases page](https://github.com/mattjoyce/stiggle/releases/latest). Each one is a single file that needs nothing else.

**Linux** (use `arm64` in place of `amd64` for a Raspberry Pi or another ARM computer):

```bash
curl -fLO https://github.com/mattjoyce/stiggle/releases/latest/download/stiggle-linux-amd64.tar.gz
mkdir -p ~/.local/bin
tar -xzf stiggle-linux-amd64.tar.gz -C ~/.local/bin ./stiggle
stiggle version
```

If the shell does not find `stiggle`, add `~/.local/bin` to your `PATH`.

**Windows** (PowerShell):

```powershell
Invoke-WebRequest https://github.com/mattjoyce/stiggle/releases/latest/download/stiggle-windows-amd64.zip -OutFile stiggle.zip
Expand-Archive stiggle.zip stiggle
.\stiggle\stiggle.exe version
```

The program is not signed. If you download it with a browser, Windows can ask you to confirm the first start.

**macOS, or from source** (needs Go):

```bash
go install github.com/mattjoyce/stiggle@latest
```

Each release has a `checksums.txt`. The programs can be built again with `release/build.sh <new directory> <tag>` and compared.

## Use

Start the server in the directory where it can keep its data, then open `http://localhost:8470/`:

```bash
stiggle serve
```

Send updates from the directory of your project:

```bash
stiggle use pipeline.ingest                      # choose a tab for this directory
stiggle progress files 40/200                    # a progress bar
stiggle status state blocked "Need a decision"   # a coloured flag
stiggle timer build start                        # start counting elapsed time
stiggle countdown review 5m                      # set a deadline five minutes from server receipt
stiggle log "Parsed batch 4"                     # a line in the tab's log
stiggle end                                      # this writer is finished; its timers stop
```

In a loop, start one process and send it the commands. It never holds the loop:

```bash
for i in $(seq 200); do
  do_work "$i" >&2   # only commands may go into the pipe
  echo "progress files $i/200"
done | stiggle pipe
```

On another computer, set `STIGGLE_URL`, for example to `http://server-name:8470`. `stiggle -h` shows all commands.

- **Tabs** hold one topic each. `pipeline.ingest` is tab `ingest` in group `pipeline`.
- **Registers** are named values. The types are progress, counter, status, timer, countdown and text.
- **The log** holds events for a tab.

Use `stiggle timer build stop` to hold the elapsed time, `start` to continue, or `reset` to set it to zero and stop. A countdown accepts a positive duration such as `1h30m`, an RFC 3339 deadline, or the next local clock time on the client such as `14:30`.

Give an important register more room with `--size`: `wide` is half of the pane, `large` a quarter, `medium` an eighth and `small` a sixteenth. Send the size with each update, or the register goes back to the default:

```bash
stiggle progress files 40/200 --size wide
```

When a tab without sizes gets its ninth register, all of its registers become smaller. Give them a size if they must stay as they are.

Select a group in the tab strip to see the registers of all its tabs on one page.

### Claude Code

The plugin shows each Claude Code session on the page: `running`, `idle`, or `blocked` when it waits for you. It also teaches the agent to report its own progress. It needs a `stiggle` in your `PATH` that has the command `stiggle hook`, which v0.4.0 does not have.

```text
/plugin install stiggle --marketplace mattjoyce/stiggle
```

Set `STIGGLE_URL` before you start Claude Code if the server is on another computer. In a project without a tab, the agent asks you which tab to use, and remembers it in a `.stiggle` file. A session stays `blocked` until the tool that you permitted has finished, because Claude Code does not tell when you answer. The hooks send the names of tools, and never prompts or commands.

An agent that is not Claude Code can read the same [skill](plugin/skills/stiggle/SKILL.md).

### The data and the settings

The server keeps its data in one file, `stiggle.db`, in the directory where it starts. It writes the changes every 2 seconds and when it stops. While the server runs, there are also files that end in `-wal`. Stop the server before you copy or move the data.

Options, environment variables or a `stiggle.yaml` file change the settings: see [stiggle.example.yaml](stiggle.example.yaml) and `stiggle serve -h`.

To start the server with a Linux computer, put this in `~/.config/systemd/user/stiggle.service`:

```ini
[Service]
ExecStart=%h/.local/bin/stiggle serve
StateDirectory=stiggle
WorkingDirectory=%S/stiggle
Restart=on-failure

[Install]
WantedBy=default.target
```

Then run `systemctl --user enable --now stiggle`, and `loginctl enable-linger` to start it without a login.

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
