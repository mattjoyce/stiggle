package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/mattjoyce/stiggle/internal/state"
)

// contents is what the file contains of one tab, in a form that can be
// compared. The identification numbers of log lines only increase, so the
// first and the last one tell which lines are there. Both are 0 for no lines.
type contents struct {
	registers           map[string]registerRow
	sources             map[string]sourceRow
	firstLine, lastLine uint64
}

type registerRow struct {
	order   uint64
	size    state.Size
	source  string
	updated int64
	value   state.Value // This also gives the type.
}

type sourceRow struct {
	lastSeen int64
	ended    bool
}

func contentsOf(tab state.Tab) contents {
	c := contents{
		registers: make(map[string]registerRow, len(tab.Registers)),
		sources:   make(map[string]sourceRow, len(tab.Sources)),
	}
	for _, r := range tab.Registers {
		c.registers[r.Name] = registerRow{r.Order, r.Size, r.Source, r.Updated.UnixMilli(), r.Value}
	}
	for _, s := range tab.Sources {
		c.sources[s.Name] = sourceRow{s.LastSeen.UnixMilli(), s.Ended}
	}
	if n := len(tab.Log); n > 0 {
		c.firstLine, c.lastLine = tab.Log[0].ID, tab.Log[n-1].ID
	}
	return c
}

// Save makes the file contain these tabs, in one transaction. After an error
// it is not certain what the file contains: a commit can fail and be complete.
// Thus the next call starts again with a new connection.
func (s *Store) Save(ctx context.Context, tabs []state.Tab) error {
	if s.saved == nil {
		if _, err := s.connect(ctx, false); err != nil {
			return explain(s.path, err)
		}
	}
	if err := s.save(ctx, tabs); err != nil {
		return explain(s.path, errors.Join(err, s.Close()))
	}
	return nil
}

func (s *Store) save(ctx context.Context, tabs []state.Tab) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // It does nothing after Commit.
	w := &writer{ctx: ctx, tx: tx}
	next := make(map[string]contents, len(tabs))
	for _, tab := range tabs {
		now := contentsOf(tab)
		next[tab.Name] = now
		old, exists := s.saved[tab.Name]
		if !exists {
			w.do("INSERT INTO tabs (name) VALUES (?)", tab.Name)
		}
		w.registers(tab, old, now)
		w.sources(tab.Name, old, now)
		w.log(tab, old, now)
	}
	for name := range s.saved {
		if _, exists := next[name]; !exists {
			w.do("DELETE FROM registers WHERE tab = ?", name)
			w.do("DELETE FROM sources WHERE tab = ?", name)
			w.do("DELETE FROM log WHERE tab = ?", name)
			w.do("DELETE FROM tabs WHERE name = ?", name)
		}
	}
	if w.err != nil {
		return w.err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.saved = next
	return nil
}

// writer does statements until the first error.
type writer struct {
	ctx context.Context
	tx  *sql.Tx
	err error
}

func (w *writer) do(query string, args ...any) {
	if w.err == nil {
		_, w.err = w.tx.ExecContext(w.ctx, query, args...)
	}
}

func (w *writer) registers(tab state.Tab, old, now contents) {
	for name := range old.registers {
		if _, exists := now.registers[name]; !exists {
			w.do("DELETE FROM registers WHERE tab = ? AND name = ?", tab.Name, name)
		}
	}
	for _, r := range tab.Registers {
		row := now.registers[r.Name]
		if before, exists := old.registers[r.Name]; exists && before == row {
			continue
		}
		value, err := json.Marshal(r.Value)
		if err != nil {
			w.err = err
			return
		}
		w.do(`INSERT OR REPLACE INTO registers (tab, name, position, type, size, source, updated, value)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			tab.Name, r.Name, r.Order, r.Type, string(r.Size), r.Source, row.updated, string(value))
	}
}

func (w *writer) sources(tabName string, old, now contents) {
	// A source is never removed alone, but its tab can be removed and made
	// again between two calls.
	for name := range old.sources {
		if _, exists := now.sources[name]; !exists {
			w.do("DELETE FROM sources WHERE tab = ? AND name = ?", tabName, name)
		}
	}
	for name, row := range now.sources {
		if before, exists := old.sources[name]; !exists || before != row {
			w.do("INSERT OR REPLACE INTO sources (tab, name, last_seen, ended) VALUES (?, ?, ?, ?)",
				tabName, name, row.lastSeen, row.ended)
		}
	}
}

func (w *writer) log(tab state.Tab, old, now contents) {
	switch {
	case old.lastLine == 0: // There is nothing to remove.
	case now.lastLine == 0:
		w.do("DELETE FROM log WHERE tab = ?", tab.Name)
	case now.firstLine > old.firstLine:
		w.do("DELETE FROM log WHERE tab = ? AND id < ?", tab.Name, now.firstLine)
	}
	for _, line := range tab.Log {
		if line.ID > old.lastLine {
			w.do("INSERT INTO log (tab, id, time, source, level, text) VALUES (?, ?, ?, ?, ?, ?)",
				tab.Name, line.ID, line.Time.UnixMilli(), line.Source, line.Level, line.Text)
		}
	}
}
