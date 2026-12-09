package config

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// The tests check copied databases as the product does (internal/store
// sets the same function there).
func init() {
	Integrity = func(path string) error {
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
}
