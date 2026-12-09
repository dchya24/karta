package store

import (
	"database/sql"
	"fmt"
	"strings"
)

// snippetCols adalah ekspresi FTS5 untuk cuplikan hasil dengan kata kunci
// ditandai "[...]".
const snippetSQL = `SELECT rowid, snippet(messages_fts, -1, '[', ']', '…', 12)
	FROM messages_fts WHERE messages_fts MATCH ?`

// SearchMessages mencari pesan lewat FTS5 dengan cakupan: folderID > 0 →
// satu folder; folderID 0 dan accountID > 0 → semua folder akun; keduanya 0
// → semua akun. Hasil (terbaru dulu) membawa Snippet cuplikan FTS.
func (db *DB) SearchMessages(query string, folderID, accountID int64) ([]MessageHeader, error) {
	if strings.TrimSpace(query) == "" {
		return nil, nil
	}
	ids, err := db.selectFTSRowIDs(query)
	if err != nil {
		return nil, err
	}
	snippets, err := db.selectSnippets(query)
	if err != nil {
		return nil, err
	}
	out := make([]MessageHeader, 0, len(ids))
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		hdrs, err := db.searchBatch(ids[start:end], folderID, accountID)
		if err != nil {
			return nil, err
		}
		out = append(out, hdrs...)
	}
	for i := range out {
		out[i].Snippet = snippets[int64(out[i].ID)]
	}
	sortMessageHeaders(out)
	return out, nil
}

// searchBatch mengambil header sekumpulan ID dengan filter cakupan.
func (db *DB) searchBatch(ids []int64, folderID, accountID int64) ([]MessageHeader, error) {
	ph := strings.Repeat("?,", len(ids))
	where := "id IN (" + ph[:len(ph)-1] + ")"
	args := make([]any, 0, len(ids)+1)
	for _, id := range ids {
		args = append(args, id)
	}
	switch {
	case folderID > 0:
		where += " AND folder_id=?"
		args = append(args, folderID)
	case accountID > 0:
		where += " AND folder_id IN (SELECT id FROM folders WHERE account_id=?)"
		args = append(args, accountID)
	}
	rows, err := db.Query(`SELECT `+headerCols+` FROM messages WHERE `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("cari pesan: %w", err)
	}
	defer rows.Close()
	return scanHeaders(rows)
}

// selectSnippets mengembalikan cuplikan FTS per rowid pesan.
func (db *DB) selectSnippets(query string) (map[int64]string, error) {
	rows, err := db.Query(snippetSQL, ftsQuery(query))
	if err != nil {
		return nil, fmt.Errorf("cuplikan FTS: %w", err)
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var snippet sql.NullString
		if err := rows.Scan(&id, &snippet); err != nil {
			return nil, fmt.Errorf("baca cuplikan FTS: %w", err)
		}
		out[id] = snippet.String
	}
	return out, rows.Err()
}
