package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"infra.local/infravey/core/internal/auth"
	"infra.local/infravey/core/internal/store"
)

// Member management follows one rule (auth.CanAssign/CanManage): an actor can
// only grant, change, disable or revoke roles strictly below their own. Every
// check is repeated inside the transaction against locked rows, so a
// concurrent demotion or disable of the actor cannot be raced.

const maxMembers = 500

type memberItem struct {
	ID         string `json:"id"`
	Email      string `json:"email"`
	Role       string `json:"role"`
	Disabled   bool   `json:"disabled"`
	Self       bool   `json:"self"`
	Manageable bool   `json:"manageable"`
}

func assignableRoles(actor string) []string {
	roles := []string{}
	for _, r := range []string{"administrator", "operator", "viewer"} {
		if auth.CanAssign(actor, r) {
			roles = append(roles, r)
		}
	}
	return roles
}

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) {
	p := r.Context().Value(principalKey).(principal)
	rows, err := s.db.Query(r.Context(), `SELECT u.id, u.email, m.role, u.disabled_at IS NOT NULL
  FROM organization_members m JOIN users u ON u.id = m.user_id
  WHERE m.organization_id = $1 ORDER BY u.email LIMIT $2`, p.OrgID, maxMembers)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer rows.Close()
	items := []memberItem{}
	for rows.Next() {
		var it memberItem
		if err = rows.Scan(&it.ID, &it.Email, &it.Role, &it.Disabled); err != nil {
			s.fail(w, err)
			return
		}
		it.Self = it.ID == p.UserID
		it.Manageable = !it.Self && auth.CanManage(p.Role, it.Role)
		items = append(items, it)
	}
	if err = rows.Err(); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "assignable_roles": assignableRoles(p.Role)})
}

type lockedMember struct {
	role     string
	disabled bool
}

var (
	errActorGone  = errors.New("actor is no longer an active member")
	errNoSuchUser = errors.New("member not found")
)

// lockMembers locks the actor's and the target's rows (in id order, so two
// concurrent changes cannot deadlock) and returns their current state.
func lockMembers(ctx context.Context, tx pgx.Tx, org, actorID, targetID string) (actor, target lockedMember, err error) {
	rows, err := tx.Query(ctx, `SELECT m.user_id, m.role, u.disabled_at IS NOT NULL
  FROM organization_members m JOIN users u ON u.id = m.user_id
  WHERE m.organization_id = $1 AND m.user_id IN ($2, $3)
  ORDER BY m.user_id FOR UPDATE`, org, actorID, targetID)
	if err != nil {
		return actor, target, err
	}
	defer rows.Close()
	var foundActor, foundTarget bool
	for rows.Next() {
		var id string
		var m lockedMember
		if err = rows.Scan(&id, &m.role, &m.disabled); err != nil {
			return actor, target, err
		}
		if id == actorID {
			actor, foundActor = m, true
		}
		if id == targetID {
			target, foundTarget = m, true
		}
	}
	if err = rows.Err(); err != nil {
		return actor, target, err
	}
	if !foundActor || actor.disabled {
		return actor, target, errActorGone
	}
	if !foundTarget {
		return actor, target, errNoSuchUser
	}
	return actor, target, nil
}

// actorRole re-reads the actor's role under a share lock for operations that
// do not target another member row.
func actorRole(ctx context.Context, tx pgx.Tx, p principal) (string, error) {
	var role string
	err := tx.QueryRow(ctx, `SELECT m.role FROM organization_members m JOIN users u ON u.id = m.user_id
  WHERE m.organization_id = $1 AND m.user_id = $2 AND u.disabled_at IS NULL FOR SHARE`, p.OrgID, p.UserID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errActorGone
	}
	return role, err
}

var errRoleNotAssignable = errors.New("role not assignable")

// memberChange runs the shared checks of the role/disable/enable endpoints and
// calls apply with the locked rows. apply returns the audit action, or ""
// when nothing changed.
func (s *Server) memberChange(w http.ResponseWriter, r *http.Request, apply func(tx pgx.Tx, actor, target lockedMember, id string) (string, error)) {
	p := r.Context().Value(principalKey).(principal)
	id := chi.URLParam(r, "id")
	if !validUUID(id) {
		writeErr(w, 404, "not_found", "member not found")
		return
	}
	id = strings.ToLower(id)
	if id == p.UserID {
		writeErr(w, 403, "forbidden_target", "you cannot change your own membership")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	actor, target, err := lockMembers(r.Context(), tx, p.OrgID, p.UserID, id)
	switch {
	case errors.Is(err, errActorGone):
		writeErr(w, 403, "forbidden", "insufficient permissions")
		return
	case errors.Is(err, errNoSuchUser):
		writeErr(w, 404, "not_found", "member not found")
		return
	case err != nil:
		s.fail(w, err)
		return
	}
	if !auth.CanManage(actor.role, target.role) {
		writeErr(w, 403, "forbidden_target", "you can only manage members with a lower role")
		return
	}
	action, err := apply(tx, actor, target, id)
	if errors.Is(err, errRoleNotAssignable) {
		writeErr(w, 403, "role_not_assignable", "you can only assign roles lower than your own")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if action != "" {
		if err = store.Audit(r.Context(), tx, p.OrgID, &p.UserID, action, &id); err != nil {
			s.fail(w, err)
			return
		}
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(204)
}

func (s *Server) updateMemberRole(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role string `json:"role"`
	}
	if !decode(w, r, &req) {
		return
	}
	if auth.Rank(req.Role) == 0 {
		writeErr(w, 400, "invalid_role", "unknown role")
		return
	}
	s.memberChange(w, r, func(tx pgx.Tx, actor, target lockedMember, id string) (string, error) {
		if !auth.CanAssign(actor.role, req.Role) {
			return "", errRoleNotAssignable
		}
		if target.role == req.Role {
			return "", nil
		}
		p := r.Context().Value(principalKey).(principal)
		_, err := tx.Exec(r.Context(), `UPDATE organization_members SET role = $3 WHERE organization_id = $1 AND user_id = $2`, p.OrgID, id, req.Role)
		return "member.role.update", err
	})
}

func (s *Server) disableMember(w http.ResponseWriter, r *http.Request) {
	s.memberChange(w, r, func(tx pgx.Tx, _, target lockedMember, id string) (string, error) {
		if target.disabled {
			return "", nil
		}
		if _, err := tx.Exec(r.Context(), `UPDATE users SET disabled_at = now() WHERE id = $1`, id); err != nil {
			return "", err
		}
		// Signed-in browsers lose access on their next request.
		_, err := tx.Exec(r.Context(), `DELETE FROM user_sessions WHERE user_id = $1`, id)
		return "member.disable", err
	})
}

func (s *Server) enableMember(w http.ResponseWriter, r *http.Request) {
	s.memberChange(w, r, func(tx pgx.Tx, _, target lockedMember, id string) (string, error) {
		if !target.disabled {
			return "", nil
		}
		_, err := tx.Exec(r.Context(), `UPDATE users SET disabled_at = NULL WHERE id = $1`, id)
		return "member.enable", err
	})
}

type invitationItem struct {
	ID         string `json:"id"`
	Email      string `json:"email"`
	Role       string `json:"role"`
	CreatedAt  string `json:"created_at"`
	ExpiresAt  string `json:"expires_at"`
	Manageable bool   `json:"manageable"`
}

const pendingInvitation = `accepted_at IS NULL AND revoked_at IS NULL AND expires_at > now()`

func (s *Server) listInvitations(w http.ResponseWriter, r *http.Request) {
	p := r.Context().Value(principalKey).(principal)
	rows, err := s.db.Query(r.Context(), `SELECT id, email, role, created_at, expires_at FROM user_invitations
  WHERE organization_id = $1 AND `+pendingInvitation+` ORDER BY created_at DESC LIMIT $2`, p.OrgID, maxMembers)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer rows.Close()
	items := []invitationItem{}
	for rows.Next() {
		var it invitationItem
		var created, expires time.Time
		if err = rows.Scan(&it.ID, &it.Email, &it.Role, &created, &expires); err != nil {
			s.fail(w, err)
			return
		}
		it.CreatedAt, it.ExpiresAt = created.UTC().Format(time.RFC3339), expires.UTC().Format(time.RFC3339)
		it.Manageable = auth.CanManage(p.Role, it.Role)
		items = append(items, it)
	}
	if err = rows.Err(); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) createInvitation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if !validEmail(req.Email) {
		writeErr(w, 400, "invalid_email", "valid email required")
		return
	}
	if auth.Rank(req.Role) == 0 {
		writeErr(w, 400, "invalid_role", "unknown role")
		return
	}
	p := r.Context().Value(principalKey).(principal)
	tok, err := auth.Token()
	if err != nil {
		s.fail(w, err)
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	role, err := actorRole(r.Context(), tx, p)
	if errors.Is(err, errActorGone) {
		writeErr(w, 403, "forbidden", "insufficient permissions")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if !auth.CanAssign(role, req.Role) {
		writeErr(w, 403, "role_not_assignable", "you can only assign roles lower than your own")
		return
	}
	// FOR UPDATE below locks only rows that already exist, so two requests
	// for an email with no pending invitation would both insert one. A
	// transaction-scoped advisory lock on (organization, email) serializes them.
	if _, err = tx.Exec(r.Context(), `SELECT pg_advisory_xact_lock(hashtextextended('user_invitations:' || $1::text || ':' || $2::text, 0))`, p.OrgID, req.Email); err != nil {
		s.fail(w, err)
		return
	}
	var exists bool
	if err = tx.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE email = $1)`, req.Email).Scan(&exists); err != nil {
		s.fail(w, err)
		return
	}
	if exists {
		writeErr(w, 409, "member_exists", "an account with this email already exists")
		return
	}
	// A new invitation replaces the email's pending one, which the actor must
	// be allowed to revoke.
	rows, err := tx.Query(r.Context(), `SELECT id, role FROM user_invitations
  WHERE organization_id = $1 AND email = $2 AND `+pendingInvitation+` FOR UPDATE`, p.OrgID, req.Email)
	if err != nil {
		s.fail(w, err)
		return
	}
	var replaced []string
	for rows.Next() {
		var id, prevRole string
		if err = rows.Scan(&id, &prevRole); err != nil {
			rows.Close()
			s.fail(w, err)
			return
		}
		if !auth.CanManage(role, prevRole) {
			rows.Close()
			writeErr(w, 403, "forbidden_target", "a pending invitation with a higher role exists for this email")
			return
		}
		replaced = append(replaced, id)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		s.fail(w, err)
		return
	}
	for _, id := range replaced {
		if _, err = tx.Exec(r.Context(), `UPDATE user_invitations SET revoked_at = now() WHERE id = $1`, id); err != nil {
			s.fail(w, err)
			return
		}
		if err = store.Audit(r.Context(), tx, p.OrgID, &p.UserID, "member.invitation.revoke", &id); err != nil {
			s.fail(w, err)
			return
		}
	}
	var id string
	expires := time.Now().UTC().Add(s.cfg.InviteTTL)
	if err = tx.QueryRow(r.Context(), `INSERT INTO user_invitations(token_hash, organization_id, email, role, invited_by, expires_at)
  VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		auth.TokenHash(tok), p.OrgID, req.Email, req.Role, p.UserID, expires).Scan(&id); err != nil {
		s.fail(w, err)
		return
	}
	if err = store.Audit(r.Context(), tx, p.OrgID, &p.UserID, "member.invitation.create", &id); err != nil {
		s.fail(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]any{
		"id": id, "email": req.Email, "role": req.Role, "token": tok, "expires_at": expires.Format(time.RFC3339),
	})
}

func (s *Server) revokeInvitation(w http.ResponseWriter, r *http.Request) {
	p := r.Context().Value(principalKey).(principal)
	id := chi.URLParam(r, "id")
	if !validUUID(id) {
		writeErr(w, 404, "not_found", "pending invitation not found")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	actor, err := actorRole(r.Context(), tx, p)
	if errors.Is(err, errActorGone) {
		writeErr(w, 403, "forbidden", "insufficient permissions")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	var role string
	err = tx.QueryRow(r.Context(), `SELECT role FROM user_invitations WHERE organization_id = $1 AND id = $2 AND `+pendingInvitation+` FOR UPDATE`, p.OrgID, id).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, 404, "not_found", "pending invitation not found")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if !auth.CanManage(actor, role) {
		writeErr(w, 403, "forbidden_target", "you can only revoke invitations for roles lower than your own")
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE user_invitations SET revoked_at = now() WHERE id = $1`, id); err != nil {
		s.fail(w, err)
		return
	}
	if err = store.Audit(r.Context(), tx, p.OrgID, &p.UserID, "member.invitation.revoke", &id); err != nil {
		s.fail(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(204)
}

type invitation struct {
	id, org, email, role string
	expires              time.Time
}

var errInvalidInvitation = errors.New("invalid invitation")

// lookupInvitation returns the pending invitation for token, locking it. An
// invitation stays valid only while its inviter is still an active member
// allowed to grant its role, so disabling or demoting an administrator also
// voids the links they handed out.
func lookupInvitation(ctx context.Context, tx pgx.Tx, token string) (invitation, error) {
	var inv invitation
	var inviter *string
	err := tx.QueryRow(ctx, `SELECT i.id, i.organization_id, i.email, i.role, i.expires_at, i.invited_by
  FROM user_invitations i JOIN installation ins ON ins.organization_id = i.organization_id
  WHERE i.token_hash = $1 AND `+pendingInvitation+` FOR UPDATE OF i`,
		auth.TokenHash(token)).Scan(&inv.id, &inv.org, &inv.email, &inv.role, &inv.expires, &inviter)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && inviter == nil {
		return inv, errInvalidInvitation
	}
	if err != nil {
		return inv, err
	}
	role, err := actorRole(ctx, tx, principal{UserID: *inviter, OrgID: inv.org})
	if errors.Is(err, errActorGone) || err == nil && !auth.CanAssign(role, inv.role) {
		return inv, errInvalidInvitation
	}
	return inv, err
}

func validInviteToken(t string) bool { return t != "" && len(t) <= 256 }

func (s *Server) inspectInvitation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Token = strings.TrimSpace(req.Token)
	if !validInviteToken(req.Token) {
		writeErr(w, 404, "invalid_invitation", "invitation is invalid, used, revoked or expired")
		return
	}
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	inv, err := lookupInvitation(r.Context(), tx, req.Token)
	if errors.Is(err, errInvalidInvitation) {
		writeErr(w, 404, "invalid_invitation", "invitation is invalid, used, revoked or expired")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"email": inv.email, "role": inv.role, "expires_at": inv.expires.UTC().Format(time.RFC3339)})
}

func (s *Server) acceptInvitation(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	req.Token = strings.TrimSpace(req.Token)
	if !validInviteToken(req.Token) {
		writeErr(w, 404, "invalid_invitation", "invitation is invalid, used, revoked or expired")
		return
	}
	// Hash first: a weak password must not consume the invitation.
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
	inv, err := lookupInvitation(r.Context(), tx, req.Token)
	if errors.Is(err, errInvalidInvitation) {
		writeErr(w, 404, "invalid_invitation", "invitation is invalid, used, revoked or expired")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	var userID string
	err = tx.QueryRow(r.Context(), `INSERT INTO users(email, password_hash) VALUES ($1, $2) ON CONFLICT (email) DO NOTHING RETURNING id`, inv.email, hash).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, 409, "member_exists", "an account with this email already exists")
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err = tx.Exec(r.Context(), `INSERT INTO organization_members(organization_id, user_id, role) VALUES ($1, $2, $3)`, inv.org, userID, inv.role); err != nil {
		s.fail(w, err)
		return
	}
	if _, err = tx.Exec(r.Context(), `UPDATE user_invitations SET accepted_at = now() WHERE id = $1`, inv.id); err != nil {
		s.fail(w, err)
		return
	}
	if err = store.Audit(r.Context(), tx, inv.org, &userID, "member.invitation.accept", &inv.id); err != nil {
		s.fail(w, err)
		return
	}
	if err = tx.Commit(r.Context()); err != nil {
		s.fail(w, err)
		return
	}
	w.WriteHeader(204)
}
