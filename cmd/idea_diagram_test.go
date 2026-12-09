package cmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"andriiklymiuk/corgi/utils/agent/idea"
)

func TestAMermaidBlockIsDrawnInItsOwnSandbox(t *testing.T) {
	dir := phoneBoard(t, false)
	quietIdeaNotify(t)
	doc := "# Flow\n\n```mermaid\nflowchart LR\n  A[\"<b>start</b>\"] --> B\n```\n\nText.\n\n```mermaid\nsequenceDiagram\n  A->>B: hi\n```\n\n```go\nx := 1\n```\n"
	id, err := idea.Create(dir, "", "Flow", doc, idea.Meta{Type: idea.TypeSpec}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := ideaDiagrams(doc); len(got) != 2 || !strings.HasPrefix(got[0], "flowchart LR") || !strings.Contains(got[0], `["<b>start</b>"]`) || !strings.HasPrefix(got[1], "sequenceDiagram") {
		t.Fatalf("the page's diagrams, in order, as written: %q", got)
	}
	srv := httptest.NewServer(ideaOpenHandler("secret", ""))
	defer srv.Close()
	get := func(path string) (*http.Response, string) {
		t.Helper()
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, string(body)
	}
	base := "/idea/" + id.Meta.Slug

	resp, body := get(base + "/diagram/0?k=" + id.Meta.Key)
	script := srv.URL + "/idea/-/mermaid.js"
	csp := resp.Header.Get("Content-Security-Policy")
	if resp.StatusCode != 200 || !strings.HasPrefix(csp, "sandbox allow-scripts;") || !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, script) {
		t.Fatalf("a diagram is its own sandboxed page that loads one script: %d %s", resp.StatusCode, csp)
	}
	if !strings.Contains(body, "&lt;b&gt;start&lt;/b&gt;") || strings.Contains(body, "<b>start</b>") || !strings.Contains(body, `src="`+script+`"`) {
		t.Fatalf("the source is text, never markup: %s", body)
	}
	if resp, body := get(base + "/diagram/1?k=" + id.Meta.Key); resp.StatusCode != 200 || !strings.Contains(body, "sequenceDiagram") {
		t.Fatalf("the second diagram: %d", resp.StatusCode)
	}
	for _, path := range []string{base + "/diagram/2?k=" + id.Meta.Key, base + "/diagram/x?k=" + id.Meta.Key, base + "/diagram/-1?k=" + id.Meta.Key} {
		if resp, _ := get(path); resp.StatusCode != 404 {
			t.Fatalf("%s is no diagram: %d", path, resp.StatusCode)
		}
	}
	if resp, _ := get(base + "/diagram/0?k=wrong"); resp.StatusCode != 403 {
		t.Fatalf("a diagram needs the page's key: %d", resp.StatusCode)
	}

	resp, body = get("/idea/-/mermaid.js")
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/javascript") || len(body) < 1<<20 || !strings.Contains(resp.Header.Get("Cache-Control"), "max-age") {
		t.Fatalf("the drawing script is served once and kept: %d %s %d", resp.StatusCode, resp.Header.Get("Content-Type"), len(body))
	}
	if !strings.Contains(ideaPageHTML, "code.language-mermaid") || !strings.Contains(ideaPagePolicy(), "frame-src 'self'") {
		t.Fatal("the page swaps a mermaid block for its frame")
	}
}
