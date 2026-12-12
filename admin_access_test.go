package aula

import (
	"context"
	"testing"

	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/core"
)

func TestAdminAllowedChecksBothGrants(t *testing.T) {
	app := New()
	kit := app.Kit()
	const edit = "sample.edit"
	const create = "sample.create"
	if err := Handle(kit, ReportAdminIdentity, func(_ context.Context, id uint64) (*ReportAdministrator, error) {
		return &ReportAdministrator{ID: id, Permissions: []string{edit}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := app.Freeze(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Runa().Shutdown(context.Background()) })
	ctx := auth.WithInfo(t.Context(), &auth.Info{Data: core.Map{"id": uint64(42), "permissions": []string{edit}}})
	admin := Caller{Kind: CallerAdmin, UID: "42", Permissions: []string{edit}}
	for _, tc := range []struct {
		name       string
		ctx        context.Context
		permission string
		want       bool
	}{
		{"authenticated administrator", ctx, edit, true},
		{"missing administrator", t.Context(), edit, false},
		{"empty action needs identity", t.Context(), "", false},
		{"tool lookup", WithCaller(t.Context(), admin), edit, true},
		{"maximum caller id", WithCaller(t.Context(), Caller{Kind: CallerAdmin, UID: "18446744073709551615"}), edit, true},
		{"overflowing caller id", WithCaller(t.Context(), Caller{Kind: CallerAdmin, UID: "18446744073709551616"}), edit, false},
		{"invalid caller id", WithCaller(t.Context(), Caller{Kind: CallerAdmin, UID: "42a"}), edit, false},
		{"zero caller id", WithCaller(t.Context(), Caller{Kind: CallerAdmin, UID: "0"}), edit, false},
		{"matching delegation", WithCaller(ctx, admin), edit, true},
		{"delegation excludes action", WithCaller(ctx, Caller{Kind: CallerAdmin, UID: "42", Permissions: []string{create}}), edit, false},
		{"explicitly empty delegation", WithCaller(ctx, Caller{Kind: CallerAdmin, UID: "42", Permissions: []string{}}), edit, false},
		{"administrator lacks action", WithCaller(ctx, Caller{Kind: CallerAdmin, UID: "42", Permissions: []string{"*"}}), create, false},
		{"different actor", WithCaller(ctx, Caller{Kind: CallerAdmin, UID: "7"}), edit, false},
		{"end user", WithCaller(ctx, Caller{Kind: CallerUser, UID: "42"}), edit, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := kit.AdminAllowed(tc.ctx, tc.permission); got != tc.want {
				t.Fatalf("allowed=%v, expected %v", got, tc.want)
			}
			if got := kit.ReportAllowed(tc.ctx, tc.permission); got != tc.want {
				t.Fatal("report permission diverged from administrator policy")
			}
		})
	}
}
