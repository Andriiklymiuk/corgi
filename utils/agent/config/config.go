package config

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type RepoConfig struct {
	Version   int           `yaml:"version"`
	Workspace RepoWorkspace `yaml:"workspace"`
}

type RepoWorkspace struct {
	ID        string   `yaml:"id"`
	Aliases   []string `yaml:"aliases"`
	Sensitive bool     `yaml:"sensitive"`
}

type UserConfig struct {
	Version    int                        `yaml:"version"`
	Workspaces map[string]WorkspaceConfig `yaml:"workspaces"`
	Defaults   WorkspaceConfig            `yaml:"defaults"`
	NotifyUrl  string                     `yaml:"notifyUrl"`
	DigestAt   string                     `yaml:"digestAt"`
	StayAwake  bool                       `yaml:"stayAwake"`
	// Lid is the window (HH:MM-HH:MM, local) in which the laptop waking up
	// or its lid opening rings the phone - a closed laptop left in a room.
	Lid         string `yaml:"lid,omitempty"`
	PulseUrl    string `yaml:"pulseUrl,omitempty"`
	KeepDisplay bool   `yaml:"keepDisplay,omitempty"`
	// AwakeUntil holds the wake lock until then (RFC3339), stayAwake or not.
	AwakeUntil string `yaml:"awakeUntil,omitempty"`
	// Heat: "" pauses the sessions when hot with the lid closed, "pause"
	// always, "off" never (new runs still wait for it to cool).
	Heat string `yaml:"heat,omitempty"`
	// Handoff lets a healthy peer take the tracker work while this laptop
	// is away: lid closed on battery, or too hot.
	Handoff bool `yaml:"handoff,omitempty"`
	// Hotspot is the Wi-Fi to join when the internet is gone for a while;
	// HotspotBudget ("2GB", "off") how much it may use before new runs hold.
	Hotspot       string                     `yaml:"hotspot,omitempty"`
	HotspotBudget string                     `yaml:"hotspotBudget,omitempty"`
	AutoContinue  bool                       `yaml:"autoContinue"`
	Profiles      map[string]WorkspaceConfig `yaml:"profiles"`
	TrackSlots    int                        `yaml:"trackSlots,omitempty"`
	SessionCap    int64                      `yaml:"sessionCap,omitempty"`
	Stream        []string                   `yaml:"stream,omitempty"`
	// IdeaNotify is how comments and answers on idea pages ring: "on" (each,
	// the default), "batch" (one summary every IdeaNotifyEvery, 5m unless
	// set) or "off".
	IdeaNotify      string `yaml:"ideaNotify,omitempty"`
	IdeaNotifyEvery string `yaml:"ideaNotifyEvery,omitempty"`
}

// AwakeHeld says whether the wake lock is to be held now, and whether the
// screen stays lit with it.
func (u *UserConfig) AwakeHeld(now time.Time) (hold, display bool) {
	if u == nil {
		return false, false
	}
	hold = u.StayAwake
	if until, err := time.Parse(time.RFC3339, strings.TrimSpace(u.AwakeUntil)); err == nil && now.Before(until) {
		hold = true
	}
	return hold, u.KeepDisplay
}

func (u *UserConfig) StreamAllowed(workspace string) bool {
	if u == nil {
		return false
	}
	for _, w := range u.Stream {
		if w == "*" || (w != "" && w == workspace) {
			return true
		}
	}
	return false
}

type WorkspaceConfig struct {
	Autostart        *bool  `yaml:"autostart"`
	AutostartSession *bool  `yaml:"autostartSession"`
	Kind             string `yaml:"kind"`
	// Agents is the order to try: the first is the one this workspace runs;
	// when it cannot work (not installed, login lapsed, window spent) an
	// unattended run goes through the next. Kind alone means one agent.
	Agents []string `yaml:"agents,omitempty"`
	Bin    string   `yaml:"bin"`
	// Trusted config only: argv picks what code runs, a committed repo file must never reach it.
	Args                       []string     `yaml:"args"`
	ConfigDirEnv               string       `yaml:"configDirEnv"`
	CredentialEnv              []string     `yaml:"credentialEnv"`
	Spawn                      string       `yaml:"spawn"`
	Capacity                   int          `yaml:"capacity"`
	PermissionMode             string       `yaml:"permissionMode"`
	ConfigDir                  string       `yaml:"configDir"`
	Accounts                   []string     `yaml:"accounts"`
	WakeLock                   string       `yaml:"wakeLock"`
	InheritAPIKey              bool         `yaml:"inheritApiKey"`
	InheritOAuthToken          bool         `yaml:"inheritOauthToken"`
	Watch                      *WatchConfig `yaml:"watch"`
	Models                     *ModelPolicy `yaml:"models"`
	Routines                   []Routine    `yaml:"routines,omitempty"`
	DangerouslySkipPermissions bool         `yaml:"dangerouslySkipPermissions"`
}

func LoadRepo(dir string) (*RepoConfig, error) {
	path := filepath.Join(dir, ".corgi", "agent.yml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c RepoConfig
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

func LoadUser(path string) (*UserConfig, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return &UserConfig{Workspaces: map[string]WorkspaceConfig{}}, nil
	}
	if err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode&0o077 != 0 {
			return nil, fmt.Errorf(
				"%s is readable by other users (mode %04o) - run: chmod 600 %s",
				path, mode, path)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c UserConfig
	if err := yaml.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if c.Defaults.DangerouslySkipPermissions {
		return nil, fmt.Errorf(
			"%s: dangerouslySkipPermissions cannot be set under defaults: - set it per-workspace or per-profile, so each bypass is a deliberate opt-in with an opt-out",
			path)
	}
	if c.Workspaces == nil {
		c.Workspaces = map[string]WorkspaceConfig{}
	}
	return &c, nil
}

// AgentOrder is the agents to try, first choice first: agents when set,
// else kind, else claude. Names are lowercased and never repeat.
func (w WorkspaceConfig) AgentOrder() []string {
	var out []string
	add := func(name string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if name == "" || name == "custom" {
			name = "claude"
		}
		for _, have := range out {
			if have == name {
				return
			}
		}
		out = append(out, name)
	}
	if len(w.Agents) > 0 {
		for _, a := range w.Agents {
			add(a)
		}
	} else {
		add(w.Kind)
	}
	return out
}

// Fallbacks are the agents after the first.
func (w WorkspaceConfig) Fallbacks() []string {
	order := w.AgentOrder()
	if len(order) < 2 {
		return nil
	}
	return order[1:]
}

type Resolved struct {
	ID             string
	RepoDeclaredID string
	Aliases        []string
	Sensitive      bool
	WorkspaceConfig
}

func Resolve(id string, repo *RepoConfig, user *UserConfig) Resolved {
	out := Resolved{ID: id}

	if repo != nil {
		out.RepoDeclaredID = repo.Workspace.ID
		out.Aliases = repo.Workspace.Aliases
		out.Sensitive = repo.Workspace.Sensitive
	}

	if user == nil {
		return out
	}
	out.WorkspaceConfig = user.Defaults
	if specific, ok := user.Workspaces[out.ID]; ok {
		out.WorkspaceConfig = overlay(out.WorkspaceConfig, specific)
	}
	return out
}

type ChatConfig struct {
	Slack *SlackWatch `yaml:"slack,omitempty"`
	Teams *TeamsWatch `yaml:"teams,omitempty"`
}

type TeamsWatch struct {
	ReviewChannels []string `yaml:"reviewChannels,omitempty"`
}

type SlackWatch struct {
	Mentions       bool         `yaml:"mentions"`
	Channels       []string     `yaml:"channels,omitempty"`
	ReviewChannels []string     `yaml:"reviewChannels,omitempty"`
	Trust          []string     `yaml:"trust,omitempty"`
	PostTo         string       `yaml:"postTo,omitempty"`
	ReplyAs        string       `yaml:"replyAs,omitempty"`
	Review         *SlackReview `yaml:"review,omitempty"`
}

type SlackReview struct {
	Approved  string    `yaml:"approved,omitempty"`
	Comments  string    `yaml:"comments,omitempty"`
	Fixed     string    `yaml:"fixed,omitempty"`
	Recheck   []string  `yaml:"recheck,omitempty"`
	SkipRepos []string  `yaml:"skipRepos,omitempty"`
	Since     time.Time `yaml:"since,omitempty"`
}

var defaultRecheckWords = []string{"fixed", "done", "addressed", "updated", "resolved"}

func (r *SlackReview) ApprovedWord() string { return firstSet(r.Approved, "Approved") }

var defaultCommentsWords = []string{"Some comments", "Commented", "A few comments"}

func (r *SlackReview) CommentsWord() string {
	if r.Comments != "" {
		return r.Comments
	}
	return defaultCommentsWords[rand.IntN(len(defaultCommentsWords))]
}
func (r *SlackReview) FixedWord() string { return firstSet(r.Fixed, "Fixed") }

func (r *SlackReview) RecheckWords() []string {
	if len(r.Recheck) > 0 {
		return r.Recheck
	}
	return defaultRecheckWords
}

func (r *SlackReview) Skips(repo string) bool {
	if r == nil {
		return false
	}
	for _, skipped := range r.SkipRepos {
		if strings.EqualFold(strings.TrimSpace(skipped), repo) {
			return true
		}
	}
	return false
}

func firstSet(value, fallback string) string {
	if v := strings.TrimSpace(value); v != "" {
		return v
	}
	return fallback
}

func (s *SlackWatch) MayRun(author string) bool {
	if s == nil || len(s.Trust) == 0 {
		return false
	}
	who := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(author), "@"))
	if who == "" {
		return false
	}
	for _, w := range s.Trust {
		if strings.ToLower(strings.TrimPrefix(strings.TrimSpace(w), "@")) == who {
			return true
		}
	}
	return false
}

type WatchConfig struct {
	Enabled         bool      `yaml:"enabled"`
	Interval        string    `yaml:"interval"`
	Tracker         string    `yaml:"tracker"`
	Project         string    `yaml:"project"`
	Labels          []string  `yaml:"labels"`
	States          []string  `yaml:"states"`
	Assignee        string    `yaml:"assignee"`
	Comments        bool      `yaml:"comments"`
	PRs             bool      `yaml:"prs"`
	Repos           []string  `yaml:"repos"`
	Action          string    `yaml:"action"`
	MaxFixesPerHour int       `yaml:"maxFixesPerHour,omitempty"`
	MaxFixesPerDay  int       `yaml:"maxFixesPerDay,omitempty"`
	LimitCeiling    int       `yaml:"limitCeiling,omitempty"`
	MaxFixesTotal   int       `yaml:"maxFixesTotal,omitempty"`
	CapSince        time.Time `yaml:"capSince,omitempty"`
	Quiet           string    `yaml:"quiet,omitempty"`
	DaysOff         []string  `yaml:"daysOff,omitempty"`
	// NightShift keeps the fixes and routines going through the quiet hours;
	// only the phone sleeps, and hears about it all in the morning.
	NightShift bool `yaml:"nightShift,omitempty"`
	Lease      bool `yaml:"lease,omitempty"`
	NoRetry    bool `yaml:"noRetry,omitempty"`
	Isolate    bool `yaml:"isolate,omitempty"`
	// RunDB is how an isolated run gets its databases: own (empty ones of its
	// own, the default), shared (the workspace's, read only) or off.
	RunDB      string `yaml:"runDB,omitempty"`
	PruneAfter string `yaml:"pruneAfter,omitempty"`
	// ReviewDelay holds a review someone asked for this long before it runs,
	// so the answer does not land the minute the request does.
	ReviewDelay  string      `yaml:"reviewDelay,omitempty"`
	DayCap       int64       `yaml:"dayCap,omitempty"`
	Headless     bool        `yaml:"headless,omitempty"`
	RerunCI      bool        `yaml:"rerunCI,omitempty"`
	Chat         *ChatConfig `yaml:"chat,omitempty"`
	Silent       bool        `yaml:"silent,omitempty"`
	AutoCarry    bool        `yaml:"autoCarry,omitempty"`
	Slots        int         `yaml:"slots,omitempty"`
	Batch        int         `yaml:"batch,omitempty"`
	Reviews      bool        `yaml:"reviews,omitempty"`
	CI           bool        `yaml:"ci,omitempty"`
	From         []string    `yaml:"from,omitempty"`
	Bots         bool        `yaml:"bots,omitempty"`
	FixKinds     []string    `yaml:"fixKinds,omitempty"`
	MuteKinds    []string    `yaml:"muteKinds,omitempty"`
	ReviewStatus string      `yaml:"reviewStatus,omitempty"`
	PickupStatus string      `yaml:"pickupStatus,omitempty"`
	AutoMerge    bool        `yaml:"autoMerge,omitempty"`
	ArmMerge     bool        `yaml:"armMerge,omitempty"`
	// MergeUnread is level 5: low-risk pull requests a run opened merge with
	// nobody reading them. AutoMerge alone still wants an approval.
	MergeUnread bool `yaml:"mergeUnread,omitempty"`
	// Errors takes new errors from Sentry and alert webhooks into the inbox.
	Errors         bool     `yaml:"errors,omitempty"`
	SentryOrg      string   `yaml:"sentryOrg,omitempty"`
	SentryProjects []string `yaml:"sentryProjects,omitempty"`
	SentryLevel    string   `yaml:"sentryLevel,omitempty"`
	// Where a ticket goes once every pull request of its run is merged; subtasks may go elsewhere.
	AfterMerge         string   `yaml:"afterMerge,omitempty"`
	AfterMergeSubtasks string   `yaml:"afterMergeSubtasks,omitempty"`
	Approve            bool     `yaml:"approve,omitempty"`
	HandOver           bool     `yaml:"handOver,omitempty"`
	AutoAllow          string   `yaml:"autoAllow,omitempty"`
	DoneWhen           []string `yaml:"doneWhen,omitempty"`
	CompactAt          int      `yaml:"compactAt,omitempty"`
	Rebase             bool     `yaml:"rebase,omitempty"`
	Lessons            bool     `yaml:"lessons,omitempty"`
	PlanReview         string   `yaml:"planReview,omitempty"`
	Judge              int      `yaml:"judge,omitempty"`
}

const JudgeMaxRounds = 3

func JudgeRounds(n int) int {
	switch {
	case n < 0:
		return 0
	case n > JudgeMaxRounds:
		return JudgeMaxRounds
	}
	return n
}

const AutoAllowReads = "reads"

const PlanReviewAlways = "always"

func ParsePlanReview(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "", "off", "none", "no":
		return "", nil
	case PlanReviewAlways:
		return PlanReviewAlways, nil
	}
	if n, ok := planReviewThreshold(s); ok {
		return fmt.Sprintf("risk>=%d", n), nil
	}
	return "", fmt.Errorf("plan-review is off, always or risk>=N (1 to 10), not %q", s)
}

func PlanReviewRequired(policy string, risk int) bool {
	switch policy {
	case "":
		return false
	case PlanReviewAlways:
		return true
	}
	n, ok := planReviewThreshold(policy)
	return ok && risk >= n
}

func planReviewThreshold(s string) (int, bool) {
	rest, ok := strings.CutPrefix(strings.ReplaceAll(strings.ToLower(s), " ", ""), "risk>=")
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 1 || n > 10 {
		return 0, false
	}
	return n, true
}

func ParseAutoAllow(s string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "off", "none", "no":
		return "", nil
	case AutoAllowReads:
		return AutoAllowReads, nil
	}
	return "", fmt.Errorf("auto-allow is reads or off, not %q", s)
}

type Routine struct {
	Name     string `yaml:"name"`
	Kind     string `yaml:"kind,omitempty"`
	Prompt   string `yaml:"prompt,omitempty"`
	Schedule string `yaml:"schedule"`
	Model    string `yaml:"model,omitempty"`
	Bot      string `yaml:"bot,omitempty"`
	Off      bool   `yaml:"off,omitempty"`
}

type ModelPolicy struct {
	Auto     string            `yaml:"auto,omitempty"`
	Plan     string            `yaml:"plan,omitempty"`
	Execute  string            `yaml:"execute,omitempty"`
	Review   string            `yaml:"review,omitempty"`
	Triage   string            `yaml:"triage,omitempty"`
	Escalate string            `yaml:"escalate,omitempty"`
	Kinds    map[string]string `yaml:"kinds,omitempty"`
}

const (
	ModelAutoDefault     = "opusplan"
	ModelPlanDefault     = "opus"
	ModelExecuteDefault  = "sonnet"
	ModelReviewDefault   = "opus"
	ModelTriageDefault   = "haiku"
	ModelEscalateDefault = "opus"
)

func (m *ModelPolicy) ForAuto() string {
	return pick(m, func(p ModelPolicy) string { return p.Auto }, ModelAutoDefault)
}

func (m *ModelPolicy) ForKind(kind string) string {
	if m != nil && m.Kinds != nil {
		if v := strings.TrimSpace(m.Kinds[kind]); v != "" {
			return v
		}
	}
	switch kind {
	case "issue.new":
		return pick(m, func(p ModelPolicy) string { return p.Plan }, ModelPlanDefault)
	case "review.requested":
		return pick(m, func(p ModelPolicy) string { return p.Review }, ModelReviewDefault)
	default:
		return pick(m, func(p ModelPolicy) string { return p.Execute }, ModelExecuteDefault)
	}
}

func (m *ModelPolicy) ForReview() string {
	return pick(m, func(p ModelPolicy) string { return p.Review }, ModelReviewDefault)
}

func (m *ModelPolicy) ForEscalation() string {
	return pick(m, func(p ModelPolicy) string { return p.Escalate }, ModelEscalateDefault)
}

func pick(m *ModelPolicy, get func(ModelPolicy) string, def string) string {
	if m != nil {
		if v := strings.TrimSpace(get(*m)); v != "" {
			return v
		}
	}
	return def
}

func overlayModels(base, over *ModelPolicy) *ModelPolicy {
	if over == nil {
		return base
	}
	if base == nil {
		return over
	}
	merged := *base
	for _, f := range []struct {
		dst *string
		src string
	}{
		{&merged.Auto, over.Auto}, {&merged.Plan, over.Plan}, {&merged.Execute, over.Execute},
		{&merged.Review, over.Review}, {&merged.Triage, over.Triage}, {&merged.Escalate, over.Escalate},
	} {
		if strings.TrimSpace(f.src) != "" {
			*f.dst = f.src
		}
	}
	if len(over.Kinds) > 0 {
		merged.Kinds = map[string]string{}
		for k, v := range base.Kinds {
			merged.Kinds[k] = v
		}
		for k, v := range over.Kinds {
			merged.Kinds[k] = v
		}
	}
	return &merged
}

func overlayWatch(base, over *WatchConfig) *WatchConfig {
	if over == nil {
		return base
	}
	if base == nil {
		return over
	}
	merged := *over
	if merged.MaxFixesPerHour == 0 {
		merged.MaxFixesPerHour = base.MaxFixesPerHour
	}
	if merged.MaxFixesPerDay == 0 {
		merged.MaxFixesPerDay = base.MaxFixesPerDay
	}
	if merged.Quiet == "" {
		merged.Quiet = base.Quiet
	}
	if len(merged.DaysOff) == 0 {
		merged.DaysOff = base.DaysOff
	}
	if merged.PickupStatus == "" {
		merged.PickupStatus = base.PickupStatus
	}
	if merged.ReviewStatus == "" {
		merged.ReviewStatus = base.ReviewStatus
	}
	if merged.PlanReview == "" {
		merged.PlanReview = base.PlanReview
	}
	if merged.Judge == 0 {
		merged.Judge = base.Judge
	}
	if len(merged.FixKinds) == 0 {
		merged.FixKinds = base.FixKinds
	}
	if len(merged.MuteKinds) == 0 {
		merged.MuteKinds = base.MuteKinds
	}
	if len(merged.From) == 0 {
		merged.From = base.From
	}
	if merged.Chat == nil {
		merged.Chat = base.Chat
	}
	return &merged
}

func overlay(base, over WorkspaceConfig) WorkspaceConfig {
	base = overlayLaunch(base, over)
	base = overlayAccount(base, over)
	base.Watch = overlayWatch(base.Watch, over.Watch)
	base.Models = overlayModels(base.Models, over.Models)
	if len(over.Routines) > 0 {
		base.Routines = over.Routines
	}
	base.InheritAPIKey = base.InheritAPIKey || over.InheritAPIKey
	base.InheritOAuthToken = base.InheritOAuthToken || over.InheritOAuthToken
	base.DangerouslySkipPermissions = base.DangerouslySkipPermissions || over.DangerouslySkipPermissions
	return base
}

func overlayLaunch(base, over WorkspaceConfig) WorkspaceConfig {
	if over.Autostart != nil {
		base.Autostart = over.Autostart
	}
	if over.AutostartSession != nil {
		base.AutostartSession = over.AutostartSession
	}
	if over.Kind != "" {
		base.Kind = over.Kind
		// a workspace's own kind is its whole order; inherited agents step aside
		base.Agents = nil
	}
	if len(over.Agents) > 0 {
		base.Agents = append([]string(nil), over.Agents...)
	}
	if over.Bin != "" {
		base.Bin = over.Bin
	}
	if len(over.Args) > 0 {
		base.Args = over.Args
	}
	if over.Spawn != "" {
		base.Spawn = over.Spawn
	}
	if over.Capacity != 0 {
		base.Capacity = over.Capacity
	}
	if over.PermissionMode != "" {
		base.PermissionMode = over.PermissionMode
	}
	return base
}

func overlayAccount(base, over WorkspaceConfig) WorkspaceConfig {
	if over.ConfigDirEnv != "" {
		base.ConfigDirEnv = over.ConfigDirEnv
	}
	if len(over.CredentialEnv) > 0 {
		base.CredentialEnv = over.CredentialEnv
	}
	if over.ConfigDir != "" {
		base.ConfigDir = over.ConfigDir
	}
	if len(over.Accounts) > 0 {
		base.Accounts = over.Accounts
	}
	if over.WakeLock != "" {
		base.WakeLock = over.WakeLock
	}
	return base
}

func ApplyProfile(r Resolved, user *UserConfig, name string) (Resolved, error) {
	if name == "" {
		return r, nil
	}
	if user == nil || len(user.Profiles) == 0 {
		return r, fmt.Errorf("no profiles defined - add a profiles: section to the agent config")
	}
	p, ok := user.Profiles[name]
	if !ok {
		names := make([]string, 0, len(user.Profiles))
		for n := range user.Profiles {
			names = append(names, n)
		}
		sort.Strings(names)
		return r, fmt.Errorf("unknown profile %q (defined: %s)", name, strings.Join(names, ", "))
	}
	r.WorkspaceConfig = overlay(r.WorkspaceConfig, p)
	return r, nil
}

func (r Resolved) AutostartSessionEnabled() bool {
	return r.AutostartSession != nil && *r.AutostartSession
}

func (r Resolved) AutostartEnabled() bool {
	return r.Autostart != nil && *r.Autostart
}
