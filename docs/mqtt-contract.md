# Kontrak MQTT v1.1

Acuan bersama untuk firmware ESP32, backend Go, dan aplikasi. Ubah dokumen ini lebih dulu sebelum mengubah kode.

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
| ts | number | Epoch detik (UTC) bila NTP tersinkron, jika belum maka detik sejak boot |

Catatan `remain`: dengan `speed` 20, waktu yang tampil turun 20 detik tiap detik nyata. Aplikasi cukup menampilkan angka ini apa adanya sebagai "sisa waktu mesin". Antara dua pesan status, aplikasi boleh menurunkan hitungan sendiri dengan laju `speed` detik per detik.

## State

```
POWEROFF → INITIAL → RESERVED → READY → WASHING → RINSING → SPINNING → END → INITIAL
                                   (ERROR dapat terjadi saat WASHING / RINSING / SPINNING)
```

| State | Arti |
|---|---|
| POWEROFF | Mesin mati |
| INITIAL | Siap dipakai |
| RESERVED | Dikunci untuk satu pelanggan, kedaluwarsa otomatis |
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

Event tidak di-retain dan tidak disimpan ESP32. Event yang terjadi saat mesin offline hilang. Backend perlu merekonsiliasi lewat `status` setelah mesin online lagi.

## command

```json
{ "cmd": "ready", "course": 2, "paid": 10000, "ref": "TRX-001" }
```

| cmd | Parameter | Syarat state | Efek |
|---|---|---|---|
| reserve | `seconds` (5-600, default 30) | INITIAL | Menjadi RESERVED selama N detik nyata |
| ready | `course` (1-4), `paid`, `ref` | INITIAL atau RESERVED | Menjadi READY, lalu siklus berjalan otomatis |
| courtesy | `course`, `ref` | INITIAL atau RESERVED | Sama seperti ready tanpa pembayaran |
| reset | - | Apa pun | Hentikan operasi, kembali ke INITIAL, error dihapus |
| find | - | Apa pun | Layar OLED berkedip 5 detik |
| speed | `factor` (1-600) | Apa pun | Ubah percepatan simulasi |
| sim | `action` (lihat bawah) | Sesuai aksi | Simulasi kejadian fisik (khusus mode dev/demo) |

Perintah yang tidak memenuhi syarat ditolak dan ESP32 mengirim event `CMD_REJECTED` berisi alasan.

`ref` dipakai untuk idempotensi: perintah dengan `ref` yang sama dengan perintah terakhir yang diterima akan diabaikan dan dibalas event `DUPLICATE`. Firmware hanya mengingat satu `ref` terakhir, jadi pengecekan penuh tetap tugas backend.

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