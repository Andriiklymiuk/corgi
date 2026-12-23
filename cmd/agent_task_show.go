package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"

	"andriiklymiuk/corgi/utils"
	"andriiklymiuk/corgi/utils/agent/watch"

	"github.com/spf13/cobra"
)

var agentTaskShowCmd = &cobra.Command{
	Use:     "show <TASK-n>",
	Aliases: []string{"view", "get"},
	Short:   "One task in full: its description, links and every comment",
	Args:    cobra.ExactArgs(1),
	Run: func(_ *cobra.Command, args []string) {
		log := watch.LoadTasks(mustAgentDir())
		t, found := log.Find(args[0])
		if !found {
			exitWithError("agent_task", fmt.Errorf("no task %s - corgi agent task list --all", args[0]), 2)
		}
		if utils.JSONOutput {
			utils.PrintJSON(map[string]any{"ref": t.Ref(), "task": t, "links": t.LinkRows()})
			return
		}
		printTask(os.Stdout, t, taskPlanWords(log, t))
	},
}

func printTask(out io.Writer, t watch.Task, planWords string) {
	fmt.Fprintf(out, "%s  %s\n", t.Ref(), t.Title)
	facts := []string{t.State}
	if t.Workspace != "" {
		facts = append(facts, t.Workspace)
	}
	if planWords != "" {
		facts = append(facts, planWords)
	}
	fmt.Fprintln(out, strings.Join(facts, " · "))
	for _, link := range t.Links {
		fmt.Fprintln(out, link)
	}
	if body := strings.TrimSpace(t.Body); body != "" {
		fmt.Fprintf(out, "\n%s\n", body)
	}
	if len(t.Comments) == 0 {
		return
	}
	fmt.Fprintln(out)
	for _, c := range t.Comments {
		fmt.Fprintf(out, "%s, %s: %s\n", c.By, c.At.Local().Format("2 Jan 15:04"), c.Text)
	}
}

func init() {
	agentTaskCmd.AddCommand(agentTaskShowCmd)
}
