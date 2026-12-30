package aula_test

import (
	"context"
	"errors"
	"testing"

	"github.com/duxweb/aula"
)

func TestDashboardWidgetsCollectionPermissionsOrderingAndResilience(t *testing.T) {
	app := aula.New()
	var seenDays int
	calledDenied := false

	app.Module(&testModule{name: "alpha", register: func(_ context.Context, kit *aula.Kit) error {
		if err := kit.AddDashboardWidget("alpha.second", "alpha.view", func(_ context.Context, days int) (*aula.DashboardWidget, error) {
			seenDays = days
			return &aula.DashboardWidget{Title: "Second", Sort: 20}, nil
		}); err != nil {
			return err
		}
		if err := kit.AddDashboardWidget("alpha.secret", "alpha.secret", func(_ context.Context, _ int) (*aula.DashboardWidget, error) {
			calledDenied = true
			return &aula.DashboardWidget{Title: "Secret", Sort: 1}, nil
		}); err != nil {
			return err
		}
		return kit.AddDashboardWidget("alpha.broken", "", func(_ context.Context, _ int) (*aula.DashboardWidget, error) {
			return nil, errors.New("temporary failure")
		})
	}})

	app.Module(&testModule{name: "beta", register: func(_ context.Context, kit *aula.Kit) error {
		if err := kit.AddDashboardWidget("beta.first", "", func(_ context.Context, _ int) (*aula.DashboardWidget, error) {
			return &aula.DashboardWidget{Title: "First", Sort: 5}, nil
		}); err != nil {
			return err
		}
		// Override alpha.second by matching ID (last registration wins).
		return kit.AddDashboardWidget("alpha.second", "alpha.view", func(_ context.Context, _ int) (*aula.DashboardWidget, error) {
			return &aula.DashboardWidget{Title: "Second Override", Sort: 15}, nil
		})
	}})

	if err := app.Freeze(context.Background()); err != nil {
		t.Fatal(err)
	}
	cleanupTestApp(t, app)

	widgets, err := app.Kit().CollectDashboardWidgets(context.Background(), 30, func(perm string) bool {
		return perm == "alpha.view"
	})
	if err != nil {
		t.Fatal(err)
	}
	if seenDays != 30 {
		t.Fatalf("seenDays = %d, want 30", seenDays)
	}
	if calledDenied {
		t.Fatalf("expected unauthorized widget builder not to run")
	}
	if len(widgets) != 2 {
		t.Fatalf("widgets len = %d, want 2: %#v", len(widgets), widgets)
	}
	if widgets[0].ID != "beta.first" || widgets[0].Title != "First" {
		t.Fatalf("widgets[0] = %#v", widgets[0])
	}
	if widgets[1].ID != "alpha.second" || widgets[1].Title != "Second Override" {
		t.Fatalf("widgets[1] = %#v", widgets[1])
	}
}
