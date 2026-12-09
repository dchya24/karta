package app

import (
	"context"
	"errors"
	"strings"
	"testing"

	"karta/internal/mail"
	"karta/internal/store"
)

// starStub mendukung \Flagged di samping stub aksi biasa.
type starStub struct {
	actionStubIMAP
	flagCalls []struct {
		uid     uint32
		flagged bool
	}
}

func (s *starStub) SetFlagged(_ context.Context, mailbox string, uid uint32, flagged bool) error {
	s.flagCalls = append(s.flagCalls, struct {
		uid     uint32
		flagged bool
	}{uid, flagged})
	return nil
}

// TestToggleStarSyncsLocalAndServer: bintang tersimpan lokal dan \Flagged
// dikirim ke server; kegagalan server bukan kegagalan aksi (SyncWarning).
func TestToggleStarSyncsLocalAndServer(t *testing.T) {
	svc, f, ids := seedBulk(t)
	stub := &starStub{}
	old := imapDial
	imapDial = func(cfg mail.IMAPConfig) (IMAPClient, error) { return stub, nil }
	defer func() { imapDial = old }()

	if err := svc.ToggleStar(context.Background(), ids[0], true); err != nil {
		t.Fatal(err)
	}
	if len(stub.flagCalls) != 1 || !stub.flagCalls[0].flagged || stub.flagCalls[0].uid != 10 {
		t.Fatalf("panggilan SetFlagged = %+v, mau uid 10 flagged true", stub.flagCalls)
	}
	msgs, err := svc.ListMessages(int(f.inbox), "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range msgs {
		if m.ID == ids[0] {
			found = m.Starred
		}
	}
	if !found {
		t.Fatal("pesan harus berstatus Starred")
	}

	// Server putus: bintang lokal tetap tersimpan, error berupa SyncWarning.
	imapDial = func(cfg mail.IMAPConfig) (IMAPClient, error) { return nil, errors.New("dial putus") }
	if err := svc.ToggleStar(context.Background(), ids[0], false); !IsSyncWarning(err) {
		t.Fatalf("gagal server harus SyncWarning, dapat %v", err)
	}
	if m, _ := svc.PeekMessage(ids[0]); m.Starred {
		t.Fatal("bintang lokal harus ikut terhapus")
	}
}

// TestSearchScopeVia Service memastikan cakupan folder/akun/semua diteruskan
// ke store dan hasilnya JSON-friendly (Snippet terisi).
func TestSearchScopeViaService(t *testing.T) {
	svc, f, _ := seedBulk(t)
	accs, err := svc.db.ListAccounts()
	if err != nil {
		t.Fatal(err)
	}
	accID := accs[0].ID

	res, err := svc.Search(ScopeFolder, int(f.inbox), accID, "bulk")
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 3 {
		t.Fatalf("cakupan folder = %d hasil, mau 3", len(res))
	}
	if !strings.Contains(res[0].Snippet, "bulk") {
		t.Fatalf("snippet %q tidak mengandung kata kunci", res[0].Snippet)
	}
	if all, err := svc.Search(ScopeAll, int(f.inbox), accID, "bulk"); err != nil || len(all) != 3 {
		t.Fatalf("cakupan semua = %d hasil err=%v, mau 3", len(all), err)
	}
	if none, err := svc.Search(ScopeFolder, int(f.archive), accID, "bulk"); err != nil || len(none) != 0 {
		t.Fatalf("cakupan folder tanpa hasil = %d err=%v, mau 0", len(none), err)
	}
}

// TestLoadAndRemoveDraft: draft tersimpan bisa dimuat kembali ke composer
// (body + lampiran jadi file sementara) lalu dihapus dari perangkat + server.
func TestLoadAndRemoveDraft(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	accID, err := svc.AddAccount(ctx, AccountConfig{
		Email: "aku@contoh.id", Password: "pw",
		IMAPHost: "imap.contoh.id", IMAPPort: 993, IMAPTLS: true,
		SMTPHost: "smtp.contoh.id", SMTPPort: 465, SMTPTLS: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	drafts, _ := svc.db.EnsureFolder(int64(accID), "Drafts", "drafts")
	id, err := svc.db.UpsertMessage(&store.MessageHeader{
		FolderID: int(drafts), UID: 5, Subject: "draf lama",
		SenderAddr: "aku@contoh.id", Recipients: "dia@contoh.id",
		Cc: "cc@contoh.id", Draft: true, Date: "2026-11-17T01:00:00Z",
	}, &store.MessageBody{PlainText: "isi draf"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.db.InsertAttachment(id, "catatan.txt", "text/plain", []byte("lampiran")); err != nil {
		t.Fatal(err)
	}

	d, err := svc.LoadDraft(ctx, int(id))
	if err != nil {
		t.Fatal(err)
	}
	if d.DraftID != int(id) || d.To != "dia@contoh.id" || d.Cc != "cc@contoh.id" ||
		d.Subject != "draf lama" || d.Body != "isi draf" {
		t.Fatalf("draft dimuat = %+v", d)
	}
	if len(d.Attachments) != 1 || !strings.HasSuffix(d.Attachments[0], "catatan.txt") {
		t.Fatalf("lampiran draft = %+v", d.Attachments)
	}

	stub := &actionStubIMAP{}
	old := imapDial
	imapDial = func(cfg mail.IMAPConfig) (IMAPClient, error) { return stub, nil }
	defer func() { imapDial = old }()

	if err := svc.RemoveDraft(ctx, int(id)); err != nil {
		t.Fatal(err)
	}
	if len(stub.deleteCalls) != 1 || stub.deleteCalls[0].uid != 5 {
		t.Fatalf("delete server = %+v, mau uid 5 di Drafts", stub.deleteCalls)
	}
	if _, _, err := svc.db.GetMessage(id); err == nil {
		t.Fatal("draft harus terhapus dari store")
	}
}
