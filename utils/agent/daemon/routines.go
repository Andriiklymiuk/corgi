package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"andriiklymiuk/corgi/utils"
	"andriiklymiuk/corgi/utils/agent/bots"
	"andriiklymiuk/corgi/utils/agent/config"
	"andriiklymiuk/corgi/utils/agent/watch"
	"andriiklymiuk/corgi/utils/atomicfile"
)

type routineState struct {
	mu   sync.Mutex
	path string
	Last map[string]time.Time `json:"last"`
}

func loadRoutineState(agentDir string) *routineState {
	s := &routineState{path: filepath.Join(agentDir, "watch", "routines.json"), Last: map[string]time.Time{}}
	if data, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(data, s)
	}
	if s.Last == nil {
		s.Last = map[string]time.Time{}
	}
	return s
}

func (s *routineState) get(key string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Last[key]
}

func (s *routineState) set(key string, at time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Last[key] = at
	if data, err := json.MarshalIndent(s, "", "  "); err == nil {
		_ = os.MkdirAll(filepath.Dir(s.path), 0o700)
		_ = atomicfile.Write(s.path, data, 0o600)
	}
}

func RoutineEvent(workspace string, r config.Routine, now time.Time) (watch.Event, bool) {
	prompt := strings.TrimSpace(r.Prompt)
	title := r.Name
	if k, ok := watch.CatalogKind(r.Kind); ok && prompt == "" {
		prompt = k.Prompt
		if title == "" {
			title = k.Name
		}
	}
	if prompt == "" || title == "" {
		return watch.Event{}, false
	}
	return watch.Event{
		Key:       "routine:" + workspace + ":" + title + ":" + now.Format("20060102-1504"),
		Source:    "routine",
		Kind:      watch.KindRoutine,
		Workspace: workspace,
		Ref:       "routine/" + title,
		Title:     title,
		Body:      prompt,
		At:        now,
	}, true
}

func (d *Daemon) runRoutines(ctx context.Context, now time.Time) {
	if d.watchState == nil {
		return
	}
	if d.routines == nil {
		d.routines = loadRoutineState(d.Dir)
	}
	for _, spec := range d.Watches {
		for _, r := range spec.Routines {
			if d.startRoutineIfDue(ctx, spec, r, now) {
				break
			}
		}
	}
}

func (d *Daemon) startRoutineIfDue(ctx context.Context, spec WatchSpec, r config.Routine, now time.Time) bool {
	if r.Off {
		return false
	}
	sched, err := watch.ParseSchedule(r.Schedule)
	if err != nil {
		return false
	}
	key := spec.Workspace + "/" + firstNonEmpty(r.Name, r.Kind)
	if !sched.Due(d.routines.get(key), now) {
		return false
	}
	e, ok := RoutineEvent(spec.Workspace, r, now)
	if !ok {
		return false
	}
	if reason := d.deferral(spec, now); reason != "" {
		d.logRoutineWait(spec.Workspace+"/"+e.Title, e.Title, reason)
		return false
	}
	if !d.claimFix(spec.Workspace, e.Ref) {
		return false
	}
	d.logRoutineWait(spec.Workspace+"/"+e.Title, e.Title, "")
	d.routines.set(key, now)
	d.startRoutine(ctx, spec, r, e)
	return true
}

func (d *Daemon) startRoutine(ctx context.Context, spec WatchSpec, r config.Routine, e watch.Event) {
	if b, ok := d.routineBot(spec, r); ok {
		utils.Infof("agent: routine %s starts in %s as %s\n", e.Title, spec.Workspace, b.Display())
		d.runs.Add(1)
		go func() {
			defer d.runs.Done()
			defer d.releaseFix(spec.Workspace, e.Ref)
			d.runBot(ctx, spec, b, e)
		}()
		return
	}
	d.watchState.Fixes.StartFor(e, time.Now())
	run := spec
	if r.Model != "" {
		run.Models = &config.ModelPolicy{Kinds: map[string]string{string(watch.KindRoutine): r.Model}}
	}
	utils.Infof("agent: routine %s starts in %s\n", e.Title, spec.Workspace)
	d.spawnFix(ctx, run, e)
}

func (d *Daemon) routineBot(spec WatchSpec, r config.Routine) (bots.Bot, bool) {
	if strings.TrimSpace(r.Bot) == "" {
		return bots.Bot{}, false
	}
	store, err := bots.Load(bots.Path(d.Dir))
	if err != nil {
		return bots.Bot{}, false
	}
	b, ok := store.Find(r.Bot)
	if !ok || b.Workspace != spec.Workspace {
		utils.Infof("agent: routine %s: no bot %q in %s, running plain\n", r.Name, r.Bot, spec.Workspace)
		return bots.Bot{}, false
	}
	return b, true
}

// routineAgain forgets the start of a run the daemon cut off, so the
// routine is due at the next start and not at tomorrow's slot.
func (d *Daemon) routineAgain(spec WatchSpec, e watch.Event) {
	if d.routines == nil {
		return
	}
	r := routineFor(spec, e)
	d.routines.set(spec.Workspace+"/"+firstNonEmpty(firstNonEmpty(r.Name, r.Kind), e.Title), time.Time{})
}

func routineFor(spec WatchSpec, e watch.Event) config.Routine {
	for _, r := range spec.Routines {
		if strings.EqualFold(firstNonEmpty(r.Name, r.Kind), e.Title) {
			return r
		}
	}
	return config.Routine{}
}

// routineReport is the one word a routine says when it is done: its first
// line, or the failure with the log to read. Pull requests it opened are
// listed under it.
func (d *Daemon) routineReport(spec WatchSpec, e watch.Event, out string, failed error, logPath string, links ...string) {
	if e.Kind != watch.KindRoutine {
		return
	}
	headline := routineHeadline(out)
	opens := d.runLink(e.Key)
	if failed != nil {
		headline = "failed: " + failed.Error()
		if logPath != "" && opens == "" {
			headline += " - log: " + logPath
		}
	}
	if headline == "" {
		headline = "finished with nothing to say"
	}
	report := e
	report.Key = e.Key + ":report"
	report.Title = e.Title + " - " + clipText(headline, 160)
	report.Body = ""
	if len(links) > 0 {
		report.URL = links[0]
	}
	d.watchState.MarkSeen(report.Key)
	d.appendWatchEvent(report)
	body := e.Title + ": " + clipText(withoutName(headline, e.Title), 160)
	if len(links) > 0 {
		body = watch.PullLines(body, links)
	}
	if failed == nil && len(links) == 0 && (upkeepRoutine(spec, e) || quietDigest(spec, e, headline)) {
		return
	}
	body += d.filedLines(spec, e, out)
	go d.ring(attention{title: notifyTitlePrefix + spec.Workspace, body: body, workspace: spec.Workspace, link: firstNonEmpty(report.URL, opens), run: e.Key})
}

func readsOnly(spec WatchSpec, e watch.Event) bool {
	if e.Kind != watch.KindRoutine {
		return false
	}
	if watch.ReadOnlyRoutine(e) {
		return true
	}
	k, ok := watch.CatalogKind(firstNonEmpty(routineFor(spec, e).Kind, e.Title))
	return ok && k.Reads
}

func pullsOpenedBy(spec WatchSpec, e watch.Event, out string) []string {
	if readsOnly(spec, e) {
		return nil
	}
	return uniqueStrings(prLink.FindAllString(out, -1))
}

// upkeepRoutine is a routine that works for the next session, not for the
// person: what it filed is on the board, and only a failure is a push.
func upkeepRoutine(spec WatchSpec, e watch.Event) bool {
	k, ok := watch.CatalogKind(firstNonEmpty(routineFor(spec, e).Kind, e.Title))
	return ok && k.Upkeep
}

const maxFiledLines = 5

func (d *Daemon) filedLines(spec WatchSpec, e watch.Event, out string) string {
	var b strings.Builder
	for i, t := range watch.TasksFiledBy(watch.LoadTasks(d.Dir).Tasks, spec.Workspace, e.At, out) {
		if i == maxFiledLines {
			break
		}
		b.WriteString("\n" + t.Ref() + " " + clipText(watch.TaskHeadline(t), 100))
	}
	return b.String()
}

var headlineLabel = regexp.MustCompile(`(?i)^(headline|digest[^:]{0,40}):\s*`)

// routineHeadline is the first line that says something: the "Outcome: …"
// line every unattended run opens with is for corgi, not for the push.
func routineHeadline(out string) string {
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		line = plainLine(line)
		if line == "" || watch.RunOutcome(line) != "" {
			continue
		}
		return headlineLabel.ReplaceAllString(line, "")
	}
	return ""
}

func withoutName(headline, name string) string {
	if name = strings.TrimSpace(name); name == "" || len(headline) <= len(name) || !strings.EqualFold(headline[:len(name)], name) {
		return headline
	}
	rest := strings.TrimLeft(headline[len(name):], " ")
	if !strings.HasPrefix(rest, ":") && !strings.HasPrefix(rest, "-") {
		return headline
	}
	if rest = strings.TrimSpace(strings.TrimLeft(rest, ":-")); rest != "" {
		return rest
	}
	return headline
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// logRoutineWait says why a routine waits once per reason, not on every tick.
func (d *Daemon) logRoutineWait(key, title, reason string) {
	d.attentionMu.Lock()
	if d.waitReasons == nil {
		d.waitReasons = map[string]string{}
	}
	same := d.waitReasons[key] == reason
	d.waitReasons[key] = reason
	d.attentionMu.Unlock()
	if !same && reason != "" {
		utils.Infof("agent: routine %s waits: %s\n", title, reason)
	}
}
