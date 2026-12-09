package store

import "fmt"

// SetFlagged menyimpan status bintang (\Flagged) satu pesan.
func (db *DB) SetFlagged(id int64, flagged bool) error {
	if _, err := db.Exec(`UPDATE messages SET flagged=? WHERE id=?`,
		boolInt(flagged), id); err != nil {
		return fmt.Errorf("tandai bintang pesan %d: %w", id, err)
	}
	return nil
}
