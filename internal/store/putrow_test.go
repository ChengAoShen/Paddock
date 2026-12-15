package store

// putRow writes a session row as it is (a test's fixture).
func putRow(db *Store, x Session) error {
	_, err := db.UpdateSession(x.ID, func(s *Session) { *s = x })
	return err
}
