package update

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// maxQuoted limits how much of a writer's text a message repeats.
const maxQuoted = 40

var examples = map[Verb]string{
	Progress:  "stiggle progress files 40/200",
	Counter:   "stiggle counter errors inc 1",
	Status:    "stiggle status state running",
	Timer:     "stiggle timer build start",
	Countdown: "stiggle countdown review 90s",
	Text:      `stiggle text note "Waiting for data"`,
	Log:       `stiggle log "Parsed batch 4"`,
	End:       "stiggle end",
	Remove:    "stiggle rm files",
}

// Parse reads one client command, without the word stiggle. The strings are
// warnings: the command is good, but the writer must correct something.
//
// Names, states, sizes and levels are not examined, because the server corrects
// them. A word such as --verbose that is not an option is part of the text if
// the command has text there. In all other places it is an error: rm files
// --dry-run must not remove something.
//
// Strict is correct also when there is an error, because the caller needs it for
// the exit code.
func Parse(now time.Time, args []string) (Command, []string, error) {
	var cmd Command
	var words []string
	plain := -1 // The number of words before --.
	values := map[string]string{}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			plain = len(words)
			words = append(words, args[i+1:]...)
			break
		}
		key, value, inline := strings.Cut(arg, "=")
		switch {
		case arg == "--strict":
			cmd.Strict = true
		case !takesValue(key):
			words = append(words, arg)
		case inline:
			values[key] = value
		case i+1 < len(args) && !strings.HasPrefix(args[i+1], "--"):
			i++
			values[key] = args[i]
		default:
			values[key] = ""
		}
	}
	if plain < 0 {
		plain = len(words)
	}
	if len(words) == 0 || plain == 0 {
		// The text of a writer must not be done as a command: -- rm files.
		return cmd, nil, errors.New("there is no command before the text. Example: " + examples[Progress])
	}

	cmd.Verb = Verb(words[0])
	warnings, err := cmd.arguments(now, words[1:], plain-1)
	if err != nil {
		if example := examples[cmd.Verb]; example != "" {
			err = fmt.Errorf("%s: %w. Example: %s", cmd.Verb, err, example)
		}
		return cmd, nil, err
	}
	more, err := cmd.options(values)
	return cmd, append(warnings, more...), err
}

// arguments reads the words after the verb. The first plain words came before
// --, so they can be an option with an error.
func (c *Command) arguments(now time.Time, words []string, plain int) ([]string, error) {
	switch c.Verb {
	case Progress, Counter, Status, Timer, Countdown, Text, Remove:
		if len(words) == 0 {
			return nil, errors.New("the name is missing")
		}
		if plain > 0 && strings.HasPrefix(words[0], "-") {
			return nil, fmt.Errorf("%s is not an option and not a name", quoted(words[0]))
		}
		c.Name, words, plain = words[0], words[1:], plain-1
	case Log, End:
	default:
		return nil, fmt.Errorf("unknown command %s. Use progress, counter, status, timer, countdown, text, log, end or rm. Example: %s",
			quoted(string(c.Verb)), examples[Progress])
	}

	switch c.Verb {
	case Progress:
		return nil, c.progress(words)
	case Counter:
		return nil, c.counter(words)
	case Status:
		if len(words) == 0 {
			return nil, errors.New("the state is missing")
		}
		c.State = words[0]
		return c.text(words[1:], plain-1), nil
	case Timer:
		return nil, c.timer(words)
	case Countdown:
		return nil, c.countdown(now, words)
	case Text, Log:
		if len(words) == 0 {
			return nil, errors.New("the text is missing")
		}
		return c.text(words, plain), nil
	default:
		return nil, noMore(words)
	}
}

func (c *Command) progress(words []string) error {
	if len(words) == 0 {
		return errors.New("the value is missing")
	}
	if err := noMore(words[1:]); err != nil {
		return err
	}
	value, total, hasTotal := strings.Cut(words[0], "/")
	var err error
	if c.Value, err = number(value); err != nil || !hasTotal {
		return err
	}
	limit, err := number(total)
	c.Total = &limit
	return err
}

func (c *Command) counter(words []string) error {
	if len(words) == 0 {
		return errors.New("inc or set is missing")
	}
	action, words := words[0], words[1:]
	switch {
	case action != "inc" && action != "set":
		return fmt.Errorf("%s is not inc or set", quoted(action))
	case len(words) > 0:
	case action == "set":
		return errors.New("the number after set is missing")
	default:
		c.Value = 1
		return nil
	}
	c.Set = action == "set"
	var err error
	if c.Value, err = number(words[0]); err != nil {
		return err
	}
	return noMore(words[1:])
}

// text joins the words, because a sentence without quotes is a common mistake.
func (c *Command) text(words []string, plain int) []string {
	c.Text = strings.Join(words, " ")
	for i, word := range words {
		if i < plain && likeOption(word) {
			return []string{fmt.Sprintf("%s is not an option and was sent as text. Put -- before the text, for example: stiggle log -- \"$MESSAGE\"", quoted(word))}
		}
	}
	return nil
}

// options puts the values of the options in the command. An option that is not
// correct is ignored if the update is still true without it. An empty tab or
// source is an error: the default could change the data of a different writer.
func (c *Command) options(values map[string]string) ([]string, error) {
	var warnings []string
	warn := func(format string, args ...any) { warnings = append(warnings, fmt.Sprintf(format, args...)) }

	for _, key := range []string{"--tab", "--source"} {
		if value, found := values[key]; found && strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("the option %s has no value. Example: stiggle log %s my-name \"Parsed batch 4\"", key, key)
		}
	}
	c.Tab, c.Source = values["--tab"], values["--source"]

	if value, found := values["--size"]; found {
		switch {
		case c.Verb == Log || c.Verb == End || c.Verb == Remove:
			warn("--size has no function for %s and was ignored.", c.Verb)
		case value == "":
			warn("--size has no value and was ignored. Example: --size wide")
		default:
			c.Size = value
		}
	}
	if value, found := values["--level"]; found {
		switch {
		case c.Verb != Log:
			warn("--level has no function for %s and was ignored. Use it only for log.", c.Verb)
		case value == "":
			warn("--level has no value and was ignored. Example: --level warn")
		default:
			c.Level = value
		}
	}
	if value, found := values["--every"]; found {
		every, err := time.ParseDuration(value)
		switch {
		case c.Verb != Progress && (c.Verb != Counter || !c.Set):
			warn("--every was ignored. Use it only for progress and counter set.")
		case err != nil || every <= 0:
			warn("--every %s is not a duration and was ignored. Example: --every 5s", quoted(value))
		default:
			c.Every = every
		}
	}
	return warnings, nil
}

// takesValue is true for the options that have a value.
func takesValue(option string) bool {
	switch option {
	case "--tab", "--source", "--size", "--level", "--every":
		return true
	}
	return false
}

// likeOption is true for --word and --word=value, but not for ---, --5 or a
// sentence.
func likeOption(word string) bool {
	name, found := strings.CutPrefix(word, "--")
	return found && name != "" && (name[0]|0x20) >= 'a' && (name[0]|0x20) <= 'z' && !strings.ContainsAny(name, " \t\n")
}

func noMore(words []string) error {
	switch {
	case len(words) == 0:
		return nil
	case likeOption(words[0]):
		return fmt.Errorf("unknown option %s", quoted(words[0]))
	default:
		return fmt.Errorf("%s is one word too many", quoted(words[0]))
	}
}

// number permits blanks around the digits, because wc writes them.
func number(raw string) (float64, error) {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("%s is not a number that can be used", quoted(raw))
	}
	return value, nil
}

// quoted repeats a short part of a writer's text. Control characters become
// escapes, so they do not reach a terminal.
func quoted(raw string) string {
	n := 0
	for i := range raw {
		if n == maxQuoted {
			return fmt.Sprintf("%q...", raw[:i])
		}
		n++
	}
	return fmt.Sprintf("%q", raw)
}
