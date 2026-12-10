package cmd

import (
	"encoding/base64"
	"os"
	"strings"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/idea"
)

func TestPlacePicturePutsTheLineAtTheEndOfTheSectionOrThePage(t *testing.T) {
	doc := "# Plan\n\nIntro.\n\n## Screens\n\nCart, pay.\n\n### Detail\n\nMore.\n\n## Risks\n\nNone.\n"
	line := "![rota](rota.png)"
	cases := map[string]string{
		"":        "# Plan\n\nIntro.\n\n## Screens\n\nCart, pay.\n\n### Detail\n\nMore.\n\n## Risks\n\nNone.\n\n![rota](rota.png)\n",
		"screens": "# Plan\n\nIntro.\n\n## Screens\n\nCart, pay.\n\n### Detail\n\nMore.\n\n![rota](rota.png)\n\n## Risks\n\nNone.\n",
		"Detail":  "# Plan\n\nIntro.\n\n## Screens\n\nCart, pay.\n\n### Detail\n\nMore.\n\n![rota](rota.png)\n\n## Risks\n\nNone.\n",
		"Risks":   "# Plan\n\nIntro.\n\n## Screens\n\nCart, pay.\n\n### Detail\n\nMore.\n\n## Risks\n\nNone.\n\n![rota](rota.png)\n",
		"Nowhere": "# Plan\n\nIntro.\n\n## Screens\n\nCart, pay.\n\n### Detail\n\nMore.\n\n## Risks\n\nNone.\n\n![rota](rota.png)\n",
	}
	for after, want := range cases {
		if got := placePicture(doc, line, after); got != want {
			t.Errorf("after %q:\n%s\nwant:\n%s", after, got, want)
		}
	}
	fenced := "# A\n\n```\n## Not a heading\n```\n\n## B\n\nb\n"
	if got := placePicture(fenced, line, "Not a heading"); !strings.HasSuffix(got, "b\n\n![rota](rota.png)\n") {
		t.Errorf("a heading inside code is not a section:\n%s", got)
	}
	if got := placePicture("", line, ""); got != line+"\n" {
		t.Errorf("an empty page: %q", got)
	}
}

func TestAPictureGoesIntoThePageAndIsServedFromIt(t *testing.T) {
	dir := phoneBoard(t, false)
	quietIdeaNotify(t)
	id, err := idea.Create(dir, "", "Checkout", "# Checkout\n\n## Screens\n\nCart, pay.\n\n## Risks\n\nNone.\n", idea.Meta{}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	slug := id.Meta.Slug
	png := base64.StdEncoding.EncodeToString([]byte("\x89PNG one"))
	out, status, err := ideaPerform(dir, ideaAction{Do: "picture", Slug: slug, Name: "My Cart.png", Data: png, Heading: "Screens", Text: "The [cart]"}, true, "you")
	if err != nil {
		t.Fatalf("the owner adds a picture: %d %v", status, err)
	}
	kept, _ := out.(map[string]any)["picture"].(string)
	after, _ := idea.Load(dir, slug)
	if kept == "" || !strings.Contains(after.Doc, "Cart, pay.\n\n![The cart]("+kept+")\n\n## Risks") {
		t.Fatalf("the page names the picture under its heading: %q\n%s", kept, after.Doc)
	}
	if data, err := os.ReadFile(after.FilePath(kept)); err != nil || string(data) != "\x89PNG one" {
		t.Fatalf("the picture is kept with the page: %v", err)
	}
	if html := renderIdeaHTML(after.Doc); !strings.Contains(html, `data-file="`+kept+`"`) {
		t.Fatalf("the page draws it from its own files: %s", html)
	}

	// The same name with other bytes is a second file, not an overwrite.
	other := base64.StdEncoding.EncodeToString([]byte("\x89PNG two"))
	out, _, err = ideaPerform(dir, ideaAction{Do: "picture", Slug: slug, Name: "My Cart.png", Data: other}, true, "you")
	if err != nil {
		t.Fatal(err)
	}
	second, _ := out.(map[string]any)["picture"].(string)
	after, _ = idea.Load(dir, slug)
	if second == kept || !strings.HasSuffix(after.Doc, "]("+second+")\n") {
		t.Fatalf("a second picture gets its own name at the end: %q %q\n%s", kept, second, after.Doc)
	}

	if _, status, err := ideaPerform(dir, ideaAction{Do: "picture", Slug: slug, Name: "x.png", Data: png}, false, "someone"); err == nil || status != 403 {
		t.Fatalf("a link holder cannot change the page: %d %v", status, err)
	}
	if _, status, err := ideaPerform(dir, ideaAction{Do: "picture", Slug: slug, Name: "run.sh", Data: png}, true, "you"); err == nil || status != 400 {
		t.Fatalf("only pictures and videos: %d %v", status, err)
	}
	if _, status, err := ideaPerform(dir, ideaAction{Do: "picture", Slug: slug, Name: "x.png", Data: "!!"}, true, "you"); err == nil || status != 400 {
		t.Fatalf("data must be base64: %d %v", status, err)
	}
}
