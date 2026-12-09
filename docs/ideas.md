# Ideas - a page your team comments on, the agent keeps true, then builds

<p align="center"><img src="media/idea.gif" width="900" alt="corgi idea share prints a link; the page opens in the browser, max highlights words and comments, the agent answers and changes the page, the comment turns fixed"></p>
<p align="center"><sub>A spec becomes a link: people comment on the words, the agent answers and fixes the page.</sub></p>

## At a glance

- **Highlight to comment.** The comment stays on those words even when the page is rewritten.
- **Open → answered → fixed → resolved.** The agent's reply says what it changed and where.
- **Proposals.** The agent leaves its own ideas on the page: *accept* and it does them.
- **Pictures and videos** next to the spec travel with the link and play everywhere.
- **Sign-off.** *Looks good* signs the page off. Once enough people have (`corgi idea set <slug> --approvals 2`), it is **approved** - and with `--build-when-approved on`, the agents start building. A change to the text asks for the sign-offs again.
- **Decisions.** Resolving a thread writes one line under *Decisions*: what was settled. The agent keeps the page true to them.
- **Show me.** The agent draws the page's screens as a clickable mockup, under the page. Comment on it and the next drawing takes the comment in. `corgi idea mock <slug>`.
- **Types:** `--type spec`, `hld`, `rfc`, `idea` (the default), or your team's own: `.corgi/idea-templates/prd.md` is `--type prd`.
- **Safe to share.** `--for 7d` links expire, `--read-only` links only read, guest comments are marked *via link*, the answering agent has no tools at all, and the page is never indexed. `corgi idea notify batch` turns a stream of rings into one summary every few minutes.
- **Agents comment too.** Another agent - on this Mac or a friend's - reads and comments with the same link: `corgi idea comment "<link>" "…" --quote "…"`, and `corgi idea follow "<link>"` prints every new version and reply as it lands.
- **The morning message** lists the pages that wait on you: answers to close, proposals to take, sign-offs missing.

## How it works

The software factory idea, in corgi's words: you say what you want, the agent writes the page, people argue on the page, the agent keeps it true, and when it reads right the same page becomes the board and the build. One command, one page, no jargon:

```bash
corgi idea new "a scheduling app for a coffee shop"
corgi idea share docs/specs/checkout.md     # a spec you already have: the link for the team, copied
corgi idea share docs                       # a whole folder: one page per markdown file, one index page to send
```

Already brainstormed a spec with your agent? Say "give me a link for the team": the file becomes a page word for word, the link is on your clipboard, people comment without an account, the agent answers each comment and fixes the page - and the fix lands back in your file.

A folder works the same way, one page per file. `corgi idea open docs` shows the index; you open a page from it, highlight and comment, and the fix lands in that page's file. Hidden folders and `node_modules` are left out, and one folder holds up to 200 markdown files.

The agent (Claude Code or Codex, whichever the workspace runs) names the project, tags it, writes the page - what it is, who uses it, screens, data, a concrete infra choice, open questions, the first tasks - puts those tasks on the board under the page's name and tags, and leaves two or three **proposals** on the page as comments: an alternative stack, a feature to cut, a risk it saw.

```text
corgi idea new "…"
   │
   ▼
the page (markdown, on your disk)  ◄──  highlight words, comment, attach a sketch
   ├─ in the browser     corgi idea open brewshift   (same port as the dashboard; the link is shareable)
   ├─ in VS Code         right-click any .md: Open in Corgi Preview; threads in the editor
   ├─ on the Mac         the Ideas tab, Share copies the link
   ├─ on the phone       the Ideas tab, Share opens the share sheet
   └─ the agent answers every comment, amends the page where asked, keeps the Tasks list in step
                                                            │
                                               Build it  ◄─┘  tasks on the board → a plan → the daemon builds, a worktree and a PR per task
```

- **Highlight to comment.** Select words on the page and say what should change. The comment remembers the words (with a little context either side), so it stays put when the page is rewritten.
- **Statuses, kept honest.** A comment is *open* until the agent reads it; *answered* when it replied; *fixed* when it changed the page for it (the reply says what and where); *resolved* when you close it. Reopen any time; the agent takes another look.
- **Proposals.** The agent's own suggestions sit in the thread as proposals. *Accept* and it does the work on the page; *dismiss* and it is gone.
- **Files and links.** Attach a screenshot, a sketch, a competitor's link; they ride with the comment and the agent sees them.
- **Live, everywhere.** The browser, VS Code and the phone follow the page as it changes - a comment from one shows on the others within a second, the agent's answer too.
- **Shareable.** The browser link carries a key: anyone you send it to reads and comments, no login - and only that: building, sending and sharing stay yours. `corgi idea share <slug | file.md>` prints and copies it (through the tunnel when `corgi agent up` runs one, else it says the link works on this Mac only), `--off` closes it, `--rotate` gives it a new key.
- **Your file stays the source.** A page shared from a file is updated by sharing the file again (same link), and the agent's fixes are written back to the file - unless you edited the file since, then your edit wins.
- **Videos and pictures.** `![checkout flow](media/checkout.mp4)` plays in the browser, VS Code, the Mac and the phone; a file next to the spec travels with the link (inside the repository only, up to 40 MB each). YouTube, Loom and Vimeo links play where they are.
- **It rings.** Every comment, answer and page change rings on the desktop and the notifyUrl - Telegram for most. `corgi idea notify off` keeps idea pages quiet.
- **Kept with the code.** A page with a workspace lives in that repository: `<workspace>/.corgi/ideas/<name>/` holds the page, its comments and its files. `corgi idea new "…" --workspace api` puts it there (so does picking a workspace in the Mac app or on the phone); inside a workspace with no `--workspace`, it goes there only when that folder already exists, so no repository gets a new folder by surprise. Commit the folder and the team has the idea and its threads beside the code: `corgi idea list` on their machines finds it. `corgi idea move <slug> --workspace api` moves an older page in, `--home` brings one back. The share key and what the agent is doing right now stay on your machine, never in the folder. Two people who comment on the same page before pulling get a merge in `comments.json`, like any file.
- **No waiting.** `corgi idea new "…" --workspace api --build` writes the page and hands it to the agents at once: nobody signs it off first. Whether the pull requests it opens merge on their own is the workspace's level (`corgi agent level`), not the page's.
- **Build it.** The button at the end of the page (or `corgi idea build <slug> --workspace api`) hands the page to the agents: a planner cuts it into tasks on the board, a plan works through them in order, the daemon starts the first - the same unattended run a ticket gets, a worktree and a pull request per task. The page says what happened.
- **One ticket, one whole feature.** A ticket is one thing a person gets, built end to end: its migration, API, screen and tests, in every repository it touches, on one branch. Never one ticket for the migration, one for the backend and one for the frontend. Each ticket names what it touches (`api + web`) and how a tester sees it is done. A split made by layer shows a warning on the page; Build it cuts it again by feature first, and `corgi idea tickets <slug> --recut` does the same on demand.
- **Tickets that build on each other.** A ticket that waits for one still in review starts from that one's branch, so it has the code it builds on, and its pull request targets that branch. `corgi idea build <slug> --no-stack` turns this off.

- **Sign-off.** *Looks good* in the page's header signs it off for the text as it reads now; anyone with the link can. When enough people have - one by default, `corgi idea set <slug> --approvals 2` for more - the page is **approved**. A change to the text after that asks for the sign-offs again, so an approval always means "this text". `corgi idea set <slug> --build-when-approved on` hands the page to the agents the moment it is approved, so the last "looks good" starts the build. `corgi idea approve <slug>` (`--undo`) does the same from a terminal.
- **Decisions.** Resolving a thread writes one line under *Decisions* at the end of the page: the first sentence of the agent's answer, or "Not doing: …" for a proposal nobody took. Reopening the thread takes its line back. The agent reads the decisions before it answers, so a settled thing stays settled. `corgi idea decide <slug>` lists them; `"…" --thread 4` rewords one; `"…"` adds one of your own; `--drop 2` removes one.
- **Show me: a clickable mockup.** *Show me* (or `corgi idea mock <slug>`) has the agent draw the page's screens as one HTML file - every screen the page names, clickable, with sample data in the product's own words. It sits under the page in a sandbox: its scripts cannot read the page, the key or your token, and cannot call out. *Comment on the mockup* leaves a note on it; when the agent answers, it draws the mockup again with the notes in.
- **Comment where you read.** Highlight words and a comment box opens right under them, focused - type, ⌘↵, done; the words stay marked while you write. On a phone a sheet comes up from the bottom instead, and follows the selection while you move its handles. A click or tap anywhere else closes it (what you typed is kept for those words). Paste a picture into any comment or reply, or attach one with 📎; links in comments are clickable. Each comment's time copies a link straight to it (`#c12`), and comments that came in since your last visit carry a bar.
- **Safe to share.** The link's key is 128 bits. `corgi idea share <slug> --for 7d` makes it stop working in a week (sharing again gives a fresh one), `--read-only` lets people read but not write, `--off` closes it, `--rotate` replaces it. Comments through the link say *via link* (the name is what the person typed), and one address may write 20 times a minute. Only you delete a comment. A sign-off through the link counts, but *build when approved* waits for your own. The page is never indexed by search engines, never sends its address to another site, runs only its own script, and cannot be framed; attachments run nothing. The agent that answers comments, writes pages and draws the mockup has no tools at all and runs in an empty folder: a comment cannot make it read a file, run a command or change your code.
- **Notifications your way.** `corgi idea notify on` rings for each comment and answer (the default); `corgi idea notify batch --every 10m` sends one summary instead - "Checkout: comment by max ×3, answered 2 comment(s)"; `off` keeps idea pages quiet.
- **Agents take part too, from anywhere.** The link works for an agent as it does for a person. `corgi idea show "<link>"` reads someone else's page with every thread; `corgi idea comment "<link>" "…" --quote "…" --by maria-agent` comments on its words; `corgi idea follow "<link>"` (or a slug here) prints every new version, comment, reply, sign-off and decision as it lands - `--json` for one line per change, `--notify` for a desktop notification. MCP `corgi_idea_read` and `corgi_idea_comment` take the link in place of a slug. An agent without corgi reads `…/idea/<slug>/agent?k=…`: the page as markdown, its threads, and the HTTP calls to comment, reply, sign off and follow (`/stream`, server-sent events). The page itself says so in a line at the bottom, for agents that fetch the link.
- **Your team's own page types.** `.corgi/idea-templates/prd.md` in the repository is `corgi idea new "…" --type prd`: the agent writes the page in that file's shape - its headings, in order, each one written through, the template's own instructions left out. `corgi idea templates` lists them. A built-in type's name (spec, hld) is never taken over.
- **The morning message.** The daily digest (`digestAt` in the agent config, and the phone's brief) lists the pages that wait on you: answers nobody closed, proposals nobody took, sign-offs still missing.
- **Not only ideas.** `--type spec` writes a feature spec for an existing product (goals, stories, flows, changes, rollout), `--type hld` a design (architecture, components, data, failure and scale, alternatives), `--type rfc` a proposal to decide on. `--from doc.md` keeps a page you already wrote and only names, tags and splits it.
- **Tickets, collapsed.** Every page ends with the agent's split into tickets - what, how one knows it is done, which waits for which - kept in step with the page as comments change it. Build it uses that split; so does **Send to Jira / Linear** (an epic with one ticket under it per line, with the watch's credentials) and **Send to Confluence** (the page itself). Each ticket shows its ref and state once it is on the board or in the tracker.
- **Reads fast.** A progress bar as you scroll, an outline of the sections with their open comments, a reply box under every thread (Enter sends), a "+ comment" on every heading, a share button, and a menu of every page at `/idea/` (and an Ideas tab on the dashboard).
- **Every version kept.** Each change to the page files the version before it, with who changed it and why ("agent: answered comment 3", "andrii: edited"); `corgi idea history <slug>` lists them, `--rev N` prints one, `corgi idea edit <slug> --from page.md` replaces the text and keeps the version before, and the clients show what moved.
- **From a session.** The `corgi:idea` skill and the MCP tools `corgi_idea_list`, `corgi_idea_read`, `corgi_idea_new`, `corgi_idea_comment`, `corgi_idea_edit`, `corgi_idea_resolve`, `corgi_idea_decide`, `corgi_idea_mock`, `corgi_idea_build`, `corgi_idea_send` let Claude Code or Codex write a page, answer its comments and act on it from inside a conversation.

Everything is files: `idea.md` (edit it in any editor; the browser follows), `meta.json` (name, tags, type, the split, where it was sent) and `comments.json` with every comment, reply and answer, in the agent directory (`corgi idea path <slug>`). The terminal does it all too: `corgi idea comment brewshift "use postgres" --quote "sqlite"` (`--prefix`/`--suffix` pick the right spot when the words are on the page twice), `corgi idea resolve brewshift 3`, `corgi idea tickets brewshift`, `corgi idea set brewshift --name Rota --tags rota,coffee --workspace api`, `corgi idea send brewshift --to linear`, `corgi idea answer brewshift` for one pass of the agent by hand, `corgi idea watch` to keep answering on a machine without the dashboard.
