package config

import (
	"testing"
	"time"
)

// flatTestConfig covers every LoadFlat feature: tag-derived variable names,
// defaults, squashed sub-structs, nested "__" joining, durations and comma
// slices, weak typing, and validation.
type flatTestConfig struct {
	Host     string        `mapstructure:"host" default:"localhost"`
	Port     int           `mapstructure:"port" default:"8080"`
	Timeout  time.Duration `mapstructure:"timeout" default:"30s"`
	Topics   []string      `mapstructure:"topics"`
	Missing  string        // no tag: reads env MISSING
	Nested   flatNested    `mapstructure:"nested"`
	Squash   flatSquash    `mapstructure:",squash"`
	Required string        `validate:"required"`
}

type flatNested struct {
	Deep string `mapstructure:"deep"`
}

type flatSquash struct {
	Squashed string `mapstructure:"squashed"`
}

func TestLoadFlatEnvNamesDefaultsAndSquash(t *testing.T) {
	t.Setenv("HOST", "db.internal")
	t.Setenv("PORT", "9090")
	t.Setenv("TOPICS", "a,b,c")
	t.Setenv("NESTED__DEEP", "value")
	t.Setenv("SQUASHED", "squashed-value")
	t.Setenv("REQUIRED", "present")

	cfg, err := LoadFlat[flatTestConfig]()
	if err != nil {
		t.Fatalf("LoadFlat: %v", err)
	}
	if cfg.Host != "db.internal" {
		t.Errorf("Host = %q", cfg.Host)
	}
	if cfg.Port != 9090 { // weak typing: string env into int
		t.Errorf("Port = %d, want 9090", cfg.Port)
	}
	if cfg.Timeout != 30*time.Second { // default tag
		t.Errorf("Timeout = %v, want 30s", cfg.Timeout)
	}
	if len(cfg.Topics) != 3 || cfg.Topics[2] != "c" {
		t.Errorf("Topics = %v", cfg.Topics)
	}
	if cfg.Nested.Deep != "value" {
		t.Errorf("Nested.Deep = %q", cfg.Nested.Deep)
	}
	if cfg.Squash.Squashed != "squashed-value" {
		t.Errorf("Squash.Squashed = %q — `,squash` must read at top level", cfg.Squash.Squashed)
	}
	if cfg.Required != "present" {
		t.Errorf("Required = %q", cfg.Required)
	}
}

func TestLoadFlatValidationFailsWithoutRequired(t *testing.T) {
	if _, err := LoadFlat[flatTestConfig](); err == nil {
		t.Error("missing `validate:\"required\"` value must fail validation")
	}
}

func TestLoadFlatEnvPrefix(t *testing.T) {
	t.Setenv("APP_HOST", "prefixed")
	t.Setenv("APP_REQUIRED", "present")
	cfg, err := LoadFlat[flatTestConfig](WithENVPrefix("APP_"))
	if err != nil {
		t.Fatalf("LoadFlat with prefix: %v", err)
	}
	if cfg.Host != "prefixed" {
		t.Errorf("Host = %q, want the APP_HOST value", cfg.Host)
	}
}

func TestLoadFlatZeroValuesWithoutEnv(t *testing.T) {
	// Without REQUIRED set, validation fails — use a struct without validate.
	type plain struct {
		Host string `mapstructure:"host" default:"localhost"`
		Port int    `mapstructure:"port"`
	}
	t.Setenv("HOST", "x")
	cfg, err := LoadFlat[plain]()
	if err != nil {
		t.Fatalf("LoadFlat: %v", err)
	}
	if cfg.Host != "x" || cfg.Port != 0 {
		t.Errorf("cfg = %+v", cfg)
	}
}
