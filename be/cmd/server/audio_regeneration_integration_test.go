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

func testAudioRegeneration(t *testing.T, db *pgxpool.Pool) {
	ctx := context.Background()
	mux := http.NewServeMux()
	registerPDFRoutes(mux, db, t.TempDir(), nil)
	handler := authMiddleware(db, mux)
	id, jobID := newID(), newID()
	source := pdfImport{Title: "Original", Language: "vi", ReviewedText: "Đoạn bị cắt giữa câu.\nPhần khác của sách.", Turns: []pdfTurn{{"narrator", "Đoạn bị cắt"}, {"narrator", "giữa câu."}}, Voices: map[string]string{"narrator": "vi_hai_dang"}, Speed: 1, Gap: .5}
	payload, _ := json.Marshal(map[string]any{"pdfTts": source})
	if _, err := db.Exec(ctx, "INSERT INTO sutras VALUES($1,'Original','vi')", id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO recordings(id,sutra_id,title,audio_file,source_url,status,owner_id,visibility) VALUES($1,$1,'Original','original.mp3','','ready','owner','shared')", id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, "INSERT INTO processing_jobs(id,recording_id,kind,status,payload) VALUES($1,$2,'transcribe','ready',$3)", jobID, id, payload); err != nil {
		t.Fatal(err)
	}
	db.Exec(ctx, "INSERT INTO recording_shares(recording_id,user_id,role) VALUES($1,'reader','viewer')", id)
	request := func(method, path, body, identity string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if identity != "" {
			r.AddCookie(&http.Cookie{Name: "pq_session", Value: identity})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	path := "/api/recordings/" + id + "/audio-source"
	if w := request("GET", path, "", "reader"); w.Code != 403 {
		t.Fatalf("viewer exposed source: %d", w.Code)
	}
	if w := request("GET", path, "", "stranger"); w.Code != 404 {
		t.Fatalf("stranger exposed source: %d", w.Code)
	}
	db.Exec(ctx, "UPDATE recording_shares SET role='editor' WHERE recording_id=$1", id)
	if w := request("GET", path, "", "reader"); w.Code != 200 {
		t.Fatalf("editor blocked: %d %s", w.Code, w.Body.String())
	}
	w := request("GET", path, "", "owner")
	if w.Code != 200 {
		t.Fatalf("owner source: %d %s", w.Code, w.Body.String())
	}
	var draft struct {
		Mode string    `json:"mode"`
		Text string    `json:"text"`
		Spec pdfImport `json:"spec"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &draft); err != nil {
		t.Fatal(err)
	}
	if draft.Text != "Đoạn bị cắt giữa câu." || draft.Spec.ReviewedText != "" || draft.Spec.OriginalText != "" {
		t.Fatalf("part draft leaked other parts: %s", w.Body.String())
	}
	body, _ := json.Marshal(map[string]any{"title": "Original · Tạo lại", "text": draft.Text, "language": draft.Spec.Language, "voices": map[string]string{"narrator": "vi_thien_tam_duc"}, "speed": 1, "gap": .15, "skipSymbols": true})
	w = request("POST", "/api/recordings/text", string(body), "owner")
	if w.Code != 202 {
		t.Fatalf("regenerate: %d %s", w.Code, w.Body.String())
	}
	var created map[string]string
	json.Unmarshal(w.Body.Bytes(), &created)
	if created["recordingId"] == id {
		t.Fatal("regeneration replaced original")
	}
	var status, audio string
	var count int
	db.QueryRow(ctx, "SELECT status,audio_file FROM recordings WHERE id=$1", id).Scan(&status, &audio)
	db.QueryRow(ctx, "SELECT count(*) FROM processing_jobs WHERE recording_id=$1", id).Scan(&count)
	if status != "ready" || audio != "original.mp3" || count != 1 {
		t.Fatal("original changed")
	}
	var specText, voice string
	db.QueryRow(ctx, "SELECT payload->'pdfTts'->'turns'->0->>'text',payload->'pdfTts'->'voices'->>'narrator' FROM processing_jobs WHERE id=$1", created["jobId"]).Scan(&specText, &voice)
	if specText != draft.Text || voice != "vi_thien_tam_duc" {
		t.Fatal("new draft not reprocessed with requested voice")
	}
	db.Exec(ctx, "UPDATE processing_jobs SET status='failed' WHERE id=$1", created["jobId"])
	db.Exec(ctx, "UPDATE recordings SET deleted_at=now() WHERE id=$1", id)
	if w := request("GET", path, "", "owner"); w.Code != 404 {
		t.Fatalf("deleted source readable: %d", w.Code)
	}
}
