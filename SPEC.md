# Stiggle: Specification (Draft 6)

Status: ready for build. Language: ASD-STE100 Simplified Technical English.
The name of the system is Stiggle. The name of the program is `stiggle`.
This draft includes the results of the luminary panel review of 2026-12-26 (refer to `reviews/luminary-spec-2026-12-26/`).
It also includes decisions 9 to 35 of 2026-12-27 (refer to section 15).

## 1. Purpose

Stiggle shows the progress of agents and pipelines on one web page.
Agents and scripts send updates to a server.
The page shows the updates immediately.
The user only reads the page. The user does not send commands to agents through Stiggle.

## 2. Definitions

| Term | Definition |
|---|---|
| Server | The part of the program that receives updates and supplies the page. |
| Client | The part of the program that sends updates to the server. |
| Page | The single web page that shows all data. |
| Writer | An agent or a script that sends updates. |
| Source | A short name that identifies one writer. |
| Tab | A named topic. A tab contains one register pane and one log pane. |
| Group | A set of tabs that have the same name before the first dot. |
| Register | A named value in a tab. |
| Widget | The item on the page that shows one register. |
| Log line | One line of text that a writer adds to the log of a tab. |
| Silent | The condition of a source that sent no update in the stale time. |
| Stale | The condition of a register whose source is silent. |

## 3. Design rules

1. There is one server and one page for all projects and topics.
2. The page has a maximum of two tab levels: group and tab.
3. Each tab has only two panes: the register pane and the log pane.
4. A writer can give the size of a register. A writer cannot give its position.
5. The server creates a tab or a register when it gets the first update for it.
6. A register holds only its current value. Stiggle does not keep a history of values.
7. The log holds events. Each log line is added to the end.
8. Stiggle must not stop or delay the work of a writer.
9. The API is tolerant. It accepts an update when it can understand it, and it tells the writer how to correct it.

## 4. Names

### 4.1 Tab names

1. A tab name can contain lowercase letters, digits, hyphens and dots.
2. The maximum length is 64 characters.
3. The server stores each tab name as one string. No server function uses the group.
4. The page divides the name at the first dot only. The text before the dot is the group. The text after the dot is the tab.
5. Example: `a.b.c` is tab `b.c` in group `a`.
6. A name without a dot is a tab without a group.
7. If tab `a` and tab `a.b` exist, the page shows tab `a` as the first tab in group `a`.

### 4.2 Register names and source names

1. A register name or a source name can contain lowercase letters, digits and hyphens.
2. The maximum length is 64 characters.
3. A register name is unique in its tab.

### 4.3 Correction of names

1. The server changes uppercase letters to lowercase letters.
2. The server changes spaces and underscores to hyphens.
3. The server removes other characters that are not permitted.
4. The server cuts a name that has more than 64 characters.
5. The server removes dots and hyphens at the start and at the end of a name, after it cuts the name.
6. The server puts a warning in the reply when it changes a name.
7. If the name is empty after the correction, the server rejects the update.

## 5. Registers

### 5.1 General rules

1. A register has a name, a type, a value, a source, a sequence number and the time of its last update.
2. The sequence number shows the order of creation. The server stores it. It does not change.
3. An update replaces the full value. A `counter` update with `inc` and a `timer` update can use the previous value. An optional field that is not in the update gets its default.
4. The same update two times in sequence gives the same value. The exceptions are `counter` with `inc` and `countdown` with `seconds`.
5. If an update has a different type from the existing register, the new type replaces the old type. The server puts a warning in the reply.
6. If the type is not known, the server stores the register as type `text`. The value is the body of the update, written as text. The server puts a warning in the reply.
7. The server sets the time of an update. It uses its clock to count elapsed time and to calculate a deadline from a duration.

### 5.2 Types

| Type | Fields in the update | Default | Rules |
|---|---|---|---|
| `progress` | `value` (necessary), `total` | `total`: 100 | The server limits `value` to the range 0 to `total`. |
| `counter` | `set` or `inc` | `inc`: 1 | `inc` on a register that does not exist starts from 0. |
| `status` | `state` (necessary), `text` | `text`: empty | Permitted states: `idle`, `running`, `ok`, `warn`, `error`, `blocked`. |
| `timer` | `action` (necessary) | | `start` continues the count from the elapsed time. `stop` holds the elapsed time. `reset` sets the elapsed time to zero and stops the timer. |
| `countdown` | `deadline` or `seconds` (one is necessary) | | `deadline` is an RFC 3339 time. The server adds `seconds` to the time it gets the update. |
| `text` | `value` (necessary) | | Maximum 500 characters. |

1. The state `blocked` means that the writer waits for the user.
2. An update with `inc` can be lost or sent two times. This is permitted. The client does not send an update again.
3. The page calculates the display of timers and countdowns. A writer does not send an update for each second.
4. The server changes a `state`, a `size` and a `level` to lowercase letters and puts a warning in the reply. If a `state` is then not a permitted state, the server rejects the update and the error gives the permitted states. The register does not change.
5. An unknown `size` is ignored and an unknown `level` becomes `info`. The server puts a warning in the reply.
6. A `total` of 0 is permitted. The value is then 0 and the page shows no percentage. A `total` below 0 becomes 0 and the server puts a warning in the reply.
7. If a `counter` update has `set` and `inc`, the server uses `set` and puts a warning in the reply.
8. If a number is sent as text, for example `"40"`, the server uses the number and puts a warning in the reply. The server rejects a result that is too large for a number. It also rejects an update in which a number field is present but is not a number. A default in its place would show something false.
9. The server cuts a `text` value and the `text` of a `status` to 500 characters and puts a warning in the reply.

Timer rules:

1. A new timer starts with zero elapsed time. If the register had a different type, its timer also starts with zero elapsed time.
2. A `start` on a timer that operates keeps its start time and elapsed time. A `stop` on a stopped timer keeps its elapsed time. The server records each accepted update and its source (refer to section 6).
3. When the timer stops, the server adds the time since the last start to the elapsed time. If the clock went back to before the start, the server adds zero.
4. The server changes the action to lowercase letters and puts a warning in the reply. If the action is then not permitted, the server rejects the update and gives the permitted actions.

Countdown rules:

1. If both fields are present, the server uses `deadline` and puts a warning in the reply. If the deadline is not correct, the server rejects the update.
2. A deadline in the past is permitted.
3. The minimum duration is one nanosecond. The deadline must have a four-digit year in UTC. The server rejects a value outside these limits.

### 5.3 Samples

1. The server keeps the last 60 values of each `progress` and `counter` register, with their times.
2. The page uses the samples for the rate, the estimated time to completion and a small trend line.
3. The samples are kept in memory only. They are not a history.
4. When the type of a register changes, the server removes its samples.

## 6. Sources and stale registers

1. Each update has a source. The client always sends one (refer to section 9.2).
2. If an update has no source, the server uses the source `unknown` and puts a warning in the reply.
3. The server records the time of the last update from each source in each tab.
4. A source becomes silent when it sends no update to the tab in the stale time.
5. A source can tell the server that its work is completed. This is the end message. The server then stops each running timer for which this source sent the last update.
6. A subsequent register update or log line from that source in that tab removes the end condition.
7. The registers of a source are stale when the source is silent, has not sent the end message, and has no `status` register in state `blocked`.
8. The page shows a stale register with decreased brightness and with the age of its last update.
9. A running timer of a stale register shows the elapsed time at the end of the stale time.
10. An end message from a source that is not in the tab changes nothing. The server puts a warning in the reply.
11. The server rejects an end message in which the source is present but is not text, also `null`. It must not end the work of a different writer.
12. A source is silent from the end of the stale time. The page calculates this with the server clock. The server sends no event for it.
13. While the page has no connection, no more registers become stale, because the page cannot know if their sources sent an update. A register that was stale stays stale, and its age does not increase.

## 7. Log

1. Each tab has one log.
2. A log line has an identification number, a time, a source, a level and text.
3. The permitted levels are `info`, `warn` and `error`. The default is `info`.
4. The maximum length of the text is 2000 characters. The server cuts longer text and puts a warning in the reply.
5. The server keeps the last 500 log lines for each tab. It discards older lines.
6. The server accepts a maximum of 20 log lines each second from one source in one tab. It discards the others and adds one log line that gives the number discarded.
7. A second starts with the first log line after the previous second. The line with the number discarded is added when that second ends, also when no more input arrives. It has the level `warn` and the same source. It is not counted in the limit.

## 8. API

### 8.1 Requests

All request bodies and replies use JSON. The API does not contain the names of widget libraries.

| Method and path | Function |
|---|---|
| `PUT /api/tabs/{tab}/reg/{name}` | Create or update a register. |
| `POST /api/tabs/{tab}/log` | Add a log line. |
| `POST /api/tabs/{tab}/end` | Send the end message for a source. |
| `GET /api/state` | Get all tabs, registers, sources and log lines. |
| `GET /api/stream` | Get changes as server-sent events. |
| `GET /api/tabs` | Get the list of tab names. |
| `DELETE /api/tabs/{tab}/reg/{name}` | Remove a register. |
| `DELETE /api/tabs/{tab}/log` | Remove all log lines of a tab. |
| `DELETE /api/tabs/{tab}` | Remove a tab and its contents. |

Examples:

```
PUT /api/tabs/anam.ingest/reg/files
{"type": "progress", "value": 40, "total": 200, "source": "ingest-agent"}

PUT /api/tabs/anam.ingest/reg/state
{"type": "status", "state": "blocked", "text": "Schema decision necessary", "source": "ingest-agent"}

PUT /api/tabs/anam.ingest/reg/elapsed
{"type": "timer", "action": "start", "source": "ingest-agent"}

PUT /api/tabs/anam.ingest/reg/review
{"type": "countdown", "seconds": 90, "source": "ingest-agent"}

POST /api/tabs/anam.ingest/log
{"text": "Parsed batch 4", "source": "ingest-agent"}

POST /api/tabs/anam.ingest/end
{"source": "ingest-agent"}
```

Optional fields in a register update: `source`, `size` (refer to section 10.4).

### 8.2 Replies

1. The server accepts each update that it can understand. It replies with code 200.
2. The reply to an accepted update is `{"ok": true, "warnings": []}`. Each warning is one sentence that tells the writer what the server changed and what to send the next time.
3. The server ignores fields that it does not know. It puts a warning in the reply.
4. The server rejects an update only when it cannot understand it, or when a limit of section 12 is reached. Examples: the body is not JSON, a necessary field is missing, a name is empty after correction.
5. The reply to a rejected update has code 400 and the body `{"ok": false, "error": "...", "example": "..."}`. The example shows a correct request.
6. The maximum length of a request body is 64 KiB. The server rejects a longer body.
7. The removal of an item that does not exist is accepted and the reply contains a warning.
8. A removal can have the parameters `run` and `seq`, for example `DELETE /api/tabs/anam.ingest?run=K7Q2M5&seq=1042`. They are the `run` and the `seq` of the state that the user saw. If the tab exists, but was made after that state, or the server started again after it, the server removes nothing. The code is 409 and the body is the same as in rule 5. The page always sends both. If only one is there, the code is 400.

### 8.3 State

`GET /api/state` gives this structure:

```
{
  "run": "K7Q2M5",
  "seq": 1042,
  "server_time": "2026-12-26T11:00:00Z",
  "stale_seconds": 600,
  "tabs": [
    {
      "name": "anam.ingest",
      "sources": [
        {"name": "ingest-agent", "last_seen": "2026-12-26T10:59:40Z", "ended": false}
      ],
      "registers": [
        {
          "name": "files", "type": "progress", "order": 1, "size": null,
          "source": "ingest-agent", "updated": "2026-12-26T10:59:40Z",
          "value": {"value": 40, "total": 200},
          "samples": [["2026-12-26T10:59:30Z", 38], ["2026-12-26T10:59:40Z", 40]]
        }
      ],
      "log": [
        {"id": 311, "time": "2026-12-26T10:59:41Z", "source": "ingest-agent", "level": "info", "text": "Parsed batch 4"}
      ]
    }
  ]
}
```

The `value` object for each type:

| Type | `value` |
|---|---|
| `progress` | `{"value": 40, "total": 200}` |
| `counter` | `{"value": 3}` |
| `status` | `{"state": "blocked", "text": "..."}` |
| `timer` (running) | `{"running": true, "started": "<time>", "elapsed_ms": 0}` |
| `timer` (stopped) | `{"running": false, "elapsed_ms": 250}` |
| `countdown` | `{"deadline": "<time>"}` |
| `text` | `{"value": "..."}` |

For a running timer, `elapsed_ms` is the time counted before the last start. For a stopped timer, it is the full time counted in milliseconds. The server gives `started` and `deadline` in UTC. A running timer keeps its start time after a server restart. It includes the time with the server stopped.

Tabs and sources are in the sequence of their names. Registers are in the sequence of `order`. Log lines are in the sequence of `id`.

### 8.4 Stream

1. Each event has a sequence number `seq`. The number increases by 1 for each event. When the server starts, the number starts again. The state contains `run`, a random text that is different after each start. The reply of the stream has the same text in the header `Stiggle-Run`. If the two are different, the page connects again.
2. Event kinds: `register`, `register_removed`, `log`, `log_cleared`, `source`, `tab_removed`.
3. A `register` event contains the full register object. A `log` event contains the full log line. Each event contains the tab name.
4. If the page finds a missing sequence number, or connects again, it gets the full state again.
5. The server sends a maximum of 5 events each second for one register, and for one source in one tab. It sends only the newest value. The newest value always arrives.
6. The page uses `server_time` to correct for a difference between its clock and the server clock. It measures the time after that with the clock of the page, which a person cannot change. If the clock of its computer moves apart from that by more than 1 second, for example after a sleep, the page connects again.
7. A `source` event contains the full source object. The server sends it when the time of the last update or the end condition changes.
8. The state contains all changes up to its `seq`. It can also contain a newer value of a register or a source. The event for that value arrives later and gives the same result.
9. If a page reads too slowly, the server closes its stream. The page connects again. A slow page does not delay a writer.

## 9. Client

### 9.1 Commands

```
stiggle progress  <name> <value>[/<total>]
stiggle counter   <name> inc [<n>]
stiggle counter   <name> set <n>
stiggle status    <name> <state> [<text>]
stiggle timer     <name> start|stop|reset
stiggle countdown <name> <duration or time>
stiggle text      <name> <value>
stiggle log       <text>
stiggle end
stiggle rm        <name>
stiggle use       [<tab>]
stiggle tabs
stiggle pipe
stiggle hook
stiggle serve
stiggle version
```

Options for all update commands: `--tab <tab>`, `--source <name>`, `--size <size>`, `--level <level>` (for `log`), `--every <duration>`, `--strict`.

An option can be at any position before `--`. The client reads all that comes after `--` as text. When a script sends text from a variable, it puts `--` before the text. Example: `stiggle log -- "$MESSAGE"`. The same rule applies to each line of `pipe`.

1. A word that starts with `--` and is not an option is sent as text with a warning, if the command has text. In all other places it is an error and nothing is sent.
2. The command is always before `--`. The option `--tab` or `--source` without a value, or with an empty value, is an error. An incorrect value of a different option is ignored with a warning.
3. In a line of `pipe`, a quote at the start of a word or of an option value keeps words together, until the same quote. All other quotes and backslashes are text, as in `can't` and `C:\new`. After `--`, the rest of the line is sent exactly as it is written. The client does not expand variables.
4. `-h` directly after the command shows the help.
5. A countdown duration is a positive value such as `90s`, `5m` or `1h30m`. The client sends it as `seconds`. The client sends an RFC 3339 time as `deadline`.
6. A clock time such as `14:30` gives the next time with that hour and minute in the local time of the client. The client sends that time as `deadline`. If a clock change removes that time today, the client uses the next day that has it. If a clock change gives that time two times, the client uses the first one that is after the present time.

Examples:

```
stiggle use anam.ingest
stiggle progress files 40/200
stiggle status state blocked "Schema decision necessary"
stiggle timer elapsed start
stiggle countdown review 90s
stiggle log "Parsed batch 4"
stiggle end
```

### 9.2 Tab and source

1. The client finds the tab in this sequence: the `--tab` option, the environment variable `STIGGLE_TAB`, a `.stiggle` file, the name of the work directory.
2. The command `stiggle use <tab>` writes the tab name to a `.stiggle` file in the work directory. The file contains only the tab name, on one line. Without a name, the command shows the tab for the work directory, what chose it, and the source, and changes nothing.
3. The client looks for the `.stiggle` file in the work directory and then in each directory above it.
4. The client finds the source in this sequence: the `--source` option, the environment variable `STIGGLE_SOURCE`, the name of the computer and the name of the project directory together.
5. The project directory is the directory that contains the nearest `.stiggle` file in or above the work directory. If there is no such file, it is the work directory.
6. Writers in the same project directory on the same computer use the same source. A writer that must be separate sets `STIGGLE_SOURCE`.
7. The client reads the server address from the environment variable `STIGGLE_URL`. The default is `http://localhost:8470`.
8. A name that the client makes from a directory or a computer is corrected without a warning. If no character is left, the name is `unnamed`.
9. The nearest `.stiggle` entry ends the search, also when it cannot be used or contains no usable name. The client then writes a warning and uses the name of the work directory.
10. If the server address is not a correct URL, the client writes a warning and sends nothing. The exit code obeys section 9.3.

### 9.3 Failure and rate

1. The client waits a maximum of 1 second for the server. A command other than `pipe` always ends in 1.5 seconds.
2. The client always ends with exit code 0, also when the server does not answer or rejects the update.
3. The client writes warnings and errors from the server to the standard error stream. Thus an agent can read them and correct its next command. If that stream is closed, the client continues and the exit code does not change.
4. With the option `--strict`, the client ends with exit code 1 on a failure. Use this option for tests only.
5. A command other than `pipe` makes one attempt only. If `pipe` gets no reply, it sends an `inc`, a log line or a countdown with `seconds` again only if it knows that the server did not get it. It can send the other commands again.
6. One update each second is sufficient for a register. Do not send more.
7. With the option `--every <duration>`, the client sends the update only if the last update of that register was sent before that duration. The client keeps the time of the last send in a temporary file. It records the time before the send. If the file cannot be used, the client sends the update and writes a warning.
8. The option `--every` applies only to `progress` and `counter` with `set`. For other commands, the client ignores the option and writes a warning.
9. The client always sends a `progress` update in which `value` is equal to or more than `total`, also with `--every`.
10. The update of rule 9 is not recorded, so a new start is shown at once. `--every` can skip the last `counter` value of a loop. After the loop, send that value again without the option.
11. The command `stiggle pipe` reads commands from the standard input stream, one command on each line, without the word `stiggle`. It uses one connection. It sends all log lines. Use it for loops with many steps.
12. `pipe` sends a maximum of one update each second for each `progress`, `counter` and `text` register. It holds the newest value and sends it when that second ends, also when no more input arrives.
13. `pipe` combines the held commands of one `counter` into one command with the same result. It does not lose an `inc`. The result is exact for whole numbers up to 2^53.
14. `pipe` sends all held values before it sends a `status`, `timer`, `countdown`, `end` or `rm` command, and at the end of the input. It sends timer and countdown commands in the sequence in which it read them.
15. `pipe` always continues to read its input, also after a fault in Stiggle. While the server does not answer, `pipe` tries again one time each second and holds all that waits. While the work directory does not answer, `pipe` keeps 4 MiB of the input. A writer that sends more waits a maximum of 1.5 seconds, one time only.
16. A new `status` replaces an older one of the same register that waits. The same rule applies to `rm` and `end`. But if a `timer` or `countdown` command waits between two `end` commands, `pipe` sends the two, because an end message stops timers.
17. `pipe` holds a maximum of 1024 log lines, 1024 values and 1024 commands of rule 14. Above that, it discards the oldest log lines or commands and writes a warning.
18. After the end of the input, `pipe` sends all that waits, for a maximum of 5 seconds. Then it discards the log lines and sends the others for 5 more seconds. A log line that is on its way at the end of its 5 seconds can finish. The limits of 10 and 1.5 seconds include the time for messages. If the server does not answer, `pipe` ends in 1.5 seconds.
19. `pipe` does not do a `rm` on a last line that has no line end. The writer was perhaps stopped in the middle of a name.

## 10. Page

### 10.1 Tab strip

1. The top row shows the groups and the tabs that have no group.
2. When the user selects a group, the page shows the group view, and a second row shows the tabs of that group.
3. The first item in the second row is `all`. It shows the group view, and it is the current item while the group view is open.
4. When the user selects a tab that has no group, the page does not show a second row.
5. The tabs are usual links. The browser can open them in a new window, and Back and Forward operate.
6. The strip always has the height of two rows, so that the panes do not move.

### 10.2 Tab view

1. The register pane shows the registers as widgets.
2. The log pane shows the log lines. The newest line is at the bottom.
3. Each log line shows the time, the source and the text. Lines of level `warn` and `error` have different colours. Lines of level `info` have no colour mark.
4. The user can set the direction of the division between the panes: horizontal or vertical. This is a page setting. At first, the registers get 69% of the window. The user can move the division from 10% to 90%.
5. The log follows the newest line while the user is at the end. When the user reads older lines, the view does not move, and a button shows that there are new lines. Each tab keeps its own position.
6. A line shows its date when the date is different from the line before.
7. If the window is 640 pixels wide or less, the panes are always one above the other.

### 10.2.1 Connection

1. When the page has no connection, a band shows the time when the page noticed the loss. The old values stay, with less contrast.
2. The server sends a comment each 15 seconds. If the page gets nothing for 40 seconds, it connects again.
3. After each new connection, the page gets the full state. The page contains its version. If the program has different page files, the page loads itself again.
4. A browser permits 6 connections to one server, and each open page uses one. Thus 5 pages in one browser operate. A sixth page gets no data, and removals fail while it is open.

### 10.3 Widgets

1. Each widget shows the register name, the value and the source on a small area.
2. A widget uses its area for data. It has no decoration.
3. Before rung R6, widgets are in a grid of equal cells in the order of the sequence numbers. The grid has as many columns as the width permits. From rung R6, refer to section 10.4.
4. The page uses the components of an existing library where a component is applicable. The selected library is Web Awesome (free version).
5. The page uses the library for the division between the panes, the progress bar, icons, buttons and dialogs. It uses plain HTML for the cells of the grid and for the badges, because the library components add decoration.
6. The program contains only the library files that the page uses, their icons and their licences. A script makes the list of files.
7. The page does not load files from the internet. The server sends a content security policy that permits only its own files and `data:` addresses.

| Register type | Widget contents |
|---|---|
| `progress` | Bar, percentage, value and total, rate, estimated time to completion, trend line. |
| `counter` | Number and trend line. |
| `status` | Coloured mark, state and text. |
| `timer` | Elapsed time as a clock display. |
| `countdown` | Remaining time as a clock display. |
| `text` | Value. |

The page uses one small clock display in plain HTML for timers and countdowns.

1. A rate shows only when there are sufficient updates to calculate it. An estimated time shows only with a rate, a total and a state that is not at its end. A stale register shows neither.
2. A text that is too long is cut in its cell. The full text shows when the cell has the focus.
3. In a stale register, the text, the icon, the bar and the trend line have one quiet colour. The age of the last update shows beside or below the source, for example `12 min ago`. The mark of an error at the edge of the cell keeps its colour.
4. A trend line shows the samples of a register. The horizontal position of a sample is its time and the vertical position is its value. The oldest time is at the left end and the newest time is at the right end. The lowest value is at the bottom and the highest value is at the top. If all values are equal, the line is flat in the middle.
5. If there are no samples at 2 different times, the widget shows no line. The area of the line stays, thus no other part moves when the line appears.
6. In a `progress` widget, the line is between the percentage and the estimated time. It uses only the width that they do not use, thus in a narrow cell it can be very short. In a narrow cell, the estimated time can go on the next line. In a `counter` widget, the line is below the number.
7. A screen reader does not get the line, because the value is already text.
8. A clock uses the server time. The page changes the display at each second of the count without an event from the server. The clock shows minutes and seconds. It adds hours and days for longer times.
9. A timer shows full seconds that elapsed. It shows its condition in text: `running`, `stopped` or `held`. A running timer is held when its register is stale or when the page has no connection.
10. A countdown rounds up the seconds left. At the deadline it shows `overdue` and then shows the full seconds since the deadline. A stale mark does not change the deadline or stop the countdown.
11. When the page loses its connection, each clock keeps the value at the time of the loss. A timer that was already held keeps its earlier value. The page cannot know if a writer changed the value.
12. A clock value that the page cannot read shows as text. A screen reader can read the clock, but the page does not tell it about each change.

### 10.4 Register sizes (rung R6)

This section is part of rung R6. Before that, the server stores the `size` field and the page ignores it.

1. A writer can give a size to a register: `small`, `medium`, `large` or `wide`.
2. The page makes cells by division of the register pane into halves. It divides the pane into a left half and a right half, then each half into a top half and a bottom half, and continues in this sequence.
3. The sizes are fractions of the pane: `small` is one sixteenth, `medium` is one eighth, `large` is one quarter, `wide` is one half.
4. The page uses `small` for registers with no size or an unknown size. It uses `medium` for these registers if the full layout fits in one pane with this change. The page uses the given size for all other registers.
5. The page puts the registers in cells in the order of their sequence numbers. It checks the panes from first to last. Each register gets the first free cell of its size in the order of division. The reading order stays in the order of the sequence numbers.
6. If there is no free cell of the necessary size, the page adds a pane below the other panes. The user can scroll to see the other panes.
7. The layout does not depend on the dimensions of the window. A pane fills the available area. The lowest cell has a height of 120 pixels or more, and a pane has a width of 368 pixels or more. If the area is too small, the user can scroll to see all of the pane. Each tab keeps its own scroll position.

### 10.5 Group view

1. The group view shows the register pane of each tab in the group.
2. The group view does not show logs. It has no division and no tools for a log or for a full tab.
3. Each pane has a heading with the name of its tab, as in the second row of the strip. The heading is a link to the tab. It stays in view while a part of its pane is in view.
4. The panes are in the sequence of the tabs in the strip, from left to right and then from top to bottom. The keyboard and a screen reader use the same sequence.
5. All panes have the same width. One, two or three tabs are in one row. More tabs are in two rows. If the window is too narrow for that, the page uses as many columns as the width permits and adds rows. A pane is not narrower than 368 pixels, thus a phone shows one column.
6. The layout in a pane is the layout of section 10.4. The lowest cell of a pane has a height of 120 pixels or more. If there is more room, the panes use the full height of the window. If there is less room, all of the group scrolls as one. A pane has no scroll bar of its own.
7. If the registers of a tab need more than one pane of section 10.4, the group view shows all of these panes below one heading. The other tabs continue beside them.
8. A tab without registers shows its heading and the text `No registers`. The tab view shows the same text.
9. When a tab comes or goes, only its pane comes or goes. The other panes stay in their sequence. They move only to make or fill the place, or when the number of columns changes. If this occurs above the part that the user looks at, that part stays at its position, if the browser can do this.
10. When the last tab of the group is removed, the page shows the tab beside it (refer to section 10.7, rule 5). A tab with the name of the group is not a group when it is alone. The page then shows that tab.
11. After a restart of the server, the page waits for the group as it waits for a tab (refer to section 10.7, rule 8). The first tab of the group that comes back opens the group view.
12. The user can remove a register in the group view. The removal acts on the tab of its pane. To remove a log or a full tab, the user opens the tab first.
13. The page draws only the panes in which something changed. If one pane has a fault, that pane shows a message and the other panes continue.
14. When the user goes from the group view to a tab and back, the group view shows the same position again.

### 10.6 Badges

1. Each tab shows three numbers with different colours: registers in state `blocked`, registers in state `error`, and stale registers.
2. Each group shows the sums for its tabs. The item `all` shows no numbers, because the group above it has them.
3. The page does not show a number that is zero.
4. A stale register in state `error` counts in the two numbers. The error is still there, and its source is silent.
5. The numbers are correct for all tabs, not only for the tab that is open. The number of stale registers changes without an event from the server. While the page has no connection, the numbers stay (refer to section 6, rule 13).
6. Each number has its own icon: a hand for `blocked`, a cross in a circle for `error`, and a clock for stale. The accessible name of the link contains the numbers as words, for example `ingest, 2 blocked, 1 error, 3 stale`. The page does not send a message to a screen reader for each change.
7. The numbers are below the name. The area for them is always there, thus a tab does not move or change its width when a number appears or changes. Only a group with a number of more than 3 digits becomes wider.
8. The title of the document starts with the number of `blocked` registers in all tabs, for example `(2) Stiggle`. It has no number when the sum is zero or when the values are old. The title also changes while the user looks at a different page of the browser.

### 10.7 Links and removal

1. The address `/#name` opens the tab with that exact name. Example: `/#a.b` opens tab `b` in group `a`.
2. If there is no tab with that name, the address opens the group with that name. The address stays, and the page shows the tab if it comes.
3. The address `/#group/` always opens the group. The `all` item uses this address.
4. The user can remove a register, the log of a tab, or a full tab from the page.
5. A group disappears when its last tab is removed. If the user looks at a tab that is removed, the page shows the tab beside it.
6. The page asks before it removes a log or a tab. It removes a register immediately, but on a touch screen it asks first.
7. If a removal fails, the page tells the user. While there is no connection, the page does not offer removals.
8. If there is no tab with the name in the address, the page says so and waits for it. This includes the tab that the user looked at before a restart of the server. Capital and small letters are different in the address.

### 10.8 Colours

The colours come from the Trapped in Amber themes (`github.com/mattjoyce/trapped-in-amber`). The dark theme is Moonlight. The light theme is Golden Hour.

| Use | Dark | Light |
|---|---|---|
| Background | `#0a1017` | `#f4e8c7` |
| Text | `#ffd9a0` | `#2b1d10` |
| Names and accents | `#f0a020` | `#6b3d16` |
| State `running` | `#6b9fff` | `#34496e` |
| State `ok` | `#a8c46b` | `#5f6524` |
| State `warn`, log level `warn` | `#ffd700` | `#8a5b00` |
| State `error`, log level `error` | `#ff7832` | `#a5380f` |
| State `blocked` | `#ff7fa8` | `#8a3a52` |
| State `idle` | `#7a9ea8` | `#3d5f5e` |

1. The page uses the dark or the light theme as the operating system or the browser specifies.
2. Colour is not the only sign of a state. Each state also has its own icon or its name in text.
3. Each colour in the table has a contrast ratio of 4.5 or more against the background.
4. The page sets the colours in one place, as CSS custom properties. The API does not contain colours.
5. The light colour for `warn` is from the theme Crack of Dawn, because the yellow of Golden Hour does not obey rule 3.
6. The colour of a stale register is a mixture of the text colour and the background. It also obeys rule 3.
7. The badge for stale registers has the colour of the state `idle`. The badges obey rule 3 also on the area of a tab that is selected or under the pointer.

## 11. Agent skill and hooks

The repository contains a plugin for Claude Code in the directory `plugin`. It has a skill and hooks. The skill is also usable by other agents.

A skill tells an agent how to use Stiggle. The skill must contain these instructions:

1. Before the first update, run `stiggle use` with no name. It tells if a tab is chosen, and which source the updates have. If a tab is chosen, use it and do not ask the user.
2. If none is chosen, run `stiggle tabs`. Ask the user for the tab name and show the existing tabs as options. Then run `stiggle use <tab>`.
3. If there is no user to ask, do not run `stiggle use <tab>`. The client then uses the name of the work directory.
4. Use specific register names.
5. If no hook does it, set a `status` register to `blocked` when you wait for the user.
6. If no hook does it, run `stiggle end` when the work stops.
7. A subagent does not run `stiggle end` if it uses the same source as its parent.
8. Read the warnings that the client writes. Correct the next command.
9. Use `stiggle pipe` or the `--every` option in a loop.

Pipeline scripts call the client directly for progress and counters.

The hooks run the command `stiggle hook`, which reads one Claude Code event from the standard input stream:

1. Each session has its own source: `claude-` and the first 8 characters of the session identifier. The hook gives this name to all commands of the session in `STIGGLE_SOURCE`. Thus a session that ends does not end a different one.
2. Each session has one `status` register with the same name as its source. The hook sends it only if a tab is chosen, with a `.stiggle` file or with `STIGGLE_TAB`. It does not make a tab for each directory in which a session starts.
3. The state is `running` while the agent works, and `blocked` while the agent or one of its subagents waits for the user. Claude Code gives no event when the user permits a tool. Thus the state stays `blocked` until that tool has finished. When Claude Code notifies the user of a permission, the hook sends the state again, because the first update can fail.
4. When a turn ends and no background work continues, the state is `idle` and the hook sends the end message. The next prompt sets the state to `running`.
5. When the session ends, the hook removes the register of the session and sends the end message.
6. The hook sends the name of a tool. It does not send the input of a tool, a prompt or a message.
7. The hook always ends with exit code 0 in 1.5 seconds. All hooks but the first and the last of a session operate in the background, so the session does not wait for them.
8. The hooks of one session report one after the other, in the sequence in which they start. A change of the clock can change the sequence. A hook waits a maximum of 0.7 seconds for all the hooks before it. Then it reports without waiting, and the next hook corrects a wrong state. After the last hook of a session there is no next hook. Thus, with a slow server, a state that arrives after the end can stay on the page. The page then shows it as stale. The first hook waits a maximum of 0.1 seconds, because the session waits for it. A hook that arrives after the end of the session does nothing.

## 12. Implementation

1. Stiggle is one Go program. The command `stiggle serve` starts the server. The other commands are the client.
2. The page and the widget library are static files that are contained in the program.
3. The program is built for Windows and for Linux. A release contains the programs and the licences of all that is in them.
4. The server operates on the home network only. It has no authentication.
5. The server rejects a change that a web page of a different site sends through the browser of the user. The code is 403. Programs are not affected.

Storage:

1. The server keeps all state in memory. All reads use the memory.
2. The server stores tabs, registers, sources and log lines in one SQLite database file.
3. The server writes changes to the database in one transaction each 2 seconds. It also writes when it stops.
4. The server reads the database when it starts.
5. The database uses the write-ahead log mode.
6. The SQLite driver must not need a C compiler.
7. Only the storage part of the server uses the database. The API and the page do not depend on it.
8. Samples are not stored.
9. If the server cannot read and write the database when it starts, it does not start. The error gives the path and tells the user what to do. The server does not change the data of a file that is not a Stiggle database, or that is from a newer version. SQLite can put an empty `-wal` file and a `-shm` file beside it.
10. If a write fails later, the server continues and accepts updates. It writes a message and tries again each 2 seconds. The next write that operates stores all that is missing. The server repeats the same message each 10 minutes.
11. While a server operates, no other program can open its database. After a write that failed, the database is free until the next try. If another server used it in that time, the first server does not write to it again. It continues to accept updates and its message tells the user what to do.
12. A server that is killed, or that loses its power, loses the changes of approximately the last 2 seconds.
13. When the server stops, it waits a maximum of 3 seconds for the last write. If that write fails, the exit code is 1.
14. The database format version for timers and countdowns is 3. The server can open files of versions 1 and 2. It changes them to version 3.

Settings for `stiggle serve`:

| Option | Environment variable | Key in the file | Default |
|---|---|---|---|
| `--config` | `STIGGLE_CONFIG` | | `stiggle.yaml` in the work directory |
| `--addr` | `STIGGLE_ADDR` | `addr` | `0.0.0.0:8470` |
| `--db` | `STIGGLE_DB` | `db` | `stiggle.db` in the work directory |
| `--stale` | `STIGGLE_STALE` | `stale` | `10m` |

1. The program loads its settings with the Ashlar library (`github.com/mattjoyce/ashlar`).
2. The sequence of priority is: option, environment variable, file, default.
3. The file is optional. If the user gives a path with `--config` or `STIGGLE_CONFIG`, the file must exist.
4. If a setting is not correct or a key is not known, the server does not start. It writes the error and the source of the incorrect value.
5. The repository contains a JSON Schema for the file and an example file, `stiggle.example.yaml`. It does not contain the file of a specific computer.

Quality:

1. The code must pass the go-quality gate (`check.sh` from `github.com/mattjoyce/go-quality`).
2. The `go` line in `go.mod` has a full version number, for example `1.26.0`.
3. The program uses a released version of Ashlar. The first version is v0.4.0.

Expected quantities: 10 to 30 tabs, a maximum of 32 registers in a tab, 500 log lines in a tab, 1 to 3 pages open.

Limits: 100 tabs, 100 registers in a tab, 100 sources in a tab. The server rejects an update that needs a new item above a limit. It always accepts updates to items that exist. A source is finished when it sent the end message, or when it is silent for 7 days. In a full tab, a new register replaces the oldest register of a finished source, but not a register of the source that sends the update. A new source replaces the oldest finished source that is the source of no register.

## 13. The ladder and acceptance tests

The build is a ladder. Each rung ends at a stable stop: the program works, the go-quality gate passes, and the work can stop there.
A card is one step in a rung. Card R2.3 is step 3 of rung R2.

| Rung | The stable stop |
|---|---|
| R0 | An empty program that builds for each system. The widget library is tested. |
| R1 | The server answers. `curl` can write and read. |
| R2 | A script can send updates with the client. The client cannot stop the script. |
| R3 | The page shows the updates. |
| R4 | The data stays after a restart. A user can install the program. |
| R5 | The page shows who works, who is silent and who waits for the user. |
| R6 | Registers have sizes. A group has one view. |
| R7 | Agents use Stiggle without help. |

A rung is complete when the acceptance tests of its cards pass, the go-quality gate passes and a review is complete.

### Rungs R0 to R4: server, client, log, basic widgets

Contents: sections 4, 5, 6 (rules 1 to 3, 5 and 6), 7 to 9, 10.1 to 10.3, 10.7, 10.8 and 12, for the types `progress`, `counter`, `status` and `text`. Trend lines are part of rung R5.

- **T1.** `stiggle progress files 40/200` in an empty directory makes a tab with the directory name and a widget that shows 20 percent in less than 1 second.
- **T2.** After `stiggle use a.b`, updates go to tab `b` in group `a`.
- **T3.** An update with type `Progress Bar` for a new name is accepted as `text` and the reply contains a warning.
- **T4.** An update that changes the type of a register is accepted and the reply contains a warning.
- **T5.** A request that is not JSON gets code 400 with an example.
- **T6.** With the server stopped, each client command ends in less than 2 seconds with exit code 0.
- **T7.** After a server restart, all registers and log lines are there and the order of the widgets is the same.
- **T8.** After the page loses its connection and connects again, it shows the same data as a new page.
- **T9.** The page operates with no internet connection.
- **T10.** 1000 lines sent through `stiggle pipe` in one second do not stop the server. The log shows a maximum of 20 lines for that second and one line with the number discarded.
- **T11.** 200 `progress` commands, up to 200/200, sent through `stiggle pipe` in less than 1 second give a widget that shows 200/200.
- **T12.** 100 `counter items inc` commands sent through `stiggle pipe` give the value 100.
- **T13.** In a project with a `.stiggle` file, a command from a subdirectory and a command from the project directory have the same source.
- **T14.** When tabs `a` and `a.b` exist, `/#a` opens tab `a`.
- **T15.** An update with a tab name of 80 characters is accepted. The name is cut to 64 characters and the reply contains a warning.
- **T16.** `stiggle serve` starts with no configuration file.
- **T17.** With an unknown key in `stiggle.yaml`, the server does not start. The error shows the file and the line.
- **T18.** With `STIGGLE_URL` set to text that is not a URL, each client command writes a warning and ends with exit code 0.
- **T19.** When the system changes between dark and light, the page changes its theme. Each state has an icon or a name in both themes.

### Rung R5: time and attention

Contents: the types `timer` and `countdown`, section 6 (rules 4 and 7 to 9), section 10.6, trend lines.

- **T20.** A started timer shows the same elapsed time on two computers with different clocks.
- **T21.** `timer start` sent two times does not start the count again.
- **T22.** A source that sends nothing for the stale time has dimmed registers with an age. The tab shows the stale number.
- **T23.** A source with a `blocked` status does not become stale.
- **T24.** After `stiggle end`, the registers of that source do not become stale.
- **T25.** The three badge numbers have different colours and the group shows the sums.
- **T26.** A source that sends an update after `stiggle end` can become stale again.

### Rung R6: sizes and group view

Contents: sections 10.4 and 10.5.

- **T27.** The same registers give the same layout at each window dimension.
- **T28.** A register with `--size wide` uses one half of the pane.
- **T29.** Three registers with no size each use one eighth of the pane.
- **T30.** The group view shows the register panes of all tabs in the group and no logs.

### Rung R7: skill and hooks

Contents: section 11.

- **T31.** A new agent session in a directory with no `.stiggle` file asks the user one time for the tab.
- **T32.** A second session in the same directory does not ask.
- **T33.** A session that stops sends the end message without an instruction from the user.

## 14. Out of scope

1. Messages between agents.
2. Position control of registers through the API.
3. History of register values, and queries on old data.
4. Identification of separate runs of the same pipeline.
5. Notifications to the user.
6. More than one user, and access control.
7. A third tab level.

## 15. Decisions

| No. | Question | Decision |
|---|---|---|
| 1 | Does Stiggle keep a history of values? | No. Scope has priority. Only 60 samples in memory for trend lines. |
| 2 | Is the API strict or tolerant? | Tolerant, with guidance. It accepts what it can understand and replies with warnings and examples. |
| 3 | Does a `blocked` state send a notification? | No. The page only. |
| 4 | Which data stays after a server restart? | Tabs, registers, sources and log lines. Samples do not stay. |
| 5 | What is the stale time? | 10 minutes. It is a setting. |
| 6 | Do registers in state `ok` disappear automatically? | No. The user removes them. |
| 7 | Where is the data stored? | SQLite, with memory as the read path. |
| 8 | When is the halving layout built? | Rung R6. Before that, the page uses a grid of equal cells. |
| 9 | Can throttling lose the last value? | `pipe`: no. It holds the newest value, adds `inc` values and sends all at the end. `--every`: only for `progress` and `counter set`. A completed `progress` is always sent. |
| 10 | What occurs when a source sends an update after `end`? | The end condition is removed. The source can become stale again. |
| 11 | Which directory gives the default source its name? | The directory that contains the `.stiggle` file, not the work directory. Writers in one project share a source. A writer that must be separate sets `STIGGLE_SOURCE`. |
| 12 | What does `/#a` open when tabs `a` and `a.b` exist? | Tab `a`. A link to a tab does not change its meaning. `/#a/` opens the group. |
| 13 | Where is section 6 built? | Rung R1 records sources and the end message. Rung R5 shows stale registers. There is no group view before rung R6. |
| 14 | What occurs when a name has more than 64 characters? | The server cuts the name and gives a warning. |
| 15 | Does the page show the log level? | Yes, by colour, for `warn` and `error`. |
| 16 | How does the server get its settings? | With Ashlar: option, environment variable, optional `stiggle.yaml`, default. An incorrect setting stops the start. |
| 17 | What does the client do with an incorrect setting? | It writes a warning and ends with exit code 0. The `.stiggle` file stays one line of text. |
| 18 | Which quality rules apply? | The go-quality gate must pass at the end of each rung. |
| 19 | Which version of Ashlar? | A released version, first v0.4.0. Not a local copy. |
| 20 | Which colours does the page use? | Trapped in Amber: Moonlight for dark, Golden Hour for light. The system setting selects the theme. |
| 21 | Which parts of Web Awesome does the page use? | Version 3.16.0: split panel, progress bar, icon, button and dialog. Plain HTML for cells, badges and, since R3, tabs (decision 47). A test in a browser with no internet connection was satisfactory. |
| 22 | How does the page stay independent of the internet? | The icons are local files, and a content security policy blocks all other servers. |
| 23 | Where can options be in a command? | At any position before `--`. All that comes after `--` is text. |
| 24 | Are all parts of the automatic checks fixed to one version? | No. The actions and the go-quality workflow are fixed by commit. The rules of go-quality, its installer and the runner image can change. This is satisfactory, because the checks cannot write and cannot publish a program (decision 63). |
| 25 | What occurs with an unknown `state`? | The update is rejected and the error gives the permitted states. The server cannot select a correct state for the writer, and an incorrect state misleads the user. |
| 26 | What occurs with an unknown `size` or `level`? | `ERROR` is `error`: capital letters are corrected. If it is still not known, the size is ignored and the level becomes `info`. The reply contains a warning. |
| 27 | What does a `total` of 0 mean? | There is nothing to do. It is permitted, with no percentage. |
| 28 | When does the page get changes of a source? | With a `source` event, with the same limit as a register. The state and the later events then always agree. |
| 29 | What occurs with a slow page? | The server closes its stream. The page connects again and gets the full state. |
| 30 | How long can a request body be? | 64 KiB. |
| 31 | Can a name start or end with a dot or a hyphen? | No. The server removes them. The group or the tab would have an empty name. |
| 32 | What occurs with the removal of an item that does not exist? | It is accepted with a warning, because the result is the same. |
| 33 | Can a web page of a different site change the data? | No. The browser of the user is in the home network, thus a different site could use it. Programs have no limit. |
| 34 | How many tabs, registers and sources can there be? | 100 tabs, and 100 registers and 100 sources in each tab. A faulty writer that sends a new name each time must not fill the memory. |
| 35 | When does tolerance stop? | When a guess would show something false. An unreadable `total`, `set`, `inc` or end source is rejected. An unreadable `size` or `level` is only a warning. |
| 36 | What does the client do with an unknown option? | It sends the word as text with a warning, or refuses the command if there is no text. `rm files --dry-run` must not remove something. |
| 37 | What occurs with `--tab` without a value? | An error. The default tab could contain the data of a different writer. |
| 38 | What occurs in `pipe` while the server does not answer? | It continues to read, combines the values and holds the rest up to a limit. When the server is back, all of it is sent. Only an `inc` or a log line without a confirmation is not sent again, because it could count two times. |
| 39 | What does `pipe` discard first? | The oldest log lines and events. The newest tell how the work ended. |
| 40 | Can something other than the server hold a writer? | Yes: a network drive or an error stream that nobody reads. Thus there is one limit for the full command, not only for the request. |
| 41 | Where is the time for `--every`? | It is the modification time of an empty file. Windows does not permit the replacement of a file that a different process has open. |
| 42 | Who corrects names? | The server, and the client before it makes the path of a request. `rm ..` must not become the removal of a tab. |
| 43 | How long can a slow server hold a script at the end of `pipe`? | 10 seconds. The shell waits for `pipe`, so this is a delay of the writer. The last values and states have priority over the log lines. |
| 44 | What does a combined `inc` of two writers show as its source? | The writer of the last command. `pipe` adds the commands of each writer and sends the sum of the last writer last. The value is correct, and each writer is recorded. |
| 45 | When does a mistake with `serve` give exit code 1? | When the first word is an option, because a supervisor starts the server like that. In all other cases it can be the script of a writer, and the exit code is 0. The word can also be the value of an option of a writer, as in `--tab serve`. |
| 46 | What occurs when the work directory was removed? | Its name does not count, because a new directory with that name belongs to a different writer. |
| 47 | Why does the page not use the tabs of the library? | They are buttons that show a part of one page. Our tabs are addresses. Links give a new window, Back, Forward and a copy of the address. The browser does most of the work. |
| 48 | Why does the page not use `EventSource`? | It hides the comments of the server, thus a dead connection looks live. The page reads the stream with `fetch`. |
| 49 | What does the page do with old values when the connection is lost? | It shows them with less contrast and with the time of the loss. An old value that looks live is false. |
| 50 | What occurs with an open page when a new version of the program starts? | It loads itself again if the page files are different. The page contains its own version, so a check that fails changes nothing: the next connection checks again. |
| 51 | Which removals does the page confirm? | A log and a tab, because they cannot come back. A register comes back with the next update, thus there is no question. On a touch screen an accidental touch is probable, thus there is one. |
| 52 | How does a user read a text that is cut? | They select the cell with the mouse or the keyboard. Before rung R6, the cells stay equal. From rung R6, the positions of the other cells do not change. |
| 53 | When does the page show an estimate? | Only when it can calculate one. A false estimate is worse than none. The estimate is too short while the total continues to increase. |
| 54 | What does the page do when its tab is missing after a restart? | It keeps the address, says that the tab is not found and shows it when it comes back. Only an event that removes the tab moves the user to the tab beside it. |
| 55 | Does a selection of the current group add an entry for Back? | From a tab of the group: yes, and Back shows the tab again. While the group view is open: no, because the address is the same. Before rung R6 it added an entry that showed no change. That can occur only from `/#a` while there is no tab `a`, because the `all` item has the address `/#a/`. |
| 56 | Why does `pipe` not discard input that it cannot keep while it starts? | That would lose counts. The wait is not longer than the limit of all other commands. |
| 57 | Can the sum of a counter depend on the sequence of its `inc` commands? | Only with fractions, or if a value on the way is above 2^53. The difference is in the last digits. The server uses the same type of number, so the limit is not new. |

| 58 | What occurs when the database cannot be used at the start? | The server does not start. A server that starts empty looks correct, and the user finds the loss much later. The writers are not affected, because the client always ends with exit code 0. |
| 59 | How does the server know what to store? | It compares the state with what the file contains and writes the difference. After a fault it is not certain what the file contains, because a commit can fail and be complete. Thus the server opens the file again, locks it and reads it before the next write. It writes only if the file still has the token that this server put in it at its start (decision 67). |
| 60 | Can two servers use one database? | No. Each one would remove the data of the other. The file is locked until the server stops, also when a server is killed. |
| 61 | Which SQLite driver? | `modernc.org/sqlite`, first v1.64.0. The standard library has no database. It adds approximately 4.1 MB to a program of 9 MB, and 9 indirect modules. Matt agreed on 2026-12-28. |
| 62 | What does a stop lose? | Only the samples, and the line with the number of discarded log lines if that second has not ended. |
| 63 | How is a release made? | A tag such as `v0.4.0` starts it. First the usual checks run. Then a separate machine builds the programs. It uses only fixed versions: actions by commit, Go from `go.mod`, modules from `go.sum`. Then clean Linux and Windows machines install and try these files. Only after that, the last job publishes the same files. It is the only job that can write. A tag with a hyphen makes a test release. |
| 64 | How can a user trust a program from a release? | `release/build.sh` makes the same programs from the same tag, so anybody can compare them. The archives can be different, because they contain times. The script gets the tag as an argument, because a commit can have more than one. The programs are not signed. |
| 65 | Which version does a program show? | `stiggle version` shows what Go recorded at the build: the tag, or the commit for a program between releases. No file contains a version number that a person must change. |
| 66 | Can a question about a removal become incorrect while it is open? | Yes: the tab can be removed and made again by a writer. The question closes when its tab is removed or the connection is lost. But the event can come too late, so the removal also tells the server which state the user saw (section 8.2 rule 8). A random `run` shows that the server started again. A number from the clock did this before, but a clock can go back. `stiggle rm` does not send it, because it removes what has the name now. |
| 67 | What if another server uses the database after a fault? | The first server must not mix its data with the data of the other one. Each server puts a new token in the file at its start. If the token is different after a fault, the server does not write any more. Its updates after that are only in memory, and are lost when it stops. Before, it removed the data of the other server and said that all was stored. The file has format version 2, because a program of version 1 (`v0.4.0-rc.2`) puts no token in it. That program refuses the file. A file of version 1 becomes version 2 when a server opens it. |
| 68 | What occurs when a writer sends `timer start` again, or when the clock goes back? | A start on a timer that operates changes nothing, so a script can run again. If the clock went back to before the start, the stop adds zero. A timer never loses time that it counted. A stopped timer has no `started` in the state, because an old start time has no meaning. |
| 69 | What does `countdown 14:30` mean? | The next 14:30 in the local time of the client, also when a change of the clock gives that hour two times. A deadline in the past is permitted and shows as overdue. If an update has a deadline and seconds, the deadline is used. |
| 70 | Why is the database format version 3? | A program of version 2, such as `v0.4.0`, does not know timers and countdowns. It refuses the file and does not change it. A file of version 1 or 2 becomes version 3 when a server opens it. |
| 71 | What does an end message do to a timer? | It stops each running timer for which the source sent the last update. A writer that forgot `timer stop` would else show a timer that counts without end, and it could not become stale. A countdown continues, because its deadline does not depend on the writer. A subsequent `start` continues the count. |
| 72 | What can the page say about time without a connection? | Nothing new. Ages, clocks and stale marks stay as they were at the loss, because the page does not know what the writers did. After the computer sleeps, the page makes a new connection. Its ages and clocks can be incorrect until that connection gives a state. |
| 73 | Does a stale register lose all its colours? | All but the mark of an error at its edge. The error is still there, and it can be the reason for the silence. Thus it also counts in the two badges. A stale register shows no rate and no time left, because the work has perhaps stopped. |
| 74 | Which scale does a trend line use? | From its lowest to its highest value. It shows the shape and not the size: a small change can fill the full height. The value is beside it as text. |
| 75 | Why is the area for badges always there? | A strip that moves makes the user select an incorrect tab. The cost is that a tab with a short name is wider. |
| 76 | What does the title of the page show? | The number of `blocked` registers in all tabs, because these wait for the user. Errors and stale registers do not show there. A number that the user cannot act on would hide the one that they can. |
| 77 | How do the panes of a group share the window? | With equal widths, in one or two rows if there is room. A usual window has the height for only two rows of small cells. The size of a register, and not the page, says what is important. The page does not change the sequence to fill empty places, because the user finds a tab by its position. |
| 78 | Why does the group view have only one scroll bar? | A pane that scrolls would hide a `blocked` register, and it would catch the finger or the wheel of a user who wants to see the next tab. The cost is that a tab with many registers is long. |
| 79 | Why can the user not remove a full tab in the group view? | The removal also erases the log, which the group view does not show. The user must see what they remove. |
| 80 | Can a register fill a gap in an earlier pane? | Yes. Without that, one large register would leave empty places that nothing can use. The reading order for the keyboard and a screen reader stays the sequence, so only the eye sees the difference. |
| 81 | Why do all cells become smaller when a tab without sizes gets its ninth register? | Eight at `medium` fill one pane. A rule that remembers the earlier size would make the layout depend on what occurred before, and two pages could show different layouts. A writer who needs a fixed size sends one. |
| 82 | Why does each Claude Code session have its own source and register? | Two sessions in one project would share a source, and the one that stops would end the other. The user must also see which session waits. |
| 83 | Why does the end of a turn send the end message? | The agent then does nothing until the user writes. Without the message it becomes stale after 10 minutes, and looks as if it died. The state `blocked` is only for a question that stops work in progress. |
| 84 | Why does a full tab forget finished registers and sources? | Each session is a new source and can leave registers. After some months the tab would be full, and new work would not show. The page is for work that continues, so old work goes first. A writer that was killed sends no end message, so 7 days without an update are sufficient. Registers of a writer that operates never go. |
| 85 | Why do the hooks of a session wait for each other? | They are separate processes. Without that, the end of a turn can arrive after the next prompt, and a session that works would show as idle. |
| 86 | Why do the hooks send so little? | The input of a tool and a prompt can contain secrets, and the page has no login. |

Decisions 1 to 8 are from 2026-12-26. Decisions 9 to 35 are from 2026-12-27. Decisions 36 to 67 are from 2026-12-28. Decisions 68 to 86 are from 2026-12-29.
