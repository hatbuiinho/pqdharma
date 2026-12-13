package main

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5/pgxpool"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fake external executables exercise scheduling, isolation, ordering and failures
// without depending on a particular OCR model's output.
func installPDFTools(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	scripts := map[string]string{
		"pdfinfo":   "#!/bin/sh\nprintf 'Pages: 60\\n'\n",
		"pdftotext": "#!/bin/sh\nif [ \"$2\" = \"${FAIL_PAGE:-none}\" ]; then exit 1; fi\nfor last; do :; done\nprintf 'Trang tiếng Việt số %s.\\n' \"$2\" > \"$last\"\n",
		"pdftoppm":  "#!/bin/sh\nexit 1\n",
	}
	for name, script := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

func TestLargePDFParallelOrder(t *testing.T) {
	installPDFTools(t)
	t.Setenv("PDF_OCR_WORKERS", "2")
	previous := 0
	result, err := extractPDF(context.Background(), "unused.pdf", "vi", func(percent int, _ string) {
		if percent < previous {
			t.Error("progress moved backwards")
		}
		previous = percent
	})
	if err != nil {
		t.Fatal(err)
	}
	turns := result["turns"].([]pdfTurn)
	if result["pages"] != 60 || len(turns) != 60 || turns[0].Text != "Trang tiếng Việt số 1." || turns[59].Text != "Trang tiếng Việt số 60." {
		t.Fatalf("incorrect page order: %+v", result)
	}
}

func TestLargePDFFailedPage(t *testing.T) {
	installPDFTools(t)
	t.Setenv("PDF_OCR_WORKERS", "2")
	t.Setenv("FAIL_PAGE", "3")
	if _, err := extractPDF(context.Background(), "unused.pdf", "vi", func(int, string) {}); err == nil {
		t.Fatal("failed page silently accepted")
	}
}

func testLargePDFRecovery(t *testing.T, db *pgxpool.Pool) {
	installPDFTools(t)
	t.Setenv("PDF_OCR_WORKERS", "1")
	t.Setenv("FAIL_PAGE", "3")
	id := newID()
	if _, err := db.Exec(context.Background(), "INSERT INTO pdf_previews(id,owner_id,filename,language,status) VALUES($1,'','scan.pdf','vi','failed')", id); err != nil {
		t.Fatal(err)
	}
	if _, err := extractPDFPages(context.Background(), "unused.pdf", "vi", func(int, string) {}, db, id); err == nil {
		t.Fatal("expected failure")
	}
	var count int
	if err := db.QueryRow(context.Background(), "SELECT count(*) FROM pdf_preview_pages WHERE preview_id=$1", id).Scan(&count); err != nil || count != 2 {
		t.Fatalf("checkpoints: %d %v", count, err)
	}
	// Page 1 now fails if executed: success proves completed pages were reused.
	t.Setenv("FAIL_PAGE", "1")
	result, err := extractPDFPages(context.Background(), "unused.pdf", "vi", func(int, string) {}, db, id)
	if err != nil || result["pages"] != 60 {
		t.Fatalf("resume: %v", err)
	}
	mux := http.NewServeMux()
	dir := t.TempDir()
	registerPDFRoutes(mux, db, dir, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/pdf/previews/"+id+"/retry", nil))
	if w.Code != 202 {
		t.Fatalf("retry: %d %s", w.Code, w.Body.String())
	}
	boundary := "large-pdf-test"
	body := io.MultiReader(strings.NewReader("--"+boundary+"\r\nContent-Disposition: form-data; name=\"pdf\"; filename=\"scan.pdf\"\r\nContent-Type: application/pdf\r\n\r\n"), strings.NewReader(strings.Repeat("x", 21_000_000)), strings.NewReader("\r\n--"+boundary+"\r\nContent-Disposition: form-data; name=\"language\"\r\n\r\nvi\r\n--"+boundary+"--\r\n"))
	req := httptest.NewRequest("POST", "/api/pdf/preview", body)
	req.Header.Set("Content-Type", "multipart/form-data; boundary="+boundary)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 202 {
		t.Fatalf("large upload: %d %s", w.Code, w.Body.String())
	}
	spec := pdfImport{Title: "Sách scan", Language: "vi", Voices: map[string]string{"narrator": "vi_mai_anh"}, Speed: 1}
	for i := 0; i < 21; i++ {
		spec.Turns = append(spec.Turns, pdfTurn{Speaker: "narrator", Text: strings.Repeat("ệ", 1000)})
	}
	raw, _ := json.Marshal(spec)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/recordings/pdf", strings.NewReader(string(raw))))
	if w.Code != 202 {
		t.Fatalf("multi-part import: %d %s", w.Code, w.Body.String())
	}
	var response struct {
		RecordingIDs []string `json:"recordingIds"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || len(response.RecordingIDs) != 2 {
		t.Fatalf("multi-part response: %s %v", w.Body.String(), err)
	}
	for i, recordingID := range response.RecordingIDs {
		var title string
		var payload []byte
		if err := db.QueryRow(context.Background(), "SELECT r.title,j.payload FROM recordings r JOIN processing_jobs j ON j.recording_id=r.id WHERE r.id=$1", recordingID).Scan(&title, &payload); err != nil {
			t.Fatal(err)
		}
		var job struct {
			Spec pdfImport `json:"pdfTts"`
		}
		if err := json.Unmarshal(payload, &job); err != nil {
			t.Fatal(err)
		}
		expected := 20
		if i == 1 {
			expected = 1
		}
		if len(job.Spec.Turns) != expected || job.Spec.Voices["narrator"] != "vi_mai_anh" || !strings.Contains(title, "Phần") {
			t.Fatal("part lost text, voice or title")
		}
		db.Exec(context.Background(), "UPDATE processing_jobs SET status='failed' WHERE recording_id=$1", recordingID)
	}
	// Keep the shared suite's queue clean.
	db.Exec(context.Background(), "UPDATE pdf_previews SET status='failed' WHERE owner_id='' AND status='queued'")
}
