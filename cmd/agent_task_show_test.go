package cmd

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/watch"
)

func TestPrintTaskShowsDescriptionLinksAndThread(t *testing.T) {
	at := time.Date(2026, 12, 23, 9, 30, 0, 0, time.Local)
	task := watch.Task{
		ID: 7, Title: "Fix the export", Body: "The total is wrong.\n", Workspace: "api", State: "Doing",
		Links:    []string{"https://github.com/acme/api/pull/3"},
		Comments: []watch.TaskComment{{By: "ann", Text: "still wrong for refunds", At: at}},
	}
	var out bytes.Buffer
	printTask(&out, task, "high · due 2026-12-24")
	want := "TASK-7  Fix the export\nDoing · api · high · due 2026-12-24\nhttps://github.com/acme/api/pull/3\n\nThe total is wrong.\n\nann, 23 Dec 09:30: still wrong for refunds\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestPrintTaskWithOnlyATitle(t *testing.T) {
	var out bytes.Buffer
	printTask(&out, watch.Task{ID: 1, Title: "Look at it", State: "Todo"}, "")
	if got := out.String(); got != "TASK-1  Look at it\nTodo\n" || strings.Contains(got, "\n\n") {
		t.Errorf("got %q", got)
	}
}
