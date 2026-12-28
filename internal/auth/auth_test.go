package auth

import (
	"testing"
	"github.com/google/uuid"
	"time"
)

func TestValidToken(t *testing.T) {
	testUUID := uuid.New()
	secret := "thisisatokensecret"

	token, err := MakeJWT(testUUID, secret, 1 * time.Hour)
	if err != nil {
		t.Fatalf("could not produce token %s", err)
	}

	gotUUID, err := ValidateJWT(token, secret)
	if err != nil {
		t.Fatalf("could not validate token %s", err)
	}
	
	if gotUUID != testUUID {
		t.Errorf("got %v, want %v", gotUUID, testUUID)
	}
}

func TestInvalidToken(t *testing.T) {
	testUUID := uuid.New()
	wrongUUID := uuid.New()
	secret := "thisisatokensecret"

	token, err := MakeJWT(wrongUUID, secret, 1 * time.Hour)
	if err != nil {
		t.Fatalf("could not produce token %s", err)
	}

	gotUUID, err := ValidateJWT(token, secret)
	if err != nil {
		t.Fatalf("could not validate token %s", err)
	}
	
	if gotUUID == testUUID {
		t.Errorf("got %v, want %v", gotUUID, testUUID)
	}
}

func TestWrongSecret(t *testing.T) {
	testUUID := uuid.New()
	token, err := MakeJWT(testUUID, "thisisatokensecret", 1 * time.Hour)
	if err != nil {
		t.Fatalf("could not produce token %s", err)
	}

	_, err = ValidateJWT(token, "wrong-secret")
	if err == nil {
		t.Fatal("expected an error for the wrong secret, got nil")
	}
}

func TestExpiredToken(t *testing.T) {
	testUUID := uuid.New()
	secret := "thisisatokensecret"

	token, err := MakeJWT(testUUID, secret, -time.Hour)
	if err != nil {
		t.Fatalf("could not produce token: %s", err)
	}

	_, err = ValidateJWT(token, secret)
	if err == nil {
		t.Fatal("expected an error for an expired token, got nil")
	}
}