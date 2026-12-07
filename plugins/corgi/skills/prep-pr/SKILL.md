---
name: prep-pr
description: "Use for \"prep my PR\", \"get this ready for review\", \"open a PR for this branch\". Runs the complexity gate, `corgi test --changed`, a second-reviewer pass, the risk score, then the draft PR. NOT reviewing someone else's PR (review)."
---

# Prep PR

**Done when:** every gate is green and the draft PR/MR URL is printed with its risk card - or the first red gate is named with its output after you tried to fix it. When the branch answers a tracked ticket or review (it sits in `corgi agent watch status`), also run `corgi agent watch done <KEY or link>` so its inbox rows close on this side.

Read `../_shared/conventions.md` and `../_shared/forge-commands.md` first.

One command to take a branch from "works on my machine" to a draft PR/MR a reviewer can
trust. It runs the gates `stories` runs before opening a PR, in order, and stops at the
first red.

## 0. Resolve

- Repos: the cwd repo, or every compose service whose branch is not `<base>`
  (`corgi context --json`). `<base>` and forge per `conventions.md`.
- Ticket key: from the branch name or the last commits; none → go on without (the
  title then has no key) and say so in one line.
- Dirty tree → the user asked for a PR of this work, so commit it on the branch in the
  repo's commit style. Ask only when a dirty file looks unrelated to the branch (another
  feature, a local config, a secret). Never checkout, stash or discard.

## 1. Gates, in order

1. **Complexity**: the `complexity` skill in `gate` mode on the diff vs `<base>`.
   `fail` → apply its tactics to the named function, re-gate. No PR on a failed gate.
2. **Tests**: `corgi test --changed --base <base>` (the whole test script of every repo
   that differs). It finds nothing changed → `corgi test --service <svc>` per repo in
   scope. Also run the repo's own CI gate when it has one (coverage floor, typecheck,
   lint) through `corgi exec <svc> -- <cmd>`.
   A diff that changes the build itself (a framework or SDK major, the bundler or
   compiler config, the app config, a native module major) also runs the workspace's CI
   whole-stack e2e from the branch: dispatch it, do not wait on it idle, read its result
   before the PR leaves draft. The CI runner has less memory, a cold cache and a
   production bundle; a local run shows none of the three. No such workflow → say so in
   the PR body.
3. **Second reviewer**: hunt the diff for every kind in
   `../_shared/second-reviewer.md` that applies, from the whole tree, each finding a
   scenario. Blocking → fix and re-run the tests; the rest → the PR body.
4. **Risk**: the `risk` skill on the local diff. Keep the card; it goes in the body.

A team skill that does one of these gates for this repo (`conventions.md` › Team skills)
runs in its place; name it in the table.

Show the four results in one table before drafting. Red → fix, re-run only the red
gate, continue.

## 2. Draft the PR/MR

Follow `stories` Phase 5: push the branch, create the draft with `forge-commands.md`
§6, title `<subject> [<key>]`, body with what / how / tests / issue link - what a
reviewer needs and nothing more (`../_shared/conventions.md` › Describing a change) -
then stamp the risk card. Add `## Assumptions` - the `align` picks nobody overruled, ≤5 bullets; omit
the section when there are none. Add `## You do` for any step only a person can run
(`../_shared/conventions.md` › Steps only a person can do); omit when none. Draft only;
a human flips it to ready. Multi-repo → one PR per repo, sibling links in each body,
contract lines on every side.

The PR is announced the moment it is up (`corgi agent chat announce`, run from the
workspace; a PR joining a story already announced → `announce --edit <post link>` with
every PR, not a second post; the ticket moves to review through the `tracker` skill when the user asked
for that) - never after CI, which is watched in the background and reported when it
ends. Offer, don't do: post the spec comment.

## Output

```
prep-pr <branch>
complexity  pass (max CC 7, threshold 10)
tests       api 212 passed · web 88 passed (corgi test --changed)
reviewer    2 fixed (check-then-write in invite, error toast) · checked: rollout, logs, delete
risk        4/10 medium · auto-approve: no (touches auth)
pr          <link> (draft)
next        gh pr checks <n> --watch
```
