package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"andriiklymiuk/corgi/utils"
	"andriiklymiuk/corgi/utils/agent/brief"
	"andriiklymiuk/corgi/utils/agent/command"
	"andriiklymiuk/corgi/utils/agent/config"
	"andriiklymiuk/corgi/utils/agent/daemon"
	"andriiklymiuk/corgi/utils/agent/harness"
	"andriiklymiuk/corgi/utils/agent/push"
	"andriiklymiuk/corgi/utils/agent/sendgate"
	"andriiklymiuk/corgi/utils/agent/sessions"
	"andriiklymiuk/corgi/utils/agent/supervisor"
	"andriiklymiuk/corgi/utils/agent/usage"
	"andriiklymiuk/corgi/utils/agent/watch"
	"andriiklymiuk/corgi/utils/agent/workspace"
	"andriiklymiuk/corgi/utils/art"

	"github.com/spf13/cobra"
)

var agentCmd = &cobra.Command{
	PersistentPreRun: func(cmd *cobra.Command, _ []string) {
		applyGlobalFlags(cmd)
		warnStrandedAgentData()
	},
	Use:     "agent",
	Aliases: []string{"agents"},
	Short:   "Keep Claude Code Remote Control running for your corgi workspaces",
	Long: `Agent mode makes this machine an always-on, multi-repo Remote Control host.

Remote Control already gives you a phone-driven Claude Code session on your own
machine. Two things stop it being always-on: the local process must keep
running, and it exits after roughly ten minutes awake without network.

corgi agent supervises it - restarting after a network timeout, holding a wake
lock so the machine does not sleep mid-session, and running one per workspace
under that workspace's own Claude config directory.

Getting started:
  corgi agent init      # in a stack, once
  corgi agent install   # start at login
  corgi agent status    # what is running, and under which account`,
}

func agentDir() (string, error) {
	base, err := utils.NativeDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "agent"), nil
}

var legacyAgentWarnOnce sync.Once

func warnStrandedAgentData() {
	legacyAgentWarnOnce.Do(func() {
		newDir, err := agentDir()
		if err != nil {
			return
		}
		if _, err := os.Stat(newDir); err == nil {
			return
		}
		legacyBase, err := utils.CorgiDataDir()
		if err != nil {
			return
		}
		legacy := filepath.Join(legacyBase, "agent")
		if legacy == newDir {
			return
		}
		if info, statErr := os.Stat(legacy); statErr != nil || !info.IsDir() {
			return
		}
		utils.Infof("corgi: agent data now lives at %s (was %s).\n"+
			"The old setup is not carried over - re-run `corgi agent init` and re-pair your devices.\n",
			newDir, legacy)
	})
}

func agentUserConfigPath(dir string) string { return filepath.Join(dir, "config.yml") }
func agentRegistryPath(dir string) string   { return filepath.Join(dir, "registry.json") }

var agentServeCmd = &cobra.Command{
	Use:   "serve",
	Short: "Supervise Remote Control for every enabled workspace",
	Run:   runAgentServe,
}

func runAgentServe(cmd *cobra.Command, _ []string) {
	utils.NonInteractive = true
	dir, err := agentDir()
	if err != nil {
		exitWithError("agent_data_dir", err, 1)
	}
	foreground, _ := cmd.Flags().GetBool("foreground")
	refuseSecondDaemon(dir)
	configs, err := loadSpawnConfigs(dir, foreground)
	if err != nil {
		exitWithError("agent_config", err, 1)
	}
	d := daemon.New(APP_VERSION, dir)
	d.CaptureBrief = captureWorkspaceBrief
	d.Sessions.Resolve = workspaceResolver(dir)
	d.Sessions.ProfileFor = profileResolver(dir)
	d.Sessions.PullFor = pullResolver(dir)
	user, uerr := config.LoadUser(agentUserConfigPath(dir))
	if uerr != nil {
		user = nil
	}
	if user != nil {
		applyUserToDaemon(d, dir, user)
	}
	d.AccountDirs = func() []string { return accountDirs(dir) }
	d.ResolveWorkspace = remoteResolver(dir, foreground)
	if specs, werr := loadWatchSpecs(dir); werr == nil {
		d.Watches = specs
	} else {
		utils.Infof("agent: watch config: %v\n", werr)
	}
	wireTrackers(d, dir)
	wirePush(d, dir)
	wireNotify(d)
	if user != nil && user.NotifyUrl != "" {
		addWebhookNotify(d, user.NotifyUrl)
	}
	printStartupDiagnostics(configs)
	serveDaemon(d, dir, user, configs)
}

func refuseSecondDaemon(dir string) {
	if info, err := daemon.ReadInfo(dir); err == nil && info != nil {
		exitWithError("agent_already_running",
			fmt.Errorf("corgi agent is already running (pid %d) - `corgi agent stop` first", info.PID), 1)
	}
	if strays := otherServers(os.Getpid()); len(strays) > 0 {
		exitWithError("agent_already_running",
			fmt.Errorf("corgi agent is already running (pid %d) without its record - `corgi agent restart` replaces it", strays[0]), 1)
	}
}

func applyUserToDaemon(d *daemon.Daemon, dir string, user *config.UserConfig) {
	if strings.TrimSpace(user.DigestAt) != "" {
		d.DigestAt = strings.TrimSpace(user.DigestAt)
		d.Digest = func(now time.Time) string { return digestText(dir, now) }
	}
	d.AutoContinue = user.AutoContinue
	d.Lid = strings.TrimSpace(user.Lid)
	d.HeatPause = user.Heat
	daemon.SetHandoff(user.Handoff)
	d.Hotspot = strings.TrimSpace(user.Hotspot)
	d.LearnHotspot = func(ssid string) {
		_ = writeUserConfigLine(agentUserConfigPath(dir), hotspotLine, "hotspot: "+strconv.Quote(ssid))
	}
	d.HotspotBudget = hotspotBudgetOf(user.HotspotBudget)
	d.Sessions.AutoContinue = user.AutoContinue
	supervisor.KeepDisplay = user.KeepDisplay
	d.SessionCap = user.SessionCap
	d.PulseURL = user.PulseUrl
	if user.TrackSlots > 0 {
		d.Sessions.Resize(user.TrackSlots)
	}
}

func accountDirs(dir string) []string {
	profiles, err := loadProfiles(dir)
	if err != nil {
		return nil
	}
	var dirs []string
	for _, name := range sortedProfileNames(profiles) {
		if cfg := strings.TrimSpace(profiles[name].ConfigDir); cfg != "" {
			dirs = append(dirs, expandTilde(cfg))
		}
	}
	return dirs
}

func postToChat(ctx context.Context, dir, workspaceID string, target watch.SlackTarget, text, emoji string) error {
	poster := watch.NewSlackPoster(watch.LoadSecretsFor(dir, workspaceID))
	poster.Team = watch.LoadState(dir).SourceIdentity("slack", "team")
	poster.Gate = sendgate.For(dir)
	if strings.TrimSpace(text) != "" {
		if _, err := poster.Post(ctx, target, text); err != nil {
			return err
		}
	}
	if strings.TrimSpace(emoji) != "" {
		return poster.React(ctx, target, emoji)
	}
	return nil
}

func wireTrackers(d *daemon.Daemon, dir string) {
	d.Pickup = func(workspaceID string, e watch.Event) { markPickedUp(d.Dir, []watch.Event{e}) }
	d.ClaimTicket = func(workspaceID string, e watch.Event) (bool, string, error) {
		return claimTicket(d.Dir, workspaceID, e)
	}
	d.Isolate = isolateFixWorktrees
	d.IsolateRepos = isolateFixWorktreesIn
	d.IsolateStacked = isolateFixWorktreesStacked
	d.RunStack = runStackNote
	d.ReleaseStack = releaseRunStack
	d.Reconcile = reconcileBoard(dir)
	d.Carry = autoCarry(dir)
	d.Chat = func(ctx context.Context, workspaceID string, target watch.SlackTarget, text, emoji string) error {
		return postToChat(ctx, dir, workspaceID, target, text, emoji)
	}
	d.PilotStep = func(ctx context.Context, _, link string) { pilotStepFor(ctx, dir, link) }
	d.MergePull = func(ctx context.Context, workspaceID, link string) error {
		return watch.MergePR(ctx, watch.LoadSecretsFor(dir, workspaceID), link)
	}
	d.ArmPull = func(ctx context.Context, workspaceID, link string) (string, error) {
		return watch.NewForge(watch.LoadSecretsFor(dir, workspaceID)).ArmMerge(ctx, link)
	}
	d.PullChanges = func(ctx context.Context, workspaceID, link string) (watch.PullChanges, error) {
		return watch.FetchPullChanges(ctx, watch.LoadSecretsFor(dir, workspaceID), link)
	}
	d.ReadyPull = func(ctx context.Context, workspaceID, link string) error {
		return watch.ReadyPR(ctx, watch.LoadSecretsFor(dir, workspaceID), link)
	}
	d.JudgeScenarios = func(ctx context.Context, workspaceID, checkout, ref string) (int, int, error) {
		return judgeCheckout(ctx, dir, workspaceID, checkout, ref)
	}
	d.MoveTicket = func(ctx context.Context, workspaceID, ref, status string) error {
		w, _, err := watchWriter(dir, workspaceID)
		if err != nil {
			return err
		}
		return w.Move(ctx, ref, status)
	}
	d.RerunCI = func(ctx context.Context, workspaceID, repo string, since time.Time) (watch.Rerun, error) {
		return rerunRedBuildOn(ctx, dir, watch.LoadSecretsFor(dir, workspaceID), repo, since)
	}
	d.Policy = func(s sessions.Session) daemon.Policy { return policyFor(dir, s.Cwd) }
	d.Workpad = func(workspaceID, ref, section, text string) { writeWorkpad(d.Dir, workspaceID, ref, section, text) }
	d.Delivered = func(workspaceID string, e watch.Event, prs []string) { markDelivered(d.Dir, workspaceID, e, prs) }
}

func wirePush(d *daemon.Daemon, dir string) {
	pushStore := push.Load(dir)
	d.Push = func(m push.Message) {
		err := pushStore.Send(context.Background(), m)
		switch {
		case err == nil:
		case watch.IsNetworkError(err):
			d.HoldPush(m)
			utils.Infof("agent: push held until the link is back: %s\n", m.Title)
		default:
			utils.Infof("agent: push: %v\n", err)
		}
	}
}

func wireNotify(d *daemon.Daemon) {
	d.LinkFor = func(workspaceID string) string {
		if url := d.SessionURLFor(workspaceID); url != "" {
			return url
		}
		return launcherURL()
	}
	d.RunLink = runLinkFor(d.Dir)
	d.NotifyWithLink = func(title, body, link string) {
		utils.NotifyWithLink(title, body, preferLocalLink(link))
	}
	d.NotifyFocus = func(title, body, sessionID, link string) {
		utils.NotifyWithCommand(title, body, focusCommand(sessionID), preferLocalLink(link))
	}
}

func addWebhookNotify(d *daemon.Daemon, url string) {
	hook := webhookNotifier(url, nil)
	linked := webhookLinkNotifier(url, nil)
	if hook == nil || linked == nil {
		utils.Infof("⚠ notifyUrl %q is not a usable http(s) URL - webhook notifications are off\n", url)
		return
	}
	d.NotifyHere = d.Notify
	if n := combinedNotifier(d.Notify, hook); n != nil {
		d.Notify = n
	}
	retractable := webhookRetractableNotifier(url, nil)
	d.NotifyAway = func(title, body, link string) func() {
		if link == "" {
			link = launcherURL()
		}
		return retractable(title, body, link)
	}
}

func serveDaemon(d *daemon.Daemon, dir string, user *config.UserConfig, configs []supervisor.SpawnConfig) {
	d.AwakePolicy = awakePolicy(dir)
	if hold, _ := d.AwakePolicy(); hold && !supervisor.Supported() {
		utils.Infof("⚠ stayAwake is set but no wake lock exists on %s\n", runtime.GOOS)
	}
	letTheLidClose(dir, d.AwakePolicy)
	defer undoLidClose(dir)
	restoreUpAtLogin(dir)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if supervisor.Supported() {
		d.Awake = supervisor.NewWakeLock(supervisor.WakeLockAlways)
		go d.HoldAwakeWhileWorking(ctx, d.Awake)
	}
	telegramDone := make(<-chan struct{})
	if user != nil {
		telegramDone = startTelegramControl(ctx, user.NotifyUrl, dir)
	}
	runErr := d.Run(ctx, configs)
	select {
	case <-telegramDone:
	case <-time.After(3 * time.Second):
	}
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		exitWithError("agent_serve", runErr, 1)
	}
	utils.Info(art.BlueColor, "corgi agent stopped", art.WhiteColor)
}

// The policy is read from the file each tick, so awake on/off and --for
// need no restart.
func laptopLine(l *daemon.Laptop) string {
	if l == nil {
		return ""
	}
	var parts []string
	if l.Known {
		parts = append(parts, l.Words())
		if l.Battery >= 0 {
			parts = append(parts, fmt.Sprintf("battery %d%% (%s)", l.Battery, powerWords(l.Charging)))
		}
	}
	if l.Lid != "" {
		parts = append(parts, "lid "+l.Lid)
	}
	switch l.Network {
	case "hotspot":
		parts = append(parts, "on the hotspot "+l.Hotspot)
	case "offline":
		parts = append(parts, "offline")
	}
	if l.Paused > 0 {
		parts = append(parts, fmt.Sprintf("%d session(s) paused for heat", l.Paused))
	}
	if len(parts) == 0 {
		return ""
	}
	return "laptop: " + strings.Join(parts, " · ")
}

func awakePolicy(dir string) func() (bool, bool) {
	path := agentUserConfigPath(dir)
	return func() (bool, bool) {
		user, err := config.LoadUser(path)
		if err != nil || user == nil {
			return false, false
		}
		return user.AwakeHeld(time.Now())
	}
}

func hotspotBudgetOf(raw string) uint64 {
	if strings.TrimSpace(raw) == "" {
		return daemon.DefaultHotspotBudget
	}
	n, err := daemon.ParseSize(raw)
	if err != nil {
		return daemon.DefaultHotspotBudget
	}
	return n
}

// With the sudoers rule in place a daemon that holds the machine awake also
// lets the lid close, and gives that back when it stops.
func letTheLidClose(dir string, policy func() (bool, bool)) {
	if hold, _ := policy(); !hold || !supervisor.PmsetAllowed() {
		return
	}
	if err := supervisor.DisableSleep(dir, true); err != nil {
		utils.Infof("agent: lid: %v\n", err)
		return
	}
	utils.Info("agent: closing the lid does not sleep the machine while this daemon runs")
}

func undoLidClose(dir string) {
	if !supervisor.PmsetAllowed() {
		return
	}
	_ = supervisor.DisableSleep(dir, false)
	_ = supervisor.LowPowerMode(dir, false)
}

func loadSpawnConfigs(dir string, foreground bool) ([]supervisor.SpawnConfig, error) {
	registry, err := workspace.Load(agentRegistryPath(dir))
	if err != nil {
		return nil, err
	}
	user, err := config.LoadUser(agentUserConfigPath(dir))
	if err != nil {
		return nil, err
	}

	registry.Reconcile(dirIsWorkspace)

	var out []supervisor.SpawnConfig
	for _, w := range registry.Sorted() {
		if cfg, ok := spawnConfigForWorkspace(w, user, foreground); ok {
			cfg.Origin = supervisor.OriginAutostart
			out = append(out, cfg)
		}
	}
	return out, nil
}

func remoteResolver(dir string, foreground bool) func(id, profile, name string) (supervisor.SpawnConfig, error) {
	return func(id, profile, name string) (supervisor.SpawnConfig, error) {
		registry, err := workspace.Load(agentRegistryPath(dir))
		if err != nil {
			return supervisor.SpawnConfig{}, err
		}
		registry.Reconcile(dirIsWorkspace)
		w, ok := registry.Find(id)
		if !ok {
			return supervisor.SpawnConfig{}, fmt.Errorf("no workspace called %q in the registry - run `corgi agent scan` on the laptop", id)
		}
		if w.Status != workspace.StatusOK {
			return supervisor.SpawnConfig{}, fmt.Errorf("workspace %s is %s - fix the path with `corgi agent workspaces relocate`", w.ID, w.Status)
		}
		user, err := config.LoadUser(agentUserConfigPath(dir))
		if err != nil {
			return supervisor.SpawnConfig{}, err
		}
		repo, err := config.LoadRepo(w.AbsPath)
		if err != nil {
			return supervisor.SpawnConfig{}, err
		}
		resolved := config.Resolve(w.ID, repo, user)
		if resolved.Sensitive {
			return supervisor.SpawnConfig{}, fmt.Errorf("workspace %s is marked sensitive - remote session start is refused (start it on the laptop, or unset sensitive in .corgi/agent.yml)", w.ID)
		}
		resolved, err = config.ApplyProfile(resolved, user, profile)
		if err != nil {
			return supervisor.SpawnConfig{}, err
		}
		cfg := spawnConfigFrom(w, resolved, profile, foreground)
		cfg.WaitOutLimits = user.AutoContinue
		cfg.Origin = supervisor.OriginRemote
		cfg.Profile = profile
		if n := sanitizeSessionName(name); n != "" {
			cfg.Name = n
		}
		return cfg, nil
	}
}

func sanitizeSessionName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r >= 32 && r < 127 {
			b.WriteRune(r)
		}
	}
	out := strings.TrimSpace(b.String())
	out = strings.TrimLeft(out, "-")
	out = strings.TrimSpace(out)
	if len(out) > 60 {
		out = strings.TrimSpace(out[:60])
	}
	return out
}

func spawnConfigForWorkspace(w workspace.Workspace, user *config.UserConfig, foreground bool) (supervisor.SpawnConfig, bool) {
	if w.Status != workspace.StatusOK {
		utils.Infof("agent: skipping %s (%s)\n", w.ID, w.Status)
		return supervisor.SpawnConfig{}, false
	}
	repo, err := config.LoadRepo(w.AbsPath)
	if err != nil {
		utils.Infof("agent: skipping %s: %v\n", w.ID, err)
		return supervisor.SpawnConfig{}, false
	}
	resolved := config.Resolve(w.ID, repo, user)
	if !resolved.AutostartEnabled() {
		utils.Infof("agent: skipping %s (not enabled - run `corgi agent init` there, or set autostart: true)\n", w.ID)
		return supervisor.SpawnConfig{}, false
	}
	cfg := spawnConfigFrom(w, resolved, "", foreground)
	cfg.WaitOutLimits = user != nil && user.AutoContinue
	if kind, err := supervisor.KindFor(cfg); err == nil && kind.BuildsArgvFromSettings {
		cfg.DeviceOnly = !resolved.AutostartSessionEnabled()
	}
	return cfg, true
}

func spawnConfigFrom(w workspace.Workspace, r config.Resolved, profile string, foreground bool) supervisor.SpawnConfig {
	cfg := supervisor.SpawnConfig{
		WorkspaceID:       r.ID,
		Dir:               w.AbsPath,
		Kind:              r.Kind,
		Bin:               r.Bin,
		Args:              r.Args,
		ConfigDirEnv:      r.ConfigDirEnv,
		CredentialEnv:     r.CredentialEnv,
		Spawn:             r.Spawn,
		Capacity:          r.Capacity,
		PermissionMode:    r.PermissionMode,
		ConfigDir:         r.ConfigDir,
		InheritAPIKey:     r.InheritAPIKey,
		InheritOAuthToken: r.InheritOAuthToken,
		SkipPermissions:   r.DangerouslySkipPermissions,
		WakeLock:          supervisor.WakeLockMode(r.WakeLock),
		MirrorOutput:      foreground,
	}
	kind, err := supervisor.KindFor(cfg)
	if err != nil {
		return cfg
	}
	if kind.BuildsArgvFromSettings {
		cfg.Name = defaultSessionName(r.ID, w.AbsPath, profile, time.Now())
	}
	if kind.SessionPrefixEnv != "" {
		cfg.SessionNamePrefix = sessionNamePrefix(r.ID, profile)
	}
	if cfg.Spawn == "" && kind.SupportsSpawn {
		cfg.Spawn = "worktree"
	}
	return cfg
}

func dirHasComposeFile(dir string) bool {
	if dir == "" {
		return false
	}
	for _, name := range []string{"corgi-compose.yml", "corgi-compose.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func dirIsWorkspace(dir string) bool {
	if dirHasComposeFile(dir) {
		return true
	}
	if dir == "" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

func printStartupDiagnostics(configs []supervisor.SpawnConfig) {
	env := os.Environ()
	for _, c := range configs {
		configDir := c.ConfigDir
		if configDir == "" {
			configDir = "<default>"
		}
		kind := c.Kind
		if kind == "" {
			kind = supervisor.DefaultKind
		}
		utils.Infof("agent: %-20s dir=%s kind=%s configDir=%s spawn=%s\n", c.WorkspaceID, c.Dir, kind, configDir, c.Spawn)
		if c.DeviceOnly {
			utils.Infof("agent: %-20s device only: no session is opened at start (autostartSession: true restores one)\n", c.WorkspaceID)
		}
		if stripped := supervisor.StrippedCredentials(c, env); len(stripped) > 0 {
			utils.Infof("agent: %-20s stripped from child env: %v\n", c.WorkspaceID, stripped)
		}
		if c.InheritAPIKey {
			utils.Infof("agent: %-20s WARNING inheriting ANTHROPIC_API_KEY - remote control refuses to start with one set\n", c.WorkspaceID)
		}
		if c.SkipPermissions {
			utils.Infof("agent: %-20s ⚠ permissions: SKIPPED - this session runs without the prompts you answer from your phone\n", c.WorkspaceID)
		}
	}
}

var agentStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show what agent mode is running, and under which account",
	Run:   runAgentStatus,
}

func runAgentStatus(_ *cobra.Command, _ []string) {
	dir, err := agentDir()
	if err != nil {
		exitWithError("agent_data_dir", err, 1)
	}
	status, err := daemon.ReadStatus(dir)
	if err != nil {
		exitWithError("agent_status", err, 1)
	}
	if status == nil {
		status = &daemon.Status{Running: false, WakeLockable: supervisor.Supported()}
	}

	if utils.JSONOutput {
		utils.PrintJSON(statusWithUsage(dir, status))
		return
	}

	if !status.Running {
		fmt.Println("corgi agent is not running. Start it with `corgi agent serve`, or `corgi agent install` to start at login.")
		warnStrayServers(0)
		return
	}

	fmt.Printf("corgi agent running (pid %d, version %s)\n", status.PID, status.Version)
	for _, line := range publicURLLines() {
		fmt.Println(line)
	}
	warnStrayServers(status.PID)
	if !status.WakeLockable {
		fmt.Println("wake lock: unsupported on this platform")
	}
	if risk := supervisor.CheckSleepRisk(); risk.AtRisk() {
		fmt.Printf("⚠ %s\n  fix: %s\n", risk.Reason, risk.Fix)
	}
	if line := laptopLine(status.Laptop); line != "" {
		fmt.Println(line)
	}
	for _, w := range status.Workspaces {
		printWorkspaceState(w)
	}
	printAccountLimits(statusWithUsage(dir, status).Accounts)
	for _, d := range status.Diagnostics {
		printWorkspaceDiagnostic(d)
	}
}

func printWorkspaceState(w supervisor.RunState) {
	fmt.Printf("  %-20s %-9s restarts=%d wakeLock=%v\n", w.WorkspaceID, workspaceState(w), w.Restarts, w.WakeLock)
	if w.LastReason != "" {
		fmt.Printf("  %-20s %s\n", "", w.LastReason)
	}
	if w.Running && w.DeviceOnly {
		fmt.Printf("  %-20s %s\n", "", deviceOnlyLine(w.SessionsThisRun))
	}
	if w.Note != "" {
		fmt.Printf("  %-20s note: %s\n", "", w.Note)
	}
	if w.Origin == supervisor.OriginRemote {
		label := "started remotely"
		if w.Profile != "" {
			label += " · profile " + w.Profile
		}
		fmt.Printf("  %-20s %s\n", "", label)
	}
	if w.SessionURL != "" {
		fmt.Printf("  %-20s %s\n", "", w.SessionURL)
	}
	if line := workspaceUsageLine(w.WorkspaceID); line != "" {
		fmt.Printf("  %-20s %s\n", "", line)
	}
}

type statusJSON struct {
	*daemon.Status
	Usage        []workspaceUsageJSON `json:"usage,omitempty"`
	Accounts     []accountJSON        `json:"accounts,omitempty"`
	DashboardURL string               `json:"dashboardUrl,omitempty"`
	ConnectorURL string               `json:"connectorUrl,omitempty"`
}

type accountJSON struct {
	Profile   string          `json:"profile"`
	ConfigDir string          `json:"configDir,omitempty"`
	Limits    *usage.Limits   `json:"limits,omitempty"`
	Forecast  *usage.Forecast `json:"forecast,omitempty"`
}

type workspaceUsageJSON struct {
	WorkspaceID string `json:"workspaceId"`
	Dir         string `json:"dir,omitempty"`
	ConfigDir   string `json:"configDir,omitempty"`
	TokensToday int64  `json:"tokensToday"`
	TokensWeek  int64  `json:"tokensWeek"`
}

func statusWithUsage(dir string, status *daemon.Status) statusJSON {
	out := statusJSON{Status: status}
	registry, _, err := agentRegistry()
	if err == nil {
		for _, ws := range registry.Sorted() {
			absPath, configDir, ok := workspaceSessionTarget(ws.ID, runningProfile(ws.ID))
			if !ok || absPath == "" {
				continue
			}
			rep := usage.ForDir(absPath, expandTilde(configDir), mungeClaudeProjectDir(absPath), time.Now())
			out.Usage = append(out.Usage, workspaceUsageJSON{
				WorkspaceID: ws.ID, Dir: absPath, ConfigDir: expandTilde(configDir),
				TokensToday: rep.Today.Total(), TokensWeek: rep.Week.Total(),
			})
		}
	}
	out.Accounts = accountLimits(out.Usage)
	out.DashboardURL = launcherURL()
	out.ConnectorURL = connectorURL()
	return out
}

func publicURLLines() []string {
	launcher := launcherURL()
	if launcher == "" {
		return []string{"  no public URL yet - corgi agent up opens the tunnel"}
	}
	return []string{
		"  launcher   " + launcher,
		"  connector  " + connectorURL() + "   add in Claude: Connect, or No sign-in + Authorization: Bearer <device token>",
	}
}

func accountLimits(usages []workspaceUsageJSON) []accountJSON {
	seen := map[string]bool{"": true}
	dirs := []string{""}
	for _, u := range usages {
		if !seen[u.ConfigDir] {
			seen[u.ConfigDir] = true
			dirs = append(dirs, u.ConfigDir)
		}
	}
	agentD, _ := agentDir()
	var out []accountJSON
	for _, d := range dirs {
		a := accountJSON{Profile: sessions.DefaultProfile(d), ConfigDir: d}
		if l, ok := usage.ReadLimits(d); ok {
			a.Limits = &l
			if agentD != "" {
				now := time.Now()
				a.Forecast = usage.ForecastFrom(usage.LoadSamples(usage.SamplesPath(agentD, a.Profile), now.Add(-24*time.Hour)), l, now)
			}
		}
		out = append(out, a)
	}
	return out
}

func printAccountLimits(accounts []accountJSON) {
	for _, a := range accounts {
		name := "~/.claude"
		if a.ConfigDir != "" {
			name = strings.Replace(a.ConfigDir, os.Getenv("HOME"), "~", 1)
		}
		if a.Limits == nil {
			fmt.Printf("  %-20s no usage snapshot yet - run /usage once in a session under it\n", name)
			continue
		}
		fmt.Printf("  %-20s 5h %d%% · resets %s · week %d%% · as of %s ago%s\n", name,
			a.Limits.FiveHour.Percent, a.Limits.FiveHour.ResetsAt.Local().Format("3:04pm"),
			a.Limits.SevenDay.Percent, agoText(time.Since(a.Limits.FetchedAt)), forecastSuffix(a.Forecast))
	}
}

func workspaceUsageLine(id string) string {
	absPath, configDir, ok := workspaceSessionTarget(id, runningProfile(id))
	if !ok || absPath == "" {
		return ""
	}
	rep := usage.ForDir(absPath, expandTilde(configDir), mungeClaudeProjectDir(absPath), time.Now())
	if rep.Week.Total() == 0 {
		return ""
	}
	return fmt.Sprintf("tokens %s today · %s this week", formatTokens(rep.Today.Total()), formatTokens(rep.Week.Total()))
}

func formatTokens(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.1fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%dk", n/1_000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

func workspaceState(w supervisor.RunState) string {
	switch {
	case w.Disabled:
		return "disabled"
	case w.Running && w.DeviceOnly && w.SessionsThisRun == 0:
		return "online"
	case w.Running:
		return "running"
	default:
		return "stopped"
	}
}

func deviceOnlyLine(sessions int) string {
	if sessions > 0 {
		return fmt.Sprintf("device · %d session(s) opened on demand", sessions)
	}
	return "device only · no session opened at start - create one from the Claude app's device list, or Start it from the launcher"
}

func printWorkspaceDiagnostic(d daemon.WorkspaceDiagnostic) {
	fmt.Printf("  %-20s bin=%s configDir=%s\n", d.WorkspaceID, d.Bin, d.ConfigDir)
	if len(d.Stripped) > 0 {
		fmt.Printf("  %-20s stripped: %v\n", "", d.Stripped)
	}
	if d.Warning != "" {
		fmt.Printf("  %-20s %s %s%s\n", "", art.RedColor, d.Warning, art.WhiteColor)
	}
}

var agentStopCmd = &cobra.Command{
	Use:   "stop",
	Short: "Stop the agent daemon",
	Run:   runAgentStop,
}

func runAgentStop(_ *cobra.Command, _ []string) {
	dir, err := agentDir()
	if err != nil {
		exitWithError("agent_data_dir", err, 1)
	}
	info, err := daemon.ReadInfo(dir)
	if err != nil {
		exitWithError("agent_stop", err, 1)
	}
	if info == nil {
		if stopStrayServers() == 0 {
			utils.Info("corgi agent is not running")
		}
		return
	}
	proc, err := os.FindProcess(info.PID)
	if err != nil {
		exitWithError("agent_stop", err, 1)
	}
	if err := proc.Signal(syscall.SIGTERM); err != nil {
		exitWithError("agent_stop", fmt.Errorf("could not stop pid %d: %w", info.PID, err), 1)
	}
	utils.Infof("stopping corgi agent (pid %d)\n", info.PID)

	if waitForDaemonExit(dir, 10*time.Second) {
		utils.Info("stopped")
	} else {
		killDaemon(proc)
		utils.Infof("did not stop in 10s - killed (pid %d)\n", info.PID)
	}
	stopStrayServers()
}

func killDaemon(p *os.Process) {
	_ = p.Signal(syscall.SIGKILL)
	for i := 0; i < 20 && p.Signal(syscall.Signal(0)) == nil; i++ {
		time.Sleep(100 * time.Millisecond)
	}
}

// Swapped in tests so they never signal the machine's real daemon.
var otherServers = daemon.OtherServers

func stopStrayServers() int {
	strays := otherServers(os.Getpid())
	for _, pid := range strays {
		if p, err := os.FindProcess(pid); err == nil && p.Signal(syscall.SIGTERM) == nil {
			utils.Infof("stopped a stray agent daemon (pid %d)\n", pid)
		}
	}
	if len(strays) > 0 {
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) && len(otherServers(os.Getpid())) > 0 {
			time.Sleep(150 * time.Millisecond)
		}
		for _, pid := range otherServers(os.Getpid()) {
			if p, err := os.FindProcess(pid); err == nil {
				killDaemon(p)
				utils.Infof("a stray did not stop in 10s - killed (pid %d)\n", pid)
			}
		}
	}
	return len(strays)
}

func warnStrayServers(recorded int) {
	var strays []string
	for _, pid := range otherServers(os.Getpid()) {
		if pid != recorded {
			strays = append(strays, strconv.Itoa(pid))
		}
	}
	if len(strays) > 0 {
		fmt.Printf("⚠ %d more corgi agent daemon(s) running without a record (pid %s) - `corgi agent restart` leaves one\n", len(strays), strings.Join(strays, ", "))
	}
}

func waitForDaemonExit(dir string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if info, err := daemon.ReadInfo(dir); err != nil || info == nil {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	info, err := daemon.ReadInfo(dir)
	return err != nil || info == nil
}

var agentWorkspacesCmd = &cobra.Command{
	Use:     "workspaces",
	Aliases: []string{"ws"},
	Short:   "List and manage the workspaces agent mode knows about",
	Run:     runAgentWorkspacesList,
}

var agentWorkspacesListCmd = &cobra.Command{
	Use:   "list",
	Short: "List registered workspaces",
	Run:   runAgentWorkspacesList,
}

func runAgentWorkspacesList(_ *cobra.Command, _ []string) {
	registry, path := mustLoadRegistry()
	registry.Reconcile(dirIsWorkspace)
	_ = workspace.Save(path, registry)

	user := loadUserConfigQuietly()
	if utils.JSONOutput {
		utils.PrintJSON(workspacesWithAgents(registry.Sorted(), user))
		return
	}
	if len(registry.Workspaces) == 0 {
		fmt.Println("No workspaces registered. Run `corgi agent init` in a stack, or `corgi agent scan <dir>`.")
		return
	}
	for _, w := range registry.Sorted() {
		fmt.Printf("%-20s %-12s %s\n", w.ID, w.Status, w.AbsPath)
		if len(w.Aliases) > 0 {
			fmt.Printf("%-20s also known as: %v\n", "", w.Aliases)
		}
		if line := workspaceSettingsLine(user, w.ID); line != "" {
			fmt.Printf("%-20s %s\n", "", line)
		}
	}
}

// workspacesWithAgents is the registry rows plus each one's agent order,
// when it is more than claude - the surfaces read the list as JSON.
func workspacesWithAgents(list []workspace.Workspace, user *config.UserConfig) []map[string]any {
	out := make([]map[string]any, 0, len(list))
	for _, w := range list {
		row := map[string]any{}
		if raw, err := json.Marshal(w); err == nil {
			_ = json.Unmarshal(raw, &row)
		}
		if user != nil {
			if order := config.Resolve(w.ID, nil, user).AgentOrder(); len(order) > 1 || order[0] != harness.Claude {
				row["agents"] = order
			}
		}
		out = append(out, row)
	}
	return out
}

func loadUserConfigQuietly() *config.UserConfig {
	dir, err := agentDir()
	if err != nil {
		return nil
	}
	user, err := config.LoadUser(agentUserConfigPath(dir))
	if err != nil {
		return nil
	}
	return user
}

// workspaceSettingsLine is what the user config says about a workspace,
// the parts a person checks: agents, account, permissions, autostart.
func workspaceSettingsLine(user *config.UserConfig, id string) string {
	if user == nil {
		return ""
	}
	resolved := config.Resolve(id, nil, user)
	parts := []string{agentsWord(resolved.AgentOrder())}
	for _, name := range resolved.AgentOrder() {
		if !harness.For(name, "").Installed() {
			parts = append(parts, name+" not installed")
		}
	}
	if resolved.ConfigDir != "" {
		parts = append(parts, "account "+filepath.Base(resolved.ConfigDir))
	}
	if resolved.DangerouslySkipPermissions {
		parts = append(parts, "permissions skipped")
	}
	if resolved.Autostart != nil && !*resolved.Autostart {
		parts = append(parts, "paused")
	}
	return strings.Join(parts, " · ")
}

var agentWorkspacesPauseCmd = &cobra.Command{
	Use:   "pause <id>",
	Short: "Stop supervising a workspace (autostart: false): no device at login, no restarts; it stays registered",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		if err := setWorkspaceAutostart(args[0], false); err != nil {
			return err
		}
		utils.Infof("%s paused - takes effect when the daemon restarts (corgi agent restart); `corgi agent workspaces resume %s` brings it back\n", args[0], args[0])
		return nil
	},
}

var agentWorkspacesResumeCmd = &cobra.Command{
	Use:   "resume <id>",
	Short: "Supervise a paused workspace again (autostart: true)",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		if err := setWorkspaceAutostart(args[0], true); err != nil {
			return err
		}
		utils.Infof("%s resumed\n", args[0])
		return nil
	},
}

var agentWorkspacesForgetCmd = &cobra.Command{
	Use:   "forget <id>",
	Short: "Remove a workspace from the registry",
	Args:  cobra.ExactArgs(1),
	Run: func(_ *cobra.Command, args []string) {
		registry, path := mustLoadRegistry()
		if !registry.Forget(args[0]) {
			exitWithError("agent_workspace_unknown", fmt.Errorf("no workspace called %q", args[0]), 1)
		}
		if err := workspace.Save(path, registry); err != nil {
			exitWithError("agent_registry_write", err, 1)
		}
		if dir, dirErr := agentDir(); dirErr == nil {
			_ = brief.Clear(dir, args[0])
		}
		utils.Infof("forgot %s\n", args[0])
	},
}

var agentWorkspacesRelocateCmd = &cobra.Command{
	Use:   "relocate <id> <path>",
	Short: "Point a workspace at a new directory",
	Args:  cobra.ExactArgs(2),
	Run: func(_ *cobra.Command, args []string) {
		registry, path := mustLoadRegistry()
		existing, ok := registry.Find(args[0])
		if !ok {
			exitWithError("agent_workspace_unknown", fmt.Errorf("no workspace called %q", args[0]), 1)
		}
		abs, err := filepath.Abs(args[1])
		if err != nil {
			exitWithError("agent_bad_path", err, 2)
		}
		existing.AbsPath = abs
		existing.Status = workspace.StatusOK
		registry.Upsert(existing)
		if err := workspace.Save(path, registry); err != nil {
			exitWithError("agent_registry_write", err, 1)
		}
		if dir, dirErr := agentDir(); dirErr == nil {
			_ = brief.Clear(dir, existing.ID)
		}
		utils.Infof("%s now points at %s\n", existing.ID, abs)
	},
}

var agentSessionCmd = &cobra.Command{
	Use:   "session",
	Short: "Start or stop a supervised session in a workspace, on demand",
}

var agentSessionStartCmd = &cobra.Command{
	Use:   "start <workspace>",
	Short: "Ask the running daemon to start a session in a workspace",
	Args:  cobra.MinimumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		profile, _ := cmd.Flags().GetString("profile")
		name, _ := cmd.Flags().GetString("name")
		enqueueSessionCommand(command.ActionStart, args, profile, name)
	},
}

var agentSessionStopCmd = &cobra.Command{
	Use:   "stop <workspace>",
	Short: "Ask the running daemon to stop a workspace's session",
	Args:  cobra.MinimumNArgs(1),
	Run: func(_ *cobra.Command, args []string) {
		enqueueSessionCommand(command.ActionStop, args, "", "")
	},
}

func enqueueSessionCommand(action string, args []string, profile, name string) {
	registry, _ := mustLoadRegistry()
	registry.Reconcile(dirIsWorkspace)
	res := workspace.Resolve(registry, strings.Join(args, " "))
	if !res.Resolved() {
		if utils.JSONOutput {
			utils.PrintJSON(res)
		} else {
			fmt.Println(res.Reason)
			for _, c := range res.Candidates {
				fmt.Printf("  %-20s %s\n", c.Workspace.ID, c.Workspace.AbsPath)
			}
		}
		exitProcess(2)
	}

	dir, err := agentDir()
	if err != nil {
		exitWithError("agent_data_dir", err, 1)
	}
	info, err := daemon.ReadInfo(dir)
	if err != nil {
		exitWithError("agent_session", err, 1)
	}
	if info == nil {
		exitWithError("agent_not_running",
			errors.New("corgi agent is not running - start it with `corgi agent serve`, or `corgi agent install` to start at login"), 1)
	}
	if !info.Commands {
		exitWithError("agent_no_command_support",
			errors.New("the running corgi agent predates remote session start - restart it: `corgi agent stop` then `corgi agent serve`"), 1)
	}

	c, err := command.Write(dir, command.Command{
		Action: action, WorkspaceID: res.Workspace.ID, Profile: profile, Name: sanitizeSessionName(name), Source: "cli",
	})
	if err != nil {
		exitWithError("agent_session", err, 1)
	}
	daemon.Nudge(info)

	if utils.JSONOutput {
		utils.PrintJSON(map[string]any{"queued": action, "workspaceId": res.Workspace.ID, "commandId": c.ID})
		return
	}
	utils.Infof("%s queued for %s - watch `corgi agent status` for the session URL\n", action, res.Workspace.ID)
}

var agentResolveCmd = &cobra.Command{
	Use:   "resolve <name>",
	Short: "Show which workspace a name resolves to, without starting anything",
	Args:  cobra.MinimumNArgs(1),
	Run: func(_ *cobra.Command, args []string) {
		registry, _ := mustLoadRegistry()
		query := args[0]
		for _, a := range args[1:] {
			query += " " + a
		}
		res := workspace.Resolve(registry, query)

		if utils.JSONOutput {
			utils.PrintJSON(res)
			if !res.Resolved() {
				exitProcess(2)
			}
			return
		}
		if res.Resolved() {
			fmt.Println(res.Reason)
			return
		}
		fmt.Println(res.Reason)
		for _, c := range res.Candidates {
			fmt.Printf("  %-20s %s\n", c.Workspace.ID, c.Workspace.AbsPath)
		}
		exitProcess(2)
	},
}

func mustLoadRegistry() (*workspace.Registry, string) {
	registry, path, err := agentRegistry()
	if err != nil {
		exitWithError("agent_registry_read", err, 1)
	}
	return registry, path
}

func init() {
	agentServeCmd.Flags().Bool("foreground", false,
		"Run in this terminal and mirror the supervised process's output. Off by default: that output can contain env values and tokens, and in serve mode corgi's stderr is a log file.")

	agentBriefCmd.Flags().Bool("json", false, "Machine-readable output")

	agentSessionStartCmd.Flags().String("profile", "", "Profile from the agent config's profiles: section (e.g. work)")
	agentSessionStartCmd.Flags().String("name", "", "Session name shown in claude.ai (default: workspace · branch · start time)")
	agentSessionCmd.AddCommand(agentSessionStartCmd, agentSessionStopCmd)

	agentWorkspacesCmd.AddCommand(agentWorkspacesListCmd, agentWorkspacesForgetCmd, agentWorkspacesRelocateCmd, agentWorkspacesPauseCmd, agentWorkspacesResumeCmd)
	agentCmd.AddCommand(
		agentServeCmd,
		agentStatusCmd,
		agentStopCmd,
		agentDownCmd,
		agentSessionCmd,
		agentWorkspacesCmd,
		agentResolveCmd,
		agentBriefCmd,
	)
	rootCmd.AddCommand(agentCmd)
}

func agoText(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "seconds"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
}

func policyFor(dir, cwd string) daemon.Policy {
	if cwd == "" {
		return daemon.Policy{}
	}
	registry, err := workspace.Load(agentRegistryPath(dir))
	if err != nil {
		return daemon.Policy{}
	}
	user, err := config.LoadUser(agentUserConfigPath(dir))
	if err != nil || user == nil {
		return daemon.Policy{}
	}
	var best workspace.Workspace
	for _, w := range registry.Sorted() {
		if w.AbsPath == "" || !pathWithin(cwd, w.AbsPath) {
			continue
		}
		if len(w.AbsPath) > len(best.AbsPath) {
			best = w
		}
	}
	if best.ID == "" {
		return daemon.Policy{}
	}
	repo, _ := config.LoadRepo(best.AbsPath)
	if wc := config.Resolve(best.ID, repo, user).Watch; wc != nil {
		return daemon.Policy{Workspace: best.ID, Root: best.AbsPath, AutoAllow: wc.AutoAllow, DoneWhen: wc.DoneWhen, CompactAt: wc.CompactAt, HandOver: wc.HandOver, Rebase: wc.Rebase, Lessons: wc.Lessons, AutoCarry: wc.AutoCarry, Headless: wc.Headless, DayCap: wc.DayCap}
	}
	return daemon.Policy{}
}

func pathWithin(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	if err != nil {
		return false
	}
	return rel == "." || (!strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel))
}
