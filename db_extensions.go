package aula

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/oro/extensions/audit"
	"github.com/duxweb/oro/extensions/softdelete"
	"github.com/duxweb/oro/extensions/translation"
	"github.com/duxweb/runa/auth"
)

// DatabaseExtensionsEvent collects serializable built-in Oro extension settings.
const DatabaseExtensionsEvent = "db.extensions"

type DatabaseExtensions struct {
	Entries []setup.DatabaseExtension `json:"entries"`
}

// ModuleDatabaseExtensions declares extensions before the database is opened.
type ModuleDatabaseExtensions interface {
	DatabaseExtensions() []setup.DatabaseExtension
}

func databaseExtensions(specs []setup.DatabaseExtension) ([]oro.Extension, error) {
	result := make([]oro.Extension, 0, len(specs))
	seen := map[string]bool{}
	for _, spec := range specs {
		if seen[spec.Name] {
			return nil, fmt.Errorf("aula: database extension %s is registered twice", spec.Name)
		}
		seen[spec.Name] = true
		switch spec.Name {
		case "softdelete":
			result = append(result, softdelete.Extension())
		case "audit":
			options := []audit.Option{audit.WithResolver(audit.ActorResolverFunc(func(ctx context.Context) (uint64, bool, error) {
				info := auth.InfoFromContext(ctx)
				if info == nil {
					return 0, false, nil
				}
				id, err := strconv.ParseUint(fmt.Sprint(info.Data["id"]), 10, 64)
				return id, err == nil && id > 0, nil
			}))}
			if spec.Config["log_model"] == true {
				options = append(options, audit.WithDefaultLogModel())
			}
			result = append(result, audit.Extension(options...))
		case "translation":
			var config struct {
				DefaultLocale  string   `json:"default_locale"`
				FallbackLocale string   `json:"fallback_locale"`
				FieldName      string   `json:"field_name"`
				Fields         []string `json:"fields"`
			}
			data, err := json.Marshal(spec.Config)
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(data, &config); err != nil {
				return nil, err
			}
			options := []translation.Option{translation.DefaultLocale(config.DefaultLocale), translation.FallbackLocale(config.FallbackLocale), translation.TranslatedFields(config.Fields...)}
			if config.FieldName != "" {
				options = append(options, translation.FieldName(config.FieldName))
			}
			result = append(result, translation.Extension(options...))
		default:
			return nil, errors.New("aula: unsupported built-in database extension: " + spec.Name)
		}
	}
	return result, nil
}
