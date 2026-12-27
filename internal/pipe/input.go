package pipe

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/mattjoyce/stiggle/internal/update"
)

const lineLimit = 64 * 1024

type queued struct {
	command update.Command
	at      time.Time
}

type input struct {
	lines chan queued
	done  chan struct{}

	// The reader publishes these fields by closing done.
	finished time.Time
	full     int
	long     int
	bad      int
	firstBad string
	readErr  error
}

func newInput() *input {
	return &input{lines: make(chan queued, queueLimit), done: make(chan struct{})}
}

func (in *input) read(ctx context.Context, r io.Reader, parse func(string) (update.Command, error)) {
	defer func() {
		in.finished = time.Now()
		close(in.done)
		close(in.lines)
	}()
	reader := bufio.NewReaderSize(r, lineLimit+2)
	line := 1
	long := false
	for ctx.Err() == nil {
		part, err := reader.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			long = true
			continue
		}
		if bytes.HasSuffix(part, []byte("\n")) {
			part = bytes.TrimSuffix(part[:len(part)-1], []byte("\r"))
		}
		switch {
		case long || len(part) > lineLimit:
			in.long++
		case len(bytes.TrimSpace(part)) != 0:
			in.parse(line, string(part), parse)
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

func (in *input) parse(line int, text string, parse func(string) (update.Command, error)) {
	cmd, err := parse(text)
	if err != nil {
		in.bad++
		if in.bad == 1 {
			in.firstBad = fmt.Sprintf("Pipe line %d: %v", line, err)
		}
		return
	}
	select {
	case in.lines <- queued{cmd, time.Now()}:
	default:
		in.full++
	}
}

func (in *input) warnings() []string {
	var messages []string
	if in.firstBad != "" {
		messages = append(messages, in.firstBad)
	}
	if in.bad > 1 {
		messages = append(messages, fmt.Sprintf("Pipe skipped %d more lines with parse errors.", in.bad-1))
	}
	if in.long != 0 {
		messages = append(messages, fmt.Sprintf("Pipe discarded lines longer than %d bytes (%d discarded).", lineLimit, in.long))
	}
	if in.readErr != nil {
		messages = append(messages, fmt.Sprintf("Pipe could not read its input: %v", in.readErr))
	}
	return messages
}
