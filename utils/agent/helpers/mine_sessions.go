package helpers

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	mineUsage = `What went wrong across recent Claude Code sessions: tool errors, repeated failing
calls, calls a person stopped, skill use, and each place where a person stepped in, with
what the agent did before it and what it answered. Each error names one place to --show.

    corgi agent helper mine-sessions [--last 30] [--days 7] [--root DIR ...] [--project DIR ...]
    corgi agent helper mine-sessions --show <session>:<line> [--around 15]

Roots default to every ~/.claude*/projects. Only sessions a person typed in are read:
headless runs (unattended runs, evals, scripts) are counted and left out. The output
holds real project data: read it, never paste it into a skill.

`
	smallestTranscript = 20000
	exchangesShown     = 25
	errorsShown        = 40
	skillsShown        = 25
	sameStart          = 150
)

var (
	steppedIn      = regexp.MustCompile(`(?i)\b(no|why|wrong|don'?t|didn'?t|doesn'?t|still|again|forgot|instead|have you|did you|are you sure|stop)\b|\?\?`)
	notAPerson     = regexp.MustCompile(`^(<|\[Request interrupted|\[Image|Base directory for this skill|This session is being continued|\[SYSTEM NOTIFICATION)`)
	stoppedByHand  = regexp.MustCompile(`The user doesn't want to proceed with this tool use|The user's next message may contain a correction`)
	leadingCd      = regexp.MustCompile(`^cd \S+ *(?:&&|;) *`)
	pathLike       = regexp.MustCompile(`/[\p{L}\p{N}_./~-]+`)
	hashLike       = regexp.MustCompile(`\b[0-9a-f]{7,}\b`)
	digits         = regexp.MustCompile(`\p{Nd}+`)
	notAlphanumber = regexp.MustCompile(`[^A-Za-z0-9]`)
)

type transcriptRow = map[string]any

type exchange struct {
	session, at, skill, before, said, after string
	line                                    int
}

type tally struct {
	order []string
	count map[string]int
}

func (t *tally) add(key string) {
	if t.count == nil {
		t.count = map[string]int{}
	}
	if _, seen := t.count[key]; !seen {
		t.order = append(t.order, key)
	}
	t.count[key]++
}

func (t *tally) mostCommon() []string {
	keys := append([]string(nil), t.order...)
	sort.SliceStable(keys, func(i, j int) bool { return t.count[keys[i]] > t.count[keys[j]] })
	return keys
}

type mined struct {
	errorOrder []string
	errors     map[string][]string
	first      map[string]string
	stopped    []string
	resent     []string
	retries    tally
	skills     tally
	calls      map[string]int
	exchanges  []*exchange
}

type mineOptions struct {
	last, days, around int
	roots, projects    []string
	show               string
}

type repeated []string

func (r *repeated) String() string     { return strings.Join(*r, ",") }
func (r *repeated) Set(v string) error { *r = append(*r, v); return nil }

func MineSessions(args []string, stdout, stderr io.Writer) int {
	var o mineOptions
	flags := flag.NewFlagSet("mine-sessions", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		fmt.Fprint(stdout, mineUsage)
		flags.SetOutput(stdout)
		flags.PrintDefaults()
		flags.SetOutput(stderr)
	}
	flags.IntVar(&o.last, "last", 30, "newest sessions per root")
	flags.IntVar(&o.days, "days", 0, "only sessions touched in this many days")
	flags.Var((*repeated)(&o.roots), "root", "a Claude account's projects folder, e.g. ~/.claude-work/projects")
	flags.Var((*repeated)(&o.projects), "project", "only sessions run in this folder or below it")
	flags.StringVar(&o.show, "show", "", "<session>:<line> - the exchange around one line the list printed")
	flags.IntVar(&o.around, "around", 15, "with --show: how many rows on each side")
	if err := flags.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if o.show != "" {
		return showExchange(o, stdout, stderr)
	}
	reportSessions(o, stdout)
	return 0
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}

func transcriptsByRoot(o mineOptions) [][]string {
	roots := make([]string, 0, len(o.roots))
	for _, r := range o.roots {
		roots = append(roots, expandHome(r))
	}
	if len(roots) == 0 {
		roots, _ = filepath.Glob(expandHome("~/.claude*/projects"))
	}
	wanted := make([]string, 0, len(o.projects))
	for _, p := range o.projects {
		abs, err := filepath.Abs(expandHome(p))
		if err != nil {
			abs = p
		}
		wanted = append(wanted, notAlphanumber.ReplaceAllString(abs, "-"))
	}
	var all [][]string
	for _, root := range roots {
		found, _ := filepath.Glob(filepath.Join(root, "*", "*.jsonl"))
		type aged struct {
			path    string
			changed time.Time
		}
		files := make([]aged, 0, len(found))
		for _, f := range found {
			if !inProject(f, wanted) {
				continue
			}
			if info, err := os.Stat(f); err == nil {
				files = append(files, aged{f, info.ModTime()})
			}
		}
		sort.SliceStable(files, func(i, j int) bool { return files[i].changed.After(files[j].changed) })
		paths := make([]string, len(files))
		for i, f := range files {
			paths[i] = f.path
		}
		all = append(all, paths)
	}
	return all
}

func inProject(path string, wanted []string) bool {
	if len(wanted) == 0 {
		return true
	}
	folder := filepath.Base(filepath.Dir(path))
	for _, w := range wanted {
		if folder == w || strings.HasPrefix(folder, w+"-") {
			return true
		}
	}
	return false
}

func eachRow(path string, visit func(number int, row transcriptRow) bool) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	reader := bufio.NewReaderSize(file, 1<<20)
	for number := 0; ; number++ {
		line, err := reader.ReadBytes('\n')
		if len(line) > 0 {
			var row transcriptRow
			if json.Unmarshal(line, &row) == nil && row != nil {
				if !visit(number, row) {
					return
				}
			}
		}
		if err != nil {
			return
		}
	}
}

func textOf(content any) string {
	switch c := content.(type) {
	case nil:
		return ""
	case string:
		return c
	case []any:
		parts := make([]string, 0, len(c))
		for _, b := range c {
			if block, ok := b.(map[string]any); ok {
				text, _ := block["text"].(string)
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, " ")
	}
	return fmt.Sprint(content)
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

func clipRunes(text string, limit int) string {
	if r := []rune(text); len(r) > limit {
		return string(r[:limit])
	}
	return text
}

func oneLine(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len([]rune(text)) <= limit {
		return text
	}
	return clipRunes(text, limit) + "…"
}

func tidy(text string) string {
	text = pathLike.ReplaceAllString(text, "<path>")
	text = hashLike.ReplaceAllString(text, "<hash>")
	return digits.ReplaceAllString(text, "N")
}

func messageContent(row transcriptRow) any {
	message, _ := row["message"].(map[string]any)
	return message["content"]
}

func saidByPerson(row transcriptRow) string {
	if attachment, _ := row["attachment"].(map[string]any); attachment["type"] == "queued_command" {
		origin, _ := attachment["origin"].(map[string]any)
		kind, mode := origin["kind"], attachment["commandMode"]
		if (kind == nil || kind == "human") && (mode == nil || mode == "prompt") {
			return strings.TrimSpace(textOf(attachment["prompt"]))
		}
		return ""
	}
	if row["type"] != "user" || truthy(row["isMeta"]) || truthy(row["isSidechain"]) {
		return ""
	}
	said := strings.TrimSpace(textOf(messageContent(row)))
	if notAPerson.MatchString(said) {
		return ""
	}
	return said
}

func headless(path string) bool {
	sdk := false
	eachRow(path, func(_ int, row transcriptRow) bool {
		if entry, _ := row["entrypoint"].(string); entry != "" {
			sdk = strings.HasPrefix(entry, "sdk")
			return false
		}
		return true
	})
	return sdk
}

func did(block map[string]any) string {
	switch block["type"] {
	case "text":
		text, _ := block["text"].(string)
		return strings.TrimSpace(text)
	case "tool_use":
		given, _ := block["input"].(map[string]any)
		words := ""
		for _, key := range []string{"description", "skill", "file_path", "command"} {
			if truthy(given[key]) {
				words = fmt.Sprint(given[key])
				break
			}
		}
		return fmt.Sprintf("[%v] %s", block["name"], words)
	}
	return ""
}

func callOf(block map[string]any) string {
	given, _ := block["input"].(map[string]any)
	command, _ := given["command"].(string)
	if command == "" {
		raw, _ := json.Marshal(given)
		command = string(raw)
	}
	return fmt.Sprintf("%v\x00%s", block["name"], command)
}

func sameCall(block map[string]any) string {
	name, command, _ := strings.Cut(callOf(block), "\x00")
	return name + "\x00" + leadingCd.ReplaceAllString(command, "")
}

func mineTranscript(path string, out *mined) {
	session := clipRunes(filepath.Base(path), 8)
	names, calls, asked := map[string]string{}, map[string]string{}, map[string]string{}
	lastFailed, lastStopped, skill, before := "", "", "", ""
	var open *exchange
	eachRow(path, func(number int, row transcriptRow) bool {
		content, isList := messageContent(row).([]any)
		if row["type"] == "assistant" && isList && !truthy(row["isSidechain"]) {
			for _, b := range content {
				block, ok := b.(map[string]any)
				if !ok {
					continue
				}
				words := did(block)
				if words != "" {
					before = words
				}
				if open != nil && block["type"] == "text" && words != "" {
					open.after, open = words, nil
				}
				if block["type"] != "tool_use" {
					continue
				}
				id, _ := block["id"].(string)
				name, _ := block["name"].(string)
				names[id], calls[id], asked[id] = name, callOf(block), sameCall(block)
				if lastStopped != "" && asked[id] == lastStopped {
					out.resent = append(out.resent, fmt.Sprintf("%s:%d", session, number))
				}
				lastStopped = ""
				if name == "Skill" {
					given, _ := block["input"].(map[string]any)
					if skill, _ = given["skill"].(string); skill == "" {
						skill = "?"
					}
					out.skills.add(skill)
				} else if skill != "" {
					out.calls[skill]++
				}
			}
		}
		if row["type"] == "user" && isList {
			for _, b := range content {
				block, ok := b.(map[string]any)
				if !ok || block["type"] != "tool_result" {
					continue
				}
				if !truthy(block["is_error"]) {
					lastFailed = ""
					continue
				}
				id, _ := block["tool_use_id"].(string)
				name, known := names[id]
				if !known {
					name = "?"
				}
				answer := strings.TrimSpace(textOf(block["content"]))
				if stoppedByHand.MatchString(answer) {
					out.stopped = append(out.stopped, session)
					lastStopped = asked[id]
					continue
				}
				last := ""
				for _, l := range strings.Split(answer, "\n") {
					if strings.TrimSpace(l) != "" {
						last = l
					}
				}
				sig := name + ": " + clipRunes(tidy(last), 110)
				if _, seen := out.errors[sig]; !seen {
					out.errorOrder = append(out.errorOrder, sig)
					out.first[sig] = fmt.Sprintf("%s:%d", session, number)
				}
				out.errors[sig] = append(out.errors[sig], session)
				call := clipRunes(calls[id], sameStart)
				if call == lastFailed {
					out.retries.add(name)
				}
				lastFailed = call
			}
		}
		said := saidByPerson(row)
		if said == "" || len([]rune(said)) >= 400 || !steppedIn.MatchString(said) {
			return true
		}
		if n := len(out.exchanges); n > 0 && out.exchanges[n-1].said == said && out.exchanges[n-1].session == session {
			return true
		}
		at, _ := row["timestamp"].(string)
		named := skill
		if named == "" {
			named = "-"
		}
		open = &exchange{session: session, line: number, at: clipRunes(at, 16), skill: named, before: before, said: said}
		out.exchanges = append(out.exchanges, open)
		return true
	})
}

func showExchange(o mineOptions, stdout, stderr io.Writer) int {
	session, line, _ := strings.Cut(o.show, ":")
	found := ""
	if session != "" {
		for _, files := range transcriptsByRoot(o) {
			for _, f := range files {
				if found == "" && strings.HasPrefix(filepath.Base(f), session) {
					found = f
				}
			}
		}
	}
	if found == "" {
		fmt.Fprintf(stderr, "no session '%s' under these roots\n", session)
		return 1
	}
	at, err := strconv.Atoi(line)
	if err != nil || at < 0 {
		fmt.Fprintln(stderr, "--show wants <session>:<line>, as the list prints it")
		return 1
	}
	eachRow(found, func(number int, row transcriptRow) bool {
		if number-at > o.around || at-number > o.around {
			return number < at
		}
		if said := saidByPerson(row); said != "" {
			fmt.Fprintf(stdout, "%d PERSON: %s\n", number, oneLine(said, 1500))
			return true
		}
		content, _ := messageContent(row).([]any)
		for _, b := range content {
			block, ok := b.(map[string]any)
			if !ok {
				continue
			}
			if block["type"] == "tool_result" {
				fmt.Fprintf(stdout, "%d   result: %s\n", number, oneLine(textOf(block["content"]), 300))
				continue
			}
			if row["type"] != "assistant" || did(block) == "" {
				continue
			}
			fmt.Fprintf(stdout, "%d AGENT: %s\n", number, oneLine(did(block), 900))
			given, _ := block["input"].(map[string]any)
			if command, _ := given["command"].(string); block["type"] == "tool_use" && truthy(given["description"]) && command != "" {
				fmt.Fprintf(stdout, "%d   ran: %s\n", number, oneLine(command, 700))
			}
		}
		return true
	})
	return 0
}

func distinct(values []string) int {
	seen := map[string]bool{}
	for _, v := range values {
		seen[v] = true
	}
	return len(seen)
}

func reportSessions(o mineOptions, stdout io.Writer) {
	out := &mined{errors: map[string][]string{}, first: map[string]string{}, calls: map[string]int{}}
	read, leftOut := 0, 0
	var oldest, since time.Time
	if o.days > 0 {
		since = time.Now().Add(-time.Duration(o.days) * 24 * time.Hour)
	}
	for _, files := range transcriptsByRoot(o) {
		taken := 0
		for _, path := range files {
			info, err := os.Stat(path)
			if err != nil {
				continue
			}
			if taken == o.last || info.ModTime().Before(since) {
				break
			}
			if info.Size() <= smallestTranscript {
				continue
			}
			if headless(path) {
				leftOut++
				continue
			}
			mineTranscript(path, out)
			taken++
			if oldest.IsZero() || info.ModTime().Before(oldest) {
				oldest = info.ModTime()
			}
		}
		read += taken
	}
	back := ""
	if !oldest.IsZero() {
		back = ", back to " + oldest.Local().Format("2006-01-02")
	}
	fmt.Fprintf(stdout, "== read %d sessions a person typed in%s; left out %d headless runs\n", read, back, leftOut)
	fmt.Fprintln(stdout, "== errors, most common first (how many, in how many sessions)")
	sigs := append([]string(nil), out.errorOrder...)
	sort.SliceStable(sigs, func(i, j int) bool { return len(out.errors[sigs[i]]) > len(out.errors[sigs[j]]) })
	if len(sigs) > errorsShown {
		sigs = sigs[:errorsShown]
	}
	for _, sig := range sigs {
		fmt.Fprintf(stdout, "%4d in %d  %s  (%s)\n", len(out.errors[sig]), distinct(out.errors[sig]), sig, out.first[sig])
	}
	again := make([]string, 0, len(out.retries.order))
	for _, name := range out.retries.order {
		again = append(again, fmt.Sprintf("'%s': %d", name, out.retries.count[name]))
	}
	fmt.Fprintf(stdout, "== the same failing call sent again: {%s}\n", strings.Join(again, ", "))
	resent := ""
	if len(out.resent) > 0 {
		shown := out.resent
		if len(shown) > 8 {
			shown = shown[:8]
		}
		resent = " (" + strings.Join(shown, " ") + ")"
	}
	fmt.Fprintf(stdout, "== calls a person stopped: %d in %d sessions; the same call sent again right after: %d%s\n", len(out.stopped), distinct(out.stopped), len(out.resent), resent)
	fmt.Fprintln(stdout, "== skills: uses, tool calls after")
	skills := out.skills.mostCommon()
	if len(skills) > skillsShown {
		skills = skills[:skillsShown]
	}
	for _, name := range skills {
		fmt.Fprintf(stdout, "%4d %s (%d calls)\n", out.skills.count[name], name, out.calls[name])
	}
	fmt.Fprintln(stdout, "== where a person may have stepped in, newest first. A question is not a correction: read 'after'")
	sort.SliceStable(out.exchanges, func(i, j int) bool { return out.exchanges[i].at > out.exchanges[j].at })
	for i, x := range out.exchanges {
		if i == exchangesShown {
			break
		}
		after := x.after
		if after == "" {
			after = "(no answer in words)"
		}
		fmt.Fprintf(stdout, "-- %s:%d  %s  %s\n", x.session, x.line, x.at, x.skill)
		fmt.Fprintf(stdout, "   before: %s\n", oneLine(x.before, 220))
		fmt.Fprintf(stdout, "   person: %s\n", oneLine(x.said, 400))
		fmt.Fprintf(stdout, "   after:  %s\n", oneLine(after, 320))
	}
}
