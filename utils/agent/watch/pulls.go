package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"andriiklymiuk/corgi/utils/agent/sessions"
	"andriiklymiuk/corgi/utils/atomicfile"
)

type PullStatus struct {
	State  string `json:"state"`
	Checks string `json:"checks,omitempty"`
	Review string `json:"review,omitempty"`
	// Mine says the forge names me as the author; only then may it merge on its own.
	Mine bool `json:"mine,omitempty"`
	// MyReviewAt is when I last reviewed it, so a review request I have
	// answered leaves the inbox.
	MyReviewAt time.Time `json:"myReviewAt,omitempty"`
	MyApproval bool      `json:"myApproval,omitempty"`
	At         time.Time `json:"at"`
	Link       string    `json:"link,omitempty"`
	Workspace  string    `json:"workspace,omitempty"`
	Since      time.Time `json:"since,omitzero"`
}

func (p PullStatus) SameAs(q PullStatus) bool {
	return p.State == q.State && p.Checks == q.Checks && p.Review == q.Review
}

func (p *PullStatus) Carry(was PullStatus, known bool, link, workspace string, now time.Time) {
	p.Link, p.Workspace = firstSet(link, was.Link), firstSet(workspace, was.Workspace)
	switch {
	case known && p.SameAs(was) && !was.Since.IsZero():
		p.Since = was.Since
	case known && p.SameAs(was):
		p.Since = was.At
	default:
		p.Since = now
	}
}

func firstSet(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// PullsGoneQuiet are this workspace's open pull requests nothing has asked
// about for a while, the longest silent first, up to limit.
func PullsGoneQuiet(pulls map[string]PullStatus, workspace string, quiet time.Duration, limit int, now time.Time) []string {
	var refs []string
	for ref, p := range pulls {
		if (p.State != "open" && p.State != "draft") || now.Sub(p.At) < quiet {
			continue
		}
		if p.Workspace == workspace || p.Workspace == "" {
			refs = append(refs, ref)
		}
	}
	sort.Slice(refs, func(i, j int) bool {
		a, b := pulls[refs[i]].At, pulls[refs[j]].At
		if a.Equal(b) {
			return refs[i] < refs[j]
		}
		return a.Before(b)
	})
	if len(refs) > limit {
		refs = refs[:limit]
	}
	return refs
}

func (l *PullLog) All() map[string]PullStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[string]PullStatus, len(l.Pulls))
	for k, v := range l.Pulls {
		out[k] = v
	}
	return out
}

func (p PullStatus) Facts() sessions.PullFacts {
	return sessions.PullFacts{State: p.State, Checks: p.Checks, Review: p.Review}
}

func (p PullStatus) Ready() bool { return sessions.PullReady(p.Facts()) }

func (p PullStatus) Line() string { return sessions.PullLine(p.Facts()) }

type PullAsker interface {
	PullStatus(ctx context.Context, ref string) (PullStatus, bool)
}

var (
	githubPull = regexp.MustCompile(`^https?://github\.com/([^/]+/[^/]+)/pull/(\d+)`)
	gitlabMR   = regexp.MustCompile(`^https?://[^/]+/(.+?)/-/merge_requests/(\d+)`)
)

var pullLink = regexp.MustCompile(`https?://github\.com/[^/\s]+/[^/\s]+/pull/\d+|https?://[^/\s]+/\S+?/-/merge_requests/\d+`)

func PullLinks(text string) []string {
	var out []string
	for _, link := range pullLink.FindAllString(text, -1) {
		link = strings.TrimRight(link, ").,;:")
		if PullRef(link) != "" {
			out = append(out, link)
		}
	}
	return out
}

// PullLink is the pull request's own address, without a tab or anchor after the number.
func PullLink(link string) string {
	for _, re := range []*regexp.Regexp{githubPull, gitlabMR} {
		if m := re.FindString(link); m != "" {
			return m
		}
	}
	return link
}

func PullRef(link string) string {
	if m := githubPull.FindStringSubmatch(link); m != nil {
		return m[1] + "#" + m[2]
	}
	if m := gitlabMR.FindStringSubmatch(link); m != nil {
		return m[1] + "!" + m[2]
	}
	return ""
}

type PullLog struct {
	mu    sync.Mutex
	path  string
	Pulls map[string]PullStatus `json:"pulls,omitempty"`
}

const pullKeep = 200

func pullsPath(agentDir string) string { return filepath.Join(agentDir, "watch", "pulls.json") }

func LoadPullLog(agentDir string) *PullLog {
	l := &PullLog{path: pullsPath(agentDir), Pulls: map[string]PullStatus{}}
	if data, err := os.ReadFile(l.path); err == nil {
		_ = json.Unmarshal(data, l)
	}
	if l.Pulls == nil {
		l.Pulls = map[string]PullStatus{}
	}
	return l
}

func (l *PullLog) Get(refOrLink string) (PullStatus, bool) {
	if strings.HasPrefix(refOrLink, "http") {
		refOrLink = PullRef(refOrLink)
	}
	if refOrLink == "" {
		return PullStatus{}, false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	p, ok := l.Pulls[refOrLink]
	return p, ok
}

func (l *PullLog) Set(ref string, p PullStatus) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if ref == "" {
		return nil
	}
	l.Pulls[ref] = p
	for len(l.Pulls) > pullKeep {
		oldestKey, oldest := "", time.Time{}
		for k, v := range l.Pulls {
			if oldest.IsZero() || v.At.Before(oldest) {
				oldestKey, oldest = k, v.At
			}
		}
		delete(l.Pulls, oldestKey)
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return err
	}
	return atomicfile.Write(l.path, data, 0o600)
}

func checksVerdict(conclusions []string, running int) string {
	if len(conclusions) == 0 && running == 0 {
		return "none"
	}
	seen := false
	for _, c := range conclusions {
		switch strings.ToLower(c) {
		case "failure", "timed_out", "action_required", "error", "failed", "startup_failure":
			return "failing"
		case "success", "succeeded", "passed":
			seen = true
		}
	}
	if running > 0 {
		return "pending"
	}
	if !seen {
		return "none"
	}
	return "passing"
}

type ReviewOutcome struct {
	Approved         bool
	ChangesRequested bool
	Comments         int
}

func (o ReviewOutcome) Line() string {
	switch {
	case o.Approved:
		return "approved ✅"
	case o.ChangesRequested && o.Comments > 0:
		return fmt.Sprintf("changes requested (%d comments)", o.Comments)
	case o.ChangesRequested:
		return "changes requested"
	case o.Comments > 0:
		return fmt.Sprintf("comments added (%d)", o.Comments)
	}
	return "nothing posted"
}

type ReviewTeller interface {
	MyReviewSince(ctx context.Context, ref string, since time.Time) (ReviewOutcome, bool)
}
