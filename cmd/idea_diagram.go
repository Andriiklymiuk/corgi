package cmd

import (
	_ "embed"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"strconv"

	"andriiklymiuk/corgi/utils/agent/idea"
)

//go:embed assets/mermaid.min.js
var mermaidScript []byte

const (
	ideaAssetSlug     = "-"
	ideaMermaidAsset  = "mermaid.js"
	ideaDiagramPart   = "diagram"
	ideaMaxDiagramLen = 64 << 10
)

var mermaidBlock = regexp.MustCompile(`(?s)<pre><code class="language-mermaid">(.*?)</code></pre>`)

func ideaDiagrams(md string) []string {
	var out []string
	for _, m := range mermaidBlock.FindAllStringSubmatch(renderIdeaHTML(md), -1) {
		out = append(out, html.UnescapeString(m[1]))
	}
	return out
}

func ideaMermaidScript(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeLaunchError(w, http.StatusMethodNotAllowed, "GET the script")
		return
	}
	w.Header().Set(headerContentType, "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=604800")
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	_, _ = w.Write(mermaidScript)
}

const ideaDiagramHTML = `<!doctype html><meta charset="utf-8"><title>diagram</title>
<style>:root{color-scheme:dark}html,body{margin:0;background:transparent;color:#e6e6ef;font:14px system-ui,sans-serif}.mermaid{display:flex;justify-content:center;margin:0;padding:8px 0}.mermaid svg{max-width:100%%;height:auto}pre.failed{display:block;white-space:pre-wrap;font:12px ui-monospace,monospace;opacity:.8;border:1px solid #212327;border-radius:8px;padding:10px 12px;margin:0}</style>
<pre class="mermaid" id="d">%s</pre>
<script src="%s"></script>
<script>
(function () {
  var box = document.getElementById('d'), n = %d, src = box.textContent;
  function tell() { parent.postMessage({ corgiDiagram: n, height: Math.ceil(box.getBoundingClientRect().height) + 4 }, '*'); }
  function failed() { box.textContent = src; box.className = 'failed'; tell(); }
  if (!window.mermaid) { failed(); return; }
  try {
    mermaid.initialize({ startOnLoad: false, securityLevel: 'strict', theme: 'dark', suppressErrorRendering: true });
    mermaid.run({ nodes: [box] }).then(tell, failed);
  } catch (e) { failed(); }
  addEventListener('resize', tell);
})();
</script>`

func ideaDiagram(w http.ResponseWriter, r *http.Request, id *idea.Idea, name string) {
	if r.Method != http.MethodGet {
		writeLaunchError(w, http.StatusMethodNotAllowed, "GET the diagram")
		return
	}
	n, err := strconv.Atoi(name)
	diagrams := ideaDiagrams(id.Doc)
	if err != nil || n < 0 || n >= len(diagrams) || len(diagrams[n]) > ideaMaxDiagramLen {
		writeLaunchError(w, http.StatusNotFound, "no such diagram on this page")
		return
	}
	script := ideaRequestBase(r) + "/idea/" + ideaAssetSlug + "/" + ideaMermaidAsset
	w.Header().Set(headerContentType, htmlContentType)
	w.Header().Set(headerContentSecurityPolicy, "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' "+script+"; style-src 'unsafe-inline'; img-src data:; font-src data:; frame-ancestors 'self'")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = fmt.Fprintf(w, ideaDiagramHTML, html.EscapeString(diagrams[n]), html.EscapeString(script), n)
}
