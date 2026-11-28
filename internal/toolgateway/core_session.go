// File metadata (manifest mirror):
// Purpose: 实现 `SessionResolver`, `coreSessionResolver`, `coreSessionProjection`, `NewCoreSessionResolver` 等具体接口与边界逻辑，供 internal/toolgateway 的调用方使用。
// Author: Bai Junhao <baijunhao@cq.chinamobile.com>
// Contact: +86 13617696321
// Created: 2026-11-02
// Updated: 2026-11-28
// Revision: r2
// Copyright: See LICENSE
// End file metadata.

package toolgateway

import (
	"context"

	"contractaudit/internal/accounts"
)

type SessionResolver interface {
	AuthenticateSession(context.Context, string) (accounts.User, string, error)
}

type sessionResolverBackend struct {
	Backend
	resolver SessionResolver
}

func WithCoreSessionResolver(backend Backend, resolver SessionResolver) Backend {
	if backend == nil || resolver == nil {
		return backend
	}
	return sessionResolverBackend{Backend: backend, resolver: resolver}
}

func (backend sessionResolverBackend) AuthenticateSession(ctx context.Context, token string) (accounts.User, string, error) {
	return backend.resolver.AuthenticateSession(ctx, token)
}
