# Temu Rupa

Marketplace kerajinan berbahasa Indonesia. Go melayani antarmuka web dan API. PostgreSQL 17 menyimpan akun, sesi, produk, foto unggahan, stok, dan pesanan. Docker Compose menjalankan aplikasi dan database dalam dua kontainer. Seluruh aset web dan driver PostgreSQL disertakan.

## Menjalankan di komputer Anda

Siapkan Docker Engine atau Docker Desktop dengan Docker Compose v2 yang mendukung `up --wait`. Dari folder hasil ekstraksi, jalankan:

```sh
sh mulai.sh
```

Buka [http://localhost:8080](http://localhost:8080). Skrip membuat `.env` dengan sandi database acak pada pemakaian pertama, membangun aplikasi, dan menunggu pemeriksaan kesehatan. Enam produk contoh tersedia pada database baru di mode demo atau sandbox. Mode produksi dimulai tanpa produk contoh dan menarik produk perajin contoh jika database pernah dipakai untuk simulasi. Akun perajin contoh hanya tampil sebagai pemilik produk. Untuk mencoba pengelolaan produk, daftar dengan email dan kata sandi Anda, kemudian pilih **Toko saya → Tambah produk**.

| Aktivitas | Di aplikasi |
| --- | --- |
| Belanja | Cari nama produk atau perajin, pilih kategori, urutkan harga, buka detail, simpan favorit, atau tambah ke keranjang. |
| Menjual | Buka **Toko saya** untuk menambah, membaca, mengedit, dan menghapus produk milik akun Anda. Gunakan foto bawaan atau unggah JPG/PNG hingga 2 MB dan 5 megapiksel. |
| Checkout | Tentukan jumlah, masuk ke akun, lengkapi alamat domestik, periksa total, lalu buat pesanan. Ongkir termasuk dalam harga produk contoh. |
| Simulasi lokal | Dari pesanan baru, pilih **Simulasikan lunas** atau **Batalkan simulasi**. Pembatalan mengembalikan stok. |
| Pesanan dan penjualan | Pembeli membuka **Akun saya → Pesanan saya**. Penjual membuka **Toko saya → Penjualan** untuk melihat item, subtotal tokonya, dan alamat pengiriman setelah pembayaran terkonfirmasi. |

Keranjang dan favorit tersimpan di browser yang sama. Sesi akun, pesanan, dan transaksi tersimpan di database. Volume Docker `data` mempertahankan data ketika kontainer dibangun ulang. Skema dan katalog contoh dibuat sekali dalam transaksi.

```sh
docker compose ps
docker compose logs --tail=100 app
docker compose stop
docker compose start
```

Jika port 8080 sudah dipakai, misalnya atur `APP_PORT=8088` dan `APP_BASE_URL=http://localhost:8088` di `.env`, lalu jalankan kembali `sh mulai.sh`. Gunakan alamat yang sama persis dengan `APP_BASE_URL` di browser.

## Menghubungkan Midtrans Snap

| Mode di `.env` | Kegunaan | Kunci dan alamat |
| --- | --- | --- |
| `demo` | Simulasi lokal. Tidak memproses uang. | Asal aplikasi harus localhost atau alamat loopback. |
| `sandbox` | Pengujian dengan akun sandbox Midtrans Anda. | Server Key dan Signature Secret Key sandbox. URL HTTPS publik diperlukan agar webhook dapat diterima. |
| `production` | Pembayaran melalui merchant Midtrans aktif. | Kunci produksi dan `APP_BASE_URL` HTTPS publik. |

1. Di dashboard Midtrans pilih lingkungan yang sesuai. Ambil **Server Key** dan **Signature Secret Key** dari **Settings → Access Keys**. Server Key memerlukan akses pembuatan Snap Checkout dan pembacaan status Core API.
2. Arahkan domain HTTPS ke aplikasi melalui reverse proxy pada host Docker. Port bawaan aplikasi terikat ke `127.0.0.1:8080` dan port database berada di jaringan internal. Letakkan rahasia di `.env` di server atau secret manager deployment.
3. Untuk mencoba sandbox, atur nilai berikut di `.env`. Pertahankan `POSTGRES_PASSWORD` yang sudah dibuat. Ganti domain contoh dan kedua nilai kunci dengan milik merchant.

```dotenv
PAYMENT_MODE=sandbox
APP_BASE_URL=https://toko.example.id
MIDTRANS_SERVER_KEY=<server-key-sandbox>
MIDTRANS_SIGNATURE_KEY=<signature-secret-key-sandbox>
```

4. Di pengaturan notifikasi pembayaran Midtrans, isi **Payment Notification URL** dengan `https://toko.example.id/api/payments/midtrans`. Jalankan `sh mulai.sh` lagi setelah mengubah konfigurasi.
5. Beli satu produk uji. Periksa status di dashboard Midtrans dan **Pesanan saya → Periksa status**. Coba pembayaran berhasil serta kedaluwarsa sebelum mengaktifkan produksi.
6. Untuk pembayaran sungguhan, gunakan merchant aktif, ganti mode dan kedua kunci ke lingkungan produksi, lalu konfigurasikan URL notifikasi pada dashboard produksi. Setiap mode memiliki riwayat pesanan tersendiri. Gunakan database atau deployment terpisah untuk sandbox dan produksi sehingga data katalog dan stok juga terpisah.

Checkout mengarahkan pembeli ke halaman pembayaran Midtrans. Kredensial gateway ada di backend. Aplikasi tidak mengumpulkan nomor kartu atau CVV. Satu checkout dapat memuat produk beberapa penjual. Pembayaran masuk ke satu akun merchant Midtrans. Pencairan bagian masing-masing penjual dikelola oleh pemilik marketplace.

Dokumentasi resmi: [Snap Backend](https://docs.midtrans.com/reference/backend-integration) · [Access Keys](https://docs.midtrans.com/docs/access-keys) · [Notifikasi pembayaran](https://docs.midtrans.com/docs/https-notification-webhooks) · [Get Status](https://docs.midtrans.com/reference/get-transaction-status).

## Konsistensi transaksi dan akses

- Server membaca harga dan stok dari PostgreSQL, mencocokkan harga yang disetujui pembeli, mengunci baris produk dalam urutan ID, dan menyimpan seluruh pesanan dalam satu transaksi. Pembaruan bersamaan memakai nomor versi agar stok terbaru tidak tertimpa.
- Kunci checkout per pembeli mengembalikan nomor pesanan yang sama saat permintaan identik diulang. Tautan Snap yang berhasil dibuat disimpan dan dapat dibuka kembali dari **Pesanan saya**.
- Backend memeriksa tanda tangan SHA-512 notifikasi menggunakan Signature Secret Key, kemudian meminta status resmi ke Midtrans. Nomor pesanan, nominal, mata uang, serta status transaksi dan fraud diperiksa sebelum status lunas diberikan. Halaman kembali di browser membuka riwayat pesanan.
- Reservasi berlaku satu jam. Proses latar belakang memeriksa pembayaran tertunda. Notifikasi ganda tidak menggandakan pengurangan atau pengembalian stok. Jika Midtrans belum mengenal transaksi Snap setelah batas pembayaran dan tenggang 15 menit, stok dilepaskan. Ketika gateway tidak dapat dihubungi, pemeriksaan diulang. Pembayaran terlambat ditangani dengan pencadangan ulang atau status **perlu tinjauan stok** bila stok sudah habis.
- Jika pembayaran terkonfirmasi dengan status tinjauan, cocokkan stok dan transaksi pada dashboard merchant sebelum pengiriman. Pengembalian dana dimulai melalui Midtrans. Notifikasinya memperbarui riwayat pesanan. Stok barang yang sudah dibayar disesuaikan penjual setelah retur fisik bila diperlukan.
- Akun menggunakan PBKDF2-HMAC-SHA256 dengan salt acak dan 600.000 iterasi. Sesi memakai token acak yang disimpan sebagai hash, cookie HttpOnly, SameSite dan Secure pada HTTPS. Permintaan perubahan dari browser harus memiliki header aplikasi dan origin yang sesuai bila dikirim browser.
- Penjual hanya dapat mengubah produknya sendiri. Penghapusan menarik produk dari katalog sambil menyimpan rincian historis pesanan. Backend menormalkan foto unggahan menjadi JPEG.

## Menguji

Untuk menjalankan tes dengan PostgreSQL sementara melalui Docker:

```sh
sh uji.sh
```

Skrip memakai proyek Compose, jaringan, dan database uji tersendiri, menjalankan Go race detector, lalu membersihkan kontainer pengujian. Tes mencakup CRUD dan unggah foto, akses antarpenjual, harga berubah, checkout bersamaan, pembelian stok terakhir, pengembalian stok, verifikasi webhook, status tertunda hingga lunas, kedaluwarsa, dan refund. Permintaan gateway memakai server TLS pengganti Midtrans di dalam tes.

Jika memiliki instalasi Go 1.25+ dan PostgreSQL, Anda juga dapat menjalankan `go test -race -mod=vendor ./...` dengan `TEST_DATABASE_URL` menunjuk ke database uji dalam format URL PostgreSQL. Akun database uji perlu hak membuat dan menghapus skema. Tanpa variabel tersebut hanya pengujian yang tidak memerlukan PostgreSQL yang berjalan.

## Struktur

| Berkas | Isi |
| --- | --- |
| `main.go`, `auth.go` | Konfigurasi, migrasi, HTTP, autentikasi, dan sesi |
| `products.go`, `orders.go`, `payments.go` | CRUD, reservasi, pesanan, webhook, dan rekonsiliasi |
| `schema.sql`, `web/catalog.json` | Struktur PostgreSQL dan data awal |
| `web/` | Tampilan responsif, foto, font lokal, dan JavaScript |
| `Dockerfile`, `compose.yaml`, `mulai.sh` | Build dan layanan aplikasi |
| `*_test.go`, `compose.test.yaml`, `uji.sh` | Tes unit dan integrasi |
