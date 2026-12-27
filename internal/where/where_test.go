package where

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func env(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	}
}

func host(h string) func() (string, error) {
	return func() (string, error) { return h, nil }
}

func makeDir(t *testing.T, parts ...string) string {
	t.Helper()
	dir := filepath.Join(parts...)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	return dir
}

func setFile(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func find(dir string, vars map[string]string) (Place, []string) {
	return Find(Input{WorkDir: dir, LookupEnv: env(vars), Hostname: host("Box.example.test")})
}

func TestTabOrder(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	project := makeDir(t, root, "proj")
	setFile(t, project, "from-file\n")
	sub := makeDir(t, project, "deep", "er")
	nearer := makeDir(t, project, "nearer")
	setFile(t, nearer, "from-nearer\n")
	plain := makeDir(t, root, "Plain_Dir")
	both := map[string]string{"STIGGLE_TAB": " From Env \n"}

	for _, tc := range []struct {
		step, dir, option string
		vars              map[string]string
		want              string
	}{
		{"option first", project, " From Option ", both, "From Option"},
		{"then the variable", project, "", both, "From Env"},
		{"white space option is absent", project, "  ", both, "From Env"},
		{"empty variable is absent", project, "", map[string]string{"STIGGLE_TAB": ""}, "from-file"},
		{"then the file", project, "", nil, "from-file"},
		{"a file above", sub, "", nil, "from-file"},
		{"the nearest file", nearer, "", nil, "from-nearer"},
		{"then the directory, corrected", plain, "", nil, "plain-dir"},
	} {
		t.Run(tc.step, func(t *testing.T) {
			t.Parallel()
			got, warnings := Find(Input{WorkDir: tc.dir, Tab: tc.option, LookupEnv: env(tc.vars), Hostname: host("box")})
			if got.Tab != tc.want || len(warnings) != 0 {
				t.Errorf("tab = %q, warnings = %q, want %q and none", got.Tab, warnings, tc.want)
			}
		})
	}
}

func TestSourceOrder(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	project := makeDir(t, root, "My_Project")
	setFile(t, project, "tab\n")
	sub := makeDir(t, project, "sub")
	plain := makeDir(t, root, "plain")
	long := strings.Repeat("d", 60)
	longHost := strings.Repeat("h", 40)

	for _, tc := range []struct {
		step, dir, option, variable string
		host                        func() (string, error)
		want                        string
	}{
		{"option first", project, " Opt One ", "env", host("box"), "Opt One"},
		{"then the variable", project, "", " Env_One ", host("box"), "Env_One"},
		{"empty variable is absent", project, "", "", host("Box.example.test"), "box-my-project"},
		{"the project directory, not the work directory", sub, "", "", host("box"), "box-my-project"},
		{"the work directory without a file", plain, "", "", host("My_PC"), "my-pc-plain"},
		{"no host name", plain, "", "", func() (string, error) { return "", errors.New("no") }, "plain"},
		{"no host function", plain, "", "", nil, "plain"},
		{"host name with nothing usable", plain, "", "", host("é"), "plain"},
		{"long computer name is cut", makeDir(t, root, strings.Repeat("p", 30)), "", "", host(longHost),
			longHost[:33] + "-" + strings.Repeat("p", 30)},
		{"some of the computer name stays", makeDir(t, root, long), "", "", host(longHost),
			longHost[:minComputer] + "-" + long[:64-minComputer-1]},
		{"no hyphen twice after the cut", makeDir(t, root, strings.Repeat("q", 40)), "", "",
			host(strings.Repeat("a", 22) + "-bbbb"), strings.Repeat("a", 22) + "-" + strings.Repeat("q", 40)},
		{"short names are not cut", plain, "", "", host(longHost), longHost + "-plain"},
	} {
		t.Run(tc.step, func(t *testing.T) {
			t.Parallel()
			got, warnings := Find(Input{
				WorkDir: tc.dir, Source: tc.option, Hostname: tc.host,
				LookupEnv: env(map[string]string{"STIGGLE_SOURCE": tc.variable}),
			})
			if got.Source != tc.want || len(warnings) != 0 {
				t.Errorf("source = %q, warnings = %q, want %q and none", got.Source, warnings, tc.want)
			}
		})
	}
}

func TestNothingToMakeANameFrom(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	for label, dir := range map[string]string{
		"root":             filepath.VolumeName(tmp) + string(filepath.Separator),
		"no Latin letters": makeDir(t, tmp, "проект"),
		"unknown":          "",
		"relative":         "some-dir",
	} {
		got, warnings := find(dir, nil)
		if got != (Place{Tab: unnamed, Source: "box"}) {
			t.Errorf("%s: place = %+v", label, got)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], "stiggle use <tab>") {
			t.Errorf("%s: warnings = %q", label, warnings)
		}
	}
	got, _ := Find(Input{LookupEnv: env(nil)})
	if got != (Place{Tab: unnamed, Source: unnamed}) {
		t.Errorf("nothing at all: %+v", got)
	}
}

func TestFileForms(t *testing.T) {
	t.Parallel()
	for label, content := range map[string]string{
		"newline":            "a.b\n",
		"no final newline":   "a.b",
		"CRLF":               "a.b\r\n",
		"BOM":                "\ufeffa.b\r\n",
		"white space":        " \ta.b \n",
		"empty lines before": "\r\n  \na.b\nother\n",
		"huge after line 1":  "a.b\n" + strings.Repeat("x", 1<<20),
	} {
		dir := t.TempDir()
		setFile(t, dir, content)
		if got, warnings := find(dir, nil); got.Tab != "a.b" || len(warnings) != 0 {
			t.Errorf("%s: tab = %q, warnings = %q", label, got.Tab, warnings)
		}
	}
	dir := t.TempDir()
	setFile(t, dir, "My Tab\n")
	if got, warnings := find(dir, nil); got.Tab != "My Tab" || len(warnings) != 0 {
		t.Errorf("text of the user must not change: %q, %q", got.Tab, warnings)
	}
}

// A broken file stops the search: the file above belongs to a different
// project.
func TestUnusableFile(t *testing.T) {
	t.Parallel()
	for label, content := range map[string]string{
		"empty":          "",
		"blank lines":    "\n \r\n",
		"one huge line":  strings.Repeat("x", 1<<20),
		"white then far": strings.Repeat(" ", 2000) + "late\n",
		"UTF-16":         "\xff\xfea\x00\n\x00",
		"directory":      "",
		"no name":        "###\n",
		"not UTF-8":      "valid\xffoops\n",
	} {
		root := t.TempDir()
		setFile(t, root, "above\n")
		dir := makeDir(t, root, "broken")
		if label == "directory" {
			makeDir(t, dir, fileName)
		} else {
			setFile(t, dir, content)
		}
		checkUnusable(t, label, makeDir(t, dir, "sub"), "sub")
	}
}

func checkUnusable(t *testing.T, label, dir, wantTab string) {
	t.Helper()
	got, warnings := find(dir, nil)
	if got != (Place{Tab: wantTab, Source: "box-broken"}) {
		t.Errorf("%s: place = %+v", label, got)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], fileName) || !strings.Contains(warnings[0], "; ") {
		t.Errorf("%s: warnings = %q", label, warnings)
	}
	// With the tab given, the content of the file does not matter.
	got, warnings = find(dir, map[string]string{"STIGGLE_TAB": "t"})
	if got != (Place{Tab: "t", Source: "box-broken"}) || len(warnings) != 0 {
		t.Errorf("%s with a tab: %+v, %q", label, got, warnings)
	}
}

func link(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(target, name); err != nil {
		t.Skipf("Windows permits symbolic links only with a special right: %v", err)
	}
}

// T13: each route into a project gives the same source.
func TestSymbolicLinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	project := makeDir(t, root, "proj")
	setFile(t, project, "tab\n")
	makeDir(t, project, "sub")
	outside := makeDir(t, root, "outside")
	link(t, filepath.Join(project, "sub"), filepath.Join(root, "into-sub"))
	link(t, project, filepath.Join(root, "into-project"))
	link(t, outside, filepath.Join(project, "out"))

	for _, dir := range []string{
		project,
		filepath.Join(root, "into-sub"),
		filepath.Join(root, "into-project"),
		filepath.Join(project, "out"),
		filepath.Join(root, "into-project", "out"),
	} {
		if got, warnings := find(dir, nil); got != (Place{Tab: "tab", Source: "box-proj"}) || len(warnings) != 0 {
			t.Errorf("%s: %+v, %q", dir, got, warnings)
		}
	}

	link(t, outside, filepath.Join(root, "alias"))
	if got, _ := find(filepath.Join(root, "alias"), nil); got != (Place{Tab: "outside", Source: "box-outside"}) {
		t.Errorf("without a file the real name counts: %+v", got)
	}
}

func TestLinkedFile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := makeDir(t, root, "broken")
	link(t, filepath.Join(root, "absent"), filepath.Join(dir, fileName))
	checkUnusable(t, "dangling link", dir, "broken")

	target := filepath.Join(root, "shared")
	if err := os.WriteFile(target, []byte("linked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	other := makeDir(t, root, "other")
	link(t, target, filepath.Join(other, fileName))
	if got, warnings := find(other, nil); got.Tab != "linked" || len(warnings) != 0 {
		t.Errorf("link to a file: %+v, %q", got, warnings)
	}
}
