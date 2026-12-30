package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	_ "modernc.org/sqlite" // the driver "sqlite"
)

// store is what the connector has to remember when it is cut: what WhatsApp
// delivered and Ahoy does not have yet, and what was sent. The keys of WhatsApp
// are in another file, of its library.
type store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS arrivals (
	seq    INTEGER PRIMARY KEY AUTOINCREMENT,
	id     TEXT NOT NULL UNIQUE,
	thread TEXT NOT NULL,
	body   BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS people (
	address TEXT PRIMARY KEY,
	id      TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS sent (
	id TEXT PRIMARY KEY,
	at INTEGER NOT NULL DEFAULT (unixepoch())
);
CREATE TABLE IF NOT EXISTS brought (
	id      TEXT PRIMARY KEY,
	chat    TEXT NOT NULL,
	sender  TEXT NOT NULL,
	message TEXT NOT NULL,
	at      INTEGER NOT NULL DEFAULT (unixepoch())
);`

// address of a database in dir. Several goroutines of the library write at once.
func databaseAt(dir, name string) string {
	return "file:" + filepath.Join(dir, name) + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_txlock=immediate"
}

func openStore(ctx context.Context, dir string) (*store, error) {
	db, err := sql.Open("sqlite", databaseAt(dir, "connector.db"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("prepare %s: %w", dir, err)
	}
	return &store{db: db}, nil
}

func (s *store) close() error { return s.db.Close() }

// arrival is a message of WhatsApp on its way to Ahoy.
type arrival struct {
	seq     int64
	Message message `json:"message"`
	// Media is the message as it came, when it has a file to download.
	Media []byte `json:"media,omitempty"`
	// Origin is where it is in WhatsApp, of one that may be reacted to.
	Origin *origin `json:"origin,omitempty"`
}

// origin is a message that someone else wrote, as WhatsApp finds it.
type origin struct {
	Chat    string `json:"chat"`
	Sender  string `json:"sender"`
	Message string `json:"message"`
}

// keep writes down an arrival. The same one again changes nothing.
func (s *store) keep(ctx context.Context, a arrival) error {
	body, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO arrivals (id, thread, body) VALUES (?,?,?) ON CONFLICT (id) DO NOTHING`, a.Message.ID, a.Message.Thread, body)
	return err
}

// waiting returns the first arrival of each conversation, the oldest before.
func (s *store) waiting(ctx context.Context) ([]arrival, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT seq, body FROM arrivals WHERE seq IN (SELECT min(seq) FROM arrivals GROUP BY thread) ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []arrival
	for rows.Next() {
		var a arrival
		var body []byte
		if err := rows.Scan(&a.seq, &body); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(body, &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *store) drop(ctx context.Context, a arrival) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM arrivals WHERE seq = ?`, a.seq)
	return err
}

// identify returns the id of who has these addresses. WhatsApp gives a person
// two, and does not always say both: the first id they had stays, because their
// thread hangs from it.
func (s *store) identify(ctx context.Context, addresses []string, otherwise string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	id := otherwise
	for _, address := range addresses {
		var known string
		err := tx.QueryRowContext(ctx, `SELECT id FROM people WHERE address = ?`, address).Scan(&known)
		if err == nil {
			id = known
			break
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	for _, address := range addresses {
		if _, err := tx.ExecContext(ctx, `INSERT INTO people (address, id) VALUES (?,?) ON CONFLICT (address) DO NOTHING`, address, id); err != nil {
			return "", err
		}
	}
	return id, tx.Commit()
}

// markBrought remembers for a month where a message of Ahoy is in WhatsApp.
func (s *store) markBrought(ctx context.Context, id string, o origin) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM brought WHERE at < unixepoch() - 30 * 86400`); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO brought (id, chat, sender, message) VALUES (?,?,?,?) ON CONFLICT (id) DO NOTHING`, id, o.Chat, o.Sender, o.Message)
	return err
}

// originOf returns where a message of Ahoy is in WhatsApp, or false when that is
// not known.
func (s *store) originOf(ctx context.Context, id string) (origin, bool, error) {
	var o origin
	err := s.db.QueryRowContext(ctx, `SELECT chat, sender, message FROM brought WHERE id = ?`, id).Scan(&o.Chat, &o.Sender, &o.Message)
	if errors.Is(err, sql.ErrNoRows) {
		return o, false, nil
	}
	return o, err == nil, err
}

func (s *store) wasSent(ctx context.Context, id string) (bool, error) {
	var there bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sent WHERE id = ?)`, id).Scan(&there)
	return there, err
}

// markSent remembers a message for a month, which is much longer than Ahoy
// gives it again or WhatsApp tells of it.
func (s *store) markSent(ctx context.Context, id string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sent WHERE at < unixepoch() - 30 * 86400`); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sent (id) VALUES (?) ON CONFLICT (id) DO NOTHING`, id)
	return err
}
