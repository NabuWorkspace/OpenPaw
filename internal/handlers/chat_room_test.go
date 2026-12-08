package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	llm "github.com/openpaw/openpaw/internal/llm"
	"github.com/openpaw/openpaw/internal/models"
)

func getRoom(t *testing.T, h *ChatHandler) models.ChatThread {
	t.Helper()
	rec := httptest.NewRecorder()
	h.GetRoom(rec, httptest.NewRequest(http.MethodGet, "/api/v1/chat/room", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GetRoom: %d %s", rec.Code, rec.Body.String())
	}
	var th models.ChatThread
	if err := json.Unmarshal(rec.Body.Bytes(), &th); err != nil {
		t.Fatal(err)
	}
	return th
}

func withID(r *http.Request, id string) *http.Request {
	rc := chi.NewRouteContext()
	rc.URLParams.Add("id", id)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rc))
}

func addRoomMessage(t *testing.T, h *ChatHandler, threadID, role, slug, content string, at time.Time) string {
	t.Helper()
	id := generateID()
	if _, err := h.db.Exec(
		"INSERT INTO chat_messages (id, thread_id, role, content, agent_role_slug, created_at) VALUES (?, ?, ?, ?, ?, ?)",
		id, threadID, role, content, slug, at,
	); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestRoom_IdempotentAndHiddenFromList(t *testing.T) {
	h := newTestHandler(t)
	a, b := getRoom(t, h), getRoom(t, h)
	if a.ID == "" || a.ID != b.ID || !a.IsRoom || a.Title != "Team" {
		t.Fatalf("room not stable: %+v vs %+v", a, b)
	}
	other := createTestThread(t, h)
	h.db.Exec("UPDATE chat_threads SET workspace_id = ? WHERE id = ?", activeWorkspaceID(h.db), other)

	rec := httptest.NewRecorder()
	h.ListThreads(rec, httptest.NewRequest(http.MethodGet, "/api/v1/chat/threads", nil))
	if strings.Contains(rec.Body.String(), a.ID) || !strings.Contains(rec.Body.String(), other) {
		t.Fatalf("list should hold the past chat but not the room: %s", rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.DeleteThread(rec, withID(httptest.NewRequest(http.MethodDelete, "/x", nil), a.ID))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("deleting the room: want 400, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.CompactThread(rec, withID(httptest.NewRequest(http.MethodPost, "/x", nil), a.ID))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("compacting the room: want 400, got %d", rec.Code)
	}
}

func TestGetMessages_PagingCursor(t *testing.T) {
	h := newTestHandler(t)
	room := getRoom(t, h)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	var ids []string
	for i := 0; i < 25; i++ {
		ids = append(ids, addRoomMessage(t, h, room.ID, "user", "", fmt.Sprintf("m%d", i), base.Add(time.Duration(i)*time.Second)))
	}
	page := func(query string) []models.ChatMessage {
		rec := httptest.NewRecorder()
		h.GetMessages(rec, withID(httptest.NewRequest(http.MethodGet, "/x?"+query, nil), room.ID))
		var out []models.ChatMessage
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	if all := page(""); len(all) != 25 {
		t.Fatalf("no limit must return everything, got %d", len(all))
	}
	last := page("limit=10")
	if len(last) != 10 || last[0].Content != "m15" || last[9].Content != "m24" {
		t.Fatalf("newest page wrong: %v", last)
	}
	older := page("limit=10&before=" + last[0].ID)
	if len(older) != 10 || older[0].Content != "m5" || older[9].Content != "m14" {
		t.Fatalf("older page wrong: %v", older)
	}
	oldest := page("limit=10&before=" + ids[5])
	if len(oldest) != 5 || oldest[0].Content != "m0" {
		t.Fatalf("oldest page wrong: %v", oldest)
	}
}

func TestRoomRecall_FindsOlderMessagesAndSurvivesWeirdInput(t *testing.T) {
	h := newTestHandler(t)
	room := getRoom(t, h)
	base := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	addRoomMessage(t, h, room.ID, "user", "", "We picked Postgres for the invoicing service.", base)
	for i := 1; i <= 12; i++ {
		addRoomMessage(t, h, room.ID, "user", "", fmt.Sprintf("filler %d", i), base.Add(time.Duration(i)*time.Minute))
	}
	// Inside the live window, so it must not be recalled.
	addRoomMessage(t, h, room.ID, "user", "", "invoicing again", base.Add(time.Hour))

	got := h.roomRecall(room.ID, "What did we decide for invoicing?")
	if len(got) != 1 || !strings.Contains(got[0], "Postgres") || !strings.Contains(got[0], "**You**, 2026-03-01") {
		t.Fatalf("recall = %q", got)
	}
	for _, weird := range []string{`"foo* AND (`, `NEAR(`, `OR AND NOT`, `"`, `***`, `invoicing:`} {
		h.roomRecall(room.ID, weird) // must not panic; errors are swallowed
	}
	if q := roomFTSQuery(`"foo* AND (bar) ^baz`); q != `"foo" OR "bar" OR "baz"` {
		t.Fatalf("fts query = %q", q)
	}
	if sec := h.roomMemorySection(room.ID, "invoicing"); !strings.Contains(sec, "## Team room memory") || !strings.Contains(sec, "Postgres") {
		t.Fatalf("memory section = %q", sec)
	}
}

func TestRoomDigest_FoldsWithoutTouchingMessages(t *testing.T) {
	h := newTestHandler(t)
	room := getRoom(t, h)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 29; i++ {
		addRoomMessage(t, h, room.ID, "user", "", fmt.Sprintf("msg %02d", i), base.Add(time.Duration(i)*time.Second))
	}
	var calls int
	var seen string
	stub := func(_ context.Context, prompt string) (string, *llm.UsageInfo, error) {
		calls++
		seen = prompt
		return "- digest v" + fmt.Sprint(calls), nil, nil
	}
	// 19 outside the window: not enough.
	if err := h.foldRoomDigestWith(context.Background(), room.ID, stub); err != nil || calls != 0 {
		t.Fatalf("folded too early: calls=%d err=%v", calls, err)
	}
	addRoomMessage(t, h, room.ID, "user", "", "msg 29", base.Add(29*time.Second))
	before := loadMessages(t, h, room.ID)
	if err := h.foldRoomDigestWith(context.Background(), room.ID, stub); err != nil || calls != 1 {
		t.Fatalf("fold: calls=%d err=%v", calls, err)
	}
	if !strings.Contains(seen, "msg 00") || !strings.Contains(seen, "msg 19") || strings.Contains(seen, "msg 20") {
		t.Fatalf("fold must cover exactly the 20 oldest: %s", seen)
	}
	var digest, through string
	h.db.QueryRow("SELECT room_digest, digest_through FROM chat_threads WHERE id = ?", room.ID).Scan(&digest, &through)
	if digest != "- digest v1" || through != before[19].ID {
		t.Fatalf("digest=%q through=%q want %q", digest, through, before[19].ID)
	}
	if after := loadMessages(t, h, room.ID); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatal("digest folding changed messages")
	}
	// Nothing new past the watermark: no second call.
	h.foldRoomDigestWith(context.Background(), room.ID, stub)
	if calls != 1 {
		t.Fatalf("refolded without new messages: %d", calls)
	}
}

func TestRoomRouting_RecentResponderWindow(t *testing.T) {
	h := newTestHandler(t)
	room := getRoom(t, h)
	now := time.Now().UTC()
	addRoomMessage(t, h, room.ID, "assistant", "scout", "hi", now.Add(-30*time.Minute))
	if got := h.recentRoomResponder(room.ID, now); got != "" {
		t.Fatalf("stale responder should fall to Chief, got %q", got)
	}
	addRoomMessage(t, h, room.ID, "assistant", "critic", "hi", now.Add(-5*time.Minute))
	if got := h.recentRoomResponder(room.ID, now); got != "critic" {
		t.Fatalf("recent responder = %q", got)
	}
}

func TestChatMessagesFTS_TriggersStayInSync(t *testing.T) {
	h := newTestHandler(t)
	thread := createTestThread(t, h)
	id := addRoomMessage(t, h, thread, "user", "", "kumquat plans", time.Now())
	count := func(term string) int {
		var n int
		h.db.QueryRow("SELECT COUNT(*) FROM chat_messages_fts WHERE chat_messages_fts MATCH ?", term).Scan(&n)
		return n
	}
	if count("kumquat") != 1 {
		t.Fatal("insert not indexed")
	}
	h.db.Exec("UPDATE chat_messages SET content = 'durian plans' WHERE id = ?", id)
	if count("kumquat") != 0 || count("durian") != 1 {
		t.Fatal("update not indexed")
	}
	h.db.Exec("DELETE FROM chat_messages WHERE id = ?", id)
	if count("durian") != 0 {
		t.Fatal("delete not indexed")
	}
}
