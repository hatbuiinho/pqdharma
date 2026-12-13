package main

import (
	"strings"
	"testing"
)

func TestRegenerationDraftRetainsParagraphsAndLimitsBookPart(t *testing.T) {
	text := "Nam mô Phật.\n\nNguyện an lành."
	spec := pdfImport{ReviewedText: text, Turns: []pdfTurn{{"narrator", "Nam mô Phật."}, {"narrator", "Nguyện an lành."}}}
	mode, draft := regenerationDraft(spec)
	if mode != "text" || draft != text {
		t.Fatalf("lost paragraphs: %q %q", mode, draft)
	}
	spec.ReviewedText += "\nNội dung phần khác."
	_, draft = regenerationDraft(spec)
	if strings.Contains(draft, "phần khác") {
		t.Fatal("recreated the full book from one part")
	}
	spec = pdfImport{Turns: []pdfTurn{{"narrator", "Đoạn bị cắt"}, {"narrator", "giữa câu."}, {"narrator", "Đoạn mới…"}}}
	_, draft = regenerationDraft(spec)
	if draft != "Đoạn bị cắt giữa câu.\nĐoạn mới…" {
		t.Fatalf("did not rejoin old fragments: %q", draft)
	}
}

func TestRegenerationDraftPreservesMultipleSpeakers(t *testing.T) {
	spec := pdfImport{Turns: []pdfTurn{{"woman", "Hello."}, {"man", "Good afternoon."}}}
	if mode, text := regenerationDraft(spec); mode != "pdf" || text != "" {
		t.Fatal("multi-speaker source flattened")
	}
}
