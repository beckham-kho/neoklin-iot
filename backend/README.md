# Backend Laundry IoT, Tahap 1

Mendengarkan status dan event mesin lewat MQTT, menyimpannya ke PostgreSQL, dan menyediakan endpoint baca.

Belum ada: pesanan, pembayaran, login, WebSocket, dan pengiriman perintah ke mesin. Semuanya masuk tahap berikutnya.

## Prasyarat

- Go 1.22 atau lebih baru (go.dev/dl)
- Docker Desktop

## Menjalankan

Dari akar repositori:

```bash
cd infra
docker compose up -d
```

Lalu:

```bash
cd backend
go mod tidy
go run ./cmd/api
```

`go mod tidy` cukup dijalankan sekali untuk mengunduh dependensi dan membuat `go.sum`.

Log yang sehat:

```
migrasi database selesai
server berjalan addr=:8080
terhubung ke broker MQTT url=tcp://localhost:1883
subscribe topic=laundry/+/+/status
subscribe topic=laundry/+/+/event
```

Migrasi database berjalan otomatis saat backend menyala. Jangan menjalankan dua salinan backend sekaligus: keduanya memakai `MQTT_CLIENT_ID` yang sama dan akan saling memutus.

## Konfigurasi (environment variable)

Semua opsional, nilai bawaan cocok dengan `docker-compose.yml`. Lihat `.env.example`.

| Variabel | Bawaan |
|---|---|
| HTTP_ADDR | `:8080` |
| DATABASE_URL | `postgres://laundry:laundry@localhost:5432/laundry?sslmode=disable` |
| MQTT_URL | `tcp://localhost:1883` |
| MQTT_CLIENT_ID | `laundry-backend` |
| OFFLINE_AFTER | `20s` |

## Endpoint

| Method | Path | Isi |
|---|---|---|
| GET | `/healthz` | Cek database |
| GET | `/devices` | Semua mesin |
| GET | `/devices/{outlet}/{machine}` | Satu mesin |
| GET | `/devices/{outlet}/{machine}/events?limit=50` | Riwayat event, terbaru dulu (maks 200) |

Bentuk respons mengikuti gaya LG: `{"resultCode":"0000","result":...}`.

```bash
curl localhost:8080/devices
```

## Cara menguji

Nyalakan ESP32 dan lihat `/devices`. Tanpa ESP32, kirim pesan dari MQTT Explorer ke topik `laundry/outlet01/machine01/status`:

```json
{"online":true,"state":"WASHING","course":1,"remain":1200,"error":"ERROR_NO","reservable":false,"payable":false,"speed":20,"code":"7K3Q","ts":1764580023}
```

Mesin terdaftar otomatis saat pesan pertamanya diterima. Untuk produksi, pendaftaran mesin sebaiknya oleh pemilik lewat dashboard.

## Perilaku yang perlu diketahui

- Status `online:false` (Last Will dari broker) hanya mengubah penanda online. State terakhir, program, dan sisa waktu tetap tersimpan, karena isi Last Will dibuat saat ESP32 tersambung dan tidak mencerminkan kondisi terakhir.
- Pengawas di backend menandai mesin offline bila tidak ada status selama `OFFLINE_AFTER`. ESP32 mengirim status tiap 5 detik.
- Mesin offline selalu dilaporkan `reservable: false`.
- Sesi MQTT bersifat persisten dan QoS 1, jadi pesan yang dikirim saat backend mati diterima setelah backend menyala lagi (selama broker tidak dibersihkan).
- Event yang sama (mesin, nama, detail, dan `ts`) hanya disimpan sekali. Sebelum NTP tersinkron, `ts` dari ESP32 berupa detik sejak boot, sehingga dua event identik di detik yang sama setelah restart bisa dianggap duplikat.

## Struktur

```
cmd/api/                 titik masuk, pengawas offline, server HTTP
internal/config/         konfigurasi dari environment
internal/db/             koneksi dan migrasi (migrations/*.sql)
internal/device/         model, query, dan handler HTTP
internal/ingest/         pemrosesan pesan MQTT
internal/mqttx/          koneksi dan subscribe broker
```
