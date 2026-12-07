package config

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/creasty/defaults"
	"github.com/go-playground/validator/v10"
	"github.com/mitchellh/mapstructure"
	"go.uber.org/zap"
)

// LoadFlat populates T from system environment variables only — no YAML, no
// .env file. This is the flat, twelve-factor style of the family: a field's
// variable name is its mapstructure/yaml tag (falling back to the lowercased
// field name), uppercased; nested struct fields join with "__" (or are
// flattened with `mapstructure:",squash"` to read at top level). Fields with
// no matching variable keep their zero value, then any `default:"..."`
// tags are applied, then `validate:"..."` tags run.
//
// Example:
//
//	type Config struct {
//	    Host    string        `mapstructure:"host" default:"localhost"`
//	    Port    int           `mapstructure:"port" default:"8080"`
//	    Timeout time.Duration `mapstructure:"timeout" default:"30s"`
//	    Topics  []string      `mapstructure:"topics"`
//	    DB      DBConfig      `mapstructure:",squash"`
//	}
//
//	cfg, err := config.LoadFlat[Config]()
func LoadFlat[T any](opts ...Option) (*T, error) {
	l := &loader{
		logger:   zap.NewNop(),
		validate: validator.New(),
	}
	for _, opt := range opts {
		opt(l)
	}

	var cfg T
	envValues := map[string]any{}
	collectFlatEnv(reflect.TypeOf(&cfg), l.envPrefix, "", envValues)

	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Result:           &cfg,
		WeaklyTypedInput: true,
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			mapstructure.StringToTimeDurationHookFunc(),
			mapstructure.StringToSliceHookFunc(","),
		),
	})
	if err != nil {
		return nil, fmt.Errorf("config: cannot create the flat decoder: %w", err)
	}
	if err := decoder.Decode(envValues); err != nil {
		return nil, fmt.Errorf("config: cannot decode environment variables: %w", err)
	}
	if err := defaults.Set(&cfg); err != nil {
		return nil, fmt.Errorf("config: cannot apply defaults: %w", err)
	}
	if err := l.validate.Struct(&cfg); err != nil {
		return nil, fmt.Errorf("config: validation failed: %w", err)
	}
	l.logger.Debug("config loaded flat from environment")
	return &cfg, nil
}

// collectFlatEnv walks t's fields and writes any set environment variables
// into out, mirroring t's shape so mapstructure.Decode can match it level by
// level. envPrefix is the option prefix ("APP" → APP_HOST); keyPrefix is the
// "__"-joined nesting prefix accumulated so far.
func collectFlatEnv(t reflect.Type, envPrefix, keyPrefix string, out map[string]any) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return
	}

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue
		}

		key := fieldKey(field)
		if key == "-" {
			continue
		}

		fieldType := field.Type
		for fieldType.Kind() == reflect.Pointer {
			fieldType = fieldType.Elem()
		}

		// A squashed struct adds no level of its own: its fields read the
		// variables they would read at top level, straight into out — which
		// is what mapstructure expects for `,squash` when decoding the map
		// back into the struct. This lets a service group a flat set of
		// variables into per-concern structs without renaming a single one.
		if isSquash(field) && fieldType.Kind() == reflect.Struct {
			collectFlatEnv(fieldType, envPrefix, keyPrefix, out)
			continue
		}

		envName := strings.ToUpper(envPrefix + keyPrefix + key)

		if fieldType.Kind() == reflect.Struct && fieldType != reflect.TypeOf(time.Time{}) {
			sub := map[string]any{}
			collectFlatEnv(fieldType, envPrefix, keyPrefix+key+"__", sub)
			if len(sub) > 0 {
				out[key] = sub
			}
			continue
		}

		if val, ok := os.LookupEnv(envName); ok {
			out[key] = val
		}
	}
}

// fieldKey returns the env/decoder key of a field: its mapstructure or yaml
// tag's first segment, or the lowercased field name.
func fieldKey(field reflect.StructField) string {
	if tag, ok := field.Tag.Lookup("mapstructure"); ok {
		return strings.SplitN(tag, ",", 2)[0]
	}
	if tag, ok := field.Tag.Lookup("yaml"); ok {
		return strings.SplitN(tag, ",", 2)[0]
	}
	return strings.ToLower(field.Name)
}

// isSquash reports whether the field carries `,squash` in its mapstructure
// (or yaml) tag — the same spelling mapstructure itself understands, on named
// and embedded fields alike.
func isSquash(field reflect.StructField) bool {
	for _, name := range []string{"mapstructure", "yaml"} {
		tag, ok := field.Tag.Lookup(name)
		if !ok {
			continue
		}
		for _, part := range strings.Split(tag, ",")[1:] {
			if strings.TrimSpace(part) == "squash" {
				return true
			}
		}
	}
	return false
}
