package aula

import (
	"fmt"
	"net/http"

	"github.com/duxweb/runa/auth"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/route"
)

// AuthInfo returns the authenticated identity stored on the request context.
func AuthInfo(ctx *route.Context) *auth.Info {
	return authmiddleware.Info(ctx)
}

// SetAuthInfo stores the authenticated identity on the request context.
func SetAuthInfo(ctx *route.Context, info *auth.Info) {
	authmiddleware.SetInfo(ctx, info)
}

// OwnerID returns the authenticated administrator ID or writes a 401 error.
func OwnerID(ctx *route.Context) (string, error) {
	info := AuthInfo(ctx)
	if info == nil || info.Data["id"] == nil {
		return "", ctx.Error(http.StatusUnauthorized, "Authentication is required")
	}
	return fmt.Sprint(info.Data["id"]), nil
}

// Allowed reports whether the requester holds any of the permissions.
func Allowed(kit *Kit, ctx *route.Context, permissions ...string) bool {
	if kit == nil || ctx == nil {
		return false
	}
	info := AuthInfo(ctx)
	checker := kit.Auth().Checker()
	for _, permission := range permissions {
		if checker.Check(ctx, info, permission) == nil {
			return true
		}
	}
	return false
}
