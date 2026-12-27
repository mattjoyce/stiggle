package settings

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mattjoyce/ashlar"
	"github.com/mattjoyce/ashlar/yamlconfig"
)

// ErrHelp indicates a request for serve usage. Test it with errors.Is.
var ErrHelp = flag.ErrHelp

// Config contains the validated server settings.
type Config struct {
	Addr  string        `yaml:"addr"`
	DB    string        `yaml:"db"`
	Stale time.Duration `yaml:"stale"`
}

// Load reads settings for serve. args contains only the arguments after serve.
// lookupEnv supplies environment variables. A nil lookup means an empty environment.
// Relative config and database paths are based on workDir.
func Load(ctx context.Context, args []string, lookupEnv func(string) (string, bool), workDir string) (Config, error) {
	configOption, options, err := parseOptions(args)
	if err != nil {
		return Config{}, err
	}
	if lookupEnv == nil {
		lookupEnv = func(string) (string, bool) { return "", false }
	}
	env := yamlconfig.EnvBinding{Prefix: "STIGGLE", Lookup: lookupEnv}

	fragments, err := loadFile(ctx, workDir, env, configOption)
	if err != nil {
		return Config{}, err
	}
	resolved, err := yamlconfig.ResolveFragments(ctx, fragments, yamlconfig.ResolveOptions{
		Defaults: []yamlconfig.Override{
			defaultSetting("addr", "0.0.0.0:8470"),
			defaultSetting("db", "stiggle.db"),
			defaultSetting("stale", "10m"),
		},
		Env:      env,
		Explicit: options,
	})
	if err != nil {
		return Config{}, err
	}
	cfg, err := decode(resolved.Root())
	if err != nil {
		return Config{}, err
	}
	cfg.DB = inWorkDir(workDir, cfg.DB)
	return cfg, nil
}

func parseOptions(args []string) (config, settings []yamlconfig.Override, err error) {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.String("config", "", "path to the settings file")
	flags.String("addr", "", "TCP listen address")
	flags.String("db", "", "path to the database file")
	flags.String("stale", "", "time before a register is stale")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil, nil, ErrHelp
		}
		return nil, nil, fmt.Errorf("serve arguments: %w (see serve --help)", err)
	}
	if flags.NArg() != 0 {
		return nil, nil, fmt.Errorf("serve arguments: unexpected positional argument %q (see serve --help)", flags.Arg(0))
	}
	flags.Visit(func(f *flag.Flag) {
		override := yamlconfig.ExplicitSetting(ashlar.NewPointer(f.Name), "--"+f.Name, stringValue(f.Value.String()))
		if f.Name == "config" {
			config = append(config, override)
		} else {
			settings = append(settings, override)
		}
	})
	return config, settings, nil
}

func loadFile(ctx context.Context, workDir string, env yamlconfig.EnvBinding, option []yamlconfig.Override) ([]yamlconfig.Fragment, error) {
	// Resolve the file selector first. It is never a key in the file itself.
	const key = "config"
	resolved, err := yamlconfig.ResolveFragments(ctx, nil, yamlconfig.ResolveOptions{
		Defaults: []yamlconfig.Override{defaultSetting(key, "stiggle.yaml")},
		Env:      env,
		Explicit: option,
		Required: []ashlar.Pointer{ashlar.NewPointer(key)},
	})
	if err != nil {
		return nil, err
	}
	value := resolved.Root().At(ashlar.NewPointer(key))
	name, _ := value.StringVal()
	origin := value.Provenance().Effective
	path := inWorkDir(workDir, name)
	raw, err := fs.ReadFile(os.DirFS(filepath.Dir(path)), filepath.Base(path))
	if err != nil {
		// A dangling symlink is an existing entry with an unreadable target.
		if origin.Kind == ashlar.OriginDefault && errors.Is(err, fs.ErrNotExist) {
			if _, statErr := os.Lstat(path); errors.Is(statErr, fs.ErrNotExist) {
				return nil, nil
			}
		}
		return nil, fmt.Errorf("%s: cannot read settings file %q: %w", origin.Location(), path, err)
	}
	if onlyComments(raw) {
		return nil, nil
	}
	root, err := yamlconfig.Read(path, raw)
	if err != nil {
		return nil, err
	}
	// Check the file before layering so env coercion cannot hide a wrong YAML type.
	if _, err := decode(root); err != nil {
		return nil, err
	}
	return []yamlconfig.Fragment{{Path: path, Raw: raw, Root: root}}, nil
}

// onlyComments reports whether a file sets nothing. The YAML parser rejects
// such a file, but a user who comments out every line wants the defaults.
func onlyComments(raw []byte) bool {
	raw = bytes.TrimPrefix(raw, []byte("\ufeff")) // Some editors add this mark.
	for line := range bytes.Lines(raw) {
		if line = bytes.TrimSpace(line); len(line) > 0 && line[0] != '#' && string(line) != "---" {
			return false
		}
	}
	return true
}

func defaultSetting(key, value string) yamlconfig.Override {
	return yamlconfig.DefaultSetting(ashlar.NewPointer(key), key, stringValue(value))
}

func stringValue(s string) ashlar.Value {
	return ashlar.StringValue(s, ashlar.Provenance{})
}

func inWorkDir(workDir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(workDir, path)
}

func decode(root ashlar.Value) (Config, error) {
	if root.Kind() != ashlar.KindObject {
		return Config{}, invalid(root, ashlar.RootPointer, "use a mapping of settings")
	}
	var cfg Config
	if err := yamlconfig.DecodeValueStrict(root, &cfg); err != nil {
		return Config{}, err
	}
	addr := ashlar.NewPointer("addr")
	if value := root.At(addr); !value.IsOmitted() && !validAddress(cfg.Addr) {
		return Config{}, invalid(value, addr, "use a TCP address in host:port form with a numeric port from 0 to 65535")
	}
	db := ashlar.NewPointer("db")
	if value := root.At(db); !value.IsOmitted() && (strings.TrimSpace(cfg.DB) == "" || strings.ContainsRune(cfg.DB, 0)) {
		return Config{}, invalid(value, db, "use a non-empty database file path without NUL characters")
	}
	stale := ashlar.NewPointer("stale")
	if value := root.At(stale); !value.IsOmitted() && cfg.Stale <= 0 {
		return Config{}, invalid(value, stale, "use a duration greater than zero, such as 10m")
	}
	return cfg, nil
}

func invalid(value ashlar.Value, ptr ashlar.Pointer, message string) error {
	return ashlar.NewError(ashlar.ErrValidation, ptr, value.Provenance().Effective, message, nil)
}
