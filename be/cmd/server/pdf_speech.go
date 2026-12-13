package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"time"
)

// Short, authenticated previews use the same private engines and voices as durable jobs.
func registerPDFSpeechPreview(mux *http.ServeMux) {
	slots := make(chan struct{}, 1)
	mux.HandleFunc("POST /api/pdf/speech-preview", func(w http.ResponseWriter, r *http.Request) {
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "Đang tạo giọng thử; vui lòng chờ", 429)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32000)
		var input struct {
			FullText bool    `json:"fullText"`
			Language string  `json:"language"`
			Text     string  `json:"text"`
			Voice    string  `json:"voice"`
			Speed    float64 `json:"speed"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || len([]rune(input.Text)) > 4000 {
			http.Error(w, "Đoạn nghe thử tối đa 4.000 ký tự", 400)
			return
		}
		spec := pdfImport{Title: "preview", Language: input.Language, Turns: []pdfTurn{{Speaker: "narrator", Text: input.Text}}, Voices: map[string]string{"narrator": input.Voice}, Speed: input.Speed}
		if err := validatePDFImport(&spec); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		origin := os.Getenv("TTS_ORIGIN")
		if origin == "" {
			origin = "http://pq-dharma-tts:8000"
		}
		if spec.Language == "vi" {
			origin = os.Getenv("TTS_VI_ORIGIN")
			if origin == "" {
				origin = "http://pq-dharma-tts-vi:8000"
			}
		}
		previewText := speechPreviewText(input.Text)
		if input.FullText {
			previewText = input.Text
		}
		raw, _ := json.Marshal(map[string]any{"text": previewText, "voice": input.Voice, "speed": input.Speed})
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		request, err := http.NewRequestWithContext(ctx, "POST", origin+"/synthesize", bytes.NewReader(raw))
		if err != nil {
			http.Error(w, "Không kết nối được giọng đọc", 503)
			return
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			http.Error(w, "Không tạo được giọng thử; hãy thử lại", 503)
			return
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			http.Error(w, "Không tạo được giọng thử; hãy thử lại", 503)
			return
		}
		audio, err := io.ReadAll(io.LimitReader(response.Body, 32_000_001))
		if err != nil || len(audio) > 32_000_000 {
			http.Error(w, "Đoạn nghe thử quá dài", 503)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(audio)
	})
}

// Preview complete sentences rather than cutting off speech at character 300.
func speechPreviewText(text string) string {
	runes := []rune(text)
	if len(runes) <= 300 {
		return text
	}
	last := 0
	for i := range runes {
		end := speechSentenceEnd(runes, i)
		if end == 0 {
			continue
		}
		if end > 300 {
			if last > 0 {
				return string(runes[:last])
			}
			return string(runes[:end])
		}
		last = end
	}
	if last > 0 {
		return string(runes[:last])
	}
	return text
}
