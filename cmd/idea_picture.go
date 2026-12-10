package cmd

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"andriiklymiuk/corgi/utils"
	"andriiklymiuk/corgi/utils/agent/idea"

	"github.com/spf13/cobra"
)

// A picture dropped on a page: the file is kept with the page, and the
// page names it in its own text, so every place that shows the page shows it.

// headingLevel is how deep a markdown heading line is, 0 when it is none.
func headingLevel(line string) int {
	trimmed := strings.TrimLeft(line, " ")
	level := len(trimmed) - len(strings.TrimLeft(trimmed, "#"))
	if level == 0 || level > 6 || len(trimmed) == level || trimmed[level] != ' ' {
		return 0
	}
	return level
}

// placePicture puts one markdown line at the end of the section whose
// heading reads after, or at the end of the page when no heading does.
func placePicture(doc, line, after string) string {
	lines := strings.Split(strings.TrimRight(doc, "\n"), "\n")
	want := strings.ToLower(strings.TrimSpace(after))
	at, fenced, level := len(lines), false, 0
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fenced = !fenced
			continue
		}
		if fenced || want == "" {
			continue
		}
		depth := headingLevel(l)
		if depth == 0 {
			continue
		}
		if level > 0 && depth <= level {
			at = i
			break
		}
		if level == 0 && strings.ToLower(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#"))) == want {
			level = depth
		}
	}
	next := at
	for at > 0 && strings.TrimSpace(lines[at-1]) == "" {
		at--
	}
	out := append([]string{}, lines[:at]...)
	out = append(out, "", line)
	if next < len(lines) {
		out = append(out, "")
		out = append(out, lines[next:]...)
	}
	return strings.TrimLeft(strings.Join(out, "\n"), "\n") + "\n"
}

// pictureName is a name no other file of the page has, unless that file
// is this same picture.
func pictureName(id *idea.Idea, name string, data []byte) string {
	base := idea.MediaName(name)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 1; n < 100; n++ {
		candidate := base
		if n > 1 {
			candidate = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		path := id.FilePath(candidate)
		if path == "" {
			return candidate
		}
		if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
			return candidate
		}
	}
	return base
}

// addIdeaPicture keeps the picture with the page and names it in the text.
func addIdeaPicture(dir, slug, name string, data []byte, alt, after, by string, now time.Time) (*idea.Idea, string, error) {
	if video, image := mediaKind(idea.MediaName(name)); !video && !image {
		return nil, "", fmt.Errorf("%s is not a picture or a video", filepath.Base(name))
	}
	if len(data) == 0 {
		return nil, "", fmt.Errorf("the file is empty")
	}
	if len(data) > MaxMedia {
		return nil, "", fmt.Errorf("a picture is under %d MB", MaxMedia>>20)
	}
	kept := ""
	id, err := idea.Update(dir, slug, func(id *idea.Idea) error {
		kept = pictureName(id, name, data)
		if err := id.PutMedia(kept, data); err != nil {
			return err
		}
		words := strings.NewReplacer("[", "", "]", "", "\n", " ").Replace(strings.TrimSpace(alt))
		if words == "" {
			words = strings.TrimSuffix(kept, filepath.Ext(kept))
		}
		id.ChangeBy, id.ChangeNote = by, "added "+kept
		return id.SetDoc(placePicture(id.Doc, "!["+words+"]("+kept+")", after), now)
	})
	return id, kept, err
}

func ideaDoPicture(c ideaCall) ideaResult {
	if !c.trusted {
		return ideaRefused(http.StatusForbidden, "only the page's owner puts a picture in the page; attach it to a comment instead")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(c.a.Data))
	if err != nil || len(data) == 0 {
		return ideaRefused(http.StatusBadRequest, "data is the picture, base64")
	}
	id, kept, err := addIdeaPicture(c.dir, c.a.Slug, c.a.Name, data, c.a.Text, c.a.Heading, c.by, c.now)
	if err != nil {
		if id == nil && strings.Contains(err.Error(), "not a picture") {
			return ideaResult{status: http.StatusBadRequest, err: err}
		}
		return ideaFailed(err)
	}
	out := ideaDocument(c.dir, id, true, true)
	out["picture"] = kept
	return ideaOK(out)
}

var ideaPictureCmd = &cobra.Command{
	Use:   "picture <slug> <file>...",
	Short: "Put pictures or videos into a page: copied beside it and named in its text",
	Long: `The file is copied into the page's own files and the page gets a line that
shows it, at the end or under a heading. The link, the phone, the Mac app and
the editor all show it.

  corgi idea picture brewshift ~/Desktop/rota.png
  corgi idea picture brewshift flow.png --after "How it works" --alt "The swap flow"`,
	Args: cobra.MinimumNArgs(2),
	Run: func(cmd *cobra.Command, args []string) {
		dir := mustAgentDir()
		after, _ := cmd.Flags().GetString("after")
		alt, _ := cmd.Flags().GetString("alt")
		by, _ := cmd.Flags().GetString("by")
		kept := []string{}
		for _, file := range args[1:] {
			data, err := os.ReadFile(file)
			if err != nil {
				exitWithError("idea", err, 2)
			}
			_, name, err := addIdeaPicture(dir, args[0], filepath.Base(file), data, alt, after, firstNonEmpty(by, "you"), time.Now())
			if err != nil {
				exitWithError("idea", err, 2)
			}
			kept = append(kept, name)
			if !utils.JSONOutput {
				fmt.Printf("%s: in the page as %s\n", filepath.Base(file), name)
			}
		}
		if utils.JSONOutput {
			utils.PrintJSON(map[string]any{"slug": args[0], "pictures": kept})
		}
	},
}

func init() {
	ideaPictureCmd.Flags().String("after", "", "The heading whose section gets the picture (default: the end of the page)")
	ideaPictureCmd.Flags().String("alt", "", "The words that describe the picture")
	ideaPictureCmd.Flags().String("by", "", "Who adds it")
	ideaCmd.AddCommand(ideaPictureCmd)
}
