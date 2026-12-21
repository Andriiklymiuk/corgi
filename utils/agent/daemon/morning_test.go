package daemon

import (
	"context"
	"strings"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/command"
	"andriiklymiuk/corgi/utils/agent/watch"
)

func TestAPermissionAskedAtNightRingsHereAndNeverWaitsForMorning(t *testing.T) {
	for _, session := range []string{"s1", "", "unknown"} {
		d, _, away := attentionDaemon(t)
		d.loadWatchFiles()
		here := make(chan string, 4)
		d.NotifyHere = func(_, body string) { here <- body }
		d.Watches = []WatchSpec{{Workspace: "acme", Dir: t.TempDir(), Quiet: "00:00-23:59", NightShift: true}}
		d.reportAttention(command.Command{WorkspaceID: "acme", Detail: "Claude needs your permission", SessionID: session})
		if got := drainNotes(here, 100*time.Millisecond); len(got) != 1 {
			t.Errorf("session %q: the computer still says it once: %v", session, got)
		}
		if got := drainNotes(away, 3*permissionSettle); len(got) != 0 {
			t.Errorf("session %q: the phone sleeps: %v", session, got)
		}
		if held := d.watchState.TakeHeld("acme"); len(held) != 0 {
			t.Errorf("session %q: a prompt is stale by morning: %+v", session, held)
		}
	}
}

func TestTheMorningSaysTheSameLineOnce(t *testing.T) {
	d := dynDaemon(t)
	d.loadWatchFiles()
	notes := make(chan string, 4)
	d.Notify = func(_, body string) { notes <- body }
	for _, line := range []string{"Sam reviewed acme/api#1", "Sam reviewed acme/api#1", "fixed ABC-2"} {
		d.watchState.Hold("acme", line, time.Now())
	}
	d.releaseHeld(WatchSpec{Workspace: "acme", Dir: t.TempDir()}, time.Now())
	got := drainNotes(notes, 300*time.Millisecond)
	if len(got) != 1 || !strings.HasPrefix(got[0], "2 while you were away") || strings.Count(got[0], "acme/api#1") != 1 {
		t.Fatalf("one line each: %v", got)
	}
}

func TestAnsweredFeedbackIsAMessageOnlyWhenItLeavesSomething(t *testing.T) {
	review := watch.Event{Key: "k1", Kind: watch.KindPRReview, Ref: "acme/api#7", URL: "https://github.com/acme/api/pull/7", Title: "Settings menu"}
	for name, c := range map[string]struct {
		kind watch.Kind
		out  string
		want string
	}{
		"clean":                      {watch.KindPRReview, "Outcome: pushed\n\nAll three comments are fixed.\nhttps://github.com/acme/api/pull/7", ""},
		"decisions":                  {watch.KindPRReview, "Outcome: pushed\n\n## Left for you\n- Decide who may edit the firm.\n- Add tests for AC18.\n", "answered the review on acme/api#7 - Settings menu\n2 left for you: Decide who may edit the firm."},
		"merge order":                {watch.KindPRReview, "Outcome: pushed\n\n## Left for you\n- Merge acme/api#6 before acme/api#7.\n- Wait for CI to go green.\n", ""},
		"decision after merge order": {watch.KindPRReview, "Outcome: pushed\n\n## Left for you\n- Merge acme/api#6 before acme/api#7.\n- Get a product answer on the filters.\n", "answered the review on acme/api#7 - Settings menu\n1 left for you: Get a product answer on the filters."},
		"blocked":                    {watch.KindPRReview, "Outcome: blocked\n\nNo access to the repository.", "fixed acme/api#7 - Settings menu - No access to the repository."},
		"new pull":                   {watch.KindPRReview, "Opened https://github.com/acme/web/pull/9", "fixed acme/api#7 - Settings menu\nhttps://github.com/acme/web/pull/9"},
		"issue":                      {watch.KindIssueNew, "It already works.", "fixed acme/api#7 - Settings menu - It already works."},
	} {
		d := testDaemon(t)
		d.loadWatchFiles()
		notes := make(chan string, 4)
		d.Notify = func(_, body string) { notes <- body }
		e := review
		e.Kind = c.kind
		d.watchState.Fixes.StartFor(e, time.Now())
		d.fixDone(context.Background(), fixRun{spec: WatchSpec{Workspace: "acme", Dir: t.TempDir()}, e: e, out: c.out, started: time.Now()})
		got := strings.Join(drainNotes(notes, 200*time.Millisecond), "|")
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
