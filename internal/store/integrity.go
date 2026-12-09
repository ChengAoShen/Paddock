package store

import (
	"database/sql"
	"fmt"

	"paddock/internal/config"
)

// The move of Paddock's home (internal/config) checks each database it
// copied with this: config itself cannot hold the driver, since the app's
// browser build imports it.
func init() {
	config.Integrity = func(path string) error {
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
