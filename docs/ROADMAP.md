# ROADMAP — Karta v0.2

Catatan: bridge IPC untuk Takka (AI agent) dibatalkan — kemungkinan tidak
akan dikerjakan.

Status: semua fitur MVP v0.1 (PRD §3) sudah terimplementasi, termasuk IMAP IDLE
yang semula dijadwalkan v0.2 dan OAuth XOAUTH2 yang semula non-goal v0.1.
Rilis terakhir: v0.4.0.

## Prioritas v0.2 — selesai

### 1. Edit draft dari folder Drafts ✅
Flag `\Draft` di-cache di SQLite (migrasi v5), tombol "Edit draft" di reading
pane memuat body + lampiran (ditulis ke file sementara), composer mode `draft`;
simpan/kirim menggantikan draft lama (`Service.RemoveDraft`).

### 2. Search per-scope ✅
Pemilih cakupan Folder/Akun/Semua di search bar, `Service.Search` +
`store.SearchMessages`; cuplikan FTS5 (`snippet()`) tampil di bawah subjek.

### 3. Bintang / flag pesan ✅
`\Flagged` disinkron dari server dan di-cache, kolom bintang di list, shortcut
`S`, tombol Bintang/Hapus bintang di reading pane; `Service.ToggleStar`
mengirim flag ke server secara best-effort.

### 4. Multi-aksi lampiran ✅
"Simpan Semua" memilih satu folder tujuan lalu menulis semua lampiran pesan.
Drag-and-drop keluar belum ada (belum didukung toolkit mygo).

## Ditunda / dipertimbangkan

- **Identity/signature per akun** — kecil, bisa masuk v0.2 bila ada permintaan.
- **Filter/sieve rule sisi klien** — berat, evaluasi ulang di v0.3.
- **Kontak autolengkap** (alamat dari sent) — murah, kandidat v0.2 bila composer
  butuh autocomplete.
