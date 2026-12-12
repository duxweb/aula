package aula

import (
	"context"
	"strconv"

	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

// AdminAllowed checks an action in an authenticated administrator context.
// A delegated tool must have both the caller grant and the administrator's
// permission. An empty permission only checks the actor's identity.
func (kit *Kit) AdminAllowed(ctx context.Context, permission string) bool {
	if kit == nil || ctx == nil {
		return false
	}
	info, err := kit.adminIdentity(ctx)
	if err != nil {
		return false
	}
	return permission == "" || kit.checkScopedPermission(ctx, info, permission) == nil
}

func (kit *Kit) checkScopedPermission(ctx context.Context, info *auth.Info, permission string) error {
	if caller, ok := CallerFrom(ctx); ok && caller.Permissions != nil {
		limited := &auth.Info{Data: core.Map{"permissions": caller.Permissions}}
		if err := auth.DefaultPermissionChecker().Check(ctx, limited, permission); err != nil {
			return err
		}
	}
	return kit.Auth().Checker().Check(ctx, info, permission)
}

func (kit *Kit) adminIdentity(ctx context.Context) (*auth.Info, error) {
	info := auth.InfoFromContext(ctx)
	if caller, ok := CallerFrom(ctx); ok {
		id, err := strconv.ParseUint(caller.UID, 10, 64)
		if caller.Kind != CallerAdmin || err != nil || id == 0 {
			return nil, reportAuthenticationRequired()
		}
		if info == nil {
			// Reuse the registered administrator lookup for tools without an HTTP identity.
			authorized, err := kit.WithReportActor(ctx, id)
			if err != nil {
				return nil, err
			}
			info = auth.InfoFromContext(authorized)
		}
		if core.Cast[uint64](info.Data["id"]) != id {
			return nil, reportAuthenticationRequired()
		}
	}
	if info == nil || core.Cast[uint64](info.Data["id"]) == 0 {
		return nil, reportAuthenticationRequired()
	}
	return info, nil
}
