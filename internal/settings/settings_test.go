package settings

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mattjoyce/ashlar/yamlconfig"
)

func TestLoadPrecedence(t *testing.T) {
	t.Parallel()

	const (
		fileSettings = "addr: ':8101'\ndb: file.db\nstale: 1m\n"
		envFile      = "addr: ':8201'\ndb: env-file.db\nstale: 2m\n"
		optionFile   = "addr: ':8301'\ndb: option-file.db\nstale: 3m\n"
	)
	envSettings := map[string]string{
		"STIGGLE_CONFIG": "env.yaml",
		"STIGGLE_ADDR":   ":8202",
		"STIGGLE_DB":     "env.db",
		"STIGGLE_STALE":  "22m",
	}
	tests := []struct {
		name  string
		file  string
		env   map[string]string
		args  []string
		addr  string
		db    string
		stale time.Duration
	}{
		{name: "defaults", addr: "0.0.0.0:8470", db: "stiggle.db", stale: 10 * time.Minute},
		{name: "only comments", file: "\ufeff---\n# addr: x\n\n  # stale: 1m\n", addr: "0.0.0.0:8470", db: "stiggle.db", stale: 10 * time.Minute},
		{name: "empty mapping", file: "{}\n", addr: "0.0.0.0:8470", db: "stiggle.db", stale: 10 * time.Minute},
		{name: "file over defaults", file: fileSettings, addr: ":8101", db: "file.db", stale: time.Minute},
		{
			name: "environment selects file", file: fileSettings,
			env:  map[string]string{"STIGGLE_CONFIG": "env.yaml"},
			addr: ":8201", db: "env-file.db", stale: 2 * time.Minute,
		},
		{
			name: "environment over file", file: fileSettings, env: envSettings,
			addr: ":8202", db: "env.db", stale: 22 * time.Minute,
		},
		{
			name: "option selects file over environment", file: fileSettings,
			env:  map[string]string{"STIGGLE_CONFIG": "env.yaml"},
			args: []string{"--config", "option.yaml"},
			addr: ":8301", db: "option-file.db", stale: 3 * time.Minute,
		},
		{
			name: "options over environment", file: fileSettings, env: envSettings,
			args: []string{"--addr", "[::1]:0", "--db=option.db", "--stale", "30s", "--"},
			addr: "[::1]:0", db: "option.db", stale: 30 * time.Second,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			if tt.file != "" {
				writeFile(t, dir, "stiggle.yaml", tt.file)
			}
			writeFile(t, dir, "env.yaml", envFile)
			writeFile(t, dir, "option.yaml", optionFile)

			got, err := Load(t.Context(), tt.args, lookup(tt.env), dir)
			if err != nil {
				t.Fatal(err)
			}
			want := Config{Addr: tt.addr, DB: filepath.Join(dir, tt.db), Stale: tt.stale}
			if got != want {
				t.Errorf("Load returned %+v, want %+v", got, want)
			}
		})
	}
}

func TestLoadAbsolutePaths(t *testing.T) {
	t.Parallel()

	configDir := t.TempDir()
	workDir := t.TempDir()
	writeFile(t, configDir, "custom.yaml", "db: file.db\n")
	args := []string{"--config", filepath.Join(configDir, "custom.yaml")}
	cfg, err := Load(t.Context(), args, nil, workDir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(workDir, "file.db"); cfg.DB != want {
		t.Errorf("relative database path = %q, want %q", cfg.DB, want)
	}
	absoluteDB := filepath.Join(configDir, "absolute.db")
	cfg, err = Load(t.Context(), append(args, "--db", absoluteDB), nil, workDir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DB != absoluteDB {
		t.Errorf("absolute database path = %q, want %q", cfg.DB, absoluteDB)
	}
}

func TestLoadFileErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, file string
		args       []string
		env        map[string]string
		want       []string
	}{
		{name: "unknown key", file: "stale: 1m\nunknown: true\n", want: []string{"stiggle.yaml:2:", "unknown"}},
		{name: "config is not a file key", file: "config: other.yaml\n", want: []string{"stiggle.yaml:1:", "unknown", "config"}},
		{name: "wrong root type", file: "null\n", want: []string{"stiggle.yaml:1:", "mapping"}},
		{name: "wrong addr type", file: "addr: 123\n", want: []string{"stiggle.yaml:1:", "addr", "string"}},
		{
			name: "wrong stale type with environment override", file: "stale: 123\n",
			env: map[string]string{"STIGGLE_STALE": "2m"}, want: []string{"stiggle.yaml:1:", "stale", "string"},
		},
		{name: "wrong db type", file: "db: [one, two]\n", want: []string{"stiggle.yaml:1:", "db", "string"}},
		{name: "bad addr", file: "addr: localhost\n", want: []string{"stiggle.yaml:1:", "host:port"}},
		{name: "bad db", file: "db: ''\n", want: []string{"stiggle.yaml:1:", "database file path"}},
		{name: "bad duration", file: "stale: later\n", want: []string{"stiggle.yaml:1:", "duration"}},
		{name: "zero duration", file: "stale: 0s\n", want: []string{"stiggle.yaml:1:", "greater than zero"}},
		{name: "negative duration", file: "stale: -1s\n", want: []string{"stiggle.yaml:1:", "greater than zero"}},
		{name: "missing option path", args: []string{"--config", "missing.yaml"}, want: []string{"--config", "missing.yaml"}},
		{
			name: "missing environment path", env: map[string]string{"STIGGLE_CONFIG": "missing.yaml"},
			want: []string{"STIGGLE_CONFIG", "missing.yaml"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			dir := t.TempDir()
			if tt.file != "" {
				writeFile(t, dir, "stiggle.yaml", tt.file)
			}
			_, err := Load(t.Context(), tt.args, lookup(tt.env), dir)
			checkError(t, err, tt.want...)
			if tt.file == "" && !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("error = %v, want missing file", err)
			}
		})
	}
}

func TestLoadUnreadableDefaultFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	// Reading a directory as a file fails on all supported platforms, even as root.
	if err := os.Mkdir(filepath.Join(dir, "stiggle.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}
	_, err := Load(t.Context(), nil, nil, dir)
	checkError(t, err, "cannot read settings file", "stiggle.yaml")
}

func TestLoadDanglingDefaultSymlink(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "missing.yaml"), filepath.Join(dir, "stiggle.yaml")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}
	_, err := Load(t.Context(), nil, nil, dir)
	checkError(t, err, "cannot read settings file", "stiggle.yaml")
}

func TestLoadOptionAndEnvErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
		env  map[string]string
		want []string
	}{
		{name: "unknown option", args: []string{"--unknown"}, want: []string{"serve arguments", "unknown"}},
		{name: "positional", args: []string{"extra"}, want: []string{"positional argument", "extra"}},
		{name: "text after separator", args: []string{"--", "-h"}, want: []string{"positional argument", "-h"}},
		{name: "empty option config", args: []string{"--config="}, want: []string{"--config", "empty"}},
		{name: "empty env config", env: map[string]string{"STIGGLE_CONFIG": ""}, want: []string{"STIGGLE_CONFIG", "empty"}},
		{name: "option addr", args: []string{"--addr", ":65536"}, want: []string{"--addr", "host:port"}},
		{name: "env addr", env: map[string]string{"STIGGLE_ADDR": "http://localhost:80"}, want: []string{"STIGGLE_ADDR", "host:port"}},
		{name: "option stale", args: []string{"--stale", "-1s"}, want: []string{"--stale", "greater than zero"}},
		{name: "env stale", env: map[string]string{"STIGGLE_STALE": "later"}, want: []string{"STIGGLE_STALE", "duration"}},
		{name: "option db", args: []string{"--db="}, want: []string{"--db", "database file path"}},
		{name: "env db", env: map[string]string{"STIGGLE_DB": " "}, want: []string{"STIGGLE_DB", "database file path"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := Load(t.Context(), tt.args, lookup(tt.env), t.TempDir())
			checkError(t, err, tt.want...)
			if errors.Is(err, ErrHelp) {
				t.Errorf("error %v was classified as help", err)
			}
		})
	}
}

func TestLoadHelp(t *testing.T) {
	t.Parallel()

	for _, option := range []string{"--help", "-h"} {
		t.Run(option, func(t *testing.T) {
			t.Parallel()

			_, err := Load(t.Context(), []string{option}, nil, t.TempDir())
			if !errors.Is(err, ErrHelp) {
				t.Errorf("Load error = %v, want ErrHelp", err)
			}
		})
	}
}

func TestValidAddress(t *testing.T) {
	t.Parallel()

	for _, address := range []string{":0", "localhost:8470", "my_host:8470", "example.test.:65535", "[::1]:8470", "[fe80::1%zone]:8470"} {
		if !validAddress(address) {
			t.Errorf("rejected valid address %q", address)
		}
	}
	for _, address := range []string{
		"localhost", "localhost:http", "localhost:+1", "localhost:65536", "http://localhost:8470",
		"::1:8470", "[localhost]:8470", "[::1%bad zone]:8470", "bad host:8470",
	} {
		if validAddress(address) {
			t.Errorf("accepted invalid address %q", address)
		}
	}
}

func TestSettingsArtifacts(t *testing.T) {
	t.Parallel()

	var schema struct {
		Type                 string
		AdditionalProperties *bool
		Properties           map[string]struct {
			Type    string
			Default string
		}
	}
	if err := json.Unmarshal(readArtifact(t, "stiggle.schema.json"), &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Type != "object" || schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Fatal("schema must describe an object with only the listed keys")
	}
	var expectedKeys []string
	for field := range reflect.TypeFor[Config]().Fields() {
		expectedKeys = append(expectedKeys, field.Tag.Get("yaml"))
	}
	slices.Sort(expectedKeys)
	var schemaKeys []string
	for key, property := range schema.Properties {
		schemaKeys = append(schemaKeys, key)
		if property.Type != "string" {
			t.Errorf("schema property %q has type %q, want string", key, property.Type)
		}
	}
	slices.Sort(schemaKeys)
	if !slices.Equal(schemaKeys, expectedKeys) {
		t.Errorf("schema keys = %v, want %v", schemaKeys, expectedKeys)
	}

	dir := t.TempDir()
	defaults, err := Load(t.Context(), nil, nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	duration, err := time.ParseDuration(schema.Properties["stale"].Default)
	if err != nil {
		t.Fatal(err)
	}
	schemaDefaults := Config{
		Addr:  schema.Properties["addr"].Default,
		DB:    filepath.Join(dir, schema.Properties["db"].Default),
		Stale: duration,
	}
	if schemaDefaults != defaults {
		t.Errorf("schema defaults = %+v, want %+v", schemaDefaults, defaults)
	}

	const exampleName = "stiggle.example.yaml"
	raw := readArtifact(t, exampleName)
	root, err := yamlconfig.Read(exampleName, raw)
	if err != nil {
		t.Fatal(err)
	}
	exampleKeys := root.Keys()
	slices.Sort(exampleKeys)
	if !slices.Equal(exampleKeys, expectedKeys) {
		t.Errorf("example keys = %v, want %v", exampleKeys, expectedKeys)
	}
	writeFile(t, dir, "stiggle.yaml", string(raw))
	example, err := Load(t.Context(), nil, nil, dir)
	if err != nil {
		t.Fatal(err)
	}
	if example != defaults {
		t.Errorf("example settings = %+v, want %+v", example, defaults)
	}
}

func lookup(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func checkError(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("Load succeeded, want an error")
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not contain %q", err.Error(), part)
		}
	}
}

func writeFile(t *testing.T, dir, name, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readArtifact(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
