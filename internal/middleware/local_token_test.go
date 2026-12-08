package middleware

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openpaw/openpaw/internal/auth"
)

// Build's daemon manages agents with the token from <dataDir>/api.token: it
// gets in as the account owner, writes skip CSRF, and a wrong token gets 401.
func TestLocalTokenAuth(t *testing.T) {
	dir := t.TempDir()
	svc := auth.NewService("secret")
	if err := svc.LoadLocalToken(dir); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(dir, auth.LocalTokenFile))
	if info.Mode().Perm() != 0600 {
		t.Errorf("token file mode = %v", info.Mode().Perm())
	}
	b, _ := os.ReadFile(filepath.Join(dir, auth.LocalTokenFile))
	tok := strings.TrimSpace(string(b))
	svc.LocalUser = func() (string, string) { return "u1", "wynter" }

	var gotUser string
	h := Auth(svc)(CSRFProtection(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUser = GetUserID(r.Context())
	})))
	do := func(token string) int {
		req := httptest.NewRequest(http.MethodPut, "/agent-roles/x", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := do(tok); code != http.StatusOK || gotUser != "u1" {
		t.Fatalf("local token: code %d user %q", code, gotUser)
	}
	if code := do("nope" + tok); code != http.StatusUnauthorized {
		t.Fatalf("wrong token: code %d", code)
	}
	again := auth.NewService("secret")
	again.LoadLocalToken(dir)
	if !again.IsLocalToken(tok) {
		t.Error("restart must keep the same token")
	}
}
