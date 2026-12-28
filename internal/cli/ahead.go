package cli

import (
	"io"
	"sync"
)

// aheadLimit is much more than a loop writes in the time that ahead is for.
const aheadLimit = 4 << 20

// ahead reads the input of a writer before pipe is ready for it. Only a writer
// that fills it waits, and only until pipe is ready.
type ahead struct {
	mu      sync.Mutex
	changed *sync.Cond
	data    []byte
	err     error // It comes after the data.
}

func readAhead(in io.Reader) *ahead {
	a := &ahead{}
	a.changed = sync.NewCond(&a.mu)
	go func() {
		part := make([]byte, 32*1024)
		for {
			n, err := in.Read(part)
			if a.put(part[:n], err); err != nil {
				return
			}
		}
	}()
	return a
}

func (a *ahead) put(part []byte, err error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for len(a.data) >= aheadLimit {
		a.changed.Wait()
	}
	a.data, a.err = append(a.data, part...), err
	a.changed.Broadcast()
}

func (a *ahead) Read(p []byte) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for len(a.data) == 0 && a.err == nil {
		a.changed.Wait()
	}
	if len(a.data) == 0 {
		return 0, a.err
	}
	n := copy(p, a.data)
	a.data = a.data[n:]
	a.changed.Broadcast()
	return n, nil
}
