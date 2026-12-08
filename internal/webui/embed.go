package webui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var distFS embed.FS

// Handler serves the embedded React Review Workbench with SPA history fallback,
// layered caching (immutable hashed assets, no-cache index.html), and strict zero-egress CSP.
func Handler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(sub))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; base-uri 'self'; form-action 'self'; object-src 'none'; script-src 'self'; worker-src 'self' blob:; style-src 'self' 'unsafe-inline'; font-src 'self' data:; img-src 'self' data: blob:; connect-src 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")

		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean != "" && clean != "." {
			if st, err := fs.Stat(sub, clean); err == nil && !st.IsDir() {
				if strings.HasPrefix(clean, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		raw, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(missingWebUIFallbackHTML))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
	})
}

const missingWebUIFallbackHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1" />
  <title>Tapis API Running (Web Studio Not Embedded)</title>
  <style>
    body { font-family: ui-sans-serif, system-ui, -apple-system, sans-serif; background: #f4f7f2; color: #0a120c; max-width: 680px; margin: 4rem auto; padding: 0 1.5rem; line-height: 1.6; }
    .card { background: #fff; border: 1px solid #6c7a6b; border-radius: 10px; padding: 1.75rem; }
    .pill { display: inline-block; background: #52ff00; color: #061208; font-weight: 700; font-size: 0.78rem; padding: 0.2rem 0.55rem; border-radius: 999px; }
    pre { background: #0a120c; color: #f2f7f3; padding: 0.9rem 1rem; border-radius: 8px; overflow-x: auto; font-size: 0.86rem; }
    a { color: #0a5c12; font-weight: 600; }
  </style>
</head>
<body>
  <div class="card">
    <span class="pill">TAPIS REST API ACTIVE</span>
    <h1>Visual Review Studio Not Embedded in This Binary</h1>
    <p>This binary was built without prebuilt frontend assets (for example via <code>go install</code>). The REST API, CLI, and MCP server are fully active (check <a href="/api/v1/health">/api/v1/health</a> or <a href="/api/v1/openapi.json">/api/v1/openapi.json</a>).</p>
    <p>To launch Tapis with the full Visual HITL Review Studio:</p>
    <pre>git clone https://github.com/tapis-dev/tapis.git &amp;&amp; cd tapis
make build
./bin/tapis up --pipeline examples/pipelines/supplier_invoices.yaml</pre>
    <p>Or use Docker (<code>docker compose up --build</code>) or a prebuilt archive from GitHub Releases.</p>
  </div>
</body>
</html>`
