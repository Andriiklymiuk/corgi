package watch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// The things an autopilot may do on one pull request of yours.
const (
	PilotChecks    = "checks"
	PilotConflicts = "conflicts"
	PilotComments  = "comments"
	PilotUpdate    = "update"
	PilotReady     = "ready"
	PilotMerge     = "merge"
)

// PilotSteps is every step, in the order a pull request goes through them.
var PilotSteps = []string{PilotChecks, PilotConflicts, PilotComments, PilotUpdate, PilotReady, PilotMerge}

var pilotWords = map[string]string{
	PilotChecks:    "Fix failing checks",
	PilotConflicts: "Resolve merge conflicts",
	PilotComments:  "Answer review comments",
	PilotUpdate:    "Keep the branch up to date",
	PilotReady:     "Mark ready for review",
	PilotMerge:     "Merge when ready",
}

// PilotWord is what a step is called in a list.
func PilotWord(step string) string { return pilotWords[step] }

// Autopilot is the switch on one pull request: which steps corgi takes
// without being asked, and the last thing it did.
type Autopilot struct {
	Link   string    `json:"link"`
	Steps  []string  `json:"steps"`
	Since  time.Time `json:"since"`
	Last   string    `json:"last,omitempty"`
	LastAt time.Time `json:"lastAt,omitzero"`
	// Sent marks the open work last handed to an agent, so the same work
	// on the same commit is not handed over twice.
	Sent string `json:"sent,omitempty"`
}

func (a Autopilot) Has(step string) bool { return slices.Contains(a.Steps, step) }

// CleanPilotSteps keeps the steps corgi knows, in order, once each. Nothing
// named means every step except the merge, which is always asked for.
func CleanPilotSteps(asked []string) ([]string, error) {
	if len(asked) == 0 {
		return []string{PilotChecks, PilotConflicts, PilotComments, PilotUpdate}, nil
	}
	want := map[string]bool{}
	for _, raw := range asked {
		for _, s := range strings.Split(raw, ",") {
			s = strings.ToLower(strings.TrimSpace(s))
			if s == "" {
				continue
			}
			if s == "all" {
				for _, every := range PilotSteps {
					want[every] = true
				}
				continue
			}
			if !slices.Contains(PilotSteps, s) {
				return nil, fmt.Errorf("no autopilot step %q; the steps are %s", s, strings.Join(PilotSteps, ", "))
			}
			want[s] = true
		}
	}
	steps := []string{}
	for _, s := range PilotSteps {
		if want[s] {
			steps = append(steps, s)
		}
	}
	return steps, nil
}

type Autopilots struct {
	path string
	mu   sync.Mutex
	rows map[string]Autopilot
}

func autopilotsPath(agentDir string) string {
	return filepath.Join(agentDir, "watch", "autopilot.json")
}

func LoadAutopilots(agentDir string) *Autopilots {
	a := &Autopilots{path: autopilotsPath(agentDir), rows: map[string]Autopilot{}}
	if data, err := os.ReadFile(a.path); err == nil {
		_ = json.Unmarshal(data, &a.rows)
	}
	return a
}

func (a *Autopilots) Get(link string) (Autopilot, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	row, ok := a.rows[PullLink(link)]
	return row, ok
}

func (a *Autopilots) List() []Autopilot {
	a.mu.Lock()
	defer a.mu.Unlock()
	rows := make([]Autopilot, 0, len(a.rows))
	for _, r := range a.rows {
		rows = append(rows, r)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Since.After(rows[j].Since) })
	return rows
}

func (a *Autopilots) Set(row Autopilot) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	row.Link = PullLink(row.Link)
	a.rows[row.Link] = row
	return a.saveLocked()
}

// Handed remembers which open work went to an agent; false when that very
// work went already.
func (a *Autopilots) Handed(link, mark string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	row, ok := a.rows[PullLink(link)]
	if !ok || row.Sent == mark {
		return false
	}
	row.Sent = mark
	a.rows[row.Link] = row
	return a.saveLocked() == nil
}

// Did notes the last thing the autopilot did on a pull request it is on.
func (a *Autopilots) Did(link, what string, at time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	row, ok := a.rows[PullLink(link)]
	if !ok {
		return nil
	}
	row.Last, row.LastAt = what, at
	a.rows[row.Link] = row
	return a.saveLocked()
}

func (a *Autopilots) Drop(link string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.rows[PullLink(link)]; !ok {
		return nil
	}
	delete(a.rows, PullLink(link))
	return a.saveLocked()
}

func (a *Autopilots) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(a.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(a.rows, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.path)
}

// PilotWork is the part of what is open that the autopilot was told to take.
func (a Autopilot) PilotWork(all OpenWork) OpenWork {
	var mine OpenWork
	if a.Has(PilotComments) {
		mine.Comments = all.Comments
	}
	if a.Has(PilotChecks) {
		mine.FailedChecks = all.FailedChecks
	}
	if a.Has(PilotConflicts) {
		mine.Conflicts = all.Conflicts
	}
	return mine
}
