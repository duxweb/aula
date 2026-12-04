package aula

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/duxweb/oro"
	"github.com/duxweb/runa/crud"
)

type DataScope string

const (
	ScopeNone           DataScope = "none"
	ScopeSelf           DataScope = "self"
	ScopeDepartment     DataScope = "department"
	ScopeDepartmentTree DataScope = "department_tree"
	ScopeAll            DataScope = "all"
)

func (scope DataScope) Valid() bool {
	switch scope {
	case ScopeNone, ScopeSelf, ScopeDepartment, ScopeDepartmentTree, ScopeAll:
		return true
	default:
		return false
	}
}

// DataScopeFields names the Go model fields that carry record ownership.
type DataScopeFields struct {
	Owner      string
	Department string
}

type DataScopeGrant struct {
	ActorID       uint64
	DepartmentID  uint64
	DepartmentIDs []uint64
	Read          DataScope
	Write         DataScope
}

// Allows evaluates the same row scope as ScopedQuery for a record already loaded.
func (grant DataScopeGrant) Allows(owner, department uint64, write bool) bool {
	return grant.ActorID != 0 && grant.matches(grant.Read, owner, department) &&
		(!write || grant.matches(grant.Write, owner, department))
}

func (grant DataScopeGrant) matches(scope DataScope, owner, department uint64) bool {
	switch scope {
	case ScopeSelf:
		return owner == grant.ActorID
	case ScopeDepartment:
		return grant.DepartmentID != 0 && department == grant.DepartmentID
	case ScopeDepartmentTree:
		return grant.DepartmentID != 0 && department != 0 && (department == grant.DepartmentID || slices.Contains(grant.DepartmentIDs, department))
	case ScopeAll:
		return true
	default:
		return false
	}
}

type dataScopeResource struct {
	plugin *pluginProcess
	fields DataScopeFields
	record func(context.Context, uint64, bool) (bool, error)
}

type dataScopeRegistry struct {
	mu       sync.RWMutex
	items    map[string]dataScopeResource
	resolver func(context.Context, string) (DataScopeGrant, error)
}

var ErrDataScopeDenied = errors.New("record access is not granted")

const dataScopeGrantKey = "aula.data_scope_grant"

// CurrentDataScope returns the grant already resolved for a scoped CRUD action.
func CurrentDataScope[Model any](ctx *crud.Context[Model]) DataScopeGrant {
	return ctx.Get[DataScopeGrant](dataScopeGrantKey)
}

// SetDataScopeResolver installs the application's trusted role resolver.
func (kit *Kit) SetDataScopeResolver(fn func(context.Context, string) (DataScopeGrant, error)) error {
	registry := kit.dataScopes
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if fn == nil || registry.resolver != nil {
		return errors.New("aula: expected one data scope resolver")
	}
	registry.resolver = fn
	return nil
}

// DeclareDataScope declares a resource with manually enforced routes.
func (kit *Kit) DeclareDataScope(resource string, fields DataScopeFields) error {
	return kit.declareDataScope(resource, fields, nil)
}

func (kit *Kit) declareDataScope(resource string, fields DataScopeFields, record func(context.Context, uint64, bool) (bool, error)) error {
	return kit.registerDataScope(resource, dataScopeResource{fields: fields, record: record})
}

func (kit *Kit) registerDataScope(resource string, entry dataScopeResource) error {
	fields := entry.fields
	if resource == "" || strings.TrimSpace(resource) != resource || fields.Owner == "" || fields.Department == "" || fields.Owner == fields.Department {
		return fmt.Errorf("aula: invalid data scope fields for %q", resource)
	}
	if module := kit.ModuleName(); module != "" && !strings.HasPrefix(resource, module+".") {
		return fmt.Errorf("aula: scoped resource %q must belong to %q", resource, module)
	}
	registry := kit.dataScopes
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.items[resource]; exists {
		return fmt.Errorf("aula: data scope already declared for %q", resource)
	}
	registry.items[resource] = entry
	return nil
}

// DataScopeFields returns the ownership fields declared for a scoped resource.
func (kit *Kit) DataScopeFields(resource string) (DataScopeFields, bool) {
	kit.dataScopes.mu.RLock()
	defer kit.dataScopes.mu.RUnlock()
	entry, ok := kit.dataScopes.items[resource]
	return entry.fields, ok
}

func (kit *Kit) DataScopeResources() []string {
	registry := kit.dataScopes
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	names := make([]string, 0, len(registry.items))
	for name := range registry.items {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (kit *Kit) ResolveDataScope(ctx context.Context, resource string) (DataScopeGrant, error) {
	return kit.resolveDataScope(ctx, resource, nil)
}

func (kit *Kit) resolveDataScope(ctx context.Context, resource string, plugin *pluginProcess) (DataScopeGrant, error) {
	registry := kit.dataScopes
	registry.mu.RLock()
	entry, exists := registry.items[resource]
	resolve := registry.resolver
	registry.mu.RUnlock()
	if !exists || resolve == nil || (plugin != nil && entry.plugin != plugin) {
		return DataScopeGrant{}, ErrDataScopeDenied
	}
	grant, err := resolve(ctx, resource)
	if err != nil {
		return DataScopeGrant{}, err
	}
	if grant.ActorID == 0 || !grant.Read.Valid() || !grant.Write.Valid() {
		return DataScopeGrant{}, ErrDataScopeDenied
	}
	return grant, nil
}

// DataScopeRecord checks the record scope of an opted-in numeric-ID resource.
// The caller still needs to check its named action and any business rules.
func (kit *Kit) DataScopeRecord(ctx context.Context, resource string, id uint64, write bool) (bool, error) {
	kit.dataScopes.mu.RLock()
	entry := kit.dataScopes.items[resource]
	kit.dataScopes.mu.RUnlock()
	if entry.record == nil || id == 0 {
		return false, nil
	}
	return entry.record(ctx, id, write)
}

func scopedRecord[Model any](kit *Kit, resource string) func(context.Context, uint64, bool) (bool, error) {
	key, ok := reflect.TypeFor[Model]().FieldByName("ID")
	if !ok || key.Type.Kind() != reflect.Uint64 {
		return nil
	}
	return func(ctx context.Context, id uint64, write bool) (bool, error) {
		if kit.DB() == nil {
			return false, ErrDataScopeDenied
		}
		query, err := ScopedQuery(kit, ctx, resource, kit.DB().Use[Model]().Where("ID", id), write)
		if err != nil {
			return false, err
		}
		count, err := query.Count(ctx)
		return count != 0, err
	}
}

// ScopedQuery constrains a module-owned query; it does not grant an action.
func ScopedQuery[Model any](kit *Kit, ctx context.Context, resource string, query *oro.ModelQuery[Model], write bool) (*oro.ModelQuery[Model], error) {
	grant, err := kit.ResolveDataScope(ctx, resource)
	if err != nil {
		return nil, err
	}
	kit.dataScopes.mu.RLock()
	fields := kit.dataScopes.items[resource].fields
	kit.dataScopes.mu.RUnlock()
	return restrictDataScope(query, fields, grant, write)
}

func dataScopeOwnerKind[Model any](fields DataScopeFields) (reflect.Kind, error) {
	model := reflect.TypeFor[Model]()
	if model.Kind() == reflect.Struct {
		owner, own := model.FieldByName(fields.Owner)
		department, dept := model.FieldByName(fields.Department)
		if own && dept && len(owner.Index) == 1 && len(department.Index) == 1 && owner.IsExported() && department.IsExported() && department.Type.Kind() == reflect.Uint64 &&
			(owner.Type.Kind() == reflect.Uint64 || owner.Type.Kind() == reflect.String) {
			return owner.Type.Kind(), nil
		}
	}
	return reflect.Invalid, fmt.Errorf("aula: %s requires an exported uint64 department and a uint64 or string owner for data scope", model)
}

func restrictDataScope[Model any](query *oro.ModelQuery[Model], fields DataScopeFields, grant DataScopeGrant, write bool) (*oro.ModelQuery[Model], error) {
	ownerKind, err := dataScopeOwnerKind[Model](fields)
	if err != nil {
		return nil, err
	}
	var rules scopeWhere
	scopes := []DataScope{grant.Read}
	if write && grant.Write != grant.Read {
		scopes = append(scopes, grant.Write)
	}
	for _, scope := range scopes {
		switch scope {
		case ScopeAll:
			continue
		case ScopeSelf:
			var owner any = grant.ActorID
			if ownerKind == reflect.String {
				owner = strconv.FormatUint(grant.ActorID, 10)
			}
			rules = append(rules, oro.Field(fields.Owner).Eq(owner))
			continue
		case ScopeDepartment, ScopeDepartmentTree:
			if grant.DepartmentID != 0 {
				ids := []any{grant.DepartmentID}
				if scope == ScopeDepartmentTree {
					for _, id := range grant.DepartmentIDs {
						if id != 0 && id != grant.DepartmentID {
							ids = append(ids, id)
						}
					}
				}
				rules = append(rules, oro.Condition{Field: fields.Department, Op: "in_values", Value: ids})
				continue
			}
		}
		rules = append(rules, oro.And(oro.Field(fields.Department).IsNull(), oro.Field(fields.Department).IsNotNull()))
	}
	if len(rules) == 0 {
		return query, nil
	}
	return query.Apply(rules), nil
}

type scopeWhere []oro.Condition

func (scopeWhere) ApplyOro(*oro.ApplyContext) error { return nil }

func (rules scopeWhere) AfterApplyOro(ctx *oro.ApplyContext) error {
	if !ctx.IsQueryMode() {
		return nil
	}
	if len(ctx.Spec.Where) != 0 {
		ctx.Spec.Where = []oro.Condition{oro.And(ctx.Spec.Where...)}
	}
	for _, rule := range rules {
		if err := ctx.Where(rule); err != nil {
			return err
		}
	}
	return nil
}

func checkDataScopeWrite[Model any](c *crud.Context[Model], fields DataScopeFields, original *Model) error {
	grant := CurrentDataScope(c)
	row := reflect.ValueOf(c.Model).Elem()
	owner, department := row.FieldByName(fields.Owner), row.FieldByName(fields.Department)
	if original == nil {
		if (!owner.IsZero() && dataScopeOwner(owner) != grant.ActorID) || (!department.IsZero() && department.Uint() != grant.DepartmentID) {
			return c.Error(http.StatusForbidden, ErrDataScopeDenied)
		}
		if owner.Kind() == reflect.String {
			owner.SetString(strconv.FormatUint(grant.ActorID, 10))
		} else {
			owner.SetUint(grant.ActorID)
		}
		department.SetUint(grant.DepartmentID)
	} else {
		before := reflect.ValueOf(original).Elem()
		if owner.Interface() != before.FieldByName(fields.Owner).Interface() || department.Uint() != before.FieldByName(fields.Department).Uint() {
			return c.Error(http.StatusForbidden, ErrDataScopeDenied)
		}
	}
	if !grant.Allows(dataScopeOwner(owner), department.Uint(), true) {
		return c.Error(http.StatusForbidden, ErrDataScopeDenied)
	}
	return nil
}

func dataScopeOwner(field reflect.Value) uint64 {
	if field.Kind() == reflect.Uint64 {
		return field.Uint()
	}
	id, _ := strconv.ParseUint(field.String(), 10, 64)
	return id
}
