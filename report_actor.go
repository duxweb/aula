package aula

import (
	"context"
	"fmt"
	"net/http"

	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

// ReportActor is the administrator identity used to enforce report visibility.
type ReportActor struct {
	ID      uint64   `json:"id"`
	RoleIDs []uint64 `json:"role_ids"`
	Super   bool     `json:"super"`
}

// ReportAdminIdentity resolves a current administrator for a background job or AI tool.
// The system module answers it using its administrator and role records.
var ReportAdminIdentity = RequestOf[uint64, *ReportAdministrator]("aula.report.admin_identity")

// ReportAdministrator carries identity and permission data for a trusted admin lookup.
type ReportAdministrator struct {
	ID           uint64   `json:"id"`
	RoleID       uint64   `json:"role_id"`
	DepartmentID uint64   `json:"department_id,omitempty"`
	Super        bool     `json:"super"`
	Permissions  []string `json:"permissions"`
}

// WithReportActor re-authenticates a trusted administrator ID from durable job state.
func (kit *Kit) WithReportActor(ctx context.Context, id uint64) (context.Context, error) {
	if id == 0 {
		return nil, reportAuthenticationRequired()
	}
	admin, err := Request(ctx, kit, ReportAdminIdentity, id)
	if err != nil {
		return nil, err
	}
	if admin == nil || admin.ID != id {
		return nil, reportAuthenticationRequired()
	}
	return auth.WithInfo(ctx, &auth.Info{
		Name: "default",
		Data: core.Map{"id": admin.ID, "role_id": admin.RoleID, "department_id": admin.DepartmentID, "superuser": admin.Super, "permissions": admin.Permissions},
	}), nil
}

// ReportActor resolves the authenticated administrator in an HTTP or tool context.
func (kit *Kit) ReportActor(ctx context.Context) (ReportActor, error) {
	info, err := kit.adminIdentity(ctx)
	if err != nil {
		return ReportActor{}, err
	}
	actor := ReportActor{ID: core.Cast[uint64](info.Data["id"]), Super: core.Cast[bool](info.Data["superuser"])}
	if role := core.Cast[uint64](info.Data["role_id"]); role != 0 {
		actor.RoleIDs = []uint64{role}
	}
	return actor, nil
}

// ReportAllowed checks a dataset or report permission in the current administrator context.
func (kit *Kit) ReportAllowed(ctx context.Context, permission string) bool {
	return kit.AdminAllowed(ctx, permission)
}

// ReportContext supplies the real administrator identity to downstream DataScope and event handlers.
func (kit *Kit) ReportContext(ctx context.Context) (context.Context, error) {
	info, err := kit.adminIdentity(ctx)
	if err != nil {
		return nil, err
	}
	return auth.WithInfo(ctx, info), nil
}

func reportAuthenticationRequired() error {
	return &HTTPError{Status: http.StatusUnauthorized, Code: "report_authentication", Message: "Administrator authentication is required"}
}

// ReportPermissionDenied reports a denied report action without disclosing data.
func ReportPermissionDenied(permission string) error {
	return &HTTPError{Status: http.StatusForbidden, Code: "report_forbidden", Message: fmt.Sprintf("Permission %s is required", permission)}
}
