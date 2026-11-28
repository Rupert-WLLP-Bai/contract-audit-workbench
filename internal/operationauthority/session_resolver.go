// File metadata (manifest mirror):
// Purpose: Authenticates Core session projections and restores the command proof for client and admin service callers.
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-02
// Updated: 2026-11-28
// Revision: r3
// Copyright: See LICENSE
// End file metadata.

package operationauthority

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"

	"contractaudit/internal/accounts"
	"contractaudit/internal/coreauthority"
	"contractaudit/internal/fault"
)

const SessionAuthorityPath = "/internal/v1/session-authority"

// SessionResolver authenticates opaque browser sessions through the Core authority.
type SessionResolver struct {
	endpoint   string
	client     *http.Client
	clientOnly bool
}

// NewSessionResolver accepts the Core client and admin audiences.
func NewSessionResolver(origin, caFile, appEnv string, allowInsecureDev bool, timeout time.Duration) (*SessionResolver, error) {
	return newSessionResolver(origin, caFile, appEnv, allowInsecureDev, timeout, false)
}

// NewClientSessionResolver accepts only the client audience for the read-only tool service.
func NewClientSessionResolver(origin, caFile, appEnv string, allowInsecureDev bool, timeout time.Duration) (*SessionResolver, error) {
	return newSessionResolver(origin, caFile, appEnv, allowInsecureDev, timeout, true)
}

func newSessionResolver(origin, caFile, appEnv string, allowInsecureDev bool, timeout time.Duration, clientOnly bool) (*SessionResolver, error) {
	endpoint, client, err := coreauthority.NewTransport(origin, SessionAuthorityPath, caFile, appEnv, allowInsecureDev, timeout)
	if err != nil {
		return nil, err
	}
	return &SessionResolver{endpoint: endpoint, client: client, clientOnly: clientOnly}, nil
}

func (resolver *SessionResolver) AuthenticateSession(ctx context.Context, token string) (accounts.User, string, error) {
	if resolver == nil || ctx == nil {
		if resolver != nil && resolver.clientOnly {
			return accounts.User{}, "", errors.New("session token is unavailable")
		}
		return accounts.User{}, "", errors.New("Core session resolver or context is unavailable")
	}
	if resolver.clientOnly {
		if token == "" || len(token) > 4096 || strings.ContainsAny(token, " \t\r\n") {
			return accounts.User{}, "", errors.New("session token is unavailable")
		}
	} else if token == "" || len(token) > 4096 || strings.IndexFunc(token, unicode.IsSpace) >= 0 {
		return accounts.User{}, "", fault.New(http.StatusUnauthorized, "session_invalid", "会话已失效")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, resolver.endpoint, nil)
	if err != nil {
		return accounts.User{}, "", errors.New("Core session authority request is unavailable")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := resolver.client.Do(request)
	if err != nil {
		return accounts.User{}, "", fmt.Errorf("Core session authority request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == 401 {
			return accounts.User{}, "", fault.New(401, "session_invalid", "会话已失效")
		}
		return accounts.User{}, "", fmt.Errorf("Core session authority returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, (64<<10)+1))
	if err != nil || len(body) > 64<<10 {
		return accounts.User{}, "", errors.New("Core session authority response is unavailable")
	}
	var projection SessionProjection
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&projection); err != nil {
		return accounts.User{}, "", errors.New("Core session authority response is invalid")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return accounts.User{}, "", errors.New("Core session authority response contains trailing data")
	}
	audienceAllowed := projection.Audience == "client" || !resolver.clientOnly && projection.Audience == "admin"
	if !audienceAllowed || !projection.Enabled || projection.ActorID == "" || projection.TenantID == "" || projection.OrgID == "" || projection.Role == "" {
		if resolver.clientOnly {
			return accounts.User{}, "", errors.New("Core session authority response lacks a valid client membership")
		}
		return accounts.User{}, "", errors.New("Core session authority response lacks a valid membership")
	}
	var user accounts.User
	if projection.MembershipBound {
		if projection.Issuer == "" || projection.Subject == "" || projection.PrincipalID == "" || projection.MembershipID == "" {
			return accounts.User{}, "", errors.New("Core session authority response has an incomplete membership binding")
		}
		user = accounts.MembershipUser(projection.ActorID, projection.DisplayName, projection.Role, projection.TenantID, projection.OrgID, projection.Issuer, projection.Subject, projection.Grants)
		user.PrincipalID, user.MembershipID = projection.PrincipalID, projection.MembershipID
	} else {
		if projection.Issuer != "" || projection.Subject != "" || projection.PrincipalID != "" || projection.MembershipID != "" {
			return accounts.User{}, "", errors.New("unbound Core session projection contains enterprise identity fields")
		}
		user = accounts.User{ID: projection.ActorID, DisplayName: projection.DisplayName, Role: projection.Role, TenantID: projection.TenantID, OrgID: projection.OrgID, Enabled: true, Grants: projection.Grants}
	}
	if projection.ContextVersion != "" {
		if !accounts.ValidContextVersion(projection.ContextVersion) || projection.CSRFToken == "" || projection.AuthorityRevision == "" {
			return accounts.User{}, "", errors.New("Core session context metadata unavailable")
		}
		user = accounts.WithCommandAuthority(user, accounts.CommandAuthority{
			SessionDigest:  accounts.SessionTokenDigest(token),
			ContextVersion: projection.ContextVersion,
			Revision:       projection.AuthorityRevision,
			CSRFToken:      projection.CSRFToken,
			TenantName:     projection.TenantName,
			OrgName:        projection.OrgName,
		})
	}
	return user, projection.Audience, nil
}
