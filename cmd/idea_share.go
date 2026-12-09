package cmd

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"andriiklymiuk/corgi/utils"
	"andriiklymiuk/corgi/utils/agent/idea"

	"github.com/spf13/cobra"
)

var ideaShareCmd = &cobra.Command{
	Use:   "share <slug | file.md | folder> [--off] [--rotate]",
	Short: "The link for the team: anyone with it reads and comments, the agent answers. A markdown file becomes a page first",
	Long: `  corgi idea share docs/specs/checkout.md
      the file becomes a page (kept word for word), and the link for the
      team is printed and copied; share the same file again after editing
      it and the same page is updated, the link stays
  corgi idea share docs
      every markdown file under the folder becomes its own page, and one
      index page lists them: its link is the one to send. Share the folder
      again after editing and the same pages are updated
  corgi idea share checkout
      the link of a page that is already here
  corgi idea share checkout --off
      close it: the link stops working
  corgi idea share checkout --rotate
      a new link: the old one stops working
  corgi idea share checkout --for 7d
      the link stops working in a week (--for 0 keeps it open)
  corgi idea share checkout --read-only
      people read, nobody writes (--read-only=false opens comments again)

People who open the link read the page, highlight words and comment. Each
comment reaches the agent, which answers it and amends the page; you hear
about every comment on the desktop and the phone.`,
	Args: cobra.ExactArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		off, _ := cmd.Flags().GetBool("off")
		rotate, _ := cmd.Flags().GetBool("rotate")
		typ, _ := cmd.Flags().GetString("type")
		ws, _ := cmd.Flags().GetString("workspace")
		noCopy, _ := cmd.Flags().GetBool("no-copy")
		if typ != "" && !idea.ValidTypeName(typ) {
			exitWithError("idea", fmt.Errorf("--type is one of %s", strings.Join(idea.Types, ", ")), 2)
		}
		req := shareRequest{Target: args[0], Type: typ, Workspace: ws, By: osUserName(), Off: off, Rotate: rotate}
		if cmd.Flags().Changed("for") {
			raw, _ := cmd.Flags().GetString("for")
			d, err := parseLinkFor(raw)
			if err != nil {
				exitWithError("idea", err, 2)
			}
			req.For = &d
		}
		if cmd.Flags().Changed("read-only") {
			ro, _ := cmd.Flags().GetBool("read-only")
			req.ReadOnly = &ro
		}
		if root, ok := folderTarget(dir, req); ok {
			out, err := shareFolder(dir, root, req, time.Now())
			if err != nil {
				exitWithError("idea", err, 1)
			}
			if utils.JSONOutput {
				utils.PrintJSON(out)
				return
			}
			out.print(out.Index.Link != "" && !noCopy && copyToClipboard(out.Index.Link))
			return
		}
		res, err := shareFromCommandLine(dir, req, time.Now())
		if err != nil {
			exitWithError("idea", err, 1)
		}
		copied := false
		if res.Link != "" && !noCopy && !utils.JSONOutput {
			copied = copyToClipboard(res.Link)
		}
		if utils.JSONOutput {
			utils.PrintJSON(res)
			return
		}
		res.print(copied)
	},
}

type shareRequest struct {
	Target    string // a slug, or a markdown file
	Markdown  string // or the page's text, with Title
	Source    string // the file Markdown was read from, set by the command line only
	Title     string
	Type      string
	Workspace string
	By        string
	Off       bool
	Rotate    bool
	// For, when set, is how long the link works from now; 0 lifts a limit.
	For *time.Duration
	// ReadOnly, when set, makes the link read-only or opens it to comments.
	ReadOnly *bool
}

type shareResult struct {
	Media    []string  `json:"media,omitempty"`
	Skipped  []string  `json:"skipped,omitempty"`
	Slug     string    `json:"slug"`
	Name     string    `json:"name"`
	Open     bool      `json:"open"`
	Link     string    `json:"link"`
	Public   bool      `json:"public"`
	Created  bool      `json:"created,omitempty"`
	Updated  bool      `json:"updated,omitempty"`
	File     string    `json:"file"`
	Hint     string    `json:"hint,omitempty"`
	Until    time.Time `json:"until,omitempty"`
	ReadOnly bool      `json:"readOnly,omitempty"`
}

func shareIdea(dir string, req shareRequest, now time.Time) (shareResult, error) {
	slug, created, updated, err := pageToShare(dir, req, now)
	if err != nil {
		return shareResult{}, err
	}
	var media, skipped []string
	if page, err := idea.Load(dir, slug); err == nil && page.Meta.Source != "" {
		src := filepath.Dir(page.Meta.Source)
		media, skipped = copyPageMedia(page, src, repoRootOf(src))
	}
	id, err := idea.Update(dir, slug, func(id *idea.Idea) error {
		switch {
		case req.Off:
			id.Meta.Key = ""
		case req.Rotate || id.Meta.Key == "" || !id.Meta.LinkOpen(now):
			id.Meta.Key = idea.NewKey()
			id.Meta.KeyUntil = time.Time{}
		}
		if req.For != nil {
			id.Meta.KeyUntil = time.Time{}
			if *req.For > 0 {
				id.Meta.KeyUntil = now.Add(*req.For)
			}
		}
		if req.ReadOnly != nil {
			id.Meta.ReadOnly = *req.ReadOnly
		}
		return nil
	})
	if err != nil {
		return shareResult{}, err
	}
	res := shareResult{Slug: id.Meta.Slug, Name: firstNonEmpty(id.Meta.Name, id.Meta.Title), Open: id.Meta.Key != "",
		Created: created, Updated: updated, File: filepath.Join(id.Dir, idea.DocName), Media: media, Skipped: skipped,
		Until: id.Meta.KeyUntil, ReadOnly: id.Meta.ReadOnly}
	if !res.Open {
		return res, nil
	}
	local, public := ideaLinkBases()
	res.Link = ideaLinkFrom(local, public, id.Meta, false)
	res.Public = public != ""
	switch {
	case res.Link == "":
		res.Hint = "corgi agent up first - the link appears once the dashboard runs"
	case !res.Public:
		res.Hint = "this link works on this Mac only - corgi agent up gives it a public address the team can open"
	}
	return res, nil
}

func shareFromCommandLine(dir string, req shareRequest, now time.Time) (shareResult, error) {
	if root, ok := folderTarget(dir, req); ok {
		out, err := shareFolder(dir, root, req, now)
		return out.Index, err
	}
	req, err := withFileTarget(dir, req)
	if err != nil {
		return shareResult{}, err
	}
	return shareIdea(dir, req, now)
}

func withFileTarget(dir string, req shareRequest) (shareRequest, error) {
	target := strings.TrimSpace(req.Target)
	if req.Markdown != "" {
		return req, nil
	}
	if idea.ValidSlug(target) {
		if _, err := idea.Load(dir, target); err == nil {
			return req, nil
		}
	}
	path, err := filepath.Abs(target)
	if err != nil {
		return req, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return req, fmt.Errorf("%s is neither a page here nor a file - corgi idea list shows the pages", target)
		}
		return req, err
	}
	req.Markdown, req.Source = string(data), path
	return req, nil
}

// pageToShare finds or makes the page: an existing slug, or a markdown
// file (or text) kept word for word, updated in place when shared again.
func pageToShare(dir string, req shareRequest, now time.Time) (slug string, created, updated bool, err error) {
	target := strings.TrimSpace(req.Target)
	if req.Markdown == "" && idea.ValidSlug(target) {
		if _, err := idea.Load(dir, target); err == nil {
			return target, false, false, nil
		}
	}
	text, source := req.Markdown, req.Source
	if text == "" && source == "" {
		return "", false, false, fmt.Errorf("%s is neither a page here nor a file - corgi idea list shows the pages", target)
	}
	if strings.TrimSpace(text) == "" {
		return "", false, false, fmt.Errorf("the page is empty")
	}
	text = strings.TrimRight(text, "\n") + "\n"
	if source != "" {
		if slug, found, changed, err := updateSharedFile(dir, source, text, req.By, now); found {
			return slug, false, changed, err
		}
	}
	slug, err = createSharedPage(dir, req, text, now)
	return slug, err == nil, false, err
}

func updateSharedFile(dir, source, text, by string, now time.Time) (slug string, found, changed bool, err error) {
	for _, m := range listIdeas(dir) {
		if m.Source != source {
			continue
		}
		_, err := idea.Update(dir, m.Slug, func(id *idea.Idea) error {
			if id.Doc == text {
				return nil
			}
			changed = true
			id.ChangeBy, id.ChangeNote = firstNonEmpty(by, "someone"), "updated from "+filepath.Base(source)
			return id.SetDoc(text, now)
		})
		return m.Slug, true, changed, err
	}
	return "", false, false, nil
}

func sharedPageTitle(req shareRequest, text string) string {
	title := firstNonEmpty(strings.TrimSpace(req.Title), firstHeading(text))
	if title == "" && req.Source != "" {
		title = strings.TrimSuffix(filepath.Base(req.Source), filepath.Ext(req.Source))
	}
	return firstNonEmpty(title, "page")
}

func createSharedPage(dir string, req shareRequest, text string, now time.Time) (string, error) {
	title := sharedPageTitle(req, text)
	typ := req.Type
	if !idea.ValidTypeName(typ) {
		typ = idea.TypeSpec
	}
	ws := req.Workspace
	if ws == "" && req.Source != "" {
		_, ws = workspaceRootFor(filepath.Dir(req.Source))
	}
	if ws != "" {
		if _, err := workspaceRoot(ws); err != nil {
			return "", err
		}
	}
	meta := idea.Meta{Type: typ, Name: title, Workspace: ws, Source: req.Source, By: firstNonEmpty(req.By, "someone"), Auto: true}
	id, err := idea.Create(dir, "", title, text, meta, now)
	if err != nil {
		return "", err
	}
	nudgeDaemon(dir)
	return id.Meta.Slug, nil
}

const maxFolderPages = 200

type folderShare struct {
	Folder string        `json:"folder"`
	Index  shareResult   `json:"index"`
	Pages  []shareResult `json:"pages"`
	Left   []string      `json:"left,omitempty"`
}

func folderTarget(dir string, req shareRequest) (string, bool) {
	target := strings.TrimSpace(req.Target)
	if req.Markdown != "" || target == "" {
		return "", false
	}
	if idea.ValidSlug(target) {
		if _, err := idea.Load(dir, target); err == nil {
			return "", false
		}
	}
	path, err := filepath.Abs(target)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		return "", false
	}
	return path, true
}

func markdownFilesIn(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() && strings.EqualFold(filepath.Ext(name), ".md") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no markdown file under %s", root)
	}
	if len(files) > maxFolderPages {
		return nil, fmt.Errorf("%d markdown files under %s - a folder shares up to %d; name a smaller folder", len(files), root, maxFolderPages)
	}
	return files, nil
}

func shareFolder(dir, root string, req shareRequest, now time.Time) (folderShare, error) {
	files, err := markdownFilesIn(root)
	if err != nil {
		return folderShare{}, err
	}
	out := folderShare{Folder: root}
	list := &strings.Builder{}
	for _, file := range files {
		rel, _ := filepath.Rel(root, file)
		rel = filepath.ToSlash(rel)
		one := req
		one.Target, one.Title = file, ""
		one, err := withFileTarget(dir, one)
		var res shareResult
		if err == nil {
			res, err = shareIdea(dir, one, now)
		}
		if err != nil {
			out.Left = append(out.Left, rel+": "+err.Error())
			continue
		}
		out.Pages = append(out.Pages, res)
		list.WriteString(folderIndexLine(dir, res, rel))
	}
	if len(out.Pages) == 0 {
		return out, fmt.Errorf("no page could be made from %s: %s", root, strings.Join(out.Left, "; "))
	}
	name := filepath.Base(root)
	index := req
	index.Target, index.Source, index.Title = "", root, firstNonEmpty(strings.TrimSpace(req.Title), name)
	index.Markdown = fmt.Sprintf("# %s\n\nEvery page of `%s`. Each one has its own comments.\n\n%s", index.Title, name, list.String())
	out.Index, err = shareIdea(dir, index, now)
	if err != nil {
		return out, err
	}
	if out.Index.Created {
		_, _ = idea.Update(dir, out.Index.Slug, func(id *idea.Idea) error { id.Meta.Auto = false; return nil })
	}
	return out, nil
}

func folderIndexLine(dir string, res shareResult, rel string) string {
	page, err := idea.Load(dir, res.Slug)
	if err != nil || page.Meta.Key == "" {
		return fmt.Sprintf("- %s (`%s`)\n", res.Name, rel)
	}
	return fmt.Sprintf("- [%s](/idea/%s?k=%s) (`%s`)\n", res.Name, page.Meta.Slug, page.Meta.Key, rel)
}

func (f folderShare) print(copied bool) {
	fmt.Printf("%d page(s) from %s, listed on one index page\n", len(f.Pages), f.Folder)
	for _, l := range f.Left {
		fmt.Println("  left out: " + l)
	}
	f.Index.print(copied)
}

// repoRootOf is the git checkout dir sits in, or dir itself.
func repoRootOf(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return dir
		}
	}
}

func (r shareResult) print(copied bool) {
	switch {
	case r.Created:
		fmt.Printf("%s - a new page from the file\n", r.Name)
	case r.Updated:
		fmt.Printf("%s - updated from the file, same link\n", r.Name)
	default:
		fmt.Println(r.Name)
	}
	if len(r.Media) > 0 {
		fmt.Printf("  %d picture(s) and video(s) go with it\n", len(r.Media))
	}
	for _, s := range r.Skipped {
		fmt.Println("  left out: " + s)
	}
	if !r.Open {
		fmt.Println("  closed: only this Mac and paired phones read it now")
		return
	}
	if r.Link != "" {
		fmt.Println("  " + r.Link)
	}
	if copied {
		fmt.Println("  copied")
	}
	if !r.Until.IsZero() {
		fmt.Printf("  works until %s\n", r.Until.Local().Format("Mon 2 Jan 15:04"))
	}
	if r.Hint != "" {
		fmt.Println("  " + r.Hint)
		return
	}
	if r.ReadOnly {
		fmt.Println("  anyone with the link reads it; nobody can comment (--read-only=false opens comments)")
		return
	}
	fmt.Println("  anyone with the link reads and comments; the agent answers each comment and amends the page")
}

var copyToClipboard = func(text string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	c := exec.Command("pbcopy")
	c.Stdin = strings.NewReader(text)
	return c.Run() == nil
}

// parseLinkFor reads how long a link works: 30m, 12h, 7d; 0 for no limit.
func parseLinkFor(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "0" || s == "" {
		return 0, nil
	}
	if n, err := strconv.Atoi(strings.TrimSuffix(s, "d")); err == nil && strings.HasSuffix(s, "d") && n > 0 {
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("--for is like 30m, 12h or 7d")
	}
	return d, nil
}
