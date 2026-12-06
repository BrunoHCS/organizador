package search

import (
	"strings"
	"testing"
)

func TestFTSQueryTreatsInputAsTerms(t *testing.T) {
	got := FTSQuery(`fotossíntese: "fase OR prova"`)
	want := `"fotossíntese" AND "fase" AND "OR" AND "prova"`
	if got != want {
		t.Fatalf("FTSQuery() = %q, want %q", got, want)
	}
	if FTSQuery(" !!! ") != "" {
		t.Fatal("punctuation-only query should produce no FTS expression")
	}
}

func TestTruncateContentUsesUTF8SafeFixedLimit(t *testing.T) {
	input := strings.Repeat("ação ", ContentIndexLimit/5+10)
	text, truncated, indexedBytes := TruncateContent(input)
	if !truncated || indexedBytes > ContentIndexLimit || len(text) != indexedBytes {
		t.Fatalf("truncation = (%d bytes, %v, %d indexed bytes)", len(text), truncated, indexedBytes)
	}
}
