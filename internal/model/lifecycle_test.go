package model

import "testing"

func TestGameLifecycleHappyPath(t *testing.T) {
	path := []string{GameDraft, GameUploaded, GameValidating, GameConfiguration, GameReview, GamePublished, GameUnpublished, GamePublished, GameArchived}
	for i := 0; i < len(path)-1; i++ {
		if err := ValidateGameTransition(path[i], path[i+1]); err != nil {
			t.Fatalf("%s -> %s should be allowed: %v", path[i], path[i+1], err)
		}
	}
}

func TestGameLifecycleRejectsSkips(t *testing.T) {
	bad := [][2]string{
		{GameDraft, GamePublished},
		{GameUploaded, GamePublished},
		{GameReview, GameUploaded},
		{GamePublished, GameReview},
		{GameArchived, GamePublished},
		{"UNKNOWN", GameDraft},
	}
	for _, pair := range bad {
		if err := ValidateGameTransition(pair[0], pair[1]); err == nil {
			t.Fatalf("%s -> %s should be rejected", pair[0], pair[1])
		}
	}
}
