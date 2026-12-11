package app

import "testing"

func TestLikePatternEscapesWildcards(t *testing.T) {
	if got, want := likePattern(`50%_a\b`), `%50\%\_a\\b%`; got != want {
		t.Errorf("likePattern = %q, want %q", got, want)
	}
}
