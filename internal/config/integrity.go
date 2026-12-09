//go:build !js

package config

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite" // the integrity check of a copied database
)

// integrity checks a copied database (the move across filesystems).
func integrity(path string) error {
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		return err
	}
	defer db.Close()
	var res string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&res); err != nil {
		return err
	}
	if res != "ok" {
		return fmt.Errorf("integrity check: %s", res)
	}
	return nil
}
