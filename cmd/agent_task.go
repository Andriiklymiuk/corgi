package cmd

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"andriiklymiuk/corgi/utils"
	"andriiklymiuk/corgi/utils/agent/daemon"
	"andriiklymiuk/corgi/utils/agent/peers"
	"andriiklymiuk/corgi/utils/agent/watch"
	"andriiklymiuk/corgi/utils/agent/workspace"
	"github.com/spf13/cobra"
)

var agentTaskCmd = &cobra.Command{
	Use:   "task",
	Short: "Tasks of your own on the board: add one for later, pick it up, move it along",
	Long: `A task is a ticket you write yourself - a title, a description, the
workspace it is for - kept on this machine and shown on the same board as the
tracker's tickets: the inbox, the Board tab, the page, the menu bar. It goes
through Todo, Doing, Review, Done (or Canceled), and nothing about it reaches
a tracker.

  corgi agent task add "Meta SDK on iOS" --workspace app --body "App Events, not the pixel"
  corgi agent task list
  corgi agent task show TASK-3            its description, links and comments
  corgi agent watch work TASK-3           a session on it: the description is the prompt
  corgi agent task move TASK-3 Review     the session runs this when a draft PR is up
  corgi agent task done TASK-3
  corgi agent task add "Fix the export" --workspace app --run     starts by itself, at level 3 and up
  corgi agent task comment TASK-3 "the total is still wrong"      a run picks it up
  corgi agent task add "Fix it" --workspace app --on build-1      on a peer: a server or another laptop
  corgi agent task add "Answer the release question" --from "teams:19:abc/1731"   once per source, however often it is added

"Work on it" on the phone or the page is the same as watch work: the task
moves to Doing at once, the board says a session is on its way, and from the
session's first event the card names it.`,
}

var agentTaskAddCmd = &cobra.Command{
	Use:   "add <title>",
	Short: "Put a task on the board, in Todo",
	Args:  cobra.MinimumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		body, _ := cmd.Flags().GetString("body")
		ws, _ := cmd.Flags().GetString("workspace")
		run, _ := cmd.Flags().GetBool("run")
		on, _ := cmd.Flags().GetString("on")
		if body == "-" {
			raw, err := io.ReadAll(os.Stdin)
			if err != nil {
				exitWithError("agent_task", err, 1)
			}
			body = string(raw)
		}
		title := strings.Join(args, " ")
		if on = strings.TrimSpace(on); on != "" {
			ref, err := addTaskOnPeer(context.Background(), dir, on, title, body, strings.TrimSpace(ws), run)
			if err != nil {
				exitWithError("agent_task", err, 1)
			}
			fmt.Printf("%s on %s\n", ref, on)
			return
		}
		if ws = strings.TrimSpace(ws); ws != "" {
			if _, err := workspaceRoot(ws); err != nil {
				exitWithError("agent_task", fmt.Errorf("no such workspace: %s", ws), 2)
			}
		} else if cwd, err := os.Getwd(); err == nil {
			ws = workspaceIDForDir(dir, cwd)
		}
		if run {
			if why := taskRunRefusal(dir, ws); why != "" {
				exitWithError("agent_task", fmt.Errorf("%s", why), 2)
			}
		}
		from, _ := cmd.Flags().GetString("from")
		t, added, err := watch.LoadTasks(dir).AddFrom(from, title, body, ws, "cli", time.Now())
		if err != nil {
			exitWithError("agent_task", err, 2)
		}
		if !added {
			if utils.JSONOutput {
				utils.PrintJSON(map[string]any{"ref": t.Ref(), "key": t.Key(), "task": t, "existing": true})
				return
			}
			fmt.Printf("%s already holds it (%s): %s\n", t.Ref(), t.State, t.Title)
			return
		}
		if triage, _ := cmd.Flags().GetBool("triage"); triage && !run {
			t, _ = watch.LoadTasks(dir).ToTriage(t.Ref(), time.Now())
		}
		if run {
			t, _ = watch.LoadTasks(dir).AskRun(t.Ref(), time.Now())
			nudgePlans(dir)
		}
		if utils.JSONOutput {
			utils.PrintJSON(map[string]any{"ref": t.Ref(), "key": t.Key(), "task": t})
			return
		}
		where := ""
		if t.Workspace != "" {
			where = " in " + t.Workspace
		}
		fmt.Printf("%s on the board%s: %s\n", t.Ref(), where, t.Title)
	},
}

var agentTaskListCmd = &cobra.Command{
	Use:   "list",
	Short: "Every task on the board, by column",
	Args:  cobra.NoArgs,
	Run: func(cmd *cobra.Command, _ []string) {
		dir := mustAgentDir()
		all, _ := cmd.Flags().GetBool("all")
		log := watch.LoadTasks(dir)
		tasks := log.ByPriority()
		if utils.JSONOutput {
			utils.PrintJSON(map[string]any{"tasks": tasks, "columns": watch.TaskColumns})
			return
		}
		if len(tasks) == 0 {
			fmt.Println("no tasks - corgi agent task add \"…\"")
			return
		}
		for _, col := range watch.TaskColumns {
			if !all && watch.FinishedState(col) != "" {
				continue
			}
			var rows []watch.Task
			for _, t := range tasks {
				if t.State == col {
					rows = append(rows, t)
				}
			}
			if len(rows) == 0 {
				continue
			}
			fmt.Println(col)
			for _, t := range rows {
				ws := ""
				if t.Workspace != "" {
					ws = "  " + t.Workspace
				}
				plan := ""
				if words := taskPlanWords(log, t); words != "" {
					plan = "  [" + words + "]"
				}
				fmt.Printf("  %-8s %s%s%s\n", t.Ref(), t.Title, ws, plan)
			}
		}
	},
}

var agentTaskMoveCmd = &cobra.Command{
	Use:   "move <TASK-N> <Todo|Doing|Review|Done|Canceled>",
	Short: "Put a task in a column",
	Args:  cobra.ExactArgs(2),
	Run: func(_ *cobra.Command, args []string) {
		moveTask(args[0], args[1])
	},
}

var agentTaskDoneCmd = &cobra.Command{
	Use:   "done <TASK-N> [result]",
	Short: "Finish a task: it leaves the inbox, the card goes to Done; words after it are kept as its result",
	Args:  cobra.MinimumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		result := strings.TrimSpace(strings.Join(args[1:], " "))
		if result == "" {
			moveTask(args[0], "Done")
			return
		}
		dir := mustAgentDir()
		who, _ := cmd.Flags().GetString("as")
		t, err := watch.FinishTask(dir, args[0], firstNonEmpty(strings.TrimSpace(who), watch.TaskAgent), result, time.Now())
		if err == nil {
			nudgeDaemon(dir)
		}
		taskChanged(dir, t, err, "done")
	},
}

var agentTaskNextCmd = &cobra.Command{
	Use:   "next",
	Short: "Take the next ready task for an agent: claims it for a while and moves it to Doing; exit 3 when nothing is ready",
	Long: `For an agent that asks for work instead of being started on it. A task is
ready when it is in Todo, nobody holds it, it is not in triage or snoozed, and
every task it waits for is finished. Highest priority first, then the oldest.

  corgi agent task next --as fixer-1                         the next ready task
  corgi agent task next --as fixer-1 --tag bug --wait 10m    the next bug, or wait for one
  corgi agent task renew TASK-12 --as fixer-1 --lease 1h     still on it
  corgi agent task done TASK-12 "fixed, review: https://github.com/acme/api/pull/88"

The claim is a lease (default 1h, at most 24h). An agent that dies stops
renewing, and when the lease is over the task is ready for the next one. Two
agents asking at the same moment never get the same task. Over HTTP:
POST /launch/task/next {as, tags, workspace, lease, wait} and /launch/task/renew.`,
	Args: cobra.NoArgs,
	Run: func(cmd *cobra.Command, _ []string) {
		dir := mustAgentDir()
		who, _ := cmd.Flags().GetString("as")
		tags, _ := cmd.Flags().GetStringArray("tag")
		ws, _ := cmd.Flags().GetString("workspace")
		lease, _ := cmd.Flags().GetDuration("lease")
		wait, _ := cmd.Flags().GetDuration("wait")
		q := watch.NextQuery{Owner: firstNonEmpty(strings.TrimSpace(who), peers.Me()), Tags: tags, Workspace: ws, Lease: lease}
		deadline := time.Now().Add(wait)
		t, ok, err := watch.TakeNextTask(dir, q, time.Now())
		for err == nil && !ok && time.Now().Before(deadline) {
			time.Sleep(2 * time.Second)
			t, ok, err = watch.TakeNextTask(dir, q, time.Now())
		}
		if err != nil {
			exitWithError("agent_task", err, 2)
		}
		if !ok {
			if utils.JSONOutput {
				utils.PrintJSON(map[string]any{"task": nil})
			} else {
				fmt.Println("nothing is ready")
			}
			exitProcess(3)
			return
		}
		nudgeDaemon(dir)
		if utils.JSONOutput {
			utils.PrintJSON(map[string]any{"ref": t.Ref(), "task": t, "leaseUntil": t.LeaseUntil})
			return
		}
		fmt.Printf("%s  %s\n", t.Ref(), t.Title)
		if t.Body != "" {
			fmt.Println(t.Body)
		}
		fmt.Printf("yours until %s - corgi agent task renew %s to keep it\n", t.LeaseUntil.Local().Format("15:04"), t.Ref())
	},
}

var agentTaskRenewCmd = &cobra.Command{
	Use:   "renew <TASK-n>",
	Short: "Keep a task you took with next: the lease starts again",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		who, _ := cmd.Flags().GetString("as")
		lease, _ := cmd.Flags().GetDuration("lease")
		who = firstNonEmpty(strings.TrimSpace(who), peers.Me())
		t, err := watch.RenewTask(dir, args[0], who, lease, time.Now())
		taskChanged(dir, t, err, "is "+who+"'s until "+t.LeaseUntil.Local().Format("15:04"))
	},
}

var agentTaskEditCmd = &cobra.Command{
	Use:   "edit <TASK-N>",
	Short: "Change a task's title, description or workspace",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		title, _ := cmd.Flags().GetString("title")
		body, _ := cmd.Flags().GetString("body")
		ws, _ := cmd.Flags().GetString("workspace")
		if ws = strings.TrimSpace(ws); ws != "" {
			if _, err := workspaceRoot(ws); err != nil {
				exitWithError("agent_task", fmt.Errorf("no such workspace: %s", ws), 2)
			}
		}
		t, err := watch.LoadTasks(dir).Edit(args[0], title, body, ws, time.Now())
		if err != nil {
			exitWithError("agent_task", err, 2)
		}
		if utils.JSONOutput {
			utils.PrintJSON(map[string]any{"ref": t.Ref(), "task": t})
			return
		}
		fmt.Printf("%s: %s\n", t.Ref(), t.Title)
	},
}

var agentTaskRmCmd = &cobra.Command{
	Use:   "rm <TASK-N>",
	Short: "Take a task off the board for good",
	Args:  cobra.ExactArgs(1),
	Run: func(_ *cobra.Command, args []string) {
		dir := mustAgentDir()
		t, err := watch.LoadTasks(dir).Remove(args[0])
		if err != nil {
			exitWithError("agent_task", err, 2)
		}
		_ = watch.LoadState(dir).Ignore(t.Key())
		if utils.JSONOutput {
			utils.PrintJSON(map[string]any{"ref": t.Ref(), "removed": true})
			return
		}
		fmt.Printf("%s removed\n", t.Ref())
	},
}

func moveTask(arg, column string) {
	dir := mustAgentDir()
	t, err := watch.LoadTasks(dir).Move(arg, column, time.Now())
	if err != nil {
		exitWithError("agent_task", err, 2)
	}
	nudgeDaemon(dir)
	if utils.JSONOutput {
		utils.PrintJSON(map[string]any{"ref": t.Ref(), "state": t.State})
		return
	}
	fmt.Printf("%s → %s\n", t.Ref(), t.State)
}

func nudgeDaemon(dir string) {
	info, err := daemon.ReadInfo(dir)
	if err != nil || info == nil {
		return
	}
	daemon.Nudge(info)
}

func workspaceIDForDir(agentD, cwd string) string {
	registry, err := workspace.Load(agentRegistryPath(agentD))
	if err != nil {
		return ""
	}
	for _, ws := range registry.Workspaces {
		if underRoot(cwd, ws.AbsPath) {
			return ws.ID
		}
	}
	return ""
}

// addTaskOnPeer puts a task on another machine's board: the workspace is there,
// and so is the run. The peer checks the workspace and whether it can run.
func addTaskOnPeer(ctx context.Context, dir, name, title, body, ws string, run bool) (string, error) {
	return sendTaskToPeer(ctx, dir, peerTask{Peer: name, Title: title, Body: body, Workspace: ws, Run: run})
}

type peerTask struct {
	Peer      string
	Title     string
	Body      string
	Workspace string
	Run       bool
	Comments  []watch.TaskComment
}

func sendTaskToPeer(ctx context.Context, dir string, task peerTask) (string, error) {
	name, title, body, ws, run, comments := task.Peer, task.Title, task.Body, task.Workspace, task.Run, task.Comments
	store, err := peers.Load(peers.Path(dir))
	if err != nil {
		return "", err
	}
	peer, ok := store.Find(name)
	if !ok {
		return "", fmt.Errorf("no peer %q: corgi agent peers lists them, corgi agent peers join adds one", name)
	}
	if ws == "" {
		return "", fmt.Errorf("--on needs --workspace: the name it has on %s", name)
	}
	var out struct {
		Ref string `json:"ref"`
	}
	client := peers.NewClient(peer)
	client.HTTP = &http.Client{Timeout: 30 * time.Second}
	err = client.Call(ctx, "/launch/task", map[string]any{"title": title, "body": body, "workspace": ws, "run": run, "comments": comments}, &out)
	return out.Ref, err
}

// taskSendRefusal says why this task cannot leave: it is over, or a run has it.
func taskSendRefusal(dir string, t watch.Task) string {
	switch {
	case t.State == "Done" || t.State == "Canceled":
		return t.Ref() + " is " + t.State + ": nothing to send"
	case t.State == "Doing":
		return t.Ref() + " is running here: send it when the run is over"
	case t.MovedTo != "":
		return t.Ref() + " already moved to " + t.MovedTo
	case t.Workspace == "":
		return t.Ref() + " names no workspace: corgi agent task edit it first"
	}
	for _, p := range watch.LoadPlans(dir).All() {
		for _, id := range p.TaskIDs() {
			if id == t.ID {
				return t.Ref() + " is part of " + p.Ref() + ": a plan runs on one machine"
			}
		}
	}
	return ""
}

var agentTaskSendCmd = &cobra.Command{
	Use:   "send <TASK-n> --to <peer>",
	Short: "Move a task to another machine, thread and all",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		to, _ := cmd.Flags().GetString("to")
		run, _ := cmd.Flags().GetBool("run")
		tasks := watch.LoadTasks(dir)
		t, ok := tasks.Find(args[0])
		if !ok {
			exitWithError("agent_task", fmt.Errorf("no task %s", args[0]), 2)
		}
		if why := taskSendRefusal(dir, t); why != "" {
			exitWithError("agent_task", fmt.Errorf("%s", why), 2)
		}
		ref, err := sendTaskToPeer(context.Background(), dir, peerTask{Peer: to, Title: t.Title, Body: t.Body, Workspace: t.Workspace, Run: run || t.WantsRun(), Comments: t.Comments})
		if err != nil {
			exitWithError("agent_task", err, 1)
		}
		_, _ = tasks.MoveAway(t.ID, t.CreatedAt, to+" as "+ref, time.Now())
		nudgePlans(dir)
		if utils.JSONOutput {
			utils.PrintJSON(map[string]any{"from": t.Ref(), "to": to, "ref": ref})
			return
		}
		fmt.Printf("%s moved to %s as %s\n", t.Ref(), to, ref)
	},
}

var agentTaskCommentCmd = &cobra.Command{
	Use:   "comment <TASK-n> <text>",
	Short: "Say something on a task; where the workspace runs fixes, a run picks it up",
	Args:  cobra.MinimumNArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		by, _ := cmd.Flags().GetString("by")
		t, err := watch.LoadTasks(dir).Comment(args[0], by, strings.Join(args[1:], " "), time.Now())
		if err != nil {
			exitWithError("agent_task", err, 2)
		}
		nudgePlans(dir)
		if utils.JSONOutput {
			utils.PrintJSON(map[string]any{"ref": t.Ref(), "comments": t.Comments})
			return
		}
		fmt.Printf("%s: %d comment(s)\n", t.Ref(), len(t.Comments))
	},
}

func taskChanged(dir string, t watch.Task, err error, said string) {
	if err != nil {
		exitWithError("agent_task", err, 2)
	}
	nudgePlans(dir)
	if utils.JSONOutput {
		utils.PrintJSON(map[string]any{"ref": t.Ref(), "task": t, "links": t.LinkRows()})
		return
	}
	fmt.Printf("%s %s\n", t.Ref(), said)
}

var agentTaskLinkCmd = &cobra.Command{
	Use:   "link <TASK-n> <url>...",
	Short: "Tie a task to a Jira or Linear ticket, a GitHub or GitLab pull request, or any page",
	Args:  cobra.MinimumNArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		tasks, now := watch.LoadTasks(dir), time.Now()
		if rm, _ := cmd.Flags().GetBool("rm"); rm {
			var t watch.Task
			var err error
			for _, link := range args[1:] {
				if t, err = tasks.Unlink(args[0], link, now); err != nil {
					break
				}
			}
			taskChanged(dir, t, err, fmt.Sprintf("holds %d link(s)", len(t.Links)))
			return
		}
		t, err := tasks.Link(args[0], args[1:], now)
		taskChanged(dir, t, err, fmt.Sprintf("holds %d link(s)", len(t.Links)))
	},
}

var agentTaskClaimCmd = &cobra.Command{
	Use:   "claim <TASK-n>",
	Short: "Say a task is yours, so no other person or agent starts it",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		who, _ := cmd.Flags().GetString("as")
		force, _ := cmd.Flags().GetBool("force")
		if who = strings.TrimSpace(who); who == "" {
			who = peers.Me()
		}
		t, err := watch.LoadTasks(dir).Claim(args[0], who, force, time.Now())
		taskChanged(dir, t, err, "is "+who+"'s")
	},
}

var agentTaskReleaseCmd = &cobra.Command{
	Use:   "release <TASK-n>",
	Short: "Give a claimed task back to the board",
	Args:  cobra.ExactArgs(1),
	Run: func(_ *cobra.Command, args []string) {
		dir := mustAgentDir()
		t, err := watch.LoadTasks(dir).Release(args[0], time.Now())
		taskChanged(dir, t, err, "is free")
	},
}

var agentTaskSetCmd = &cobra.Command{
	Use:   "set <TASK-n>",
	Short: "Give a task a priority, a due date, or the tasks it waits for",
	Args:  cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		tasks, now := watch.LoadTasks(dir), time.Now()
		t, ok := tasks.Find(args[0])
		if !ok {
			exitWithError("agent_task", fmt.Errorf("no task %s", args[0]), 2)
		}
		var err error
		if cmd.Flags().Changed("priority") {
			priority, _ := cmd.Flags().GetString("priority")
			if t, err = tasks.SetPriority(args[0], priority, now); err != nil {
				exitWithError("agent_task", err, 2)
			}
		}
		if cmd.Flags().Changed("due") {
			due, _ := cmd.Flags().GetString("due")
			if t, err = tasks.SetDue(args[0], due, now); err != nil {
				exitWithError("agent_task", err, 2)
			}
		}
		if cmd.Flags().Changed("blocked-by") {
			blockers, _ := cmd.Flags().GetStringSlice("blocked-by")
			if t, err = tasks.SetBlockedBy(args[0], blockers, now); err != nil {
				exitWithError("agent_task", err, 2)
			}
		}
		taskChanged(dir, t, nil, taskPlanWords(tasks, t))
	},
}

func taskPlanWords(tasks *watch.TaskLog, t watch.Task) string {
	words := []string{}
	if t.Priority != "" {
		words = append(words, t.Priority)
	}
	if t.Due != "" {
		words = append(words, "due "+t.Due)
	}
	if t.Owner != "" {
		words = append(words, "@"+t.Owner)
	}
	if t.Triage {
		words = append(words, "triage")
	}
	if t.Cycle != "" {
		words = append(words, t.Cycle)
	}
	if open := tasks.OpenBlockers(t); len(open) > 0 {
		words = append(words, "waits for "+strings.Join(open, ", "))
	}
	for _, link := range t.LinkRows() {
		words = append(words, link.Label)
	}
	return strings.Join(words, " · ")
}

func init() {
	agentTaskCommentCmd.Flags().String("by", "you", "who is saying it")
	agentTaskSendCmd.Flags().String("to", "", "the peer to move it to (corgi agent peers lists them)")
	agentTaskSendCmd.Flags().Bool("run", false, "start it there, unattended, even if it was not waiting for a run")
	_ = agentTaskSendCmd.MarkFlagRequired("to")
	agentTaskAddCmd.Flags().Bool("triage", false, "let it wait for your yes first (corgi agent task triage); nothing starts on it until accepted")
	agentTaskAddCmd.Flags().Bool("run", false, "start it now, unattended, where the workspace runs fixes (corgi agent level 3)")
	agentTaskAddCmd.Flags().String("on", "", "put it on this peer's board: another laptop or a server (corgi agent peers)")
	agentTaskAddCmd.Flags().String("body", "", "the description: what to do and how you will know it is done (- reads stdin)")
	agentTaskAddCmd.Flags().String("from", "", "what it was made from - a mail id, a message link, a page link; a second add from the same one adds nothing")
	agentTaskAddCmd.Flags().String("workspace", "", "the workspace the task is for (default: the one this folder is in)")
	agentTaskEditCmd.Flags().String("title", "", "a new title")
	agentTaskEditCmd.Flags().String("body", "", "a new description")
	agentTaskEditCmd.Flags().String("workspace", "", "a new workspace")
	agentTaskListCmd.Flags().Bool("all", false, "finished ones too")
	agentTaskLinkCmd.Flags().Bool("rm", false, "take these links off instead")
	agentTaskClaimCmd.Flags().String("as", "", "the name to claim it under (default: this machine's name)")
	agentTaskClaimCmd.Flags().Bool("force", false, "take it even when someone else holds it")
	agentTaskSetCmd.Flags().String("priority", "", "urgent, high, medium, low or none; the highest starts first")
	agentTaskSetCmd.Flags().String("due", "", "the day it is due, like 2026-12-01, or none")
	agentTaskSetCmd.Flags().StringSlice("blocked-by", nil, "tasks that must finish first (TASK-3,TASK-4); empty clears it")
	agentTaskDoneCmd.Flags().String("as", "", "Who writes the result (default: agent)")
	agentTaskNextCmd.Flags().String("as", "", "The agent's name the task is claimed under (default: this machine's name)")
	agentTaskNextCmd.Flags().StringArray("tag", nil, "Only tasks with this tag, repeatable")
	agentTaskNextCmd.Flags().String("workspace", "", "Only tasks for this workspace")
	agentTaskNextCmd.Flags().Duration("lease", watch.DefaultTaskLease, "How long the task is yours before it is ready for another")
	agentTaskNextCmd.Flags().Duration("wait", 0, "With nothing ready, wait this long for a task: 10m")
	agentTaskRenewCmd.Flags().String("as", "", "The name the task was taken under (default: this machine's name)")
	agentTaskRenewCmd.Flags().Duration("lease", watch.DefaultTaskLease, "The new lease, from now")
	agentTaskCmd.AddCommand(agentTaskNextCmd, agentTaskRenewCmd)
	agentTaskCmd.AddCommand(agentTaskLinkCmd, agentTaskClaimCmd, agentTaskReleaseCmd, agentTaskSetCmd)
	agentTaskCmd.AddCommand(agentTaskCommentCmd, agentTaskSendCmd, agentTaskAddCmd, agentTaskListCmd, agentTaskMoveCmd, agentTaskDoneCmd, agentTaskEditCmd, agentTaskRmCmd)
	agentCmd.AddCommand(agentTaskCmd)
}
