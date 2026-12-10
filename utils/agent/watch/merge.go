package watch

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

const (
	MergeSquash = "squash"
	MergeCommit = "merge"
	MergeRebase = "rebase"

	MergeDoneMerged = "merged"
	MergeDoneQueued = "queued"
)

// MergePlan is how a pull request would land: the way the repository's own
// rules pick, the other ways it allows, and what stands in the way now.
type MergePlan struct {
	Method   string   `json:"method"`
	Methods  []string `json:"methods"`
	Base     string   `json:"base,omitempty"`
	Branch   string   `json:"branch,omitempty"`
	State    string   `json:"state,omitempty"`
	Blockers []string `json:"blockers,omitempty"`
	// Waits says the forge can merge by itself once the checks pass.
	Waits bool `json:"waits,omitempty"`
	// Queued says it is already set to merge once the checks pass.
	Queued        bool `json:"queued,omitempty"`
	DeletesBranch bool `json:"deletesBranch,omitempty"`

	head   string
	nodeID string
}

func (p MergePlan) Allows(method string) bool { return slices.Contains(p.Methods, method) }

type MergeAsk struct {
	Method    string
	WhenGreen bool
	// Head, when set, is the commit that was read: a pull request that got
	// commits since is not merged.
	Head string
}

type MergeDone struct {
	State  string `json:"state"`
	Method string `json:"method"`
	SHA    string `json:"sha,omitempty"`
}

func MergeVerb(method string) string {
	switch method {
	case MergeSquash:
		return "Squash and merge"
	case MergeRebase:
		return "Rebase and merge"
	}
	return "Merge"
}

func (f Forge) MergePlan(ctx context.Context, link string) (MergePlan, error) {
	switch {
	case strings.Contains(link, githubHostPrefix):
		return f.githubMergePlan(ctx, link)
	case strings.Contains(link, gitlabMergeRequestsWebPath):
		return f.gitlabMergePlan(ctx, link)
	}
	return MergePlan{}, fmt.Errorf("%s is not a GitHub pull request or a GitLab merge request", link)
}

func (f Forge) githubMergePlan(ctx context.Context, link string) (MergePlan, error) {
	m := githubPRPath.FindStringSubmatch(link)
	if m == nil {
		return MergePlan{}, fmt.Errorf("cannot read a repo and number out of %s", link)
	}
	if f.Secrets.GitHub == "" {
		return MergePlan{}, ErrNoToken
	}
	var repo struct {
		Squash       *bool `json:"allow_squash_merge"`
		Commit       *bool `json:"allow_merge_commit"`
		Rebase       *bool `json:"allow_rebase_merge"`
		Auto         bool  `json:"allow_auto_merge"`
		DeleteBranch bool  `json:"delete_branch_on_merge"`
	}
	if err := f.call(ctx, http.MethodGet, f.GitHubAPI+reposSegment+m[1], nil, &repo); err != nil {
		return MergePlan{}, err
	}
	var pr struct {
		NodeID         string `json:"node_id"`
		State          string `json:"state"`
		Merged         bool   `json:"merged"`
		Draft          bool   `json:"draft"`
		MergeableState string `json:"mergeable_state"`
		AutoMerge      *struct {
			Method string `json:"merge_method"`
		} `json:"auto_merge"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
		Head struct {
			Ref string `json:"ref"`
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := f.call(ctx, http.MethodGet, f.GitHubAPI+reposSegment+m[1]+pullsSegment+m[2], nil, &pr); err != nil {
		return MergePlan{}, err
	}
	plan := MergePlan{Base: pr.Base.Ref, Branch: pr.Head.Ref, State: pr.State, Waits: repo.Auto,
		Queued: pr.AutoMerge != nil, DeletesBranch: repo.DeleteBranch, head: pr.Head.SHA, nodeID: pr.NodeID}
	// A token that cannot read the repository's settings gets no allow_*
	// fields at all; the forge then refuses a way it does not allow.
	for _, way := range []struct {
		name    string
		allowed *bool
	}{{MergeSquash, repo.Squash}, {MergeCommit, repo.Commit}, {MergeRebase, repo.Rebase}} {
		if way.allowed == nil || *way.allowed {
			plan.Methods = append(plan.Methods, way.name)
		}
	}
	if len(plan.Methods) > 0 {
		plan.Method = plan.Methods[0]
	}
	switch {
	case pr.Merged:
		plan.State = "merged"
	case pr.Draft:
		plan.State = "draft"
		plan.Blockers = append(plan.Blockers, "it is a draft")
	}
	switch pr.MergeableState {
	case "dirty":
		plan.Blockers = append(plan.Blockers, "it conflicts with "+pr.Base.Ref)
	case "blocked":
		plan.Blockers = append(plan.Blockers, "a required check or review is missing")
	case "behind":
		plan.Blockers = append(plan.Blockers, "the branch is behind "+pr.Base.Ref)
	}
	return plan, nil
}

func gitlabProjectAPI(mrAPI string) string {
	if i := strings.LastIndex(mrAPI, "/merge_requests/"); i > 0 {
		return mrAPI[:i]
	}
	return mrAPI
}

func (f Forge) gitlabMergePlan(ctx context.Context, link string) (MergePlan, error) {
	if f.Secrets.GitLab == "" {
		return MergePlan{}, ErrNoToken
	}
	api, err := gitlabMRAPI(f.Secrets, link)
	if err != nil {
		return MergePlan{}, err
	}
	var project struct {
		MergeMethod  string `json:"merge_method"`
		SquashOption string `json:"squash_option"`
		RemoveSource *bool  `json:"remove_source_branch_after_merge"`
	}
	if err := f.call(ctx, http.MethodGet, gitlabProjectAPI(api), nil, &project); err != nil {
		return MergePlan{}, err
	}
	var mr struct {
		State          string `json:"state"`
		Draft          bool   `json:"draft"`
		Squash         bool   `json:"squash"`
		HasConflicts   bool   `json:"has_conflicts"`
		DetailedStatus string `json:"detailed_merge_status"`
		WhenPipeline   bool   `json:"merge_when_pipeline_succeeds"`
		ForceRemove    bool   `json:"force_remove_source_branch"`
		SourceBranch   string `json:"source_branch"`
		TargetBranch   string `json:"target_branch"`
		SHA            string `json:"sha"`
	}
	if err := f.call(ctx, http.MethodGet, api, nil, &mr); err != nil {
		return MergePlan{}, err
	}
	plain := MergeCommit
	if project.MergeMethod == "rebase_merge" || project.MergeMethod == "ff" {
		plain = MergeRebase
	}
	plan := MergePlan{Base: mr.TargetBranch, Branch: mr.SourceBranch, State: mr.State, Waits: true, Queued: mr.WhenPipeline,
		DeletesBranch: mr.ForceRemove || (project.RemoveSource != nil && *project.RemoveSource), head: mr.SHA}
	switch project.SquashOption {
	case "always":
		plan.Methods, plan.Method = []string{MergeSquash}, MergeSquash
	case "never":
		plan.Methods, plan.Method = []string{plain}, plain
	case "default_on":
		plan.Methods, plan.Method = []string{MergeSquash, plain}, MergeSquash
	default:
		plan.Methods, plan.Method = []string{plain, MergeSquash}, plain
		if mr.Squash {
			plan.Method = MergeSquash
		}
	}
	if mr.State == "opened" {
		plan.State = "open"
	}
	if mr.Draft {
		plan.State = "draft"
		plan.Blockers = append(plan.Blockers, "it is a draft")
	}
	switch {
	case mr.HasConflicts || mr.DetailedStatus == "conflict":
		plan.Blockers = append(plan.Blockers, "it conflicts with "+mr.TargetBranch)
	case mr.DetailedStatus == "need_rebase":
		plan.Blockers = append(plan.Blockers, "the branch is behind "+mr.TargetBranch)
	case mr.DetailedStatus == "not_approved":
		plan.Blockers = append(plan.Blockers, "an approval is missing")
	case mr.DetailedStatus == "discussions_not_resolved":
		plan.Blockers = append(plan.Blockers, "a thread is unresolved")
	case mr.DetailedStatus == "ci_must_pass" || mr.DetailedStatus == "ci_still_running":
		plan.Blockers = append(plan.Blockers, "the pipeline has not passed")
	}
	return plan, nil
}

// Merge lands the pull request the way asked, or the way the repository's
// rules pick when none is asked. With WhenGreen it is left to the forge to
// merge once the checks pass, and the answer is queued, not merged.
func (f Forge) Merge(ctx context.Context, link string, ask MergeAsk) (MergeDone, error) {
	plan, err := f.MergePlan(ctx, link)
	if err != nil {
		return MergeDone{}, err
	}
	if plan.State == "merged" {
		return MergeDone{State: MergeDoneMerged, Method: plan.Method}, nil
	}
	method := strings.ToLower(strings.TrimSpace(ask.Method))
	if method == "" {
		method = plan.Method
	}
	if !plan.Allows(method) {
		return MergeDone{}, fmt.Errorf("this repository does not allow %q; it allows %s", method, strings.Join(plan.Methods, ", "))
	}
	if ask.Head != "" && plan.head != "" && !strings.HasPrefix(plan.head, ask.Head) && !strings.HasPrefix(ask.Head, plan.head) {
		return MergeDone{}, fmt.Errorf("the pull request got new commits since you read it; read it again, then merge")
	}
	if ask.WhenGreen && !plan.Waits {
		return MergeDone{}, fmt.Errorf("this repository does not merge by itself when the checks pass; turn on auto-merge in its settings, or merge once they are green")
	}
	if strings.Contains(link, githubHostPrefix) {
		return f.githubMerge(ctx, link, plan, method, ask.WhenGreen)
	}
	return f.gitlabMerge(ctx, link, plan, method, ask.WhenGreen)
}

func (f Forge) githubMerge(ctx context.Context, link string, plan MergePlan, method string, whenGreen bool) (MergeDone, error) {
	m := githubPRPath.FindStringSubmatch(link)
	if whenGreen {
		payload := map[string]any{
			"query":     "mutation($id: ID!, $method: PullRequestMergeMethod!) { enablePullRequestAutoMerge(input: {pullRequestId: $id, mergeMethod: $method}) { pullRequest { number } } }",
			"variables": map[string]string{"id": plan.nodeID, "method": strings.ToUpper(method)},
		}
		var out struct {
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		if err := f.call(ctx, http.MethodPost, f.GitHubAPI+"/graphql", payload, &out); err != nil {
			return MergeDone{}, err
		}
		if len(out.Errors) > 0 {
			return MergeDone{}, fmt.Errorf("%s", out.Errors[0].Message)
		}
		return MergeDone{State: MergeDoneQueued, Method: method}, nil
	}
	payload := map[string]string{"merge_method": method}
	if plan.head != "" {
		payload["sha"] = plan.head
	}
	var out struct {
		SHA    string `json:"sha"`
		Merged bool   `json:"merged"`
	}
	if err := f.call(ctx, http.MethodPut, f.GitHubAPI+reposSegment+m[1]+pullsSegment+m[2]+"/merge", payload, &out); err != nil {
		return MergeDone{}, err
	}
	return MergeDone{State: MergeDoneMerged, Method: method, SHA: out.SHA}, nil
}

func (f Forge) gitlabMerge(ctx context.Context, link string, plan MergePlan, method string, whenGreen bool) (MergeDone, error) {
	api, err := gitlabMRAPI(f.Secrets, link)
	if err != nil {
		return MergeDone{}, err
	}
	q := url.Values{}
	q.Set("squash", fmt.Sprint(method == MergeSquash))
	if plan.head != "" {
		q.Set("sha", plan.head)
	}
	if plan.DeletesBranch {
		q.Set("should_remove_source_branch", "true")
	}
	if whenGreen {
		q.Set("merge_when_pipeline_succeeds", "true")
	}
	var out struct {
		State    string `json:"state"`
		MergeSHA string `json:"merge_commit_sha"`
		Squashed string `json:"squash_commit_sha"`
	}
	if err := f.call(ctx, http.MethodPut, api+"/merge?"+q.Encode(), nil, &out); err != nil {
		return MergeDone{}, err
	}
	if out.State != "merged" {
		return MergeDone{State: MergeDoneQueued, Method: method}, nil
	}
	return MergeDone{State: MergeDoneMerged, Method: method, SHA: firstNonEmptyText(out.Squashed, out.MergeSHA)}, nil
}

// UpdateBranch brings the base branch into the pull request's branch: a
// merge of the base on GitHub, a rebase on GitLab.
func (f Forge) UpdateBranch(ctx context.Context, link string) error {
	switch {
	case strings.Contains(link, githubHostPrefix):
		m := githubPRPath.FindStringSubmatch(link)
		if m == nil {
			return fmt.Errorf("cannot read a repo and number out of %s", link)
		}
		if f.Secrets.GitHub == "" {
			return ErrNoToken
		}
		return f.call(ctx, http.MethodPut, f.GitHubAPI+reposSegment+m[1]+pullsSegment+m[2]+"/update-branch", map[string]string{}, nil)
	case strings.Contains(link, gitlabMergeRequestsWebPath):
		if f.Secrets.GitLab == "" {
			return ErrNoToken
		}
		api, err := gitlabMRAPI(f.Secrets, link)
		if err != nil {
			return err
		}
		return f.call(ctx, http.MethodPut, api+"/rebase", nil, nil)
	}
	return fmt.Errorf("%s is not a GitHub pull request or a GitLab merge request", link)
}
