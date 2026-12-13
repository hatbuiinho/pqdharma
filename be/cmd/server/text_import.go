package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Preserve paragraphs and spelling; never introduce a cut inside a sentence.
func parseTextSpeech(text string, skipSymbols bool) ([]pdfTurn, int, error) {
	if !utf8.ValidString(text) || strings.ContainsRune(text, '\x00') {
		return nil, 0, fmt.Errorf("Văn bản cần dùng UTF-8, không chứa ký tự NUL")
	}
	if utf8.RuneCountInString(text) > 1_200_000 {
		return nil, 0, fmt.Errorf("Nội dung tối đa 1.200.000 ký tự")
	}
	text = strings.TrimPrefix(text, "\ufeff")
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text)
	turns := []pdfTurn{}
	skipped := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		readable := strings.IndexFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) >= 0
		if !readable && skipSymbols {
			skipped++
			continue
		}
		for _, chunk := range naturalSpeechChunks(line) {
			if utf8.RuneCountInString(chunk) > 4000 {
				return nil, skipped, fmt.Errorf("Một câu vượt quá 4.000 ký tự; hãy thêm dấu kết câu hoặc xuống đoạn trước khi tạo audio")
			}
			turns = append(turns, pdfTurn{Speaker: "narrator", Text: chunk})
		}
	}
	if len(turns) == 0 {
		return nil, skipped, fmt.Errorf("Hãy nhập nội dung có chữ hoặc số để tạo giọng đọc")
	}
	if len(turns) > 20000 {
		return nil, skipped, fmt.Errorf("Tối đa 20.000 đoạn đọc; hãy chia nhỏ văn bản")
	}
	return turns, skipped, nil
}

func registerTextPreview(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/text/preview", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
		var input struct {
			Text        string `json:"text"`
			SkipSymbols bool   `json:"skipSymbols"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil {
			http.Error(w, "Văn bản không hợp lệ", 400)
			return
		}
		turns, skipped, err := parseTextSpeech(input.Text, input.SkipSymbols)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		jsonResponse(w, 200, map[string]any{"turns": turns, "skipped": skipped, "parts": len(splitPDFSpeech(turns))})
	})
}

// A paragraph is one turn unless it exceeds the service limit. Sentence endings
// are the only valid split points; oversize sentences are rejected by the caller.
func naturalSpeechChunks(text string) []string {
	runes := []rune(strings.TrimSpace(text))
	chunks := []string{}
	for len(runes) > 4000 {
		cut, next := 0, 0
		for i := range runes {
			end := speechSentenceEnd(runes, i)
			if end == 0 {
				continue
			}
			if end <= 4000 {
				cut = end
			} else {
				next = end
				break
			}
		}
		if cut == 0 {
			cut = next
		}
		if cut == 0 {
			break
		}
		chunks = append(chunks, strings.TrimSpace(string(runes[:cut])))
		runes = runes[cut:]
		for len(runes) > 0 && unicode.IsSpace(runes[0]) {
			runes = runes[1:]
		}
	}
	if len(runes) > 0 {
		chunks = append(chunks, strings.TrimSpace(string(runes)))
	}
	return chunks
}

func speechSentenceEnd(text []rune, index int) int {
	if !strings.ContainsRune(".!?…", text[index]) {
		return 0
	}
	end := index + 1
	// Keep ellipses, combined punctuation, and closing quotes with the sentence.
	for end < len(text) && strings.ContainsRune(".!?…\"'”’»)]}", text[end]) {
		end++
	}
	if end < len(text) && !unicode.IsSpace(text[end]) {
		return 0
	}
	// Dots within numbers and common abbreviations are not sentence boundaries.
	if text[index] == '.' && end == index+1 {
		start := index
		for start > 0 && !unicode.IsSpace(text[start-1]) {
			start--
		}
		word := strings.ToLower(string(text[start:index]))
		switch word {
		case "ts", "ths", "pgs", "gs", "dr", "mr", "mrs", "ms", "tp", "q", "p", "v.v", "v.d":
			return 0
		}
	}
	return end
}
