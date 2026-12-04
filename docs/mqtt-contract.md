# Kontrak MQTT v1.3

Acuan bersama untuk firmware ESP32, backend Go, dan aplikasi. Ubah dokumen ini lebih dulu sebelum mengubah kode.

Perubahan dari v1.2: pembagian lapisan inti dan ekstensi, aturan konfirmasi perintah oleh backend, jaminan yang tidak diberikan mesin, dan aturan `ref` untuk `reserve` dan `ready`.

## Penamaan

```
laundry/{outlet}/{machine}/{channel}
```

Contoh: `laundry/outlet01/machine01/status`

## Daftar topik

| Topik | Arah | QoS | Retained | Fungsi |
|---|---|---|---|---|
| `.../status` | ESP32 → server | 1 | Ya | Kondisi terkini mesin |
| `.../event` | ESP32 → server | 1 | Tidak | Catatan pergantian fase atau error |
| `.../command` | server → ESP32 | 1 | Tidak | Perintah ke mesin |
| `.../settings` | server → ESP32 | 1 | Ya | Harga dan durasi program |

## status

Dikirim tiap 5 detik dan setiap ada perubahan state. Saat ESP32 terputus tak wajar, broker mengirim versi `online:false` lewat Last Will.

```json
{
  "online": true,
  "state": "WASHING",
  "course": 2,
  "remain": 1080,
  "error": "ERROR_NO",
  "reservable": false,
  "payable": false,
  "speed": 20,
  "code": "7K3Q",
  "ts": 1764400000
}
```

| Field | Tipe | Keterangan |
|---|---|---|
| online | boolean | Terhubung ke broker atau tidak |
| state | string | Lihat daftar state |
| course | number | 0 = belum dipilih, 1..4 = nomor program |
| remain | number | Sisa waktu total siklus, dalam detik **simulasi** (sudah dikalikan `speed`) |
| error | string | `ERROR_NO` jika normal |
| reservable | boolean | `true` jika state INITIAL dan tanpa error |
| payable | boolean | `true` saat RESERVED (menunggu pembayaran) |
| speed | number | Faktor percepatan simulasi. 1 = waktu nyata |
| code | string | Kode struk pesanan yang sedang dilayani. String kosong jika tidak ada |
| ts | number | Epoch detik (UTC) bila NTP tersinkron, jika belum maka detik sejak boot |

Catatan `remain`: dengan `speed` 20, waktu yang tampil turun 20 detik tiap detik nyata. Antara dua pesan status, aplikasi boleh menurunkan hitungan sendiri dengan laju `speed` detik per detik.

## Kode struk (`code`)

Empat karakter terakhir dari `receipt_code` pesanan (contoh: `LD-7K3Q` → `7K3Q`). ESP32 menampilkannya di OLED, rata kanan pada baris state, selama mesin RESERVED, READY, berjalan, ERROR, dan END.

Tujuannya verifikasi visual: pelanggan memastikan berada di mesin yang benar, dan petugas mencocokkan mesin dengan pesanan hanya dengan melihat layar.

Aturan:

- Format: 1 sampai 4 karakter, huruf A-Z (huruf kecil diubah ke besar oleh firmware) dan angka 0-9.
- **Bukan kredensial.** Kode terlihat oleh siapa pun yang melihat layar mesin dan ikut terkirim di status yang retained. Jangan pernah menurunkannya dari `access_token`, dan jangan dipakai sebagai bukti kepemilikan pesanan. Pembuktian tetap lewat `access_token` dan `receipt_code` lengkap di backend.
- Diset saat `reserve` atau `ready`. Jika `ready` datang untuk mesin RESERVED dan keduanya membawa `code` yang berbeda, perintah ditolak (`CMD_REJECTED`). Ini mencegah pembayaran pelanggan A menyalakan mesin yang dikunci untuk pelanggan B.
- Jika `ready` tidak membawa `code` pada mesin RESERVED, kode dari reservasi dipertahankan.
- Dihapus saat mesin kembali ke INITIAL (reset, reservasi kedaluwarsa, atau kembali otomatis setelah END).

## State

```
POWEROFF → INITIAL → RESERVED → READY → WASHING → RINSING → SPINNING → END → INITIAL
                                   (ERROR dapat terjadi saat WASHING / RINSING / SPINNING)
```

| State | Arti |
|---|---|
| POWEROFF | Mesin mati |
| INITIAL | Siap dipakai |
| RESERVED | Dikunci untuk satu pesanan, kedaluwarsa otomatis |
| READY | Sudah dibayar, otomatis mulai WASHING setelah 2 detik nyata |
| WASHING / RINSING / SPINNING | Fase siklus, berjalan otomatis |
| END | Siklus selesai, otomatis kembali ke INITIAL setelah 15 detik nyata |
| ERROR | Siklus dijeda, lihat field `error`. Setelah error dibereskan, siklus dilanjutkan |

## event

```json
{ "event": "RINSING", "type": "S", "detail": "course 2", "ts": 1764400120 }
```

`type`: `S` perubahan state atau aksi normal, `E` error atau penolakan.

Nilai `event` yang dikirim: nama state (`READY`, `WASHING`, dst.), `ERROR_DE1`, `ERROR_UE`, `FIND`, `SPEED`, `SETTINGS`, `CMD_REJECTED`, `DUPLICATE`.

Untuk event `RESERVED` dan `READY`, field `detail` memuat `code` yang berlaku.

Event tidak di-retain dan tidak disimpan ESP32. Event yang terjadi saat mesin offline hilang. Backend perlu merekonsiliasi lewat `status` setelah mesin online lagi.

## command

```json
{ "cmd": "ready", "course": 2, "paid": 10000, "ref": "item42:1", "code": "7K3Q" }
```

| cmd | Parameter | Syarat state | Efek |
|---|---|---|---|
| reserve | `seconds` (5-600, default 30), `code` | INITIAL | Menjadi RESERVED selama N detik nyata, menampilkan `code` |
| ready | `course` (1-4), `paid`, `ref`, `code` | INITIAL atau RESERVED | Menjadi READY, lalu siklus berjalan otomatis |
| courtesy | `course`, `ref`, `code` | INITIAL atau RESERVED | Sama seperti ready tanpa pembayaran |
| reset | - | Apa pun | Hentikan operasi, kembali ke INITIAL, error dan `code` dihapus |
| find | - | Apa pun | Layar OLED berkedip 5 detik |
| speed | `factor` (1-600) | Apa pun | Ubah percepatan simulasi |
| sim | `action` (lihat bawah) | Sesuai aksi | Simulasi kejadian fisik (khusus mode dev/demo) |

Perintah yang tidak memenuhi syarat ditolak dan ESP32 mengirim event `CMD_REJECTED` berisi alasan, termasuk bila `code` tidak valid atau tidak cocok dengan reservasi.

### Format `ref`

`ref` mewakili satu **percobaan pemenuhan** satu item pesanan, dibentuk dari ID item dan nomor percobaan:

```
item42:1     percobaan pertama untuk item 42
item42:2     percobaan kedua (setelah dipindah ke mesin lain)
```

Perintah yang diulang karena tidak ada balasan memakai `ref` yang sama. Pemindahan ke mesin lain memakai nomor percobaan baru, sehingga tidak dianggap duplikat. Firmware hanya mengingat satu `ref` terakhir dan mengabaikan perintah dengan `ref` yang sama (event `DUPLICATE`). Penjaga utama ada di backend lewat unique constraint.

`ref` hanya wajib untuk `ready` dan `courtesy`. Untuk `reserve` boleh dikosongkan. Perintah yang aman diulang (`reset`, `find`, `speed`, `sim`) boleh tanpa `ref`.

`reserve` dan `ready` untuk pesanan yang sama **tidak boleh memakai `ref` yang sama**. Firmware mengabaikan perintah yang `ref`-nya sama dengan perintah terakhir yang diterima, sehingga `ready` akan dianggap duplikat dari `reserve`. Contoh: `item42:1:r` untuk `reserve` dan `item42:1` untuk `ready`.

### Aksi `sim`

Mewakili kejadian fisik yang di mesin asli datang dari sensor. Di aplikasi, ini menjadi tombol simulasi. Sebaiknya hanya tampil untuk role tertentu atau mode demo.

| action | Syarat state | Efek |
|---|---|---|
| door_open | WASHING / RINSING / SPINNING | State menjadi ERROR, `ERROR_DE1`, siklus dijeda |
| door_close | ERROR dengan `ERROR_DE1` | Error dihapus, siklus dilanjutkan |
| unbalance | SPINNING | State menjadi ERROR, `ERROR_UE`, siklus dijeda |
| clear_error | ERROR | Error dihapus, siklus dilanjutkan |

Contoh: `{"cmd":"sim","action":"door_open"}`

## settings

Disimpan broker sebagai retained, sehingga ESP32 menerimanya otomatis saat tersambung. Pengaturan hanya disimpan di memori ESP32 (hilang saat restart, lalu diterima lagi dari broker).

```json
{
  "washingTime": [10, 15, 20, 8],
  "rinsingTime": [3, 3, 4, 3],
  "rinsingCount": [2, 2, 3, 2],
  "spinTime": [5, 5, 7, 4],
  "spinSpeed": [800, 800, 1000, 1000],
  "price": [10000, 12000, 15000, 8000]
}
```

Indeks array = nomor program minus 1. Satuan waktu: menit. `rinsingTime` adalah durasi **per bilasan**, total bilas = `rinsingTime` × `rinsingCount`. Harga: Rupiah. Firmware tidak memeriksa harga, pencocokan `paid` dengan `price` dilakukan backend.

Contoh total durasi program 1: 10 + (3×2) + 5 = 21 menit simulasi. Dengan `speed` 20, itu sekitar 63 detik nyata.

## Kode error

| Kode | Arti |
|---|---|
| ERROR_NO | Tidak ada error |
| ERROR_DE1 | Pintu terbuka |
| ERROR_UE | Beban tidak seimbang saat spin |

Kode `ERROR_DE2` (kunci pintu) dan `ERROR_WIFI` dicadangkan, belum dipakai.

## Lapisan inti dan ekstensi

Mesin sungguhan (retrofit maupun vendor) tidak wajib memiliki semua kemampuan ESP32 simulasi. Logika bisnis backend hanya boleh bergantung pada lapisan inti.

| Bagian | Lapisan | Catatan |
|---|---|---|
| `status`: `online`, `state`, `course`, `remain`, `error` | Inti | Ada di hampir semua mesin pintar |
| `event`: pergantian state dan error | Inti | Dasar riwayat dan laporan |
| `ready` (mulai setelah dibayar), `reset` | Inti | Tanpa ini mesin tidak bisa dijual per pemakaian |
| `find` | Inti, dapat ditiru | Beep, lampu, atau layar |
| `reserve` | Ekstensi | Penguncian sebaiknya dijaga backend. Mesin yang tidak mengenal reservasi cukup tetap `INITIAL` |
| `code` dan layar OLED | Ekstensi | Hanya bila mesin punya layar |
| `settings` | Ekstensi | Sebagian mesin menyimpan program di dirinya sendiri |
| `speed` dan `sim` | Khusus simulasi | Tidak ada padanannya di mesin asli, hanya lewat endpoint `/dev` |
| `ts` dari mesin | Ekstensi | Backend memakai waktu terima, bukan `ts` |

Mesin vendor yang memiliki cloud sendiri tidak perlu berbicara MQTT dengan format ini. Cukup buat adapter yang menerjemahkan API vendor ke model data internal (state, remain, error, event).

## Konfirmasi perintah (perilaku backend)

Mesin tidak membalas perintah dengan ID. Backend menyimpulkan hasilnya dari event berikutnya:

| Perintah | Dianggap berhasil bila event | Ditolak bila event |
|---|---|---|
| `find` | `FIND` | `CMD_REJECTED` dengan detail `find: ...` |
| `speed` | `SPEED` | `CMD_REJECTED` |
| `reset` | `INITIAL` | `CMD_REJECTED` |
| `reserve` | `RESERVED` | `CMD_REJECTED` |
| `ready`, `courtesy` | `READY` | `CMD_REJECTED` |
| `sim door_open` | `ERROR_DE1` | `CMD_REJECTED` |
| `sim unbalance` | `ERROR_UE` | `CMD_REJECTED` |
| `sim door_close`, `clear_error` | `WASHING`, `RINSING`, atau `SPINNING` | `CMD_REJECTED` |

Format detail `CMD_REJECTED` wajib `"<cmd>: <alasan>"`, dan `DUPLICATE` wajib `"<cmd> ref <ref>"`. Event `DUPLICATE` dianggap konfirmasi, karena berarti perintah dengan `ref` itu sudah pernah diterapkan.

Ini pencocokan, bukan jaminan. Event yang dihasilkan sendiri oleh mesin (misalnya `INITIAL` saat kembali otomatis) bisa keliru dicocokkan dengan perintah `reset` yang masih menunggu. Versi yang tepat membutuhkan ID perintah (`cid`) yang dikembalikan mesin pada event, dan itu akan menjadi ekstensi di masa depan.

## Jaminan yang tidak diberikan mesin

- Siklus tidak dijamin bertahan setelah mati listrik atau restart. Mesin yang menyala kembali boleh mulai dari `INITIAL`.
- Event yang terjadi saat mesin offline dapat hilang.
- Status `reservable` hanya benar pada saat status dikirim.

Karena itu pemulihan menjadi tugas backend: sesi yang tercatat berjalan tetapi mesin kembali `INITIAL` tanpa melewati `END` ditandai terputus dan masuk ke alur klaim.
