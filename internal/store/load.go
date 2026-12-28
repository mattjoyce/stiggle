package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/mattjoyce/stiggle/internal/state"
)

// load reads all tabs. A row whose tab does not exist is a fault.
func load(ctx context.Context, tx *sql.Tx) ([]state.Tab, error) {
	var tabs []state.Tab
	index := map[string]int{}
	err := each(ctx, tx, "SELECT name FROM tabs ORDER BY name", func(rows *sql.Rows) error {
		var tab state.Tab
		if err := rows.Scan(&tab.Name); err != nil {
			return err
		}
		index[tab.Name] = len(tabs)
		tabs = append(tabs, tab)
		return nil
	})
	if err != nil {
		return nil, err
	}
	find := func(name string) (*state.Tab, error) {
		if i, ok := index[name]; ok {
			return &tabs[i], nil
		}
		return nil, fmt.Errorf("it contains data of tab %q, but not the tab", name)
	}
	for _, read := range []func(context.Context, *sql.Tx, finder) error{loadRegisters, loadSources, loadLog} {
		if err := read(ctx, tx, find); err != nil {
			return nil, err
		}
	}
	return tabs, nil
}

type finder func(tabName string) (*state.Tab, error)

func loadRegisters(ctx context.Context, tx *sql.Tx, find finder) error {
	const query = "SELECT tab, name, position, type, size, source, updated, value FROM registers ORDER BY tab, position"
	return each(ctx, tx, query, func(rows *sql.Rows) error {
		var tabName string
		var r state.Register
		var updated int64
		var value []byte
		err := rows.Scan(&tabName, &r.Name, &r.Order, &r.Type, &r.Size, &r.Source, &updated, &value)
		if err != nil {
			return err
		}
		r.Updated = time.UnixMilli(updated).UTC()
		if r.Value, err = state.ParseValue(r.Type, value); err != nil {
			return fmt.Errorf("register %q in tab %q: %w", r.Name, tabName, err)
		}
		tab, err := find(tabName)
		if err != nil {
			return err
		}
		tab.Registers = append(tab.Registers, r)
		return nil
	})
}

func loadSources(ctx context.Context, tx *sql.Tx, find finder) error {
	const query = "SELECT tab, name, last_seen, ended FROM sources ORDER BY tab, name"
	return each(ctx, tx, query, func(rows *sql.Rows) error {
		var tabName string
		var s state.Source
		var lastSeen int64
		if err := rows.Scan(&tabName, &s.Name, &lastSeen, &s.Ended); err != nil {
			return err
		}
		s.LastSeen = time.UnixMilli(lastSeen).UTC()
		tab, err := find(tabName)
		if err != nil {
			return err
		}
		tab.Sources = append(tab.Sources, s)
		return nil
	})
}

func loadLog(ctx context.Context, tx *sql.Tx, find finder) error {
	const query = "SELECT tab, id, time, source, level, text FROM log ORDER BY tab, id"
	return each(ctx, tx, query, func(rows *sql.Rows) error {
		var tabName string
		var line state.LogLine
		var at int64
		if err := rows.Scan(&tabName, &line.ID, &at, &line.Source, &line.Level, &line.Text); err != nil {
			return err
		}
		line.Time = time.UnixMilli(at).UTC()
		tab, err := find(tabName)
		if err != nil {
			return err
		}
		tab.Log = append(tab.Log, line)
		return nil
	})
}

func each(ctx context.Context, tx *sql.Tx, query string, read func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }() // rows.Err gives the fault.
	for rows.Next() {
		if err := read(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
