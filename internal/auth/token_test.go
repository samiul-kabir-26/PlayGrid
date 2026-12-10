package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAccessTokenRoundTrip(t *testing.T) {
	tm := NewTokenManager("0123456789abcdef")
	userID := uuid.New()
	token, err := tm.IssueAccessToken(userID, "GAME_ADMIN", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := tm.Verify(token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Subject != userID || claims.Role != "GAME_ADMIN" || claims.Type != "access" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestLaunchTokenIsSeparateFromAccessToken(t *testing.T) {
	tm := NewTokenManager("0123456789abcdef")
	sessionID := uuid.New()
	token, err := tm.IssueLaunchToken(uuid.New(), sessionID, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := tm.Verify(token)
	if err != nil {
		t.Fatal(err)
	}
	if claims.Type != "launch" || claims.SessionID != sessionID {
		t.Fatalf("unexpected claims: %+v", claims)
	}
}

func TestTokensRejectTamperingAndExpiry(t *testing.T) {
	tm := NewTokenManager("0123456789abcdef")
	token, err := tm.IssueAccessToken(uuid.New(), "USER", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(token, ".")
	parts[1] = strings.Replace(parts[1], parts[1][0:1], "A", 1)
	if _, err := tm.Verify(strings.Join(parts, ".")); err == nil {
		t.Fatal("expected tampered token to be rejected")
	}
	if _, err := NewTokenManager("different-secret-xx").Verify(token); err == nil {
		t.Fatal("expected token signed with another secret to be rejected")
	}

	expired, err := tm.IssueAccessToken(uuid.New(), "USER", -time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tm.Verify(expired); err != ErrExpiredToken {
		t.Fatalf("expected ErrExpiredToken, got %v", err)
	}
}
