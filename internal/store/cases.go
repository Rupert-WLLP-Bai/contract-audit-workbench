// File metadata (manifest mirror):
// Purpose: AuthenticateSession resolves identity and audience from one authoritative PostgreSQL read. A caller must start a new read for each HTTP request. Related `store` operations include Login, EstablishSession, AuthenticateSession, SessionAudience.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-10-25
// Updated: 2026-11-30
// Revision: r7
// Copyright: See LICENSE
// End file metadata.

package store

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"contractaudit/internal/accounts"
	"contractaudit/internal/fault"
)

func (s *Store) Login(username, password string) (string, accounts.User, error) {
	user, ok := accounts.Authenticate(strings.TrimSpace(username), password)
	if !ok {
		return "", accounts.User{}, fault.Unauthenticated("账号或密码不正确")
	}
	token, err := s.EstablishSession(user, "client")
	return token, user, err
}

func (s *Store) EstablishSession(user accounts.User, audience string) (string, error) {
	current, err := trustedUser(user)
	if err != nil {
		return "", err
	}
	if err := validateAudienceUser(current, audience); err != nil {
		return "", err
	}
	token, err := newSessionToken()
	if err != nil {
		return "", err
	}
	item := session{
		Token: accounts.SessionTokenDigest(token), ActorID: current.ID, Issuer: current.Issuer, Subject: current.Subject,
		TenantID: current.TenantID, OrgID: current.OrgID, Audience: audience,
		ExpiresAt: time.Now().UTC().Add(7 * 24 * time.Hour).Format(timeLayout),
	}
	// Sessions are read straight from PostgreSQL and revoked by deleting the row,
	// so establishing one is a narrow single-row write: the token digest is the
	// transaction key, the tenant/actor authority comes from the trusted
	// identity, and no other entity is touched. The in-memory projection contains
	// the digest only; general persistence does not write sessions.
	ctx := commandContext(context.Background(), user)
	tx, err := s.beginContextTx(ctx, pgx.TxOptions{})
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err := setLocalScope(ctx, tx, dbScope{ActorID: current.ID, TenantID: current.TenantID, OrgID: current.OrgID, Role: "api"}); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sessions (token, actor_id, expires_at, issuer, subject, tenant_id, org_id, audience)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		item.Token, item.ActorID, item.ExpiresAt, item.Issuer, item.Subject, item.TenantID, item.OrgID, item.Audience); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	s.patchSessionProjection(item, false)
	return token, nil
}

// AuthenticateSession resolves identity and audience from one authoritative
// PostgreSQL read. A caller must start a new read for each HTTP request.
func (s *Store) AuthenticateSession(ctx context.Context, token string) (accounts.User, string, error) {
	current, user, err := s.sessionFromDB(ctx, token)
	if err != nil {
		return accounts.User{}, "", err
	}
	return user, current.Audience, nil
}

func (s *Store) SessionAudience(token string) (string, error) {
	_, audience, err := s.AuthenticateSession(context.Background(), token)
	return audience, err
}

// Logout revokes exactly the presented session token. The deletion is scoped to
// its digest (row level security only exposes token = app.session_token), so one
// session can never revoke another, and the revocation is durable immediately
// for every reader because sessions are read from PostgreSQL. Revoking an
// unknown or already revoked token is a no-op, which keeps logout idempotent.
func (s *Store) Logout(token string) error {
	if token == "" {
		return nil
	}
	user, _, err := s.AuthenticateSession(context.Background(), token)
	if err != nil {
		return nil
	}
	return s.LogoutContext(commandContext(context.Background(), user), token)
}
func (s *Store) LogoutContext(ctx context.Context, token string) error {
	proof, ok := contextProof(ctx)
	if !ok || proof.digest != accounts.SessionTokenDigest(token) {
		return fault.New(401, "session_invalid", "会话上下文不可用")
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	version, _ := strconv.ParseInt(proof.version, 10, 64)
	if _, err = tx.Exec(ctx, `SELECT tenant_context_fence($1,$2,$3,NULL,NULL)`, proof.digest, version, proof.revision); err != nil {
		return contextError(err)
	}
	if _, err = tx.Exec(ctx, `DELETE FROM sessions WHERE token=$1`, proof.digest); err != nil {
		return contextError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return contextError(err)
	}
	s.patchSessionProjection(session{Token: proof.digest}, true)
	return nil
}

// patchSessionProjection keeps the read-only in-memory session list in step
// with the narrow session writes. It mutates only that slice under the state
// lock: the projection is never a write source, so there is no reason to clone
// or serialize the whole contract store for a login or logout.
func (s *Store) patchSessionProjection(item session, remove bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if remove {
		for i := range s.st.Sessions {
			if s.st.Sessions[i].Token == item.Token {
				s.st.Sessions = append(s.st.Sessions[:i], s.st.Sessions[i+1:]...)
				return
			}
		}
		return
	}
	for i := range s.st.Sessions {
		if s.st.Sessions[i].Token == item.Token {
			s.st.Sessions[i] = item
			return
		}
	}
	s.st.Sessions = append(s.st.Sessions, item)
}
