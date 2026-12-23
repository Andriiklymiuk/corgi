# From a skill to a software factory

corgi is a ladder. You can call one skill by hand, or let agents take tickets to merged code while you write specs.
Stand wherever suits the repo. `corgi agent level` says where you are and what comes next.

```bash
corgi agent level                                  # this workspace
corgi agent level --all                            # every workspace
corgi agent level 3                                # move this workspace, and only this one
corgi agent level 4 --done-when "go test ./..."
corgi agent level 1 --workspace payments
corgi agent restart                                # applies it
```

Each workspace has its own rung, so docs can run high while payments stays low. Going up refuses a rung whose
brake is missing. Going down turns the accelerators off and keeps your checks and caps. The level is not a separate
setting: it is what the watch settings add up to, so `watch enable` and `level` always agree.

## The ladder

| Level | You | Agents | Turn it on |
|---|---|---|---|
| 1 You drive | start each session | do what you ask | `/corgi:review`, `/corgi:run`, any skill |
| 2 It tells you | get rung, start the work | watch trackers and PRs | `corgi agent level 2` |
| 3 It drafts, you review | read every diff | take tickets to draft PRs | `corgi agent level 3` |
| 4 It works a shift | write specs and checks, read PRs | run in worktrees, on a clock, in plans | `corgi agent level 4 --done-when "..."`, `corgi agent plan`, `corgi agent routine` |
| 5 Lights out | write specs and scenarios, read what is held for you | merge low-risk work that passes | `corgi agent scenario add`, then `corgi agent level 5` |

Level 5 is not the goal for every repo. It needs tests you trust and scenarios it cannot read, and it is the wrong
place for payments, auth and migrations.

## The loop on one ticket

```text
new task ─▶ agent works ─▶ draft PR ─▶ a person comments
                ▲                            │
                └────── agent works again ◄──┘        then merge
```

```bash
corgi agent task add "Fix the export" --workspace api --run       # or the dashboard: Start now, without me
corgi agent task comment TASK-3 "the total is still wrong"        # or the box on the dashboard card
```

- Needs level 3 or up in that workspace. Below that a task waits for you to press Work on it.
- A person's comment starts a new run with the whole thread. What the run came to is posted back on the thread. The
  agent's own posts wake nothing.
- **Other reviewers:** comments on the pull request wake it too, with `--prs` (and `--bots` for review bots). That is
  where teammates work, and they need no corgi. A dashboard comment needs a paired device; a viewer device can read only.
- A comment on a task with an editor session open still starts a separate run, so close that session first.
- The thread box is on the dashboard and in the CLI. The phone and Mac apps show the thread but cannot write to it yet.

## Errors you can pick from

New errors land in the inbox. You press Work on it or Ignore. Nothing starts by itself unless you add
`--auto-for errors`, because error text comes from outside and a noisy service would spend your window.

```bash
corgi agent watch auth sentry --token <token>                     # needs event:read and org:read; per workspace with --local
corgi agent watch enable --workspace api --sentry-org acme --sentry-project api,web --sentry-level error
corgi agent watch hooks --workspace api                           # prints the Coralogix webhook URL
```

- **Sentry:** polled, new issues only, `error` and worse by default. Self-hosted: `watch auth sentry --url`.
- **Coralogix:** an outbound webhook to `/hooks/coralogix?workspace=<id>&token=<secret>`, so the machine needs a public
  address (`corgi agent tunnel setup`). The body takes `alert_name`, `alert_id`, `description`, `severity`, `alert_url`.
  Other tools that can post JSON work with the same fields. One alert counts once a day.

## Several machines, or a server

| Setup | What you get | How |
|---|---|---|
| One server | Runs while your laptop sleeps, one dashboard for everyone | `corgi agent container up --host ssh://me@build-1`, or [a Linux box](agent.md), then a tunnel |
| Laptops on one tracker | One leads per tracker, another takes over when it sleeps | `corgi agent peers invite`, then `join` |
| Tasks on another machine | Add here, run there | `corgi agent task add "..." --workspace api --on build-1` |
| Move a task | The task and its thread go there | `corgi agent task send TASK-3 --to build-1` |

**Tasks move too.** Each machine leaves its peers a copy of the tasks waiting for a run. When a machine has been
silent for 10 minutes, a peer that runs fixes for that workspace takes them; the first by name, so only one does. The
machine that went away hears about it when it returns, and its copy says where the task went.

- Only a task that has not started moves. A run in progress stays where it is, because a sleeping machine can still
  finish it.
- If both machines run but cannot reach each other, both can start the task: you get two draft PRs to pick from.
- A paired machine can give this one a task, which can start a run where the workspace is at level 3 or up. It still
  cannot read the board or anything else. Pair only machines you trust.

## What merges with nobody reading it

Level 5 turns on `--merge-unread`. `--auto-merge` alone still waits for an approval. All of these must hold:

| Check | Who says |
|---|---|
| A run opened it, and it is yours. One you opened by hand never merges this way | corgi's log of runs |
| Checks passing, at least one exists, nobody asked for changes | the forge |
| The latest run on it ended clean and skipped no check | corgi's log of runs |
| At most 25 files and 400 changed lines | the forge's diff |
| No auth, secrets, payments, data, schema, CI, infra, release, dependencies, native code or check config, and no removed test | the forge's diff |
| Risk card of 2 or below | the run's own score |
| At least 90% of the hidden scenarios pass on that exact commit | a separate judge, once per commit |

The run's score can only hold a pull request back: the rules on the diff do not read it. Anything short of this waits
for you with one ring that says why, and a new push is judged again. Matching on paths is deliberately blunt, so expect
false alarms: `tokens.css` waits too. If the repo requires a review, the forge refuses the merge and you hear that once.

To step back: `corgi agent level 4 --workspace api`, then `corgi agent restart`.

## A board that stays true

| What | How it stays true |
|---|---|
| Open pull requests | Every one is asked about at least every 30 minutes, a few each round, even if nothing mentions it |
| "Not merged for 8 days" | Shown only if the pull request was checked in the last day |
| Left for you | Closes when its pull requests are merged or closed. A follow-up ("file a ticket") stays a week after a merge |
| Tasks | Merged is Done, closed is Canceled, an open pull request is Review, a failed run goes back to Todo with the reason |
| Inbox | Older rows take turns being checked, not only the newest 25 |

Catching up on old news is silent: a pull request found merged after more than a week rings nobody and moves no ticket.

## Three brakes

Every automatic trigger is an accelerator. Fit a brake first.

- **Checks:** `--done-when`, `corgi agent guard`, `corgi agent scope`, CI.
- **Review by something that reads the diff cold:** `/corgi:review`, the second reviewer in `stories`.
- **A person:** `--plan-review`, a human merge, a cap on runs (`--max-per-day`, `--limit-ceiling`).

Add one trigger at a time, throttled. Open the throttle when `corgi agent scorecard` shows runs ending green.

## Scenarios

An agent that can read its tests can pass them without doing the work. A scenario is a story kept outside the
repository. A separate read-only run tries the behaviour and says if a person would be satisfied.

```bash
corgi agent scenario add refund --text "A customer who paid yesterday asks for a refund and sees it on their statement."
corgi agent scenario run --dir <worktree> --times 3 --min 90
corgi agent routine add scenarios
```

Results are a share over runs, kept per workspace. The folder is out of the way, not locked: a session on the same
machine could open it, so run the builder and the judge on separate accounts if that matters.

## Plans are graphs

```bash
corgi agent plan "add rate limits to the public API" --retries 1 --slots 2
corgi agent plan graph P-3 --dot | dot -Tpng -o plan.png
```

Tasks wait for the ones they depend on and run side by side in worktrees. State lives on disk, so a restart resumes.
A failed task starts again with the reason, up to three times, then waits for a person.

## It improves itself

| Routine | What it does |
|---|---|
| `retro` | reads the workspace's runs (selfcheck, history, each run's log) and this week's sessions a person typed in; tries to kill each cause it finds (the whole exchange, the facts at that moment, the runs behind a number, a replay with the change in place, what it would break) and files at most three that survive as tasks a person starts - often none |
| `ratchet` | tightens one automated check a week, never loosens one |
| `lessons` | turns reviews of your PRs into rules every session reads |
| `scenarios` | judges main against the stories kept outside the repository |

The loop proposes and a person approves. Nothing may change its own test or eval to pass, and a change is judged by
what the scorecard shows the week after.

## Read more

- [The five levels](https://www.danshapiro.com/blog/2026/01/the-five-levels-from-spicy-autocomplete-to-the-software-factory/)
- [How one team runs a software factory](https://simonwillison.net/2026/Feb/7/software-factory/) and [its techniques](https://factory.strongdm.ai/techniques)
- [Symphony: a tracker as the control plane](https://openai.com/index/open-source-codex-orchestration-symphony/)
