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

func TestRoleRanks(t *testing.T) {
	cases := []struct {
		actor, role string
		want        bool
	}{
		{"owner", "administrator", true},
		{"owner", "viewer", true},
		{"owner", "owner", false},
		{"administrator", "operator", true},
		{"administrator", "administrator", false},
		{"administrator", "owner", false},
		{"operator", "viewer", false},
		{"viewer", "viewer", false},
		{"owner", "superuser", false},
		{"", "viewer", false},
	}
	for _, c := range cases {
		if got := CanAssign(c.actor, c.role); got != c.want {
			t.Errorf("CanAssign(%q, %q) = %v, want %v", c.actor, c.role, got, c.want)
		}
		if got := CanManage(c.actor, c.role); got != c.want {
			t.Errorf("CanManage(%q, %q) = %v, want %v", c.actor, c.role, got, c.want)
		}
	}
	if !Allowed("administrator", "members.manage") || Allowed("operator", "members.manage") || Allowed("viewer", "members.read") {
		t.Fatal("unexpected members permission decision")
	}
}
