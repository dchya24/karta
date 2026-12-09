package app

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/emersion/go-imap/v2"

	"karta/internal/mail"
	"karta/internal/store"
)

// appender adalah IMAPClient yang mendukung APPEND (mail.Client).
type appender interface {
	Append(ctx context.Context, mailbox string, data []byte, flags ...imap.Flag) error
}

// parseAddrList memecah string "a@b, Nama <c@d>" menjadi daftar alamat.
func parseAddrList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// outgoingFromDraft membangun OutgoingMessage dari draft.
func outgoingFromDraft(from string, d Draft) mail.OutgoingMessage {
	return mail.OutgoingMessage{
		From:            from,
		To:              parseAddrList(d.To),
		Cc:              parseAddrList(d.Cc),
		Subject:         d.Subject,
		Body:            d.Body,
		AttachmentPaths: d.Attachments,
	}
}

// SendDraft mengirim pesan via SMTP lalu menaruh salinan ke folder Sent
// (best-effort: gagal append tidak menggagalkan pengiriman).
func (s *Service) SendDraft(ctx context.Context, accountID int, d Draft) error {
	acc, err := s.accountByID(accountID)
	if err != nil {
		return err
	}
	if d.To == "" {
		return fmt.Errorf("penerima (To) kosong")
	}
	out := outgoingFromDraft(acc.Email, d)
	method := mail.AuthPassword
	var secret string
	if acc.Auth == "oauth2" {
		method = mail.AuthOAuth2
		secret, err = s.oauthToken(ctx, acc.Email)
	} else {
		secret, err = s.getPassword(acc.Email)
	}
	if err != nil {
		return err
	}
	if err := mail.SendMail(mail.SMTPConfig{Host: acc.SMTPHost, Port: acc.SMTPPort,
		TLS: acc.SMTPTLS, User: acc.Email, Pass: secret, Auth: method}, out); err != nil {
		return err
	}
	// Pesan terkirim: draft asalnya tidak perlu disimpan lagi (best-effort,
	// kegagalan hanya dicatat — email sudah berangkat).
	if d.DraftID > 0 {
		if err := s.RemoveDraft(ctx, d.DraftID); err != nil {
			log.Printf("app: hapus draft %d setelah kirim: %v", d.DraftID, err)
		}
	}

	// Salinan ke Sent, best-effort: kegagalan dilaporkan sebagai SyncWarning
	// agar UI menampilkannya (pesan tetap terkirim).
	warn := func(format string, args ...any) error {
		log.Printf("app: salinan Sent: "+format, args...)
		return &SyncWarning{Msg: "email terkirim, salinan Sent gagal: " +
			fmt.Sprintf(format, args...)}
	}
	cl, err := s.dialIMAP(ctx, acc)
	if err != nil {
		return warn("dial IMAP: %v", err)
	}
	defer cl.Close()
	box, err := mailboxByRole(ctx, cl, "sent")
	if err != nil {
		return warn("folder Sent tidak ditemukan: %v", err)
	}
	ap, ok := cl.(appender)
	if !ok {
		return warn("klien IMAP tidak mendukung APPEND")
	}
	copyBytes, err := mail.ComposeMessage(out)
	if err != nil {
		return fmt.Errorf("buat salinan Sent: %w", err)
	}
	// Gmail (dan layanan yang auto-copy via SMTP submission) tidak boleh
	// di-APPEND ke Sent: pesan akan dobel.
	if isGoogleAccount(acc) {
		log.Printf("app: %s via Google SMTP — salinan Sent dibiarkan ke server", acc.Email)
		return nil
	}
	if err := ap.Append(ctx, box, copyBytes); err != nil {
		return warn("append: %v", err)
	}
	return nil
}

// SaveDraft menyimpan draft ke folder Drafts IMAP akun. Bila draft berasal
// dari draft tersimpan (DraftID > 0), draft lama dihapus setelah yang baru
// tersimpan — tidak ada duplikat di folder Drafts.
func (s *Service) SaveDraft(ctx context.Context, accountID int, d Draft) error {
	acc, err := s.accountByID(accountID)
	if err != nil {
		return err
	}
	cl, err := s.dialIMAP(ctx, acc)
	if err != nil {
		return err
	}
	defer cl.Close()
	box, err := mailboxByRole(ctx, cl, "drafts")
	if err != nil {
		return fmt.Errorf("folder Drafts tidak ditemukan: %w", err)
	}
	ap, ok := cl.(appender)
	if !ok {
		return fmt.Errorf("klien IMAP tidak mendukung APPEND")
	}
	data, err := mail.ComposeMessage(outgoingFromDraft(acc.Email, d))
	if err != nil {
		return err
	}
	if err := ap.Append(ctx, box, data, imap.FlagDraft); err != nil {
		return err
	}
	if d.DraftID > 0 {
		return s.RemoveDraft(ctx, d.DraftID)
	}
	return nil
}

// LoadDraft memuat draft tersimpan ke bentuk Draft yang bisa diedit: body
// di-fetch bila belum ter-cache, lampiran ditulis ke file sementara agar bisa
// dilampirkan ulang ke composer.
func (s *Service) LoadDraft(ctx context.Context, id int) (*Draft, error) {
	m, err := s.GetMessage(ctx, id)
	if err != nil {
		return nil, err
	}
	d := &Draft{To: m.To, Cc: m.Cc, Subject: m.Subject,
		Body: m.PlainText, DraftID: m.ID}
	blobs, err := s.db.ListAttachmentBlobs(int64(id))
	if err != nil {
		return nil, err
	}
	if len(blobs) == 0 {
		return d, nil
	}
	dir, err := os.MkdirTemp("", "karta-draft-")
	if err != nil {
		return nil, fmt.Errorf("buat direktori lampiran draft: %w", err)
	}
	for _, b := range blobs {
		path := filepath.Join(dir, filepath.Base(b.Filename))
		if err := os.WriteFile(path, b.Data, 0o600); err != nil {
			return nil, fmt.Errorf("tulis lampiran draft %q: %w", b.Filename, err)
		}
		d.Attachments = append(d.Attachments, path)
	}
	return d, nil
}

// RemoveDraft menghapus draft tersimpan dari perangkat dan server (best-effort
// untuk sisi server: kegagalan menjadi SyncWarning).
func (s *Service) RemoveDraft(ctx context.Context, id int) error {
	h, _, err := s.db.GetMessage(int64(id))
	if err != nil {
		return err
	}
	folder, acc, err := s.messageLocation(int64(h.FolderID))
	if err != nil {
		return err
	}
	if err := s.db.DeleteMessage(int64(id)); err != nil {
		return err
	}
	if h.UID <= 0 {
		return nil
	}
	cl, err := s.dialIMAP(ctx, acc)
	if err != nil {
		return &SyncWarning{Msg: fmt.Sprintf("draft dihapus lokal, hapus di server gagal: %v", err)}
	}
	defer cl.Close()
	if mv, ok := cl.(messageMover); ok {
		if err := mv.DeleteMessage(ctx, folder.Name, uint32(h.UID)); err != nil {
			return &SyncWarning{Msg: fmt.Sprintf("draft dihapus lokal, expunge server gagal: %v", err)}
		}
	}
	return nil
}

// isGoogleAccount true untuk Gmail/Google Workspace: SMTP submission Google
// otomatis menyimpan salinan Sent, jadi APPEND manual tidak boleh dilakukan.
func isGoogleAccount(acc store.Account) bool {
	d := strings.ToLower(acc.Email[strings.LastIndexByte(acc.Email, '@')+1:])
	h := strings.ToLower(acc.SMTPHost)
	return d == "gmail.com" || d == "googlemail.com" ||
		strings.Contains(h, "gmail-smtp") || strings.Contains(h, "aspmx") ||
		h == "smtp.gmail.com" || strings.HasSuffix(h, ".google.com")
}

// accountByID mengembalikan satu akun berdasarkan ID.
func (s *Service) accountByID(accountID int) (store.Account, error) {
	accs, err := s.db.ListAccounts()
	if err != nil {
		return store.Account{}, err
	}
	for _, a := range accs {
		if a.ID == accountID {
			return a, nil
		}
	}
	return store.Account{}, fmt.Errorf("akun %d tidak ditemukan", accountID)
}

// getPassword membaca password akun dari keyring.
func (s *Service) getPassword(email string) (string, error) {
	pw, err := s.keyring.Get(keyringService, email)
	if err != nil {
		return "", fmt.Errorf("baca kredensial %s: %w", email, err)
	}
	return pw, nil
}

// mailboxByRole mencari nama mailbox dengan peran tertentu.
func mailboxByRole(ctx context.Context, cl IMAPClient, role string) (string, error) {
	boxes, err := cl.ListMailboxes(ctx)
	if err != nil {
		return "", err
	}
	for _, b := range boxes {
		if b.Role == role {
			return b.Name, nil
		}
	}
	return "", fmt.Errorf("tidak ada folder dengan peran %q", role)
}
