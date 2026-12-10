package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/proc"
	"andriiklymiuk/corgi/utils/agent/usage"
)

var t0 = time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)

func ev(name, id string, at time.Duration) Event {
	return Event{Name: name, SessionID: id, Cwd: "/home/me/dev/acme-api", ClaudePID: 100, Ancestors: []int{100, 90, 80}, At: t0.Add(at)}
}

func newTestRegistry(t *testing.T) *Registry {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "sessions.json"), 3)
}

func status(t *testing.T, r *Registry, id string) Status {
	t.Helper()
	s, err := r.Lookup(id)
	if err != nil {
		t.Fatalf("lookup %s: %v", id, err)
	}
	return s.Status
}

func TestApplyWalksTheStatusModel(t *testing.T) {
	r := newTestRegistry(t)
	start := ev("SessionStart", "s1", 0)
	start.Source = "startup"
	if !r.Apply(start) || status(t, r, "s1") != StatusDone {
		t.Fatal("SessionStart registers as done")
	}
	r.Apply(ev("UserPromptSubmit", "s1", time.Second))
	if status(t, r, "s1") != StatusWorking {
		t.Fatal("a prompt means working")
	}
	pre := ev("PreToolUse", "s1", 2*time.Second)
	pre.Tool = "Bash"
	r.Apply(pre)
	if s, _ := r.Lookup("s1"); s.Status != StatusWorking || s.Tool != "Bash" || s.Detail != "Bash" {
		t.Fatalf("tool use keeps working and names the tool, got %+v", s)
	}
	perm := ev("PermissionRequest", "s1", 3*time.Second)
	perm.Tool = "Bash"
	r.Apply(perm)
	if s, _ := r.Lookup("s1"); s.Status != StatusNeedsInput || s.Detail != "permission: Bash" {
		t.Fatalf("a permission request needs input, got %+v", s)
	}
	post := ev("PostToolUse", "s1", 4*time.Second)
	post.Tool = "Bash"
	r.Apply(post)
	if s, _ := r.Lookup("s1"); s.Status != StatusWorking || s.Detail != "" {
		t.Fatalf("the tool ran, so the prompt was answered, got %+v", s)
	}
	r.Apply(ev("Stop", "s1", 5*time.Second))
	if status(t, r, "s1") != StatusDone {
		t.Fatal("Stop means done")
	}
	fail := ev("StopFailure", "s1", 6*time.Second)
	fail.Error = "server_error"
	r.Apply(fail)
	if s, _ := r.Lookup("s1"); s.Status != StatusNeedsInput || s.Detail != "server_error" {
		t.Fatalf("an API failure needs a person, got %+v", s)
	}
	end := ev("SessionEnd", "s1", 7*time.Second)
	end.Reason = "resume"
	r.Apply(end)
	if status(t, r, "s1") != StatusStale {
		t.Fatal("SessionEnd resume keeps the session, stale")
	}
	end.Reason = "other"
	r.Apply(end)
	if _, err := r.Lookup("s1"); err == nil {
		t.Fatal("SessionEnd for any other reason deregisters")
	}
	if r.Apply(end) {
		t.Fatal("an end for an unknown session changes nothing")
	}
	if r.Apply(Event{}) {
		t.Fatal("an empty event changes nothing")
	}
}

func TestNotificationsAndQuestions(t *testing.T) {
	r := newTestRegistry(t)
	r.Apply(ev("UserPromptSubmit", "s1", 0))
	idle := ev("Notification", "s1", time.Second)
	idle.Notification = "idle_prompt"
	idle.Message = "Claude is waiting for your input"
	r.Apply(idle)
	if status(t, r, "s1") != StatusNeedsInput {
		t.Fatal("an idle nudge mid-turn is a question corgi did not see")
	}
	r.Apply(ev("Stop", "s1", 2*time.Second))
	r.Apply(idle)
	if status(t, r, "s1") != StatusDone {
		t.Fatal("an idle nudge after a finished turn is noise, not a need")
	}
	perm := ev("Notification", "s1", 3*time.Second)
	perm.Notification = "permission_prompt"
	perm.Message = "Claude needs your permission to use Bash"
	r.Apply(perm)
	if s, _ := r.Lookup("s1"); s.Status != StatusNeedsInput || s.Detail != "Claude needs your permission to use Bash" {
		t.Fatalf("permission prompt: %+v", s)
	}
	auth := ev("Notification", "s1", 4*time.Second)
	auth.Notification = "auth_success"
	r.Apply(auth)
	if status(t, r, "s1") != StatusNeedsInput {
		t.Fatal("an irrelevant notification changes no status")
	}
	q := ev("PreToolUse", "s1", 5*time.Second)
	q.Tool = "AskUserQuestion"
	r.Apply(q)
	if s, _ := r.Lookup("s1"); s.Status != StatusNeedsInput || s.Detail != "question" {
		t.Fatalf("a question needs input the moment it is asked, got %+v", s)
	}
	compact := ev("SessionStart", "s1", 6*time.Second)
	compact.Source = "compact"
	r.Apply(compact)
	if status(t, r, "s1") != StatusNeedsInput {
		t.Fatal("compaction is not a new session")
	}
}

func TestReapFreesKeysAndPinnedSlotsStayGone(t *testing.T) {
	r := newTestRegistry(t)
	a := ev("SessionStart", "a", 0)
	b := ev("SessionStart", "b", time.Second)
	b.ClaudePID, b.Ancestors = 200, []int{200}
	r.Apply(a)
	r.Apply(b)
	if !r.Pin(0, true) {
		t.Fatal("pin slot 0")
	}
	dead := map[int]bool{100: true}
	alive := func(pid int) bool { return !dead[pid] }
	if !r.Reap(alive, t0.Add(5*time.Second)) {
		t.Fatal("reap should drop a")
	}
	if status(t, r, "a") != StatusGone {
		t.Fatal("a pinned dead session is gone, not removed")
	}
	st := r.Snapshot(t0.Add(6 * time.Second))
	if st.Slots[0].SessionID != "a" || !st.Slots[0].Pinned || st.Slots[0].Status != StatusGone {
		t.Fatalf("slot 0 = %+v", st.Slots[0])
	}
	if r.Reap(alive, t0.Add(7*time.Second)) {
		t.Fatal("a second reap finds nothing new")
	}
	r.Apply(ev("SessionStart", "a", 8*time.Second))
	if status(t, r, "a") != StatusDone || r.Snapshot(t0).Slots[0].SessionID != "a" {
		t.Fatal("a revived pinned session keeps its key")
	}
	dead[100] = true
	r.Reap(alive, t0.Add(9*time.Second))
	r.Pin(0, false)
	if _, err := r.Lookup("a"); err == nil {
		t.Fatal("unpinning a gone session drops it")
	}
	if snap := r.Snapshot(t0); !snap.Slots[0].Empty || snap.Slots[1].SessionID != "b" {
		t.Fatalf("nothing overflows, so the freed key stays empty and b keeps its key: %+v", snap.Slots)
	}
	if r.Pin(0, false) != true || r.Pin(9, true) {
		t.Fatal("pin bounds")
	}
}

func TestSweepMarksStaleButNeverANeed(t *testing.T) {
	r := newTestRegistry(t)
	r.Apply(ev("Stop", "done", 0))
	busy := ev("UserPromptSubmit", "busy", 0)
	busy.ClaudePID = 101
	r.Apply(busy)
	need := ev("PermissionRequest", "need", 0)
	need.Tool, need.ClaudePID = "Edit", 102
	r.Apply(need)
	if r.Sweep(t0.Add(StuckAfter - time.Minute)) {
		t.Fatal("nothing is stuck or stale yet")
	}
	if !r.Sweep(t0.Add(StaleAfter - time.Minute)) {
		t.Fatal("a quiet working session is flagged stuck")
	}
	if s, _ := r.Lookup("busy"); !s.Stuck || s.Status != StatusWorking {
		t.Fatalf("stuck keeps working, got %+v", s)
	}
	if s, _ := r.Lookup("done"); s.Stuck {
		t.Fatal("a done session is never stuck")
	}
	if !r.Sweep(t0.Add(StaleAfter + time.Minute)) {
		t.Fatal("sweep should mark")
	}
	if status(t, r, "done") != StatusStale || status(t, r, "busy") != StatusStale {
		t.Fatal("done and working go stale")
	}
	if s, _ := r.Lookup("busy"); s.Stuck {
		t.Fatal("stale clears stuck")
	}
	if status(t, r, "need") != StatusNeedsInput {
		t.Fatal("a session waiting on a person never goes stale")
	}
	r.Apply(ev("UserPromptSubmit", "busy", StaleAfter+2*time.Minute))
	if status(t, r, "busy") != StatusWorking {
		t.Fatal("activity wakes a stale session")
	}
}

func TestWindowJoinRules(t *testing.T) {
	r := newTestRegistry(t)
	r.Resolve = func(cwd string) (string, string) { return "acme-api", "/home/me/dev/acme-api" }
	term := ev("SessionStart", "term", 0)
	term.Window = "win-1"
	term.Ancestors = []int{100, 90, 80, 70}
	panel := ev("SessionStart", "panel", 0)
	panel.ClaudePID, panel.Ancestors = 300, []int{300, 555, 70}
	plain := ev("SessionStart", "plain", 0)
	plain.ClaudePID, plain.Ancestors, plain.TermProgram = 400, []int{400, 401}, "vscode"
	iterm := ev("SessionStart", "iterm", 0)
	iterm.ClaudePID, iterm.Ancestors, iterm.TermProgram, iterm.Cwd = 500, []int{500}, "iTerm.app", "/home/me/dev/other"
	for _, e := range []Event{term, panel, plain, iterm} {
		r.Apply(e)
	}
	before, _ := r.Lookup("term")
	if before.Host.Kind != HostVSCodeTerminal || before.Host.Connected || before.Host.WindowID != "win-1" {
		t.Fatalf("an injected window id binds even before the window connects: %+v", before.Host)
	}
	windows := []Window{{
		ID: "win-1", App: "Visual Studio Code", ExtHostPID: 555, Folders: []string{"/home/me/dev/acme-api"},
		Terminals: []Terminal{{Name: "zsh", ShellPID: 90}, {Name: "zsh 2", ShellPID: 91}}, UpdatedAt: t0,
	}}
	if !r.SetWindows(windows) {
		t.Fatal("new windows should change the join")
	}
	if r.SetWindows(windows) {
		t.Fatal("the same windows again change nothing")
	}
	got, _ := r.Lookup("term")
	if got.Host.Kind != HostVSCodeTerminal || got.Host.ShellPID != 90 || got.Host.Terminal != "zsh" || !got.Host.Connected || got.Host.App != "Visual Studio Code" {
		t.Fatalf("rule 1: %+v", got.Host)
	}
	got, _ = r.Lookup("panel")
	if got.Host.Kind != HostVSCodePanel || got.Host.WindowID != "win-1" || got.Host.Folder != "/home/me/dev/acme-api" {
		t.Fatalf("rule 2: %+v", got.Host)
	}
	got, _ = r.Lookup("plain")
	if got.Host.Kind != HostVSCodeTerminal || got.Host.WindowID != "win-1" || !got.Host.Connected {
		t.Fatalf("rule 3 matches an integrated terminal to a window by folder: %+v", got.Host)
	}
	got, _ = r.Lookup("iterm")
	if got.Host.Kind != HostITerm || got.Host.Folder != "" {
		t.Fatalf("iTerm: no folder an editor should open: %+v", got.Host)
	}
	r.Resolve = DefaultResolve
	scratch := ev("SessionStart", "scratch", 0)
	scratch.ClaudePID, scratch.Ancestors, scratch.Cwd, scratch.TermProgram = 600, []int{600}, "/tmp/scratch", "vscode"
	r.Apply(scratch)
	got, _ = r.Lookup("scratch")
	if got.Host.Kind != HostVSCodeTerminal || got.Host.Folder != "" || got.Host.Connected {
		t.Fatalf("scratch: %+v", got.Host)
	}

	target, err := r.Focus("term")
	if err != nil || target.ShellPID != 90 || target.Folder != "/home/me/dev/acme-api" || target.Panel {
		t.Fatalf("focus term = %+v, %v", target, err)
	}
	target, _ = r.Focus("panel")
	if !target.Panel || target.WindowID != "win-1" {
		t.Fatalf("focus panel = %+v", target)
	}
	if _, err := r.Focus("nope"); err == nil {
		t.Fatal("unknown ref")
	}
	r.SetWindows(nil)
	got, _ = r.Lookup("term")
	if got.Host.Connected || got.Host.ShellPID != 0 {
		t.Fatalf("after disconnect: %+v", got.Host)
	}
	r.RecordFocus("term", ErrNoSession)
	r.RecordFocus("term", ErrNoSession)
	if s, _ := r.Lookup("term"); s.FocusError == "" || s.FocusAt.IsZero() {
		t.Fatal("focus failure is recorded, with its time")
	}
	r.RecordFocus("nobody", nil)
	r.Apply(ev("Stop", "term", time.Minute))
	if s, _ := r.Lookup("term"); s.FocusError != "" {
		t.Fatal("the next event clears it")
	}
}

func TestLabelsAndLookup(t *testing.T) {
	r := newTestRegistry(t)
	r.Resolve = func(cwd string) (string, string) {
		if cwd == "/home/me/dev/acme-api" {
			return "acme-api", cwd
		}
		return "", ""
	}
	r.ProfileFor = func(dir string) string {
		if dir == "/home/me/.claude-work" {
			return "work"
		}
		return ""
	}
	one := ev("SessionStart", "abcd-1", 0)
	one.ConfigDir = "/home/me/.claude-work"
	two := ev("SessionStart", "efgh-2", time.Second)
	two.ClaudePID = 101
	other := ev("SessionStart", "ijkl-3", 2*time.Second)
	other.Cwd, other.ClaudePID, other.ConfigDir = "/tmp/scratch", 102, "/home/me/.claude-personal"
	for _, e := range []Event{one, two, other} {
		r.Apply(e)
	}
	st := r.Snapshot(t0.Add(time.Minute))
	if st.Slots[0].Label != "acme-api·abcd" || st.Slots[1].Label != "acme-api·efgh" {
		t.Fatalf("twins get a suffix: %q %q", st.Slots[0].Label, st.Slots[1].Label)
	}
	if st.Slots[0].Profile != "work" || st.Slots[2].Profile != "personal" {
		t.Fatalf("profiles: %q %q", st.Slots[0].Profile, st.Slots[2].Profile)
	}
	if st.Slots[2].Label != "scratch" {
		t.Fatalf("an unregistered dir is its base name, got %q", st.Slots[2].Label)
	}
	if st.Slots[0].ElapsedS != 60 {
		t.Fatalf("elapsed = %d", st.Slots[0].ElapsedS)
	}
	if s, err := r.Lookup("scratch"); err != nil || s.ID != "ijkl-3" {
		t.Fatalf("lookup by label: %+v %v", s, err)
	}
	if s, err := r.Lookup("ijk"); err != nil || s.ID != "ijkl-3" {
		t.Fatalf("lookup by prefix: %+v %v", s, err)
	}
	if _, err := r.Lookup("acme-api"); err == nil {
		t.Fatal("an ambiguous label is refused")
	}
	if s, err := r.Lookup("acme-api·efgh"); err != nil || s.ID != "efgh-2" {
		t.Fatalf("the display name is unique: %v", err)
	}
	if s, err := r.Lookup("#3"); err != nil || s.ID != "ijkl-3" {
		t.Fatalf("lookup by key number: %+v %v", s, err)
	}
	r.sessions["2222-hex"] = &Session{ID: "2222-hex", ClaudePID: 9, StartedAt: t0}
	if s, err := r.Lookup("2"); err != nil || s.ID != "efgh-2" {
		t.Fatalf("\"2\" is key 2, got %+v %v", s, err)
	}
	delete(r.sessions, "2222-hex")
	if _, err := r.Lookup("9"); err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("an empty key says so: %v", err)
	}
	if _, err := r.Lookup(""); err == nil {
		t.Fatal("empty ref")
	}
	bare := ev("Stop", "abcd-1", 3*time.Second)
	bare.ConfigDir = ""
	r.Apply(bare)
	if s, _ := r.Lookup("abcd-1"); s.Profile != "work" {
		t.Fatalf("an event without a config dir keeps the profile, got %q", s.Profile)
	}
	cwd := ev("CwdChanged", "ijkl-3", 3*time.Second)
	cwd.Cwd = "/home/me/dev/acme-api"
	r.Apply(cwd)
	if s, _ := r.Lookup("ijkl-3"); s.Label != "acme-api" {
		t.Fatal("CwdChanged relabels")
	}
}

func TestPersistenceKeepsTheBoard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	r := New(path, 3)
	r.Apply(ev("SessionStart", "a", 0))
	b := ev("SessionStart", "b", time.Second)
	b.ClaudePID = 101
	r.Apply(b)
	r.Pin(1, true)
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	if err := r.Save(); err != nil {
		t.Fatal("a clean save is a no-op")
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("sessions.json must be owner-only: %v %v", info, err)
	}
	var st State
	data, _ := os.ReadFile(path)
	if json.Unmarshal(data, &st) != nil || len(st.Sessions) != 2 || st.Size != 3 {
		t.Fatalf("published state: %+v", st)
	}

	again := New(path, 6)
	again.Load()
	snap := again.Snapshot(t0)
	if snap.Size != 6 || snap.Slots[0].SessionID != "a" || snap.Slots[1].SessionID != "b" || !snap.Slots[1].Pinned {
		t.Fatalf("the board survives a restart at the configured size: %+v", snap.Slots)
	}
	again.Resize(2)
	again.Resize(2)
	if snap := again.Snapshot(t0); snap.Size != 2 || snap.Slots[1].SessionID != "b" {
		t.Fatalf("resize keeps seats: %+v", snap.Slots)
	}

	nopid := New(path, 3)
	nopid.Apply(Event{Name: "Stop", SessionID: "ghost", At: t0})
	_ = nopid.Save()
	restored := New(path, 3)
	restored.Load()
	if _, err := restored.Lookup("ghost"); err == nil {
		t.Fatal("a pid-less session is dropped on load")
	}

	missing := New(filepath.Join(t.TempDir(), "none.json"), 2)
	missing.Load()
	if missing.Snapshot(t0).Size != 2 {
		t.Fatal("a missing file is an empty board")
	}
	_ = os.WriteFile(path, []byte("{nope"), 0o600)
	broken := New(path, 2)
	broken.Load()
	if broken.Snapshot(t0).Size != 2 {
		t.Fatal("a corrupt file is an empty board")
	}
}

func TestAdoptGivesRescannedProcessesAKeyUntilAHookNamesThem(t *testing.T) {
	r := newTestRegistry(t)
	orig := proc.Lookup
	proc.Lookup = func(pid int) (proc.Process, bool) {
		if pid == 700 {
			return proc.Process{PID: 700, PPID: 1, Name: "claude"}, true
		}
		return proc.Process{}, false
	}
	t.Cleanup(func() { proc.Lookup = orig })
	procs := []proc.Process{
		{PID: 700, Name: "claude"},
		{PID: 701, Name: "claude", Args: "claude remote-control"},
		{PID: 702, Name: "zsh"},
	}
	added := r.Adopt(procs, func(pid int) string { return "/home/me/dev/acme-api" }, t0)
	if added != 1 {
		t.Fatalf("adopted %d, want 1 (no supervised remote-control, no shells)", added)
	}
	s, err := r.Lookup(PlaceholderID(700))
	if err != nil || s.Status != StatusUnknown || s.Label != "acme-api" || s.Ancestors[0] != 700 {
		t.Fatalf("placeholder: %+v %v", s, err)
	}
	if r.Adopt(procs, nil, t0) != 0 {
		t.Fatal("already known")
	}
	real := ev("UserPromptSubmit", "real-id", time.Second)
	real.ClaudePID = 700
	r.Apply(real)
	if _, err := r.Lookup(PlaceholderID(700)); err == nil {
		t.Fatal("placeholder should be gone")
	}
	if snap := r.Snapshot(t0); snap.Slots[0].SessionID != "real-id" || snap.Slots[0].Status != StatusWorking {
		t.Fatalf("slot 0 = %+v", snap.Slots[0])
	}
	if !Placeholder("pid:1") || Placeholder("abc") {
		t.Fatal("Placeholder")
	}
}

func TestPagerInSnapshot(t *testing.T) {
	r := newTestRegistry(t)
	for i, id := range []string{"a", "b", "c", "d"} {
		e := ev("SessionStart", id, time.Duration(i)*time.Second)
		e.ClaudePID = 100 + i
		r.Apply(e)
	}
	st := r.Snapshot(t0)
	if st.Overflow != 2 || !st.Slots[2].Pager || st.Slots[2].Overflow != 2 || st.Slots[2].SessionID != "" {
		t.Fatalf("pager slot = %+v overflow %d", st.Slots[2], st.Overflow)
	}
	perm := ev("PermissionRequest", "d", 5*time.Second)
	perm.Tool, perm.ClaudePID = "Bash", 103
	r.Apply(perm)
	busy := ev("UserPromptSubmit", "a", 6*time.Second)
	r.Apply(busy)
	if st := r.Snapshot(t0); st.NeedsInput != 1 || st.Working != 1 {
		t.Fatalf("counts: needs %d working %d", st.NeedsInput, st.Working)
	}
	if !r.Page(1) || r.Snapshot(t0).Slots[0].SessionID != "c" {
		t.Fatalf("page: %+v", r.Snapshot(t0).Slots)
	}
	if r.Page(0) {
		t.Fatal("direction 0 is nothing")
	}
}

func TestDefaults(t *testing.T) {
	for in, want := range map[string]string{"": "default", "/home/me/.claude": "default", "/home/me/.claude-work": "work", "/x/personal": "personal"} {
		if got := DefaultProfile(in); got != want {
			t.Errorf("DefaultProfile(%q) = %q, want %q", in, got, want)
		}
	}
	if l, f := DefaultResolve(""); l != "?" || f != "" {
		t.Fatal("empty cwd")
	}
	if l, f := DefaultResolve("/a/b/c"); l != "c" || f != "" {
		t.Fatal("base name, and no folder an editor should open")
	}
	for args, want := range map[string]bool{"claude": false, "claude remote-control": true, "claude mcp serve": true, "claude -p hi": true, "claude --print x": true, "claude -p": true} {
		if notASession(args) != want {
			t.Errorf("notASession(%q) = %v", args, !want)
		}
	}
	for names, want := range map[string]string{
		"sh,claude,zsh,Code Helper (Plu": "Visual Studio Code", "sh,claude,zsh,code": "Visual Studio Code",
		"sh,claude,zsh,Cursor Helper (P": "Cursor", "sh,node,bash,code-insiders": "Visual Studio Code - Insiders",
		"sh,claude,zsh,Windsurf Helper": "Windsurf", "sh,claude,zsh,iTerm2": "", "": "",
	} {
		if got := EditorFromChain(strings.Split(names, ",")); got != want {
			t.Errorf("EditorFromChain(%q) = %q, want %q", names, got, want)
		}
	}
	if !Within("/a/b/c", "/a/b") || Within("/a/bc", "/a/b") || !Within("/a/b/", "/a/b") {
		t.Fatal("Within")
	}
	if shorten("a\nb", 5) != "a" || shorten("abcdefgh", 5) != "abcd…" {
		t.Fatal("shorten")
	}
}

func TestSameProcessUnderANewSessionIdKeepsItsKey(t *testing.T) {
	r := newTestRegistry(t)
	r.Apply(ev("Stop", "old-id", 0))
	other := ev("Stop", "other", time.Second)
	other.ClaudePID = 101
	r.Apply(other)
	r.Pin(0, true)
	end := ev("SessionEnd", "old-id", 2*time.Second)
	end.Reason = "resume"
	r.Apply(end)
	start := ev("SessionStart", "new-id", 3*time.Second)
	start.Source = "resume"
	r.Apply(start)
	if _, err := r.Lookup("old-id"); err == nil {
		t.Fatal("the old id is gone: one process, one session")
	}
	snap := r.Snapshot(t0)
	if snap.Slots[0].SessionID != "new-id" || !snap.Slots[0].Pinned || snap.Slots[0].Status != StatusDone || snap.Slots[1].SessionID != "other" {
		t.Fatalf("slots = %+v", snap.Slots)
	}
	if len(snap.Sessions) != 2 {
		t.Fatalf("sessions = %d", len(snap.Sessions))
	}
}

func TestOnlyVisibleChangesArePublished(t *testing.T) {
	r := newTestRegistry(t)
	pre := ev("PreToolUse", "s1", 0)
	pre.Tool = "Read"
	if !r.Apply(pre) {
		t.Fatal("a new session is a change")
	}
	_ = r.Save()
	pre.At = t0.Add(time.Second)
	if r.Apply(pre) {
		t.Fatal("the same tool again changes nothing a key shows")
	}
	if r.Save() != nil || r.dirty {
		t.Fatal("nothing to write")
	}
	if s, _ := r.Lookup("s1"); !s.LastActivity.Equal(t0.Add(time.Second)) {
		t.Fatal("activity is still tracked in memory")
	}
	pre.Tool = "Bash"
	if !r.Apply(pre) {
		t.Fatal("a different tool is a change")
	}
}

func TestClearKeepsTheKeyLikeResume(t *testing.T) {
	r := newTestRegistry(t)
	gone := ev("Stop", "first", 0)
	gone.ClaudePID = 55
	r.Apply(gone)
	r.Apply(ev("Stop", "s1", time.Second))
	r.Apply(Event{Name: "SessionEnd", SessionID: "first", Reason: "other", ClaudePID: 55, At: t0.Add(2 * time.Second)})
	end := ev("SessionEnd", "s1", 3*time.Second)
	end.Reason = "clear"
	r.Apply(end)
	if status(t, r, "s1") != StatusStale {
		t.Fatal("clear waits for the new id")
	}
	start := ev("SessionStart", "s2", 4*time.Second)
	start.Source = "clear"
	r.Apply(start)
	snap := r.Snapshot(t0)
	if !snap.Slots[0].Empty || snap.Slots[1].SessionID != "s2" {
		t.Fatalf("the key must not move on /clear: %+v", snap.Slots)
	}
}

func TestReapDropsPidlessSessionsAfterStaleAfter(t *testing.T) {
	r := newTestRegistry(t)
	r.Apply(Event{Name: "Stop", SessionID: "nopid", At: t0})
	alive := func(int) bool { t.Fatal("nothing to probe"); return true }
	if r.Reap(alive, t0.Add(StaleAfter-time.Minute)) {
		t.Fatal("too soon")
	}
	if !r.Reap(alive, t0.Add(StaleAfter)) {
		t.Fatal("a pid-less session leaves once it has been silent long enough")
	}
	if _, err := r.Lookup("nopid"); err == nil {
		t.Fatal("gone")
	}
}

func TestLoadRebindsRestoredHosts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	r := New(path, 3)
	e := ev("Stop", "s1", 0)
	e.Window = "w1"
	r.Apply(e)
	r.SetWindows([]Window{{ID: "w1", App: "Cursor", ExtHostPID: 7, Folders: []string{"/f"}, Terminals: []Terminal{{Name: "zsh", ShellPID: 90}}, UpdatedAt: t0}})
	if s, _ := r.Lookup("s1"); !s.Host.Connected || s.Host.ShellPID != 90 {
		t.Fatalf("bound: %+v", s.Host)
	}
	_ = r.Save()
	again := New(path, 3)
	again.Load()
	s, _ := again.Lookup("s1")
	if s.Host.Connected || s.Host.ShellPID != 0 || s.Host.Folder != "" || s.Host.WindowID != "w1" {
		t.Fatalf("a restored host is not connected until its window reconnects: %+v", s.Host)
	}
	if _, err := again.Focus("s1"); err != nil {
		t.Fatal(err)
	}
}

func TestEditorFromChainBindsAPanelBeforeItsWindowConnects(t *testing.T) {
	r := newTestRegistry(t)
	e := ev("Stop", "panel", 0)
	e.Names = []string{"sh", "claude", "Cursor Helper (P", "Cursor"}
	r.Apply(e)
	s, _ := r.Lookup("panel")
	if s.Host.Kind != HostVSCodePanel || s.Host.App != "Cursor" || s.Host.Connected {
		t.Fatalf("panel: %+v", s.Host)
	}
	term := ev("Stop", "term", time.Second)
	term.ClaudePID, term.TermProgram, term.Names = 77, "vscode", []string{"sh", "claude", "zsh", "Code Helper (Plu"}
	r.Apply(term)
	s, _ = r.Lookup("term")
	if s.Host.Kind != HostVSCodeTerminal || s.Host.App != "Visual Studio Code" {
		t.Fatalf("terminal: %+v", s.Host)
	}
}

func TestNewSessionTargetPrefersTheLastFocusedWindow(t *testing.T) {
	r := newTestRegistry(t)
	if _, err := r.NewSessionTarget(""); err != ErrNoWindow {
		t.Fatalf("no windows: %v", err)
	}
	r.SetWindows([]Window{
		{ID: "old", App: "Visual Studio Code", ExtHostPID: 1, Folders: []string{"/old"}, UpdatedAt: t0},
		{ID: "new", App: "Cursor", ExtHostPID: 2, Folders: []string{"/new"}, UpdatedAt: t0.Add(time.Minute)},
	})
	target, err := r.NewSessionTarget("")
	if err != nil || target.WindowID != "new" || target.Folder != "/new" || !target.New || !target.Connected {
		t.Fatalf("most recent window by default: %+v %v", target, err)
	}
	e := ev("Stop", "s1", 0)
	e.Window = "old"
	r.Apply(e)
	r.RecordFocus("s1", nil)
	target, _ = r.NewSessionTarget("")
	if target.WindowID != "old" || target.App != "Visual Studio Code" {
		t.Fatalf("the last focused window wins: %+v", target)
	}
	if st := r.Snapshot(t0); st.LastFocusWindow != "old" {
		t.Fatalf("published: %+v", st.LastFocusWindow)
	}
	target, _ = r.NewSessionTarget("new")
	if target.WindowID != "new" {
		t.Fatal("an explicit window wins over everything")
	}
	if _, err := r.NewSessionTarget("ghost"); err == nil {
		t.Fatal("an unknown window is an error")
	}
	r.SetWindows(nil)
	if _, err := r.NewSessionTarget(""); err != ErrNoWindow {
		t.Fatal("a last-focused window that went away does not count")
	}
	r.SetNotice(ErrNoWindow)
	if st := r.Snapshot(t0); st.Notice == "" || st.NoticeAt.IsZero() {
		t.Fatal("notice published")
	}
	r.SetNotice(nil)
	if st := r.Snapshot(t0); st.Notice != "" {
		t.Fatal("notice cleared")
	}
}

func TestFrontSessionFollowsTheWindowInFront(t *testing.T) {
	r := newTestRegistry(t)
	if st := r.Snapshot(t0); st.FrontWindow != "" || st.FrontSession != "" {
		t.Fatalf("nothing in front without windows: %+v", st)
	}
	tab := ev("Stop", "tab", 0)
	tab.Window, tab.ClaudePID, tab.Ancestors = "w1", 101, []int{101, 90, 80}
	r.Apply(tab)
	panel := ev("Stop", "panel", time.Second)
	panel.ClaudePID, panel.Ancestors = 102, []int{102, 7}
	r.Apply(panel)
	other := ev("Stop", "other", 2*time.Second)
	other.Window, other.ClaudePID, other.Ancestors = "w2", 103, []int{103, 95, 80}
	r.Apply(other)
	w1 := Window{ID: "w1", App: "Visual Studio Code", ExtHostPID: 7, Folders: []string{"/f"}, Terminals: []Terminal{{Name: "zsh", ShellPID: 90}}, UpdatedAt: t0}
	w2 := Window{ID: "w2", App: "Visual Studio Code", ExtHostPID: 8, Folders: []string{"/g"}, Terminals: []Terminal{{Name: "zsh", ShellPID: 95}}, UpdatedAt: t0.Add(time.Minute)}

	r.SetWindows([]Window{w1, w2})
	if st := r.Snapshot(t0); st.FrontWindow != "" || st.FrontSession != "" {
		t.Fatalf("two windows and no focus word: nobody is in front: %+v", st)
	}
	if target, err := r.NewSessionTarget(""); err != nil || target.WindowID != "w2" {
		t.Fatalf("new falls back to the most recently updated window: %+v %v", target, err)
	}

	w1.FocusedAt, w1.ActiveShellPID = t0.Add(time.Hour), 90
	if !r.SetWindows([]Window{w1, w2}) {
		t.Fatal("a focus change is a window change")
	}
	st := r.Snapshot(t0)
	if st.FrontWindow != "w1" || st.FrontSession != "tab" {
		t.Fatalf("the active tab's session is in front: %+v", st)
	}
	if target, _ := r.NewSessionTarget(""); target.WindowID != "w1" {
		t.Fatalf("new opens in the window in front: %+v", target)
	}

	w1.ActiveShellPID = 91
	r.SetWindows([]Window{w1, w2})
	if st := r.Snapshot(t0); st.FrontSession != "panel" {
		t.Fatalf("a tab with no session: the panel session is in front: %+v", st)
	}

	w1.ActiveShellPID, w1.PanelActive = 90, true
	if !r.SetWindows([]Window{w1, w2}) {
		t.Fatal("the panel becoming the active tab is a window change")
	}
	if st := r.Snapshot(t0); st.FrontSession != "panel" {
		t.Fatalf("the panel is the active tab: it wins over the active terminal: %+v", st)
	}
	w1.PanelActive = false
	r.SetWindows([]Window{w1, w2})
	if st := r.Snapshot(t0); st.FrontSession != "tab" {
		t.Fatalf("panel closed: the active terminal's session again: %+v", st)
	}

	w2.FocusedAt = t0.Add(2 * time.Hour)
	r.SetWindows([]Window{w1, w2})
	if st := r.Snapshot(t0); st.FrontWindow != "w2" || st.FrontSession != "other" {
		t.Fatalf("the newest focus wins: %+v", st)
	}

	r.RecordFocus("tab", nil)
	if st := r.Snapshot(t0); st.FrontWindow != "w1" || st.FrontSession != "tab" {
		t.Fatalf("corgi's own focus, being newer, wins: %+v", st)
	}

	r.SetWindows([]Window{w2})
	if st := r.Snapshot(t0); st.FrontWindow != "w2" {
		t.Fatalf("a lone window is the front one: %+v", st)
	}
}

func TestClosedPanelChatsLeaveTheBoard(t *testing.T) {
	r := newTestRegistry(t)
	for i, id := range []string{"old", "mid", "busy"} {
		e := ev("Stop", id, time.Duration(i)*time.Minute)
		e.ClaudePID, e.Ancestors = 200+i, []int{200 + i, 7}
		r.Apply(e)
	}
	working := ev("PreToolUse", "busy", 3*time.Minute)
	working.ClaudePID, working.Ancestors = 202, []int{202, 7}
	r.Apply(working)
	two := 2
	w := Window{ID: "w1", App: "Visual Studio Code", ExtHostPID: 7, UpdatedAt: t0}
	r.SetWindows([]Window{w})
	if len(r.Snapshot(t0).Sessions) != 3 {
		t.Fatal("a window that does not count tabs drops nothing")
	}
	w.ClaudeTabs = &two
	r.SetWindows([]Window{w})
	st := r.Snapshot(t0)
	if len(st.Sessions) != 3 {
		t.Fatalf("two tabs, two idle panel sessions and a working one: nothing to drop: %d", len(st.Sessions))
	}
	one := 1
	w.ClaudeTabs = &one
	r.SetWindows([]Window{w})
	st = r.Snapshot(t0)
	ids := ""
	for _, s := range st.Sessions {
		ids += s.ID + " "
	}
	if ids != "mid busy " {
		t.Fatalf("the quietest idle panel session goes, the working one never: %q", ids)
	}
	back := ev("Stop", "old", 10*time.Minute)
	back.ClaudePID, back.Ancestors = 200, []int{200, 7}
	r.Apply(back)
	if _, err := r.Lookup("old"); err != nil {
		t.Fatal("a dropped session returns with its next event")
	}
}

func TestUsageLimitIsNotAQuestion(t *testing.T) {
	r := newTestRegistry(t)
	r.Apply(ev("UserPromptSubmit", "s1", 0))
	limit := ev("StopFailure", "s1", time.Second)
	limit.Error, limit.Message = "rate_limit", "You've hit your session limit · resets 12:10pm (Europe/Kiev)"
	r.Apply(limit)
	s, _ := r.Lookup("s1")
	if s.Status != StatusLimited || s.Detail != "resets 12:10pm (Europe/Kiev)" {
		t.Fatalf("limited with the reset time: %s %q", s.Status, s.Detail)
	}
	if st := r.Snapshot(t0); st.NeedsInput != 0 {
		t.Fatal("a limit is not something to answer")
	}
	note := ev("Notification", "s1", 2*time.Second)
	note.Notification, note.Message = "agent_needs_input", "Usage limit reached, resets at 3pm"
	r.Apply(note)
	if s, _ := r.Lookup("s1"); s.Status != StatusLimited || s.Detail != "resets 3pm" {
		t.Fatalf("a limit notification too: %s %q", s.Status, s.Detail)
	}
	r.Apply(ev("UserPromptSubmit", "s1", 3*time.Second))
	if s, _ := r.Lookup("s1"); s.Status != StatusWorking {
		t.Fatal("the next prompt clears it")
	}
	fail := ev("StopFailure", "s1", 4*time.Second)
	fail.Error = "server_error"
	r.Apply(fail)
	if s, _ := r.Lookup("s1"); s.Status != StatusNeedsInput {
		t.Fatal("other failures still need you")
	}
}

func TestDismissFreesAFinishedSessionUntilItSpeaks(t *testing.T) {
	r := newTestRegistry(t)
	r.Apply(ev("Stop", "quiet", 0))
	busy := ev("PreToolUse", "busy", time.Second)
	busy.ClaudePID, busy.Ancestors = 101, []int{101, 90, 80}
	r.Apply(busy)
	r.Pin(0, true)
	if err := r.Dismiss("busy", t0); err == nil {
		t.Fatal("a working session is not dismissed")
	}
	if err := r.Dismiss("quiet", t0); err != nil {
		t.Fatal(err)
	}
	st := r.Snapshot(t0)
	if len(st.Sessions) != 1 || st.Slots[0].Pinned {
		t.Fatalf("gone from the board and its pin released: %+v", st.Slots)
	}
	if err := r.Dismiss("quiet", t0); err == nil {
		t.Fatal("already gone")
	}
	r.Apply(ev("UserPromptSubmit", "quiet", time.Minute))
	if _, err := r.Lookup("quiet"); err != nil {
		t.Fatal("back with its next event")
	}
}

func TestLimitResetIsFoundInsideAnErrorObject(t *testing.T) {
	limited, reset := LimitReset("rate_limit", `{"type":"rate_limit","message":"You've hit your session limit · resets 1:10pm (Europe/Kiev)"}`)
	if !limited || reset != "1:10pm (Europe/Kiev)" {
		t.Fatalf("reset from raw json: %v %q", limited, reset)
	}
	if _, reset := LimitReset("", "Usage limit reached, resets at 3pm"); reset != "3pm" {
		t.Fatalf("plain text: %q", reset)
	}
	if limited, _ := LimitReset("server_error", "boom"); limited {
		t.Fatal("not a limit")
	}
}

func TestTwinsWithTheSameTabNameFallBackToTheId(t *testing.T) {
	r := newTestRegistry(t)
	for i, id := range []string{"aaaa-1", "bbbb-2"} {
		e := ev("Stop", id, time.Duration(i)*time.Second)
		e.Window, e.ClaudePID, e.Ancestors = "w1", 300+i, []int{300 + i, 90 + i, 80}
		r.Apply(e)
	}
	r.SetWindows([]Window{{ID: "w1", ExtHostPID: 7, Terminals: []Terminal{{Name: "2.1.263", ShellPID: 90}, {Name: "2.1.263", ShellPID: 91}}, UpdatedAt: t0}})
	names := map[string]bool{}
	for _, s := range r.Snapshot(t0).Sessions {
		names[s.Display] = true
	}
	if !names["acme-api·aaaa"] || !names["acme-api·bbbb"] {
		t.Fatalf("id suffixes when the tab names match: %v", names)
	}
	r.SetWindows([]Window{{ID: "w1", ExtHostPID: 7, Terminals: []Terminal{{Name: "api", ShellPID: 90}, {Name: "web", ShellPID: 91}}, UpdatedAt: t0}})
	names = map[string]bool{}
	for _, s := range r.Snapshot(t0).Sessions {
		names[s.Display] = true
	}
	if !names["acme-api·api"] || !names["acme-api·web"] {
		t.Fatalf("tab names when they differ: %v", names)
	}
	r.SetWindows([]Window{{ID: "w1", ExtHostPID: 7, Terminals: []Terminal{{Name: "✓ acme-api 55%", ShellPID: 90}, {Name: "● acme-api", ShellPID: 91}}, UpdatedAt: t0}})
	names = map[string]bool{}
	for _, s := range r.Snapshot(t0).Sessions {
		names[s.Display] = true
	}
	if !names["acme-api·aaaa"] || !names["acme-api·bbbb"] {
		t.Fatalf("ids when the tabs carry corgi's own titles: %v", names)
	}
	titled := ev("Stop", "aaaa-1", 5*time.Second)
	titled.Title = "Order emails"
	r.Apply(titled)
	names = map[string]bool{}
	for _, s := range r.Snapshot(t0).Sessions {
		names[s.Display] = true
	}
	if !names["acme-api·Order emails"] {
		t.Fatalf("the chat title when there is one: %v", names)
	}
	r.SetWindows([]Window{{ID: "w1", ExtHostPID: 7, Terminals: []Terminal{{Name: "✻ Order emails", ShellPID: 90}, {Name: "✻ Refund flow", ShellPID: 91}}, UpdatedAt: t0}})
	names = map[string]bool{}
	for _, s := range r.Snapshot(t0).Sessions {
		names[s.Display] = true
	}
	if !names["acme-api·Order emails"] || !names["acme-api·bbbb"] {
		t.Fatalf("glyph-named tabs are skipped: %v", names)
	}
}

func TestToolSubjectPendingAndContext(t *testing.T) {
	r := newTestRegistry(t)
	r.Apply(ev("SessionStart", "s1", 0))
	pre := ev("PreToolUse", "s1", time.Second)
	pre.Tool, pre.Subject = "Edit", "registry.go"
	r.Apply(pre)
	if s, _ := r.Lookup("s1"); s.Detail != "Edit registry.go" || s.Pending != nil {
		t.Fatalf("tool line carries the subject, got %+v", s)
	}
	perm := ev("PermissionRequest", "s1", 2*time.Second)
	perm.Tool, perm.Subject, perm.Risk = "Bash", "go test", "reads"
	r.Apply(perm)
	s, _ := r.Lookup("s1")
	if s.Pending == nil || s.Pending.Tool != "Bash" || s.Pending.Subject != "go test" || s.Detail != "permission: Bash go test" {
		t.Fatalf("permission sets pending, got %+v", s)
	}
	if st := r.Snapshot(t0.Add(3 * time.Second)); st.Slots[0].Pending != "Bash" || st.Slots[0].Risk != "reads" {
		t.Fatalf("slot names the pending tool and its risk, got %+v", st.Slots[0])
	}
	post := ev("PostToolUse", "s1", 3*time.Second)
	post.Tool = "Bash"
	post.Context = &usage.Context{Tokens: 90_000, Window: 200_000, Percent: 45}
	r.Apply(post)
	s, _ = r.Lookup("s1")
	if s.Pending != nil || s.Detail != "" || s.Context == nil || s.Context.Percent != 45 {
		t.Fatalf("tool done clears pending and keeps context, got %+v", s)
	}
	if st := r.Snapshot(t0.Add(4 * time.Second)); st.Slots[0].Context != 45 {
		t.Fatalf("slot carries context percent, got %+v", st.Slots[0])
	}
}

func TestNoteAndAccounts(t *testing.T) {
	r := newTestRegistry(t)
	r.Apply(ev("Stop", "s1", 0))
	if err := r.SetNote("s1", "  waiting on review  "); err != nil {
		t.Fatal(err)
	}
	if st := r.Snapshot(t0); st.Sessions[0].Note != "waiting on review" || st.Slots[0].Note != "waiting on review" {
		t.Fatalf("note shows on session and slot: %+v", st.Slots[0])
	}
	accounts := []Account{{Profile: "default"}, {Profile: "work", ConfigDir: "/home/me/.claude-work"}}
	if !r.SetAccounts(accounts) {
		t.Fatal("first accounts are a change")
	}
	if r.SetAccounts([]Account{{Profile: "default"}, {Profile: "work", ConfigDir: "/home/me/.claude-work"}}) {
		t.Fatal("same accounts are not a change")
	}
	st := r.Snapshot(t0)
	if len(st.Accounts) != 2 || st.Accounts[0].Sessions != 1 || st.Accounts[1].Sessions != 0 {
		t.Fatalf("accounts count their sessions: %+v", st.Accounts)
	}
	if err := r.Dismiss("s1", t0); err != nil {
		t.Fatal(err)
	}
}

func TestOnTransitionSeesEveryChange(t *testing.T) {
	r := newTestRegistry(t)
	var seen []string
	r.OnTransition = func(s Session, from, to Status, _ time.Time) { seen = append(seen, string(from)+">"+string(to)) }
	r.Apply(ev("SessionStart", "s1", 0))
	r.Apply(ev("UserPromptSubmit", "s1", time.Second))
	fail := ev("StopFailure", "s1", 2*time.Second)
	fail.Error, fail.Message = "rate_limit", "You've hit your session limit · resets 6:10pm"
	r.Apply(fail)
	resume := ev("Notification", "s1", 3*time.Second)
	resume.Notification = "quota_auto_resume_fired"
	r.Apply(resume)
	want := "unknown>done done>working working>limited limited>working"
	if got := strings.Join(seen, " "); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestTheModelTravelsWithTheSessionAndSaysWhoResumedIt(t *testing.T) {
	r := newTestRegistry(t)

	start := ev("SessionStart", "s1", 0)
	start.Model = "claude-fable-5-1"
	r.Apply(start)

	s, err := r.Lookup("s1")
	if err != nil || s.Model != "claude-fable-5-1" {
		t.Fatalf("model = %q, %v", s.Model, err)
	}

	limit := ev("Notification", "s1", time.Minute)
	limit.Notification, limit.Message = "agent_needs_input", "Usage limit reached, resets at 3pm"
	r.Apply(limit)
	if status(t, r, "s1") != StatusLimited {
		t.Fatal("the limit must register")
	}

	prompt := ev("UserPromptSubmit", "s1", 2*time.Minute)
	prompt.Model = "claude-opus-5"
	r.Apply(prompt)

	s, _ = r.Lookup("s1")
	if s.Model != "claude-opus-5" {
		t.Fatalf("a prompt on a different model must move the session to it: %q", s.Model)
	}
	if s.ResumedBy != "person" {
		t.Fatalf("a person typing must be recorded as such: %q", s.ResumedBy)
	}

	again := ev("Notification", "s1", 3*time.Minute)
	again.Notification, again.Message = "agent_needs_input", "Usage limit reached, resets at 5pm"
	r.Apply(again)
	if got, _ := r.Lookup("s1"); got.ResumedBy != "" {
		t.Fatalf("a fresh limit must clear who resumed the last one: %q", got.ResumedBy)
	}

	auto := ev("Notification", "s1", 4*time.Minute)
	auto.Notification = "quota_auto_resume_fired"
	r.Apply(auto)
	if got, _ := r.Lookup("s1"); got.ResumedBy != "clock" {
		t.Fatalf("the runtime picking the turn up is the clock: %q", got.ResumedBy)
	}
}

func TestModelLabelIsTheNamePeopleUse(t *testing.T) {
	for id, want := range map[string]string{
		"claude-fable-5-1":          "Fable",
		"claude-opus-5":             "Opus",
		"claude-sonnet-5":           "Sonnet",
		"claude-haiku-4-5-20251001": "Haiku",
		"something-else":            "something-else",
	} {
		if got := ModelLabel(id); got != want {
			t.Errorf("ModelLabel(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestTheModelComesFromTheContextTheHookAlreadySends(t *testing.T) {
	r := newTestRegistry(t)
	stop := ev("Stop", "s1", time.Minute)
	stop.Context = &usage.Context{Tokens: 1000, Window: 200000, Percent: 1, Model: "claude-fable-5-1"}
	r.Apply(ev("SessionStart", "s1", 0))
	r.Apply(stop)

	if s, _ := r.Lookup("s1"); s.Model != "claude-fable-5-1" {
		t.Fatalf("the context gauge already knows the model: %q", s.Model)
	}
}

func TestTmuxPaneBindsATmuxHost(t *testing.T) {
	r := newTestRegistry(t)
	inTmux := ev("SessionStart", "tmux", 0)
	inTmux.ClaudePID, inTmux.Ancestors, inTmux.TermProgram, inTmux.TmuxPane = 700, []int{700}, "tmux", "%3"
	oldTmux := ev("SessionStart", "old-tmux", 0)
	oldTmux.ClaudePID, oldTmux.Ancestors, oldTmux.TmuxPane = 710, []int{710}, "%4"
	for _, e := range []Event{inTmux, oldTmux} {
		r.Apply(e)
	}
	for _, id := range []string{"tmux", "old-tmux"} {
		got, _ := r.Lookup(id)
		if got.Host.Kind != HostTmux || got.Host.Pane == "" {
			t.Fatalf("%s: a TMUX_PANE binds a tmux host: %+v", id, got.Host)
		}
	}
	target, err := r.Focus("tmux")
	if err != nil || target.Kind != HostTmux || target.Pane != "%3" {
		t.Fatalf("focus carries the pane: %+v %v", target, err)
	}
}

func TestFrontSessionIsTheNamedChatTab(t *testing.T) {
	r := newTestRegistry(t)
	first := ev("Stop", "first", 0)
	first.ClaudePID, first.Ancestors, first.Title = 201, []int{201, 7}, "ABC-12 form builder"
	r.Apply(first)
	second := ev("Stop", "second", time.Second)
	second.ClaudePID, second.Ancestors, second.Title = 202, []int{202, 7}, "Group chat technical design"
	r.Apply(second)
	w := Window{ID: "w1", App: "Visual Studio Code", ExtHostPID: 7, Folders: []string{"/f"}, FocusedAt: t0.Add(time.Hour), PanelActive: true, UpdatedAt: t0}
	r.SetWindows([]Window{w})
	if st := r.Snapshot(t0); st.FrontSession != "second" {
		t.Fatalf("no tab named: the busiest panel is in front: %+v", st)
	}
	w.ActiveClaudeTab = "ABC-12 form builder"
	if !r.SetWindows([]Window{w}) {
		t.Fatal("the tab in front changing is a window change")
	}
	if st := r.Snapshot(t0); st.FrontSession != "first" {
		t.Fatalf("the chat tab in front names its session: %+v", st)
	}
	w.ActiveClaudeTab = "Group chat technical…"
	r.SetWindows([]Window{w})
	if st := r.Snapshot(t0); st.FrontSession != "second" {
		t.Fatalf("a shortened tab label still names its session: %+v", st)
	}
	w.ActiveClaudeTab = "Claude Code"
	r.SetWindows([]Window{w})
	if st := r.Snapshot(t0); st.FrontSession != "second" {
		t.Fatalf("a label naming no session falls back to the busiest panel: %+v", st)
	}
}

func TestATurnThatEndsWithWorkInTheBackgroundSaysSo(t *testing.T) {
	r := newTestRegistry(t)
	r.Apply(ev("UserPromptSubmit", "s1", 0))
	stop := ev("Stop", "s1", time.Second)
	stop.Background = 2
	r.Apply(stop)
	if s, _ := r.Lookup("s1"); s.Status != StatusDone || s.Background != 2 || s.Detail != "2 tasks still running in the background" {
		t.Fatalf("done, and the board says the watchers will bring it back: %+v", s)
	}
	r.Apply(ev("UserPromptSubmit", "s1", 2*time.Second))
	r.Apply(ev("Stop", "s1", 3*time.Second))
	if s, _ := r.Lookup("s1"); s.Detail != "" || s.Background != 0 {
		t.Fatalf("nothing left running, nothing said: %+v", s)
	}
}

func TestClaudeCodeGivingUpItsWaitMakesTheSessionDueNow(t *testing.T) {
	for _, kind := range []string{"quota_auto_resume_stale", "quota_auto_resume_disabled"} {
		r := newTestRegistry(t)
		r.Apply(ev("SessionStart", "s1", 0))
		r.Apply(ev("UserPromptSubmit", "s1", time.Second))
		fail := ev("StopFailure", "s1", 2*time.Second)
		fail.Error, fail.Message = "rate_limit", "You've hit your 5-hour limit · Your 5-hour limit resets 6:10pm"
		r.Apply(fail)
		s, _ := r.Lookup("s1")
		if s.Status != StatusLimited || !s.ResumeAt.IsZero() || s.Detail != "resets 6:10pm" {
			t.Fatalf("%s: limited with no plan yet: %+v", kind, s)
		}
		gaveUp := ev("Notification", "s1", 3*time.Hour)
		gaveUp.Notification = kind
		r.Apply(gaveUp)
		s, _ = r.Lookup("s1")
		if s.Status != StatusLimited || !s.ResumeAt.Equal(gaveUp.At) {
			t.Fatalf("%s: the session is still limited and due at once: %+v", kind, s)
		}
		if s.Detail == "resets 6:10pm" {
			t.Fatalf("%s: the detail says what happened: %q", kind, s.Detail)
		}
	}
	// A session that is not limited ignores the notice.
	r := newTestRegistry(t)
	r.Apply(ev("SessionStart", "s1", 0))
	r.Apply(ev("UserPromptSubmit", "s1", time.Second))
	n := ev("Notification", "s1", 2*time.Second)
	n.Notification = "quota_auto_resume_stale"
	r.Apply(n)
	if s, _ := r.Lookup("s1"); s.Status != StatusWorking || !s.ResumeAt.IsZero() {
		t.Fatalf("a working session has nothing to resume: %+v", s)
	}
}

func TestAListenerMayAskTheBoardBack(t *testing.T) {
	r := newTestRegistry(t)
	asked := 0
	r.OnTransition = func(Session, Status, Status, time.Time) { asked += len(r.Sessions()) }
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Apply(ev("SessionStart", "s1", 0))
		r.Apply(ev("UserPromptSubmit", "s1", time.Second))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the board waits on its own lock while its listener reads it")
	}
	if asked != 2 {
		t.Fatalf("the listener read the board %d times, want 2", asked)
	}
}
