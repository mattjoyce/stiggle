// Package where finds the tab, the source and the server of a writer
// (SPEC.md section 9.2). The caller passes in all that comes from the process.
package where

import (
	"path/filepath"
	"strings"

	"github.com/mattjoyce/stiggle/internal/name"
)

// unnamed is the name when nothing is left to make one from.
const unnamed = "unnamed"

// minComputer is what stays of a long computer name, so that two computers
// still have different sources.
const minComputer = 16

// Input is what Find needs from the process.
type Input struct {
	WorkDir   string // an absolute path, or "" if it is not known
	LookupEnv func(string) (string, bool)
	Hostname  func() (string, error)
	Tab       string // the --tab option
	Source    string // the --source option
}

// Place is where an update comes from and where it goes.
type Place struct {
	Tab    string
	Source string
}

// Find gives the tab and the source. It always gives both, because Stiggle
// must not stop a writer. Text from the user goes to the server as it is, and
// the server corrects it and warns. A name that Find makes from a directory is
// correct already: the writer cannot act on a warning about it.
func Find(in Input) (Place, []string) {
	place, _, warnings := FindWithChoice(in)
	return place, warnings
}

// FindWithChoice also reports whether an option, the environment, or a usable
// .stiggle file set the tab.
func FindWithChoice(in Input) (Place, bool, []string) {
	place, all := Given(in)
	chosen := place.Tab != ""
	if all {
		return place, chosen, nil
	}

	var work, project string
	// A relative path would be read against the work directory of the process.
	if filepath.IsAbs(in.WorkDir) {
		work = realDir(in.WorkDir)
		project = projectDir(work, filepath.Clean(in.WorkDir))
	}

	var warnings []string
	if place.Tab == "" {
		place.Tab, chosen, warnings = findTab(work, project)
	}
	if place.Source == "" {
		place.Source = makeSource(in.Hostname, dirName(project, name.Source))
	}
	return place, chosen, warnings
}

// Given gives the names from the options and the environment. all is false if
// one is missing.
func Given(in Input) (place Place, all bool) {
	place = Place{
		Tab:    given(in, in.Tab, "STIGGLE_TAB"),
		Source: given(in, in.Source, "STIGGLE_SOURCE"),
	}
	return place, place.Tab != "" && place.Source != ""
}

func given(in Input, option, variable string) string {
	if v := strings.TrimSpace(option); v != "" {
		return v
	}
	v, _ := in.LookupEnv(variable)
	return strings.TrimSpace(v)
}

func findTab(work, project string) (string, bool, []string) {
	var warnings []string
	if project != "" {
		tab, warning := readTab(filepath.Join(project, fileName))
		if tab != "" {
			return tab, true, nil
		}
		if warning != "" {
			warnings = append(warnings, warning)
		}
	}
	if tab := dirName(work, name.Tab); tab != "" {
		return tab, false, warnings
	}
	return unnamed, false, append(warnings, "The work directory gives no tab name, so the tab is \""+unnamed+
		"\"; run 'stiggle use <tab>' to set the tab.")
}

// dirName makes a name from the last part of a path, or gives "".
func dirName(dir string, correct func(string) (string, []string, error)) string {
	if dir == "" {
		return ""
	}
	fixed, _, err := correct(filepath.Base(dir))
	if err != nil {
		return ""
	}
	return fixed
}

// makeSource joins the computer name and the directory name. If the result is
// too long, the computer name is cut first: the directory tells more.
func makeSource(hostname func() (string, error), dir string) string {
	computer := ""
	if hostname != nil {
		if host, err := hostname(); err == nil {
			short, _, _ := strings.Cut(host, ".")
			computer, _, _ = name.Source(short) // "" if nothing is left
		}
	}
	if dir != "" {
		room := max(name.MaxLength-len("-")-len(dir), minComputer)
		if len(computer) > room {
			computer = strings.TrimRight(computer[:room], "-")
		}
	}
	// Source cuts to the maximum and removes a hyphen at an end.
	source, _, err := name.Source(strings.Trim(computer+"-"+dir, "-"))
	if err != nil {
		return unnamed
	}
	return source
}
