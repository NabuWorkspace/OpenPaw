package handlers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestServeLocalImageOnlyServesImagesInDataDir(t *testing.T) {
	dataDir := t.TempDir()
	outside := t.TempDir()
	inImg := filepath.Join(dataDir, "generated-images", "a.png")
	os.MkdirAll(filepath.Dir(inImg), 0755)
	os.WriteFile(inImg, []byte("png"), 0644)
	os.WriteFile(filepath.Join(dataDir, "secret.db"), []byte("x"), 0644)
	os.WriteFile(filepath.Join(outside, "b.png"), []byte("png"), 0644)

	h := NewContextHandler(nil, dataDir)
	cases := map[string]int{
		inImg:                               http.StatusOK,
		filepath.Join(dataDir, "secret.db"): http.StatusNotFound,
		filepath.Join(outside, "b.png"):     http.StatusNotFound,
		dataDir + "/generated-images/../../" + filepath.Base(outside) + "/b.png": http.StatusNotFound,
		"generated-images/a.png": http.StatusNotFound,
	}
	for p, want := range cases {
		rec := httptest.NewRecorder()
		h.ServeLocalImage(rec, httptest.NewRequest("GET", "/local-image?path="+url.QueryEscape(p), nil))
		if rec.Code != want {
			t.Errorf("%s: got %d, want %d", p, rec.Code, want)
		}
	}
}
