package daemon

import (
	"context"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/config"
	"andriiklymiuk/corgi/utils/agent/watch"
)

func TestAMutedKindSendsNoMessageAndTheOthersStillDo(t *testing.T) {
	d := testDaemon(t)
	notes := make(chan string, 8)
	d.Notify = func(_, body string) { notes <- body }
	d.Watches = []WatchSpec{{Workspace: "acme", Dir: t.TempDir(), Repos: []string{"acme/api"}, Action: "notify",
		Rules: watch.Rules{Enabled: true, PRs: true, Reviews: true, CI: true}, MuteKinds: []string{"review.requested"}}}
	d.startWatches(context.Background())
	d.handleWatchEvent(context.Background(), watch.Event{Key: "github:1", Source: "github", Kind: watch.KindReviewRequested, Ref: "acme/api#1", Title: "Login", Author: "sam", Mine: true})
	d.handleWatchEvent(context.Background(), watch.Event{Key: "github:2", Source: "github", Kind: watch.KindCIFailed, Ref: "acme/api#2", Title: "Export", Mine: true})
	got := drainNotes(notes, 300*time.Millisecond)
	if len(got) != 1 || got[0] != "red build in acme/api#2 - Export" {
		t.Fatalf("only the red build is a message: %v", got)
	}
}

func TestAPostWithNothingLeftToReviewSendsNoMessage(t *testing.T) {
	d := testDaemon(t)
	notes := make(chan string, 8)
	d.Notify = func(_, body string) { notes <- body }
	source := &pullsByRef{status: map[string]watch.PullStatus{"acme/web#456": {State: "open", Review: "approved"}}}
	d.Watches = []WatchSpec{{Workspace: "acme", Dir: t.TempDir(), ConfigDir: t.TempDir(), Action: "fix",
		Rules: watch.Rules{Enabled: true, Reviews: true}, Sources: []watch.Source{source},
		Chat: &config.SlackWatch{Trust: []string{"@teammate"}, Review: &config.SlackReview{}}}}
	d.startWatches(context.Background())
	d.handleWatchEvent(context.Background(), reviewPost())
	d.runs.Wait()
	if got := drainNotes(notes, 300*time.Millisecond); len(got) != 0 {
		t.Fatalf("approved already: nothing for a person: %v", got)
	}
}

func TestOnlyAFinishedThingIsHandledAlready(t *testing.T) {
	for note, want := range map[string]bool{
		" (not started: nothing left to review: approved)":                           true,
		"not started: it is merged":                                                  true,
		"not started: already answered: me, 10:02":                                   true,
		"not started: 3 runs on this red build in a day already - it needs a person": false,
		"fix deferred: limit 99%":                                                    false,
		"":                                                                           false,
	} {
		if got := handledAlready(note); got != want {
			t.Errorf("%q: %v, want %v", note, got, want)
		}
	}
}

func TestAChannelMessageToAnotherPersonIsNotForMe(t *testing.T) {
	for body, want := range map[string]bool{
		"@sam - updated, waiting for your approval":       true,
		"In reply to @kim: api: the link\n\n@sam updated": true,
		"In reply to @kim: api: the link\n\nupdated":      false,
		"the build is red again, @sam knows":              false,
		"@channel the release is frozen":                  false,
	} {
		if got := toSomeoneElse(watch.Event{Kind: watch.KindChatMessage, Body: body}); got != want {
			t.Errorf("%q: %v, want %v", body, got, want)
		}
	}
	if toSomeoneElse(watch.Event{Kind: watch.KindChatMention, Body: "@me look"}) {
		t.Error("a mention is mine")
	}
}

func TestAQuietDigestStaysInTheInbox(t *testing.T) {
	spec := WatchSpec{Workspace: "acme"}
	digest, _ := RoutineEvent("acme", config.Routine{Kind: "digest"}, time.Now())
	if !quietDigest(spec, digest, "quiet night, no red checks") || !quietDigest(spec, digest, "Quiet since yesterday: nothing merged") {
		t.Error("a quiet day is no message")
	}
	if quietDigest(spec, digest, "2 merged, 1 went red") || quietDigest(spec, digest, "quietly broken") {
		t.Error("news is a message")
	}
	flaky, _ := RoutineEvent("acme", config.Routine{Kind: "flaky"}, time.Now())
	if quietDigest(spec, flaky, "quiet") {
		t.Error("only the digest has a quiet day")
	}
}
