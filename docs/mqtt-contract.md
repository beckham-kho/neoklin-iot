# Kontrak MQTT v1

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

Dikirim tiap 5 detik dan setiap ada perubahan. Saat ESP32 terputus tak wajar, broker mengirim versi `online:false` lewat Last Will.

```json
{
  "online": true,
  "state": "WASHING",
  "course": 2,
  "remain": 540,
  "error": "ERROR_NO",
  "reservable": false,
  "payable": false,
  "ts": 1764400000
}
```

| Field | Tipe | Keterangan |
|---|---|---|
| online | boolean | Terhubung ke broker atau tidak |
| state | string | Lihat daftar state |
| course | number | 0 = belum dipilih, 1..4 = nomor program |
| remain | number | Sisa waktu dalam detik |
| error | string | `ERROR_NO` jika normal |
| reservable | boolean | Bisa dipesan (state INITIAL dan tanpa error) |
| payable | boolean | Sedang menunggu pembayaran |
| ts | number | Waktu pengiriman (detik sejak boot di tahap 1, epoch di tahap berikutnya) |

## State

```
POWEROFF → INITIAL → RESERVED → READY → WASHING → RINSING → SPINNING → END → INITIAL
                                   (ERROR dapat terjadi dari state mana pun)
```

| State | Arti |
|---|---|
| POWEROFF | Mesin mati |
| INITIAL | Siap dipakai |
| RESERVED | Dikunci untuk satu pelanggan (batas waktu) |
| READY | Sudah dibayar, menunggu mulai |
| WASHING / RINSING / SPINNING | Fase siklus |
| END | Siklus selesai |
| ERROR | Ada gangguan, lihat field `error` |

## event

```json
{ "event": "RINSING", "type": "S", "detail": "course 2", "ts": 1764400120 }
```

`type`: `S` untuk perubahan state, `E` untuk error.

## command

```json
{ "cmd": "ready", "course": 2, "paid": 10000, "ref": "TRX-001" }
```

| cmd | Parameter | Efek |
|---|---|---|
| reserve | `seconds` | Mesin menjadi RESERVED selama N detik |
| ready | `course`, `paid`, `ref` | Mesin menjadi READY, lalu mulai siklus |
| courtesy | `course` | Sama seperti ready tanpa pembayaran |
| reset | - | Hentikan operasi, kembali ke INITIAL |
| find | - | Buzzer berbunyi dan OLED berkedip |

`ref` dipakai untuk idempotensi: perintah dengan `ref` yang sama tidak boleh diproses dua kali.

## settings

```json
{
  "washingTime": [10, 10, 10, 10],
  "rinsingTime": [8, 8, 8, 8],
  "rinsingCount": [2, 2, 2, 2],
  "spinSpeed": [800, 800, 1000, 1000],
  "price": [10000, 12000, 15000, 8000]
}
```

Satuan waktu: menit. Harga: Rupiah.

## Kode error

| Kode | Arti |
|---|---|
| ERROR_NO | Tidak ada error |
| ERROR_DE1 | Pintu terbuka |
| ERROR_DE2 | Kunci pintu bermasalah |
| ERROR_UE | Beban tidak seimbang saat spin |
| ERROR_WIFI | Gangguan jaringan |