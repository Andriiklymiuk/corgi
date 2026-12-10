package watch

import (
	"context"
	"strings"
	"testing"
)

const mergeTestPull = "https://github.com/acme/api/pull/42"

func githubForge(t *testing.T, repo, pull string, more map[string]string) (Forge, *[]forgeCall) {
	t.Helper()
	answers := map[string]string{
		"GET /repos/acme/api":          repo,
		"GET /repos/acme/api/pulls/42": pull,
	}
	for k, v := range more {
		answers[k] = v
	}
	srv, calls := fakeForge(t, answers)
	return Forge{HTTP: srv.Client(), GitHubAPI: srv.URL, Secrets: Secrets{GitHub: "tok"}}, calls
}

const openPull = `{"node_id":"PR_1","state":"open","mergeable_state":"clean","base":{"ref":"main"},"head":{"ref":"feature/x","sha":"abc1234"}}`

func TestARepositoryThatAllowsSquashIsSquashed(t *testing.T) {
	f, calls := githubForge(t, `{"allow_squash_merge":true,"allow_merge_commit":true,"allow_rebase_merge":false,"delete_branch_on_merge":true}`, openPull,
		map[string]string{"PUT /repos/acme/api/pulls/42/merge": `{"sha":"def5678","merged":true}`})
	plan, err := f.MergePlan(context.Background(), mergeTestPull)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Method != MergeSquash || strings.Join(plan.Methods, ",") != "squash,merge" || plan.Base != "main" || plan.Branch != "feature/x" || !plan.DeletesBranch {
		t.Fatalf("plan = %+v", plan)
	}
	done, err := f.Merge(context.Background(), mergeTestPull, MergeAsk{})
	if err != nil || done.State != MergeDoneMerged || done.Method != MergeSquash || done.SHA != "def5678" {
		t.Fatalf("done = %+v err = %v", done, err)
	}
	last := (*calls)[len(*calls)-1]
	if !strings.Contains(last.body, `"merge_method":"squash"`) || !strings.Contains(last.body, `"sha":"abc1234"`) {
		t.Errorf("the merge call does not name the way and the commit: %s", last.body)
	}
}

func TestOnlyTheAllowedWayIsUsedAndAnotherIsRefused(t *testing.T) {
	f, calls := githubForge(t, `{"allow_squash_merge":false,"allow_merge_commit":false,"allow_rebase_merge":true}`, openPull, nil)
	plan, _ := f.MergePlan(context.Background(), mergeTestPull)
	if plan.Method != MergeRebase || len(plan.Methods) != 1 {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := f.Merge(context.Background(), mergeTestPull, MergeAsk{Method: MergeSquash}); err == nil || !strings.Contains(err.Error(), "does not allow") {
		t.Fatalf("a way the repository forbids was not refused: %v", err)
	}
	for _, c := range *calls {
		if c.method == "PUT" {
			t.Errorf("a refused merge still reached the forge: %+v", c)
		}
	}
}

func TestAPullThatMovedOnIsNotMerged(t *testing.T) {
	f, _ := githubForge(t, `{"allow_squash_merge":true}`, openPull, nil)
	if _, err := f.Merge(context.Background(), mergeTestPull, MergeAsk{Head: "0000000"}); err == nil || !strings.Contains(err.Error(), "new commits") {
		t.Fatalf("err = %v", err)
	}
}

func TestMergeWhenGreenIsLeftToTheForge(t *testing.T) {
	f, calls := githubForge(t, `{"allow_squash_merge":true,"allow_auto_merge":true}`, openPull, nil)
	done, err := f.Merge(context.Background(), mergeTestPull, MergeAsk{WhenGreen: true})
	if err != nil || done.State != MergeDoneQueued {
		t.Fatalf("done = %+v err = %v", done, err)
	}
	last := (*calls)[len(*calls)-1]
	if last.path != "/graphql" || !strings.Contains(last.body, "enablePullRequestAutoMerge") || !strings.Contains(last.body, `"method":"SQUASH"`) {
		t.Errorf("last call = %+v", last)
	}
	off, _ := githubForge(t, `{"allow_squash_merge":true}`, openPull, nil)
	if _, err := off.Merge(context.Background(), mergeTestPull, MergeAsk{WhenGreen: true}); err == nil {
		t.Error("a repository without auto-merge took a merge-when-green")
	}
}

func TestWhatStandsInTheWayIsNamed(t *testing.T) {
	f, _ := githubForge(t, `{"allow_squash_merge":true}`,
		`{"state":"open","draft":true,"mergeable_state":"dirty","base":{"ref":"main"},"head":{"ref":"x","sha":"a"}}`, nil)
	plan, _ := f.MergePlan(context.Background(), mergeTestPull)
	if plan.State != "draft" || len(plan.Blockers) != 2 || !strings.Contains(plan.Blockers[1], "conflicts with main") {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestAGitLabProjectThatAlwaysSquashesIsSquashed(t *testing.T) {
	srv, calls := fakeForge(t, map[string]string{
		"GET /api/v4/projects/acme/api":                        `{"merge_method":"ff","squash_option":"always","remove_source_branch_after_merge":true}`,
		"GET /api/v4/projects/acme/api/merge_requests/7":       `{"state":"opened","source_branch":"feature/x","target_branch":"main","sha":"abc","detailed_merge_status":"mergeable"}`,
		"PUT /api/v4/projects/acme/api/merge_requests/7/merge": `{"state":"merged","squash_commit_sha":"sq1"}`,
	})
	f := Forge{HTTP: srv.Client(), GitHubAPI: "https://api.github.invalid", Secrets: Secrets{GitLab: "tok", GitLabURL: srv.URL}}
	link := srv.URL + "/acme/api/-/merge_requests/7"
	plan, err := f.MergePlan(context.Background(), link)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Method != MergeSquash || len(plan.Methods) != 1 || plan.State != "open" || !plan.Waits {
		t.Fatalf("plan = %+v", plan)
	}
	done, err := f.Merge(context.Background(), link, MergeAsk{})
	if err != nil || done.State != MergeDoneMerged || done.SHA != "sq1" {
		t.Fatalf("done = %+v err = %v", done, err)
	}
	last := (*calls)[len(*calls)-1]
	if !strings.Contains(last.query, "squash=true") || !strings.Contains(last.query, "sha=abc") || !strings.Contains(last.query, "should_remove_source_branch=true") {
		t.Errorf("merge query = %s", last.query)
	}
}

func TestUpdateBranchAsksTheForge(t *testing.T) {
	f, calls := githubForge(t, `{}`, openPull, nil)
	if err := f.UpdateBranch(context.Background(), mergeTestPull); err != nil {
		t.Fatal(err)
	}
	last := (*calls)[len(*calls)-1]
	if last.method != "PUT" || last.path != "/repos/acme/api/pulls/42/update-branch" {
		t.Errorf("last call = %+v", last)
	}
	if err := f.UpdateBranch(context.Background(), "https://example.com/x"); err == nil {
		t.Error("a link that is no pull request was taken")
	}
}
