package handlers

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CanvasHandler serves local files to the chat preview canvas.
//
// The canvas is an iframe, and an iframe cannot load file:// from an https/http
// document — so previewing a local build means serving it. Files come back
// under /api/v1/canvas/fs/<absolute path>, which keeps a page's relative links
// working: ./style.css next to /Users/me/site/index.html resolves to
// /api/v1/canvas/fs/Users/me/site/style.css, which is the same file.
//
// Everything here is behind the normal auth middleware, and every response is
// sandboxed (see below) so a previewed page cannot reach back into OpenPaw.
type CanvasHandler struct{}

func NewCanvasHandler() *CanvasHandler { return &CanvasHandler{} }

// CanvasFSPrefix is the URL prefix the canvas serves local files under. The
// agent-facing canvas tool builds URLs with it too.
const CanvasFSPrefix = "/api/v1/canvas/fs/"

// CanvasURLForPath turns an absolute filesystem path into a canvas URL.
func CanvasURLForPath(abs string) string {
	// Each segment is escaped separately so "/" stays a separator.
	parts := strings.Split(strings.TrimPrefix(filepath.ToSlash(abs), "/"), "/")
	for i, p := range parts {
		parts[i] = (&url.URL{Path: p}).EscapedPath()
	}
	return CanvasFSPrefix + strings.Join(parts, "/")
}

// Probe reports whether a URL can actually be displayed in the canvas.
//
// The canvas is an iframe, and a large share of the web refuses to be framed:
// X-Frame-Options or a CSP frame-ancestors rule makes the browser drop the
// document and paint nothing. Google, GitHub and X all do it. There is no
// client-side way to detect that — a blocked frame fires `load`, not `error`,
// and its contents are cross-origin — so the canvas showed a white rectangle
// with no way to tell a refusal from a slow page or a broken build.
//
// Asking from the server sidesteps all of it: the headers are right there in
// the response, and the answer becomes an explanation the user can act on.
func (h *CanvasHandler) Probe(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("url"))
	if raw == "" {
		writeError(w, http.StatusBadRequest, "url is required")
		return
	}
	target, err := url.Parse(raw)
	if err != nil || (target.Scheme != "http" && target.Scheme != "https") {
		writeError(w, http.StatusBadRequest, "only http and https URLs can be probed")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "could not build the request")
		return
	}
	// Sites vary what they serve — and whether they set framing headers at all —
	// by user agent, so this has to look like the browser that will load it.
	// The fallback matters: Go omits the header entirely when it is set to an
	// empty string, and a request with no User-Agent at all is refused outright
	// by a good number of CDNs, which would read here as "unreachable".
	agent := strings.TrimSpace(r.Header.Get("User-Agent"))
	if agent == "" {
		agent = "Mozilla/5.0 (compatible; OpenPaw/1.0; +https://openpaw.app)"
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"url":        raw,
			"reachable":  false,
			"embeddable": false,
			"reason":     "unreachable",
			"detail":     "Nothing answered at that address. If it is a local server, check that it is running.",
		})
		return
	}
	defer resp.Body.Close()
	// The body is not wanted, only the headers — but it has to be drained for
	// the connection to be reused rather than dropped.
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	blocked, detail := framingRefusal(resp.Header, target.Host)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"url":        raw,
		"final_url":  resp.Request.URL.String(),
		"status":     resp.StatusCode,
		"reachable":  true,
		"embeddable": !blocked,
		"reason":     map[bool]string{true: "refused", false: "ok"}[blocked],
		"detail":     detail,
		"host":       target.Host,
	})
}

// framingRefusal reads the two headers a site uses to refuse being framed and
// explains the refusal in the terms a person would need to act on it.
//
// Deliberately pessimistic about frame-ancestors: any value other than a plain
// wildcard is treated as a refusal. OpenPaw's own origin is a localhost port
// that no public site will ever have allow-listed, so "it names some other
// origin" and "it refuses us" are the same thing in practice — and being wrong
// in this direction shows an explanation next to a page that would have loaded,
// rather than a white rectangle next to one that never could.
func framingRefusal(headers http.Header, host string) (bool, string) {
	if xfo := strings.ToLower(strings.TrimSpace(headers.Get("X-Frame-Options"))); xfo != "" {
		switch {
		case strings.HasPrefix(xfo, "deny"):
			return true, host + " does not allow itself to be embedded in another page (X-Frame-Options: deny)."
		case strings.HasPrefix(xfo, "sameorigin"), strings.HasPrefix(xfo, "allow-from"):
			return true, host + " only allows itself to be embedded by its own pages (X-Frame-Options: " + xfo + ")."
		}
	}

	for _, csp := range headers.Values("Content-Security-Policy") {
		for _, directive := range strings.Split(csp, ";") {
			directive = strings.TrimSpace(directive)
			if !strings.HasPrefix(strings.ToLower(directive), "frame-ancestors") {
				continue
			}
			value := strings.TrimSpace(directive[len("frame-ancestors"):])
			if value == "*" {
				continue
			}
			if strings.Contains(strings.ToLower(value), "'none'") {
				return true, host + " does not allow itself to be embedded in another page (frame-ancestors 'none')."
			}
			return true, host + " only allows specific sites to embed it, and OpenPaw is not one of them (frame-ancestors " + value + ")."
		}
	}
	return false, ""
}

// ServeFile serves one local file to the canvas iframe.
func (h *CanvasHandler) ServeFile(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, CanvasFSPrefix)
	if rest == "" {
		writeError(w, http.StatusBadRequest, "no path given")
		return
	}

	// r.URL.Path is already percent-decoded by net/http. Clean rejects any ".."
	// that would climb out of the path it was handed.
	abs := filepath.Clean("/" + rest)
	if strings.Contains(abs, "..") {
		writeError(w, http.StatusBadRequest, "invalid path")
		return
	}

	info, err := os.Stat(abs)
	if err != nil {
		writeError(w, http.StatusNotFound, "no such file: "+abs)
		return
	}
	if info.IsDir() {
		// A directory is almost always a site root — serve its index rather than
		// a listing, which is what the user asked to look at.
		index := filepath.Join(abs, "index.html")
		if _, err := os.Stat(index); err != nil {
			writeError(w, http.StatusNotFound, "no index.html in "+abs)
			return
		}
		http.Redirect(w, r, CanvasURLForPath(index), http.StatusFound)
		return
	}

	f, err := os.Open(abs)
	if err != nil {
		writeError(w, http.StatusForbidden, "cannot read "+abs)
		return
	}
	defer f.Close()

	// Go's mime table is thin on the web types that matter most here, and a
	// wrong type on a module script is a blank page rather than an error.
	ext := strings.ToLower(filepath.Ext(abs))
	var contentType string
	switch ext {
	case ".js", ".mjs":
		contentType = "text/javascript; charset=utf-8"
	case ".css":
		contentType = "text/css; charset=utf-8"
	case ".html", ".htm":
		contentType = "text/html; charset=utf-8"
	case ".json":
		contentType = "application/json; charset=utf-8"
	case ".svg":
		contentType = "image/svg+xml"
	default:
		if contentType = mime.TypeByExtension(ext); contentType == "" {
			contentType = "application/octet-stream"
		}
	}
	w.Header().Set("Content-Type", contentType)

	// The global middleware sets X-Frame-Options: DENY, which would stop our own
	// page framing this. Same origin only, which is all the canvas needs.
	w.Header().Set("X-Frame-Options", "SAMEORIGIN")

	// `sandbox` in a response header puts the document in an opaque origin. That
	// matters because this is served from OpenPaw's own origin: without it, a
	// previewed page would be same-origin with the app and could read its
	// cookies and call its API. Scripts still run, so a local build is still
	// worth looking at.
	w.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-popups allow-modals")
	w.Header().Set("Cache-Control", "no-store")

	// Not logged: a single page pulls in every asset beside it, and one line per
	// request would bury the log.
	http.ServeContent(w, r, filepath.Base(abs), info.ModTime(), f)
}
