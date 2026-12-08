package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// The composer's engine pick is saved per chat; Hermes and unknown engines
// are refused, and going back to Auto clears the model too.
func TestThreadEngine(t *testing.T) {
	db := newTestDB(t)
	db.Exec("INSERT INTO chat_threads (id, title) VALUES ('t1', 'x')")
	h := &ChatHandler{db: db}
	put := func(body string) int {
		req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
		rc := chi.NewRouteContext()
		rc.URLParams.Add("id", "t1")
		req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rc))
		rec := httptest.NewRecorder()
		h.UpdateThreadEngine(rec, req)
		return rec.Code
	}
	stored := func() (string, string) {
		var e, m string
		db.QueryRow("SELECT engine, model FROM chat_threads WHERE id = 't1'").Scan(&e, &m)
		return e, m
	}

	if code := put(`{"engine":"codex","model":" gpt-5.6-luna "}`); code != http.StatusOK {
		t.Fatalf("codex: %d", code)
	}
	if e, m := stored(); e != "codex" || m != "gpt-5.6-luna" {
		t.Errorf("stored %q %q", e, m)
	}
	for _, bad := range []string{`{"engine":"hermes"}`, `{"engine":"gpt"}`} {
		if code := put(bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
	if code := put(`{"engine":"","model":"opus"}`); code != http.StatusOK {
		t.Fatalf("auto: %d", code)
	}
	if e, m := stored(); e != "" || m != "" {
		t.Errorf("auto should clear both, got %q %q", e, m)
	}
}
