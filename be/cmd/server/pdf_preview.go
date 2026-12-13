package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/unicode/norm"
)

func registerPDFPreviewRoutes(mux *http.ServeMux, db *pgxpool.Pool, dir string) {

	mux.HandleFunc("GET /api/pdf/previews/latest", func(w http.ResponseWriter, r *http.Request) {
		var id string
		if currentUser(r).ID == "" || db.QueryRow(r.Context(), "SELECT id FROM pdf_previews WHERE owner_id=$1 AND recording_id IS NULL AND status<>'failed' AND created_at>now()-interval '7 days' ORDER BY created_at DESC LIMIT 1", currentUser(r).ID).Scan(&id) != nil {
			http.NotFound(w, r)
			return
		}
		jsonResponse(w, 200, map[string]string{"previewId": id})
	})
	mux.HandleFunc("GET /api/pdf/previews/{previewID}/source", func(w http.ResponseWriter, r *http.Request) {
		var id string
		if db.QueryRow(r.Context(), "SELECT id FROM pdf_previews WHERE id=$1 AND owner_id=$2", r.PathValue("previewID"), currentUser(r).ID).Scan(&id) != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", "inline; filename=source.pdf")
		http.ServeFile(w, r, filepath.Join(dir, id+".pdf"))
	})

	mux.HandleFunc("POST /api/pdf/preview", func(w http.ResponseWriter, r *http.Request) {

		var active int
		if err := db.QueryRow(r.Context(), "SELECT count(*) FROM pdf_previews WHERE owner_id=$1 AND status IN ('queued','processing')", currentUser(r).ID).Scan(&active); err != nil {
			http.Error(w, "Không đọc được hàng đợi PDF", 500)
			return
		}
		if active >= 2 {
			http.Error(w, "Bạn đang có PDF chờ xử lý; hãy đợi hoàn tất", 429)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 201_000_000)
		reader, err := r.MultipartReader()
		if err != nil {
			http.Error(w, "Dữ liệu upload không hợp lệ", 400)
			return
		}
		id := newID()
		path := filepath.Join(dir, id+".pdf")
		committed := false
		defer func() {
			if !committed {
				os.Remove(path)
			}
		}()
		language, filename := "en", ""
		for {
			part, e := reader.NextPart()
			if e == io.EOF {
				break
			}
			if e != nil {
				http.Error(w, "PDF tối đa 200 MB", 413)
				return
			}
			switch part.FormName() {
			case "language":
				raw, e := io.ReadAll(io.LimitReader(part, 16))
				if e != nil {
					http.Error(w, "Ngôn ngữ không hợp lệ", 400)
					return
				}
				language = string(raw)
			case "pdf":
				if filename != "" || strings.ToLower(filepath.Ext(part.FileName())) != ".pdf" {
					http.Error(w, "Chọn một file PDF", 400)
					return
				}
				filename = filepath.Base(part.FileName())
				dst, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
				if e != nil {
					http.Error(w, "Không lưu được PDF", 500)
					return
				}
				n, copyErr := io.Copy(dst, io.LimitReader(part, 200_000_001))
				closeErr := dst.Close()
				if n > 200_000_000 {
					http.Error(w, "PDF tối đa 200 MB", 413)
					return
				}
				if copyErr != nil || closeErr != nil || n == 0 {
					http.Error(w, "Không đọc được PDF", 400)
					return
				}
			default:
				http.Error(w, "Trường upload không hợp lệ", 400)
				return
			}
			part.Close()
		}
		if filename == "" || (language != "en" && language != "vi") {
			http.Error(w, "Chọn PDF và ngôn ngữ hợp lệ", 400)
			return
		}

		_, err = db.Exec(r.Context(), "INSERT INTO pdf_previews(id,owner_id,filename,language) VALUES($1,$2,$3,$4)", id, currentUser(r).ID, filename, language)
		if err != nil {
			os.Remove(path)
			http.Error(w, "Không tạo được tác vụ đọc PDF", 500)
			return
		}
		committed = true
		jsonResponse(w, 202, map[string]any{"previewId": id, "status": "queued", "progress": 0})
	})
	mux.HandleFunc("POST /api/pdf/previews/{previewID}/retry", func(w http.ResponseWriter, r *http.Request) {
		tag, err := db.Exec(r.Context(), "UPDATE pdf_previews SET status='queued',message='Đang tiếp tục các trang chưa hoàn tất' WHERE id=$1 AND owner_id=$2 AND status='failed' AND (SELECT count(*) FROM pdf_previews WHERE owner_id=$2 AND status IN ('queued','processing'))<2", r.PathValue("previewID"), currentUser(r).ID)
		if err != nil {
			http.Error(w, "Không thử lại được PDF", 500)
			return
		}
		if tag.RowsAffected() != 1 {
			http.Error(w, "PDF không thể thử lại hoặc hàng đợi đã đầy", 409)
			return
		}
		jsonResponse(w, 202, map[string]string{"status": "queued"})
	})
	mux.HandleFunc("GET /api/pdf/previews/{previewID}", func(w http.ResponseWriter, r *http.Request) {
		var status, message string
		var progress int
		var raw []byte
		err := db.QueryRow(r.Context(), "SELECT status,progress,message,result FROM pdf_previews WHERE id=$1 AND owner_id=$2", r.PathValue("previewID"), currentUser(r).ID).Scan(&status, &progress, &message, &raw)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		result := map[string]any{}
		if len(raw) > 0 {
			json.Unmarshal(raw, &result)
		}
		result["status"] = status
		result["progress"] = progress
		result["message"] = message
		result["previewId"] = r.PathValue("previewID")
		jsonResponse(w, 200, result)
	})
}

var pdfPageCount = regexp.MustCompile(`(?m)^Pages:\s+(\d+)`)

func needsOCR(text string) bool {
	letters, bad := 0, 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
		if r == '\ufffd' || r == '\x00' {
			bad++
		}
	}
	return letters < 8 || bad > 0
}

func extractPDF(ctx context.Context, path, language string, progress func(int, string)) (map[string]any, error) {
	return extractPDFPages(ctx, path, language, progress, nil, "")
}

func extractPDFPages(ctx context.Context, path, language string, progress func(int, string), db *pgxpool.Pool, previewID string) (map[string]any, error) {
	dir, err := os.MkdirTemp("", "pq-ocr-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	info, err := exec.CommandContext(ctx, "pdfinfo", path).Output()
	if err != nil {
		return nil, fmt.Errorf("Không đọc được PDF; hãy kiểm tra file có bị khóa không")
	}
	match := pdfPageCount.FindSubmatch(info)
	if len(match) != 2 {
		return nil, fmt.Errorf("Không xác định được số trang PDF")
	}
	pages, _ := strconv.Atoi(string(match[1]))
	if pages < 1 || pages > 300 {
		return nil, fmt.Errorf("PDF tối đa 300 trang; hãy chia thành các phần nhỏ")
	}
	texts := make([]string, pages)
	ocrFlags := make([]bool, pages)
	workers := 1
	if os.Getenv("PDF_OCR_WORKERS") == "2" {
		workers = 2
	}
	workCtx, stop := context.WithCancel(ctx)
	defer stop()
	jobs := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	completed := 0
	process := func(page int) (string, bool, error) {
		if db != nil {
			var text string
			var used bool
			e := db.QueryRow(workCtx, "SELECT content,ocr FROM pdf_preview_pages WHERE preview_id=$1 AND page=$2", previewID, page).Scan(&text, &used)
			if e == nil {
				return text, used, nil
			}
			if e != pgx.ErrNoRows {
				return "", false, e
			}
		}
		ctx, cancel := context.WithTimeout(workCtx, 2*time.Minute)
		defer cancel()
		pageDir, e := os.MkdirTemp(dir, "page-*")
		if e != nil {
			return "", false, e
		}
		defer os.RemoveAll(pageDir)
		usedOCR := false
		number := strconv.Itoa(page)
		textPath := filepath.Join(pageDir, "page.txt")
		if err := exec.CommandContext(ctx, "pdftotext", "-f", number, "-l", number, "-layout", "-enc", "UTF-8", path, textPath).Run(); err != nil {
			return "", false, fmt.Errorf("Không đọc được trang %d", page)
		}
		raw, err := readPDFText(textPath)
		if err != nil {
			return "", false, err
		}
		if needsOCR(raw) {

			prefix := filepath.Join(pageDir, "page")
			if err := exec.CommandContext(ctx, "pdftoppm", "-f", number, "-l", number, "-singlefile", "-r", "300", "-scale-to", "4000", "-gray", "-png", path, prefix).Run(); err != nil {
				return "", false, fmt.Errorf("Không chuyển được trang %d thành ảnh", page)
			}
			lang := "eng"
			if language == "vi" {
				lang = "vie+eng"
			}
			command := exec.CommandContext(ctx, "tesseract", prefix+".png", prefix, "-l", lang, "--psm", "3")
			command.Env = append(os.Environ(), "OMP_THREAD_LIMIT=1")
			if err := command.Run(); err != nil {
				return "", false, fmt.Errorf("OCR trang %d thất bại; hãy kiểm tra chất lượng bản scan", page)
			}
			raw, err = readPDFText(textPath)
			if err != nil {
				return "", false, err
			}
			usedOCR = true
			os.Remove(prefix + ".png")
		}
		if db != nil {
			_, e := db.Exec(workCtx, "INSERT INTO pdf_preview_pages(preview_id,page,content,ocr) VALUES($1,$2,$3,$4) ON CONFLICT(preview_id,page) DO UPDATE SET content=excluded.content,ocr=excluded.ocr", previewID, page, raw, usedOCR)
			if e != nil {
				return "", false, e
			}
		}
		return raw, usedOCR, nil
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for page := range jobs {
				text, used, e := process(page)
				mu.Lock()
				if e != nil {
					if firstErr == nil {
						firstErr = e
						stop()
					}
					mu.Unlock()
					continue
				}
				texts[page-1], ocrFlags[page-1] = text, used
				completed++
				progress(completed*95/pages, fmt.Sprintf("Đã đọc %d/%d trang", completed, pages))
				mu.Unlock()
			}
		}()
	}
dispatch:
	for page := 1; page <= pages; page++ {
		select {
		case jobs <- page:
		case <-workCtx.Done():
			break dispatch
		}
	}
	close(jobs)
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	total, ocrPages := 0, 0
	for i, text := range texts {
		total += len([]rune(text))
		if ocrFlags[i] {
			ocrPages++
		}
	}
	if total > 1_200_000 {
		return nil, fmt.Errorf("Nội dung vượt quá 1.200.000 ký tự")
	}
	turns := parsePDFTurns(strings.Join(texts, "\n"))
	if language == "vi" {
		turns = parseVietnameseTurns(texts)
	}
	if len(turns) == 0 {
		return nil, fmt.Errorf("Không tìm thấy nội dung đọc được trong PDF")
	}
	for _, turn := range turns {
		if len([]rune(turn.Text)) > 4000 {
			return nil, fmt.Errorf("Một câu trong PDF vượt quá 4.000 ký tự; hãy nhập bằng văn bản và thêm dấu kết câu hoặc xuống đoạn")
		}
	}
	if len(turns) > 20000 {
		return nil, fmt.Errorf("Tối đa 20.000 đoạn đọc; hãy chia PDF nhỏ hơn")
	}
	var thumbnail []byte
	prefix := filepath.Join(dir, "cover")
	if exec.CommandContext(ctx, "pdftoppm", "-f", "1", "-singlefile", "-scale-to", "640", "-jpeg", path, prefix).Run() == nil {
		thumbnail, _ = os.ReadFile(prefix + ".jpg")
		if len(thumbnail) > 250000 {
			thumbnail = nil
		}
	}
	return map[string]any{"pages": pages, "ocrPages": ocrPages, "turns": turns, "thumbnail": thumbnail, "language": language}, nil
}

func readPDFText(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil || info.Size() > 512000 {
		return "", fmt.Errorf("Nội dung trang PDF quá dài")
	}
	raw, err := os.ReadFile(path)
	return norm.NFC.String(string(raw)), err
}

func parseVietnameseTurns(pages []string) []pdfTurn {
	turns := []pdfTurn{}
	for _, page := range pages {
		// Keep each paragraph whole; split oversized paragraphs only at sentence endings.
		for _, paragraph := range regexp.MustCompile(`\n\s*\n`).Split(strings.TrimSpace(page), -1) {
			paragraph = strings.Join(strings.Fields(strings.ReplaceAll(paragraph, "\f", " ")), " ")
			for _, text := range naturalSpeechChunks(paragraph) {
				turns = append(turns, pdfTurn{"narrator", text})
			}
		}
	}
	return turns
}

func processPDFPreviews(ctx context.Context, db *pgxpool.Pool, dir string) {
	// A session lock makes restart recovery safe when more than one API instance runs.
	conn, err := db.Acquire(ctx)
	if err != nil {
		return
	}
	defer conn.Release()
	var locked bool
	if conn.QueryRow(ctx, "SELECT pg_try_advisory_lock(735302)").Scan(&locked) != nil || !locked {
		return
	}
	defer conn.Exec(context.Background(), "SELECT pg_advisory_unlock(735302)")
	db.Exec(ctx, "UPDATE pdf_previews SET status='queued',progress=0,message='Đang khôi phục OCR' WHERE status='processing'")
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	nextCleanup := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		if time.Now().After(nextCleanup) {
			rows, err := db.Query(ctx, "DELETE FROM pdf_previews WHERE recording_id IS NULL AND status IN ('ready','failed') AND created_at<now()-interval '7 days' RETURNING id")
			if err == nil {
				for rows.Next() {
					var expired string
					if rows.Scan(&expired) == nil {
						os.Remove(filepath.Join(dir, expired+".pdf"))
					}
				}
				rows.Close()
			}
			nextCleanup = time.Now().Add(time.Hour)
		}
		var id, filename, language string
		err := db.QueryRow(ctx, "UPDATE pdf_previews SET status='processing' WHERE id=(SELECT id FROM pdf_previews WHERE status='queued' ORDER BY created_at LIMIT 1) RETURNING id,filename,language").Scan(&id, &filename, &language)
		if err != nil {
			continue
		}
		jobCtx, cancel := context.WithTimeout(ctx, 2*time.Hour)
		result, err := extractPDFPages(jobCtx, filepath.Join(dir, id+".pdf"), language, func(percent int, message string) {
			db.Exec(ctx, "UPDATE pdf_previews SET progress=$2,message=$3 WHERE id=$1", id, percent, message)
		}, db, id)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("PDF OCR %s: %v", id, err)
			db.Exec(ctx, "UPDATE pdf_previews SET status='failed',message=$2 WHERE id=$1", id, err.Error())
			continue
		}
		result["filename"] = filename
		result["title"] = strings.TrimSuffix(filename, filepath.Ext(filename))
		raw, _ := json.Marshal(result)
		db.Exec(ctx, "UPDATE pdf_previews SET status='ready',progress=100,message='Đã đọc xong PDF',result=$2 WHERE id=$1", id, raw)
	}
}
