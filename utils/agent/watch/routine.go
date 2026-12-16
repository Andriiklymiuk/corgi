package watch

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const KindRoutine Kind = "routine"

type RoutineKind struct {
	Name    string
	What    string
	Prompt  string
	Default string
	Reads   bool
	Upkeep  bool
}

var Catalog = []RoutineKind{
	{Name: "digest", Reads: true, What: "what happened here since yesterday, in five bullets", Default: "daily 08:30",
		Prompt: "Write the morning digest for this workspace: pull requests opened, merged or gone red since yesterday, tickets that moved, anything stalled more than two days. Use gh/glab for pull requests and `corgi agent watch moved --since 24h` for tickets that moved (it reads with corgi's own tracker token); read, do not change. A check that was red before yesterday too is not new: say since when it has been red. At most five bullets, each one line, the most important first. Summarise, do not itemise. A pull request that waits for a review is not news: leave it out of the headline. Start your answer with a one-line headline; its first word is Quiet unless there is something for me to do today: a check that went red since yesterday, or work of mine that got stuck since yesterday. Merges, moved tickets and things that were stuck before yesterday are no reason to call me. A Quiet digest stays in the inbox and sends no message."},
	{Name: "babysit-pr", What: "keep my open pull requests moving: CI, reviews, at most three rounds", Default: "every 2h",
		Prompt: "For every open pull request of mine in this stack: check CI and the review comments. Fix what is real on the branch and push (at most three rounds per PR), reply to and dismiss what is not with one sentence saying why, and list what needs a person. Never merge, never force-push, never flip a draft to ready. Start your answer with a one-line headline: how many PRs are green, red, waiting."},
	{Name: "deps", What: "triage dependency-bump pull requests: safe, dead, verify", Default: "weekly Mon 09:00",
		Prompt: "Look at every open dependency-bump pull request (renovate, dependabot) in this stack. For each, say SAFE (patch or minor, changelog clean, CI green), DEAD (superseded, or the dependency is unused - say where you looked) or VERIFY (major, security, or a behaviour change - name the change). Read only: change nothing, merge nothing. Start with a one-line headline: counts per class."},
	{Name: "release-notes", What: "draft release notes since the last tag", Default: "weekly Fri 16:00",
		Prompt: "Draft release notes for this stack since the last git tag in each repository: merged pull requests grouped by the tickets they close, in words a user of the product understands, breaking changes first. Open one draft pull request per repository on a branch release-notes/<date> with the notes as the changelog entry; do not tag, do not publish. Start with a one-line headline."},
	{Name: "flaky", Reads: true, What: "find tests that pass and fail without a change", Default: "daily 03:00",
		Prompt: "Run the test suite of every service twice (corgi test, or each service's own command). Report every test whose result differed between the two runs, with the failing output. Open one ticket per flaky test on the tracker with the evidence, unless one already exists - search first. Change no code. Start with a one-line headline: how many flaky tests."},
	{Name: "suggest", Reads: true, What: "one thing worth building next, with the evidence, as a task on the board", Default: "weekly Mon 09:30",
		Prompt: "Be the proactive engineer for this stack: find the one thing worth building next and put it on the board. Read what is here first: corgi context --json, the READMEs, the routes and screens, the tests, git log since last week, .corgi/memory if present, corgi agent kanban --json for what is already planned or blocked, corgi suggest-history list --json for what was proposed before. Look for a feature the product almost does and a user would feel, or a thing a developer here trips on every day. Pick ONE, with evidence you can point at: a file and line, a promise the README makes that the code does not keep, a path with no test, a step done by hand. Skip anything already on the board, in the history, or rejected in memory. Then run corgi agent task add \"<title>\" --body \"<why now, the evidence, the change in three lines, how you will know it worked>\" and corgi suggest-history record --slug <slug> --status proposed --title \"<title>\". Change no code, open no pull request, file nothing on the tracker. Start your answer with a one-line headline: the idea and why."},
	{Name: "lessons", Reads: true, Upkeep: true, What: "turn last fortnight's reviews of my pull requests into rules every session reads", Default: "weekly Mon 08:00",
		Prompt: "Learn from the reviews of my own pull requests in this workspace, so the next one does not get the same comments. Find the repositories with `corgi context --json`. List my pull requests or merge requests updated in the last 14 days in them (gh search prs --author @me --updated, or glab mr list --author=@me), and read every reviewer comment with `corgi agent watch pr threads --all <url>...` plus each review's summary. Skip bots and my own replies. Sort the findings by kind: two steps that should be one (a check then a write, a toggle, a retried send, a stale response), the old clients still running during a rollout, a quiet fallback (a missing env var, an unknown read as allowed), another reader of a changed meaning, personal data in logs or errors, what the person sees when it fails, a delete that leaves data behind, a test that passes with the bug, a claim the change made false, a house rule of the repository, a product value nobody gave. For each kind that came up, check the repository for the helper, file or command that does it right, then write one rule a later session can follow before writing code: `corgi agent lesson add \"<repo>: <rule>\"`. The rule, never the finding; name the real helper, file or command; at most eight new rules; skip one that `corgi agent lesson list` already holds in other words. Change no code and post nothing. Start your answer with a one-line headline: how many reviews read, how many rules added."},
	{Name: "doc-drift", What: "docs that name what changed on main this week", Default: "weekly Mon 10:00",
		Prompt: "Run `corgi docs check --base $(git describe --tags --abbrev=0 2>/dev/null || echo HEAD~30)` in this workspace. For every doc it lists, read the doc and the change it names, fix the doc if it is wrong now, and open one draft pull request with the doc fixes. Fix stale CLAUDE.md pointers too. Start with a one-line headline: docs touched."},
	{Name: "retro", Reads: true, Upkeep: true, What: "what went wrong in this workspace's runs and sessions, filed as tasks that improve the skills and checks", Default: "weekly Mon 07:30",
		Prompt: "Run a retro of the work done in this workspace, with the corgi improve-skill flow in retro mode. Nothing filed is a good retro: a task that is wrong costs a person more than the mistake it was about.\n\nRead: `corgi agent selfcheck --workspace .` (it names the runs behind each number), `corgi agent history --days 7 --workspace . --json`, and for every run that failed, skipped a check or says in its own words that something was wrong, its log with `corgi agent history log <ref> --workspace .`. Then this week's sessions, as the retro mode says. Then `corgi agent task list --all --json`: how earlier retro tasks ended. The comment on a canceled one says why it was wrong; do not file that kind again, and skip a cause an open task already covers.\n\nGroup by cause, not by symptom. Then try to kill each cause, and drop it unless it survives all of these:\n1. The exchange. Open it (`--show <session>:<line>` on the same command) and read what was asked, what the agent did and what it answered. A question whose answer was \"yes, done\" is no correction, and a person may be quoting the agent back. Write in one line what the person meant.\n2. The facts then. Check what the cause rests on against the log, the forge, the store or git at that moment. The person's sentence can be wrong too.\n3. The numbers. Name the runs or sessions behind each count. Leave out other workspaces, and reports that only talk about a problem.\n4. The replay. Put the change in place and walk that exact moment again: what it would have seen, what it would have done. If the moment goes the same way, the change is wrong.\n5. What it breaks. Find the commands, scripts and workflows that use what the change refuses, and read them. A change that stalls an unattended run, breaks a workflow on the same tool, or posts or files anything under the person's name is not a fix.\n6. What is already there. The guard's rules, the skills, the settings, the memory, and the commits since it happened.\n7. Whether it comes back. Once, noticed at once and undone for free is not a task. One time is enough when the result left the machine wrong (posted, pushed, shipped), or the person said never again.\n\nFile at most three of what is left, one task each: `corgi agent task add \"Retro: <cause in a few words>\" --body \"<what happened, with session:line or run ref; what the person meant; the cause; the cheapest layer that stops it - a check first, a skill line last - and the exact change; the replay; what you checked it against; how we will know next week>\"`. A change to corgi itself (its command, its plugin's skills, its guard) is a task only when this workspace is corgi's own repository; from anywhere else, record it in one line with `corgi feedback note`, with no names, code or paths, and corgi's own retro reads `corgi feedback list --json`. A person reads a task and presses Work on it, and that session makes the change with the improve-skill flow. Change no file and open no pull request here, and never propose changing a test, an eval or a check so that it passes. Start your answer with a one-line headline: how many runs and sessions, then what you filed, or that nothing was worth a task. After it, one line per task, then one line per cause you dropped and which check dropped it. No list of things for the person to do."},
	{Name: "ratchet", What: "tighten one automated check, so a mistake that happened cannot come back", Default: "weekly Wed 09:00",
		Prompt: "Pick the one automated check in this stack whose tightening would have caught the most recent real mistake: a lint rule, a type setting, a CI job, a hook. Look at the last fortnight's review comments and failed runs for the evidence. Make that one change on a branch, fix what it finds, and open a draft pull request that says what it now catches. Never loosen a check. If there is nothing to tighten, say so in one line."},
	{Name: "scenarios", Reads: true, What: "judge main against the stories kept outside the repository", Default: "daily 05:00",
		Prompt: "Run `corgi agent scenario run --json` in this workspace. Report the satisfaction share and, for each miss, the judge's one line. Never open the scenarios folder and never quote a scenario: the people and agents fixing this must not read their own exam."},
}

func ReadOnlyRoutine(e Event) bool {
	if e.Kind != KindRoutine {
		return false
	}
	k, ok := CatalogKind(e.Title)
	return ok && k.Reads && strings.TrimSpace(e.Body) == strings.TrimSpace(k.Prompt)
}

func (r FixRecord) reportOnly() bool {
	if Kind(r.Kind) != KindRoutine {
		return false
	}
	k, ok := CatalogKind(strings.TrimPrefix(r.Ref, "routine/"))
	return ok && k.Reads
}

func CatalogKind(name string) (RoutineKind, bool) {
	for _, k := range Catalog {
		if strings.EqualFold(strings.TrimSpace(name), k.Name) {
			return k, true
		}
	}
	return RoutineKind{}, false
}

type Schedule struct {
	Every   time.Duration
	At      int
	Weekday time.Weekday
	Weekly  bool
	Daily   bool
}

var weekdays = map[string]time.Weekday{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

func ParseSchedule(text string) (Schedule, error) {
	f := strings.Fields(strings.ToLower(strings.TrimSpace(text)))
	usage := fmt.Errorf("a schedule is \"daily HH:MM\", \"every 6h\" (or 30m) or \"weekly Mon HH:MM\", not %q", text)
	if len(f) == 0 {
		return Schedule{}, usage
	}
	switch f[0] {
	case "every":
		if len(f) != 2 {
			return Schedule{}, usage
		}
		d, err := time.ParseDuration(f[1])
		if err != nil || d < 5*time.Minute {
			return Schedule{}, fmt.Errorf("every needs a duration of at least 5m, not %q", f[1])
		}
		return Schedule{Every: d}, nil
	case "daily":
		if len(f) != 2 {
			return Schedule{}, usage
		}
		at, err := parseClock(f[1])
		if err != nil {
			return Schedule{}, err
		}
		return Schedule{Daily: true, At: at}, nil
	case "weekly":
		if len(f) != 3 {
			return Schedule{}, usage
		}
		day := f[1]
		if len(day) > 3 {
			day = day[:3]
		}
		wd, ok := weekdays[day]
		if !ok {
			return Schedule{}, fmt.Errorf("weekly needs a day name, not %q", f[1])
		}
		at, err := parseClock(f[2])
		if err != nil {
			return Schedule{}, err
		}
		return Schedule{Weekly: true, Weekday: wd, At: at}, nil
	}
	return Schedule{}, usage
}

func parseClock(s string) (int, error) {
	hh, mm, ok := strings.Cut(s, ":")
	h, err1 := strconv.Atoi(hh)
	m, err2 := strconv.Atoi(mm)
	if !ok || err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, fmt.Errorf("a time is HH:MM, not %q", s)
	}
	return h*60 + m, nil
}

func (s Schedule) Due(last, now time.Time) bool {
	switch {
	case s.Every > 0:
		return last.IsZero() || now.Sub(last) >= s.Every
	case s.Daily:
		slot := time.Date(now.Year(), now.Month(), now.Day(), s.At/60, s.At%60, 0, 0, now.Location())
		return !now.Before(slot) && last.Before(slot)
	case s.Weekly:
		if now.Weekday() != s.Weekday {
			return false
		}
		slot := time.Date(now.Year(), now.Month(), now.Day(), s.At/60, s.At%60, 0, 0, now.Location())
		return !now.Before(slot) && last.Before(slot)
	}
	return false
}

func (s Schedule) String() string {
	switch {
	case s.Every > 0:
		return "every " + s.Every.String()
	case s.Daily:
		return fmt.Sprintf("daily %02d:%02d", s.At/60, s.At%60)
	case s.Weekly:
		return fmt.Sprintf("weekly %s %02d:%02d", s.Weekday.String()[:3], s.At/60, s.At%60)
	}
	return ""
}

const RoutineReportTTL = 24 * time.Hour

type InboxKeeper struct {
	seen map[string]bool
	now  time.Time
}

func NewInboxKeeper(now time.Time) *InboxKeeper {
	return &InboxKeeper{seen: map[string]bool{}, now: now}
}

func (k *InboxKeeper) Keep(e Event) bool {
	if e.Kind == KindRoutine && k.now.Sub(e.At) > RoutineReportTTL {
		return false
	}
	thread := e.Ref
	if thread == "" {
		thread = e.Key
	}
	if k.seen[thread] {
		return false
	}
	k.seen[thread] = true
	return true
}
