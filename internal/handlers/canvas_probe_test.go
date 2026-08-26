package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The canvas is an iframe, and these headers are the difference between a page
// appearing and a white rectangle appearing. Getting them right is the whole
// feature: a refusal the user cannot see is indistinguishable from a bug in
// whatever they just built.
func TestFramingRefusal(t *testing.T) {
	cases := []struct {
		name    string
		headers map[string][]string
		blocked bool
		says    string
	}{
		{
			name:    "no framing headers at all",
			headers: map[string][]string{},
			blocked: false,
		},
		{
			name:    "X-Frame-Options deny",
			headers: map[string][]string{"X-Frame-Options": {"deny"}},
			blocked: true,
			says:    "does not allow",
		},
		{
			// Ours is a different origin by definition, so this refuses us too.
			name:    "X-Frame-Options sameorigin",
			headers: map[string][]string{"X-Frame-Options": {"SAMEORIGIN"}},
			blocked: true,
			says:    "its own pages",
		},
		{
			name:    "frame-ancestors none",
			headers: map[string][]string{"Content-Security-Policy": {"default-src 'self'; frame-ancestors 'none'"}},
			blocked: true,
			says:    "does not allow",
		},
		{
			name:    "frame-ancestors naming other origins",
			headers: map[string][]string{"Content-Security-Policy": {"frame-ancestors https://partner.example.com"}},
			blocked: true,
			says:    "only allows specific sites",
		},
		{
			// A site that has explicitly opened itself to everyone.
			name:    "frame-ancestors wildcard",
			headers: map[string][]string{"Content-Security-Policy": {"frame-ancestors *"}},
			blocked: false,
		},
		{
			// A CSP without a frame-ancestors directive says nothing about framing.
			name:    "unrelated CSP",
			headers: map[string][]string{"Content-Security-Policy": {"default-src 'self'; script-src 'self'"}},
			blocked: false,
		},
		{
			// Sites regularly send several CSP headers; the rule can be in any.
			name: "frame-ancestors in a second CSP header",
			headers: map[string][]string{"Content-Security-Policy": {
				"default-src 'self'",
				"frame-ancestors 'none'",
			}},
			blocked: true,
			says:    "does not allow",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			headers := http.Header{}
			for k, values := range c.headers {
				for _, v := range values {
					headers.Add(k, v)
				}
			}

			blocked, detail := framingRefusal(headers, "example.com")
			if blocked != c.blocked {
				t.Fatalf("blocked = %v, want %v (detail: %q)", blocked, c.blocked, detail)
			}
			if !blocked {
				return
			}
			if !strings.Contains(detail, c.says) {
				t.Errorf("detail does not explain the refusal (%q):\n%s", c.says, detail)
			}
			// The explanation is read by a person deciding what to do next, so it
			// has to name the site rather than describe headers in the abstract.
			if !strings.Contains(detail, "example.com") {
				t.Errorf("detail does not name the site:\n%s", detail)
			}
		})
	}
}

// End to end against a server that refuses framing, which is what the canvas
// hits in practice.
func TestProbe_ReportsARefusal(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Write([]byte("<html><body>nope</body></html>"))
	}))
	defer site.Close()

	body := probe(t, site.URL)

	if body["embeddable"] != false {
		t.Errorf("embeddable = %v, want false", body["embeddable"])
	}
	if body["reachable"] != true {
		t.Errorf("reachable = %v, want true", body["reachable"])
	}
	if detail, _ := body["detail"].(string); !strings.Contains(detail, "X-Frame-Options") {
		t.Errorf("detail does not explain why:\n%v", body["detail"])
	}
}

func TestProbe_AllowsAnOrdinaryPage(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html><body>hello</body></html>"))
	}))
	defer site.Close()

	if body := probe(t, site.URL); body["embeddable"] != true {
		t.Errorf("embeddable = %v, want true — an ordinary page frames fine", body["embeddable"])
	}
}

// A dev server that is not running is the other reason for a blank canvas, and
// it needs a different answer than "this site refuses to be embedded".
func TestProbe_UnreachableIsNotARefusal(t *testing.T) {
	body := probe(t, "http://127.0.0.1:1/")

	if body["reachable"] != false {
		t.Errorf("reachable = %v, want false", body["reachable"])
	}
	if body["reason"] != "unreachable" {
		t.Errorf("reason = %v, want unreachable", body["reason"])
	}
}

// Probing a local file would be pointless, and any other scheme is a way to
// make the server fetch something it has no business fetching.
func TestProbe_RejectsNonHTTPSchemes(t *testing.T) {
	h := NewCanvasHandler()
	for _, target := range []string{"file:///etc/passwd", "", "ftp://host/x"} {
		rr := httptest.NewRecorder()
		h.Probe(rr, httptest.NewRequest(http.MethodGet, "/api/v1/canvas/probe?url="+target, nil))
		if rr.Code != http.StatusBadRequest {
			t.Errorf("probe(%q) = %d, want 400", target, rr.Code)
		}
	}
}

func probe(t *testing.T, target string) map[string]interface{} {
	t.Helper()

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/canvas/probe?url="+target, nil)
	NewCanvasHandler().Probe(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("probe returned %d: %s", rr.Code, rr.Body.String())
	}

	var body map[string]interface{}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatalf("probe body is not JSON: %v\n%s", err, rr.Body.String())
	}
	return body
}
