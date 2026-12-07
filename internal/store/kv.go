package store

import (
	"database/sql"
	"errors"
)

// Small documents the layers above keep by key in the kv table (the team
// layer's split lines and split-suggestion cache). Keys are namespaced by
// prefix ("split/..."); "secret" is the store's own.

// GetKV reads a value; ErrNotFound when the key is not set.
func (s *Store) GetKV(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM kv WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// PutKV sets a value.
func (s *Store) PutKV(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO kv(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// DeleteKV removes a key (no error when it is not set).
func (s *Store) DeleteKV(key string) error {
	_, err := s.db.Exec(`DELETE FROM kv WHERE key=?`, key)
	return err
}

// KVPrefix lists the keys starting with prefix and their values, in key
// order.
func (s *Store) KVPrefix(prefix string) ([][2]string, error) {
	rows, err := s.db.Query(`SELECT key, value FROM kv WHERE key >= ? AND key < ? ORDER BY key`, prefix, prefix+"\U0010FFFF")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out [][2]string
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out = append(out, [2]string{k, v})
	}
	return out, rows.Err()
}
