package config

import (
	"slices"
	"testing"
)

func TestCommentsWordVariesUnlessConfigured(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		word := (&SlackReview{}).CommentsWord()
		if !slices.Contains(defaultCommentsWords, word) {
			t.Fatalf("unexpected word %q", word)
		}
		seen[word] = true
	}
	if len(seen) != len(defaultCommentsWords) {
		t.Fatalf("the default word never changed: %v", seen)
	}
	if got := (&SlackReview{Comments: "Notes left"}).CommentsWord(); got != "Notes left" {
		t.Fatalf("configured word was replaced by %q", got)
	}
}
