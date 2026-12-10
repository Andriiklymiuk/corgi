// Package idea is one page per thing you want built, and the conversation
// around it. The page is markdown on disk; the conversation is comments
// anchored to a quote of the page (so a highlight survives the page being
// rewritten), with replies, a status each, and files beside them. People
// and agents both write in it; the agent's answers and the changes it made
// to the page are kept in the same file, so nothing said is lost.
//
//	<agentDir>/ideas/<slug>/idea.md        the page
//	<agentDir>/ideas/<slug>/meta.json      name, tags, workspace, key, tasks
//	<agentDir>/ideas/<slug>/comments.json  every comment, reply and status
//	<agentDir>/ideas/<slug>/files/         attachments
//	<agentDir>/ideas/changed               touched on every change, for streams
package idea

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"andriiklymiuk/corgi/utils/atomicfile"
)

const (
	// Comment statuses, in the order a comment moves through them.
	StatusOpen     = "open"     // waits on the agent (or on a person, for a proposal)
	StatusAnswered = "answered" // the agent replied; the page did not change
	StatusFixed    = "fixed"    // the agent changed the page for it
	StatusResolved = "resolved" // a person closed it

	// Comment kinds.
	KindComment  = "comment"  // a person's remark on the page
	KindProposal = "proposal" // the agent's own suggestion, for a person to accept or dismiss

	// Idea statuses.
	Draft    = "draft"
	Approved = "approved"
	Building = "building"
	Built    = "built"

	// Page types: what the agent writes, and how it is read.
	TypeIdea = "idea" // a thing to build from nothing: pitch, users, screens, data, infra
	TypeSpec = "spec" // a feature in an existing product: goals, stories, flows, changes
	TypeHLD  = "hld"  // a high-level design: architecture, components, data flow, risks
	TypeRFC  = "rfc"  // a proposal to decide on: problem, proposal, alternatives, impact

	// Agent is the author name the agent's replies and proposals carry.
	Agent = "agent"

	// MockName is the clickable mockup the agent draws from the page.
	MockName = "mock.html"

	DocName      = "idea.md"
	MetaName     = "meta.json"
	CommentsName = "comments.json"
	FilesDir     = "files"
	HistoryDir   = "history"
	ChangedName  = "changed"

	// MaxRevisions is how many earlier versions of the page are kept.
	MaxRevisions = 50

	MaxDoc     = 400 << 10
	MaxComment = 8000
	MaxFile    = 8 << 20
	// A page's files, together: a link holder may attach, not fill the disk.
	MaxFiles      = 200
	MaxFilesBytes = 64 << 20
)

var (
	ErrNotFound   = errors.New("no such idea page")
	ErrNoComment  = errors.New("no such comment")
	ErrNoRevision = errors.New("no such revision")
)

// Meta is what the page is about, in a form a board or a list can show.
// Ticket is one piece of the split: how the page becomes work. ID is its
// place in the list (1-based); After names the ones it waits for. Once on
// the board or in the tracker, Ref, URL and State say where it stands.
type Ticket struct {
	ID      int      `json:"id"`
	Title   string   `json:"title"`
	Body    string   `json:"body,omitempty"`
	After   []int    `json:"after,omitempty"`
	Touches []string `json:"touches,omitempty"`
	Checks  []string `json:"checks,omitempty"`
	Ref     string   `json:"ref,omitempty"`
	URL     string   `json:"url,omitempty"`
	State   string   `json:"state,omitempty"`
	// Task is the board task (TASK-n) this ticket became, kept when Ref
	// moves to the tracker's key, so the board's state still reaches it.
	Task string `json:"task,omitempty"`
}

// Revision is an earlier version of the page: who changed it away from
// that version, why, and when. The text sits in history/<id>.md.
type Revision struct {
	ID    int       `json:"id"`
	At    time.Time `json:"at"`
	By    string    `json:"by,omitempty"`
	Note  string    `json:"note,omitempty"`
	Bytes int       `json:"bytes"`
}

// Link is something the page was sent to: an epic, a tracker ticket, a
// Confluence page.
type Link struct {
	Kind  string    `json:"kind"`
	ID    string    `json:"id,omitempty"`
	Ref   string    `json:"ref"`
	URL   string    `json:"url,omitempty"`
	Title string    `json:"title,omitempty"`
	At    time.Time `json:"at"`
}

// Approval is one person's sign-off on the page as it read at revision Rev;
// a change to the page after it leaves it standing for the older text only.
type Approval struct {
	By  string    `json:"by"`
	At  time.Time `json:"at"`
	Rev int       `json:"rev"`
	// Owner is a sign-off from this machine or a paired device, not the link.
	Owner bool `json:"owner,omitempty"`
}

// Decision is one settled thing: a thread resolved, or a line someone wrote.
// Comment is the thread it came from, 0 when written by hand.
type Decision struct {
	Comment int       `json:"comment,omitempty"`
	Text    string    `json:"text"`
	By      string    `json:"by,omitempty"`
	At      time.Time `json:"at"`
}

type Meta struct {
	Type      string   `json:"type,omitempty"`
	Slug      string   `json:"slug"`
	Title     string   `json:"title"`
	Name      string   `json:"name,omitempty"`
	Tags      []string `json:"tags,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	Workspace string   `json:"workspace,omitempty"`
	// Home is the folder in the workspace that holds the page, when it is
	// kept there (<workspace>/.corgi/ideas/<name>); never written to disk.
	Home string `json:"home,omitempty"`
	// Source is the file the page was shared from, so sharing it again
	// updates this page instead of making another.
	Source string `json:"source,omitempty"`
	Status string `json:"status"`
	By     string `json:"by,omitempty"`
	Model  string `json:"model,omitempty"`
	// Key is the share key in the open link; "" means the page is not open
	// and only a paired device or the dashboard may read it. KeyUntil, when
	// set, is when the link stops working; ReadOnly links read, never write.
	Key      string    `json:"key,omitempty"`
	KeyUntil time.Time `json:"keyUntil,omitempty"`
	ReadOnly bool      `json:"readOnly,omitempty"`
	// Auto lets the agent answer new comments on its own.
	Auto bool `json:"auto"`
	// Hidden keeps the page out of the lists on this machine until it is
	// shown again; nothing about the page itself changes.
	Hidden bool `json:"hidden,omitempty"`
	// Tasks are the board tasks made from this page, in order.
	Tasks []int `json:"tasks,omitempty"`
	// Plan is the plan (P-n) that works through the tasks, once built.
	Plan int `json:"plan,omitempty"`
	// Tickets is the proposed split of the page into work, kept in step by
	// the agent; Sent is where the page went (an epic, a Confluence page).
	Tickets   []Ticket  `json:"tickets,omitempty"`
	SplitBy   string    `json:"splitBy,omitempty"`
	Sent      []Link    `json:"sent,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	// Answering is set while the agent is working through open comments.
	Answering bool `json:"answering,omitempty"`
	// Revisions are the page's earlier versions, oldest first.
	Revisions []Revision `json:"revisions,omitempty"`
	// Approvals are sign-offs; Needed of them on the current text make the
	// page approved, and BuildWhenApproved hands it to the agents then.
	Approvals         []Approval `json:"approvals,omitempty"`
	Needed            int        `json:"needed,omitempty"`
	BuildWhenApproved bool       `json:"buildWhenApproved,omitempty"`
	Decisions         []Decision `json:"decisions,omitempty"`
	// Mock is the mockup file under files/, once drawn; Mocking while it is.
	Mock    string    `json:"mock,omitempty"`
	MockAt  time.Time `json:"mockAt,omitempty"`
	Mocking bool      `json:"mocking,omitempty"`
}

// Anchor is where on the page a comment sits: the words highlighted, with
// a little of what came before and after so the spot is found again after
// the page changes. A comment with no anchor is about the page as a whole.
type Anchor struct {
	Quote   string `json:"quote"`
	Prefix  string `json:"prefix,omitempty"`
	Suffix  string `json:"suffix,omitempty"`
	Heading string `json:"heading,omitempty"`
}

type Attachment struct {
	Name string `json:"name"`
	Path string `json:"path"` // relative to the idea's directory
	Type string `json:"type,omitempty"`
	Size int64  `json:"size"`
}

type Reply struct {
	ID    int          `json:"id"`
	By    string       `json:"by"`
	Text  string       `json:"text"`
	At    time.Time    `json:"at"`
	Files []Attachment `json:"files,omitempty"`
	Links []string     `json:"links,omitempty"`
	// Changed says this reply came with a change to the page.
	Changed bool `json:"changed,omitempty"`
	// Guest says it came through the shared link, so By is what they typed.
	Guest bool `json:"guest,omitempty"`
}

type Comment struct {
	ID      int          `json:"id"`
	Kind    string       `json:"kind"`
	By      string       `json:"by"`
	Text    string       `json:"text"`
	Anchor  *Anchor      `json:"anchor,omitempty"`
	Status  string       `json:"status"`
	At      time.Time    `json:"at"`
	Updated time.Time    `json:"updatedAt"`
	Files   []Attachment `json:"files,omitempty"`
	Links   []string     `json:"links,omitempty"`
	Replies []Reply      `json:"replies,omitempty"`
	Guest   bool         `json:"guest,omitempty"`
}

type Comments struct {
	Next     int       `json:"next"`
	Comments []Comment `json:"comments"`
}

// Idea is one page with everything around it, loaded.
type Idea struct {
	Dir      string
	Meta     Meta
	Doc      string
	Comments Comments
	// ChangeBy and ChangeNote say who is changing the page in this Update
	// and why; they name the revision kept when the text changes.
	ChangeBy, ChangeNote string
}

var mu sync.Mutex

func Root(agentDir string) string { return filepath.Join(agentDir, "ideas") }

func Dir(agentDir, slug string) string { return filepath.Join(Root(agentDir), slug) }

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// Types is every page type, the default first.
var Types = []string{TypeIdea, TypeSpec, TypeHLD, TypeRFC}

// ValidType says whether t names a page type.
func ValidType(t string) bool {
	for _, k := range Types {
		if k == t {
			return true
		}
	}
	return false
}

// ValidTypeName says whether t can name a page type: a built-in one, or a
// team's own template (prd, postmortem).
func ValidTypeName(t string) bool {
	return ValidType(t) || (t != "" && len(t) <= 32 && slugPattern.MatchString(t))
}

// FindTicket is the ticket with that id.
func (m Meta) FindTicket(id int) (Ticket, bool) {
	for _, t := range m.Tickets {
		if t.ID == id {
			return t, true
		}
	}
	return Ticket{}, false
}

// ValidSlug says whether s can name an idea's directory.
func ValidSlug(s string) bool { return slugPattern.MatchString(s) }

// Slugify is the directory name for a title: lowercase words joined by
// dashes, at most 48 characters, never empty.
func Slugify(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case unicode.IsLetter(r) && r < 128, unicode.IsDigit(r) && r < 128:
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	if s == "" {
		s = "idea"
	}
	return s
}

// NewKey is a share key: what the open link carries.
func NewKey() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// Create writes a new idea. The slug is taken from title when slug is "",
// and made unique with a number when it is taken.
func Create(agentDir, slug, title, doc string, meta Meta, now time.Time) (*Idea, error) {
	mu.Lock()
	defer mu.Unlock()
	if slug == "" {
		slug = Slugify(firstNonEmpty(meta.Name, title))
	}
	if !ValidSlug(slug) {
		return nil, fmt.Errorf("%q cannot name an idea: lowercase letters, digits and dashes", slug)
	}
	base := slug
	for n := 2; ; n++ {
		if _, err := os.Lstat(Dir(agentDir, slug)); os.IsNotExist(err) {
			break
		}
		slug = fmt.Sprintf("%s-%d", base, n)
	}
	if strings.TrimSpace(title) == "" {
		return nil, fmt.Errorf("an idea needs a title")
	}
	if len(doc) > MaxDoc {
		return nil, fmt.Errorf("the page is too long")
	}
	meta.Slug = slug
	meta.Title = strings.TrimSpace(title)
	if meta.Status == "" {
		meta.Status = Draft
	}
	if !ValidTypeName(meta.Type) {
		meta.Type = TypeIdea
	}
	for i := range meta.Tickets {
		meta.Tickets[i].ID = i + 1
	}
	if meta.Key == "" {
		meta.Key = NewKey()
	}
	meta.CreatedAt, meta.UpdatedAt = now, now
	dir := Dir(agentDir, slug)
	if err := os.MkdirAll(filepath.Join(dir, FilesDir), 0o700); err != nil {
		return nil, err
	}
	id := &Idea{Dir: dir, Meta: meta, Doc: doc, Comments: Comments{Next: 1, Comments: []Comment{}}}
	if err := id.saveLocked(agentDir); err != nil {
		return nil, err
	}
	return id, nil
}

// Load reads one idea by slug.
func Load(agentDir, slug string) (*Idea, error) {
	if !ValidSlug(slug) {
		return nil, fmt.Errorf("%w: %q", ErrNotFound, slug)
	}
	dir := Dir(agentDir, slug)
	raw, err := os.ReadFile(filepath.Join(dir, MetaName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s - corgi idea list", ErrNotFound, slug)
		}
		return nil, err
	}
	id := &Idea{Dir: dir}
	if err := json.Unmarshal(raw, &id.Meta); err != nil {
		return nil, fmt.Errorf("%s: %v", filepath.Join(dir, MetaName), err)
	}
	id.Meta.Slug = slug
	if home, ok := Home(agentDir, slug); ok {
		readLocal(agentDir, slug).fill(&id.Meta)
		id.Meta.Home = shownHome(home)
	}
	if doc, err := os.ReadFile(filepath.Join(dir, DocName)); err == nil {
		id.Doc = string(doc)
	}
	id.Comments = Comments{Next: 1, Comments: []Comment{}}
	if raw, err := os.ReadFile(filepath.Join(dir, CommentsName)); err == nil {
		_ = json.Unmarshal(raw, &id.Comments)
	}
	if id.Comments.Comments == nil {
		id.Comments.Comments = []Comment{}
	}
	if id.Comments.Next < 1 {
		id.Comments.Next = 1
	}
	for _, c := range id.Comments.Comments {
		if c.ID >= id.Comments.Next {
			id.Comments.Next = c.ID + 1
		}
		for _, r := range c.Replies {
			if r.ID >= id.Comments.Next {
				id.Comments.Next = r.ID + 1
			}
		}
	}
	return id, nil
}

// List is every idea's meta, newest change first. Only meta.json is read:
// a loop that looks every few seconds must not read every page's text.
func List(agentDir string) []Meta {
	entries, err := os.ReadDir(Root(agentDir))
	if err != nil {
		return nil
	}
	var out []Meta
	for _, e := range entries {
		if !ValidSlug(e.Name()) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(Root(agentDir), e.Name(), MetaName))
		if err != nil {
			continue
		}
		var m Meta
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		m.Slug = e.Name()
		if home, ok := Home(agentDir, e.Name()); ok {
			readLocal(agentDir, e.Name()).fill(&m)
			m.Home = shownHome(home)
		}
		out = append(out, m)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

// Save writes meta, page and comments, and marks the change.
func (id *Idea) Save(agentDir string) error {
	mu.Lock()
	defer mu.Unlock()
	return id.saveLocked(agentDir)
}

func (id *Idea) saveLocked(agentDir string) error {
	if err := os.MkdirAll(id.Dir, 0o700); err != nil {
		return err
	}
	kept := id.Meta
	kept.Home = ""
	mode := os.FileMode(0o600)
	if _, shared := Home(agentDir, id.Meta.Slug); shared {
		mode = 0o644
		if err := writeLocal(agentDir, id.Meta.Slug, takeLocal(&kept)); err != nil {
			return err
		}
	}
	meta, err := json.MarshalIndent(kept, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicfile.Write(filepath.Join(id.Dir, MetaName), meta, mode); err != nil {
		return err
	}
	if err := atomicfile.Write(filepath.Join(id.Dir, DocName), []byte(id.Doc), mode); err != nil {
		return err
	}
	comments, err := json.MarshalIndent(id.Comments, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicfile.Write(filepath.Join(id.Dir, CommentsName), comments, mode); err != nil {
		return err
	}
	Touch(agentDir)
	return nil
}

// Touch marks that some idea changed, for whoever streams changes.
func Touch(agentDir string) {
	_ = os.MkdirAll(Root(agentDir), 0o700)
	_ = os.WriteFile(filepath.Join(Root(agentDir), ChangedName), []byte(time.Now().Format(time.RFC3339Nano)+"\n"), 0o600)
}

// Update loads, changes and saves one idea under the lock, so two writers
// (a phone and the agent) never lose each other's comments.
func Update(agentDir, slug string, fn func(*Idea) error) (*Idea, error) {
	mu.Lock()
	defer mu.Unlock()
	id, err := Load(agentDir, slug)
	if err != nil {
		return nil, err
	}
	before := id.Doc
	if err := fn(id); err != nil {
		return nil, err
	}
	id.Meta.UpdatedAt = time.Now()
	if id.Doc != before {
		if err := id.keepRevision(before, id.Meta.UpdatedAt); err != nil {
			return nil, err
		}
		if id.Meta.Status == Approved && !id.Meta.IsApproved() {
			id.Meta.Status = Draft
		}
	}
	return id, id.saveLocked(agentDir)
}

// keepRevision files the page as it was before this change, so a reader
// can see what moved and who moved it. Beyond MaxRevisions the oldest go.
func (id *Idea) keepRevision(before string, now time.Time) error {
	if err := os.MkdirAll(filepath.Join(id.Dir, HistoryDir), 0o700); err != nil {
		return err
	}
	n := 1
	for _, r := range id.Meta.Revisions {
		if r.ID >= n {
			n = r.ID + 1
		}
	}
	if err := atomicfile.Write(filepath.Join(id.Dir, HistoryDir, fmt.Sprintf("%d.md", n)), []byte(before), 0o600); err != nil {
		return err
	}
	id.Meta.Revisions = append(id.Meta.Revisions, Revision{ID: n, At: now, By: author(id.ChangeBy), Note: clip(strings.TrimSpace(id.ChangeNote), 200), Bytes: len(before)})
	for len(id.Meta.Revisions) > MaxRevisions {
		old := id.Meta.Revisions[0]
		_ = os.Remove(filepath.Join(id.Dir, HistoryDir, fmt.Sprintf("%d.md", old.ID)))
		id.Meta.Revisions = id.Meta.Revisions[1:]
	}
	return nil
}

// RevisionDoc is the page as it was at that revision.
func (id *Idea) RevisionDoc(n int) (Revision, string, error) {
	for _, r := range id.Meta.Revisions {
		if r.ID == n {
			data, err := os.ReadFile(filepath.Join(id.Dir, HistoryDir, fmt.Sprintf("%d.md", n)))
			if err != nil {
				return r, "", fmt.Errorf("revision %d is gone", n)
			}
			return r, string(data), nil
		}
	}
	return Revision{}, "", fmt.Errorf("%w: revision %d", ErrNoRevision, n)
}

// SetDoc replaces the page; a by of Agent means the agent rewrote it.
func (id *Idea) SetDoc(doc string, now time.Time) error {
	if len(doc) > MaxDoc {
		return fmt.Errorf("the page is too long")
	}
	before := id.Doc
	id.Doc = doc
	id.Meta.UpdatedAt = now
	id.writeBackToSource(before)
	return nil
}

// writeBackToSource keeps the file the page was shared from in step: the
// new text goes there too, unless the file was changed on its own since -
// then the person's edit wins, and sharing the file again brings it in.
func (id *Idea) writeBackToSource(before string) {
	if id.Meta.Source == "" || before == id.Doc {
		return
	}
	info, err := os.Lstat(id.Meta.Source)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	cur, err := os.ReadFile(id.Meta.Source)
	if err != nil || strings.TrimRight(string(cur), "\n") != strings.TrimRight(before, "\n") {
		return
	}
	_ = atomicfile.Write(id.Meta.Source, []byte(id.Doc), info.Mode().Perm())
}

// AddComment adds a comment by a person (kind comment) or the agent (kind
// proposal). An anchor whose quote is empty is dropped: the comment is
// about the page as a whole.
func (id *Idea) AddComment(kind, by, text string, anchor *Anchor, files []Attachment, links []string, now time.Time) (Comment, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(files) == 0 && len(links) == 0 {
		return Comment{}, fmt.Errorf("a comment needs some words")
	}
	if len(text) > MaxComment {
		return Comment{}, fmt.Errorf("a comment is under %d characters", MaxComment)
	}
	if kind != KindProposal {
		kind = KindComment
	}
	if anchor != nil {
		anchor.Quote = strings.TrimSpace(anchor.Quote)
		if anchor.Quote == "" {
			anchor = nil
		} else {
			anchor.Quote = clip(anchor.Quote, 600)
			anchor.Prefix = clip(anchor.Prefix, 80)
			anchor.Suffix = clip(anchor.Suffix, 80)
			anchor.Heading = clip(anchor.Heading, 120)
		}
	}
	c := Comment{ID: id.Comments.Next, Kind: kind, By: author(by), Text: text, Anchor: anchor, Status: StatusOpen,
		At: now, Updated: now, Files: files, Links: cleanLinks(links)}
	id.Comments.Next++
	id.Comments.Comments = append(id.Comments.Comments, c)
	id.Meta.UpdatedAt = now
	return c, nil
}

// Reply adds a reply under a comment. The agent's reply moves an open
// comment to answered, or to fixed when changed is set; a person's reply
// to a resolved or answered comment reopens it, since there is more to say.
func (id *Idea) Reply(commentID int, by, text string, changed bool, files []Attachment, links []string, now time.Time) (Reply, error) {
	text = strings.TrimSpace(text)
	if text == "" && len(files) == 0 && len(links) == 0 {
		return Reply{}, fmt.Errorf("a reply needs some words")
	}
	if len(text) > MaxComment {
		return Reply{}, fmt.Errorf("a reply is under %d characters", MaxComment)
	}
	c := id.find(commentID)
	if c == nil {
		return Reply{}, fmt.Errorf("%w %d", ErrNoComment, commentID)
	}
	r := Reply{ID: id.Comments.Next, By: author(by), Text: text, At: now, Changed: changed, Files: files, Links: cleanLinks(links)}
	id.Comments.Next++
	c.Replies = append(c.Replies, r)
	c.Updated = now
	switch {
	case r.By == Agent && changed:
		c.Status = StatusFixed
	case r.By == Agent && c.Status == StatusOpen:
		c.Status = StatusAnswered
	case r.By != Agent && c.Status != StatusOpen:
		c.Status = StatusOpen
	}
	id.Meta.UpdatedAt = now
	return r, nil
}

// SetStatus moves a comment: a person resolves or reopens, the agent
// answers or fixes.
func (id *Idea) SetStatus(commentID int, status string, now time.Time) (Comment, error) {
	switch status {
	case StatusOpen, StatusAnswered, StatusFixed, StatusResolved:
	default:
		return Comment{}, fmt.Errorf("a status is open, answered, fixed or resolved")
	}
	c := id.find(commentID)
	if c == nil {
		return Comment{}, fmt.Errorf("%w %d", ErrNoComment, commentID)
	}
	was := c.Status
	c.Status = status
	c.Updated = now
	id.Meta.UpdatedAt = now
	switch {
	case status == StatusResolved && was != StatusResolved:
		if text := decisionFor(*c); text != "" {
			id.Meta.Decisions = append(id.Meta.Decisions, Decision{Comment: c.ID, Text: text, By: c.By, At: now})
		}
	case status != StatusResolved && was == StatusResolved:
		id.dropDecision(c.ID)
	}
	return *c, nil
}

// decisionFor is the line a resolved thread leaves: what the agent said it
// did, or for a proposal nobody took, that it was not taken.
func decisionFor(c Comment) string {
	accepted := false
	last := ""
	for _, r := range c.Replies {
		if r.By == Agent {
			last = r.Text
		} else {
			accepted = true
		}
	}
	switch {
	case c.Kind == KindProposal && !accepted:
		return "Not doing: " + firstSentence(c.Text)
	case last != "":
		return firstSentence(last)
	}
	return firstSentence(c.Text)
}

func firstSentence(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	for i, r := range s {
		if (r == '.' || r == '!' || r == '?') && (i+1 == len(s) || s[i+1] == ' ') && i > 20 {
			return clip(s[:i+1], 240)
		}
	}
	return clip(s, 240)
}

func (id *Idea) dropDecision(commentID int) {
	kept := id.Meta.Decisions[:0]
	for _, d := range id.Meta.Decisions {
		if d.Comment != commentID {
			kept = append(kept, d)
		}
	}
	id.Meta.Decisions = kept
}

// Decide adds a decision written by hand, or replaces the one a thread left.
func (id *Idea) Decide(text, by string, commentID int, now time.Time) (Decision, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Decision{}, fmt.Errorf("a decision needs some words")
	}
	if commentID > 0 {
		if id.find(commentID) == nil {
			return Decision{}, fmt.Errorf("%w %d", ErrNoComment, commentID)
		}
		id.dropDecision(commentID)
	}
	d := Decision{Comment: commentID, Text: clip(text, 400), By: author(by), At: now}
	id.Meta.Decisions = append(id.Meta.Decisions, d)
	id.Meta.UpdatedAt = now
	return d, nil
}

// Undecide drops the decision at that 1-based place in the list.
func (id *Idea) Undecide(n int) error {
	if n < 1 || n > len(id.Meta.Decisions) {
		return fmt.Errorf("no decision %d", n)
	}
	id.Meta.Decisions = append(id.Meta.Decisions[:n-1], id.Meta.Decisions[n:]...)
	return nil
}

// CurrentRev names the page's text as it stands: the newest revision kept
// before it, 0 while it never changed.
func (m Meta) CurrentRev() int {
	n := 0
	for _, r := range m.Revisions {
		if r.ID > n {
			n = r.ID
		}
	}
	return n
}

// NeededApprovals is how many sign-offs make the page approved; one unless set.
func (m Meta) NeededApprovals() int {
	if m.Needed < 1 {
		return 1
	}
	return m.Needed
}

// Approvers are the people whose sign-off stands for the text as it is now.
func (m Meta) Approvers() []string {
	var out []string
	rev := m.CurrentRev()
	for _, a := range m.Approvals {
		if a.Rev == rev {
			out = append(out, a.By)
		}
	}
	return out
}

func (m Meta) IsApproved() bool { return len(m.Approvers()) >= m.NeededApprovals() }

// OwnerApproved says a standing sign-off came from the owner's side.
func (m Meta) OwnerApproved() bool {
	rev := m.CurrentRev()
	for _, a := range m.Approvals {
		if a.Rev == rev && a.Owner {
			return true
		}
	}
	return false
}

// LinkOpen says the shared link works at now.
func (m Meta) LinkOpen(now time.Time) bool {
	return m.Key != "" && (m.KeyUntil.IsZero() || now.Before(m.KeyUntil))
}

// MarkGuest marks a comment, or one reply under it, as written through the link.
func (id *Idea) MarkGuest(commentID, replyID int) {
	c := id.find(commentID)
	if c == nil {
		return
	}
	if replyID == 0 {
		c.Guest = true
		return
	}
	for i := range c.Replies {
		if c.Replies[i].ID == replyID {
			c.Replies[i].Guest = true
		}
	}
}

// Approve signs the page off for by; true when this sign-off made it approved.
// owner says it came from this machine or a paired device, not the link.
func (id *Idea) Approve(by string, owner bool, now time.Time) (bool, error) {
	by = author(by)
	if by == Agent || by == "someone" {
		return false, fmt.Errorf("a sign-off needs your name")
	}
	was := id.Meta.Status == Approved
	id.Unapprove(by)
	id.Meta.Approvals = append(id.Meta.Approvals, Approval{By: by, At: now, Rev: id.Meta.CurrentRev(), Owner: owner})
	id.Meta.UpdatedAt = now
	if id.Meta.Status == Draft && id.Meta.IsApproved() {
		id.Meta.Status = Approved
	}
	return !was && id.Meta.Status == Approved, nil
}

// Unapprove takes by's sign-off back.
func (id *Idea) Unapprove(by string) {
	kept := id.Meta.Approvals[:0]
	for _, a := range id.Meta.Approvals {
		if !strings.EqualFold(a.By, strings.TrimSpace(by)) {
			kept = append(kept, a)
		}
	}
	id.Meta.Approvals = kept
	if id.Meta.Status == Approved && !id.Meta.IsApproved() {
		id.Meta.Status = Draft
	}
}

func (id *Idea) find(commentID int) *Comment {
	for i := range id.Comments.Comments {
		if id.Comments.Comments[i].ID == commentID {
			return &id.Comments.Comments[i]
		}
	}
	return nil
}

// DeleteComment removes a comment with its replies, and the decision it left.
func (id *Idea) DeleteComment(commentID int) error {
	for i, c := range id.Comments.Comments {
		if c.ID == commentID {
			id.Comments.Comments = append(id.Comments.Comments[:i], id.Comments.Comments[i+1:]...)
			id.dropDecision(commentID)
			return nil
		}
	}
	return fmt.Errorf("%w %d", ErrNoComment, commentID)
}

// Find is the comment with that id.
func (id *Idea) Find(commentID int) (Comment, bool) {
	c := id.find(commentID)
	if c == nil {
		return Comment{}, false
	}
	return *c, true
}

// ForAgent is what waits on the agent: open comments by people, and
// proposals a person accepted (replied to while open). A proposal nobody
// answered is the agent's own, so it waits on a person instead.
func (id *Idea) ForAgent() []Comment {
	var out []Comment
	for _, c := range id.Comments.Comments {
		if c.Status != StatusOpen || (c.Kind == KindProposal && !accepted(c)) || lastAuthor(c) == Agent {
			continue
		}
		out = append(out, c)
	}
	return out
}

func accepted(c Comment) bool {
	for _, r := range c.Replies {
		if r.By != Agent {
			return true
		}
	}
	return false
}

func lastAuthor(c Comment) string {
	if len(c.Replies) == 0 {
		return c.By
	}
	return c.Replies[len(c.Replies)-1].By
}

// Counts is how many comments stand in each status.
func (id *Idea) Counts() map[string]int {
	out := map[string]int{StatusOpen: 0, StatusAnswered: 0, StatusFixed: 0, StatusResolved: 0}
	for _, c := range id.Comments.Comments {
		out[c.Status]++
	}
	return out
}

// Open is how many comments wait on someone: open ones, plus answered and
// fixed ones a person has not closed.
func (id *Idea) Open() int {
	n := 0
	for _, c := range id.Comments.Comments {
		if c.Status != StatusResolved {
			n++
		}
	}
	return n
}

var fileNamePattern = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// AddFile stores an attachment beside the page and says how to refer to it.
func (id *Idea) AddFile(name string, data []byte, mime string) (Attachment, error) {
	if len(data) == 0 {
		return Attachment{}, fmt.Errorf("the file is empty")
	}
	if len(data) > MaxFile {
		return Attachment{}, fmt.Errorf("a file is under %d MB", MaxFile>>20)
	}
	if n, bytes := id.filesHeld(); n >= MaxFiles || bytes+int64(len(data)) > MaxFilesBytes {
		return Attachment{}, fmt.Errorf("this page holds enough files (%d, %d MB); remove some first", n, bytes>>20)
	}
	base := fileNamePattern.ReplaceAllString(filepath.Base(strings.TrimSpace(name)), "-")
	base = strings.Trim(base, "-.")
	if base == "" {
		base = "file"
	}
	if len(base) > 80 {
		base = base[len(base)-80:]
	}
	if err := os.MkdirAll(filepath.Join(id.Dir, FilesDir), 0o700); err != nil {
		return Attachment{}, err
	}
	// Two files in the same millisecond (a burst from one phone) must not
	// land on one name.
	ms := time.Now().UnixMilli()
	rel := filepath.Join(FilesDir, fmt.Sprintf("%d-%s", ms, base))
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(id.Dir, rel)); os.IsNotExist(err) {
			break
		}
		rel = filepath.Join(FilesDir, fmt.Sprintf("%d-%d-%s", ms, i, base))
	}
	if err := atomicfile.Write(filepath.Join(id.Dir, rel), data, 0o600); err != nil {
		return Attachment{}, err
	}
	return Attachment{Name: base, Path: filepath.ToSlash(rel), Type: mime, Size: int64(len(data))}, nil
}

// MediaName is the name a picture or video the page names is kept under:
// its own file name, made safe, so the page finds it again by that name.
func MediaName(name string) string {
	base := strings.Trim(fileNamePattern.ReplaceAllString(filepath.Base(strings.TrimSpace(name)), "-"), "-.")
	if len(base) > 80 {
		base = base[len(base)-80:]
	}
	return base
}

// PutMedia keeps a picture or video the page names, under MediaName, in
// place of the copy before it.
func (id *Idea) PutMedia(name string, data []byte) error {
	base := MediaName(name)
	if base == "" || len(data) == 0 {
		return fmt.Errorf("nothing to keep")
	}
	path := filepath.Join(id.Dir, FilesDir, base)
	var before int64
	if info, err := os.Stat(path); err == nil {
		if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
			return nil
		}
		before = info.Size()
	}
	if n, bytes := id.filesHeld(); n >= MaxFiles || bytes-before+int64(len(data)) > MaxFilesBytes {
		return fmt.Errorf("the page holds enough files (%d MB)", bytes>>20)
	}
	if err := os.MkdirAll(filepath.Join(id.Dir, FilesDir), 0o700); err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0o600)
}

// filesHeld is how many files the page holds, and their size together.
func (id *Idea) filesHeld() (int, int64) {
	entries, err := os.ReadDir(filepath.Join(id.Dir, FilesDir))
	if err != nil {
		return 0, 0
	}
	var n int
	var bytes int64
	for _, e := range entries {
		if info, err := e.Info(); err == nil && !e.IsDir() {
			n++
			bytes += info.Size()
		}
	}
	return n, bytes
}

// FilePath is the attachment's path on disk, or "" when the name is not
// one of this idea's files (so a request cannot read elsewhere).
func (id *Idea) FilePath(name string) string {
	name = filepath.Base(name)
	if name == "." || name == "" || strings.HasPrefix(name, ".") {
		return ""
	}
	p := filepath.Join(id.Dir, FilesDir, name)
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// Transcript is the comments as the agent reads them: one block per
// comment with its spot on the page, its replies and its status.
func Transcript(cs []Comment) string {
	var b strings.Builder
	for _, c := range cs {
		writeComment(&b, c)
	}
	return b.String()
}

func writeComment(b *strings.Builder, c Comment) {
	fmt.Fprintf(b, "### Comment %d (%s, by %s, %s)\n", c.ID, c.Kind, c.By, c.Status)
	if c.Anchor != nil {
		if c.Anchor.Heading != "" {
			fmt.Fprintf(b, "Under: %s\n", c.Anchor.Heading)
		}
		fmt.Fprintf(b, "Highlighted: %q\n", c.Anchor.Quote)
	} else {
		b.WriteString("About: the whole page\n")
	}
	fmt.Fprintf(b, "%s\n", c.Text)
	for _, l := range c.Links {
		fmt.Fprintf(b, "Link: %s\n", l)
	}
	for _, f := range c.Files {
		fmt.Fprintf(b, "Attached: %s (%s, %d bytes)\n", f.Name, f.Type, f.Size)
	}
	for _, r := range c.Replies {
		fmt.Fprintf(b, "- %s replied: %s\n", r.By, r.Text)
		for _, l := range r.Links {
			fmt.Fprintf(b, "  Link: %s\n", l)
		}
	}
	b.WriteString("\n")
}

// HeadingFor is the nearest markdown heading above the first place quote
// appears in doc, so a comment can say which section it is in.
func HeadingFor(doc, quote string) string {
	quote = strings.TrimSpace(quote)
	if quote == "" {
		return ""
	}
	at := strings.Index(doc, quote)
	if at < 0 {
		return ""
	}
	return HeadingAt(doc, at)
}

// HeadingAt is the nearest markdown heading above byte offset at.
func HeadingAt(doc string, at int) string {
	if at < 0 || at > len(doc) {
		return ""
	}
	heading := ""
	for _, line := range strings.Split(doc[:at], "\n") {
		if strings.HasPrefix(line, "#") {
			heading = strings.TrimSpace(strings.TrimLeft(line, "#"))
		}
	}
	return heading
}

func author(by string) string {
	by = strings.TrimSpace(by)
	if by == "" {
		return "someone"
	}
	return clip(by, 60)
}

func cleanLinks(links []string) []string {
	var out []string
	for _, l := range links {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
			out = append(out, clip(l, 2000))
		}
	}
	return out
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
