// Package store keeps the tabs in one SQLite file, so that they are there
// after a restart (SPEC.md section 12, Storage). No other package knows about
// the database.
//
// Save compares the tabs with what the file contains and writes only the
// difference. Thus nothing must be recorded about a change. After a fault, the
// next Save opens the file again and reads what it really contains.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"modernc.org/sqlite" // The driver. It needs no C compiler.

	"github.com/mattjoyce/stiggle/internal/state"
)

const (
	// applicationID marks the file as ours. It is "Stgl" in ASCII.
	applicationID = 0x5374676c
	// schemaVersion increases when an older program must not use the file.
	// Version 1 had no token, so its program takes a file and does not show it.
	schemaVersion = 2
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

// The table owner has one row: the token of the server that opened the file last.
// It is not in the schema, because a file of version 1 does not have it.
const claimFile = `
CREATE TABLE IF NOT EXISTS owner (token TEXT NOT NULL) STRICT;
DELETE FROM owner;
INSERT INTO owner (token) VALUES (?);
`

// Store is a database file. One goroutine at a time uses it.
type Store struct {
	path string
	// token is different for each Open. After a fault the lock was free for a
	// moment. If the file has another token then, another server wrote to it.
	token string
	db    *sql.DB
	conn  *sql.Conn // The lock belongs to it, so all work uses this one.
	// saved is what the file contains. It is nil when that is not certain.
	saved map[string]contents
}

// Open opens the file, or makes it, and gives the tabs that it contains. The
// file stays locked until Close, because two servers would each remove what
// the other one stores.
//
// It refuses a file that it cannot read and write, and it does not change a
// file that is not from Stiggle.
func Open(ctx context.Context, path string) (*Store, []state.Tab, error) {
	s := &Store{path: path, token: rand.Text()}
	tabs, err := s.connect(ctx, true)
	if err != nil {
		return nil, nil, explain(path, err)
	}
	return s, tabs, nil
}

// Close releases the file.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	err := errors.Join(s.conn.Close(), s.db.Close())
	s.db, s.conn, s.saved = nil, nil, nil
	return err
}

func (s *Store) connect(ctx context.Context, claim bool) ([]state.Tab, error) {
	if err := s.check(ctx, claim); err != nil {
		return nil, err
	}
	// The lock is held until the connection closes. Each transaction is on the
	// disk before it is complete: without this, a power failure can remove more
	// than the last one.
	db, err := sql.Open("sqlite", source(s.path, url.Values{
		"_pragma": {"locking_mode(EXCLUSIVE)", "busy_timeout(1000)", "synchronous(FULL)", "journal_mode(WAL)"},
	}))
	if err != nil {
		return nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	tabs, err := s.begin(ctx, conn, claim)
	if err != nil {
		return nil, errors.Join(err, conn.Close(), db.Close())
	}
	s.db, s.conn = db, conn
	s.saved = make(map[string]contents, len(tabs))
	for _, tab := range tabs {
		s.saved[tab.Name] = contentsOf(tab)
	}
	return tabs, nil
}

// source makes the URI of a file. A path can contain the characters ? # and %.
func source(path string, settings url.Values) string {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path // C:/directory/file
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: settings.Encode()}).String()
}

// check refuses a file that we cannot use before we open it for writes, because
// that can already change it: SQLite then moves the contents of a -wal file that
// was left into the file. A connection that only reads sees these contents and
// changes neither. SQLite can leave an empty -wal and a -shm file, which contain
// no data.
func (s *Store) check(ctx context.Context, claim bool) (err error) {
	info, err := os.Stat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil // SQLite makes it.
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errNotAFile // To open a pipe can take forever.
	}
	db, err := sql.Open("sqlite", source(s.path, url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(1000)"}}))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, err = s.inspect(ctx, tx, claim)
	return err
}

// inspect tells if we can use the file, and if it is empty. Without claim, the
// file must also still have our token.
func (s *Store) inspect(ctx context.Context, tx *sql.Tx, claim bool) (empty bool, err error) {
	var id, version, tables int
	for query, value := range map[string]*int{
		"PRAGMA application_id":              &id, // A table can hide the function pragma_application_id.
		"PRAGMA user_version":                &version,
		"SELECT count(*) FROM sqlite_schema": &tables,
	} {
		if err := tx.QueryRowContext(ctx, query).Scan(value); err != nil {
			return false, err
		}
	}
	switch {
	case id == 0 && version == 0 && tables == 0: // It is new, or somebody removed the file.
		return true, nil
	case id != applicationID:
		return false, errNotOurs
	case version > schemaVersion:
		return false, errNewer
	case claim:
		return false, nil
	case version < schemaVersion: // An older program made it, and it perhaps has no tokens.
		return false, errTaken
	}
	var owned bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM owner WHERE token = ?)", s.token).Scan(&owned); err != nil {
		return false, err
	}
	if !owned {
		return false, errTaken
	}
	return false, nil
}

// begin makes the file ours and reads it, or, after a fault, makes sure that it
// is still ours. claim says which.
func (s *Store) begin(ctx context.Context, conn *sql.Conn, claim bool) ([]state.Tab, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }() // It does nothing after Commit.
	// The file can be different from what check saw. Now nobody else can change it.
	empty, err := s.inspect(ctx, tx, claim)
	if err != nil {
		return nil, err
	}
	if empty {
		if _, err := tx.ExecContext(ctx, schema); err != nil {
			return nil, err
		}
	}
	if empty || claim {
		// This also shows a file that cannot be written now, and not at the
		// first update.
		marks := fmt.Sprintf("PRAGMA application_id = %d; PRAGMA user_version = %d;", applicationID, schemaVersion)
		if _, err := tx.ExecContext(ctx, marks+claimFile, s.token); err != nil {
			return nil, err
		}
	}
	tabs, err := load(ctx, tx)
	if err != nil {
		return nil, err
	}
	return tabs, tx.Commit()
}

var (
	errNotAFile = errors.New("it is not a file; give the path of a file with --db")
	errTaken    = errors.New("another Stiggle server used it while this one could not, so this one does not write to it; " +
		"start this server again to continue with the data in the file, or give each server its own file with --db")
	errNotOurs = errors.New("it is a database of a different program; give the path of another file with --db")
	errNewer   = errors.New("it is from a newer version of Stiggle; use that version, or give the path of another file with --db")
)

// explain adds the path and what the user can do.
func explain(path string, err error) error {
	advice := "correct the file, or give the path of another file with --db"
	var fault *sqlite.Error
	switch {
	case errors.Is(err, errNotOurs), errors.Is(err, errNewer), errors.Is(err, errTaken), errors.Is(err, errNotAFile):
		return fmt.Errorf("cannot use the database %q: %w", path, err)
	case errors.As(err, &fault):
		switch fault.Code() & 0xff { // The other bits give details.
		case 5: // SQLITE_BUSY
			advice = "a different program uses it: stop that program, or give the path of another file with --db"
		case 8, 14: // SQLITE_READONLY, SQLITE_CANTOPEN
			advice = "make sure that its directory exists and that you can write in it, or give the path of another file with --db"
		case 10, 13: // SQLITE_IOERR, SQLITE_FULL
			advice = "make sure that you can write the file, and that its disk is connected and has free space"
		case 11, 26: // SQLITE_CORRUPT, SQLITE_NOTADB
			advice = "it is damaged or it is not a database: move it away to start with an empty one, or give the path of another file with --db"
		}
	}
	return fmt.Errorf("cannot use the database %q (%s): %w", path, advice, err)
}
