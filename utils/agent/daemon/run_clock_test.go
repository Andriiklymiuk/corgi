package daemon

import (
	"strings"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/watch"
)

func TestRunClockNamesTheLimitAndTheCutOffTime(t *testing.T) {
	start := time.Date(2026, 12, 9, 14, 5, 0, 0, time.Local)
	for limit, want := range map[time.Duration]string{
		45 * time.Minute: "cut off 45 minutes after it started, at 14:50 on 9 December",
		time.Hour:        "cut off 1 hour after it started, at 15:05 on 9 December",
		6 * time.Hour:    "cut off 6 hours after it started, at 20:05 on 9 December",
	} {
		if got := runClock(limit, start); !strings.Contains(got, want) {
			t.Errorf("runClock(%s) = %q, want it to contain %q", limit, got, want)
		}
	}
}

func TestUnattendedRunIsToldItsTimeLimit(t *testing.T) {
	comment := watch.Event{Kind: watch.KindPRComment, Ref: "acme/api#7", URL: "https://github.com/acme/api/pull/7"}
	if prompt := fixArgsWith(WatchSpec{Workspace: "acme"}, comment, "")[1]; !strings.Contains(prompt, "cut off 45 minutes after it started") {
		t.Errorf("the run prompt does not name its time limit:\n%s", prompt)
	}
	story := watch.Event{Kind: watch.KindIssueNew, Ref: "ABC-1", Riders: []watch.Event{{Ref: "ABC-2"}}}
	if prompt := fixArgsWith(WatchSpec{Workspace: "acme"}, story, "")[1]; !strings.Contains(prompt, "cut off 6 hours after it started") {
		t.Errorf("a two-ticket story run does not name its six hours:\n%s", prompt)
	}
}
