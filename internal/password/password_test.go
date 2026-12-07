package password_test

import (
	"strings"
	"testing"

	"github.com/AckermannM/acoustic-bot/internal/password"
)

func TestTheRightPasswordVerifies(t *testing.T) {
	hash, err := password.Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	ok, err := password.Verify("correct horse battery staple", hash)
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Error("Verify = false for the password that was hashed")
	}
}

func TestAWrongPasswordDoesNotVerify(t *testing.T) {
	hash, err := password.Hash("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"", "correct horse battery stapl", "Correct horse battery staple"} {
		ok, err := password.Verify(wrong, hash)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			t.Errorf("Verify(%q) = true", wrong)
		}
	}
}

func TestHashesAreArgon2idAndSalted(t *testing.T) {
	a, err := password.Hash("same password")
	if err != nil {
		t.Fatal(err)
	}
	b, err := password.Hash("same password")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Error("two hashes of the same password are equal; the salt is missing")
	}
	if !strings.HasPrefix(a, "$argon2id$v=19$") {
		t.Errorf("hash = %q, want a PHC argon2id string", a)
	}
	if strings.Contains(a, "same password") {
		t.Error("hash contains the password")
	}
}

func TestMalformedHashesAreErrors(t *testing.T) {
	for _, bad := range []string{
		"",
		"plaintext",
		"$2a$10$abcdefghijklmnopqrstuuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ01",
		"$argon2i$v=19$m=65536,t=3,p=4$c2FsdA$aGFzaA",
		"$argon2id$v=18$m=65536,t=3,p=4$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=x,t=3,p=4$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=65536,t=3,p=4$!!!$aGFzaA",
		"$argon2id$v=19$m=65536,t=3,p=4$c2FsdA",
	} {
		if ok, err := password.Verify("x", bad); err == nil || ok {
			t.Errorf("Verify(_, %q) = %v, %v; want false and an error", bad, ok, err)
		}
	}
}
