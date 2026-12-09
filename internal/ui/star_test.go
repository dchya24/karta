package ui

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"karta/internal/app"
	"karta/internal/store"
)

// TestStarShortcut: S menandai pesan terpilih berbintang (lokal dulu), bintang
// tampil di daftar dan tombol reading pane berganti jadi "Hapus bintang".
func TestStarShortcut(t *testing.T) {
	st, tt := newBulkState(t)

	tt.Key(0, ui.KeyS)
	tt.Frame()
	if !st.msgs[0].Starred {
		t.Fatalf("pesan pertama harus berbintang: %+v", st.msgs[0])
	}
	if !tt.HasText("★") {
		t.Fatal("penanda bintang tidak tampil di daftar")
	}
	if !tt.HasText("Hapus bintang") {
		t.Fatal("tombol reading pane harus jadi Hapus bintang")
	}

	// S lagi membatalkan bintang.
	tt.Key(0, ui.KeyS)
	tt.Frame()
	if st.msgs[0].Starred {
		t.Fatal("bintang harus hilang setelah S kedua")
	}
}

// TestSearchScopeAndSnippet: pencarian FTS memakai cakupan terpilih dan
// menampilkan cuplikan hasil; ganti cakupan memuat ulang daftar.
func TestSearchScopeAndSnippet(t *testing.T) {
	st, tt := newBulkState(t)

	st.query = "laporan"
	st.reloadMessages()
	tt.Frame()
	if len(st.msgs) != 1 || !strings.Contains(strings.ToLower(st.msgs[0].Snippet), "laporan") {
		t.Fatalf("hasil cari = %+v, mau 1 pesan dengan cuplikan", st.msgs)
	}
	if !tt.HasText("[Laporan]") {
		t.Fatal("cuplikan dengan penanda kata kunci tidak tampil")
	}

	// Cakupan akun tetap menemukan pesan yang sama (satu akun di test).
	st.searchScope = "Akun"
	st.reloadMessages()
	if len(st.msgs) != 1 {
		t.Fatalf("cakupan akun = %d hasil, mau 1", len(st.msgs))
	}

	// Query tanpa hasil mengosongkan daftar.
	st.query = "tidakada"
	st.reloadMessages()
	if len(st.msgs) != 0 {
		t.Fatalf("hasil harus kosong: %+v", st.msgs)
	}
}

// TestEditDraftOpensComposer: pesan draft di folder Drafts bisa dibuka ulang
// di composer dengan tujuan/subjek/isi terisi dan DraftID terpasang, sehingga
// simpan/kirim menggantikan draft lama.
func TestEditDraftOpensComposer(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	svc := app.New(db)
	svc.SetKeyringForTesting(app.NewFakeKeyring())
	accID, err := db.AddAccount("a@contoh.id", "imap", 993, true, "smtp", 465, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.EnsureFolder(accID, "INBOX", "inbox"); err != nil {
		t.Fatal(err)
	}
	drafts, err := db.EnsureFolder(accID, "Drafts", "drafts")
	if err != nil {
		t.Fatal(err)
	}
	id, err := db.UpsertMessage(&store.MessageHeader{
		FolderID: int(drafts), UID: 40, Subject: "draf tersimpan",
		Recipients: "dia@contoh.id", Cc: "cc@contoh.id", Draft: true,
		Date: "2026-11-17T03:00:00Z",
	}, &store.MessageBody{PlainText: "isi draf tersimpan"})
	if err != nil {
		t.Fatal(err)
	}

	st := &state{svc: svc, fetching: map[int]bool{}, fetchErr: map[int]string{},
		searchScope: "Folder"}
	st.folder, st.folderSel = int(drafts), sectionKey(app.Folder{AccountID: int(accID), ID: int(drafts)})
	st.reloadFolders()

	st.editDraft(int(id))
	if !st.composerOpen || st.composerMode != "draft" {
		t.Fatalf("composer tidak terbuka dalam mode draft: %+v", st)
	}
	if st.dDraftID != int(id) || st.dTo != "dia@contoh.id" ||
		st.dCc != "cc@contoh.id" || st.dSubject != "draf tersimpan" {
		t.Fatalf("form composer = %+v", st.draftFromForm())
	}
	if !strings.Contains(st.draftFromForm().Body, "isi draf tersimpan") {
		t.Fatal("isi draft tidak masuk ke composer")
	}
	tt := ui.NewTester(st.view, 1100, 720)
	if !tt.HasText("Edit Draft") {
		t.Fatal("judul Edit Draft tidak tampil")
	}
}
