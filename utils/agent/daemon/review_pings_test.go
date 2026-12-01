package daemon

import (
	"context"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"andriiklymiuk/corgi/utils/agent/watch"
)

func storyReviewEvents() []watch.Event {
	return []watch.Event{
		{Key: "github:acme/api#526:r1", Kind: watch.KindPRComment, Ref: "acme/api#526", URL: "https://github.com/acme/api/pull/526", Title: "Login screen [ABC-1500]", Body: "Review of the api side. No blockers.\n\n**Issue**\n- **authId** is ignored", Author: "reviewer", Mine: true},
		{Key: "github:acme/web#455:r1", Kind: watch.KindPRComment, Ref: "acme/web#455", URL: "https://github.com/acme/web/pull/455", Title: "Login screen [ABC-1500]", Body: "Review of the web side.\n\n**Issue**\n- copy", Author: "reviewer", Mine: true},
	}
}

func drainNotes(notes <-chan string, quiet time.Duration) []string {
	var got []string
	for {
		select {
		case b := <-notes:
			got = append(got, b)
		case <-time.After(quiet):
			return got
		}
	}
}

func TestAReviewTheWatchFixesRingsOnceWhenItStartsAndOnceWhenItIsDone(t *testing.T) {
	prev := commentSettle
	commentSettle = 200 * time.Millisecond
	t.Cleanup(func() { commentSettle = prev })
	d := testDaemon(t)
	notes := make(chan string, 16)
	d.Notify = func(_, body string) { notes <- body }
	fakeClaude(t)
	d.Watches = []WatchSpec{{Workspace: "acme", Dir: t.TempDir(), ConfigDir: t.TempDir(), Repos: []string{"acme/api", "acme/web"}, Rules: watch.Rules{Enabled: true, PRs: true}, Action: "fix"}}
	d.startWatches(context.Background())
	t.Cleanup(func() { d.runs.Wait() })

	for _, e := range storyReviewEvents() {
		d.handleWatchEvent(context.Background(), e)
	}

	got := collectNotes(t, notes, "fixed acme/api#526 + acme/web#455")
	d.runs.Wait()
	for _, body := range drainNotes(notes, 300*time.Millisecond) {
		got[body] = true
	}
	if len(got) != 2 {
		t.Fatalf("one line when the fix starts and one when it is done, got %d: %v", len(got), got)
	}
	if !got["reviewer reviewed acme/api#526 + acme/web#455 - fixing it now"] {
		t.Fatalf("the start line names who and every pull request of the story, with no excerpt: %v", got)
	}
}

func TestAReviewTheWatchCannotFixYetRingsOneLineForTheStory(t *testing.T) {
	prev := commentSettle
	commentSettle = 200 * time.Millisecond
	t.Cleanup(func() { commentSettle = prev })
	prevLimits := readUsageLimits
	readUsageLimits = func(string, time.Time) (int, bool) { return 99, true }
	t.Cleanup(func() { readUsageLimits = prevLimits })
	d := testDaemon(t)
	notes := make(chan string, 16)
	d.Notify = func(_, body string) { notes <- body }
	ran := fakeClaude(t)
	d.Watches = []WatchSpec{{Workspace: "acme", Dir: t.TempDir(), ConfigDir: t.TempDir(), Repos: []string{"acme/api", "acme/web"}, Rules: watch.Rules{Enabled: true, PRs: true}, Action: "fix"}}
	d.startWatches(context.Background())
	t.Cleanup(func() { d.runs.Wait() })

	for _, e := range storyReviewEvents() {
		d.handleWatchEvent(context.Background(), e)
	}

	got := drainNotes(notes, 800*time.Millisecond)
	if len(got) != 1 {
		t.Fatalf("one line for the whole story, got %d: %v", len(got), got)
	}
	want := "reviewer reviewed acme/api#526 + acme/web#455 - not fixing yet: fix deferred: limit 99%"
	if got[0] != want {
		t.Fatalf("the line names who, every pull request and why nothing runs:\n got %q\nwant %q", got[0], want)
	}
	if runs := fakeRuns(ran); len(runs) != 0 {
		t.Fatalf("a deferred fix runs nothing yet: %v", runs)
	}
}

func TestAReviewCommentLineIsPlainText(t *testing.T) {
	body := "Review of the api side (read against head 89bde9b). No blockers.\n\n**Issue**\n- **Prospect mode ignores `profile.authId`** (`src/x.ts`)\n## Tests\n1. add one"
	line := commentLine(watch.Event{Kind: watch.KindPRComment, Ref: "acme/api#637", Author: "Mrblcvk", Body: body})
	for _, mark := range []string{"**", "`", "##", "\n- ", "\n1. "} {
		if strings.Contains(line, mark) {
			t.Fatalf("markdown mark %q left in %q", mark, line)
		}
	}
	if !strings.HasPrefix(line, "Mrblcvk commented on acme/api#637: Review of the api side (read against head 89bde9b). No blockers. Issue Prospect mode ignores profile.authId") {
		t.Fatalf("the excerpt reads as one plain sentence: %q", line)
	}
}

func TestAPlainExcerptCutsAtAWordAndNeverInsideALetter(t *testing.T) {
	long := strings.Repeat("prospekt löschen ", 30)
	got := plainExcerpt(long, 40)
	if !utf8.ValidString(got) {
		t.Fatalf("cut inside a letter: %q", got)
	}
	if !strings.HasSuffix(got, "…") || strings.HasSuffix(got, " …") {
		t.Fatalf("a cut ends on a whole word and an ellipsis: %q", got)
	}
	if n := utf8.RuneCountInString(got); n > 41 {
		t.Fatalf("at most the limit plus the ellipsis, got %d runes: %q", n, got)
	}
	if got := plainExcerpt("**short**", 40); got != "short" {
		t.Fatalf("a short body is only unmarked: %q", got)
	}
	if got := plainExcerpt("  \n**  **\n", 40); got != "" {
		t.Fatalf("a body of marks alone is empty, so the title is used: %q", got)
	}
}

func TestATicketCommentTheWatchFixesSaysCommented(t *testing.T) {
	batch := []watch.Event{{Kind: watch.KindIssueComment, Ref: "ABC-7", Author: "Kim"}}
	if got := settledFeedbackLine(batch, ""); got != "Kim commented on ABC-7 - fixing it now" {
		t.Fatalf("a ticket comment is not a review: %q", got)
	}
}
