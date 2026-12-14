# JagoRepack

Toolkit repack arsip multi-part (OVA game / download dari situs repack) menjadi arsip baru
dengan password sendiri, pecahan custom, watermark penerima, dan helper extract untuk buyer.

Brand: **JagoGames** - market: https://id.shp.ee/k6us8Ee5

---

## 1. Konteks & peran

| Aktor | Tool | Fungsi |
|---|---|---|
| Kawan / repacker | `jago-repack.exe` (desktop app) | Download part -> extract -> verifikasi -> repack -> pecah ulang -> password baru |
| Buyer / penerima | `jago-unpack.exe` | Extract hasil repack dengan mudah (7-Zip sudah dibundel di dalam exe) |
| Internal | `repack-ova.exe` / `repack_ova.py` | Versi CLI dari pipeline yang sama |

Alur umum:

```
part download (.001/.z01/.partN.rar)  ->  jago-repack  ->  arsip baru + password unik
                                                           |
                                        buyer  <-  jago-unpack.exe + password (one-time link)
```

---

## 2. Isi repo

| Path | Isi |
|---|---|
| `main.go` | CLI repack (Go, stdlib) - module root `repackova` |
| `repack_ova.py` | Versi awal pipeline dalam Python |
| `app/` | Desktop app (Go + WebView2): `main.go` (server/window), `engine.go` (pipeline), `updater.go` (auto-update), `hide_windows.go` / `hide_other.go`, `ui/` (HTML/CSS/JS embedded) |
| `app/logo-repack-unpack.png` / `.ico` | Logo asli + hasil konversi ICO (256x256) |
| `app/rsrc.syso`, `unpack/rsrc.syso` | Resource icon yang di-embed ke exe (dibuat `rsrc`) |
| `unpack/` | `jago-unpack.exe` - module terpisah `ovaunpack` |
| `unpack/assets/7z.exe`, `7z.dll` | 7-Zip yang di-embed ke jago-unpack (**tidak di-commit**, di-copy saat setup/build) |
| `install.ps1` | Installer 1-klik dari GitHub Releases |
| `setup.ps1` / `setup.bat` | Setup setelah clone: build dari source atau download rilis |
| `.github/workflows/release.yml` | Push tag `v*` -> build kedua exe + checksums -> publish release |

Module Go: root `repackova` (CLI + app dalam satu module), `unpack/` = `ovaunpack` (terpisah, karena di-embed 7z).

---

## 3. Pipeline repack (`app/engine.go`, `Job.Run`)

1. **Deteksi set part** dari satu file mana pun -> selalu dinormalisasi ke part pertama.
2. **Cek kelengkapan**: kontinuitas nomor part, ukuran tiap part (part tengah yang lebih kecil dari volume = WARN terpotong).
3. **Test CRC** seluruh arsip (`7z t` lintas semua part) - menangkap part corrupt/password salah sebelum extract.
4. **Extract** ke folder temp.
5. **Verifikasi manifest** `.mf` (OVA): SHA1/SHA256/MD5 tiap file dicocokkan (`crypto/*` Go).
6. **Watermark + branding**: tulis `JAGO-REPACK-ID.txt` (ID unik + penerima + tanggal) dan `JAGOGAMES.txt` (toko + link + ID paket), lalu dihapus lagi dari folder sumber setelah packing.
7. **Repack** dengan password baru: `.7z` AES-256 + header terenkripsi (`-mhe=on`), `.zip` AES-256 (`-mem=AES256`), atau SFX `.exe` (`7z.sfx`).
8. **Split** (lihat bagian 4).
9. **Verifikasi hasil** (`7z t` dengan password baru).
10. **Catat penerima** ke `%APPDATA%\JagoRepack\recipients.jsonl` (waktu, ID watermark, penerima, password, output).

Mode **folder**: sumber boleh folder game yang sudah extract - skip extract, manifest tetap diverifikasi, langsung pack.

Mode **extract saja**: dari part -> extract ke folder pilihan (persistent, tidak dihapus) + verifikasi manifest, tanpa repack. Folder hasilnya bisa dipack ulang kapan saja lewat mode folder.

Mode **rebrand** (`app/rebrand.go`): scan folder game untuk branding repacker/crack lama (ElAmigos, FitGirl, CODEX, ...) - klasifikasi `cosmetic` (aman), `installer` (sisa setup), `manual` (config/komponen crack: dicek dulu, TIDAK dicentang default). Apply memindahkan file terpilih ke `_branding-backup/<timestamp>/` (reversible, tidak pernah hard-delete) lalu menulis `JAGOGAMES.txt` + `JAGOGAMES.url`.

---

## 4. Mode split

| Mode | Perilaku |
|---|---|
| `none` | Satu file |
| `match` | Volume size = ukuran part asli terbesar (pecahan identik dengan download asli) |
| `size` | Volume size pilihan: `500m`, `1g`, `2g`, `4g`, ... |
| `count` | Jumlah part persis: `ceil(arsipSize / N)` per part -> tepat N file |

Split dilakukan post-hoc oleh Go (bukan `7z -v`): arsip dibuat utuh lalu dipotong byte-exact
dengan nama `nama.7z.001`, `.002`, ... (format split yang dikenali 7-Zip dan jago-unpack).
File utuh dihapus setelah split sukses.

---

## 5. Sumber part yang didukung

Dari nama file (satu dir, semua part harus ada):

- `nama.zip.001/.002/...` atau `nama.7z.001/...` - volume bernomor
- `nama.z01/.z02/... + nama.zip` - split zip Info-ZIP
- `nama.part1.rar/.part2.rar/...` - RAR multipart
- `nama.rar + nama.r00/.r01/...` - RAR lama
- file tunggal `.zip/.7z/.rar`

Part yang hilang selalu dilaporkan: `MISSING parts: nama.003, ...` dan job berhenti.

---

## 6. Password & "one-time" (batasannya)

- Password baru: auto-generate (18 byte acak base64url) atau custom.
- UI mode "sekali pakai": setelah job sukses, password ditampilkan di status lalu field dikosongkan -> job berikutnya otomatis dapat password baru (unik per penerima).
- **One-time link (include)**: app bisa membuat link sekali-lihat lewat worker Cloudflare di `E:\ilham_yarsi\cf-tempmail-worker\onetime-site` (`POST /api/onetimelink`). Worker menyimpan password di KV dengan TTL, link `/s/<token>` menampilkan password **sekali** lalu token dihapus (buka kedua = HTTP 410). Config di app: URL worker + admin key.
- **Batasan jujur**: arsip zip/7z bersifat simetris - siapapun yang menyimpan password bisa extract ulang. "One-time" yang sebenarnya adalah soal **pengiriman password** (one-time link di atas). Yang mencegah penyebaran ulang secara nyata: watermark per penerima + log penerima (atribusi), bukan DRM.

---

## 7. Auto-update (`app/updater.go`)

- Cek `https://api.github.com/repos/iAm-182/jago-repack/releases/latest`, bandingkan semver.
- Apply: wajib `checksums.txt` (tanpa checksum = batal), verifikasi SHA-256, validasi header PE (`MZ`), swap atomic (`exe` -> `.old`, binary baru -> `exe`), ikut update `jago-unpack.exe` di sibling (`./`, `./unpack/`, `../unpack/`).
- `.old` dibersihkan saat app dijalankan lagi.
- Version di-inject saat build: `-ldflags "-X main.version=v1.0.0"` (default `dev`).
- Endpoint UI: `Cek Update` -> `/api/update/check` -> `Update sekarang` -> `/api/update/apply`.

---

## 8. Install & build

**Pemakai biasa (tanpa repo), di PowerShell:**
```powershell
irm https://raw.githubusercontent.com/iAm-182/jago-repack/main/install.ps1 | iex
```
Install ke `%LOCALAPPDATA%\JagoRepack`, download rilis terverifikasi, pasang 7-Zip kalau perlu,
buat shortcut Desktop + Start Menu, lalu buka app. Override folder: `$env:JAGOREPACK_DIR`.

**Dari source (kawan yang clone):**
```powershell
git clone https://github.com/iAm-182/jago-repack
cd jago-repack
.\setup.bat
```
`setup.ps1`: cek 7-Zip, siapkan asset 7z + icon, build kalau Go ada, kalau tidak download
binary rilis terverifikasi. Butuh Internet untuk dependency `go-webview2` (`go mod download`).

**Manual:**
```powershell
cd app;    go build -o jago-repack.exe .
cd ..\unpack; go build -o jago-unpack.exe .
```

**Buyer:** cukup `jago-unpack.exe` dari release - zero install.

---

## 9. Release

```powershell
git tag v1.0.1
git push origin v1.0.1
```
Workflow `release.yml` (windows-latest) build `jago-repack.exe` + `jago-unpack.exe` dengan versi
dari tag, bikin `checksums.txt` (SHA-256), lalu publish release. Auto-update semua penerima
langsung melihat versi baru.

---

## 10. API desktop app (lokal, 127.0.0.1)

| Endpoint | Method | Fungsi |
|---|---|---|
| `/api/scan` | POST `{folder}` | Deteksi set part di folder |
| `/api/start` | POST `JobConfig` | Mulai job, return `{id}` |
| `/api/events?id=` | GET (SSE) | Stream log/progress/status |
| `/api/cancel?id=` | GET | Batalkan job |
| `/api/config` | GET/POST | Simpan setting UI (tanpa password) |
| `/api/version` | GET | Versi app |
| `/api/update/check` / `/api/update/apply` | GET / POST | Auto-update |
| `/api/dialog/folder` | GET | Folder picker (PowerShell) |

Data: `%APPDATA%\JagoRepack\config.json`, `recipients.jsonl`.
Flag app: `-browser` (paksa Edge app-mode), `-headless` (server saja, untuk testing), `-version`.

---

## 11. Testing yang sudah diverifikasi

- Repack dari part random (`.004`) -> selalu mulai dari `.001`; test CRC; extract; manifest OK.
- Part hilang -> pesan `MISSING parts` jelas, tanpa output sampah.
- Password salah -> gagal di tahap test, tanpa output.
- Manifest mismatch -> job berhenti sebelum repack.
- Split: `match` (identik part asli), `count` (tepat N part), `size`, satu file, SFX.
- SFX + split -> ditolak (tidak bisa).
- Watermark + `JAGOGAMES.txt` ada di dalam arsip.
- Auto-update: `dev` -> `v1.0.0` untuk `jago-repack.exe` dan `jago-unpack.exe`.
- `install.ps1` dan `setup.ps1` end-to-end.

---

## 12. Catatan untuk agent / kontributor

- Platform: **Windows**, PowerShell 5.1. `&&` tidak ada - pakai `;` / `if ($?)`.
- `jago-repack` **butuh 7-Zip terpasang** di mesin (dicari di PATH / Program Files). `jago-unpack` tidak (di-embed).
- 7-Zip output progress pakai `\r` - parser log harus split per `\r` dan `\n` (`app/engine.go` `run7z`).
- Split zip volume dari 7-Zip dinamai `.zip.001`, dan 7-Zip memperlakukannya sebagai "Split" wrapper - jangan asumsi `.z01`; deteksi nama mendukung keduanya.
- Di Windows `os.Remove` gagal untuk file yang masih dibuka - tutup handle dulu (bug yang pernah kejadian di `splitFile`).
- Menimpa exe yang sedang berjalan tidak bisa, tapi **rename** bisa - itu dasar mekanisme auto-update.
- `*.exe`, `*.dll`, `dist/` di-gitignore. Asset 7z untuk embed tidak di-commit.
- Checksum wajib untuk update - jangan longgarkan gate itu.
- Branding buyer-facing: JagoGames + link market. Nama tool: `jago-repack`, `jago-unpack`.
