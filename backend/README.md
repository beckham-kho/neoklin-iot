# Backend Laundry IoT, Tahap 2

Tahap 1: mendengarkan status dan event mesin lewat MQTT dan menyimpannya ke PostgreSQL.
Tahap 2 (ini): mengirim perintah ke mesin dengan pola outbox, termasuk konfirmasi hasilnya.

Belum ada: pesanan, pembayaran, login pengguna, WebSocket.

## Prasyarat

- Go 1.22 atau lebih baru
- Docker Desktop
- Opsional: Python 3 dan `pip install "paho-mqtt>=2.0"` untuk simulator mesin
- Opsional: ekstensi VS Code "REST Client" untuk file `tools/requests.http`

## Menjalankan

```bash
cd infra
docker compose up -d

cd ../backend
go mod tidy
go run ./cmd/api
```

PostgreSQL di Docker memakai port 5433 di komputer Anda (bukan 5432) karena port 5432 sering terkunci di Windows. Migrasi database, termasuk `002_commands.sql`, berjalan otomatis saat backend menyala.

## Konfigurasi

Semua opsional. Lihat `.env.example`. Backend membaca environment variable, bukan file `.env`.

| Variabel | Bawaan | Fungsi |
|---|---|---|
| HTTP_ADDR | `:8080` | Alamat server |
| DATABASE_URL | `postgres://laundry:laundry@localhost:5433/laundry?sslmode=disable` | PostgreSQL |
| MQTT_URL | `tcp://localhost:1883` | Broker |
| MQTT_CLIENT_ID | `laundry-backend` | Jangan jalankan dua salinan sekaligus |
| OFFLINE_AFTER | `20s` | Mesin tanpa status selama ini ditandai offline |
| API_KEY | `dev-key` | Kunci untuk semua endpoint perintah (header `X-API-Key`) |
| DEV_ENDPOINTS | `true` | Mengaktifkan endpoint `/dev/...` |
| COMMAND_TTL | `60s` | Perintah yang belum terkirim sebelum waktu ini kedaluwarsa |
| CONFIRM_TIMEOUT | `15s` | Perintah terkirim tanpa konfirmasi mesin menjadi `unconfirmed` |

Sebelum dipasang di server: ganti `API_KEY` dan set `DEV_ENDPOINTS=false`. Backend mencatat peringatan saat keduanya masih bawaan.

## Endpoint

Baca, tanpa kunci:

| Method | Path |
|---|---|
| GET | `/healthz` |
| GET | `/devices` |
| GET | `/devices/{outlet}/{machine}` |
| GET | `/devices/{outlet}/{machine}/events?limit=50` |

Perintah, dengan header `X-API-Key`:

| Method | Path | Isi |
|---|---|---|
| POST | `/devices/{outlet}/{machine}/find` | OLED berkedip |
| POST | `/devices/{outlet}/{machine}/reset` | Hentikan siklus, kembali INITIAL |
| GET | `/devices/{outlet}/{machine}/commands` | Riwayat perintah mesin |
| GET | `/commands/{id}` | Status satu perintah |

Khusus pengembangan (`DEV_ENDPOINTS=true`), body JSON:

| Path | Body |
|---|---|
| `POST /dev/devices/{o}/{m}/reserve` | `{"seconds":120,"code":"7K3Q","ref":"item1:1:r"}` |
| `POST /dev/devices/{o}/{m}/ready` | `{"course":1,"paid":10000,"ref":"item1:1","code":"7K3Q"}` |
| `POST /dev/devices/{o}/{m}/courtesy` | `{"course":1,"ref":"gratis:1"}` |
| `POST /dev/devices/{o}/{m}/speed` | `{"factor":60}` |
| `POST /dev/devices/{o}/{m}/sim` | `{"action":"door_open"}` |

`reserve` dan `ready` sengaja berada di `/dev`: pada tahap pesanan, keduanya hanya boleh dipicu oleh alur pembayaran, bukan dipanggil bebas.

## Siklus hidup perintah

```
pending -> sending -> sent -> confirmed
                         \-> rejected      (mesin menolak: CMD_REJECTED)
                         \-> unconfirmed   (tidak ada konfirmasi dalam CONFIRM_TIMEOUT)
pending -> expired                         (melewati COMMAND_TTL sebelum terkirim)
pending -> failed                          (gagal dikirim 5 kali)
```

Respons API: `202` untuk perintah baru, `200` dengan `"duplicate": true` bila `ref` yang sama dengan isi yang sama dikirim ulang, `409` bila `ref` sama tetapi isi berbeda.

Pemeriksaan di backend sebelum perintah masuk antrean: mesin ada (404), online (409), dan state mendukung perintah itu (409). Pemeriksaan ini memakai status terakhir yang diketahui, jadi mesin tetap pengambil keputusan akhir.

## Cara menguji

Lihat `tools/requests.http` (klik "Send Request" di VS Code), dan kontrak di `docs/mqtt-contract.md`.

Tanpa ESP32, jalankan simulator di terminal terpisah:

```bash
python tools/fake_machine.py --phase 3
```

`--phase 3` memperpanjang tiap fase tiga kali lipat supaya ada waktu menyuntikkan error di tengah siklus.

## Struktur

```
cmd/api/              titik masuk
internal/command/     antrean perintah: service, dispatcher, store, http
internal/device/      model, query, dan handler status mesin
internal/ingest/      pemrosesan pesan MQTT
internal/mqttx/       koneksi, subscribe, dan publisher
internal/db/          koneksi dan migrasi
```
