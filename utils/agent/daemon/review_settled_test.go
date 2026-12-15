package daemon

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/config"
	"andriiklymiuk/corgi/utils/agent/watch"
)

type pullsByRef struct {
	fakeTeller
	status map[string]watch.PullStatus
}

func (p *pullsByRef) PullStatus(_ context.Context, ref string) (watch.PullStatus, bool) {
	st, ok := p.status[ref]
	return st, ok
}

func runChannelReview(t *testing.T, e watch.Event, source *pullsByRef) (*chatSaid, *[]string) {
	t.Helper()
	d := testDaemon(t)
	d.Notify = func(string, string) {}
	said := &chatSaid{}
	d.Chat = said.fn()
	ran := fakeClaude(t)
	d.Watches = []WatchSpec{{
		Workspace: "acme", Dir: t.TempDir(), ConfigDir: t.TempDir(), Action: "fix", SkipPermissions: true,
		Rules: watch.Rules{Enabled: true, Reviews: true}, Sources: []watch.Source{source},
		Chat: &config.SlackWatch{Trust: []string{"@teammate"}, Review: &config.SlackReview{}},
	}}
	d.startWatches(context.Background())
	d.handleWatchEvent(context.Background(), e)
	d.runs.Wait()
	return said, ran
}

func wordsSaid(said *chatSaid) []string {
	said.mu.Lock()
	defer said.mu.Unlock()
	return append([]string{}, said.posts...)
}

func TestAPostWhosePullsAreMergedOrApprovedIsNotReviewed(t *testing.T) {
	for name, st := range map[string]watch.PullStatus{
		"merged":           {State: "merged"},
		"closed":           {State: "closed"},
		"approved":         {State: "open", Review: "approved"},
		"approved by me":   {State: "open", Review: "changes", MyApproval: true},
		"reviewed already": {State: "open", MyReviewAt: time.Now().Add(time.Hour)},
	} {
		source := &pullsByRef{fakeTeller: fakeTeller{outcome: watch.ReviewOutcome{Comments: 2}}, status: map[string]watch.PullStatus{"acme/web#456": st}}
		said, ran := runChannelReview(t, reviewPost(), source)
		if len(*ran) != 0 || len(wordsSaid(said)) != 0 {
			t.Fatalf("%s: ran %d times and said %v", name, len(*ran), wordsSaid(said))
		}
	}
}

func TestAPostWithOneOpenPullIsStillReviewed(t *testing.T) {
	e := reviewPost()
	e.Links = append(e.Links, "https://github.com/acme/web/pull/457")
	source := &pullsByRef{fakeTeller: fakeTeller{outcome: watch.ReviewOutcome{Comments: 1}}, status: map[string]watch.PullStatus{
		"acme/web#456": {State: "merged"}, "acme/web#457": {State: "open"},
	}}
	said, ran := runChannelReview(t, e, source)
	if got := wordsSaid(said); len(*ran) != 1 || len(got) != 1 || !slices.Contains([]string{"Some comments", "Commented", "A few comments"}, got[0]) {
		t.Fatalf("ran %d times and said %v", len(*ran), wordsSaid(said))
	}
}

func TestASecondLookDoesNotSayCommentsAgain(t *testing.T) {
	e := reviewPost()
	e.SecondLook = true
	open := map[string]watch.PullStatus{"acme/web#456": {State: "open"}}
	said, ran := runChannelReview(t, e, &pullsByRef{fakeTeller: fakeTeller{outcome: watch.ReviewOutcome{Comments: 2}}, status: open})
	if len(*ran) != 1 || len(wordsSaid(said)) != 0 {
		t.Fatalf("ran %d times and said %v", len(*ran), wordsSaid(said))
	}
	if !strings.Contains((*ran)[0], "Never post a point that was already raised") {
		t.Fatalf("the second look was not told to skip old points: %q", (*ran)[0])
	}
	said, _ = runChannelReview(t, e, &pullsByRef{fakeTeller: fakeTeller{outcome: watch.ReviewOutcome{Approved: true}}, status: open})
	if strings.Join(wordsSaid(said), "|") != "Approved" {
		t.Fatalf("an approving second look said %v", wordsSaid(said))
	}
}
