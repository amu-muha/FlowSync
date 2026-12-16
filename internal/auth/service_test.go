package auth

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("supersecret123")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if err := VerifyPassword(hash, "supersecret123"); err != nil {
		t.Fatalf("VerifyPassword failed for valid password: %v", err)
	}
	if err := VerifyPassword(hash, "wrongpassword"); err == nil {
		t.Fatal("VerifyPassword succeeded for wrong password")
	}
}

func TestAccessTokenRoundTrip(t *testing.T) {
	svc := NewService(nil, "test-secret-key", 15*time.Minute, 24*time.Hour)
	uid := uuid.New()

	token, err := svc.GenerateAccessToken(uid, "user@example.com", RoleCustomer)
	if err != nil {
		t.Fatalf("GenerateAccessToken failed: %v", err)
	}

	claims, err := svc.ParseAccessToken(token)
	if err != nil {
		t.Fatalf("ParseAccessToken failed: %v", err)
	}
	if claims.UserID != uid || claims.Email != "user@example.com" || claims.Role != RoleCustomer {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Wrong secret must fail verification.
	otherSvc := NewService(nil, "other-secret", 15*time.Minute, 24*time.Hour)
	if _, err := otherSvc.ParseAccessToken(token); err == nil {
		t.Fatal("expected ParseAccessToken to fail with wrong secret")
	}
}

