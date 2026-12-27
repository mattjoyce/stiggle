package pipe

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/mattjoyce/stiggle/internal/update"
)

// lineLimit is the maximum length of a request body, so a longer line could not
// be sent.
const lineLimit = 64 * 1024

// input reads the lines of the writer. Only its goroutine uses the other fields
// until it closes commands.
type input struct {
	commands chan update.Command

	long     int
	bad      int
	firstBad string
	readErr  error
}

func (in *input) read(ctx context.Context, r io.Reader, parse func(string) (update.Command, error)) {
	defer close(in.commands)
	defer func() {
		// A fault must not stop the writer, so the rest of the input is read.
		if fault := recover(); fault != nil {
			in.readErr = fmt.Errorf("internal error: %.200v", fault)
			_, _ = io.Copy(io.Discard, r)
		}
	}()
	reader := bufio.NewReaderSize(r, lineLimit+2)
	line := 1
	long := false
	for {
		part, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = true
			continue
		}
		part = bytes.TrimSuffix(bytes.TrimSuffix(part, []byte("\n")), []byte("\r"))
		switch {
		case long || len(part) > lineLimit:
			in.long++
		case len(bytes.TrimSpace(part)) != 0:
			cmd, parseErr := parse(string(part))
			if parseErr == nil && err != nil && cmd.Verb == update.Remove {
				// The writer was perhaps stopped in the middle of a name.
				parseErr = errors.New("rm on the last line needs a line end. Nothing was removed")
			}
			if parseErr != nil {
				in.bad++
				if in.bad == 1 {
					in.firstBad = fmt.Sprintf("pipe line %d: %v", line, parseErr)
				}
				break
			}
			// The engine never waits for the server, so this is quick.
			select {
			case in.commands <- cmd:
			case <-ctx.Done():
				return
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				in.readErr = err
			}
			return
		}
		line++
		long = false
	}
}

func (in *input) warnings() []string {
	var messages []string
	if in.bad > 0 {
		messages = append(messages, in.firstBad)
	}
	if in.bad > 1 {
		messages = append(messages, fmt.Sprintf("pipe ignored %d more lines with a mistake", in.bad-1))
	}
	if in.long > 0 {
		messages = append(messages, fmt.Sprintf("pipe discarded %d lines longer than %d bytes", in.long, lineLimit))
	}
	if in.readErr != nil {
		messages = append(messages, fmt.Sprintf("pipe could not read its input: %v", in.readErr))
	}
	return messages
}
