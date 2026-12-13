package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func testTextImport(t *testing.T, db *pgxpool.Pool) {
	mux := http.NewServeMux()
	registerPDFRoutes(mux, db, t.TempDir(), nil)
	handler := authMiddleware(db, mux)
	// An authenticated request must reach the import route, rather than treating
	// "text" as a recording ID. Use the shared suite's owner account.
	raw := "Nam mô Phật.\n\n_—\nĐây là đoạn hai."
	input := map[string]any{"title": "Text test", "text": raw, "originalText": "Bản gốc trước khi sửa", "language": "vi", "voices": map[string]string{"narrator": "vi_thien_tam_duc"}, "speed": 1, "gap": .5, "skipSymbols": true}
	body, _ := json.Marshal(input)
	request := httptest.NewRequest("POST", "/api/recordings/text", strings.NewReader(string(body)))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, request)
	if w.Code != 401 {
		t.Fatalf("anonymous text import: %d", w.Code)
	}
	token := newID()
	_, err := db.Exec(context.Background(), "INSERT INTO user_sessions(token_hash,user_id,expires_at) VALUES($1,'owner',now()+interval '1 hour')", sessionHash(token))
	if err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest("POST", "/api/recordings/text", strings.NewReader(string(body)))
	request.AddCookie(&http.Cookie{Name: "pq_session", Value: token})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, request)
	if w.Code != 202 {
		t.Fatalf("text import: %d %s", w.Code, w.Body.String())
	}
	var ids map[string]string
	json.Unmarshal(w.Body.Bytes(), &ids)
	var payload []byte
	var owner, language string
	err = db.QueryRow(context.Background(), "SELECT j.payload,r.owner_id,s.language FROM processing_jobs j JOIN recordings r ON r.id=j.recording_id JOIN sutras s ON s.id=r.sutra_id WHERE j.id=$1", ids["jobId"]).Scan(&payload, &owner, &language)
	if err != nil {
		t.Fatal(err)
	}
	var queued struct {
		Spec pdfImport `json:"pdfTts"`
	}
	json.Unmarshal(payload, &queued)
	if owner != "owner" || language != "vi" || queued.Spec.Origin != "text_tts" || queued.Spec.OriginalText != "Bản gốc trước khi sửa" || queued.Spec.ReviewedText != raw || len(queued.Spec.Turns) != 2 || queued.Spec.Voices["narrator"] != "vi_thien_tam_duc" {
		t.Fatalf("incorrect text job: %s", payload)
	}
	db.Exec(context.Background(), "UPDATE processing_jobs SET status='failed' WHERE id=$1", ids["jobId"])
}
