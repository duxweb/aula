package aula

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"sync"

	"github.com/duxweb/oro"
)

// NameLoader returns the names of related records by id, as text.
type NameLoader func(ctx context.Context) (map[string]string, error)

// NamesOf loads every row of Rel once and names it by nameField, e.g.
// NamesOf[model.Role](kit, "Name"). Suits the small tables a list relates to:
// roles, departments, models, knowledge bases.
func NamesOf[Rel any](kit *Kit, nameField string) NameLoader {
	return relatedNamesOf[Rel](kit, nameField, nil)
}

// NamesByID loads only the requested related records. An empty page needs no query.
func NamesByID[Rel any](kit *Kit, nameField string, ids ...uint64) NameLoader {
	keys := make([]any, 0, len(ids))
	seen := make(map[uint64]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			keys = append(keys, id)
			seen[id] = true
		}
	}
	return relatedNamesOf[Rel](kit, nameField, keys)
}

func relatedNamesOf[Rel any](kit *Kit, nameField string, keys []any) NameLoader {
	return func(ctx context.Context) (map[string]string, error) {
		q := kit.DB().Use[Rel]().Select("ID", nameField)
		if keys != nil {
			if len(keys) == 0 {
				return map[string]string{}, nil
			}
			q = q.Where(oro.Field("ID").In(keys...))
		}
		rows, err := q.Get(ctx)
		if err != nil {
			return nil, err
		}
		names := make(map[string]string, len(rows))
		list := reflect.ValueOf(rows)
		for i := range list.Len() {
			row := list.Index(i)
			for row.Kind() == reflect.Pointer {
				row = row.Elem()
			}
			id, name := row.FieldByName("ID"), row.FieldByName(nameField)
			if !id.IsValid() || !name.IsValid() {
				return nil, fmt.Errorf("aula: %s has no ID or %s field", row.Type(), nameField)
			}
			names[fmt.Sprint(id.Interface())] = fmt.Sprint(name.Interface())
		}
		return names, nil
	}
}

type relatedName struct {
	field, nameField string
	load             NameLoader
}

// Names shows a related record's name beside its id in the list: each row
// gains nameField, read from load by the row's field, e.g.
// Names("parent_id", "parent_name", NamesOf[model.Department](kit, "Name")).
// A page column sets "labelField": nameField. The names load once per request.
// A resource that writes its own list TransformMap should add names there.
func (builder *ResourceBuilder[Model]) Names(field, nameField string, load NameLoader) *ResourceBuilder[Model] {
	builder.names = append(builder.names, relatedName{field: field, nameField: nameField, load: load})
	return builder
}

// withNames turns a row into its JSON object plus the related names.
func withNames(ctx context.Context, cache *sync.Map, names []relatedName, row any) map[string]any {
	out := map[string]any{}
	if data, err := json.Marshal(row); err == nil {
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		_ = decoder.Decode(&out)
	}
	for index, item := range names {
		loaded, ok := cache.Load(index)
		if !ok {
			values, err := item.load(ctx)
			if err != nil {
				slog.Default().WarnContext(ctx, "aula: failed to load related names", "field", item.field, "err", err)
				values = map[string]string{}
			}
			loaded, _ = cache.LoadOrStore(index, values)
		}
		if value, ok := out[item.field]; ok && value != nil {
			key := fmt.Sprint(value)
			switch typed := value.(type) {
			case json.Number:
				key = typed.String()
			case float64:
				key = fmt.Sprintf("%.0f", typed)
			}
			if name := loaded.(map[string]string)[key]; name != "" {
				out[item.nameField] = name
			}
		}
	}
	return out
}
