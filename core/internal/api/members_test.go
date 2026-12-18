package api_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"infra.local/infravey/core/internal/api"
	"infra.local/infravey/core/internal/ca"
	"infra.local/infravey/core/internal/store"
)

const testOrigin = "https://infravey.test"

// scratchDB gives this test its own migrated database: it needs a fresh
// installation, which TestPhase1Integration already consumes on the shared one.
func scratchDB(t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("INFRAVEY_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set INFRAVEY_TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close(context.Background()) })
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := fmt.Sprintf("infravey_members_%x", b)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Skipf("cannot create scratch database: %v", err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	// ConnString() would return the original string, so set the database on
	// the parsed config instead of round-tripping it.
	cfg, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Database = name
	db, err := store.OpenConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

type browser struct {
	t      *testing.T
	base   string
	client *http.Client
}

func newBrowser(t *testing.T, ts *httptest.Server) *browser {
	jar, _ := cookiejar.New(nil)
	c := *ts.Client()
	c.Jar = jar
	return &browser{t: t, base: ts.URL, client: &c}
}

// do sends a request with the public Origin and decodes a JSON reply into out.
func (b *browser) do(method, path string, body any, out any) int {
	b.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, b.base+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", testOrigin)
	res, err := b.client.Do(req)
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func (b *browser) expect(want int, method, path string, body any, out any) {
	b.t.Helper()
	if got := b.do(method, path, body, out); got != want {
		b.t.Fatalf("%s %s: expected %d, got %d", method, path, want, got)
	}
}

type invite struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}

type members struct {
	Items []struct {
		ID         string `json:"id"`
		Email      string `json:"email"`
		Role       string `json:"role"`
		Disabled   bool   `json:"disabled"`
		Self       bool   `json:"self"`
		Manageable bool   `json:"manageable"`
	} `json:"items"`
	AssignableRoles []string `json:"assignable_roles"`
}

func (m members) id(t *testing.T, email string) string {
	t.Helper()
	for _, it := range m.Items {
		if it.Email == email {
			return it.ID
		}
	}
	t.Fatalf("member %s not listed in %+v", email, m.Items)
	return ""
}

func TestMembersAndInvitations(t *testing.T) {
	db := scratchDB(t)
	ctx := context.Background()
	dir := t.TempDir()
	setupFile := filepath.Join(dir, "setup-token")
	_ = os.WriteFile(setupFile, []byte("test-setup-secret-123\n"), 0o600)
	authority, err := ca.LoadOrCreate(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatal(err)
	}
	srv, err := api.New(db, authority, api.Config{PublicOrigin: testOrigin, SetupTokenFile: setupFile})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewTLSServer(srv.Router())
	defer ts.Close()

	const pw = "correct-horse-battery"
	owner := newBrowser(t, ts)
	owner.expect(204, "POST", "/api/v1/setup", map[string]string{"email": "owner@example.com", "password": pw, "setup_token": "test-setup-secret-123"}, nil)
	owner.expect(204, "POST", "/api/v1/auth/login", map[string]string{"email": "owner@example.com", "password": pw}, nil)

	// Input validation and the role ceiling.
	owner.expect(400, "POST", "/api/v1/invitations", map[string]string{"email": "not-an-email", "role": "viewer"}, nil)
	owner.expect(400, "POST", "/api/v1/invitations", map[string]string{"email": "x@example.com", "role": "superuser"}, nil)
	owner.expect(403, "POST", "/api/v1/invitations", map[string]string{"email": "x@example.com", "role": "owner"}, nil)
	owner.expect(409, "POST", "/api/v1/invitations", map[string]string{"email": "Owner@Example.com", "role": "viewer"}, nil)
	noOrigin, _ := http.NewRequest("POST", ts.URL+"/api/v1/invitations", bytes.NewReader([]byte(`{"email":"x@example.com","role":"viewer"}`)))
	if res, err := owner.client.Do(noOrigin); err != nil || res.StatusCode != 403 {
		t.Fatalf("expected 403 without Origin, got %v %v", res.StatusCode, err)
	}

	var adminInv, viewerInv invite
	owner.expect(201, "POST", "/api/v1/invitations", map[string]string{"email": "admin@example.com", "role": "administrator"}, &adminInv)
	owner.expect(201, "POST", "/api/v1/invitations", map[string]string{"email": "viewer@example.com", "role": "viewer"}, &viewerInv)
	var pending struct {
		Items []struct {
			Email string `json:"email"`
		} `json:"items"`
	}
	owner.expect(200, "GET", "/api/v1/invitations", nil, &pending)
	if len(pending.Items) != 2 {
		t.Fatalf("expected 2 pending invitations, got %+v", pending.Items)
	}
	var stored []byte
	if err := db.QueryRow(ctx, `SELECT token_hash FROM user_invitations WHERE id = $1`, adminInv.ID).Scan(&stored); err != nil || bytes.Contains(stored, []byte(adminInv.Token)) || len(stored) != 32 {
		t.Fatalf("invitation token must be stored only as a SHA-256 hash: %v", err)
	}

	// Inspect and accept, without a session.
	anon := newBrowser(t, ts)
	var preview struct{ Email, Role string }
	anon.expect(200, "POST", "/api/v1/invitations/inspect", map[string]string{"token": adminInv.Token}, &preview)
	if preview.Email != "admin@example.com" || preview.Role != "administrator" {
		t.Fatalf("unexpected preview %+v", preview)
	}
	anon.expect(404, "POST", "/api/v1/invitations/inspect", map[string]string{"token": "wrong"}, nil)
	anon.expect(400, "POST", "/api/v1/invitations/accept", map[string]string{"token": adminInv.Token, "password": "short"}, nil)
	anon.expect(200, "POST", "/api/v1/invitations/inspect", map[string]string{"token": adminInv.Token}, nil) // a weak password does not consume it
	anon.expect(204, "POST", "/api/v1/invitations/accept", map[string]string{"token": adminInv.Token, "password": pw}, nil)
	anon.expect(404, "POST", "/api/v1/invitations/accept", map[string]string{"token": adminInv.Token, "password": pw}, nil)

	admin := newBrowser(t, ts)
	admin.expect(204, "POST", "/api/v1/auth/login", map[string]string{"email": "admin@example.com", "password": pw}, nil)
	var me struct{ Role string }
	admin.expect(200, "GET", "/api/v1/auth/me", nil, &me)
	if me.Role != "administrator" {
		t.Fatalf("accepted invitation should grant administrator, got %q", me.Role)
	}

	// An administrator grants only lower roles and replaces lower invitations.
	var operatorInv, viewerInv2 invite
	admin.expect(403, "POST", "/api/v1/invitations", map[string]string{"email": "peer@example.com", "role": "administrator"}, nil)
	admin.expect(201, "POST", "/api/v1/invitations", map[string]string{"email": "operator@example.com", "role": "operator"}, &operatorInv)
	admin.expect(201, "POST", "/api/v1/invitations", map[string]string{"email": "viewer@example.com", "role": "viewer"}, &viewerInv2)
	anon.expect(404, "POST", "/api/v1/invitations/inspect", map[string]string{"token": viewerInv.Token}, nil)
	var peerInv invite
	owner.expect(201, "POST", "/api/v1/invitations", map[string]string{"email": "peer@example.com", "role": "administrator"}, &peerInv)
	admin.expect(403, "POST", "/api/v1/invitations", map[string]string{"email": "peer@example.com", "role": "viewer"}, nil)
	admin.expect(403, "POST", "/api/v1/invitations/"+peerInv.ID+"/revoke", nil, nil)
	owner.expect(204, "POST", "/api/v1/invitations/"+peerInv.ID+"/revoke", nil, nil)
	owner.expect(404, "POST", "/api/v1/invitations/"+peerInv.ID+"/revoke", nil, nil)
	anon.expect(404, "POST", "/api/v1/invitations/inspect", map[string]string{"token": peerInv.Token}, nil)

	anon.expect(204, "POST", "/api/v1/invitations/accept", map[string]string{"token": viewerInv2.Token, "password": pw}, nil)
	viewer := newBrowser(t, ts)
	viewer.expect(204, "POST", "/api/v1/auth/login", map[string]string{"email": "viewer@example.com", "password": pw}, nil)
	viewer.expect(403, "GET", "/api/v1/members", nil, nil)
	viewer.expect(403, "GET", "/api/v1/invitations", nil, nil)
	viewer.expect(403, "POST", "/api/v1/invitations", map[string]string{"email": "z@example.com", "role": "viewer"}, nil)

	var list members
	admin.expect(200, "GET", "/api/v1/members", nil, &list)
	ownerID, adminID, viewerID := list.id(t, "owner@example.com"), list.id(t, "admin@example.com"), list.id(t, "viewer@example.com")
	for _, it := range list.Items {
		want := it.Email == "viewer@example.com"
		if it.Manageable != want || it.Self != (it.ID == adminID) {
			t.Fatalf("unexpected flags for %s: %+v", it.Email, it)
		}
	}
	if fmt.Sprint(list.AssignableRoles) != "[operator viewer]" {
		t.Fatalf("administrator assignable roles: %v", list.AssignableRoles)
	}

	// Members above or equal to the actor, and the actor, are off limits.
	admin.expect(403, "POST", "/api/v1/members/"+ownerID+"/role", map[string]string{"role": "viewer"}, nil)
	admin.expect(403, "POST", "/api/v1/members/"+ownerID+"/disable", nil, nil)
	admin.expect(403, "POST", "/api/v1/members/"+adminID+"/role", map[string]string{"role": "viewer"}, nil)
	admin.expect(403, "POST", "/api/v1/members/"+viewerID+"/role", map[string]string{"role": "administrator"}, nil)
	admin.expect(400, "POST", "/api/v1/members/"+viewerID+"/role", map[string]string{"role": "root"}, nil)
	admin.expect(404, "POST", "/api/v1/members/not-a-uuid/role", map[string]string{"role": "viewer"}, nil)
	admin.expect(204, "POST", "/api/v1/members/"+viewerID+"/role", map[string]string{"role": "operator"}, nil)
	viewer.expect(200, "GET", "/api/v1/auth/me", nil, &me)
	if me.Role != "operator" {
		t.Fatalf("role change should apply to the live session, got %q", me.Role)
	}

	// Disabling ends sessions and blocks login until re-enabled.
	admin.expect(204, "POST", "/api/v1/members/"+viewerID+"/disable", nil, nil)
	viewer.expect(401, "GET", "/api/v1/auth/me", nil, nil)
	viewer.expect(401, "POST", "/api/v1/auth/login", map[string]string{"email": "viewer@example.com", "password": pw}, nil)
	admin.expect(204, "POST", "/api/v1/members/"+viewerID+"/disable", nil, nil) // idempotent
	admin.expect(204, "POST", "/api/v1/members/"+viewerID+"/enable", nil, nil)
	viewer.expect(204, "POST", "/api/v1/auth/login", map[string]string{"email": "viewer@example.com", "password": pw}, nil)

	// Disabling an administrator voids the invitations they issued.
	anon.expect(200, "POST", "/api/v1/invitations/inspect", map[string]string{"token": operatorInv.Token}, nil)
	owner.expect(204, "POST", "/api/v1/members/"+adminID+"/disable", nil, nil)
	admin.expect(401, "GET", "/api/v1/members", nil, nil)
	anon.expect(404, "POST", "/api/v1/invitations/inspect", map[string]string{"token": operatorInv.Token}, nil)
	anon.expect(404, "POST", "/api/v1/invitations/accept", map[string]string{"token": operatorInv.Token, "password": pw}, nil)

	// Expired invitations are rejected.
	var expiring invite
	owner.expect(201, "POST", "/api/v1/invitations", map[string]string{"email": "late@example.com", "role": "viewer"}, &expiring)
	if _, err := db.Exec(ctx, `UPDATE user_invitations SET expires_at = now() - interval '1 second' WHERE id = $1`, expiring.ID); err != nil {
		t.Fatal(err)
	}
	anon.expect(404, "POST", "/api/v1/invitations/accept", map[string]string{"token": expiring.Token, "password": pw}, nil)

	// Members of another organization are invisible.
	var otherOrg, otherUser string
	if err := db.QueryRow(ctx, `INSERT INTO organizations(name) VALUES ('Other') RETURNING id`).Scan(&otherOrg); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, `INSERT INTO users(email, password_hash) VALUES ('other@example.com', 'x') RETURNING id`).Scan(&otherUser); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO organization_members(organization_id, user_id, role) VALUES ($1, $2, 'viewer')`, otherOrg, otherUser); err != nil {
		t.Fatal(err)
	}
	owner.expect(404, "POST", "/api/v1/members/"+otherUser+"/disable", nil, nil)
	owner.expect(200, "GET", "/api/v1/members", nil, &list)
	for _, it := range list.Items {
		if it.ID == otherUser {
			t.Fatal("member of another organization listed")
		}
	}

	// Every change left an audit event.
	want := map[string]int{
		"member.invitation.create": 6, "member.invitation.revoke": 2, "member.invitation.accept": 2,
		"member.role.update": 1, "member.disable": 2, "member.enable": 1,
	}
	for action, n := range want {
		var got int
		if err := db.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE action = $1`, action).Scan(&got); err != nil || got != n {
			t.Errorf("audit %s: got %d, want %d (%v)", action, got, n, err)
		}
	}

	// Concurrent invitations for the same new email leave one pending.
	const racers = 8
	codes := make(chan int, racers)
	var wg sync.WaitGroup
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, _ := http.NewRequest("POST", ts.URL+"/api/v1/invitations", strings.NewReader(`{"email":"race@example.com","role":"viewer"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", testOrigin)
			res, err := owner.client.Do(req)
			if err != nil {
				codes <- 0
				return
			}
			res.Body.Close()
			codes <- res.StatusCode
		}()
	}
	wg.Wait()
	close(codes)
	for c := range codes {
		if c != 201 {
			t.Fatalf("concurrent invitation: expected 201, got %d", c)
		}
	}
	var live int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM user_invitations WHERE email = 'race@example.com' AND accepted_at IS NULL AND revoked_at IS NULL`).Scan(&live); err != nil || live != 1 {
		t.Fatalf("expected exactly 1 pending invitation after concurrent creates, got %d (%v)", live, err)
	}
}
