package cmd

import (
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/watch"
)

func TestAutopilotOfAPullRequestListsEveryStepWithItsWords(t *testing.T) {
	dir := t.TempDir()
	link := "https://github.com/acme/api/pull/7"
	off := reviewPilotFor(dir, link)
	if off.On || len(off.Options) != len(watch.PilotSteps) {
		t.Fatalf("off, with every step offered, got %+v", off)
	}
	for _, o := range off.Options {
		if o.Label == "" {
			t.Fatalf("step %s has no words", o.Key)
		}
		if o.Key == watch.PilotMerge && o.On {
			t.Fatal("merge must not be offered as on before anyone asked for it")
		}
	}
	if err := watch.LoadAutopilots(dir).Set(watch.Autopilot{Link: link, Steps: []string{watch.PilotMerge}, Since: time.Now(), Last: "Set it to merge when the checks pass"}); err != nil {
		t.Fatal(err)
	}
	on := reviewPilotFor(dir, link)
	if !on.On || on.Last == "" {
		t.Fatalf("on, with the last thing done, got %+v", on)
	}
	if got := pilotLine(*on); got != "merge when ready · last: Set it to merge when the checks pass" {
		t.Fatalf("got %q", got)
	}
}
