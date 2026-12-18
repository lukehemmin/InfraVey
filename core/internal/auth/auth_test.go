package auth

import "testing"

func TestPasswordAndPermissions(t *testing.T) {
	hash, err := HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("hash failed: %v", err)
	}
	if !VerifyPassword("correct-horse-battery-staple", hash) {
		t.Fatal("expected password verify")
	}
	if VerifyPassword("wrong-password-123", hash) {
		t.Fatal("unexpected verify")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected weak password rejection")
	}
	if !Allowed("owner", "agents.manage") || Allowed("viewer", "agents.manage") {
		t.Fatal("unexpected RBAC decision")
	}
}
