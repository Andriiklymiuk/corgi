package watch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"andriiklymiuk/corgi/utils/atomicfile"
)

type LeftKind string

const (
	LeftCI    LeftKind = "ci"
	LeftMerge LeftKind = "merge"
	LeftOther LeftKind = "other"
)

type LeftItem struct {
	Text   string    `json:"text"`
	Kind   LeftKind  `json:"kind"`
	DoneAt time.Time `json:"doneAt,omitzero"`
	DoneBy string    `json:"doneBy,omitempty"`
}

const (
	leftHeading      = "Left for you"
	leftMax          = 6
	leftClip         = 200
	leftKeepOpen     = 14 * 24 * time.Hour
	leftFollowUpKeep = 7 * 24 * time.Hour
)

var (
	leftHeadings = regexp.MustCompile(`(?im)^\s*(?:#{1,4}\s*|\*\*)(?:(?:left for you|what you do next|you do next|what you need to do|what is left for you|what you need to do next|next steps?)\b|next(?:\*\*|:|[ \t]*$))[^\n]*$`)
	anyHeading   = regexp.MustCompile(`^\s*(?:#{1,4}\s|\*\*[^*]+\*\*\s*$)`)
	bulletLine   = regexp.MustCompile(`^\s*(?:[-*•]|\d+[.)])\s+(.*\S)`)
	nothingLeft  = regexp.MustCompile(`(?i)^(?:nothing|none|no action|you do nothing|i |i'm |i've |i'll |ci (?:is|was) not watched|corgi (?:will|watches)|merge (?:it |this |them )?when(?:ever)? you)`)
	ciWords      = regexp.MustCompile(`\bCI\b|(?i:\bpipelines?\b|\bchecks? (?:go|goes|went|turn|pass|are green|is green))`)
	mergeWords   = regexp.MustCompile(`(?i)\bmerge\b`)
	// Work that only starts once the pull request is in: merging does not settle it.
	followUpWords = regexp.MustCompile(`(?i)\bfollow[- ]?up\b|\b(?:file|open|create|raise)\b.*\b(?:ticket|issue)\b|\bafter (?:it |this |that )?(?:merges?|ships?|deploys?|releases?)\b`)
)

func LeftFor(output string) []LeftItem {
	locs := leftHeadings.FindAllStringIndex(output, -1)
	if len(locs) == 0 {
		return nil
	}
	rest := output[locs[len(locs)-1][1]:]
	var out []LeftItem
	inList := false
	for _, line := range strings.Split(rest, "\n") {
		item, step := leftLine(line, inList)
		if step == leftStop {
			if item != "" {
				out = append(out, newLeft(item))
			}
			break
		}
		if step == leftBullet {
			inList = true
		}
		if item == "" {
			continue
		}
		out = append(out, newLeft(item))
		if len(out) == leftMax {
			break
		}
	}
	return out
}

type leftStep int

const (
	leftSkip leftStep = iota
	leftBullet
	leftStop
)

func leftItemText(text string) string {
	if nothingLeft.MatchString(strings.ReplaceAll(text, "**", "")) {
		return ""
	}
	return text
}

func leftLine(line string, inList bool) (string, leftStep) {
	if strings.TrimSpace(line) == "" {
		if inList {
			return "", leftStop
		}
		return "", leftSkip
	}
	if anyHeading.MatchString(line) || strings.HasPrefix(strings.TrimSpace(line), "===") {
		return "", leftStop
	}
	m := bulletLine.FindStringSubmatch(line)
	if m != nil {
		return leftItemText(strings.TrimSpace(m[1])), leftBullet
	}
	if inList && strings.HasPrefix(line, "  ") {
		return "", leftSkip
	}
	if inList {
		return "", leftStop
	}
	return leftItemText(strings.TrimSpace(line)), leftStop
}

func newLeft(text string) LeftItem {
	text = strings.TrimSpace(strings.ReplaceAll(text, "**", ""))
	if r := []rune(text); len(r) > leftClip {
		text = string(r[:leftClip-1]) + "…"
	}
	return LeftItem{Text: text, Kind: leftKindOf(text)}
}

func leftKindOf(text string) LeftKind {
	switch {
	case mergeWords.MatchString(text):
		return LeftMerge
	case ciWords.MatchString(text):
		return LeftCI
	}
	return LeftOther
}

func (l *FixLog) SetLeft(key string, items []LeftItem) {
	if key == "" || len(items) == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.Started) - 1; i >= 0; i-- {
		if l.Started[i].Key == key {
			l.Started[i].Left = items
			_ = l.save()
			return
		}
	}
}

func (l *FixLog) TickLeft(workspace, link string, kinds []LeftKind, why string, at time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	ticked := 0
	for i := range l.Started {
		r := &l.Started[i]
		if r.Workspace != workspace || len(r.Left) == 0 || !r.worked(link) {
			continue
		}
		for j := range r.Left {
			if !r.Left[j].DoneAt.IsZero() || !hasKind(kinds, r.Left[j].Kind) {
				continue
			}
			r.Left[j].DoneAt, r.Left[j].DoneBy = at, why
			ticked++
		}
	}
	if ticked > 0 {
		_ = l.save()
	}
	return ticked
}

// HasOpenLeft says a person still has something to do from this run.
func (r FixRecord) HasOpenLeft() bool {
	for _, item := range r.Left {
		if item.DoneAt.IsZero() {
			return true
		}
	}
	return false
}

// SweepLeft closes what a run left for a person once its pull requests are
// all merged or closed: a "decide whether to split it" means nothing after
// that. A follow-up stays for a week after a merge, as that is when it starts.
func (l *FixLog) SweepLeft(pulls map[string]PullStatus, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	ticked := 0
	for i := range l.Started {
		r := &l.Started[i]
		if !r.HasOpenLeft() {
			continue
		}
		if merged, at, settled := pullsSettled(*r, pulls); settled {
			ticked += tickSettledLeft(r, merged, at, now)
		}
	}
	if ticked > 0 {
		_ = l.save()
	}
	return ticked
}

func tickSettledLeft(r *FixRecord, merged bool, at, now time.Time) int {
	why := "closed"
	if merged {
		why = "merged"
	}
	ticked := 0
	for j := range r.Left {
		item := &r.Left[j]
		if !item.DoneAt.IsZero() {
			continue
		}
		if merged && followUpWords.MatchString(item.Text) && now.Sub(r.FinishedAt) < leftFollowUpKeep {
			continue
		}
		item.DoneAt, item.DoneBy = at, why
		ticked++
	}
	return ticked
}

// pullsSettled says every pull request a run touched is merged or closed, and
// whether any merged. One it knows nothing about keeps the run open.
func pullsSettled(r FixRecord, pulls map[string]PullStatus) (merged bool, at time.Time, settled bool) {
	seen := map[string]bool{}
	for _, link := range append([]string{r.URL}, r.PRs...) {
		ref := PullRef(link)
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		p, ok := pulls[ref]
		if !ok || (p.State != "merged" && p.State != "closed") {
			return false, time.Time{}, false
		}
		merged = merged || p.State == "merged"
		if p.At.After(at) {
			at = p.At
		}
	}
	return merged, at, len(seen) > 0
}

func hasKind(kinds []LeftKind, k LeftKind) bool {
	for _, want := range kinds {
		if want == k {
			return true
		}
	}
	return false
}

type LeftRow struct {
	ID        string    `json:"id"`
	Workspace string    `json:"workspace"`
	Ref       string    `json:"ref,omitempty"`
	Title     string    `json:"title,omitempty"`
	URL       string    `json:"url,omitempty"`
	Text      string    `json:"text"`
	Kind      LeftKind  `json:"kind"`
	At        time.Time `json:"at"`
	DoneAt    time.Time `json:"doneAt,omitzero"`
	DoneBy    string    `json:"doneBy,omitempty"`
}

func leftID(key string, i int) string { return key + "#" + strconv.Itoa(i) }

func LeftRows(records []FixRecord, ticked map[string]LeftTick, since, now time.Time) []LeftRow {
	var out []LeftRow
	for _, r := range records {
		if len(r.Left) == 0 || now.Sub(r.FinishedAt) > leftKeepOpen {
			continue
		}
		out = append(out, leftRowsOf(r, ticked, since)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

func leftRowsOf(r FixRecord, ticked map[string]LeftTick, since time.Time) []LeftRow {
	url := r.URL
	if len(r.PRs) > 0 {
		url = r.PRs[0]
	}
	var out []LeftRow
	for i, item := range r.Left {
		row := LeftRow{ID: leftID(r.Key, i), Workspace: r.Workspace, Ref: r.Ref, Title: r.Title, URL: url,
			Text: item.Text, Kind: item.Kind, At: r.FinishedAt, DoneAt: item.DoneAt, DoneBy: item.DoneBy}
		if t, ok := ticked[row.ID]; ok && row.DoneAt.IsZero() {
			row.DoneAt, row.DoneBy = t.At, t.By
		}
		if row.DoneAt.IsZero() || !row.DoneAt.Before(since) {
			out = append(out, row)
		}
	}
	return out
}

func OpenLeft(rows []LeftRow) []LeftRow {
	var open []LeftRow
	for _, r := range rows {
		if r.DoneAt.IsZero() {
			open = append(open, r)
		}
	}
	return open
}

type LeftTick struct {
	At time.Time `json:"at"`
	By string    `json:"by"`
}

type LeftTicks struct {
	mu    sync.Mutex
	path  string
	Ticks map[string]LeftTick `json:"ticks"`
}

func LoadLeftTicks(agentDir string) *LeftTicks {
	t := &LeftTicks{path: filepath.Join(agentDir, "watch", "left-ticked.json"), Ticks: map[string]LeftTick{}}
	if data, err := os.ReadFile(t.path); err == nil {
		_ = json.Unmarshal(data, t)
	}
	if t.Ticks == nil {
		t.Ticks = map[string]LeftTick{}
	}
	return t
}

func (t *LeftTicks) Tick(id, by string, at time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Ticks[id] = LeftTick{At: at, By: by}
	for k, v := range t.Ticks {
		if at.Sub(v.At) > 2*leftKeepOpen {
			delete(t.Ticks, k)
		}
	}
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(t.path), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(t.path, data, 0o600)
}

func (t *LeftTicks) All() map[string]LeftTick {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make(map[string]LeftTick, len(t.Ticks))
	for k, v := range t.Ticks {
		out[k] = v
	}
	return out
}

func LeftInstruction() string {
	return "If something is left for a person, end with a `## " + leftHeading + "` heading and one `- ` line per item, " +
		"each one thing a person must do; leave the heading out when nothing is. Trouble with the run itself goes there too, " +
		"even when you worked around it: a missing file, a login that did not work, a tool that failed without an error. Do not list what corgi does on its own " +
		"(watching CI, starting a run when it goes red).\n"
}

var runHeader = regexp.MustCompile(`(?m)^=== \d{4}-\d{2}-\d{2}T\S+ `)

func LastRunOf(log string) string {
	locs := runHeader.FindAllStringIndex(log, -1)
	if len(locs) == 0 {
		return log
	}
	return log[locs[len(locs)-1][0]:]
}

func (l *FixLog) Backfill(logOf func(key string) string, pulls map[string]PullStatus, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	filled := 0
	for i := range l.Started {
		r := &l.Started[i]
		if !r.Done() || r.Error != "" {
			continue
		}
		if backfillSaid(r, logOf) {
			filled++
		}
		if backfillLeft(r, logOf, pulls, now) {
			filled++
		}
	}
	if filled > 0 {
		_ = l.save()
	}
	return filled
}

func backfillSaid(r *FixRecord, logOf func(key string) string) bool {
	if r.Said != "" || strings.HasPrefix(r.Ref, "routine/") {
		return false
	}
	said := OutcomeOf(Kind(r.Kind), LastRunOf(logOf(r.Key)))
	r.Said = firstOr(r.Said, said)
	return said != ""
}

func backfillLeft(r *FixRecord, logOf func(key string) string, pulls map[string]PullStatus, now time.Time) bool {
	if len(r.Left) > 0 || len(r.Gaps) > 0 || r.reportOnly() || now.Sub(r.FinishedAt) > leftKeepOpen {
		return false
	}
	run := LastRunOf(logOf(r.Key))
	if run == "" {
		return false
	}
	r.Left, r.Gaps = LeftFor(run), GapsIn(run)
	for _, link := range append([]string{r.URL}, r.PRs...) {
		if p, ok := pulls[PullRef(link)]; ok {
			tickLeftByPull(r.Left, p)
		}
	}
	return len(r.Left) > 0 || len(r.Gaps) > 0
}

func tickLeftByPull(left []LeftItem, p PullStatus) {
	for j := range left {
		item := &left[j]
		switch {
		case p.State == "merged" && (item.Kind == LeftCI || item.Kind == LeftMerge):
			item.DoneAt, item.DoneBy = p.At, "merged"
		case p.Checks == "passing" && item.Kind == LeftCI:
			item.DoneAt, item.DoneBy = p.At, "checks ✓"
		}
	}
}
