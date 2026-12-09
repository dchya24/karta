package store

import (
	"strings"
	"testing"
)

// seedSearchAccounts menyiapkan 2 akun dengan folder Inbox/Sent masing-masing
// dan satu pesan berisi kata kunci "penawaran" per folder.
func seedSearchAccounts(t *testing.T) (*DB, []int64) {
	t.Helper()
	db := openTestDB(t)
	var folderIDs []int64
	for i, addr := range []string{"a@contoh.id", "b@contoh.id"} {
		accID, err := db.AddAccount(addr, "imap", 993, true, "smtp", 465, true, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, role := range []string{"inbox", "sent"} {
			fid, err := db.EnsureFolder(accID, strings.ToUpper(role), role)
			if err != nil {
				t.Fatal(err)
			}
			folderIDs = append(folderIDs, fid)
			uid := i*10 + 1
			if role == "sent" {
				uid++
			}
			if _, err := db.UpsertMessage(&MessageHeader{
				FolderID: int(fid), UID: uid, Subject: role + " " + addr,
				SenderAddr: addr, Date: "2026-11-17T01:00:00Z",
			}, &MessageBody{PlainText: "harga penawaran khusus untuk " + addr}); err != nil {
				t.Fatal(err)
			}
		}
	}
	return db, folderIDs
}

// TestSearchMessagesScope: cakupan folder/akun/semua menghasilkan himpunan
// pesan yang tepat, terbaru dulu, dengan cuplikan FTS berisi kata kunci.
func TestSearchMessagesScope(t *testing.T) {
	db, folders := seedSearchAccounts(t)
	// folders: a/inbox, a/sent, b/inbox, b/sent

	inFolder, err := db.SearchMessages("penawaran", folders[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(inFolder) != 1 || inFolder[0].FolderID != int(folders[0]) {
		t.Fatalf("cakupan folder = %+v, mau 1 pesan di folder %d", inFolder, folders[0])
	}
	if !strings.Contains(inFolder[0].Snippet, "penawaran") {
		t.Fatalf("snippet %q tidak mengandung kata kunci", inFolder[0].Snippet)
	}

	accA := db.accounts(t)
	inAccount, err := db.SearchMessages("penawaran", 0, accA[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(inAccount) != 2 {
		t.Fatalf("cakupan akun = %d pesan, mau 2", len(inAccount))
	}
	for _, m := range inAccount {
		if m.FolderID != int(folders[0]) && m.FolderID != int(folders[1]) {
			t.Fatalf("pesan folder %d bukan milik akun pertama", m.FolderID)
		}
	}

	all, err := db.SearchMessages("penawaran", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 {
		t.Fatalf("cakupan semua = %d pesan, mau 4", len(all))
	}

	// Query tanpa hasil dan query kosong.
	if none, _ := db.SearchMessages("tidakada", 0, 0); len(none) != 0 {
		t.Fatalf("hasil harus kosong: %+v", none)
	}
	if empty, err := db.SearchMessages("   ", 0, 0); err != nil || len(empty) != 0 {
		t.Fatalf("query kosong harus kosong tanpa error: %v %+v", err, empty)
	}
}

// accounts mengembalikan ID akun terurut email (helper test).
func (db *DB) accounts(t *testing.T) []int64 {
	t.Helper()
	rows, err := db.ListAccounts()
	if err != nil {
		t.Fatal(err)
	}
	out := make([]int64, 0, len(rows))
	for _, a := range rows {
		out = append(out, int64(a.ID))
	}
	return out
}

// TestSetFlaggedAndDraftCached memastikan flag bintang/draft tersimpan lokal
// dan ikut diperbarui oleh UpsertMessage (server adalah sumber kebenaran).
func TestSetFlaggedAndDraftCached(t *testing.T) {
	db := openTestDB(t)
	accID, _ := db.AddAccount("a@contoh.id", "imap", 993, true, "smtp", 465, true, "")
	fid, _ := db.EnsureFolder(accID, "Drafts", "drafts")
	m := MessageHeader{FolderID: int(fid), UID: 7, Subject: "draf",
		Date: "2026-11-17T01:00:00Z"}
	id, err := db.UpsertMessage(&m, &MessageBody{PlainText: "isi"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.SetFlagged(id, true); err != nil {
		t.Fatal(err)
	}
	h, _, err := db.GetMessage(id)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Flagged {
		t.Fatal("pesan harus berbintang setelah SetFlagged")
	}

	// Upsert ulang dari server (tanpa flag) mengosongkan cache bintang.
	if _, err := db.UpsertMessage(&m, nil); err != nil {
		t.Fatal(err)
	}
	if h, _, _ = db.GetMessage(id); h.Flagged {
		t.Fatal("UpsertMessage harus mengikuti flag server")
	}

	// Draft ikut tersimpan dan terlihat di daftar folder.
	m.Draft = true
	if _, err := db.UpsertMessage(&m, nil); err != nil {
		t.Fatal(err)
	}
	list, err := db.ListMessages(fid, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !list[0].Draft {
		t.Fatalf("daftar pesan = %+v, mau 1 pesan draft", list)
	}
}
