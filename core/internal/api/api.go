package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"

	"infra.local/infravey/core/internal/auth"
	"infra.local/infravey/core/internal/ca"
	"infra.local/infravey/core/internal/metrics"
	"infra.local/infravey/core/internal/store"
)

const sessionCookie = "infravey_session"

type Config struct {
	PublicOrigin   string
	SetupTokenFile string
	OfflineAfter   time.Duration
	SessionTTL     time.Duration
	EnrollTokenTTL time.Duration
	InviteTTL      time.Duration
	AgentCertTTL   time.Duration
	Log            *slog.Logger
}

type Server struct {
	db            *pgxpool.Pool
	ca            *ca.Authority
	cfg           Config
	origin        string
	log           *slog.Logger
	mu            sync.Mutex
	fails         map[[32]byte]failState
	passwordSlots chan struct{}
}

type failState struct {
	count int
	until time.Time
}

type principal struct {
	UserID string `json:"id"`
	Email  string `json:"email"`
	Role   string `json:"role"`
	OrgID  string `json:"organization_id"`
}

type ctxKey int

const principalKey ctxKey = 1

func New(db *pgxpool.Pool, authority *ca.Authority, cfg Config) (*Server, error) {
	u, err := url.Parse(cfg.PublicOrigin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || cfg.PublicOrigin != "https://"+u.Host || u.Port() == "443" {
		return nil, errors.New("INFRAVEY_PUBLIC_ORIGIN must be an exact https:// origin")
	}
	if cfg.OfflineAfter <= 0 {
		cfg.OfflineAfter = 30 * time.Second
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = 12 * time.Hour
	}
	if cfg.EnrollTokenTTL <= 0 {
		cfg.EnrollTokenTTL = 15 * time.Minute
	}
	if cfg.InviteTTL <= 0 {
		cfg.InviteTTL = 72 * time.Hour
	}
	if cfg.AgentCertTTL <= 0 {
		cfg.AgentCertTTL = 365 * 24 * time.Hour
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Server{
		db: db, ca: authority, cfg: cfg,
		origin: "https://" + strings.ToLower(u.Host),
		log:    cfg.Log, fails: make(map[[32]byte]failState), passwordSlots: make(chan struct{}, 2),
	}, nil
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID, s.headers, middleware.Recoverer, middleware.Timeout(10*time.Second))
	setupLimit := rate.NewLimiter(rate.Every(2*time.Second), 5)
	loginLimit := rate.NewLimiter(rate.Every(time.Second), 10)
	enrollLimit := rate.NewLimiter(rate.Every(500*time.Millisecond), 20)
	// Opening an invitation link inspects it; accepting hashes a password.
	// Separate buckets keep page loads from starving the accept step.
	inspectLimit := rate.NewLimiter(rate.Every(time.Second), 10)
	acceptLimit := rate.NewLimiter(rate.Every(time.Second), 10)
	r.Get("/healthz", s.healthz)
	r.Route("/api/v1", func(r chi.Router) {
		r.Get("/setup", s.setupStatus)
		r.Post("/setup", s.browserOrigin(limited(setupLimit, s.setup)))
		r.Post("/auth/login", s.browserOrigin(limited(loginLimit, s.login)))
		r.Post("/agents/enroll", limited(enrollLimit, s.enrollAgent))
		// Invitation links are used before the invitee has a session.
		r.Post("/invitations/inspect", s.browserOrigin(limited(inspectLimit, s.inspectInvitation)))
		r.Post("/invitations/accept", s.browserOrigin(limited(acceptLimit, s.acceptInvitation)))
		r.Group(func(r chi.Router) {
			r.Use(s.requireSession)
			r.Get("/auth/me", s.me)
			r.Post("/auth/logout", s.browserOrigin(s.logout))
			r.With(s.requirePerm("nodes.read")).Get("/nodes", s.listNodes)
			r.With(s.requirePerm("nodes.read")).Get("/nodes/{id}", s.getNode)
			r.With(s.requirePerm("metrics.read")).Get("/nodes/{id}/metrics", s.nodeMetrics)
			r.With(s.requirePerm("agents.manage")).Post("/agents/enrollment-tokens", s.browserOrigin(s.createEnrollmentToken))
			r.With(s.requirePerm("agents.manage")).Post("/agents/{id}/revoke", s.browserOrigin(s.revokeAgent))
			r.With(s.requirePerm("audit.read")).Get("/audit-logs", s.auditLogs)
			r.With(s.requirePerm("members.read")).Get("/members", s.listMembers)
			r.With(s.requirePerm("members.manage")).Post("/members/{id}/role", s.browserOrigin(s.updateMemberRole))
			r.With(s.requirePerm("members.manage")).Post("/members/{id}/disable", s.browserOrigin(s.disableMember))
			r.With(s.requirePerm("members.manage")).Post("/members/{id}/enable", s.browserOrigin(s.enableMember))
			r.With(s.requirePerm("members.read")).Get("/invitations", s.listInvitations)
			r.With(s.requirePerm("members.manage")).Post("/invitations", s.browserOrigin(s.createInvitation))
			r.With(s.requirePerm("members.manage")).Post("/invitations/{id}/revoke", s.browserOrigin(s.revokeInvitation))
		})
	})
	return r
}

func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		if id := middleware.GetReqID(r.Context()); id != "" {
			w.Header().Set("X-Request-Id", id)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) browserOrigin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		origin := strings.ToLower(strings.TrimSpace(r.Header.Get("Origin")))
		if origin == "" || origin != s.origin {
			writeErr(w, 403, "invalid_origin", "origin check failed")
			return
		}
		next(w, r)
	}
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		writeErr(w, 503, "db_unavailable", "database unavailable")
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ok"})
}

func (s *Server) setupStatus(w http.ResponseWriter, r *http.Request) {
	var ok bool
	if err := s.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM installation)`).Scan(&ok); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"initialized": ok})
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email      string `json:"email"`
		Password   string `json:"password"`
		SetupToken string `json:"setup_token"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if !validEmail(req.Email) {
		writeErr(w, 400, "invalid_email", "valid email required")
		return
	}
	if s.cfg.SetupTokenFile == "" {
		writeErr(w, 503, "setup_disabled", "setup token file not configured")
		return
	}
	tb, err := os.ReadFile(s.cfg.SetupTokenFile)
	if err != nil {
		writeErr(w, 503, "setup_unavailable", "setup token unreadable")
		return
	}
	expected := strings.TrimSpace(string(tb))
	if len(expected) < 16 || !auth.EqualToken(expected, strings.TrimSpace(req.SetupToken)) {
		writeErr(w, 403, "invalid_setup_token", "invalid setup token")
		return
	}
	if !s.takePasswordSlot(w) {
		return
	}
	hash, err := auth.HashPassword(req.Password)
	<-s.passwordSlots
	if err != nil {
		writeErr(w, 400, "weak_password", err.Error())
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var orgID, userID string
	err = tx.QueryRow(r.Context(), `WITH existing AS (SELECT 1 FROM installation FOR UPDATE)
  INSERT INTO organizations(name) SELECT 'Default' WHERE NOT EXISTS (SELECT 1 FROM existing) RETURNING id`).Scan(&orgID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, 409, "already_initialized", "already initialized")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO installation(singleton,organization_id) VALUES (true,$1)`, orgID); err != nil {
		if isConflict(err) {
			writeErr(w, 409, "already_initialized", "already initialized")
			return
		}
		s.fail(w, err)
		return
	}
	if err = tx.QueryRow(r.Context(), `INSERT INTO users(email,password_hash) VALUES ($1,$2) RETURNING id`, req.Email, hash).Scan(&userID); err != nil {
		s.fail(w, err)
		return
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO organization_members(organization_id,user_id,role) VALUES ($1,$2,'owner')`, orgID, userID); err != nil {
		s.fail(w, err)
		return
	}
	if err = store.Audit(r.Context(), tx, orgID, &userID, "system.setup", &orgID); err != nil {
		s.fail(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	key := sha256.Sum256([]byte(email))
	if s.blocked(key) {
		writeErr(w, 429, "rate_limited", "too many failed attempts")
		return
	}
	var userID, hash, role, orgID string
	var disabled *time.Time
	err := s.db.QueryRow(r.Context(), `SELECT u.id, u.password_hash, u.disabled_at, m.role, m.organization_id
  FROM users u JOIN organization_members m ON m.user_id=u.id
  JOIN installation i ON i.organization_id=m.organization_id
  WHERE u.email=$1`, email).Scan(&userID, &hash, &disabled, &role, &orgID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		s.fail(w, err)
		return
	}
	if hash == "" {
		// Same Argon2id cost for an unknown account; the dummy hash never authenticates.
		hash = "argon2id-v1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	}
	if !s.takePasswordSlot(w) {
		return
	}
	verified := auth.VerifyPassword(req.Password, hash)
	<-s.passwordSlots
	if err != nil || disabled != nil || !verified {
		s.recordFail(key)
		writeErr(w, 401, "invalid_credentials", "invalid email or password")
		return
	}
	s.clearFail(key)
	tok, err := auth.Token()
	if err != nil {
		s.fail(w, err)
		return
	}
	exp := time.Now().UTC().Add(s.cfg.SessionTTL)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `INSERT INTO user_sessions(token_hash,organization_id,user_id,expires_at) VALUES ($1,$2,$3,$4)`,
		auth.TokenHash(tok), orgID, userID, exp); err != nil {
		s.fail(w, err)
		return
	}
	if err = store.Audit(r.Context(), tx, orgID, &userID, "auth.login", &userID); err != nil {
		s.fail(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: tok, Path: "/", HttpOnly: true, Secure: true,
		SameSite: http.SameSiteLaxMode, Expires: exp,
	})
	w.WriteHeader(204)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	c, _ := r.Cookie(sessionCookie) // requireSession already verified the cookie.
	p := r.Context().Value(principalKey).(principal)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `DELETE FROM user_sessions WHERE token_hash=$1`, auth.TokenHash(c.Value)); err != nil {
		s.fail(w, err)
		return
	}
	if err = store.Audit(r.Context(), tx, p.OrgID, &p.UserID, "auth.logout", &p.UserID); err != nil {
		s.fail(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	w.WriteHeader(204)
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, r.Context().Value(principalKey).(principal))
}

func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			writeErr(w, 401, "unauthorized", "authentication required")
			return
		}
		var p principal
		var disabled *time.Time
		err = s.db.QueryRow(r.Context(), `SELECT u.id, u.email, m.role, m.organization_id, u.disabled_at
   FROM user_sessions s
   JOIN users u ON u.id=s.user_id
   JOIN organization_members m ON m.organization_id=s.organization_id AND m.user_id=s.user_id
   WHERE s.token_hash=$1 AND s.expires_at>now()`, auth.TokenHash(c.Value)).Scan(&p.UserID, &p.Email, &p.Role, &p.OrgID, &disabled)
		if err != nil || disabled != nil {
			writeErr(w, 401, "unauthorized", "authentication required")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	})
}

func (s *Server) requirePerm(perm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := r.Context().Value(principalKey).(principal)
			if !auth.Allowed(p.Role, perm) {
				writeErr(w, 403, "forbidden", "insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) createEnrollmentToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 80 {
		writeErr(w, 400, "invalid_name", "node name required")
		return
	}
	p := r.Context().Value(principalKey).(principal)
	tok, err := auth.Token()
	if err != nil {
		s.fail(w, err)
		return
	}
	exp := time.Now().UTC().Add(s.cfg.EnrollTokenTTL)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	if _, err = tx.Exec(r.Context(), `INSERT INTO agent_enrollment_tokens(token_hash,organization_id,name,expires_at) VALUES ($1,$2,$3,$4)`,
		auth.TokenHash(tok), p.OrgID, req.Name, exp); err != nil {
		s.fail(w, err)
		return
	}
	if err = store.Audit(r.Context(), tx, p.OrgID, &p.UserID, "agent.enrollment_token.create", nil); err != nil {
		s.fail(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{"token": tok, "expires_at": exp.Format(time.RFC3339)})
}

func (s *Server) enrollAgent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token  string `json:"token"`
		CSRPEM string `json:"csr_pem"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Token = strings.TrimSpace(req.Token)
	if req.Token == "" || len(req.Token) > 256 || req.CSRPEM == "" || len(req.CSRPEM) > 8<<10 {
		writeErr(w, 400, "invalid_request", "token and csr_pem required")
		return
	}
	csrBlock, rest := pem.Decode([]byte(req.CSRPEM))
	if csrBlock == nil || csrBlock.Type != "CERTIFICATE REQUEST" || len(bytes.TrimSpace(rest)) != 0 {
		writeErr(w, 400, "invalid_csr", "invalid CSR")
		return
	}
	csr, err := x509.ParseCertificateRequest(csrBlock.Bytes)
	if err != nil || csr.CheckSignature() != nil {
		writeErr(w, 400, "invalid_csr", "invalid CSR signature")
		return
	}
	if pub, ok := csr.PublicKey.(*ecdsa.PublicKey); !ok || pub.Curve != elliptic.P256() {
		writeErr(w, 400, "invalid_csr", "CSR must contain an ECDSA P-256 key")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	var orgID, name string
	err = tx.QueryRow(r.Context(), `DELETE FROM agent_enrollment_tokens WHERE token_hash=$1 AND expires_at>now() RETURNING organization_id, name`,
		auth.TokenHash(req.Token)).Scan(&orgID, &name)
	if errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, 401, "invalid_token", "invalid or expired token")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	var nodeID, agentID string
	if err = tx.QueryRow(r.Context(), `INSERT INTO nodes(organization_id,name) VALUES ($1,$2) RETURNING id,gen_random_uuid()`, orgID, name).Scan(&nodeID, &agentID); err != nil {
		s.fail(w, err)
		return
	}
	certPEM, fp, exp, err := s.ca.SignAgent([]byte(req.CSRPEM), agentID, s.cfg.AgentCertTTL)
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO agents(id,organization_id,node_id) VALUES ($1,$2,$3)`, agentID, orgID, nodeID); err != nil {
		s.fail(w, err)
		return
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO agent_certificates(fingerprint,agent_id,expires_at) VALUES ($1,$2,$3)`, fp, agentID, exp); err != nil {
		s.fail(w, err)
		return
	}
	if err = store.Audit(r.Context(), tx, orgID, nil, "agent.enroll", &nodeID); err != nil {
		s.fail(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{
		"agent_id": agentID, "certificate_pem": string(certPEM), "ca_pem": string(s.ca.PEM),
	})
}

func (s *Server) revokeAgent(w http.ResponseWriter, r *http.Request) {
	p := r.Context().Value(principalKey).(principal)
	id := chi.URLParam(r, "id")
	if !validUUID(id) {
		writeErr(w, 404, "not_found", "active agent not found")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	tag, err := tx.Exec(r.Context(), `UPDATE agents SET revoked_at=now() WHERE organization_id=$1 AND (node_id=$2 OR id=$2) AND revoked_at IS NULL`, p.OrgID, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeErr(w, 404, "not_found", "active agent not found")
		return
	}
	if err = store.Audit(r.Context(), tx, p.OrgID, &p.UserID, "agent.revoke", &id); err != nil {
		s.fail(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(204)
}

type nodeItem struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Hostname     string     `json:"hostname"`
	OS           string     `json:"os"`
	Arch         string     `json:"arch"`
	LastSeenAt   *string    `json:"last_seen_at"`
	Online       bool       `json:"online"`
	Capabilities []string   `json:"capabilities"`
	Agent        *agentInfo `json:"agent"`
}

// agentInfo is null when a node has no agent identity.
type agentInfo struct {
	Revoked bool `json:"revoked"`
	// CertificateExpiresAt is the latest active certificate's expiry, or null
	// when no certificate is active (revoked or expired: re-enroll).
	CertificateExpiresAt *string `json:"certificate_expires_at"`
}

const nodeSelect = `SELECT n.id, n.name, n.hostname, n.os, n.arch, n.last_seen_at,
  a.id IS NOT NULL, a.revoked_at IS NOT NULL, c.expires_at
 FROM nodes n
 LEFT JOIN agents a ON a.organization_id = n.organization_id AND a.node_id = n.id
 LEFT JOIN LATERAL (
   SELECT max(expires_at) AS expires_at FROM agent_certificates
   WHERE agent_id = a.id AND a.revoked_at IS NULL AND superseded_at IS NULL AND expires_at > now()
 ) c ON true
 WHERE n.organization_id = $1`

func (s *Server) scanNode(row pgx.Row) (nodeItem, error) {
	var it nodeItem
	var seen, certExp *time.Time
	var hasAgent, revoked bool
	if err := row.Scan(&it.ID, &it.Name, &it.Hostname, &it.OS, &it.Arch, &seen, &hasAgent, &revoked, &certExp); err != nil {
		return it, err
	}
	it.LastSeenAt, it.Online = formatSeen(seen, s.cfg.OfflineAfter)
	it.Capabilities = []string{"metrics"}
	if hasAgent {
		it.Agent = &agentInfo{Revoked: revoked}
		if certExp != nil {
			v := certExp.UTC().Format(time.RFC3339)
			it.Agent.CertificateExpiresAt = &v
		}
	}
	return it, nil
}

func (s *Server) listNodes(w http.ResponseWriter, r *http.Request) {
	p := r.Context().Value(principalKey).(principal)
	limit := queryInt(r, "limit", 50, 200)
	cursor := strings.TrimSpace(r.URL.Query().Get("cursor"))
	var rows pgx.Rows
	var err error
	if cursor == "" {
		rows, err = s.db.Query(r.Context(), nodeSelect+` ORDER BY n.id LIMIT $2`, p.OrgID, limit+1)
	} else if validUUID(cursor) {
		rows, err = s.db.Query(r.Context(), nodeSelect+` AND n.id > $2 ORDER BY n.id LIMIT $3`, p.OrgID, cursor, limit+1)
	} else {
		writeErr(w, 400, "invalid_cursor", "invalid cursor")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	defer rows.Close()
	items := []nodeItem{}
	for rows.Next() {
		it, err := s.scanNode(rows)
		if err != nil {
			s.fail(w, err)
			return
		}
		items = append(items, it)
	}
	if err = rows.Err(); err != nil {
		s.fail(w, err)
		return
	}
	var next string
	if len(items) > limit {
		items = items[:limit]
		next = items[limit-1].ID
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_cursor": next})
}

func (s *Server) getNode(w http.ResponseWriter, r *http.Request) {
	p := r.Context().Value(principalKey).(principal)
	id := chi.URLParam(r, "id")
	if !validUUID(id) {
		writeErr(w, 404, "not_found", "node not found")
		return
	}
	it, err := s.scanNode(s.db.QueryRow(r.Context(), nodeSelect+` AND n.id = $2`, p.OrgID, id))
	if errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, 404, "not_found", "node not found")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, it)
}

func (s *Server) nodeMetrics(w http.ResponseWriter, r *http.Request) {
	p := r.Context().Value(principalKey).(principal)
	id := chi.URLParam(r, "id")
	var exists bool
	if validUUID(id) {
		if err := s.db.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM nodes WHERE organization_id=$1 AND id=$2)`, p.OrgID, id).Scan(&exists); err != nil {
			s.fail(w, err)
			return
		}
	}
	if !exists {
		writeErr(w, 404, "not_found", "node not found")
		return
	}
	minutes := queryInt(r, "minutes", 15, int(metrics.MaxWindow/time.Minute))
	series, err := metrics.Query(r.Context(), s.db, p.OrgID, id, time.Duration(minutes)*time.Minute)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, series)
}

func (s *Server) auditLogs(w http.ResponseWriter, r *http.Request) {
	p := r.Context().Value(principalKey).(principal)
	limit := queryInt(r, "limit", 50, 200)
	rows, err := s.db.Query(r.Context(), `SELECT id,actor_id,action,target_id,created_at FROM audit_logs WHERE organization_id=$1 ORDER BY created_at DESC LIMIT $2`, p.OrgID, limit)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer rows.Close()
	type entry struct {
		ID        string  `json:"id"`
		ActorID   *string `json:"actor_id"`
		Action    string  `json:"action"`
		TargetID  *string `json:"target_id"`
		CreatedAt string  `json:"created_at"`
	}
	items := []entry{}
	for rows.Next() {
		var e entry
		var at time.Time
		if err = rows.Scan(&e.ID, &e.ActorID, &e.Action, &e.TargetID, &at); err != nil {
			s.fail(w, err)
			return
		}
		e.CreatedAt = at.UTC().Format(time.RFC3339)
		items = append(items, e)
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func formatSeen(seen *time.Time, offlineAfter time.Duration) (*string, bool) {
	if seen == nil {
		return nil, false
	}
	s := seen.UTC().Format(time.RFC3339)
	return &s, time.Since(*seen) <= offlineAfter
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		writeErr(w, 400, "invalid_json", "invalid JSON request body")
		return false
	}
	if err := d.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeErr(w, 400, "invalid_json", "unexpected trailing data")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		s.log.Error("database operation failed", "sqlstate", pgErr.Code)
	} else {
		s.log.Error("request failed")
	}
	writeErr(w, 500, "internal_error", "internal server error")
}

func (s *Server) blocked(key [32]byte) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.fails[key]
	return st.count >= 5 && time.Now().Before(st.until)
}

func (s *Server) recordFail(key [32]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if len(s.fails) >= 4096 {
		for k, state := range s.fails {
			if !now.Before(state.until) {
				delete(s.fails, k)
			}
		}
	}
	st, exists := s.fails[key]
	if !exists && len(s.fails) >= 4096 {
		return
	}
	if !now.Before(st.until) {
		st = failState{until: now.Add(time.Minute)}
	}
	st.count++
	if st.count == 5 {
		st.until = now.Add(time.Minute)
	}
	s.fails[key] = st
}

func (s *Server) clearFail(key [32]byte) { s.mu.Lock(); delete(s.fails, key); s.mu.Unlock() }

func (s *Server) takePasswordSlot(w http.ResponseWriter) bool {
	select {
	case s.passwordSlots <- struct{}{}:
		return true
	default:
		rateLimited(w)
		return false
	}
}

func limited(limiter *rate.Limiter, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !limiter.Allow() {
			rateLimited(w)
			return
		}
		next(w, r)
	}
}

func rateLimited(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "1")
	writeErr(w, 429, "rate_limited", "too many requests")
}

func queryInt(r *http.Request, key string, def, max int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || v <= 0 {
		return def
	}
	if v > max {
		return max
	}
	return v
}

func validEmail(s string) bool {
	if len(s) > 254 {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && a.Name == ""
}

// validUUID accepts the canonical 8-4-4-4-12 hex form so malformed path or
// cursor values are rejected before they reach PostgreSQL.
func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
				return false
			}
		}
	}
	return true
}

func isConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
