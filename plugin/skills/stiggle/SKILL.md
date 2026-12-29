---
name: stiggle
description: Report progress to the user's Stiggle page with the stiggle command. Use before you start work with several steps, a long command, a batch, a pipeline or a loop, when the user asks to see progress on the board, and when you write a script that takes more than a minute.
allowed-tools: Bash(stiggle *)
---

# Stiggle

Stiggle is a web page on which the user sees what all of their agents and scripts do. You send short updates with the `stiggle` command. It always ends in about a second with exit code 0, also when the server is down, so it cannot stop your work. Do not try to repair or start the server: continue without it.

## 1. Find the tab, one time

```bash
stiggle use        # without a name: shows the tab and the source, and changes nothing
```

Do not add other commands, such as `echo`, to a `stiggle` command. Then the user must permit it, and your work waits.

- **A tab is chosen:** do not ask. Go to step 2.
- **No tab is chosen, and a user can answer:** run `stiggle tabs`. Ask the user which tab to use, before the first update. Show the existing tabs as options, and a new name that fits the project, such as `website.build` (tab `build` in group `website`). Then run `stiggle use <tab>` in the top directory of the project. It writes a `.stiggle` file, so no later session asks again.
- **The user does not want a tab:** do not use Stiggle in this session, and do not ask again.
- **Nobody can answer** (you run without a user, or you are a subagent): do not run `stiggle use`. Send your updates from the top directory of the project. They go to a tab with the name of that directory.

## 2. Report

```bash
stiggle progress  files-parsed 40/200            # a bar
stiggle counter   rows-rejected inc              # a number that goes up
stiggle status    schema-check running           # idle, running, ok, warn, error, blocked
stiggle text      current-file orders.csv        # a short value
stiggle timer     test-run start                 # start, stop or reset
stiggle countdown rate-limit 5m                  # time to a deadline
stiggle log "Parsed batch 4"                     # one event
```

- Report what the user wants to know from a distance: how far, what now, what went wrong. Three to six registers are usually sufficient. Do not report each command.
- Name a register for what it measures: `files-parsed`, not `progress`. Other agents can use the same tab, and the same name is the same register. Use lowercase letters, digits and hyphens.
- Send the same name again to change it. When the work is complete, set the last value: `200/200`, or status `ok` or `error`.
- Send one register at most one time each second.
- Use `--size wide` for the one register that matters most. Send it with each update.
- Put `--` before text from a variable: `stiggle log -- "$MESSAGE"`.
- Remove a register that nobody needs any more: `stiggle rm <name>`. Do it also when the user starts different work in the same tab.
- All that you send is on a page without a login. Do not send secrets.
- Read what the command writes. A warning tells you how to correct the next command.

In a loop or a script, start one process and give it the commands. It never holds the loop:

```bash
n=0; total=$(ls *.csv | wc -l | tr -d ' ')
for f in *.csv; do
  parse "$f" >&2                                 # only commands may go into the pipe
  n=$((n+1)); echo "progress files-parsed $n/$total"
done | stiggle pipe
```

All that the loop prints goes to `stiggle pipe` as commands. Send the output of other programs to `>&2` or to a file.

If the loop cannot use a pipe, add `--every 2s` to `progress` or to `counter <name> set`.

## 3. When you wait, and when you stop

Look at the source that `stiggle use` showed. If it is `claude-` and 8 characters, such as `claude-1a2b3c4d`, and a tab is chosen, hooks do this part for you: they show the session as `running`, `blocked` or `idle`, and send `stiggle end`. Do not send these yourself. If no tab is chosen, the hooks only send `stiggle end`.

Without the hooks:

- Before you wait for the user, run `stiggle status <name> blocked "Which schema?"`. When the user has answered, set it to `running`.
- When the work stops, also when it failed, run `stiggle end`. Without it, your registers look as if you died.

**A subagent never runs `stiggle end`.** It has the same source as its parent, so it would end the parent too. It reports with its own register names and does nothing at the end.
