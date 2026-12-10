package watch

import (
	"testing"
	"time"
)

const pilotTestPull = "https://github.com/acme/api/pull/7"

func TestAutopilotStepsAreKnownOrderedAndNeverMergeUnasked(t *testing.T) {
	steps, err := CleanPilotSteps(nil)
	if err != nil || len(steps) != 4 || (Autopilot{Steps: steps}).Has(PilotMerge) {
		t.Fatalf("no steps named must mean everything but the merge, got %v %v", steps, err)
	}
	steps, err = CleanPilotSteps([]string{"merge, checks", "checks"})
	if err != nil || len(steps) != 2 || steps[0] != PilotChecks || steps[1] != PilotMerge {
		t.Fatalf("want checks then merge once each, got %v %v", steps, err)
	}
	if all, _ := CleanPilotSteps([]string{"all"}); len(all) != len(PilotSteps) {
		t.Fatalf("all must name every step, got %v", all)
	}
	if _, err := CleanPilotSteps([]string{"deploy"}); err == nil {
		t.Fatal("a step corgi does not know must be refused")
	}
}

func TestAutopilotIsKeptPerPullRequest(t *testing.T) {
	dir := t.TempDir()
	since := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	if err := LoadAutopilots(dir).Set(Autopilot{Link: pilotTestPull + "/files", Steps: []string{PilotChecks}, Since: since}); err != nil {
		t.Fatal(err)
	}
	kept := LoadAutopilots(dir)
	row, ok := kept.Get(pilotTestPull)
	if !ok || !row.Has(PilotChecks) || row.Link != pilotTestPull {
		t.Fatalf("the switch must be found by the pull request's own link, got %+v %v", row, ok)
	}
	if err := kept.Did(pilotTestPull, "sent 1 failed check to api", since.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if row, _ := LoadAutopilots(dir).Get(pilotTestPull); row.Last != "sent 1 failed check to api" {
		t.Fatalf("the last thing done must be kept, got %+v", row)
	}
	if err := kept.Drop(pilotTestPull); err != nil {
		t.Fatal(err)
	}
	if _, ok := LoadAutopilots(dir).Get(pilotTestPull); ok {
		t.Fatal("a dropped switch must be gone")
	}
}

func TestAutopilotTakesOnlyTheWorkItWasGiven(t *testing.T) {
	all := OpenWork{Comments: []OpenComment{{Author: "sam"}}, FailedChecks: 2, Conflicts: true}
	got := Autopilot{Steps: []string{PilotChecks}}.PilotWork(all)
	if got.FailedChecks != 2 || len(got.Comments) != 0 || got.Conflicts {
		t.Fatalf("only the failed checks were given, got %+v", got)
	}
	if !(Autopilot{Steps: []string{PilotMerge}}).PilotWork(all).Empty() {
		t.Fatal("a merge-only autopilot takes no fixing work")
	}
}

func TestAutopilotHandsTheSameWorkOverOnce(t *testing.T) {
	dir := t.TempDir()
	pilots := LoadAutopilots(dir)
	if pilots.Handed(pilotTestPull, "abc 1 0 false") {
		t.Fatal("nothing is handed over for a pull request with no autopilot")
	}
	_ = pilots.Set(Autopilot{Link: pilotTestPull, Steps: []string{PilotComments}})
	if !pilots.Handed(pilotTestPull, "abc 1 0 false") || pilots.Handed(pilotTestPull, "abc 1 0 false") {
		t.Fatal("the same open work on the same commit goes to an agent once")
	}
	if !LoadAutopilots(dir).Handed(pilotTestPull, "def 1 0 false") {
		t.Fatal("a new commit makes the work new")
	}
}
