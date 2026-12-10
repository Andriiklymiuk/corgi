package cmd

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"andriiklymiuk/corgi/utils/agent/command"
	"andriiklymiuk/corgi/utils/agent/daemon"
	"andriiklymiuk/corgi/utils/agent/watch"
)

type pilotOption struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	On    bool   `json:"on"`
}

// reviewPilot is the autopilot of one pull request as the apps draw it:
// every step with its words, which are on, and the last thing it did.
type reviewPilot struct {
	On      bool          `json:"on"`
	Options []pilotOption `json:"options"`
	Last    string        `json:"last,omitempty"`
	LastAt  time.Time     `json:"lastAt,omitzero"`
}

func reviewPilotFor(dir, link string) *reviewPilot {
	row, on := watch.LoadAutopilots(dir).Get(link)
	if !on {
		row.Steps, _ = watch.CleanPilotSteps(nil)
	}
	out := &reviewPilot{On: on, Last: row.Last, LastAt: row.LastAt}
	for _, step := range watch.PilotSteps {
		out.Options = append(out.Options, pilotOption{Key: step, Label: watch.PilotWord(step), On: row.Has(step)})
	}
	return out
}

// reviewAutopilot turns the autopilot of a pull request on with the steps
// asked for, or off, and on the way in does what is due right now.
func reviewAutopilot(ctx context.Context, dir string, row watch.ReviewRow, req reviewRequest, from string) (map[string]any, int, string) {
	if !row.Mine {
		return nil, http.StatusBadRequest, "autopilot is for a pull request of yours"
	}
	pilots := watch.LoadAutopilots(dir)
	if req.Off {
		if err := pilots.Drop(row.Link); err != nil {
			return nil, http.StatusInternalServerError, err.Error()
		}
		return map[string]any{"done": "autopilot is off", "autopilot": reviewPilotFor(dir, row.Link), "url": row.Link}, http.StatusOK, ""
	}
	steps, err := watch.CleanPilotSteps(req.Steps)
	if err != nil {
		return nil, http.StatusBadRequest, err.Error()
	}
	if len(steps) == 0 {
		return nil, http.StatusBadRequest, "name at least one step, or turn it off"
	}
	pilot := watch.Autopilot{Link: row.Link, Steps: steps, Since: time.Now()}
	if was, ok := pilots.Get(row.Link); ok {
		pilot.Since, pilot.Last, pilot.LastAt = was.Since, was.Last, was.LastAt
	}
	if err := pilots.Set(pilot); err != nil {
		return nil, http.StatusInternalServerError, err.Error()
	}
	did := pilotStepNow(ctx, dir, row, pilot, from)
	if did != "" {
		_ = pilots.Did(row.Link, did, time.Now())
	}
	forgetReview(row.Link)
	said := "autopilot is on: " + strings.ToLower(strings.Join(pilotLabels(steps), ", "))
	if did != "" {
		said += ". " + did
	}
	return map[string]any{"done": said, "did": did, "autopilot": reviewPilotFor(dir, row.Link), "url": row.Link}, http.StatusOK, ""
}

// pilotStepFor is the daemon's way in: the pull request changed, so take
// the step that is due and note it.
func pilotStepFor(ctx context.Context, dir, link string) {
	pilot, on := watch.LoadAutopilots(dir).Get(link)
	if !on {
		return
	}
	row, known := reviewRowFor(ctx, dir, link)
	if !known || !row.Mine {
		return
	}
	if did := pilotStepNow(ctx, dir, row, pilot, "autopilot"); did != "" {
		_ = watch.LoadAutopilots(dir).Did(link, did, time.Now())
		forgetReview(link)
	}
}

func pilotLabels(steps []string) []string {
	labels := make([]string, 0, len(steps))
	for _, s := range steps {
		labels = append(labels, watch.PilotWord(s))
	}
	return labels
}

// pilotStepNow takes the one step that is due on a pull request as it
// stands, and says what it did. "" when nothing was due, or it could not
// be read: the daemon takes it from there as the pull request changes.
func pilotStepNow(ctx context.Context, dir string, row watch.ReviewRow, pilot watch.Autopilot, from string) string {
	change, err := reviewChangeFor(ctx, dir, row.Link, true)
	if err != nil || change.State == "merged" || change.State == "closed" {
		return ""
	}
	forge := forgeFor(dir, row.Workspace)
	if work := pilot.PilotWork(change.openWork()); !work.Empty() && (change.Open != nil || len(work.Comments) == 0) {
		mark := fmt.Sprintf("%s %d %d %t", change.Head, len(work.Comments), work.FailedChecks, work.Conflicts)
		if !watch.LoadAutopilots(dir).Handed(row.Link, mark) {
			return ""
		}
		return pilotHandsOver(dir, row, change.Branch, work, from)
	}
	switch {
	case pilot.Has(watch.PilotUpdate) && change.Behind && !change.Conflicts:
		if err := forge.UpdateBranch(ctx, row.Link); err != nil {
			return "could not update the branch: " + firstLineOf(err.Error())
		}
		return "Updated the branch from " + firstNonEmpty(change.Base, "the base branch")
	case pilot.Has(watch.PilotReady) && change.State == "draft" && change.Checks == "passing":
		if err := watch.ReadyPR(ctx, watch.LoadSecretsFor(dir, row.Workspace), row.Link); err != nil {
			return "could not mark it ready: " + firstLineOf(err.Error())
		}
		return "Marked it ready for review"
	case pilot.Has(watch.PilotMerge) && change.State == "open":
		return pilotMerges(ctx, dir, forge, row, change, from)
	}
	return ""
}

func pilotHandsOver(dir string, row watch.ReviewRow, branch string, work watch.OpenWork, from string) string {
	if justSentFixAll(row.Link) {
		return ""
	}
	info, err := daemon.ReadInfo(dir)
	if err != nil || info == nil {
		return "the corgi daemon is not running, so no agent got the work"
	}
	cmd, done, no := fixAllCommand(dir, row, branch, watch.FixAllMessage(row.Link, work))
	if no != nil {
		return no.msg
	}
	cmd.Source = from
	if _, err := command.Write(dir, cmd); err != nil {
		return firstLineOf(err.Error())
	}
	noteFixAllSent(row.Link)
	daemon.Nudge(info)
	return strings.ToUpper(done[:1]) + done[1:]
}

func pilotMerges(ctx context.Context, dir string, forge watch.Forge, row watch.ReviewRow, change reviewChange, from string) string {
	plan := change.Merge
	if plan == nil || plan.Queued {
		return ""
	}
	if !change.Ready && !plan.Waits {
		return ""
	}
	done, err := forge.Merge(ctx, row.Link, watch.MergeAsk{WhenGreen: !change.Ready, Head: change.Head})
	if err != nil {
		return "could not merge: " + firstLineOf(err.Error())
	}
	if done.State == watch.MergeDoneMerged {
		markInboxDone(dir, row.Link, from)
		_ = watch.LoadAutopilots(dir).Drop(row.Link)
		return "Merged it"
	}
	return "Set it to merge when the checks pass"
}
