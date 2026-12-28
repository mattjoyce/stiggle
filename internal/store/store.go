// Package store keeps the tabs in one SQLite file, so that they are there
// after a restart (SPEC.md section 12, Storage). No other package knows about
// the database.
//
// Save compares the tabs with what the file contains and writes only the
// difference. Thus nothing must be recorded about a change or a failure: the
// next Save writes all that is missing.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"modernc.org/sqlite" // The driver. It needs no C compiler.

	"github.com/mattjoyce/stiggle/internal/state"
)

const (
	// applicationID marks the file as ours. It is "Stgl" in ASCII.
	applicationID = 0x5374676c
	// schemaVersion increases when an older program cannot read the file.
	schemaVersion = 1
)

// The columns "updated", "last_seen" and "time" are in milliseconds since 1970.
// The column "value" is the JSON object of SPEC.md section 8.3.
const schema = `
CREATE TABLE tabs (
	name TEXT PRIMARY KEY
) STRICT, WITHOUT ROWID;
CREATE TABLE registers (
	tab TEXT NOT NULL, name TEXT NOT NULL, position INTEGER NOT NULL, type TEXT NOT NULL,
	size TEXT NOT NULL, source TEXT NOT NULL, updated INTEGER NOT NULL, value TEXT NOT NULL,
	PRIMARY KEY (tab, name)
) STRICT, WITHOUT ROWID;
CREATE TABLE sources (
	tab TEXT NOT NULL, name TEXT NOT NULL, last_seen INTEGER NOT NULL, ended INTEGER NOT NULL,
	PRIMARY KEY (tab, name)
) STRICT, WITHOUT ROWID;
CREATE TABLE log (
	tab TEXT NOT NULL, id INTEGER NOT NULL, time INTEGER NOT NULL, source TEXT NOT NULL,
	level TEXT NOT NULL, text TEXT NOT NULL,
	PRIMARY KEY (tab, id)
) STRICT, WITHOUT ROWID;
`

// Store is an open database file. One goroutine at a time uses it.
type Store struct {
	path  string
	db    *sql.DB
	saved map[string]contents // What the file contains.
}

// Open opens the file, or makes it, and gives the tabs that it contains. The
// file stays locked until Close, because two servers would each remove what
// the other one stores.
//
// It refuses a file that it cannot read and write, and it does not change a
// file that is not from Stiggle.
func Open(ctx context.Context, path string) (*Store, []state.Tab, error) {
	db, err := sql.Open("sqlite", source(path))
	if err != nil {
		return nil, nil, explain(path, err)
	}
	// The lock belongs to the connection, so there is one and it stays open.
	db.SetMaxOpenConns(1)
	tabs, err := prepare(ctx, db)
	if err != nil {
		return nil, nil, errors.Join(explain(path, err), db.Close())
	}
	saved := make(map[string]contents, len(tabs))
	for _, tab := range tabs {
		saved[tab.Name] = contentsOf(tab)
	}
	return &Store{path: path, db: db, saved: saved}, tabs, nil
}

// Close releases the file.
func (s *Store) Close() error { return s.db.Close() }

// source makes the URI of a file. A path can contain the characters ? # and %.
// Each new connection gets the settings:
//   - The lock is held until the connection closes.
//   - Each transaction is on the disk before it is complete. Without this, a
//     power failure can remove more than the last one.
func source(path string) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // C:/directory/file
	}
	settings := url.Values{"_pragma": {"locking_mode(EXCLUSIVE)", "busy_timeout(1000)", "synchronous(FULL)"}}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: settings.Encode()}).String()
}

// prepare makes the file ready for writes and reads its contents.
func prepare(ctx context.Context, db *sql.DB) ([]state.Tab, error) {
	if err := check(ctx, db); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() // It does nothing after Commit.
	fresh, err := empty(ctx, tx)
	if err != nil {
		return nil, err
	}
	if fresh {
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return nil, err
		}
	}
	// For an existing file this changes nothing, but it shows a file that
	// cannot be written now and not at the first update.
	marks := fmt.Sprintf("PRAGMA application_id = %d; PRAGMA user_version = %d", applicationID, schemaVersion)
	if _, err := tx.ExecContext(ctx, marks); err != nil {
		return nil, err
	}
	tabs, err := load(ctx, tx)
	if err != nil {
		return nil, err
	}
	return tabs, tx.Commit()
}

var (
	errNotOurs = errors.New("it is a database of a different program; give the path of another file with --db")
	errNewer   = errors.New("it is from a newer version of Stiggle; use that version, or give the path of another file with --db")
)

// check only reads, so that the file of a different program does not change.
func check(ctx context.Context, db *sql.DB) error {
	var id, version int
	if err := db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&id); err != nil {
		return err
	}
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if id == applicationID {
		if version > schemaVersion {
			return errNewer
		}
		return nil
	}
	if fresh, err := empty(ctx, db); err != nil {
		return err
	} else if id != 0 || version != 0 || !fresh {
		return errNotOurs
	}
	return nil
}

type rower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func empty(ctx context.Context, db rower) (bool, error) {
	var tables int
	err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&tables)
	return tables == 0, err
}

// explain adds the path and what the user can do.
func explain(path string, err error) error {
	advice := "correct the file, or give the path of another file with --db"
	var fault *sqlite.Error
	switch {
	case errors.Is(err, errNotOurs), errors.Is(err, errNewer):
		return fmt.Errorf("cannot use the database %q: %w", path, err)
	case errors.As(err, &fault):
		switch fault.Code() & 0xff { // The other bits give details.
		case 5: // SQLITE_BUSY
			advice = "a different program uses it: stop that program, or give the path of another file with --db"
		case 8, 14: // SQLITE_READONLY, SQLITE_CANTOPEN
			advice = "make sure that its directory exists and that you can write in it, or give the path of another file with --db"
		case 10, 13: // SQLITE_IOERR, SQLITE_FULL
			advice = "make sure that its disk is connected and has free space"
		case 11, 26: // SQLITE_CORRUPT, SQLITE_NOTADB
			advice = "it is damaged or it is not a database: move it away to start with an empty one, or give the path of another file with --db"
		}
	}
	return fmt.Errorf("cannot use the database %q (%s): %w", path, advice, err)
}
