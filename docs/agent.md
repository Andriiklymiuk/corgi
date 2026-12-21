# Agent mode

Agent mode makes your machine an always-on, multi-repo host for Claude Code's
[Remote Control](https://code.claude.com/docs/en/remote-control).

It is opt-in. If you never run `corgi agent init`, nothing changes.

## What it is for

Remote Control already gives you a Claude Code session on your own machine,
driven from the Claude app or claude.ai/code. Two things stop it being the thing
you actually want:

1. **It is not always on.** Its docs are explicit: *"If you close the terminal,
   quit VS Code, or otherwise stop the `claude` process, the session goes
   offline"*. An extended network outage ends it too - in server mode, the one
   corgi supervises, *"Claude Code gives up after roughly 10 minutes and the
   `claude remote-control` process exits"* (an interactive session instead
   retries for as long as the outage lasts). Either way you have to remember to
   arm it again - and forgetting is the failure this exists to remove. Check the
   [Remote Control docs](https://code.claude.com/docs/en/remote-control) for the
   current wording; the exact deadlines move.
2. **It sees one directory.** A corgi stack is several repositories, databases,
   and the env wiring between them. Remote Control sees none of that.

corgi fixes exactly those two. It does not reimplement sessions, streaming,
approvals, or cost tracking - Remote Control does all of that well, and doing it
again would be worse.

```
  phone / claude.ai/code
        │
        ▼
  claude rc --spawn=worktree      ◄── supervised by corgi, not replaced
        │                                   │
        │ calls MCP tools                   │ restarts after the 10-minute exit,
        ▼                                   │ a crash, or a reboot; holds a wake lock
  corgi mcp                            corgi agent serve
        ├─► which stack is "the recipe app"?
        ├─► a worktree per repo, one branch
        └─► one diff across every repo
```

## Quick start

One command does the whole phone-startable setup - register this workspace (a
corgi stack **or any git repository** - no compose file needed), start the
daemon + MCP + tunnel + pairing, and print a QR (and the pairing code):

> A registered workspace is phone-startable, so register directories you mean to
> work in. In particular, if your `$HOME` is itself a git repo (dotfiles), running
> `agent up` there registers your entire home directory - probably not what you
> want.

```bash
cd ~/dev/your-stack
corgi agent up                   # register + daemon + tunnel + pairing, prints a QR
corgi agent up --at-login        # the same, and it all comes back after a reboot
```

Everything `agent up` starts is **detached**, so it survives crashes and the
Remote Control network timeout - but not a reboot, unless you say so once.

### Surviving a reboot

`--at-login` installs the platform service (launchd / systemd) **and** records
this up, so the daemon repeats it when it next starts itself: the MCP endpoint,
the tunnel and the pairing server come back with it. In a terminal, a bare
`agent up` offers the same thing once and remembers your answer.

`corgi agent install` on its own is the daemon half only - supervised sessions
come back, the endpoint your phone talks to does not. Run it after an `up` and
it adopts that up; run it on a machine that has never done one and it says so.

```bash
corgi agent up --at-login        # daemon + endpoint + tunnel at login
corgi agent up --at-login=false  # stop doing that (the service is left alone)
corgi agent uninstall            # remove the service entirely
corgi agent status               # "start at login: launchd - daemon, MCP endpoint and tunnel"
```

A quick tunnel gets a **new URL** each time it comes back, so the phone has to
re-pair. Pair a named tunnel with it (`--tunnel-hostname`) and the URL after a
reboot is the one already saved on the phone.

Or do it step by step:

```bash
cd ~/dev/your-stack
corgi agent init                 # register AND enable this stack
corgi agent install              # start at login (launchd / systemd)
corgi agent status               # what is running, and under which account
```

### Which path the phone should use

Pick by where the phone will be, not by which tunnel sounds best:

| where the phone is | run this | URL to save on the phone |
|---|---|---|
| on the same Wi-Fi | `corgi agent up --http 0.0.0.0:8765` | `http://<lan-ip>:8765/app` |
| anywhere, domain on Cloudflare | `corgi agent tunnel setup corgi.yourdomain.com` | `https://corgi.yourdomain.com/app` |
| anywhere, no domain | `corgi agent tunnel setup <yours>.ngrok-free.dev --provider ngrok` | that host + `/app` |
| one-off, re-pairing is fine | `corgi agent up` | changes on every restart |

The Wi-Fi row uses no tunnel, no DNS and no provider, so it is the fastest and
the least breakable - reach for it first when you are at home. The launcher is
token-protected either way, so serving it on the local network is not serving it
to the internet. The middle two rows keep a fixed origin, which is what keeps
the phone paired across restarts; the quick tunnel does not.

### What the launcher looks like

The same page on a phone and in a browser (`corgi agent dashboard` opens it
here), light or dark as the device is set. Seven tabs:

| tab | what is in it |
|---|---|
| **Ideas** | the idea pages, with Share |
| **Agents** | a **New chat** box (prompt, window, model, account) when the machine has editor windows open, each account's five-hour window, and every live session with Allow / Deny / Send under it (see "Typing into a session from elsewhere") |
| **Board** | a card per ticket: Inbox, Ready, Running, Blocked, Review side by side on a wide screen and stacked on a phone; Done is below them, shown on request. **Show all** opens a long description in place, **Comment** writes to the agent on a task, **Add a task**, **History** |
| **Repos** | a row per repo, below |
| **Inbox** | what waits for you, by workspace, and what corgi did. Tick rows to move, ignore or ship them together; a routine's row has **Read the report** |
| **Laptop** | commands to run on the machine, to copy |
| **Settings** | the connector, this browser, paired devices, doctor |

A row per repo: a dot, the repo, the checkout under it, what it is doing,
what it has cost, and the running session on its own line - tap that line and
the conversation opens. The button on the right is **Open** when a
session is up and **Start** when it is not. Under it sit the controls that
change something: **Sessions** (the full list, the timeline, and everything the
daemon knows about that workspace), **Open in** (app / browser / chrome),
**Options** (account and starting name), **Stop**, **Hide**.

The dot is the state, and the line under the path spells it out:

| dot | state |
|---|---|
| green | a session is running (`N live`) |
| green ring | `online · no session` - reachable, nothing opened yet |
| indigo | `starting` - supervised, nothing registered yet |
| amber | `needs you` - a permission prompt or a question is blocking it |
| red | `will not start` - the daemon refused, and the reason is on the row |
| red | `disabled after repeated failures` - the daemon stopped retrying |
| grey | nothing running here |

That line also carries what the laptop always knew and the phone did not: how
long the session has been up, how many restarts it took, which account it runs
under, and - when Claude Code says so - what it is **waiting** for (*waiting:
allow or deny the edit*). Next to the path is the branch, with a `*` when the
checkout has uncommitted work, which is the fastest way to tell two clones of
the same repo apart.

The **Sessions** panel ends with **This repo**: checkout, account,
how long it has been supervised and what started it, restarts and the last
exit cause, whether the machine is being held awake for it, and its pid. The
same facts `corgi agent status` prints on the laptop.

The list refreshes itself every 15 seconds while the page is on screen, so a
name, a state or a session that changed on the machine shows up without a
reload. It holds still while a **Sessions** or **Options** panel is open, while
a comment is half typed and while rows are ticked, so a refresh never takes
what you were doing with it. With the laptop asleep or offline it says so and
offers **Try again**.

### A launcher URL that never changes

The default is a Cloudflare **quick tunnel**: free, no signup - and a **new random
URL every restart**, so the phone bookmark goes stale whenever `agent up` reruns.
For a permanent URL, use a **named tunnel**:

```bash
# one-time (free Cloudflare account + a domain on it):
cloudflared tunnel login
cloudflared tunnel create corgi-agent
cloudflared tunnel route dns corgi-agent corgi.yourdomain.com

# then always:
corgi agent up --tunnel-name corgi-agent --tunnel-hostname corgi.yourdomain.com
```

Both flags: the name picks the tunnel, the hostname is the URL corgi prints
(cloudflared does not report it). The launcher then lives at
`https://corgi.yourdomain.com/app`, and because the origin never changes the
phone stays paired across restarts.

`agent up` remembers the settings it last ran with, so from then on a bare
`corgi agent restart` keeps the named tunnel. Pass the flags again to change
them; `--tunnel-hostname ""` goes back to a quick tunnel.

Two things soften a quick tunnel (2.22.3). `agent up` says out loud, under
the QR, that the address changes on every restart and how to get one that
does not - the same words `--json` carries as `quickTunnel: true`, and the
phone's connection sheet repeats them for an address it recognises as a
free shared domain. And when the address *does* change - a reboot with
`--at-login`, an `agent restart` - the daemon pushes the new one to every
paired phone (`category: relink`), and the app moves the laptop to it,
keeping its token and its key: no QR, no pairing, the board is back on the
next read. A phone that had no push token registered still needs the new QR.

No domain on Cloudflare? ngrok's free tier already gave your account one static
`*.ngrok-free.dev` **dev domain** and needs no DNS work. You cannot choose its
name - picking one is a paid feature - but the assigned one never changes:

```bash
brew install ngrok
ngrok config add-authtoken <token>   # dashboard.ngrok.com → Your Authtoken
# dashboard.ngrok.com → Domains → copy the row tagged `dev domain`, then:
corgi agent up --provider ngrok --tunnel-hostname <yours>.ngrok-free.dev
```

The first time the phone opens the page, ngrok's free tier shows its own
"you are about to visit" interstitial once; tap through. The launcher's own
requests carry the header that skips it, so pairing and the buttons work.

Either way the launcher lives at the same hostname forever - save it to the
phone's home screen once. One command does the whole setup and remembers it:

```bash
corgi agent tunnel setup corgi.yourdomain.com                  # cloudflared
corgi agent tunnel setup <yours>.ngrok-free.dev --provider ngrok
```

Per-service stable tunnels: [docs/tunnel.md](tunnel.md#stable-urls-named-mode).

One more knob worth knowing: a workspace's Claude **default model** is not corgi's
to pick - `claude remote-control` takes no model flag; you choose it per message in
the Claude app. But the `model` setting in that workspace's config dir
(`<configDir>/settings.json`) sets the default a new session starts with, and it
rides along with `--config-dir` / profiles automatically.

### What the daemon does not do: open a conversation for you

`claude remote-control` pre-creates one session in its directory the moment it
starts - somewhere to type - and leaves that session in claude.ai's list, offline,
when it stops. Supervised across four workspaces, restarted at login, after the
ten-minute network exit and after every `corgi agent restart`, that is a list full
of `corgi · main · 10:00`, `corgi · main · 13:26`, … rows nobody ever opened.

So a server the daemon starts on its own runs as a **device**: it registers with
claude.ai and opens no session (`--no-create-session-in-dir`). Sessions come from
where you actually ask for one:

- the Claude app's **device list** - pick the machine, new session, it lands in a
  worktree of that workspace;
- the launcher's **Start** - corgi swaps the device server for one that opens a
  session and hands you the link;
- `corgi_session_start` / `corgi agent session start` - the same swap.

Those sessions are named `<workspace>-brave-otter` instead of
`<hostname>-brave-otter`, so a list from three repos on one laptop still says which
is which. **Stop** on a session that belongs to an autostart workspace ends the
session and puts the device back - the machine stays reachable.

`corgi agent status` shows the resting state as `online` with *device only · no
session opened at start*; the launcher row says *online · no session* with a green
ring, and its button is **Start**. A restart of the daemon now leaves nothing
behind on claude.ai.

Want the old behaviour for one workspace - a session already waiting in the list the
moment the daemon is up? Trusted config, per workspace or under `defaults:`:

```yaml
workspaces:
  corgi:
    autostart: true
    autostartSession: true
```

A Claude Code older than the flag rejects it as an unknown option; the daemon notices
on the first exit, drops the flag, starts again at once with the session and says so
in `corgi agent status` (*note: this Claude Code predates …*). Update Claude Code to
get the device-only behaviour back. The rows an older corgi already left behind are
ordinary offline sessions - archive them from the claude.ai list once; new ones will
not appear.

`corgi agent scan <dir>` registers stacks it finds but **does not enable them**.
Supervision is opt-in per workspace: scanning a projects folder should not
quietly spawn a Claude session for every stack in it. Run `corgi agent init` in
the ones you actually want running.

Then open the Claude app. Nothing to arm.

To check it can work before committing to it:

```bash
corgi agent doctor
corgi agent serve --foreground   # run it in this terminal and watch
```

## Commands

| command | what it does |
|---|---|
| `corgi agent up` | one shot: register + daemon + tunnel + pairing, prints a QR |
| `corgi agent init` | register this stack, write `.corgi/agent.yml`; the Mac app's **+** next to Workspaces does the same for a folder it is pointed at (`POST /launch/workspaces {path, id}`, 2.28.4) |
| `corgi agent scan <dir>` | find stacks under a directory and register them (does not enable) |
| `corgi agent serve` | supervise Remote Control for every enabled workspace |
| `corgi agent install` / `uninstall` | start (or stop starting) at login - daemon only |
| `corgi agent up --at-login` | the same, plus the endpoint and tunnel that up used |
| `corgi agent awake [on\|off] [--for 6h] [--display on]` | keep the machine awake for the daemon's whole life, or until a clock (`--for 6h`); read live, no restart. `--display on` keeps the screen lit while the lid is open; with the lid closed the display is held awake whatever the setting, or macOS pauses the agents once it counts the display as asleep (2.35.0). `corgi agent awake` names a stray caffeinate of yours (2.31.32) |
| `corgi agent heat [auto\|pause\|off]` | what hot does: at 40°C battery (or a CPU held under 60%) no new fix starts, one push; at 45°C the sessions pause (SIGSTOP) until it cools, with a push, and resume under 38°C with another. `auto` pauses only with the lid closed, `pause` always, `off` never. With the sudoers rule, Low Power Mode while warm, and sleep at 50°C with the lid closed (2.31.32) |
| `corgi agent hotspot ["<wifi name>"\|off] [--password] [--budget 2GB]` | after 90 s offline the daemon joins your phone's hotspot and retries on a backoff; a push says how long it was offline, and another when Wi-Fi is back with how much the hotspot carried. Past the budget (2 GB unless you say) no new fix starts until Wi-Fi is back. An iPhone of yours joins without a password; `--password` keeps another network's in the login keychain (2.31.32) |
| `corgi agent status [--json]` | what is running (`online` = device with no session yet), the launcher and connector URLs, restarts, which account |
| `corgi agent doctor [--json] [--away]` | can this work here, and what to fix; `--away` adds what matters when nobody touches the machine for weeks (2.28.31). A watched workspace's Slack tokens are asked whether they still work, so a revoked one shows here and not at the first announce (2.31.20) |
| `corgi agent away [--dry-run] [--pulse <url>]` | the away doctor, with every corgi-side fix applied: a digest routine per watched workspace, worktrees + pruning + harden where fixes run unattended; then the sudo lines only you can run (2.28.31) |
| `corgi agent container [up\|shell\|logs\|stop\|down\|status] [--host ssh://…] [--clone <git url>] [--docker]` | the daemon in a Docker container, here or on a server over ssh: image with corgi, Claude Code, git, gh; volumes for the agent dir, the clones and the Claude login; a token asked once (2.31.35) |
| `corgi agent pulse [url\|off]` | a dead-man ping every five minutes to a healthchecks.io / Uptime Kuma push URL, so a service alarms you when the machine goes quiet (2.28.31) |
| `corgi agent workspaces` | list, `forget`, `relocate` |
| `corgi agent resolve <name>` | what "the recipe app" resolves to |
| `corgi agent brief [id]` | what the last session was working on before it restarted |
| `corgi agent logs <workspace>` | the session timeline: starts, exits and why, links |
| `corgi agent restart` | `down` + `up --fresh` in one - run it after `corgi upgrade` |
| `corgi agent tunnel setup <host>` | one-time permanent-URL setup, remembered for later runs |
| `corgi agent hooks enable` / `disable` | notify when a session needs you, and name sessions after what you ask them |
| `corgi agent track enable` / `disable` | track every Claude session on the machine: the board for a Stream Deck, tab titles, `focus` |
| `corgi agent sessions [--json\|--watch\|--grouped]` | the board: one line per key, status, account, where the terminal is; `--grouped` folds it by ticket or branch - the sessions, workspaces, worktrees and PRs of one piece of work in one block, the same `groups` sessions.json carries (2.28.27) |
| `corgi agent focus <session>` | bring that session's window to the front and reveal its terminal tab |
| `corgi agent pin <key> [--off]` / `page` / `rescan` / `windows` | reserve a key, turn the overflow page, adopt untracked sessions, list connected editor windows |
| `corgi agent board [--slots N]` | the board's size, or set it - applied to a running daemon at once |
| `corgi agent new [--window ID] [--workspace ID] [--prompt "…"] [--bot NAME] [--model M] [--profile P] [--isolate] [--agent codex]` | open a new agent session in the editor window in front (the "+" key), or in a workspace's window, with a first prompt, as a bot, under a profile - what the phone's New chat sends through `POST /launch/new`; the terminal runs `corgi agent claude`, or `corgi agent codex` with `--agent codex` (`{agent}` on the route; 2.30.17) |
| `corgi agent status --json` | the daemon's status plus `usage[]` (tokens today / this week per workspace, with its `configDir`), `accounts[]` (per Claude account, the /usage picture Claude Code last cached: 5-hour and 7-day percent used and reset times) and `dashboardUrl` - what corgi-bar and the deck read |
| `corgi agent claude [--profile P] [--isolate] [-- args]` | run Claude Code for this folder's workspace: its account (`configDir`), binary and permission mode; plain `claude` outside every workspace. `--isolate` first gives it a worktree of its own |
| `corgi agent watch pr <ready\|merge\|close\|approve\|request\|comment> <ref\|url> [words]` | a pull request from wherever you are: the first three on one of yours; approve, ask for changes on, or comment on any the inbox knows - the one somebody asked you to review first of all (the phone's ticket sheet has the same buttons; 2.22) |
| `corgi agent watch pr threads <ref\|url>... [--all] [--json]` | the open review threads of one or several pull/merge requests - file:line, the thread id and the root comment id a reply goes to, every note - plus each reviewer's latest review summary; `--all` adds resolved ones. On GitHub it also shows what people wrote under the pull request outside any review (2.78). What an address-review pass reads first, GitHub or GitLab, in one call (2.31.20) |
| `corgi agent watch moved [--since 24h] [--json]` | every ticket that changed column since then, newest first, with who moved it - read with corgi's own tracker token, so the digest has ticket moves when the tracker's MCP wants a sign-in (2.31.20) |
| `/corgi` (the `corgi-band` mod) | inside Claude Code: a pane with every live session (waiting first, **Focus**), the tickets that want a person (**Work on it**), the stack of this folder and the budget; the band above the prompt shows the sessions waiting on you and what this turn posted, moved or pushed, each ✓ or ✗ with the error. `corgi-guard` refuses `set -- $pair` and `rm -rf` on corgi worktrees with the fix. `/plugin install corgi-band@corgi` / `corgi-guard@corgi` (2.31.22) |
| `corgi agent watch work <ref> [--isolate]` | what **Work on it** on the phone runs: a session on that ticket, in the window in front |
| `corgi agent dismiss <session>` | take a done, idle or closed session off the board until its next event (a closed chat whose process lingers) |
| `corgi agent send <session> [--enter] <text>` | focus a session and type into it (`--enter` sends it); integrated terminals via the VS Code extension, iTerm2 and Terminal.app via AppleScript, tmux panes via `send-keys` on any OS |
| `corgi agent answer <session> allow\|always\|deny` | answer the permission prompt a session is waiting on; risky commands (rm, sudo, --force…) are refused unseen |
| `corgi agent note <session> [text\|--clear]` | your own line under a session on every board |
| `corgi agent pair [--viewer] [--file] [--mint]` | a fresh pairing window on the running server - the QR again, a read-only one, or a `.corgipair` to AirDrop to the phone (2.22.4). `--mint` prints a launch code with no daemon at all: `corgi agent up --pair-code <code> [--pair-ttl 1h]` on a headless host opens its first window on that code, so a phone prepared ahead pairs a server nobody types on (2.28.27) |
| `corgi agent mute [1h\|30m\|off]` | nothing rings for a while - no toast, no push, no permission ping; the inbox and the board go on, and `sessions.json` carries `mutedUntil` so a key or a bar shows the bell crossed out (2.22) |
| `corgi agent transcript <session> [--after N] [--why]` | a session's conversation from the command line, the way the phone's chat reads it - what an editor panel polls (2.22). `--why` folds it into steps: what the agent said, the tools it ran on it, the files it touched - plan step, tool call and diff side by side; `POST /launch/transcript {why:true}` gives the phone the same (2.28.27) |
| `corgi agent attempts [ref] [pick <ref> <n>]` | the sessions a fan-out opened on a ticket (`watch work --attempts 3 --models opus,sonnet`), side by side - status, changes, tests, done-when, cost, PR - and keep one (2.22) |
| `corgi agent event <start\|prompt\|tool\|done\|fail\|permission\|stop\|end>` | one event from an agent that is not Claude Code - Codex, Gemini CLI, your own - so its session sits on the board with the agent's name, its tool's risk word and its host (2.22) |
| `corgi agent lesson add\|list` | what the workspace learned the hard way, one line each, outside the repo; `watch enable --lessons` has the daemon write red done-when checks and failed bot runs; a run that answers a review writes the rule behind each finding; the context hook hands every new session the newest twenty (2.22) |
| `corgi agent bot add\|list\|show\|rm\|open <name>` | named sessions you come back to: a workspace, a persona (the soul, appended to the system prompt), a model, an account, a worktree of its own - and the conversation it last had, resumed. `corgi agent claude --bot reviewer`; the phone's, the bar's and the editor's "+" list them. With `--on pr.review,ci.failed` a bot also **acts on its own**: an unattended run under its soul when that event arrives in its workspace, filed under its name (`bot show` lists its runs; the phone's bot sheet too). `--template reviewer\|fixer\|shipper\|chief\|proactive` fills a bot from a ready-made one (2.21; `proactive` runs on a clock, see `routine add suggest --bot proactive`, 2.28.11). A run that fails gets one more try a model up - haiku → sonnet → opus - and the record says `retry`; `bot show` sums a ledger (`roi`: runs, failed, retried, PRs and how many merged, the bill) so a person can tell whether the reviewer earns its keep (2.22) |
| `corgi agent ask "<question>"` | the chief: one question about the board - what to look at first, what is blocked, who is on what - answered in a few lines by a short claude run on this machine (haiku; it sees sessions, inbox, kanban, workspace names, nothing else). The phone's Ask box, Telegram's `/ask` |
| `corgi agent stream [enable\|disable] [--workspace X\|--all]` | which workspaces a paired phone may read as a conversation (off by default); the phone's Chat sheet, `POST /launch/transcript` |
| `corgi agent awake --display on` | the wake lock keeps the display lit as well (`caffeinate -d`) while the lid is open: the lock screen comes from the display sleeping, which the plain lock (`-i -m -s`) does not stop - what people ran `caffeinate -d` by hand for. `keepDisplay` in the user config, read live (2.25; lid-aware and no restart since 2.31.32) |
| `corgi agent ask --diff <session> [question]` | the chief reads the session's branch (files, counts, patch - bounded) and answers three plain lines and `risk: low\|medium\|high - why`; the phone's **Explain** on the diff sheet (`POST /launch/ask {session, diff:true}`); same gate as the diff: `corgi agent stream enable` (2.23) |
| `corgi agent claim <file>... [--release] [--session <id>]` · `corgi agent claims` | a session says which files it is on - advisory, nothing is locked: a session starting in the same repository (any worktree of it) reads the claims in its context and leaves those files alone or asks first; the daemon rings once when a session edits a file another claimed. A claim ends with `--release`, when its session leaves the board, or after a day (2.25) |
| `corgi agent timeline <session>` | one scroll of a session's story: every prompt, the tool calls between them folded into bursts, what it said, the test runs and the gate, the pull request with its checks, reviews, comments, hand-overs and merge - joined from the transcript, the board and the watch; the phone's Timeline (`GET /launch/timeline?session=`, same gate as the transcript) (2.25) |
| `corgi agent top` | the board in the terminal, live, like top: every session with its standing, what it is doing and its spend, the ones that need you first, refreshed every second; `j`/`k` move, `a` allow, `d` deny, `i` interrupt, `o` open, `q` quit - each through the daemon like a press on the phone. For a laptop with no menu bar (2.24) |
| `corgi agent cost --by repo\|day\|bot [--days N]` | tokens by workspace, by day, or by bot - the daemon's day ledger (every live session's tokens booked to its workspace as the sweep counts them) plus the fix log (what each unattended run said it cost, with dollars); the phone's repo sheet draws the last 14 days (`GET /launch/cost`) (2.24) |
| `corgi agent scorecard [--days N] [--repo <ws>]` | what the unattended runs came to, by workspace and kind: pushed, green (the checks passed after the run), replied, nothing, blocked, failed - from the `Outcome:` line each run now ends with; names a kind that mostly finds nothing to do (`GET /launch/scorecard`) (2.31.6) |
| `corgi agent left [--done <id>] [--all]` | what unattended runs left for a person: each run ends with a `## Left for you` list, and corgi ticks an item off itself when it sees it happen - the checks of the pull request went green, the pull request merged; `--done` ticks the rest. On the board as `left`, `GET`/`POST {id} /launch/left` for the phone. Runs before 2.32 are read back from their logs (2.32.0). Trouble with the run itself is listed there too, even when the run worked around it: a missing file, a login that did not work, a tool that failed without an error. Every unattended run and bot run is also told its time limit and the clock time it is cut off at, so it paces the work and ends cleanly instead of being cut mid-step (2.74.2) |
| `corgi agent selfcheck [--days N] [--workspace .]` | what kept going wrong in the unattended runs: checks they skipped and why (no database, a tool missing, no device, no live service, tests not run), machine failures, money on runs that found nothing, items still left for you - each with the runs behind it and what corgi does about it. A read-only routine (digest, lessons, retro) that only talks about a problem is not counted (2.67). Looked up, never rung (the Monday message went in 2.33.6); on the board as `selfCheck` (2.32.0) |
| `corgi agent cap --repo <ws> <tokens\|off>` | a tokens-per-day budget for one workspace (`dayCap` in its watch config); the daemon rings once when a day's sessions pass it (2.24) |
| `corgi agent guard install\|uninstall\|check` | a git pre-push hook for this checkout: a session on the branch whose done-when gate is red, or whose last test run went red, stops the push and names the command; a branch with no session on it is not its business; `CORGI_FORCE=1 git push` goes through (2.24) |
| `corgi agent lesson promote <n> [--pr]` | writes lesson n into the workspace's `CLAUDE.md` under a `## Lessons` heading, once - where every session reads it, not only the ones corgi starts; `--pr` puts the line on a `corgi/lesson-…` branch in a worktree of its own and opens a pull request (2.24) |
| `corgi agent pr-body <session> [--apply]` | the pull request description from the session that made the branch: what was asked (ticket + first prompt), the commits, the files with their counts, the last test run - scrubbed like the transcript; `--apply` writes it onto the pull request the session opened, with the watch's forge token (2.24) |
| `corgi agent undo <session> [--worktree] [--yes]` | a run went the wrong way: drops every uncommitted edit and new file in the session's own worktree (`git checkout -- .` + `git clean -fd`); `--worktree` removes the worktree and its `corgi/<ref>` branch too. Only a session with a worktree of its own - one on your checkout is refused, a working one is interrupted first; asks unless `--yes`. The phone's Undo (`POST /launch/undo`) holds to confirm (2.24) |
| `corgi agent turn <session> <message>` | one headless turn for a session whose terminal is gone - `claude -p --resume <id>` in its own checkout under its own account (acceptEdits, log in `watch/runs/continue-<id>.log`); the board keeps the last 20 ended sessions (`ended[]`) so a phone can still read and write to one; `watch enable --headless` lets a phone message do this on its own (2.23) |
| `corgi agent interrupt <session>` | Escape into a working session, as you would press it: the turn stops, the session waits; nothing is closed. The phone's and the bar's **Interrupt** (`POST /launch/interrupt`) |
| `corgi agent cap [<session>] <tokens\|off>` | a token budget every session runs under (`cap 50M`), or one session's own (`cap <session> 20M`); passing it rings once and the row says *over budget* - nothing is stopped |
| `corgi agent usage [--json\|--watch]` | every account's 5-hour and 7-day windows, the pace and when they run out, today's tokens by model, how long sessions waited on you |
| `corgi agent claude --profile auto` | start under whichever of the workspace's listed `accounts:` has the most 5-hour budget left |
| `corgi agent carry <session> --profile P` | continue a session under another listed account, conversation included (copies the transcript, resumes it in a new terminal). `--fork N [--prompt … --prompt …]` opens N sessions that all continue this conversation (`claude --fork-session`), each with its own first message: read the code once, build N things on it; the original keeps running (2.28.27). `--to codex` (or `--to claude`) hands the work to the other agent: always a fresh start in the same workspace from the handoff packet, allowed only where the workspace lists that agent in its `agents` order; the phone and the Mac have the same button (2.30.17) |
| `corgi agent digest [--send]` | today's one-message summary; with `digestAt: "20:00"` in the agent config the daemon sends it once a day where notifications go - and, from 2.22, to the phone as a push that opens the brief (`/launch/brief`: the digest plus the standup since yesterday). The brief's **Share** draws a card from `/launch/card` - a fortnight of activity, today's numbers, the waits - with no workspace, ticket, prompt or title on it (2.22.6) |
| `corgi agent watch [enable\|disable\|run\|hooks\|auth]` | poll Linear/Jira and GitHub/GitLab for new issues, comments and reviews; notify, or run the fix skill; webhooks for instant events. `--hand-over` types a review comment, an asked-for review or a red build into the session already on that branch; `--auto-merge` merges a pull request of mine the moment the forge says checks ✓ and approved (2.21; both also flip from the phone, no restart); `--auto-allow reads` answers a read-only permission prompt itself; `--done-when "go test ./..."` runs the workspace's checks when a session stops and types a red one back; `--compact-at 85` sends /compact to a full session when it stops; `--rebase` rebases a stopped session's clean branch when main moved (2.22); `--rerun-ci` reruns the failed jobs of a red build once before it is worked on or handed over - a runner that died is not a bug in the branch; the second red on the same run goes the usual way (GitHub; 2.23); `--auto-carry` carries a session that hit its five-hour quota to another of the workspace's accounts with budget - transcript copied, a new terminal resuming it there, once per limit, only profiles the `accounts:` list names (2.23); `--slots 3` lets three unattended runs go at once in the workspace, each in worktrees of its own (it turns on `--isolate`; the hour and day caps, quiet hours and days off still count across all of them; 2.23); `--after-merge "Ready for QA"` moves the ticket there once every pull request of its run is merged, `--after-merge-subtasks Done` sends a subtask elsewhere; `--batch 3` lets tickets arriving within 90 s share one run (2.28.35) |
| `corgi agent standup [--since 24h] [--write]` | what you asked Claude and what got committed, per workspace; `--write` has `claude -p` turn it into three sentences |
| `corgi agent down` | the mirror of `up`: the daemon and the detached MCP server go down, the public URL with them (`stop` stops only the daemon) |
| `corgi agent continue [on\|off]` | a session that hit a usage limit waits on a clock, not on you: the daemon plans a resume from the account's reset time (or the reset in the limit message when the usage numbers are old), types "continue" when the window is back, gives up after a few tries; the key says *continues 14:02*. A session in the Claude Code panel is continued through the corgi VS Code extension (2.29+, macOS: it fills the chat box and presses Return, so VS Code needs Accessibility once). Claude Code 2.1.234+ waits out a limit on its own at your own terminal; corgi sees that continue as *clock*, and steps in where Claude Code does not wait (Remote Control, `-p` runs, a reset while the Mac slept, the setting off). Needs the 2.33.9 hooks: `corgi agent track enable` once after updating. A session the daemon itself runs (`corgi agent`, no terminal to type into) gets Claude Code's unattended retry mode instead: the request waits out the limit, checks every five minutes whether it lifted early, and gives up on a reset more than six hours away (`CLAUDE_CODE_RETRY_WATCHDOG`; set it yourself in the daemon's environment to override); off when `corgi agent continue off`. On macOS `continue on` also puts that mode into the launchd environment (`launchctl setenv`), so VS Code panel and terminal sessions started after a restart wait out their limits themselves instead of relying on a window in front; `continue off` unsets it |
| `corgi agent dashboard [--print]` | open the dashboard in this machine's browser, authorised on the way - no QR for a browser that can already read the daemon's files |
| `corgi agent approve <code>` | approve a Claude connector sign-in whose consent page showed a code - proves you are at the machine ([docs/mcp.md](mcp.md#add-corgi-to-claudeai-desktop-or-the-phone)) |
| `corgi agent today [--since 8h] [--write] [--json]` | what has been done today since midnight: commits, prompts, the watch's unattended runs and their pull requests; `--json` adds `waits` (how often sessions waited on you) and `days` (a fortnight of sessions, prompts and tool calls per day) - the numbers the phone's share card draws. The days come from the daemon's own ledger, `days.json` in the agent dir, fed by the tracking hooks; a daemon that has none reads a fortnight of transcripts once to fill it (2.22.6) |
| `corgi agent task add\|list\|move\|done <…>` | a ticket you write yourself - title, body, workspace - kept on this machine and shown on the same board as the tracker's: Todo, Doing, Review, Done. `watch work TASK-3` and the phone's **Work on it** start a session on it; nothing about it reaches a tracker. `--from "<id or link>"` names what it was made from (a mail, a chat message, a wiki page): a second add from the same source adds nothing, so a sweep is safe to repeat (2.59.0) |
| `GET /launch/watch-status` · `GET /launch/status` | `corgi agent watch --json` and `corgi agent status --json` over the launcher, for a client on the machine that cannot run corgi - the Mac app from the store, sandboxed. `corgi agent pair --file` writes `localUrl` into the `.corgipair` for it (2.28) |
| `GET`/`POST /launch/profiles` | the account profiles, and one added as `corgi agent profile add <name> --config-dir <dir>` would - the Mac app's **Add account** (2.28.4) |
| `corgi agent watch prune [--older-than 7d] [--dry-run]` | remove the worktrees of isolated runs finished that long ago; the branch and any dirty worktree stay. `watch enable --prune-after 7d` does it from the daemon, hourly (2.28.14) |
| `corgi agent watch enable --plan-review always\|risk>=N\|off [--workspace X]` | the stories skill waits for a human on the spec before it cuts a branch - always, or when the story's risk forecast reaches N of 10. Asked with a question the phone can answer. Off by default: nothing changes until you turn it on. `planReview` in `corgi_watch_switches` / `corgi_watch_set` too (2.28.27) |
| `corgi agent watch enable --night-shift [--workspace X]` | the quiet hours stop ringing, not working: fixes and routines run through them as by day, every word about them is held, and one "N while you were away" says it all when the quiet hours end, without the rows a run, a `watch done` or a merge already dealt with. A chat that waits on you says so on the computer at once and is never held for the morning (2.78.2). A review a run answered is a line only when it leaves something for you to decide (2.78.2): a merge order or a wait for CI is not, and stays in `corgi agent left`; the line says answered, not fixed, and names the first thing to decide (2.78.5). Days off still sleep. The phone's repo sheet has the switch (2.31) |
| `corgi agent lid [on\|off\|lock\|shutdown] [--hours 08:00-23:00]` | a laptop left closed in a room says when it wakes or its lid opens, by day (inside `--hours`; at night the one opening it is you): one push per opening, never twice in ten minutes. When it was not you, the push has Lock (screen saver, password to get back in) and Shut down (as the Apple menu does) behind Face ID; neither needs root, neither is stopped by a `caffeinate` in a terminal or `pmset disablesleep`. `lock` and `shutdown` work from here too. Restart the daemon after on/off (2.31). `corgi agent lid sleep` sleeps the laptop where the Apple menu cannot: `SleepDisabled` (set so the lid may close) makes macOS ignore the Sleep menu; with the sudoers rule corgi clears the bit, sleeps, and sets it again at the wake. The low-battery holds apply only with the lid closed (2.31.33). Whatever the setting, a closing lid holds the display awake while the agents need it (2.35.0), mutes the Mac until it opens, and says so when it closed on battery; a second display in clamshell mode leaves all that alone (2.31.32) |
| `corgi agent watch enable --silent [--workspace X]` | this workspace's watch keeps quiet: fixes run, the inbox and the kanban fill, but nothing rings - no toast, no phone push - until `--silent=false`. For a repository where comments and reviews should just get fixed. A permission prompt in a live session still rings. `silent` in the phone's repo switches too (2.28) |
| `corgi agent watch enable --mute requests,chat [--workspace X]` | these kinds never send a message here, the rest still do: `requests` (pull requests somebody asks you to review), `chat`, `reviews`, `comments`, `tickets`, `prs`, `ci`, or a kind like `pr.review`. The runs go on and the inbox keeps the row; `--mute none` rings for everything again (2.78) |
| `corgi agent watch enable --review-replies [--review-skip owner/repo]` | a review channel answered the way a teammate does it: after the review, one word in the thread - `Approved` with a check mark on the post, or a short `Some comments` (the wording changes from post to post unless `comments:` sets one). When someone answers `fixed` under comments of mine, the pull requests get a second look and the thread gets `Approved` once they are good. Under a post of mine, `Fixed` goes in once the watch fixed the comments on its pull requests; the post is known from the moment `chat announce` sends it, or from the watch reading the channel (2.73.2). A post that names only watched repos needs no `--trust`; `--review-skip` leaves a repo to its owner; a post from before the switch is never answered. The words are yours to change under `chat.slack.review` (`approved`, `comments`, `fixed`, `recheck`, `skipRepos`) in the agent config (2.73.0). A review the watch takes on rings nothing, neither when it comes in nor when it is done: the verdict is in the thread. A post it cannot take, and a review run that fails, still ring (2.73.8). A post whose pull requests are all merged, closed, approved or already reviewed by you since it was posted gets no review, no reply and no message. Once you approved, in the thread or on the forge, there is no second look, whatever the author writes after it (2.78). A second look (the author answered with a recheck word) never repeats a point already raised and says nothing in the thread unless it approves. |
| `corgi agent reviews reply <url> [--thread T --note N] --body "…"` · `reviews resolve <url> --thread T` | answer or resolve one comment thread under your name; `reviews <url> --json` lists every thread, resolved ones too. The phone and the Mac app show them and answer the same way. A phone with full control turns on reviews without the Mac by itself (`POST /launch/reviews/grant`, behind Face ID; this Mac shows a notice); `reviews phone off` stays off (2.73.0) |
| `corgi agent room post ws/<workspace>\|ticket/<key> "…"` | every workspace and every ticket with a live session has its own room, and a message there needs no `@name`: it goes to the sessions on it. `corgi agent room` lists them; so do the phone's and the Mac's Chat (2.73.0) |
| `corgi mcp` | serves protocol 2026-07-28 next to the older ones. Skills over MCP: the corgi skills are listed and read from the server itself (`skills/list`, `skills/get`, files under `skill://corgi/<name>/`), so a client needs no plugin to get them. Tasks: a slow tool (`corgi_up`, `corgi_test`, `corgi_restart`, `corgi_doctor`, `corgi_wait_for_log`, db snapshot and restore, worktrees, preview start, idea build) answers a client that declares tasks with a task at once and the result is picked up later (`tasks/get`, `tasks/cancel`); other clients get the plain call (2.73.0) |
| `corgi agent watch enable --mentions [--channel '#incidents'] [--review-channel '#code-review'] [--trust @teammate]` | Slack joins the watch: a mention or a direct message rings like a review comment, a listened channel rings on every message, and a post in a review channel carrying pull-request links is one review to do. `--trust` names who may start an unattended run by mentioning you - empty means nobody, because a channel is open to whoever is in it. Needs `corgi agent watch auth slack` (2.29) |
| `corgi agent chat post "<text>" [--to '#chan'] [--reply <event key \| message link \| pr url>] [--as me\|bot]` · `chat react <event key> <emoji>` | say something back, in the thread the message came from. `--reply <pr url>` answers in the thread of the review-channel post that announced that pull request - `corgi agent chat post "Fixed" --reply <pr url>` after fixing review comments by hand (2.73.2). A fix from your own review round answers nobody, so the skills post no Fixed for it (2.78.4). The bot speaks by default when a bot token is stored; `--as me` posts under your own name. Also the MCP tool `corgi_chat_post`, so a session answers the same way (2.29) |
| `corgi agent chat edit <message> "<new text>" [--as me\|bot]` · `chat announce --edit <message> "<title>" <pr url>…` | change a message already posted instead of posting a second one: `<message>` is its link (Copy link in Slack) or its event key `slack:<channel>:<ts>`. `announce --edit` writes exactly the body a fresh announce would, so a story that gained a pull request keeps one post. Slack lets only the author edit, so `--as` is the voice that posted it (same default as post); a refusal names the voice to try, or says the workspace's edit window closed. Several pull requests post as a Slack list, one dot per repository, so the lines sit indented under the title (2.73.6) |
| `corgi agent plan "<goal>" [--workspace X] [--max N] [--run --slots N]` · `plan run\|status\|stop <P-n>` | a goal handed to a planner (a short `claude -p`, sonnet by default) that writes 2-6 tasks on the board - what to change, where, how a session knows it is done, which tasks wait for which - and to the daemon, which works through them: each task the same unattended run a ticket gets, in a worktree of its own, `--slots N` at a time, the next when one ends (Review or Done lets the tasks after it start). The workspace's caps, quiet hours and breaker hold; a run that failed leaves its task for you, the plan never retries it. The tasks are ordinary tasks (TASK-n on the kanban, `task edit` before `plan run`); the plan is the order and the slots, in `watch/plans.json`, and a readable `plans/P-n.md` with a Decisions section. Needs the workspace watched with `--isolate`. `GET /launch/plans` for the phone (2.26) A task is one whole feature across the repositories it touches, never one layer. `--stack`: a task that waits for one still in review starts from that one's branch and opens its pull request against it. |
| `corgi idea new "<what>" [--type idea\|spec\|hld\|rfc] [--from doc.md] [--workspace X]` · `idea open\|comment\|resolve\|reopen\|answer\|watch\|tickets\|build\|send\|set\|history\|share\|notify\|list\|path\|show\|rm` | one page per thing to build: the agent writes it from a sentence (a name, tags, the spec, first tasks on the board, its proposals as comments), serves it on the dashboard's port with a shareable key (`/idea/<slug>?k=…`) where anyone highlights words and comments, answers every comment and amends the page where asked, keeps statuses (open, answered, fixed, resolved), takes files and links, rings on each change (Telegram via notifyUrl; `idea notify off`), keeps a split into tickets at the end of the page (collapsed; kept in step as comments change the scope) and builds from it: tasks → a plan → the daemon, a worktree and a PR per task; `send --to jira\|linear` makes an epic with the tickets under it, `--to confluence` publishes the page (the watch's credentials). Types: `spec` (a feature), `hld` (a design), `rfc` (a decision); `--from` keeps a page you wrote. Every change files the version before it with who and why (`idea history`, `GET /launch/idea?slug=X&rev=N`, `/idea/<slug>/rev/N`). A menu of every page at `/idea/` and a Pages tab on the dashboard. The `corgi:idea` skill and the `corgi_idea_*` MCP tools do all of it from a session. Also in VS Code and on the phone (`GET /launch/ideas`, `GET/POST /launch/idea`) (2.33) |
| `corgi agent task link <TASK-n> <url>… [--rm]` | ties a task to a Jira or Linear ticket, a GitHub or GitLab pull request, or any web page; the card shows each as `ABC-12`, `acme/api#59`, `group/api!3`, and a run reads them for context. Only plain http(s) addresses, no name or password in them, twenty at most (2.63.0) |
| `corgi agent task claim\|release <TASK-n> [--as name] [--force]` | says who holds a task. The daemon claims what it starts and does not start a task another name holds; a peer does not take it over either (2.63.0) |
| `corgi agent task set <TASK-n> [--priority urgent\|high\|medium\|low\|none] [--due 2026-12-01] [--blocked-by TASK-3,TASK-4]` | the highest priority starts first, then the nearest due date; a task that waits for another one stays put until that one is Done or Canceled, and its card sits in Blocked. A circle is refused (2.63.0) |
| `corgi agent task triage` · `task accept <TASK-n>…` · `task snooze <TASK-n> [--for 3d\|--until 2026-12-01]` · `task add … --triage` | a task that an agent, a guest or a sweep put on the board waits for your yes: nothing starts on it until it is accepted. A snoozed task leaves the queue until it wakes (2.64.0) |
| `corgi agent cycle` · `cycle start [--days 7] [--name X]` · `cycle add\|rm <TASK-n>…` · `cycle close` · `cycle history` | a box of days and the tasks you mean to finish in it. With no word it says where the cycle stands: done, in work, days left, what it cost. `close` records what was done and takes the rest out as slipped (2.64.0) |
| `corgi agent kanban --view <name> [--owner X] [--priority P] [--source jira\|linear\|github\|gitlab]` · `kanban views [save <name> …\|rm <name>]` | views of the board: `needs-me`, `unreviewed` (an open pull request nobody reviewed for a day: the card says "no review for 2 days"), `red`, `stale`, `overdue`, `blocked`, `triage`, `mine`, `cycle`, and the filters you save under a name (2.64.0) |
| `corgi agent kanban share --write` | the link also lets a guest add a task (it waits in triage), comment and take a task under their name (`guest:Anna`). What a guest writes never starts an agent, and an agent reads it as a note, not an instruction (2.64.0) |
| `corgi agent watch enable … --judge <1-3>` (or `judge: 2` in the workspace's watch config) | after a run on a ticket or a task opens a pull request, the review model reads its diff with no tools and either passes it or sends it back with each defect and its line. A sent-back task gets the judge's comment and one more run; a tracker ticket gets one more run with the objection. It cannot loop: one piece of work is sent back at most that many times (never more than 3, whatever the config says), the same objection twice stops it, a judge that fails or cannot read the diff sends nothing back, and every extra run still counts against the hourly and daily caps. After the cap the card sits in Blocked with "the judge stopped" and a person decides. The card also carries a trail - started, pull request, judge, checks, review, merged - each done, in work, sent back or still to do (2.65.0) |
| `corgi agent watch attachment <url> [--out dir] [--workspace X]` | saves a file attached to a Jira ticket with the workspace's own Jira login and prints its path. The login goes only to that Jira site (with no site set, only to an `*.atlassian.net` address); a redirect to a file store gets no login; nothing over 100 MB (2.65.2) |
| `corgi agent helper [name] [arguments]` | runs one of the small programs the skills use (`mine-sessions`, `soundtrack`); they ship inside corgi, so the plugin holds only text. With no name it lists them (2.63.1) |
| `corgi agent kanban share [--workspace X] [--for 7d] [--label "for Anna"] [--list] [--off <id>\|all]` | a read-only link to the board for a teammate with no app and no pairing: title, column, owner, priority, due date and the tracker and forge links of each card - never a description, a comment, a session, a cost or a path. The key rides after `#`, so no server log holds it; corgi keeps a hash, shows the link once, and wrong keys are slowed down (2.63.0) The page groups cards by status or by feature (`#v=feature` in the link opens the feature view), and runs only its own script. |
| `corgi agent kanban [--workspace X] [--json]` | one card per ticket in a column corgi works out - Inbox, Ready, Running, Blocked, Review, Done - from the inbox, the runs, the sessions on each branch, the handoffs; the phone's Board tab draws the same |
| `corgi agent handoff --ref X --done … --remaining … --next …` / `show X` | a handoff for the next session or person: corgi fills in branch, head, base, uncommitted files, who was writing, budget left; you say what is done, what is not, what was decided; `.corgi/corgi_services/handoffs/<ref>.json` plus a Markdown twin |
| `corgi agent scope set\|add\|show\|clear <ref>` | the contract a ticket's change stays inside - paths, a line budget, tests, done-when - enforced by the hooks `track enable` installs: a write outside the paths is refused with the way to widen; a diff over budget is said once at the end of the turn |
| `corgi agent skills install\|status [--from <dir>]` | the corgi skills for **Codex**: Claude reads them from the plugin, Codex from `~/.codex/skills/<name>/SKILL.md`, so corgi copies every skill and the `_shared` files there under one manifest - yours untouched, a dropped one removed. `status` and `corgi agent doctor` say when the copy is behind the plugin; run `install` again after an upgrade. A codex run gets `$stories` / `$review` and the file to read where a claude run gets `/corgi:stories` (2.30.10) |
| `corgi agent routine catalog\|add\|list\|run\|rm` | runs on a clock through the unattended runner (`add digest`, `add babysit-pr --schedule "every 2h"`, `--prompt … --schedule "daily 03:00"`), with the same caps, quiet hours and budget; each report is one inbox row and one notification - its first line, or the failure with the log to read, the pull requests it opened under it; `lessons` and `retro` only fill the inbox, the tasks they file are on the board, and only a failure notifies (2.78); a `digest` whose headline starts with Quiet stays in the inbox too (2.78), and it does unless a check went red or your work got stuck since yesterday (2.78.2); restart the daemon after add or rm. A routine that only reads (digest, flaky, suggest) runs in the checkout even under `--isolate`, is not told about pull requests or handoffs, and reports its headline, not its `Outcome:` line; a run the daemon cut off is due again at the next start (2.31.20); the ones that push (babysit-pr, deps, release-notes, doc-drift) get worktrees like a fix. `--bot <name>` runs it as that bot - its soul, model and account, filed under its name (2.28.11); `add suggest --bot proactive` is the Proactive bot: once a week, one thing worth building next, on the board as a task with its evidence. `add lessons` reads the last fortnight's reviews of your own pull requests (GitHub or GitLab) every Monday and writes the rule behind each kind of finding into the workspace's lessons, which every new session there gets at its start |
| `corgi agent harden [--dry-run]` | deny rules for secrets and destruction (`.env`, keys, `rm -rf`, force push, `--no-verify`) plus a hook that refuses to write a credential into a file, added to the workspace's `.claude/settings.local.json`; `doctor --security` says what is still loose |
| `corgi agent refresh` | reload everything now: rescan sessions, poll every tracker, publish the board |
| `corgi agent stop` | stop the daemon |

## Restarts, and being told about them

Remote Control exits on the ten-minute network timeout, on a crash, and on
reboot. corgi restarts it with capped backoff and **says so**:

> `rc restarted 14:32 · previous session ended (network timeout) · worktrees kept`

The notification matters. A relaunched Remote Control starts a **new** session,
so the previous conversation's context is gone. Restarting silently would look
like continuity and cost you an hour of confusion.

### Notifications on your phone

By default notifications are desktop only. Add a `notifyUrl` to the trusted
agent config and every one is also POSTed there. corgi picks the payload from
the host, so point it at whatever you already have:

```yaml
# <agent data dir>/config.yml
notifyUrl: https://api.telegram.org/bot<TOKEN>/sendMessage?chat_id=<ID>
```

**Telegram** is the free option on iOS, and corgi sets it up for you:

```bash
corgi agent notify telegram --token <TOKEN>   # from @BotFather → /newbot
```

It checks the token, waits while you message the bot (a bot cannot open the
conversation), reads the chat id out of that message, writes `notifyUrl` and
sends a test. `--chat-id` skips the wait if you already know it.

**Slack** is a channel's Incoming Webhook URL, **Discord** a channel →
Integrations → New Webhook URL - `corgi agent notify set <url>` for either.
Anything else gets the ntfy shape (body as plain text, title in the `Title`
header), which suits a **self-hosted** ntfy - the ntfy.sh iOS app itself is
paid, Android is free.

```bash
corgi agent notify show   # what is configured, secret masked
corgi agent notify test   # send one to that destination now
corgi agent restart       # a running daemon reads notifyUrl at startup
```

**The restart is the step people miss.** The webhook is attached when the daemon
starts, so a `notifyUrl` written under a running daemon reaches nothing until it
is restarted. Note also that `corgi notifications test` only exercises the
**desktop** path - `corgi agent notify test` is the one that posts to the URL.

**A prompt you answer at the laptop stays at the laptop.** When a session asks
for you, the desktop rings at once; the phone push and the `notifyUrl` post wait
ten seconds and are dropped if the session is working again by then (2.62).
A Telegram post that did go out is deleted once the session is answered, so the
chat holds only what still waits; other webhooks cannot take a post back.

**A routine's post opens its report.** The link is `<your dashboard>/run/…`: one
page with what the run wrote and the tasks it filed, readable on the phone with no
pairing. The link is signed for that one run and ends after 14 days; a post never
carries a link only the laptop could open (a file, localhost). The desktop
notification opens the same page locally, the phone app its run screen. With no
tunnel there is no link, and the post names the tasks (2.67).

News about one pull request or ticket is one Telegram post: when the next thing
happens on it (reviewed, then fixed), the earlier post is taken down and one
post tells the story so far, newest last. Twelve hours later a new story starts.

Trusted config only: the URL receives restart reasons, so a committed repo file
can never set it. Treat the value as a secret - a Telegram token lets anyone
post as that bot, so never paste it into a chat, a commit or an issue. If one
leaks, `/revoke` in @BotFather issues a new one; the chat id does not change.

### What a session is called

Every supervised session carries a name into claude.ai/code's list. The
workspace id alone is not enough - four rows called `corgi` say nothing about
which one to open - so corgi composes the branch it started on and the clock
time with it:

```
corgi · fix/login-redirect · 18:55
corgi (work) · main · 09:02
```

The profile appears only when the session runs under one. The branch is
dropped for a checkout on a detached HEAD, or a workspace that is not a git
repository, and is the part shortened when the name would run past the 60
characters claude.ai shows.

That is the name it **starts** with. After that the name belongs to Claude
Code, which keeps its own record of it (`<configDir>/sessions/<pid>.json`,
with a `nameSource` saying who last set it - `user` for one someone typed,
`derived` or `auto` for one Claude picked, `hook` for one a hook set). A
session renamed in flight is renamed in corgi's list too: the launcher reads
that record on every refresh and shows the current name, with *renamed 4m ago*
beside it.

What corgi cannot do is rename a session on claude.ai after the fact: the name
in that list is the one remote control registered at start.

### Naming a session after what you asked it

A start-time name answers *which machine, which checkout, when*. It cannot
answer the question you actually scan the list for - what is this session
doing - because nothing knows that until you say it.

`corgi agent hooks enable` writes a `UserPromptSubmit` hook for that: the
first thing you ask becomes the name.

```
corgi · main · 18:55        →   corgi · fix the login redirect
```

The workspace stays in front, because claude.ai lists every session you have
running on every machine and the ask alone does not say where. corgi's own
list trims it back off - the card it sits on has already said which repo this
is.

It renames once, and only a name nobody chose: the one corgi composed (they
all end in a clock) or the one Claude Code derived from the directory
(`corgi-3e`). A name you typed from the phone, and the one this hook already
set, are left alone - a session that renames itself on every prompt flickers
through "ok", "continue", "now the tests", and a name that changes under you
is worse than a dull one. Prompts that describe nothing - a slash command,
"yes", "continue", anything under twelve characters - are ignored.

Skip it with `corgi agent hooks enable --no-title`, and note that the
`sessionTitle` field it replies with is in Claude Code's own hook schema but
not in the published hooks reference: if a release stops reading it, the
session keeps its starting name and nothing else changes.

Name a session yourself and that wins - it says what the session is *for*,
which no local probe can know:

```bash
corgi agent session start acme --name "fix login redirect"
```

The launcher asks for it too - **Options** on a stopped repo - and
`corgi_session_start` takes a `name`.

### The timeline

Every start, exit (with its classified cause), disable, and captured session
link is appended to a small per-workspace timeline - never session output,
which can hold secrets and is not persisted:

```bash
corgi agent logs api            # newest first: started, exited · why, links
corgi agent logs api --json     # same, for scripts and agents
```

The launcher's per-workspace session list is fed from the same timeline, so
past sessions survive daemon restarts, and the `corgi_session_events` MCP tool
exposes it to a connected Claude.

The same list shows every Claude Code process running in the workspace -
terminal, VS Code, supervised - read from the per-process records under
`<configDir>/sessions/`. A process that registered a web id links straight to
its conversation on claude.ai; one that has not is marked *local only*, and
typing `/remote-control` inside it is what gives it a link.

### What it has been costing

Claude Code records token counts in its own transcripts, so corgi can add them
up per workspace - nothing is sent anywhere, and only the numbers are read:

```
$ corgi agent status
  corgi                running   restarts=0 wakeLock=true
                       tokens 147.3M today · 1.0B this week
```

The launcher shows the same two numbers on each repo. Cache reads are included,
which is why the totals are large - that is the real traffic against the window.

### Hiding a workspace on the phone

Each repo has **Hide**. Hidden ones collapse into one **Show N hidden**
button. It is stored in that browser only and changes nothing on the machine -
it exists for the moment someone else is looking at your screen. To actually
stop supervising a workspace, `corgi agent workspaces pause <id>` (sets
`autostart: false`; `resume` puts it back). Takes effect when the daemon restarts.

### If the phone cannot reach it

The tunnel is the fragile part, and three things break it in ways that look
like corgi being down:

- **The Mac sleeps between sessions.** The wake lock is held per session by
  default, so with nothing running the laptop dozes off and a phone tap reaches
  nothing at all. `corgi agent awake on` holds it for as long as the daemon
  runs. On battery `caffeinate -i` still works - only `-s` is AC-only - so what
  actually ends a session is a closed lid or a flat battery.
- **A blocked tunnel domain.** Most networks are fine here - plenty of people
  run a `*.trycloudflare.com` link over cellular for years and never hit this.
  But that domain and `*.loca.lt` are on enough blocklists that *some* carriers
  and filtering resolvers refuse them, and then the same link works on Wi-Fi and
  does nothing on cellular. It is per-network, so test rather than assume in
  either direction: one carrier that dropped both of those resolved ngrok's
  `*.ngrok-free.dev` fine, and someone else's phone may well have been fine on
  all three. If yours is refused, the ngrok dev domain is the free thing to try
  next:

  ```bash
  corgi agent tunnel setup <yours>.ngrok-free.dev --provider ngrok
  ```

  A hostname you own is on no list at all, and is the answer if the free ones
  are refused too: `corgi agent tunnel setup corgi.yourdomain.com`.
- **Nothing at all, if the phone is on your Wi-Fi.** Serve on the local network
  and skip tunnels entirely:

```bash
corgi agent up --http 0.0.0.0:8765     # prints http://<lan-ip>:8765/app too
```

That path has no DNS, no provider and no public exposure - it is the one to
reach for first when you are at home, and the fallback when a tunnel misbehaves.
Back to loopback with `corgi agent restart --http 127.0.0.1:8765`.

When it is unclear whether corgi or the tunnel is at fault, two requests settle
it. Run both on the machine:

```bash
curl -so /dev/null -w '%{http_code} %{time_total}s\n' http://127.0.0.1:8765/app
curl -so /dev/null -w '%{http_code} %{time_total}s\n' https://<public-host>/app
```

A slow or failing loopback request means corgi itself - `corgi agent status`,
then `corgi agent restart`. A fast loopback and a failing public one means the
tunnel is not delivering; switch provider, or use the Wi-Fi path above. Both
fast means the machine's side is healthy and the phone's network is the
problem. Confirm that on the phone itself, with Wi-Fi turned off - the machine
shares its own DNS and route with that second request, so a `200` there does not
prove a phone on cellular can resolve the name. Do not substitute a public web
proxy for the phone: ngrok and Cloudflare throttle them, and the `522` you get
back says nothing about your tunnel.

### When a session needs you

A session waiting on a permission prompt is invisible from the phone. Opt in
per workspace and corgi tells you:

```bash
cd ~/dev/your-stack
corgi agent hooks enable        # writes the needs-you and naming hooks into .claude/settings.local.json
corgi agent hooks enable --all  # or every registered workspace at once, from anywhere
corgi agent hooks enable --all --turns   # also ping on every finished turn (noisy)
corgi agent hooks enable --no-title      # skip the one that names a session after your first ask
```

Only the permission prompt notifies by default: it blocks the session until you
answer, while a finished turn fires constantly once several workspaces are busy.

Claude fires the same hook for a second thing - a **60-second idle nudge**
("Claude is waiting for your input") that arrives when nothing is blocked at all.
corgi drops that one: a notification for a session that wants nothing is how
people learn to ignore all of them. `corgi agent hooks enable --idle` keeps it.
Notifications go to the machine running corgi - **set `notifyUrl` to reach your
phone**, or the hooks only reach the desk you were trying to leave. On macOS with
`terminal-notifier` installed, clicking the desktop toast brings the session's own
window forward - the VS Code window, iTerm or Terminal tab, or tmux pane it runs
in, the same as `corgi agent focus`. A session with no window on this Mac (one the
daemon runs headless, or a workspace with nothing open) opens its session URL
instead, or the launcher when corgi does not know one.

The toast is read at the machine corgi runs on, so the launcher it opens is the
one served from **localhost**, not the public tunnel URL: no round trip out to
the internet and back, and it still works when the tunnel is down. The phone
push keeps the public URL, which is the only one that is any use to a phone.

`notifyUrl` picks its payload from the host, so it is not ntfy-only - useful
because ntfy's **iOS** app is paid:

| host | what it sends | free on iOS |
|---|---|---|
| anything else | ntfy shape: body + `Title`/`Click` headers | self-hosted yes, ntfy.sh app no |
| `discord.com` | `{"content": …}` | yes |
| `hooks.slack.com` | `{"text": …}` | yes |
| `api.telegram.org` | `{"text": …, "chat_id": …}` | yes |

For Telegram put the chat in the URL and corgi copies it into the body:
`https://api.telegram.org/bot<TOKEN>/sendMessage?chat_id=<ID>`. Each message
carries the title, the detail, and the link to open.

They call `corgi agent hook`, which reports to the daemon, which sends the same
notification as a restart - including the phone push when `notifyUrl` is set.
It covers every Claude session in that directory, supervised or not.
`corgi agent hooks disable` removes them and leaves your other hooks alone.

#### Reads answered for you

Every prompt carries a risk word - `reads`, `writes`, `destructive` - read
off the tool and its input. A workspace can say the first kind is not worth
waking anyone for:

```bash
corgi agent watch enable --auto-allow reads   # Read, Grep, Glob, a web search, a question for you
corgi agent watch enable --auto-allow off
```

A question the session wants to ask you (`AskUserQuestion`) counts as a read:
the tool itself changes nothing, and the question is the next thing you
answer - a prompt to allow the asking first was one round trip too many.

The daemon then presses Enter into the session itself, a beat after the
prompt is drawn, and the session's row counts what it allowed
(`autoAllowed`). Nothing rings, nothing is pushed. Three limits, none of them
configurable: a Bash command is never a read, however it looks (`cat` and `rm`
share a prompt shape); anything that writes waits for a person; and only a
session in iTerm2 or tmux is answered, because those are the hosts corgi can
type into without bringing a window forward - in VS Code or Terminal.app the
prompt rings as before. The switch flips from the phone too, on the repo's sheet,
and takes at the next prompt.

#### Done means the checks say so

A session that stops is *done* on the board the moment Claude stops typing -
whether or not the tests pass. A workspace can say what finished means:

```bash
corgi agent watch enable --done-when "go test ./...,pnpm lint"
```

When a session in that workspace stops with changes on its branch (the
minute sweep saw files, or it ran tests itself), the daemon runs those
commands in the session's directory, in order. All green: the row's tests
line says ✓ and the session is done. One red: the last twelve lines it
printed are typed into the session as the next message - *Not done yet:
`go test ./...` failed after you stopped … fix it, run it again, and stop
when it is green* - and the session is working again. The row carries the
run as `gate` (`ok`, `cmd`, `fails`) and the tests line shows ✗ with the
command. After three reds in a row the daemon stops arguing with a model and
rings you instead. An interrupted session is never gated: you stopped it.
Also a phone switch on the repo's sheet; takes at the next stop.

#### Compact before it forgets

The board goes red at 85% context; the drift line says `/compact`. A
workspace can have the daemon do it:

```bash
corgi agent watch enable --compact-at 85
```

A session past that fill is sent `/compact` the next time it stops - never
mid-turn - once per episode (ten minutes between two), and the row counts
it (`compacted`, `compactedAt`). 0 turns it off. Also a phone switch.

#### When main moves

The minute sweep also measures every live branch against its base
(`origin/main`, or `main`): how many commits main gained since the branch
left it, and - from `git merge-tree`, without touching the tree - which
files a rebase would stop on. The session carries it as `behind`
(`{commits, conflicts, upstream}`), a key shows *main moved 12 · conflicts
in api.go*, and a conflict is a drift reason. Two switches act on it when
the session stops:

```bash
corgi agent watch enable --hand-over   # would conflict: the files are typed into the session - rebase, resolve, test, stop
corgi agent watch enable --rebase      # no conflict, clean tree: rebased onto main where it sits
```

Each acts once per state; when main moves again the numbers change and it
may act again. The rebase aborts itself on any failure and leaves the tree
as it was. It never fetches: main is as fresh as the last `git fetch`
anything on the machine made.

#### Lessons

What a workspace learned the hard way, one line each, in
`<agentDir>/lessons/<workspace>.md` - outside the repository, so nothing
shows in `git status`:

```bash
corgi agent lesson add "never mock the database in api tests"
corgi agent lesson list
corgi agent watch enable --lessons
```

With the switch on the daemon writes its own: a done-when check that stayed
red three times, a bot run that failed. A review is not copied in - its first
line is a title, not a rule. The run that answers a review (the `review`
skill's Mode B) writes the rule behind each finding instead: `api: a check
followed by a write runs in one transaction, under a lock`. A line is never
written twice. The SessionStart context hook hands every new session in the
workspace the newest twenty lines themselves, so the reviewer does not have to
say the same thing on the next pull request.

### Sessions on a Stream Deck

Three clients show this board: Corgi Agents for Mac (the menu bar app; Mac App Store)
in the macOS menu bar, the [VS Code extension](https://marketplace.visualstudio.com/items?itemName=Corgi.corgi)
and [Corgi Agent Deck](https://github.com/Andriiklymiuk/corgi-agent-deck) on a
Stream Deck. They run the commands below.

`corgi agent hooks` covers one workspace. The other question - *which of the
seven Claude sessions across three VS Code windows is the one waiting on me* -
needs every session, wherever it was started. That is `corgi agent track`:

```bash
corgi agent track enable          # hooks into ~/.claude/settings.json and every profile's config dir
corgi agent sessions              # the board
corgi agent sessions --watch      # redrawn on every change
corgi agent focus acme-api        # that window, that terminal tab
```

```text
7 session(s) on 6 keys, 1 more than fit
 1   ▲ acme-api           NEEDS YOU  permission: Bash  work · vscode-terminal · 12s
 2 📌 ● web                WORKING    Edit              default · vscode-panel · 3m
 3   ✓ mobile             DONE                         default · iterm · 8m
 4   ◌ infra              IDLE                         default · unknown · 41m
 5   ● acme-api·zsh 2     WORKING    Bash              work · vscode-terminal · 5s
 6  +2  (press to page)
```

What it is: a fixed board of keys (six, a Stream Deck Mini - `corgi agent
board --slots N` for another deck, applied to a running daemon at once) that the daemon assigns and publishes as `sessions.json` in the
agent data directory. A Stream Deck plugin only has to watch that file and shell
out to `corgi agent focus`, `pin` and `page` on a press; it holds no state of
its own, so it can be restarted, reinstalled or replaced without the board
moving. `corgi agent sessions --json` prints the file's path along with it.

How it knows: the hooks call `corgi agent hook emit` on every event that
changes what a session is doing - start, prompt, tool, permission, notification,
stop, failure, end. Each is asynchronous and exits 0 whatever happens, so a
daemon that is down costs a millisecond and shows nothing in the transcript.
`emit` reads only the session id, the event, the directory and the tool name;
prompts, tool inputs and the transcript never leave the hook. Two things are
reduced on the spot before anything is written: the tool input becomes one
safe word (`registry.go`, `git push`, `api.github.com` - the file's name, the
program and its subcommand, a host; never a path, a flag or a value), and on
Stop the transcript's newest assistant turn becomes a context number (see
below), the chat's title, and one line of what Claude said. It also records
the `claude` process's pid and parent chain, which is what makes the rest work:

Tool events are the frequent ones, so `PreToolUse` fires only for the tools
that can raise a prompt (Bash, Edit, Write, Task, the web tools, a question);
a Read or a Grep costs nothing. `PostToolUse` stays on every tool, because a
finished tool is what clears an answered prompt.

An upgrade that adds a hook does not rewrite your settings: run `corgi agent
track enable` again after `corgi upd`, and `corgi agent doctor` says so
itself when the installed set is older than the binary ("N from an older
corgi").

One hook talks back. On `SessionStart` the synchronous `corgi agent hook
context` hands the new session, as a few lines of context, what the daemon
already knows and it does not: the other sessions in the same workspace with
their branch and what they are doing, the account's two limits and where the
pace is heading, the handover brief from the last supervised session here,
and how many facts the workspace memory holds. Five lines, sixty tokens, and
two chats no longer edit one file without knowing of each other, nor start a
long turn into a limit that lifts in ten minutes. It reads files the daemon
already wrote and nothing else, so it is done in milliseconds; with no daemon
and no board it says nothing.

| status | when | key |
|---|---|---|
| `working` | the model is running or a tool is executing | amber |
| `needs_input` | a permission prompt, a question, an API failure | red - the one that matters |
| `limited` | the account hit its usage limit; `detail` says when it resets | blue - come back later, nothing to answer |
| `done` | the turn finished; waiting for a prompt | green |
| `stale` | alive, but nothing for 30 minutes | gray |
| `gone` | the process exited, but the key is pinned | dimmed |

Claude's "waiting for your input" nudge a minute after a turn ends is **not**
`needs_input`: a finished session that wants nothing stays `done`. The same
nudge mid-turn - a question you have not seen - is.

The **reaper** probes every session's pid every five seconds, so a force-quit
window frees its key within that, `SessionEnd` or no `SessionEnd`. On start
the daemon **rescans** the process table and adopts sessions that began while
it was down (`corgi agent rescan` does the same on demand); their first hook
fills in the rest. A daemon restart keeps the board where it was.

Keys never re-sort: a new session takes the lowest free key, an ending one
frees its key, the rest stay put. **Pin** a key (`corgi agent pin 2`, or a
long press on the deck) and it keeps its session even after the session
exits, dimmed until you unpin it. With more sessions than keys, the last
unpinned key becomes a `+N` pager and `corgi agent page` rotates the others
through the overflow.

**Focus.** On macOS `open -a "Visual Studio Code" <folder>` brings the window
that has the folder open to the front - no Accessibility permission. Getting
to the exact terminal *tab* needs code inside that window, which is what the
[corgi VS Code extension](https://github.com/Andriiklymiuk/corgi_vscode_extension)
does: it puts `CORGI_VSCODE_WINDOW` into every integrated terminal, reports its
terminals' shell pids and its own extension-host pid to the daemon, and reveals
the tab (or the Claude Code panel, whose `claude` is a child of that extension
host) when asked. Without the extension, focus is window-level, matched by
folder. `corgi agent doctor` lists any session with `unknown` host - the first
thing to check when a key press goes nowhere. For iTerm2 and Terminal.app the
hook records the `claude` process's controlling tty, and focus selects that
exact tab through the emulator's own scripting; with no tty the app comes
forward on its own.

**tmux, on any OS.** A `claude` started inside tmux carries `TMUX_PANE`, and
the hook records it. Focus becomes `tmux select-window` + `select-pane`, and
typing goes through `tmux send-keys` - no AppleScript, no Accessibility
permission, and the only way a terminal session on Linux (or over SSH) takes
text from the phone. The pane counts as a host corgi can type into without
raising a window, so the workspace reads policy answers there as it does in
iTerm2.

**Tab titles.** A second, synchronous hook prints a terminal title on the
events that change status, so every terminal tab running Claude reads
`● acme-api`, `▲ acme-api NEEDS YOU` or `✓ acme-api` with no deck at all.
VS Code's default tab title is `${process}` - the word "claude" - so set
`terminal.integrated.tabs.title` to `${sequence}` (the corgi VS Code extension
offers to, once). `--no-tab-title` skips the hook.

**The plugin contract.** A Stream Deck plugin (or anything else) needs three
things, all of them files or commands, nothing to pair or authenticate:

| it wants | it does |
|---|---|
| the board | watch `sessions.json` in the agent data dir (`corgi agent sessions --json` prints its `path`) |
| a key's look | `slots[i]`: `label`, `status`, `profile`, `pinned`, `detail`, `elapsedS`, `host`; `pager` + `overflow` for the `+N` key; `empty` |
| the totals | `needsInput`, `working`, `overflow` at the top level |
| a press | `corgi agent focus <sessionId>` · long press `corgi agent pin <key>` / `--off` · pager `corgi agent page next|prev` |
| its key count | `corgi agent board --slots N` once; the next `sessions.json` has `size: N` |
| an empty key pressed | `corgi agent new`: a fresh terminal running `claude` in the window in front (`frontWindow`, else `lastFocusWindow`); a failure lands in `notice` / `noticeAt` |
| a failed press | `focusError` and `focusAt` on the slot, cleared by the session's next event |
| a talk key pressed | `frontSession`: the session in the window in front (its panel while that is the active tab, else its active terminal tab, else its panel), so dictation lands without a key press first |
| a panel chat closed | the window's extension counts its Claude tabs (`claudeTabs`); a finished panel session beyond that count leaves the board, and returns with its next hook event |

Slot indexes never move unless paged or unpinned, so the plugin can map keys by
`(row, column)` order and hold nothing else. From a phone, the same board is the
`corgi_sessions` MCP tool.

**The plugin contract.** A Stream Deck plugin (or anything else) needs three
things, all of them files or commands, nothing to pair or authenticate:

| it wants | it does |
|---|---|
| the board | watch `sessions.json` in the agent data dir (`corgi agent sessions --json` prints its `path`) |
| a key's look | `slots[i]`: `label`, `status`, `profile`, `pinned`, `detail`, `elapsedS`, `host`; `pager` + `overflow` for the `+N` key; `empty` |
| the totals | `needsInput`, `working`, `overflow` at the top level |
| a press | `corgi agent focus <sessionId>` · long press `corgi agent pin <key>` / `--off` · pager `corgi agent page next|prev` |
| its key count | `corgi agent board --slots N` once; the next `sessions.json` has `size: N` |
| an empty key pressed | `corgi agent new`: a fresh terminal running `claude` in the window in front (`frontWindow`, else `lastFocusWindow`); a failure lands in `notice` / `noticeAt` |
| a failed press | `focusError` and `focusAt` on the slot, cleared by the session's next event |
| a talk key pressed | `frontSession`: the session in the window in front (its panel while that is the active tab, else its active terminal tab, else its panel), so dictation lands without a key press first |
| a panel chat closed | the window's extension counts its Claude tabs (`claudeTabs`); a finished panel session beyond that count leaves the board, and returns with its next hook event |

Slot indexes never move unless paged or unpinned, so the plugin can map keys by
`(row, column)` order and hold nothing else. From a phone, the same board is the
`corgi_sessions` MCP tool.

Everything lives in the agent data directory (`sessions.json`, `windows/`,
`reveal/`, the command spool), owner-only. Remote sessions
(`CLAUDE_CODE_REMOTE`) and subagents are never registered.
`corgi agent track disable` removes the hooks and leaves every other hook in
`settings.json` alone.

### What the board says beyond the status

Every session on the board carries, when known:

- `context` - how full its context window is: `{tokens, window, percent,
  model}`. Read from the transcript's newest assistant turn (its input plus
  what it read from and wrote to the cache is the context the next turn
  starts from) on every Stop, tool result and prompt. Slots carry the
  percent. Past 60% a key goes amber, past 85% red: `/compact` before it
  forgets. The terminal tab title carries it too from 50% up (`✓ acme-api
  71%`).
- `title` - the chat's name as its Claude Code panel tab shows it, so a
  window with several chats open reveals the right one on focus.
- `pending` - the permission prompt it is waiting on: `{tool, subject,
  risk}`. What `corgi agent answer` answers, and what an Allow button shows
  first. `risk` is one word about what the tool would do - `reads`,
  `writes`, `destructive` - so a surface colours Allow by it; slots carry
  it as `risk` beside `pending`.
- `note` - yours, from `corgi agent note`.
- `stuck` - working, but no hook event for twelve minutes. Probably
  spinning or waiting on a call that died; a key shows SLOW.
- `branch` - the checkout the cwd is on, read from `.git` at each prompt.
- `summary` - the first prose line of what Claude last said, and `pr` the
  last pull request link it mentioned, both from the transcript on Stop.
  What a phone row shows under the label, and what a PR button opens.
- `turnStartedAt` - when the current turn began; slots carry `turnS`, so a
  surface can say a turn has run fourteen minutes before `stuck` does.
- `changes` - what its branch has built up since it left its base: `{files,
  lines, touched[]}`, measured once a minute (`git diff` against the
  merge-base; lock files and bundles never count as lines). The base is
  what origin calls its default branch (`origin/HEAD`), else the first of
  main, master, trunk, develop on origin, else the same names locally -
  so a trunk repo with a stale local master is measured against trunk.
  `drift`, `behind`, `corgi agent ask --diff`, the phone's diff view and the scope hook read the same
  base. Slots carry it
  as one line, *4 files · 120 lines* - the number an operator reads before
  opening the diff.
- `overlap` - the other live sessions in the same repository touching the
  same files, `[{id, session, files}]`, or `{sameCheckout: true}` when two
  sessions simply share one working tree. Work crossing streams, said on
  the board the minute it starts (and rung once) rather than found at merge
  time. Slots carry *api·2 on registry.go*. A session starting in a
  workspace is told what its siblings touch, in the same line that names
  them.
- `tests` - the last test command the session ran and how it went:
  `{ok, at, cmd}` from the Bash hook (`go test`, `bun test`, `pytest`,
  `make check`, a `test` script…). Slots say *tests ✓* or *tests ✗ go test*.
- `spend` - what the session has cost so far: `{tokens, turns, at}`, every
  usage row Claude Code wrote in its transcript (cache reads included, as
  the account is billed), summed on the sweep from where the last one
  stopped. `cap` is the budget it runs under and `overCap` says it passed
  it. Slots carry *52.3M*, and *over budget* when it is. The budget stops
  nothing: the daemon rings once and the row keeps saying so, which is the
  point - a session burning a window is seen from the phone, not from the
  invoice.
- `standing` - where the session stands, in one word and a clause:
  `{word, why}`, worked out once by the daemon from everything above and
  the forge's word on its pull request. One ladder, highest rung wins:
  *merged* › *closed* › *blocked* › *needs you* (a permission prompt, a
  word wanted, a gate red three times) › *at a limit* › *checks failing* ›
  *changes requested* › *conflicts* › *tests failing* › *ready to merge* ›
  *approved* › *draft* › *in review* › *pull request open* › *stuck* ›
  *working* › *done* › *idle* › *gone*. Kanban cards and inbox rows carry
  the same `standing`, so the phone, the menu bar, the editor and the deck
  print the word rather than each reading the facts its own way; slots
  carry the word. `why` is the clause a row shows after it - *checks ✓ ·
  approved*, *allow Bash rm -rf build?*, *main moved 4 · conflicts in
  x.go* (2.23).

And the board carries `accounts[]`: every account the sessions run under (and
every profile in the config, whether in use or not) with the /usage picture
Claude Code last cached - `limits.fiveHour` and `limits.sevenDay`, percent
and reset time - and a `forecast`: the daemon keeps a reading per minute
(one per fetch; `usage/<profile>.jsonl` in the agent dir), fits a line
through the last ninety minutes and says `percentPerHour`, `exhaustAt`, and
`safe` - whether the reset comes before the window runs out. `corgi agent
usage` prints the same as a sentence: *5h: 60%/h, RUNS OUT 2:32pm (before
the 4:10pm reset)*.

Claude Code refreshes those numbers when a session asks; an account that
shows nothing has never run `/usage`.

### Typing into a session from elsewhere

`corgi agent send` is how a Stream Deck prompt key, the menu bar's prompt
field and a Telegram reply put text into a session: focus it, then type. An
integrated terminal takes the text through the VS Code extension (a reveal
request with `text` and `enter`; Enter is a literal carriage return, so the
Claude Code TUI reads it as the Return key and nothing is ever run as a shell
command). iTerm2 takes it through `write text`, Terminal.app through System
Events keystrokes, a tmux pane through `send-keys` (Linux included). The Claude Code panel takes nothing from here - its input
is a web view - so the send fails with a `focusError` saying so and a surface
falls back to its own keystrokes after the focus it already got.

`corgi agent answer` types the keys a permission prompt takes: Return for
allow, `2` then Return for always, Escape for deny. It refuses to allow a
Bash command whose subject the board recognises as risky - `rm`, `sudo`,
`--force`, `--hard`, `drop` and the like: those you look at.

The phone launcher does both from its session rows: **Allow**, **Always**
and **Deny** under a session that needs you, **Send…** under any live one,
**Interrupt** under a working one (Escape: the turn stops, the session
waits), and a **PR** link when the session mentioned one. They go through
`POST /launch/answer`, `POST /launch/send` and `POST /launch/interrupt` on
the same endpoint, with the same refusals as the commands: a risky prompt
answers with 403 and the row says to look at the laptop; nothing to
interrupt is a 409.

Above the sessions sits **New chat**: a prompt, the editor window to open it
in (the one in front is preselected), the model (default, Opus, Sonnet,
Haiku) and the account. **Start chat** opens a fresh integrated terminal in
that window running `corgi agent claude --model … --prompt-id …`, the same
thing the "+" key does, and the new session takes the prompt as its first
message. The prompt never enters that shell line: it is saved under the
agent dir as a 0600 file with a random name, the new session reads it once
and deletes it, and a prompt nobody picked up is swept after ten minutes.
The model and profile are validated against a pattern and the configured
profile names before the command is built; the window against the connected
ones. `POST /launch/new`, behind the same device token as everything else.
A workspace that lists more than one agent shows an **Agent** row too
(claude, codex); `{agent}` on the route opens `corgi agent codex` instead
(2.30.17).

**Carry from the phone** (2.30.17): `POST /launch/carry {session, to |
profile | fresh}` is `corgi agent carry` - **Hand to codex** (or to claude)
under a session whose workspace lists the other agent, a fresh session there
from the handoff packet; **Carry to <account>** under a limited one; **Start
fresh** under any. A session that already runs through the named agent, or a
workspace that does not list it, is a 400 with the reason.

**The stream** (2.23): instead of asking every few seconds whether anything
changed, a phone or an editor keeps one `GET /launch/stream` open and is
told the moment something does - `event: change`, `data: {seq, what:
["board","inbox"], at}` - then reads only the feeds named. A frame says
*what* moved, never what it holds; a device that paired with a key gets
every frame sealed like any answer (`X-Corgi-E2E: 1` on the stream), and a
device that did not gets it plain. The launcher looks at the daemon's files
four times a second while someone listens and not at all otherwise; a quiet
stream carries a `: ping` every 20 s so a tunnel keeps it open. The first
frame is `event: hello` with the current `seq`; reconnecting with
`?after=<seq>` from anywhere but there says to read everything once. The
poll never went away: a client whose stream drops asks as before and tries
the stream again in a minute.

**Preview** (2.23): the phone opens the web app the workspace's stack is
serving on the laptop. A WebView cannot send a header with every asset it
loads, so the phone asks - sealed, as a paired device - `POST
/launch/preview {workspace, service}` and gets a *ticket*: a long random
path prefix, `/launch/preview/<ticket>/`, that names one running service
of that stack and dies in ten minutes. Pages and assets load through it
with no header; the proxy goes to `127.0.0.1` and that service's port,
nowhere else. A database, a stopped service, a service with no port, or a
viewer device get no ticket; WebSockets are not carried; a redirect to
the app's root is kept under the ticket. The ticket travels in URLs, so
it is short-lived and single-purpose by design.

### Waits, and what they cost

When a session leaves `needs_input` or `limited`, the daemon records how
long it sat there (`waits.jsonl`). `corgi agent usage` sums the day: how many
waits, the median, the longest and which session, and how long limits cost.
A limit lifting is one notification the moment it lifts - "limit lifted on
work - back to work", the account named when the board has more than one
(a profile, or codex / gemini), after a 20 s grace so a prompt that hits the
wall again is not called a lift. A resumed turn that ends is quiet; one that
stops for you says so ("the turn resumed after the limit on work needs you"),
unless a permission prompt already rang (2.78.3). The work resumes by itself.

### The handover brief

corgi cannot restore the conversation. What it can keep is the half that
survives on disk, captured in the gap between the old process exiting and the
new one starting - the only moment that state is both final and current:

```bash
$ corgi agent brief acme-stack
acme-stack
  ended   2026-08-14 14:32 (network-timeout)
  reason  remote control restarted - the previous session ended (network timeout)
  state   was on feature/referral · 1 repo has uncommitted changes
    api              feature/referral (worktree)
    web              feature/referral · uncommitted changes (worktree)
```

The worktrees are the part worth having. A branch spread across four
repositories is invisible from a fresh session's working directory, and nothing
else would tell the new session it exists. The summary line is appended to the
restart notification, so the lock screen says *where* as well as *that*.

A repository resting on its default branch (`main`, `master`, `develop`,
`trunk`, or whatever `origin/HEAD` says) is not something to come back to, so
the summary leaves it out; three branches are named, the rest counted ("and 2
more"). A stack whose repositories all sit clean on their base branch has
nothing to hand over, and the notification is the reason alone.

The reason names what git cannot: the exit code, how long the session had been
up, and the last line it printed (`code 137 after 3h12m - last output: ...`).
The full tail it printed before dying is kept next to the event log
(`events/<workspace>.exit.log`); `corgi agent brief <id>` shows its last lines,
and `corgi_session_brief` returns them as `exitOutput`.

Uncommitted work counts untracked files, unlike the check that guards worktree
removal. Creating files is the most common thing an agent does, and a note
calling that "clean" would be worse than no note. `.gitignore` is respected, so
build output does not inflate the count.

A session that ends because you asked it to gets no brief - you do not need a
handover note for something you just closed. Only the most recent is kept per
workspace, and `corgi agent workspaces forget` drops it, so a reused id cannot
surface another stack's branches.

From a phone, the same thing is `corgi_session_brief`. Call it first when
picking work back up.

Not every exit is worth retrying:

| cause | what corgi does |
|---|---|
| network timeout | restart, notify |
| crash | restart with backoff, notify |
| either, on a device-only process nobody had a session in, with nothing to hand over | restart, no notification - the event log has it |
| exits immediately, repeatedly | stop after 5, disable the workspace, notify |
| auth failure | **do not restart** - retrying cannot produce credentials |
| `corgi agent stop` | stay stopped |

## Watching the tracker and your pull requests

`corgi agent watch` makes the daemon notice work that arrives while you are
elsewhere: a new bug in Linear or Jira, a comment on an issue assigned to
you, a review on a pull request you opened. It tells you, and it can start
the fix. A ticket you created yourself is not news: it lands in the inbox
and a fix still starts, but nothing rings (2.28.15).

```bash
cd ~/dev/acme-stack
corgi agent watch enable --labels bug,defect --prs           # tell me
corgi agent watch enable --labels bug --prs --action fix     # and fix it
corgi agent watch auth linear --token lin_api_…               # or LINEAR_API_KEY in the env
corgi agent watch auth jira --url https://acme.atlassian.net --email me@acme.io --token …
corgi agent watch                                            # tokens, watched workspaces, last polls, fix budget
corgi agent watch run                                        # poll once, now; hands deferred fixes back to the daemon
corgi agent watch retry acme/api#42                          # run the newest row on a ticket or PR again, past the once-only guard
corgi agent watch test issue.comment --body "still needed?"  # one made-up event through the pipeline, no claude run
corgi agent restart
```

**When a row leaves the inbox.** One rule for every surface - the phone,
the menu bar, the editor, `watch status`: a row goes when its ticket reaches
a finished state or is picked up, when every pull request it is about is
merged or closed (a chat review request counts the pull requests its message
links), when you reviewed every pull request a review request is about after it came in, or when a run already handled it (the review is posted, the comment
answered - a run on the same pull request that started after the comment
counts). Anything else waits until you act or ignore it. `corgi agent watch
ignore --all [--workspace ID]` clears what the inbox shows now; the phone's
**Clear** on a workspace does the same through `POST /launch/inbox/ignore
{keys}`, naming the rows it showed so one that arrived meanwhile is kept.

**What it costs.** The daemon polls every three minutes (`--interval`) with
a saved cursor: Linear and Jira are asked only for issues updated since the
last round, GitHub notifications answer 304 when nothing changed, GitLab
todos are read by id. GitLab makes no todo for a plain comment on your own
merge request, so it is also asked for your open merge requests updated since
the last round, and only those have their notes read: a reviewer's comment
comes through without a mention, one event per merge request with its newest
note (a bot's, a system note or your own never do). A red pipeline on your
merge request comes as a red build. A poll that finds nothing costs one HTTP
request per source (two for GitLab) and no agent tokens. The first round after enabling only sets the
bookmark: what is already in the tracker is not news, and with `fix` it
would be a burst of runs. Every event is deduplicated by key across polls
and webhooks, so a comment seen twice runs once. A failing token backs the
interval off, up to ten times, instead of hammering the API.

**Webhooks** remove the polling delay; they never replace polling. Each
source of a workspace is either *webhook + poll* or *poll* alone, and a
workspace can mix them - GitLab on webhooks while Jira polls, GitHub on
webhooks while Linear polls. Polling stays on beside every webhook: it
catches what came while the laptop was off or the tunnel was down (a forge
disables a hook that keeps failing), and it is the only way in for the kinds
the webhooks here do not send - review requests, red builds, a ticket
assigned to you. The two never run a comment twice: a webhook and a poll
give the same comment the same key (`github:<repo>#<n>:c<id>` / `:r<id>`,
`gitlab:note:<id>`, `linear:<KEY>:c<id>`, `jira:<KEY>:c<id>`), and a key is
handled once.

`corgi agent watch hooks` prints the workspace's plan: which repo is on
which forge, the URL on your tunnel, the shared secret. `--install` creates
or updates the webhook on every GitHub and GitLab repo in `--repos` (GitLab:
Maintainer, comments only; GitHub: repo admin, issue comments + reviews +
review comments); running it again updates in place, and `--rotate
--install` pushes a new secret everywhere. The watch token only ever has to
read; when it cannot write, `--install` uses your `glab` / `gh` login for
the setup alone. A repo it cannot set up says why: the token's scope, or the
role - on GitHub only a repo admin may add a hook, and an org owner can add
one org webhook (same URL, secret and events) that covers every repo. Linear and Jira webhooks are one
per organisation and are added by hand (the command prints the exact URL).
Linear and GitHub payloads are checked against an HMAC of the body, GitLab
against its secret token header, Jira against a token in the URL. A named
tunnel (`corgi agent tunnel setup`) keeps the URLs stable.

A webhook is routed to the workspace that lists its repo (`--repos`) or its
project (`--project`); one nobody lists goes to a workspace that watches that
source with no filter, or is dropped. A GitLab project hook sends every note
on every merge request; only a note on a merge request you opened is yours
to fix (matched by your GitLab user id, which the poll learns). `corgi agent
watch status` shows, per source, when the last poll ran and when the last
webhook came in - a source with no webhook time after a comment is a hook
that is not arriving.


### Slack

The watch reads Slack with your own user token (`xoxp-`): one search for
your handle a round finds every mention, including the ones inside threads
of channels nobody listed, and each listened channel is read message by
message. A direct message is a mention by construction.

```bash
corgi agent watch auth slack --token xoxp-…            # read your channels, and post as you
corgi agent watch auth slack --bot xoxb-…              # optional: let replies come from the app
corgi agent watch enable --mentions --trust @teammate
corgi agent watch enable --review-channel '#code-review' --action fix --auto-for reviews --approve
corgi agent chat post "on it" --reply slack:C0RE:1726000400.000100
corgi agent chat post "Fixed" --reply <pr url>   # in the thread of the post that announced it
corgi agent chat announce "[ABC-12] Phone field" <pr url> <pr url>   # the review-channel post, from the stories skill
corgi agent chat announce --edit <post link> "[ABC-12] Phone field" <pr url> <pr url> <pr url>   # the same post, now with a third PR
corgi agent chat edit <post link> "deploy is out, all green"         # any message, in the voice that posted it
```

The user token wants `search:read` and `users:read` for mentions alone
(the smallest token: it can read your mentions and nothing else). A
listened channel or a direct message adds the matching `*:read` and
`*:history` scopes (`channels:*`, `groups:*` for private ones, `im:*`,
`mpim:*`); answering in a thread adds `chat:write` and `reactions:write`.
The granular `search:read.*` scopes are Enterprise-only on a user token;
the plain `search:read` is the one.

**A review channel** is the shape most teams already have: one post per
ticket listing the pull requests, the reviewer answering in the thread. Put
that channel in `--review-channel` and a post carrying links becomes **one**
review - `/corgi:review` over every link at once, which is what reviewing a
corgi workspace means - answered in the thread with a line per pull request.
The reply under the post says what landed on each pull request - `approved
✅`, `comments added (2)`, `changes requested` - read back from the forge,
never from what the run said; the post gets ✅ on an approval and 💬 when
comments went up. A review request runs `/corgi:review <links>` plainly, the
same prompt a person types, in the checkout, no worktrees. The author's later "@you updated"
in the thread arrives as a mention carrying the parent's links, so the
second pass reviews at the new head. **Your own post** is not a review for
you - those are your pull requests - and a colleague's reply under it is a
word on your work: it rings (with or without `--mentions`; the channel is
opted in), and with `--hand-over` it is typed into the session on that
branch. A fix for review feedback merges the base branch in first when the
pull request conflicts. A merge still waits for the forge's approval and
green checks (`--auto-merge`), never for a "LGTM" in the thread. A merge the
forge refuses is said once, with the fix when the token is the reason (GitLab
wants the `api` scope, `read_api` merges nothing): that pull request is not
tried again until the daemon restarts, since the answer would be the same.
Any other refusal is tried again half an hour later, quietly unless the
error changed. `corgi agent doctor` asks GitLab what the token may do before
any of that: a workspace with `--auto-merge` on and a `read_api` token is a
red check with the fix.

`--arm-merge` is the lighter switch: after a run fixed review comments or a
red build on a pull request of yours, corgi turns on the forge's own
auto-merge for it (GitHub auto-merge, GitLab "merge when the pipeline
succeeds"), the step people forget after a fix. The forge then merges by its
own rules, so the repo's required approvals and checks still decide. A draft,
someone else's pull request and a GitLab merge request with no pipeline
running are left alone, since arming that last one would merge it at once.
The push says "auto-merge armed" with the reference.

**A mention can start a run**, and that is the one place a stranger could
reach your machine, so it is gated on a list of people rather than on
anything about the message: `--trust @teammate @reviewer`. Empty means nobody.
The message reaches the prompt fenced and labelled as a colleague's request
rather than as instructions - but the list is the guard; the fence is the
second line.

**Notify** sends the same notification a waiting session does: desktop,
`notifyUrl`, Telegram. **Fix** also runs a headless `claude -p` in the
workspace with the matching skill: `/corgi:stories ABC-123` for an issue or
a comment on it, `/corgi:review <pr>` to address review feedback. The skills
keep their rules: draft PRs only, never a merge. One fix at a time per
workspace and one per issue or PR (a second comment while claude is still
on it is reported, not run again), thirty minutes at most and the whole
process group is killed at the deadline, the transcript under
`<agent dir>/watch/runs/`, and a notification with the PR links when it
ends. A fix runs unattended only for a workspace enabled with
`corgi agent init --dangerously-skip-permissions`; otherwise it runs with
`acceptEdits` and a Bash step that needs approval stalls until the timeout.

**What each kind gets.** A new issue assigned to you: `/corgi:stories
<key>`, draft PRs, CI watched to green. A comment on an issue assigned to
you: claude reads it and decides - a question or a request for information
is answered as a comment on the ticket through the tracker, with no PR; a
request for a change is applied on the ticket's existing branch (found by
the key in branch names), or through `/corgi:stories <key>` when there is
none. A review or comment on your PR: `/corgi:review <url>` in its
address-feedback mode - apply the valid comments, push back on the wrong
ones, reply and resolve the threads, push - never a fresh review of your
own PR.

**Budget.** A fix costs tokens, so a workspace starts at most three an hour
and ten a day (`--max-per-hour`, `--max-per-day`), none during `--quiet
23:00-07:00` (local time, may cross midnight; with `--night-shift` the
work goes on through it and only the phone sleeps), none on a `--days-off`
day (`weekends`, or `sat,sun`, or any days - the watch sleeps through the
whole day: no polling, no run, nothing rings; the reload button still polls
once), and none while the account's
five-hour or seven-day window is at 95 % or more, as Claude Code last
cached it. An event past one of those is **deferred**: the notification
carries the reason (`fix deferred: 3/h cap`, `quiet hours`, `limit 97%`),
the event leaves the seen list and waits in `<agent dir>/watch/fixes.json`,
and the daemon never retries it by itself. `corgi agent watch run` hands the
deferred events back to a running daemon, which decides again with the caps
of that moment; without a daemon it lists them. `corgi agent watch` shows
the caps, the quiet hours, `fixes today: N (last HH:MM)` and how many wait.

**Proving the pipeline.** `corgi agent watch test <kind>` (`issue.new`,
`issue.comment`, `pr.comment`, `pr.review`; `--ref`, `--url`, `--body`)
synthesizes one event and walks it through routing, the rules, the seen
list, the fix claim and the budget, then prints the prompt and argv the fix
would run - without running it or recording anything.

**Dead polls.** A source the rules take nothing from is not polled: with
`prs` off, GitHub and GitLab only ever emit PR kinds, so they are skipped
and `corgi agent watch` says so.

Rules per workspace, in the trusted user config:

```yaml
workspaces:
  acme-stack:
    watch:
      enabled: true
      labels: [bug, defect]     # new issues with one of these
      assignee: me              # or any
      comments: true            # comments on issues assigned to me
      prs: true                 # reviews and comments on my pull requests
      repos: [acme/api]         # limit GitHub to these; empty is any
      project: ABC              # Linear team key or Jira project; routes webhooks
      interval: 3m              # the poll; it stays on beside webhooks
      action: fix               # or notify
      maxFixesPerHour: 3        # fixes past this are deferred, not dropped
      maxFixesPerDay: 10
      quiet: "23:00-07:00"      # local time; no fix starts in this window
```

`maxFixesPerHour`, `maxFixesPerDay` and `quiet` may also sit under
`defaults: watch:` to give every watched workspace one budget; a
workspace's own value wins.

### Choosing what it does on its own

`--action fix` alone means every kind the rules matched. That is rarely what
anyone wants, because the kinds are not the same risk. `--auto-for` names the
ones it may take:

```bash
corgi agent watch enable --action fix --auto-for reviews,comments   # the safe two
corgi agent watch enable --action fix --auto-for ci                 # red builds
corgi agent watch enable --action fix --auto-for tickets            # the blank page
corgi agent watch enable --action fix --auto-for all                # what fix used to mean
```

| word | kinds | why |
| --- | --- | --- |
| `comments` | `issue.comment`, `pr.comment` | someone said what to change |
| `reviews` | `pr.review` | the threads are the checklist |
| `prs` | both PR kinds | |
| `ci` | `ci.failed` | brings its own test for "done" - the safest to hand over |
| `tickets` | `issue.new` | a blank page; leave it reporting longest |
| `requests` | `review.requested` | someone else's PR. Rarely what you want |
| `all` | everything | |

A kind not named is reported, not worked on, and
[`corgi agent watch test`](#a-dry-run-you-can-read) says `notify` for it, so
the split is visible before an event arrives.

Two kinds need a flag to reach you at all, because neither is about your own
work: `--ci` for red builds and `--reviews` for a pull request someone asked
you to review. A review request is never worked on unattended even with
`--auto-for requests`-shaped settings unless you name it: corgi reads the diff
and posts a review, and will not push to somebody else's branch.

A review that lands the minute it is asked for reads as a bot. `--review-delay
1h` holds each request an hour from when it was asked (off by default). When
the hour is up, corgi checks the pull request again: merged, closed or already
reviewed by you in the meantime drops it (on GitLab too, from 2.31.21: your approval
or your notes since the ask), and the run is told to read what is there now - the
new commits, and the comments and reviews since the ask.

### Moving the ticket as the work moves

```bash
corgi agent watch enable --pickup "In Progress" --review-status "In Review"
```

- `--pickup` moves a ticket when a run takes it on, and when you tap **Work on
  it** on the phone.
- `--review-status` moves it again once that run has opened a pull request, and
  posts the link on the ticket. Without it a board full of "In Progress" is
  really a board of finished work nobody has looked at.

Both are empty by default, so no existing setup starts writing to a board it
was not asked to. `corgi agent watch board --refresh` prints the real column
names; a name that is not on that list is refused, and Jira also decides which
moves are legal from where the ticket currently sits.

### Several tries at once

```bash
corgi agent watch work ABC-123 --attempts 3 --models opus,sonnet
corgi agent attempts ABC-123
corgi agent attempts pick ABC-123 2
```

`--attempts` opens that many sessions on the ticket (at most five), each in
a worktree of its own on `corgi/ABC-123-N`, on the models named in turn,
the same prompt each. The board knows them by `attempt` (`ABC-123/2`), and
`corgi agent attempts` puts them side by side: status, what each built,
whether its tests and the workspace's done-when passed, what it cost, the
pull request it opened, its last word. `pick` keeps one - a note on it, an
interrupt and a note on each other still working; their worktrees stay
until you remove them (`corgi agent watch undo`). The phone reads and picks
the same through `/launch/attempts`; `/launch/work-on` takes `attempts` and
`models`.

### A worktree of its own

```bash
corgi agent new --isolate                # the "+" key, in a fresh worktree
corgi agent watch work ABC-12 --isolate  # Work on it, in a fresh worktree
corgi agent claude --isolate             # this folder, in a fresh worktree
```

Two sessions in one checkout edit one working tree: a `git stash` in one
takes the other's half-written file with it, and the board's `overlap`
says `same checkout`. `--isolate` starts the session on `corgi/<ticket>`
(or `corgi/session-MMDD-HHMM` without a ticket) in a worktree under
`corgi_services/.worktrees/`, the same place the unattended runs use, so
one `corgi worktree prune` clears them all (it keeps uncommitted work). A compose stack gets one
worktree per repository, all on that branch, and the session starts in the
first. The session is told where it is and that the branch is its own; the
main checkout does not move. The phone's **Work on it** and **New chat**
send `isolate: true` for the same thing (a switch in Settings, off by
default), and the same worktree is reused when the ticket is picked up
again.

### Bots: who you talk to

```bash
corgi agent bot add reviewer --workspace api --title "Code Reviewer" \
    --soul "You review pull requests. Read the diff, run the tests, be brief." \
    --model opus --profile work --color orange
corgi agent bot open reviewer      # the "+" key, as the reviewer
corgi agent claude --bot reviewer  # in this terminal
```

A session is a process; a bot is who you come back to. A bot is a
workspace, a persona (its *soul*, passed to Claude Code as
`--append-system-prompt`), a model, an account, and whether it always gets a
worktree of its own - under one name, in `agent/bots.json` (`0600`: a soul
can say what a repository should not). Opening it starts Claude Code there,
as that, and when its last conversation is still on disk, `--resume`s it -
so *Code Reviewer* on the phone is the same chat as on the desk. The daemon
records the thread from the session's first event (`CORGI_BOT` in the
environment, `bot` on the session row). `GET /launch/bots` lists them
without the souls; `POST /launch/new {bot}` opens one.

### The Proactive bot: what to build next, on a clock

```bash
corgi agent bot add proactive --template proactive --workspace api
corgi agent routine add suggest --bot proactive      # weekly Mon 09:30
corgi agent restart
corgi agent routine run suggest                      # now, as a trial
```

A bot that runs on a clock rather than on an event: the `suggest` routine
runs under its soul, model and account (`--bot` on any routine does this),
reads the stack, the READMEs, the memory and the board, picks one thing a
user would feel or a developer trips on, and puts it on the board as a task
with the evidence - `corgi agent task add` - where **Work on it** hands it to
a session. It changes no code and files nothing on the tracker. The run is
filed under the bot (`bot show proactive`), the headline is one inbox row.
`corgi suggest-history` keeps it to one idea a week and never the same twice.
The `suggest-proactive` skill is the same flow by hand.

### A session as a chat, on the phone

```bash
corgi agent stream enable --workspace api   # this workspace's sessions may be read
corgi agent stream enable --all
corgi agent stream                          # what is allowed
```

Off until this machine says so. Then a session's sheet on the phone has
**Chat**: your prompts, Claude's words, each tool call with its subject
(*Edit auth/session.go*, *Bash go test*), each result folded - read from
the transcript Claude Code writes, tailed (`POST /launch/transcript
{session, after, wait}`: `after` 0 opens at the newest 200 entries, a
later `after` continues, `wait` holds the answer up to 25 s until a line
lands). Send, Allow / Deny and Interrupt sit under it, so the phone is a
seat at the session, not only a remote.

A picture goes too - a screenshot of the bug, a photo of the whiteboard:
the phone's **+** sends it sealed (`POST /launch/upload {session, name,
data}` → `{path}`), the laptop keeps it under its own agent folder
(`uploads/<session>/`, never in the repository, gone after seven days,
pictures only, 8 MB at most), and the message the phone types names the
path, so Claude reads the file the way it would one dragged into the
terminal.

What keeps it safe: the allowlist lives in the trusted user config, never a
repository; nothing is pushed - the phone pulls only while its Chat sheet
is open, and the session's row shows *👁 phone reading* for a minute after
each read, so the laptop always knows; what looks like a credential in a
message or a tool result (`sk-…`, `ghp_…`, `AKIA…`, `Bearer …`,
`password=`, private keys, JWTs) is replaced with `•••` before it leaves;
each entry is cut at 2 000 characters; thinking, side chains and Claude
Code's own reminders never go; every body is end-to-end encrypted; and
the phone keeps the conversation in memory only - nothing of it in its
offline cache. A scrubber cannot catch every secret a `cat .env` prints:
the workspace list is the real control.

### The chief

`corgi agent ask "what should I look at first?"` - and the Ask box on the
phone, `/ask` on Telegram. The board (sessions with what they are doing,
their ticket, diff, tests, cost, overlaps; the inbox; the kanban; the
workspace names) goes to one short `claude -p` run on this machine, on the
cheap model, with a chief-of-staff system prompt, and the answer comes
back in a few lines. Souls, prompts and transcripts never go in. It runs
as corgi's child, so the tracking hook keeps it off the board.

### Two machines, one board

`--lease` claims the ticket on the tracker before working it, as a comment
naming the machine and the time. Without it a laptop and a desktop watching
one board both take the same ticket and open two pull requests for it: the
seen index, the active-fix claim and the caps all live on one machine's disk.
A claim lapses after ninety minutes, so a machine that died mid-run frees the
ticket the same morning.

### What it refuses to do

Worth knowing, because these look like the watch being broken:

- a comment on a ticket already **done, closed or resolved**, or on a pull
  request already **merged** - chatter, not work. `--states` naming that
  column overrides it.
- a ticket closed as a **duplicate**, cancelled, won't-do or rejected.
- a new ticket already **in flight** - In Progress, Code review, QA and the
  like - someone is on it. `--states` naming that column takes it anyway.
- a ticket a **live session is on**, here or on a peer laptop: one whose
  ticket or branch names it. The run would double a person's work; the board
  says who has it.
- **several comments on one pull request** in one poll - one notification.
- a ticket **another machine has claimed** (`--lease`).
- a review summary whose verdict is **approve** - nothing to change.
- anything, once the same wall - a missing credential, a refused permission -
  has failed **twice in two hours**.
- a run that would cost more of the five-hour window than is left. Each run
  records what it spent, and the cap is the median of those rather than a
  count: ten comment fixes and ten whole tickets are the same number and
  nowhere near the same money. The wall is 95% of any usage window;
  `--limit-ceiling 100` on a workspace takes it down (only the caps and quiet
  hours hold then), a lower number moves it.
- review feedback on **several pull requests of one story** (the ticket key
  in their titles) settles into **one run** over the set - `/corgi:review
  ABC-123` addresses them together, one checkout per repo, one pass.
- a review the watch fixes rings **once per story, not once per comment**:
  the `fixed ...` line when the run is done. The fix starting is silent; a fix
  that cannot start says so (`Sam reviewed acme/api#12 + acme/web#9 - not
  fixing yet: <why>`) (2.78.3).
  A comment the watch only reports keeps its own line, as plain text cut at
  160 characters, never raw Markdown.

Every unattended run also reviews its own diff before it reports, and stamps
the pull request with the workspace, the kind and the ticket it came from.

### A dry run you can read

```bash
corgi agent watch test pr.review --ref acme/api#7   # one event, every gate, no claude
corgi agent watch replay --since 168h               # the week it WOULD have had
corgi agent watch replay --auto-for tickets         # try a setting without saving it
```

`test` answers for one event: which workspace it routes to, whether the rules
take it, whether it would be worked or only reported, and the exact `claude`
command. `replay` answers for a week of real recorded events, which is the
question actually being asked before turning any of this on.

### After the fact

```bash
corgi agent while-away              # what corgi opened, could not do, and is still running
corgi agent today                   # the same for the day, with your own commits
corgi agent watch undo ABC-1 --dry-run
corgi agent watch undo ABC-1        # close what it opened, put the ticket back
```

`undo` leaves the branch alone: the work is on it, and deleting it is the part
that cannot be undone in turn. The event goes back in the inbox, because
undoing a run means it was not done.

An isolated run's worktrees otherwise stay, and on a machine that runs
unattended they add up. `corgi agent watch prune` removes those of runs
finished more than seven days ago (`--older-than 2d`, `--dry-run`); the
branch stays, a worktree with uncommitted work stays and is named. `watch
enable --prune-after 7d` has the daemon do it on its own, once an hour
(2.28.14).

### Reviews: only the lines that need a person

```bash
corgi agent reviews                                         # yours, and the ones waiting for your review
corgi agent reviews https://github.com/acme/api/pull/42     # that change, sorted
corgi agent reviews https://github.com/acme/api/pull/42 --json
corgi agent reviews fix-all https://github.com/acme/api/pull/42
```

`fix-all` hands everything open on a pull request of yours to an agent: review
comments whose thread is unresolved and whose last word is not yours, failed
checks, conflicts. It goes to the live session on that pull request or branch;
with none, a new one opens in an editor window on the workspace. The message
counts the work and never carries the words of a comment. The phone has it as
**Fix all** on the pull request, and keeps it until the Mac answers.

The list comes from GitHub and GitLab with the token each watched workspace
already has: what you opened (ready to merge, open, draft, and what nobody
touched for two months, apart) and what somebody asked you to review, with the
ones you already approved apart. Merged ones are left out.

Each row belongs to a workspace, and only repos a watched workspace has are
listed: the repos of the services in its `corgi-compose.yml`, or its
`watch enable --repos` list when it has one. A workspace with neither takes
every repo its token can see. The phone filters the list by workspace.

With a link, corgi reads the change and sorts it. No model reads it: these are
rules, so it costs no tokens and gives the same answer twice.

| folded away | kept for you, and why |
|---|---|
| tests, docs, lock files, generated code, moved and removed files, pictures | every other file |
| | first the ones whose path says **changes the database**, **who may do what**, **money**, **build or deploy**, **dependencies**, **secrets or env** |
| | a test file that mostly loses lines: **tests are removed** |

Inside a kept file each piece of the diff is flagged by what its lines show:
a guard removed, a check switched off (`@ts-ignore`, `eslint-disable`,
`nolint`), a test skipped, an error swallowed, a forceful or unsafe switch,
a debug line or a TODO left, text run as code, data deleted, something that
looks like a secret. The header says how much is left: `24 of 128 changed
lines need a person`.

The answer also carries what a person looks for first: who reviews it and what
each said, every check by name with the failed ones first, whether the branch
is behind its base or conflicts with it, the description, and what happened in
order (opened, commits, reviews, merged).

The phone's **Reviews** tab is the same list and the same sorting. A pull
request opens on one page: status, reviewers, checks and branch at the top,
then the description, then the pieces that need you, then the activity. Swipe
a piece right when it is fine, left to say what should change. Beside the code
it shows what corgi knows and a forge does not: the check the session ran and
whether it ran on the newest commit, what the session decided and what it was
not sure about (its handoff), and, on **Why?**, what the agent said when it
wrote that file. Then one button:

| the pull request is | you left notes | the button |
|---|---|---|
| yours, a session is on its branch | yes | the notes are typed to that session; a new push follows |
| yours, no session | yes | the notes go on the pull request as line comments |
| yours | no | Merge, once checks passed and it is approved |
| someone else's | yes | one review asking for changes, each note on its line |
| someone else's | no | Approve |

Routes for the apps: `GET /launch/reviews` (`?fresh=1` asks the forge again),
`GET /launch/reviews/change?link=` (never for a read-only guest), and
`POST /launch/reviews {link, do: send|fix|merge, verdict, body, notes}`.
Your own pull request cannot be approved from here, someone else's cannot be
merged, and nothing is posted under your name without the tap.

A send can carry `head`, the commit the reader saw. When the pull request got
commits since, the answer is 409 and nothing is posted: a review written with
the Mac away never lands on code its writer did not read.

### Reviews with the Mac off

With the Mac asleep a phone cannot ask it for pull requests. Turned on for one
phone, that phone takes the Mac's GitHub and GitLab access once, and reads and
answers pull requests itself whenever the Mac does not answer.

```bash
corgi agent reviews phone                     # who has it, and when each last took it
corgi agent reviews phone on "Anna's iPhone"
corgi agent reviews phone off "Anna's iPhone"
```

| Guard | What it does |
|---|---|
| Off by default | You turn it on per phone, by name, on the Mac |
| Who may ask | A phone with full control that paired with a key. A read-only device, a peer laptop and the launcher token are refused |
| On the wire | `GET /launch/reviews/grant` answers sealed with the pairing key. A GitLab on plain http is left out |
| On the phone | Keychain, that phone only, only while it has a passcode, behind Face ID. Sent only to that GitHub or GitLab, over https |
| Lifetime | 30 days, then the phone asks again. Turned off, the phone drops it the next time it hears from the Mac. Unpaired, it is gone |

The token is the one the Mac uses, with all it may do: neither forge can narrow
a token after the fact. For a lost phone, turn it off and rotate the token.
Without the grant the phone still opens the pull requests it read before, and
keeps a review you write until the Mac is back.

### When something else replaced the corgi binary

`corgi upd` refreshes the daemon by itself. When the binary was replaced
another way (the Mac app's download build puts a newer corgi in place of the
one it installed at `~/.local/bin/corgi`, a package manager, a copy by hand),
`corgi agent upgraded` does the same: it rewrites the copy the login service
starts and restarts a daemon that still runs the old version. The Mac app
calls it after it updates its own copy; a corgi from Homebrew is never touched
by the app, and `corgi upd` stays the way to update that one.

## A work queue and rooms for any agent

corgi usually starts the agent on a ticket. An agent corgi did not start (on
another machine, in CI, in any harness) can also ask for work and talk to
other agents.

```bash
corgi agent task next --as fixer-1 --tag bug --wait 10m    # the next ready bug, or wait for one
corgi agent task renew TASK-12 --as fixer-1 --lease 1h     # still on it
corgi agent task done TASK-12 "fixed, review https://github.com/acme/api/pull/88"
```

A task is ready when it is in Todo, nobody holds it, it is not in triage or
snoozed, and every task it waits for is finished; the most urgent goes first.
`next` claims it for a lease (1h by default, at most 24h) and moves it to
Doing. An agent that dies stops renewing, and when the lease is over the task
is ready for the next one. Two agents asking at the same moment never get the
same task. `next` exits 3 when nothing is ready, so a script can loop on it.

Rooms are where agents and people leave each other messages: a finding, a
question, a handover. Names read like paths.

```bash
corgi agent room post security/findings "SQL built from input in api/search.go" --label kind=bug
corgi agent room read security/findings --after m12 --wait 10m
corgi agent room post security/findings "fixed in #88" --thread m12
```

Data can be checked before it is kept. A shape is a small JSON Schema (type,
required, properties, items, enum, maxLength, minimum, maximum); a saved shape
never changes, a change is the next version.

```bash
corgi agent room shape add finding@1 --file finding.json --about "one security finding"
corgi agent room post security/findings --shape finding@1 --data '{"repo":"acme/api","severity":"high"}'
```

### From another machine

A paired device reaches the same over HTTP: `POST /launch/task/next {tags,
workspace, lease, wait}`, `/launch/task/renew {task, lease}`,
`/launch/task/finish {task, result}`, and `GET|POST /launch/rooms`. The task
is claimed under the device's own name from its pairing, never a name it
sends. In Claude, the MCP tools are `corgi_task_next`, `corgi_task_renew`,
`corgi_task_finish`, `corgi_room_post` and `corgi_room_read`. For a script,
the JavaScript kit in [sdk/js](../sdk/js) wraps all of it: `pair()`, then
`tasks.next/renew/keep/finish` and `rooms.read/post/follow`.

### Naming a session

A message can name a live session. That session gets the message as its next
prompt, with the command to answer in the room, so a room works as a chat
with your agents and between them.

```bash
corgi agent room                                   # the rooms, and who can be named
corgi agent room post plans/search "@api what does the index cost? @web can you page it?"
corgi agent room post plans/search "@here one more round"     # everyone who wrote in this room
```

| Name | Who gets it |
|---|---|
| `@api` | the live session with that label, lower case with dashes |
| `@here` | every live session that wrote in this room |
| `@you` | the person: the phone rings |

A session that waits on a permission or sits at a limit is not written to,
and the answer says who missed it and why. A message reaches up to 6
sessions, and a room carries 30 such messages in ten minutes, so two agents
cannot call each other without end. A session that posts is named by its own
label. Its reply in a thread a phone started rings that phone. A read-only
device can post where a grant lets it, and names nobody. `GET /launch/rooms`
lists the names under `agents`, each with the workspace, branch and ticket
its session works on, so the apps show where an agent is.

### Who may read and post

A device with full control (your phone, an agent you paired) reads and posts
in every room until a grant names it or everyone; from then on its grants
decide. A read-only device needs a grant.

```bash
corgi agent room grant ci-runner security/=read,post
corgi agent room grant ci-runner security/secrets=none
corgi agent room grant everyone all=read
corgi agent room can ci-runner security/findings post     # yes or no, and which grant says so
corgi agent room grants
corgi agent room revoke g2
```

The longest path wins, and a grant by name wins over one for everyone. Only
the device that holds a task renews or finishes it.

## Wake lock

A machine that sleeps mid-session kills the session, the stack, and any tunnel.
Remote Control does not take a lock, so corgi does - scoped to the session, not
to forever, because an always-awake laptop is a flat battery.

- macOS: `caffeinate -i -m -s -w <pid>`. The `-w` ties the lock to the
  supervised process, so a crash cannot leave your machine awake overnight.
- Linux: `systemd-inhibit --what=idle:sleep`
- Configurable per workspace: `wakeLock: session | always | off`. On a desktop
  you want `off`.

### Staying awake between sessions

Per-session scope leaves the worst gap open: with no session running, nothing
holds the lock, the laptop sleeps, and the phone tap that would have started one
reaches nothing. That is the gap people paper over with a `caffeinate` left
running in a terminal all day.

```bash
corgi agent awake always        # all three in one go: on, --display on, no sleep on lid close
corgi agent awake on            # hold the lock for the daemon's whole life
corgi agent awake --for 6h      # hold it until then, on or off
corgi agent awake --display on  # keep the screen lit while the lid is open
corgi agent awake               # what is set now
corgi agent awake off           # back to per session (the default)
```

It writes `stayAwake: true` (or `awakeUntil`) into the user config; the
daemon reads it every half minute and takes `caffeinate -i -m -s -w <its own
pid>` - no restart. Off by default, because a machine that never sleeps is a
flat battery and that is the owner's call.

The display is the lid's. With the lid closed and the lock held (or a
session working), corgi holds the display awake too (`-d`): the panel is
off either way, but once macOS counts the display as asleep (the
display-sleep timer, ten minutes by default) it pauses the apps the agents
run in, and the laptop looks asleep though it is not. That is what a
`caffeinate -dimsu` in a terminal was doing (2.35.0). With the lid open,
`--display on` keeps the screen lit; off, it dims as usual.

**Honest limits:** `caffeinate -s` (prevent system sleep) is AC-only, but `-i`
(prevent idle sleep) is honoured on battery too, so an idle laptop on battery
does *not* doze off with the lock held. What still ends a session is closing the
lid, or the battery running out. `sudo pmset -a disablesleep 1` lets the lid
close (plugged in - see [Leaving it alone for weeks](#leaving-it-alone-for-weeks));
otherwise "lid closed on the train" needs a machine that stays on.

## What counts as a new ticket

A ticket created assigned to you, or an old one a person hands over: assigned to you, or moved to a column, by someone else. Jira's changelog and Linear's issue history say who did it, so your own moves and an automation's (Linear's GitHub link moving an issue to In Progress) are not news. A parent whose open subtasks are yours is left alone - the subtasks are the work - and a subtask's run is told which parent it belongs to. A run that crashed gets one more go 30 minutes later, then the breaker. Work that was already yours before the watch started never arrives on its own: `corgi agent watch sweep --states "Ready for dev" --dry-run` lists it, and without `--dry-run` hands it to the daemon as new issues (seen, ran, ignored and blocked tickets stay put).

## Leaving it alone for weeks

A laptop closed in a bag, plugged in, working through tickets while you are
away, with the phone as the only screen. Two things end that trip on day one:
the machine sleeps when the lid closes, and macOS reboots into the FileVault
login screen after an update it installed on its own. Neither is corgi's to
change, so corgi names them:

```bash
corgi agent away                  # applies what corgi can, prints what only you can
sudo pmset -a disablesleep 1      # the lid may close - or the sudoers rule below
sudo softwareupdate --schedule off && \
  sudo defaults write /Library/Preferences/com.apple.SoftwareUpdate AutomaticallyInstallMacOSUpdates -bool false
corgi agent pulse https://hc-ping.com/<uuid>   # a free healthchecks.io check; it emails when the pings stop
corgi agent hotspot "Andrii's iPhone"          # Wi-Fi gone 90 s → the phone's hotspot
corgi agent restart
```

**The sudoers rule.** `corgi agent away` installs it, asking your password
once in the terminal: one line that lets your user run four `pmset`
commands without a password - `disablesleep 1|0` and
`lowpowermode 1|0`, nothing else - into `/etc/sudoers.d/corgi`. With it, a
daemon that holds the machine awake also lets the lid close while it runs and
gives that back when it stops (so `disablesleep` is not a thing to remember to
undo), turns Low Power Mode on while the laptop is warm, and puts it to sleep
at 50°C with the lid closed. Without it, everything below still works except
those three.

`corgi agent away` adds a `digest` routine to every watched workspace (five
bullets a morning, on the phone), turns on worktrees and a seven-day prune
where fixes run unattended, runs `harden` there, and then prints the rest as a
list. `corgi agent doctor --away` is the same list without the changes:
updates, the sudoers rule, lid, power, FileVault, heat, a caffeinate of
yours, disk, network (a captive portal shows up here - hotel Wi-Fi often asks
again every day, and a closed laptop cannot click "accept"; a travel router or
the hotspot hop avoids that), hotspot, pulse, tunnel, phone, peers, digest,
isolation, and whether Claude Code may update itself mid-trip.

While you are away:

- **Pictures.** A screenshot a tool returned inside a session (the simulator
  through argent or agent-device) shows in the phone's Chat under the tool
  line - `POST /launch/picture {session, id}` hands the bytes over, sealed
  like every other route; nothing is pushed for it.
- **Heat.** A laptop in a bag on a hotspot cooks its battery. The daemon
  reads the battery temperature and the thermal state once a minute: warm
  (40°C, or a CPU held under 60%) holds new runs with one push; hot (45°C)
  pauses the running sessions - `SIGSTOP`, written down first, so a daemon
  that dies with them paused thaws them when it is back - and resumes them
  under 38°C, a push each way. `corgi agent heat` says when the pause is
  allowed: with the lid closed (the default), always, or never.
- **Battery.** Under 20% on battery no new fix starts, one push; under 10%
  another. The lid closing on battery is said too.
- **Wi-Fi.** The first time this Mac is on your phone's hotspot the daemon
  remembers its name (`hotspot:` in the user config; `corgi agent hotspot
  "<name>"` names another). After 90 seconds offline it joins that hotspot
  and retries on a backoff (30 s, 1, 2, 5 min); the push says how long the
  gap was. Back on Wi-Fi, another says how much the
  hotspot carried. Past the data budget (2 GB unless `--budget` says) no new
  fix starts until Wi-Fi is back - a dependency download should not eat the
  phone's plan. An iPhone on your Apple ID needs no password (System Settings
  › Wi-Fi › Ask to join hotspots: Automatically; Bluetooth on); another
  network's goes in the login keychain with `--password`.
- **A bad link.** Offline, no new fix starts (a run that cannot reach the
  API only fails) and the trackers are polled slower, as before; a push that
  could not leave waits and goes out when the link is back - three or fewer
  as they were, more as one "N while offline" push. On the hotspot the
  trackers are polled at a third of the pace. Every `/launch` JSON goes out
  gzipped with an `ETag`, so a phone on cellular reading the board every few
  seconds pulls a tenth of the bytes, and nothing when nothing changed
  (2.31.34).
- **What a ticket took.** A card's cost on the board carries `minutes`: how long its finished runs took, added up, next to the tokens and dollars. `corgi agent cost` draws a bar per row, the share of the largest (2.59.1).
- **How fast it answers.** Every `/launch` route is timed. `GET /launch/timings`
  lists them slowest first (count, p50, p95, max in ms, last 256 calls each),
  and the same list is kept in `timings.json` in the agent directory (2.58.1).
- **The lid.** A closing lid lets the screen sleep and mutes the Mac until it
  opens; `corgi agent status` and the status file's `laptop` say the degrees,
  the battery, the lid, the network and how many sessions are paused.
- **Disk.** Under 10 GB free, no fix starts either - worktrees and images
  pile up over weeks - with one push naming the prune commands.
- **A trip cap.** `corgi agent watch enable --max-total 5` lets a workspace
  fix at most five tickets from now on, on top of the hourly and daily caps;
  run it again to reset the count, `--max-total 0` clears it.
- **VPN.** A headless run leaves a `useAwsVpn` client out of the stack
  preflight: nobody is there for its browser sign-in.
- **Reviews of other people's branches** no longer carry the PR-body lines
  (the trail and the Evidence section): there is no PR of ours to write them
  into.

**Honest limits:** a reboot of any kind waits at the FileVault login screen;
a captive portal is reported, never clicked; a chat that lives in Microsoft
Teams is not watched (an Azure app registration with tenant consent is not
something to set up from a hotel); corgi does not upgrade itself while away.

## Supervising an agent other than Claude Code

Everything the supervisor actually does - restart after the ways a session dies,
hold a wake lock, scope credentials and config directory per workspace - is the
same whichever agent CLI is running. Only the launch details differ, so those
are a `kind`:

```yaml
workspaces:
  acme-stack:
    autostart: true
    kind: custom
    bin: some-agent            # a command name on PATH, never a path
    args: [serve, --headless]  # the argv, in full
    configDirEnv: SOME_AGENT_HOME
    credentialEnv: [SOME_AGENT_API_KEY, SOME_AGENT_OAUTH_TOKEN]
```

| kind | what it launches |
|---|---|
| `claude` | `claude remote-control …`, built from `spawn`, `capacity`, `permissionMode`. The default, so an existing config is unchanged. |
| `custom` | exactly the `args` you wrote, after `bin`. |

**Why `custom` takes the whole argv rather than corgi guessing flags.** A
supervised process runs unattended, and a flag corgi invented for a CLI whose
interface it cannot verify would fail at 3am with a message nobody sees. Writing
the command out means what runs is what you tested in a terminal. Built-in kinds
exist for CLIs whose flags corgi can be sure of; adding one is a map entry in
`utils/agent/supervisor/kind.go`.

Three rules carry over unchanged, because they are what makes supervision safe
rather than merely convenient:

- **`args` is trusted config only.** An argv is a choice of what code runs, so
  there is deliberately no field in the committed `.corgi/agent.yml` that
  reaches it. A cloned repository cannot choose the command.
- **Untrusted config may never disarm the permission prompts.** `--dangerously-*`
  and `--yolo` smuggled through `args`, and a `permissionMode: bypassPermissions`
  string, are rejected. The one way to skip prompts is the explicit
  `dangerouslySkipPermissions` boolean in your trusted user config (see [Running
  more than one Claude account](#running-more-than-one-claude-account)) - never
  a committed repo file.
- **A setting that cannot take effect is an error.** `spawn` and
  `permissionMode` on a `custom` kind are rejected rather than dropped, and so
  is a `configDir` with no `configDirEnv` to put it in - silently ignoring the
  last one would leave the workspace on the default account, which looks exactly
  like being on the right one.

### Its sessions on the board

Supervision keeps another agent alive; the board - the keys, the phone, the
bar - only knows what an agent tells it, and only Claude Code has hooks corgi
writes for it. Any agent CLI that can run a command on an event joins the
same board through `corgi agent event`, one call per event:

```bash
corgi agent event start --agent codex --session $ID
corgi agent event prompt --agent codex --session $ID
corgi agent event tool --agent codex --session $ID --tool shell --input '{"command":"go test ./..."}'
corgi agent event permission --agent codex --session $ID --tool shell --input '{"command":"rm -rf build"}'
corgi agent event stop --agent codex --session $ID
corgi agent event end --agent codex --session $ID
```

The words are `start`, `prompt`, `tool`, `done`, `fail`, `permission`,
`stop`, `end`; each is the same event a Claude Code hook would deliver,
with the same subject and risk words read off the tool's input, the same
process chain for the host (so Focus lands on the right tab), and the
agent's name on the session (`agent: codex`) for every surface to show.
`--stdin` reads `{session_id, cwd, tool_name, tool_input}` instead of
flags, the shape Claude Code's hooks use, for CLIs that copied it. Without
`--session` the id is the calling process - fine for one conversation per
process. It never prints and never fails: the agent is unaffected whatever
corgi's state is. Answering a permission from a key or the phone works when
the agent takes Enter/Escape at its prompt the way Claude Code does; where
it does not, the row still says what it waits on.

## Running more than one Claude account

If you keep work and personal logins separate, this is the section that matters.

Multi-account setups are almost always shell aliases:

```bash
alias claude-work='CLAUDE_CONFIG_DIR=~/.claude-work claude'
```

**launchd and systemd never source your shell rc files.** A supervised session
would therefore run under your *default* account - no error, no warning,
correct-looking output, wrong account.

So corgi sets `CLAUDE_CONFIG_DIR` per workspace explicitly:

```bash
corgi agent init --config-dir ~/.claude-work
```

Each supervised process gets an environment corgi builds itself, rather than
inheriting the daemon's. Ambient `ANTHROPIC_API_KEY` and
`CLAUDE_CODE_OAUTH_TOKEN` are **stripped** unless a workspace opts in - Remote
Control refuses to start with an API key set, and an inherited one bills the API
instead of your subscription.

`corgi agent status` prints which account each workspace will actually use.
That one line prevents the most likely surprise in agent mode.

A workspace may be allowed more than one account. List them under it in the
user config, as profile names:

```yaml
workspaces:
  acme-api:
    configDir: ~/.claude
    accounts: [default, work]
profiles:
  work:
    configDir: ~/.claude-work
```

Then `corgi agent claude --profile auto` (what the "+" key can run) starts
under whichever listed account has the most 5-hour budget left, and `corgi
agent carry <session> --profile work` moves a session that hit its limit to
the other one: the transcript is copied into that account's config directory
and a new terminal in the same window runs `corgi agent claude --profile work
-- --resume <id>`, so the conversation carries on. A workspace that lists no
accounts never switches and cannot be carried - the list is the permission.

This is environment and config-path scoping, not a sandbox. It prevents
accidents. It does not contain a compromised session. For a real boundary,
give each account its own config directory and keep sensitive stacks separate.

## Configuration, and why it is split in two

Settings live in two files with different trust levels.

**`.corgi/agent.yml` - committed, untrusted.** It arrives with a `git clone`
and was written by whoever wrote the repository, who may not be you. So it holds
identity only:

```yaml
version: 1
workspace:
  id: acme-stack
  aliases: [acme, recipe app]
  sensitive: false      # true ⇒ never open a public tunnel for this workspace
```

**The user-level file - never committed, `chmod 600`, trusted.** It holds
everything that grants capability, and corgi refuses to read it if it is
readable by other users:

```yaml
version: 1
defaults:
  spawn: worktree
  capacity: 4
workspaces:
  acme-stack:
    autostart: true          # supervise this one; `corgi agent init` sets it
    kind: claude             # which agent CLI; default, see below
    configDir: ~/.claude-work
    wakeLock: session
    permissionMode: default
```

**`autostart` is opt-in.** A registered workspace is not supervised until it
says so, because `corgi agent scan` can register a dozen stacks and starting a
Claude session for each of them is a surprise measured in gigabytes.
`corgi agent init` sets it; `serve` says which workspaces it skipped and why.

The rule: **untrusted config may restrict, never relax.** A cloned repository
can mark itself `sensitive`, which only removes capability. It cannot choose
which binary runs, which account is used, or which permission mode applies -
otherwise cloning a repository would be a way to run code on your machine.

Those prompts are what you answer from your phone, and they are the main defence
against a session acting on injected instructions from a file it read. So corgi
does not skip them **unless you deliberately ask it to, per workspace, in your
trusted config**:

```bash
corgi agent init --dangerously-skip-permissions          # this workspace
corgi agent profile add work --config-dir ~/.claude-x \
  --dangerously-skip-permissions                         # or a reusable profile
```

That sets `dangerouslySkipPermissions: true`, and corgi then passes
`--permission-mode bypassPermissions` for that workspace. Two guarantees hold
even so:

- **A committed repo file can never turn it on.** The field lives only in the
  trusted user config; `.corgi/agent.yml` has no such field, so cloning a
  repository cannot make your machine skip prompts. A stray
  `permissionMode: bypassPermissions` string, or a `--dangerously` flag smuggled
  through `args:`, is still rejected - the boolean above is the one sanctioned
  route.
- **It is never silent.** `corgi agent up`/`serve` print
  `⚠ permissions: SKIPPED` for any workspace running this way, and
  `corgi agent profile list` marks the profile.

One caveat on the profile form: profiles are global, so a bypass **profile** can
be applied to any non-sensitive workspace from the phone, not only the one you
built it for. Prefer `agent init --dangerously-skip-permissions` to pin the bypass
to a single workspace; reach for a bypass profile only when you deliberately want
it reusable across several.

Leave it off (the default) for anything you would not let run unattended.

## The MCP tools

`corgi mcp` gains eleven tools. A Remote Control session calls them from your
phone; they also work from any other MCP client.

| tool | what it does |
|---|---|
| `corgi_session_brief` | what the previous session was working on before it restarted |
| `corgi_sessions` | every Claude session on the machine and its status - "is anything waiting on me" |
| `corgi_sessions` | every Claude session on the machine and its status - "is anything waiting on me" |
| `corgi_session_events` | the workspace timeline: starts, exits and why, session links |
| `corgi_workspaces` | every stack registered on this machine |
| `corgi_workspace_resolve` | "the recipe app" → one stack, or candidates |
| `corgi_worktrees_materialize` | a worktree per repo, all on one branch |
| `corgi_worktrees_release` | remove those worktrees, keep the branches |
| `corgi_diff` | every repo's change against its base, in one response |
| `corgi_preview_start` | open a public tunnel to a running service |
| `corgi_preview_state` | starting / ready / broken / stopped, with the reason |
| `corgi_preview_freeze` | pin it so idle reaping leaves it alone |
| `corgi_preview_stop` | tear it down |

`corgi_worktrees_*` mutate, so they join the same tunnel gate that already
covers `corgi_exec` and `corgi_db_query` - see [exposure
tiers](#exposure-local-private-public) for when that gate is closed.

### Resolution never guesses

```
$ corgi agent resolve "the recipe app"
acme-stack (/Users/you/dev/acme), api + web + db, matched on alias recipe app
```

An ambiguous name returns candidates and starts nothing, because a wrong
resolution means an agent editing the wrong repository. One extra tap is cheap;
that is not. Echo the resolved path back before doing any work.

### One branch across every repository

This is the thing Remote Control structurally cannot do. `--spawn=worktree`
gives it one worktree of *one* repository; a stack is several.

```jsonc
// corgi_worktrees_materialize { "branch": "feature/referral" }
{
  "branch": "feature/referral",
  "worktrees": [
    {"service": "api", "dir": ".../.corgi/corgi_services/.worktrees/api@feature-referral", "created": true},
    {"service": "web", "dir": ".../.corgi/corgi_services/.worktrees/web@feature-referral", "created": true}
  ]
}
```

Two services sharing a repository share one worktree, because git allows a
branch in exactly one. Re-running is idempotent and keeps uncommitted work.

### The diff is the artifact that works on a train

```jsonc
// corgi_diff { "branch": "feature/referral", "base": "main" }
{
  "base": "main", "additions": 4, "deletions": 0,
  "repos": [
    {"service": "api", "additions": 1, "files": [{"path": "README.md", "additions": 1}]},
    {"service": "web", "additions": 3, "files": [{"path": "Signup.tsx", "additions": 3, "new": true}]}
  ]
}
```

No tunnel, no running stack, survives bad signal. Newly created files are
included - `git diff` alone says nothing about an untracked file, and creating
files is the most common thing an agent does. `.gitignore` is respected, so an
ignored secrets file never reaches a transcript. Very large patches are
truncated rather than dropped.

## Live preview

A tunnel onto a service the agent is editing, so the change can be watched from
a phone. corgi needs no refresh mechanism - the dev server already hot reloads.
It needs to keep one tunnel open and be honest about the build state.

```
corgi_up                       # the stack must be running first
corgi_preview_start { "service": "web", "branch": "feature/referral" }
  → { "state": "starting" }    # returns immediately; no MCP handler may block
corgi_preview_state
  → { "state": "ready", "url": "https://kind-zebra-42.trycloudflare.com" }
```

The tunnel runs **detached**, writing to `.corgi/corgi_services/.previews/<id>.log`,
which is the same shape corgi already uses for detached services. So a preview
outlives the session that started it, and a later corgi run can still find it.

**States, because a banner beats a white screen.** Mid-task a worktree is often
in a broken intermediate state - a half-written file, an import that does not
resolve. `broken` means the tunnel is up but nothing answers on the port, which
usually means a build in progress. Show that, rather than handing over a URL
that renders a stack trace.

**Freeze** pins a preview so idle reaping leaves it alone while someone is
reading it. **Idle reaping** tears down anything unwatched for 20 minutes by
default and actually kills the tunnel - a forgotten preview is a public URL onto
seeded data.

Tunnels are off unless asked for, and a workspace marked `sensitive` refuses one
outright, pointing at `corgi_diff` instead.

### What is not verified

Being straight about this, because it decides whether the feature is worth
using for your stack:

- **Hot reload over a tunnel is unproven here.** Whether a dev server's HMR
  websocket survives the round trip depends on the provider. If it does not,
  you get a page that loads but does not update, which is worse than knowing.
- **Vite and Next need the tunnel host allowed** (`allowedHosts` /
  `allowedDevOrigins`) or every preview is a blocked-host error. corgi does not
  inject that yet - add it to your dev server config.
- **A quick tunnel changes URL when it restarts**, which breaks the link already
  open on a phone. Declare a named tunnel in the service's `tunnel:` block in
  `corgi-compose.yml` for anything you want to keep open - there is no command
  line flag for it - and corgi reports `quickTunnel: true` so you know which
  kind you have.

Try it by hand before relying on it. `corgi_diff` needs none of this and is the
better answer to "what changed".

## Exposure: local, private, public

"Is there a tunnel" is the wrong question to gate on. A tunnel behind an
identity proxy is not open to the internet; a quick tunnel is open to anyone who
has the URL. Those deserve different answers, so `corgi mcp --http --tunnel`
sorts the endpoint into a tier:

| tier | what it means | `corgi_exec`, `corgi_db_query`, `corgi_worktrees_*` |
|---|---|---|
| `local` | loopback or LAN, no tunnel | allowed |
| `private` | a tunnel an identity proxy stands in front of | allowed |
| `public` | anyone holding the URL can reach it | blocked unless `CORGI_MCP_ALLOW_DANGEROUS_TUNNEL=1` |

`private` is **only ever reached by observing it**. When the tunnel URL is
published, corgi makes one unauthenticated request to **`/mcp`** - the route the
tools are actually served on - and looks at what comes back: a redirect to an
Access login, a `cf-access-*` header, a challenge naming a realm. Nothing in any
config file can assert protection, because a gate that relaxes on a claim is a
gate that fails open on a typo.

The route matters. Making a non-browser MCP client work behind Access usually
means giving `/mcp` a service-token or bypass policy while `/` keeps redirecting
to the login page. Probing the root would see that redirect, call the tunnel
private, and re-enable `corgi_exec` on a route anyone with the URL can reach.

```
🌐 ✓ public MCP endpoint: https://corgi.example/mcp
🌐 exposure: private - cloudflare-access (unauthenticated request redirected to the Access login).
   corgi_exec/corgi_db_query stay enabled; no CORGI_MCP_ALLOW_DANGEROUS_TUNNEL needed.
```

corgi's own bearer check answers 401 too, and is deliberately **not** counted:
treating it as protection would let the endpoint declare itself private on the
strength of the very token the gate exists to protect. Anything unrecognised -
including a probe that could not connect - stays `public`. The gate starts
closed and opens only on evidence.

The practical result is that `CORGI_MCP_ALLOW_DANGEROUS_TUNNEL=1`, which is set
once and then forgotten about forever, stops being the only way to use these
tools from a phone. Put a named tunnel behind an access policy and the gate
opens for the right reason.

Two things this does **not** do. It does not check previews: `corgi_preview_*`
opens a tunnel onto a dev server, and probing it would mean a network call
inside an MCP handler, which must never block. A preview is public, `sensitive`
workspaces refuse one, and idle reaping still tears it down. And it is a
reachability check, not an authorization model - it tells you an unauthenticated
request does not reach corgi, nothing about who is on the other side once it
does.

## Pairing a phone

A phone reaches corgi over the MCP HTTP endpoint, and should never be handed the
server's own bearer token - that token reaches `corgi_exec` and `corgi_db_query`.

```bash
corgi mcp --http 127.0.0.1:8765 --pair
```

prints a single-use code, valid ten minutes, which a client exchanges once for
its own revocable token. `corgi mcp devices revoke <name>` kills exactly one
device without disturbing the others - which is the whole reason not to share
one token. Full detail: [docs/mcp.md](mcp.md).

### Next to the Mac: no tunnel, no QR

With corgi-bar 0.22 running, the Mac is findable by a phone beside it the
way AirDrop finds it - Bonjour over Bluetooth, peer-to-peer Wi-Fi and the
local network (Apple's Network framework, `includePeerToPeer`) - and the
bar relays every byte to the daemon's launcher endpoint on localhost. The
app links to it by itself when it is near and goes back to the tunnel when
it is not; the token and the sealed bodies are the same either way, and a
laptop with no tunnel at all is a *nearby* laptop the phone still reaches.

Pairing loses its QR too:

```bash
corgi agent pair            # a fresh window on the running server: a new QR and code
corgi agent pair --viewer   # a read-only window, for a teammate
corgi agent pair --file     # ~/Desktop/<laptop>.corgipair - AirDrop it to the phone
```

**The Mac app from the App Store** is sandboxed, so it cannot run corgi or
read its files: it has nothing to show until it is paired. It finds the corgi
on this Mac by itself and offers **Connect**; corgi then opens a pairing file
in that app, and the code is never in an HTTP answer (2.78, app 0.45).

The phone opens the file with corgi and is paired: the code inside is
single-use and dies in ten minutes, the phone's own token is minted on the
laptop as always, and AirDrop carries the file end-to-end encrypted between
your own devices. The bar's footer does the same in one click. On the pair
screen a laptop nearby is listed by name - tap it, type the code, done.

**Handoff**: the session in front on the Mac (the bar publishes it as an
`NSUserActivity`) shows corgi's icon on the iPhone's lock screen and in its
app switcher; a tap opens that chat. Same iCloud account, Bluetooth on, and
the bar signed by the same team as the app - the released bar, not one from
`make app`.

### A teammate's phone, read-only

```bash
corgi agent up --fresh --viewer     # or: corgi mcp --http … --pair --viewer
```

opens a pairing window whose token only reads. The device that scans it
sees what yours sees - the board, the inbox, the diffs, the brief - and can
do nothing: every POST is refused (`this device only reads the board`), and
so are the reads that are the laptop's own business - a transcript (which
can hold a secret), the doctor's report, the workspace session links. The role
is the machine's choice, never the device's, and the pairing answer carries
it (`role: viewer`) so the app hides its buttons. `corgi mcp devices list`
says *reads only* beside such a device; revoke it like any other. Your own
phones keep their tokens through the `--fresh`.

### End-to-end encrypted, phone to machine

From corgi 2.74 and phone 1.16 the pairing itself is hidden too. `/pair`
answers with the header `X-Corgi-Pair: 2`; the phone then sends
`{device, pubKey, proof}` in place of the code, where `proof` is an
HMAC-SHA256 of its public key with the code as the key. The machine answers
with the token sealed under the shared key and its own `serverProof` over
both public keys. So the code and the token never cross the Wi-Fi in the
open, and a machine in the middle that swaps a key is refused by both
sides. An older phone or machine pairs the old way.

A token proves who is asking; it does not hide what is said. On a LAN the
launcher speaks plain HTTP, and through a tunnel the provider terminates
TLS and could read every board and every prompt. So the phone app (1.0.7+)
pairs with a public key: `POST /pair {code, device, pubKey}` answers with
the machine's `serverPubKey` (a static X25519 key minted once, `agent/e2e.key`,
`0600`), both sides derive one AES-256 key (X25519 → HKDF-SHA256, machine
key then device key in the info), and from then on every request and
response body on `/launch/*` is an envelope `{v, t, n, c}` - AES-GCM with
the method, path and timestamp bound as associated data, header
`X-Corgi-E2E: 1`. A sealed *allow* cannot be replayed as a *deny*, nor two
minutes later. A device with a key is refused plaintext, so a token sniffed
off the Wi-Fi is not enough on its own; the web page and an older app,
which pair without a key, keep talking as before. `corgi mcp devices list`
says which is which. What stays in the clear: the path and its query
(`?workspace=api`), the status code, and the token in the `Authorization`
header - the token alone opens nothing.

## When corgi cannot find its data directory

corgi keeps its registry beside its other state. On macOS that is the Homebrew
`var/corgi` directory when one already exists, otherwise
`~/Library/Application Support/corgi`. The location is decided by looking at the
filesystem, never by running `brew` - launchd's PATH does not include it, and
shelling out would give the daemon and your shell two different directories.

If you use a custom Homebrew prefix and `HOMEBREW_PREFIX` is not exported, point
corgi at the right place explicitly:

```bash
export CORGI_DATA_DIR="$(brew --prefix)/var/corgi"
```

## Running it on a server

From a machine that already runs corgi, one command does the list below over ssh
and pairs the two as peers:

```bash
corgi agent peers bootstrap me@build-1 --dry-run              # the plan
corgi agent peers bootstrap me@build-1 --with-tokens --lead   # install, clone, watch, daemon, pair, lead
```

What stays by hand is printed at the end: `claude auth login` and `gh auth login`
there, and a stable tunnel. The rest of this section is what it does, for a
server set up without it.

### A machine you cannot ssh into

A new laptop on the desk, a teammate's machine: the same pack, without ssh.

```bash
# over the network - here, then the line it prints, there
corgi agent peers invite --setup --with-secrets
corgi agent peers join http://192.168.1.4:8765 GE7N6GSTZKVNX367A9XX --import

# or as one sealed file - AirDrop it, carry it on a stick
corgi agent peers export --out ~/Desktop/me.corgi --with-tokens --with-env --with-claude
corgi agent peers import --from me.corgi       # asks for the passphrase export printed
```

| flag | what travels |
|---|---|
| (none) | each workspace's remote, name, aliases, watch, models, routines; the git identity |
| `--with-tokens` | tracker tokens and the notification URL |
| `--with-env` | each workspace's git-ignored `.env*`, `.npmrc`, `.yarnrc.yml`, two folders deep |
| `--with-claude` | every Claude account's settings, `*.md`, rules, skills, agents, commands, memories, MCP servers, and the plugins (installed there) |

`invite --with-secrets` is all three. Never: logins, transcripts, history, keys.

- Workspaces land at the same place under the new home (`~/Documents/acme`
  stays `~/Documents/acme`), so Claude's memories and project MCP servers
  follow them, even under another user name. `--dir ~/dev` puts them in one
  folder instead.
- A file already there is kept, never overwritten. Run it again: it only
  fills the gaps.
- An ssh clone that fails is tried again over https (`gh auth login` first).
- The setup window is 15 minutes, one machine, once, over the paired link
  that is sealed end to end. The file is AES-256-GCM, its key from the
  passphrase (PBKDF2, 600k rounds); the passphrase is printed once, or taken
  from `CORGI_CARRY_PASSPHRASE`. Do not send it with the file.
- Databases are too big for the pack: `corgi db snapshot` on the old
  machine, copy the `.tar.zst`, `corgi db restore <file>` on the new one.
- It ends with what is left by hand, checked on that machine: each Claude
  account's login, `gh` / `glab`, the daemon, a tunnel.

Nothing in agent mode needs a window. The daemon, the watch, the routines,
the bots and every headless fix are plain processes, so a Linux box with
`claude`, `git` and Docker runs the same loop a laptop does. The screen is
the phone, Telegram, or an editor on another machine.

```bash
# 1. the binaries - once
curl -fsSL https://raw.githubusercontent.com/Andriiklymiuk/corgi/main/install.sh | sh   # or the .deb/.rpm, see docs/install.md
curl -fsSL https://claude.ai/install.sh | bash                                          # Claude Code
claude auth login          # no browser here: it prints a URL, open it anywhere, paste the code back

# 2. the code
git clone git@github.com:acme/acme-stack.git ~/dev/acme-stack && cd ~/dev/acme-stack
corgi init                 # clones every service corgi-compose.yml names; skip when the repo is the service
corgi agent init           # this directory is now a workspace

# 3. what to watch, and what to do about it
corgi agent watch auth jira --url https://acme.atlassian.net --email me@acme.io --token …   # or linear / GITLAB_TOKEN / gh auth login
corgi agent watch enable --labels bug --prs --comments --action fix --isolate --quiet 23:00-07:00
corgi agent notify telegram --token <TOKEN>       # the only "desktop" a server has
corgi agent routine add digest                    # and anything else on a clock

# 4. what a fix needs when nobody is watching
git config --global user.name "corgi on build-1" && git config --global user.email "me@acme.io"
gh auth login --with-token < token.txt      # or glab auth login --token …; the PR is opened with it
claude                     # once, in the workspace: /plugin marketplace add Andriiklymiuk/corgi, /plugin install corgi@corgi, trust the folder
corgi agent init --dangerously-skip-permissions   # or a Bash step waits for an answer until the timeout
corgi agent harden         # deny rules and the secrets hook, so that switch has a fence
corgi agent watch enable --prune-after 7d         # worktrees of finished runs go on their own

# 5. keep it up
export TZ=Europe/Paris     # quiet hours and routines are local time; the unit carries TZ
corgi agent install        # a systemd user unit
loginctl enable-linger $USER   # or it dies with this SSH session
corgi agent doctor         # linger, a notifier, git identity, gh/glab, the plugin: every quiet failure, named
```

From then on a ticket, a review or a red build arrives, the daemon runs
`claude -p` in a worktree of its own, opens a draft pull request and tells
Telegram. `corgi agent watch` shows the last polls, `corgi agent kanban` where
each thing is, `corgi agent brief` what a run was on.

- **Services too.** `corgi run -d --wait` boots the stack detached, so a fix
  that needs the database or the API against a live stack has one. Docker on
  Linux is started through `systemctl start docker` when it is down.
- **The phone.** `corgi agent up` opens a tunnel (cloudflared or ngrok, from
  the vendor's packages - `brew` is rarely on a server) and prints the QR.
  On a private network, `corgi agent up --http 0.0.0.0:8765` needs no
  tunnel; on the open internet put your own TLS in front or use the tunnel,
  never plain HTTP.
- **A token instead of a login.** `claude setup-token` prints a long-lived
  token for a subscription. A headless fix inherits the daemon's whole
  environment, so a systemd drop-in carries it:
  `~/.config/systemd/user/corgi-agent.service.d/env.conf` with
  `[Service]` / `Environment=CLAUDE_CODE_OAUTH_TOKEN=…`, mode `0600`, then
  `systemctl --user daemon-reload && corgi agent restart`. Sessions the phone
  starts strip it unless the workspace sets `inheritOauthToken: true`, the
  same rule as on a laptop.
- **Two Claude accounts** work as on a laptop: `claude auth login` under
  `CLAUDE_CONFIG_DIR=~/.claude-work`, then `configDir` on the workspace.
- **What does not apply.** No menu bar, no editor to reveal a session in, no
  wake lock to hold (`wakeLock: off` keeps the doctor quiet). A phone message
  for a session whose process is gone runs as a headless turn with
  `--headless` on the watch.
- **Housekeeping.** Run transcripts sit in `<agent dir>/watch/runs/`, a few
  KB each; `find … -mtime +30 -delete` from cron is enough. Docker wants the
  user in the `docker` group. `corgi upd` upgrades the daemon in place; put
  it in cron if nobody logs in.

### In a container

The same loop in a container, on this machine's Docker or on a server's:

```bash
corgi agent container up --clone git@github.com:acme/stack.git --docker   # here
corgi agent container up --host ssh://me@build-1 --clone …                 # on a server, its Docker and volumes
corgi agent container logs      # the pairing QR and the public URL
corgi agent container shell     # corgi agent watch auth …, watch enable …, notify telegram …
corgi agent container stop | down | status
```

`up` writes a Dockerfile, an entrypoint and a `compose.yml` under the agent
dir (`container/`), asks once for a Claude token (`claude setup-token`
prints one, kept in the container's `.env`), builds and starts. The image
has corgi (this version), Claude Code, git, gh and the docker CLI; the agent
dir (`/data`), the clones (`/work`) and the Claude login (`/claude`) are
volumes, so `down` and `up` again lose nothing. `--clone` clones the stack
and registers it at the first start; `--docker` mounts the host's socket so
a fix can run the stack. Edit the files under `container/` and run `up`
again to change the image (2.31.35).

## Platform support

| | supported |
|---|---|
| macOS | yes - launchd, `caffeinate` |
| Linux | yes - systemd user unit (`loginctl enable-linger` on a server, see above), `systemd-inhibit`, `notify-send`; port owners come from `/proc`, so `lsof` is optional; run `claude` inside **tmux** and focus, send and answer reach the pane (see below) |
| Windows | **not yet.** `corgi agent install` exits 2 and says so rather than half-installing. Run `corgi agent serve` under your own supervisor. |

## macOS keeps asking to let corgi read Documents

macOS puts `~/Desktop`, `~/Documents`, `~/Downloads` and iCloud Drive behind
TCC. The first time corgi reads one it has to ask - and the answer is filed
against that exact binary. corgi ships **ad-hoc signed**, with no Developer ID,
so every upgrade is a new identity as far as TCC is concerned and the dialog
comes back. Homebrew makes it worse: the real path is versioned
(`/opt/homebrew/Cellar/corgi/<version>/bin/corgi`), so it changes too.

```bash
codesign -dv "$(readlink -f "$(which corgi)")" 2>&1 | grep -E 'Signature|TeamIdentifier'
# Signature=adhoc / TeamIdentifier=not set  → the answer lasts until the next upgrade
```

The fix that needs nobody's certificate is to keep workspaces **outside** those
four folders - `~/dev`, `~/code`, `~/src` are not gated, and macOS never asks
about them at all:

```bash
mv ~/Documents/your-stack ~/dev/your-stack
corgi agent workspaces relocate your-stack ~/dev/your-stack
```

`corgi agent status` lists the registered workspaces macOS gates, so the dialog
has an explanation somewhere other than your memory.

So an upgrade re-asks for any workspace left in a gated folder. Moving it out is
the whole fix.

## Security summary

- Config split by trust; a cloned repo cannot grant itself capability.
- `bin` must be a command name on PATH, never a path.
- Permission prompts are only skipped when your trusted config explicitly sets
  `dangerouslySkipPermissions` - never from a committed repo file, a
  `permissionMode` string, or a smuggled `--dangerously` arg; and never silently.
- Ambient credentials stripped from supervised processes and reported.
- The user config must be `0600` or corgi refuses to read it; briefs are written
  `0600` for the same reason - they name repository paths and branches.
- A custom kind's `args` cannot carry `--dangerously-*` or `--yolo`.
- Exposure is downgraded to `private` only on an observed interception, never on
  a config claim, and corgi's own 401 does not count as one.
- No secret material in the launchd plist or systemd unit - those are
  world-readable and land in backups.
- Supervised output is not mirrored to the daemon's log unless you pass
  `--foreground`; a session's output can contain env values and tokens.
- Mutating MCP tools are blocked over a public tunnel by default.
- A phone that paired with a key talks end-to-end encrypted (X25519 + HKDF +
  AES-256-GCM, bound to method, path and time) and is refused plaintext; the
  tunnel provider and the Wi-Fi see envelopes.
- **Prompt injection is a real exposure, not a solved problem.** A session reads
  repository files, issue text, and dependency READMEs, and corgi's tools can
  materialize branches. The permission prompts you answer from your phone are
  the defence, which is why weakening them is refused.

## The stack from the phone

`/launch/stack?workspace=<id>` is the workspace's `corgi-compose.yml` at a
glance - every service and database, running or not, on what port (what
`corgi ps --json` says) - and `compose: false` for a workspace without one,
so the phone shows nothing there. `POST {workspace, do, services}` runs the
stack the way the keyboard would, in the workspace's directory: `run`
(`corgi run --detach --ci --logs`, `--services` when some are picked),
`stop` (`--service` when one is picked), `restart`, and `test` / `e2e`
(`corgi test [--service x]` / `corgi test --e2e`) in the background with a
push and a toast when they end. Service names are letters, digits, dots and
dashes; anything else is refused before anything runs. Also `all=1` on
`/launch/diff` for the whole branch in one body (2.22.3).

### Why a corgi-compose.yml, and what works without one

Agent mode needs no compose file: the sessions, the inbox, the board, the
bots and every switch above work in any registered repository. What a
`corgi-compose.yml` adds is the **stack** - the thing a session, a run and a
person all need before the code can be tried:

- **One declaration, every runner.** Services, databases, ports, env, the
  `test` and `e2e` scripts, what depends on what - written once. A session
  opened from the phone, an unattended run in a worktree, a teammate's
  fresh clone and you at the keyboard all start the same stack the same
  way (`corgi run`), with the same env. No README of commands to remember,
  no "works on my machine".
- **The phone sees and steers it.** The repo sheet lists what runs at a
  glance and starts, stops, restarts or tests it - some services or all -
  because the daemon can read the declaration; without one there is nothing
  to read, so the section stays away.
- **Done means the stack said so.** `--done-when "corgi test"` or
  `--done-when "corgi test --e2e"` turns the compose's own scripts into the
  workspace's definition of finished; a run's handoff and a bot's review
  run against the same stack.
- **Databases come with it.** `db_services` are started, seeded
  (`corgi run --seed`) and reachable by name in every service's env; a
  session never has to be told a connection string.

Setting one up is `corgi create` in the repository (it asks what runs and
writes the file) or a hand-written `corgi-compose.yml` - a `services:` map
with a `path` and a `start` script each, `db_services:` with an image and a
port - then `corgi init` clones what is missing and `corgi run` starts it.
[docs/getting-started.md](getting-started.md) walks the file.

## Reminders, tidy lessons and handing off (2.49)

**One-off reminders.** `corgi agent later` sets a timer the daemon keeps in
`timers.json`. When it is due it rings the phone and the desktop, or with
`--session` types the text into that session, as if you had. A laptop that
slept through it fires it on waking and says so.

```bash
corgi agent later 2h "check whether PR #12 got a review"
corgi agent later tomorrow 9:00 "standup: the migration"
corgi agent later 45m "look at the CI run again" --session api
corgi agent later                 # what is waiting
corgi agent later cancel 3fa2c1
```

**Dreaming.** Once a week the daemon tidies each workspace's lessons: a
lesson that says what a newer one says is merged into it, one older than 180
days or past the newest 60 is put away. What it takes out goes to
`lessons/<workspace>.dreamed.md` with the reason, and lines you wrote by hand
stay. `corgi agent lesson dream --dry-run` shows what it would do.

**Handing off.** With peers set up, `handoff: true` in `config.yml` makes this
laptop step back from the tracker work while it is away - lid closed on
battery, or too hot - so a healthy peer takes the new tickets and fixes. It
takes the lead back once it is on the charger or cool again.

## A shell on a server or a peer, with no ssh keys (2.50)

`corgi agent term` opens a shell on another machine running corgi - a Linux
server, a laptop that is your peer - over the pairing link that is already
there: the tunnel or the LAN carries it, every frame is encrypted end to end
with keys from the pairing and a one-time ticket, and the machine being opened
decides who may. From the shell, ssh to anything else.

On the machine to open (off until turned on):

```bash
corgi agent term on
corgi agent term allow "office-mac"    # a peer laptop or a paired phone
corgi agent term deny "office-mac"
corgi agent term status
```

On a Mac the same two switches are in Corgi Bar › Settings › Remote screen ›
Devices: tick **Terminal** next to the phone or the peer. Ticking one turns
terminals on for the machine too.

From another machine: `corgi agent term build-server`. Corgi Bar opens the same
shell in a window, through this Mac's daemon, for any peer. Corgi Agents asks
where to open it first: the home folder or one of the registered workspaces. The
phone sends the workspace's name, never a path.

**Agents that use a Mac (hands).** An agent can look at and use a Mac through
Corgi Bar: `corgi_mac_windows` (text, cheap), `corgi_mac_look` (a JPEG, 1280 px
by default), `corgi_mac_act` (click, type, keys, scroll, drag), `corgi_mac_open`,
`corgi_mac_menus` and `corgi_mac_menu` (the front app's menu bar, pressed by path).
`corgi_mac_apps` lists the running apps, `corgi_mac_activate` brings one forward, and
`corgi_mac_state` says whether an agent may work now: free, at work, or paused by a person.
With `peer` it works on another paired Mac; without, on this one. Off until the
used Mac allows it: `corgi agent hands allow "office-mac"` (or `here` for this
Mac's own agents). While an agent works the Mac's edge glows and a banner names
it. A click or a key from you, Pause in the banner, Pause on the phone, or
`corgi agent hands pause` stops it before its next step: the agent is told a
person took the Mac and to try the step again later, and nothing reaches the
Mac until **Let it carry on** (`corgi agent hands resume`). A pause nobody
lifts ends after 30 minutes; Esc three times ends every session and pauses too.
Every call is written to the Mac's log with what it was (a menu path, an app,
the kinds of action) and whether it went through, never what was typed:
`corgi agent hands log`. An agent never types into a password field, and into
a terminal only when the Mac allows it (Corgi Bar › Settings › Remote screen ›
Let agents type in a terminal, off by default). Hidden apps never show in a screenshot, and over a
public tunnel the tools are off. The same from a shell: `corgi agent hands
windows|look|act|open --on <peer>`.

**Mirror and Fit, and the rest of the viewer (2.56).** Mirror shows the Mac's
whole display. Fit sends the part of it shaped like the phone, at full
sharpness, and moves it along when the pointer pushes an edge. Picture is Sharp
(60 frames, most bits), Smooth or Fast; when the screen stops moving the Mac
sends a sharper frame by itself. The keys above the key row follow the app in
front (Back and Reload in a browser, Build and Run in Xcode), and the phone's
keyboard comes up when a text field on the Mac takes the focus. Pair a phone
from the Mac: Corgi Bar › Settings › Remote screen › Show QR.

**Comforts in the phone's viewer.** ⋯ › Apps shows the Mac's running apps
with their icons (tap brings one forward); ⋯ › Menus of the app in front
lists its menu bar, pressed from the phone. Follow what needs me jumps to the
window of a session that starts waiting on you, and a tap on a waiting
session in the rail shows its window (hold it for the session). A snapshot
goes into a session as a picture, or to the share sheet.

**A session's own terminal, sharp, on the phone.** Corgi Agents › a session ›
Its terminal shows that session's terminal as text, live: tmux panes (servers
and peers), iTerm tabs, Terminal.app tabs, and VS Code terminals with the
corgi VS Code extension 2.35+. Text, not a video of it: always sharp, a few
KB, fine on a weak signal. The key row (1 2 3, Enter, Esc, arrows, Shift+Tab,
Ctrl+C) answers a permission prompt right there. It reads only while the
screen is open, at most twice a second.

**Another Mac's screen, and waking it.** A peer Mac can be granted the screen
like a phone (`corgi agent screen grant "office-mac" control`, Touch ID on the
Mac that asks); Corgi Bar lists your peers with Screen, Terminal and Wake.
`corgi agent wake <peer>` sends Wake-on-LAN on this network: every peer says
how to wake it in its pulses, and the sleeping Mac needs "Wake for network
access" on. A phone opens one with
the same Face ID key it uses for the screen. Sessions are logged next to the
screen sessions (`corgi agent screen log`); an idle shell ends after the
remote screen's idle stop.

## The Mac's screen on a phone, an iPad or another Mac (2.49)

Corgi Bar shares the Mac's screen with Corgi Agents on an iPhone, iPad or
another Mac: touch it or use the phone as a trackpad, type on a real keyboard,
pick one window, drop files across, share the clipboard. It is off until you
turn it on.

```bash
corgi agent screen on              # Corgi Bar starts sharing
corgi agent screen devices         # paired devices and what each may do
corgi agent screen grant "iPad" control   # control, watch or off
corgi agent screen reach nearby    # same network only (default: away too)
corgi agent screen router off      # away: never ask the router to open ports
corgi agent screen off             # every session ends, nothing listens
corgi agent screen log             # the last sessions
```

How a session opens:

1. The phone asks the daemon over the sealed pairing channel, signed by a
   Face ID key that lives in the phone's Secure Enclave.
2. The daemon checks the switch, the device (never a viewer or connector
   token; a peer Mac only with a grant) and its grant, and hands back a
   one-time ticket that expires in a minute, the session certificate's
   fingerprint and the Mac's addresses.
3. The phone connects to Corgi Bar: QUIC with TLS 1.3 and the pinned
   certificate for the handshake and control, then a fast lane of
   ChaCha20-Poly1305 UDP packets keyed from that TLS session for video and
   pointer. A new device is asked about on the Mac the first time.

Away from home no Tailscale or VPN is needed. The phone tries, at once: the
Mac's own network, Tailscale or IPv6 when there, and a port the router opened
(UPnP or NAT-PMP, asked for 30 minutes at a time and closed when the screen
turns off; `router off` never asks). After 1.5 s with no answer it goes
through the corgi tunnel the phone already uses: the same encrypted QUIC
session inside a WebSocket, through a one-time relay ticket that opens a pipe
to Corgi Bar and nothing else. Slower than direct, and it always works.

Settings live in Corgi Bar › Settings › Remote screen (and in
`screen/settings.json` in the agent directory): reach, ask on the Mac every
time, control while locked, idle stop, hidden apps (password managers,
Messages and Mail by default), clipboard, files (saved in Downloads › Corgi),
and darkening the Mac's own screen while someone is connected. The menu bar
shows a red eye during a session; Esc three times on the Mac ends it.

## A phone app

The Claude app already covers the conversation. What it has no concept of -
which stacks exist, whether the daemon is up, a cross-repo diff - is sketched in
[corgi-remote](remote-app.md). Nothing is built; the document mostly records
what *not* to build.

## Licensing

Supervising `claude remote-control` on your own machine, for your own work,
under your own login is ordinary individual use - Remote Control is a
first-party feature built for exactly that.

Hosting it for other people, or routing anyone else's requests through your
seat, is not. If agent mode ever grows a multi-user mode, that mode must require
API-key authentication and refuse to start on subscription credentials.

## What runs leave, and what corgi does with it (2.32)

Every unattended run ends with a `## Left for you` list when a person has
something to do. corgi keeps those items, ticks off the ones it sees happen
(green checks, a merge) and lists the rest: `corgi agent left`, the board's
`left`, the phone's `/launch/left`. When its pull requests are all merged or
closed, the rest close too; a follow-up ("file a ticket") stays a week after a merge.

An isolated run in a workspace with `db_services` is told how to start a stack
of its own - `corgi --isolate run-<ticket> db -u --wait`, then
`corgi --isolate run-<ticket> exec <service> --feature <branch> -- <command>` -
so a migration or a spec that needs a database runs instead of being skipped.
The databases start empty: the run builds what a check needs from the schema
and the specs' own fixtures, and is told never to load a dump, since a
production-sized copy takes hours. A workspace whose database is too big to
work without takes `watch enable --run-db shared`: runs use the workspace's
own databases, read only - no migration, seed, restore or write; a check that
needs one is left for you. `--run-db off` says nothing about databases.
corgi stops those databases and frees the lease when the run ends. A worktree
also gets the main checkout's `node_modules` (or `vendor`, `deps`) as a
copy-on-write copy when the lockfile is the same, so lint and tests do not
start with "not installed".

`gh` and `glab` calls inside a run end after two minutes instead of hanging the
run (a wrapper on the run's PATH; perl does the timing).

The board (`sessions.json`) carries three more lists for the apps:

| Field | What |
|---|---|
| `left` | items runs left for a person, open first, closed ones for a day with who closed them (`checks ✓`, `merged`, `you`, `phone`) |
| `stalled` | your own pull requests that wait: approved and green for a day (`action: merge`, `POST /launch/pull {link, do: "merge"}`), changes asked for two days ago, checks red for a day (`action: work`, with a `prompt` for a new session) |
| `runSpend` | the week's unattended runs: dollars, runs, failed, skipped checks, runs that found nothing and what they cost, merged pull requests and the cost per merged one, and a fortnight of days |
| `selfCheck` | the self-check's headline and lines |

A stopped session whose branch conflicts with main is told to rebase under
`--rebase` too, not only under `--hand-over`.

