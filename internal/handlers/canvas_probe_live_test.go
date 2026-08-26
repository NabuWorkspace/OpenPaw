package handlers

import (
	"os"
	"testing"
)

// Against the real web, because the point of the probe is what actual sites do
// — and what they do is refuse. Opt-in via OPENPAW_LIVE_PROBE=1 so the suite
// stays offline by default.
func TestLive_ProbeRealSites(t *testing.T) {
	if os.Getenv("OPENPAW_LIVE_PROBE") != "1" {
		t.Skip("set OPENPAW_LIVE_PROBE=1 to probe the real web")
	}

	cases := []struct {
		url            string
		wantEmbeddable bool
	}{
		{"https://github.com", false},
		{"https://www.google.com", false},
		{"https://en.wikipedia.org/wiki/Main_Page", true},
	}

	for _, c := range cases {
		body := probe(t, c.url)
		// A host this machine cannot reach says nothing about framing, and
		// failing on it would make the test about the network instead.
		if body["reachable"] == false {
			t.Logf("%s is unreachable from here — skipped", c.url)
			continue
		}
		if body["embeddable"] != c.wantEmbeddable {
			t.Errorf("%s embeddable = %v, want %v (%v)", c.url, body["embeddable"], c.wantEmbeddable, body["detail"])
		} else {
			t.Logf("%-42s embeddable=%v %v", c.url, body["embeddable"], body["detail"])
		}
	}
}
