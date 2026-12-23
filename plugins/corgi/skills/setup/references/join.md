# Joining an existing setup: another laptop, or a server

Part of the `setup` skill. "The steps" are the numbered Steps in its `SKILL.md`.

A second machine is not a second setup. Paired as **peers**, two machines that watch the same
trackers agree on one leader per tracker: it runs the fixes, the bots and the routines and rings
the phone; the other records and stays quiet. Tasks move between them. Sessions stay per machine.
The user says "my new laptop", "the server", "join the cluster": this is the pass.

```
home laptop ◀── peers pulse, once a minute ──▶ new laptop / server
     │                                               │
     └──────────── the phone pairs with both ────────┘
```

**One command does most of it, from the machine already set up:**

```bash
corgi agent peers bootstrap me@build-1 --dry-run            # the plan, nothing sent
corgi agent peers bootstrap me@build-1 --with-tokens --lead # a server that does the unattended work
corgi agent peers bootstrap me@laptop-2 --lan               # a second laptop on the same network
```

Over ssh it installs corgi and claude, clones every workspace with a git remote (or `--workspace api`)
under the same names with its watch, models and routines, starts the daemon at login, sets linger and the
timezone on Linux, pairs the two as peers and, with `--lead`, hands the unattended work over. Tokens go only
with `--with-tokens`, inside the ssh session, never on a command line. `--dangerously-skip-permissions` is
for a server nobody answers (add `corgi agent harden` there). It ends with what is left by hand: `claude auth
login` and `gh auth login` on the other machine, and a stable tunnel. `--with-env` also copies each
workspace's git-ignored `.env` and the other local settings files a checkout needs to build; `--with-claude` copies every Claude account's
settings, rules, skills, memories, MCP servers and plugin list (never the login). Workspaces land at the same
place under the new home, so the Claude memories follow them; `--dir ~/dev` puts them all in one folder.

**No ssh to the other machine** (a new laptop beside this one, a teammate's machine) - pick one:

| how | here | there |
|---|---|---|
| over the network, both online | `corgi agent peers invite --setup --with-secrets` | the line it prints: `corgi agent peers join <url> <code> --import` |
| a file (AirDrop, USB) | `corgi agent peers export --out ~/Desktop/me.corgi --with-tokens --with-env --with-claude` | `corgi agent peers import --from me.corgi` |

The invite's setup window lasts 15 minutes and serves one machine once, over the paired (end-to-end
sealed) link; without `--with-secrets` it sends the workspaces only. The file is AES-sealed with a
passphrase printed once (or `CORGI_CARRY_PASSPHRASE`): say to type it there, never to send it with the
file. Both print what is left by hand: the logins this machine still lacks, `corgi agent up --at-login`,
a tunnel, and for a stack with databases `corgi db snapshot` there + `corgi db restore <file>` here.
Files already on the new machine are kept, never overwritten. A clone over ssh that fails falls back to
https (works once `gh auth login` ran).

By hand, or to check what it did:

1. **Steps 1 and 2 as above, on the new machine.** On a server: the curl installer instead of brew,
   `claude auth login` prints a URL to open anywhere and a code to paste back; [docs/agent.md](https://github.com/Andriiklymiuk/corgi/blob/main/docs/agent.md)
   "Running it on a server" is the full list (git identity, `gh`/`glab` login, the plugin, linger, TZ).
   Register the same stacks **under the same workspace names**: a task sent across looks for its
   checkout by that name.
2. **Logins are per machine.** `claude auth login` for each account (`--config-dir` for the
   second), `gh auth login` or `glab auth login`. Tracker tokens travel only when asked
   (`--with-tokens`, `--with-secrets`); otherwise `corgi agent watch auth <tracker>` again. The
   everyday peer link carries events, never tokens.
3. **Watch the same sources** (`corgi agent watch enable` with the same tracker and repos). Two machines
   that watch the same project are how corgi knows they are peers of one tracker; a workspace watched on
   one machine only is simply that machine's.
4. **A URL the other side can reach.** `corgi agent up --at-login` with a named tunnel (the table in Step 3 of `SKILL.md`),
   or `--http 0.0.0.0:8765` when both sit on one network. A server: `corgi agent install` for the unit,
   `loginctl enable-linger $USER` so it outlives the SSH session.
5. **Pair.** Scan the new machine's QR with the phone that already knows the first one: the phone
   introduces them as peers by itself. Without the phone: `corgi agent peers invite` on the first machine
   prints a URL and a ten-minute code, `corgi agent peers join <url> <code>` on the new one pairs both ways.
   `corgi agent peers` on either shows who is paired, awake and leading.
6. **Say who leads.** `corgi agent peers lead` on the machine that should do the unattended work, the one
   that stays plugged in: usually the server, or the laptop that stays home. The leader that goes silent
   for three minutes is replaced, and takes the lead back when it returns.
7. **Make the unattended machine fit for it:** `corgi agent init --dangerously-skip-permissions` (else a
   Bash step waits for an answer), `corgi agent harden`, `watch enable --isolate --prune-after 7d`, quiet
   hours, `export TZ=…` before `install`. `corgi agent doctor --away` is the list for a machine nobody
   touches for weeks: updates, lid, power, network, heat, the pulse.
8. **Reach it from the other one (optional, asked for):** on the machine to be opened,
   `corgi agent term on` and `corgi agent term allow "<other machine>"` for a shell; on a Mac also
   `corgi agent screen on` and `corgi agent screen grant "<other machine>" control` (Corgi Bar must run
   there), and "Wake for network access" in System Settings › Battery › Options (Energy on a desktop).
   Then Corgi Bar › Settings › Remote screen › Your other Macs and servers has Screen, Terminal and Wake;
   from a shell, `corgi agent term <peer>` and `corgi agent wake <peer>`. Never turn these on unasked.
9. **Verify on both:** `corgi agent peers` names the other side and says who leads each tracker;
   `corgi agent doctor` is green; the phone's board shows the other machine's sessions under
   "on <name>". `corgi agent task add "…" --on <peer>` puts a task straight on the other machine.

What does not travel: logins, transcripts, sessions and their permission prompts, the agent config of the
first machine (tokens, env files and Claude settings only when asked, above). What does: the board, the day's runs, ignores and mutes (`watch ignore` on one ignores on
both), tasks waiting for a run (after the home machine is silent for ten minutes, or `task send`).
