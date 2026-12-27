package update

import (
	"fmt"
	"strings"
)

const blanks = " \t"

// Split divides one line of pipe into words for Parse. The rules lose as little
// of the text as possible:
//
//   - Blanks divide words. After the word --, the rest of the line is one word,
//     exactly as written: quotes, backslashes and blanks stay. Only the one
//     blank after -- is removed.
//   - A quote has a function only at the start of a word or of an option value
//     (--tab="a b"), and only if the same quote comes later, before a blank or
//     the end of the line. All other quotes are text, as in can't and 5".
//   - A backslash is text, as in C:\new. The exception is \" in double quotes,
//     which is a quote.
//   - Variables are not expanded.
//
// The one error is a quote that is not closed in the value of an option: a part
// of a tab name would send the update to an incorrect tab.
func Split(line string) ([]string, error) {
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	var words []string
	unclosed := "" // The quotes that do not close in the rest of the line.
	for {
		line = strings.TrimLeft(line, blanks)
		if line == "" {
			return words, nil
		}
		if rest, found := strings.CutPrefix(line, "--"); found && startsBlank(rest) {
			words = append(words, "--")
			if rest != "" {
				words = append(words, rest[1:])
			}
			return words, nil
		}

		end := strings.IndexAny(line, blanks)
		if end < 0 {
			end = len(line)
		}
		option := ""
		if key, _, found := strings.Cut(line[:end], "="); found && takesValue(key) {
			option = line[:len(key)+1]
			line, end = line[len(option):], end-len(option)
		}
		if line != "" && (line[0] == '"' || line[0] == '\'') {
			quote := line[:1]
			// A line with many quotes must not be searched for each of them.
			if !strings.Contains(unclosed, quote) {
				if text, rest, closed := unquote(line); closed {
					words, line = append(words, option+text), rest
					continue
				}
				unclosed += quote
			}
			if option != "" || (len(words) > 0 && takesValue(words[len(words)-1])) {
				return nil, fmt.Errorf("the quote before %s is not closed. Example: log --tab \"my tab\" Parsed batch 4", quoted(line[1:]))
			}
		}
		words, line = append(words, option+line[:end]), line[end:]
	}
}

// unquote reads the quoted word at the start of line. It is not closed if the
// quote is only text.
func unquote(line string) (text, rest string, closed bool) {
	quote := line[0]
	var word strings.Builder
	for i := 1; i < len(line); {
		tail := line[i:]
		switch {
		// Shells and the quote function of Python write a single quote as
		// '\'' or '"'"' in a word with single quotes.
		case quote == '\'' && strings.HasPrefix(tail, `'\''`):
			word.WriteByte('\'')
			i += len(`'\''`)
		case quote == '\'' && strings.HasPrefix(tail, `'"'"'`):
			word.WriteByte('\'')
			i += len(`'"'"'`)
		case quote == '"' && strings.HasPrefix(tail, `\"`):
			// "C:\new\" ends with a backslash if no other quote can close it.
			if startsBlank(tail[2:]) && !strings.Contains(tail[2:], `"`) {
				return word.String() + `\`, tail[2:], true
			}
			word.WriteByte('"')
			i += len(`\"`)
		case line[i] == quote && startsBlank(tail[1:]):
			return word.String(), tail[1:], true
		default:
			word.WriteByte(line[i])
			i++
		}
	}
	return "", line, false
}

// startsBlank is true if a word ends before s.
func startsBlank(s string) bool {
	return s == "" || strings.ContainsRune(blanks, rune(s[0]))
}
