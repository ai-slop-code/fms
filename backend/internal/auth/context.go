package auth

import (
	"context"

	"github.com/lubosbabjak/fms/backend/internal/control"
	"github.com/lubosbabjak/fms/backend/internal/tenant"
)

type ctxKey int

const sessionKey ctxKey = iota

// WithSession returns a copy of ctx carrying the authenticated session.
func WithSession(ctx context.Context, sc *SessionContext) context.Context {
	return context.WithValue(ctx, sessionKey, sc)
}

// FromContext returns the SessionContext attached by WithSession, if any.
func FromContext(ctx context.Context) (*SessionContext, bool) {
	sc, ok := ctx.Value(sessionKey).(*SessionContext)
	return sc, ok
}

// UserID returns the authenticated user id, or 0 when unauthenticated. The
// tenant scope key is always taken from the session, never the request.
func UserID(ctx context.Context) int64 {
	if sc, ok := FromContext(ctx); ok {
		return sc.User.ID
	}
	return 0
}

// Tenant returns the open tenant handle for the request, or nil.
func Tenant(ctx context.Context) *tenant.Handle {
	if sc, ok := FromContext(ctx); ok {
		return sc.Tenant
	}
	return nil
}

// CurrentUser returns the authenticated user and whether one is present.
func CurrentUser(ctx context.Context) (control.User, bool) {
	if sc, ok := FromContext(ctx); ok {
		return sc.User, true
	}
	return control.User{}, false
}
