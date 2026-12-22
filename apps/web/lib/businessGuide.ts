// Paths beginning with / are relative to /api. Other paths are scoped to the selected business.
export interface Guide {
  group: string
  title: string
  menu: string
  steps: string[]
  check: string
  endpoints: [string, string][]
  sample: [string, string, string]
}

export const guides: Guide[] = [
  {
    group: 'Sistem utama', title: 'Masuk dan memilih Usaha', menu: 'Masuk → Usaha saya',
    steps: [
      'Masukkan email dan kata sandi akun UMNIA. Jika baru pertama kali menggunakan aplikasi, daftarkan akun terlebih dahulu.',
      'Buka Usaha saya dan pilih nama yang sesuai. Pilih Tambah usaha hanya saat membuat Usaha baru.',
      'Jika Anda pegawai, gunakan email yang diundang Pemilik. Terima undangan sebelum mencari nama Usaha di daftar.'
    ],
    check: 'Saat berpindah akun, periksa nama Usaha di halaman Fitur agar transaksi tidak tercatat di tempat yang salah.',
    endpoints: [
      ['GET /healthz', 'Memeriksa apakah layanan menjawab.'],
      ['POST /auth/register', 'Kirim email dan password akun baru.'],
      ['POST /auth/login', 'Kirim email dan password. Simpan token hanya selama sesi.'],
      ['GET /workspaces', 'Daftar Usaha yang dapat diakses akun aktif.'],
      ['POST /workspaces', 'Kirim name untuk membuat Usaha.'],
      ['GET overview', 'Di Beranda usaha, pilih Perbarui ringkasan. Data mengikuti hak akses dan fitur aktif. rental menghitung sewa yang sudah diserahkan dan belum kembali. stock menghitung jenis barang aktif yang dilacak. finance dan pending khusus Pemilik. Pusat notifikasi menampilkan kondisi saat laporan dimuat. Buka pemberitahuan untuk meninjau atau menyelesaikan tugas, lalu perbarui ringkasan.'],
      ['GET /workspaces/{id}', 'Lihat nama, ID dan Pemilik Usaha.']
    ],
    sample: ['POST /auth/login', '{"email":"demo@example.invalid","password":"<kata sandi akun uji>"}','{"subject_id":"<UUID>","token":"<rahasia sesi>"}']
  },
  {
    group: 'Sistem utama', title: 'Undang dan kelola pegawai', menu: 'Anggota → Undang',
    steps: [
      'Sebagai Pemilik, isi email pegawai dan pilih peran sesuai tugasnya. Periksa hak akses sebelum mengirim undangan.',
      'Pengelola dapat mengundang staf. Staf operasional mengelola transaksi. Kasir melihat data. Pemeriksa dapat melihat anggota dan riwayat. Hanya Pemilik mengonfirmasi pembayaran.',
      'Berikan kode secara pribadi kepada penerima. Penerima masuk dengan email yang dituju lalu mengisi ID Usaha dan kode undangan.',
      'Di Anggota, pilih Edit pegawai untuk mengubah nama, peran atau status. Nonaktifkan akses pegawai yang berhenti lalu periksa status barunya.'
    ],
    check: 'Perubahan di sini berlaku untuk Usaha yang dipilih. Jika daftar berubah saat Anda mengeditnya, muat ulang daftar sebelum menyimpan lagi.',
    endpoints: [
      ['GET members?limit=20&offset=0','Baca members dan current_role. Ambil subject_id dan revision dari data terbaru.'],
      ['POST invites','Kirim email dan role berupa manager, operations, cashier atau auditor. Bagikan token hanya kepada penerima.'],
      ['POST /invites/accept','Penerima mengirim workspace_id dan token undangan.'],
      ['POST members/{subject_id}/update','Kirim display_name, role, status dan revision.']
    ],
    sample: ['POST invites', '{"email":"pegawai@example.invalid","role":"manager"}','{"id":"<UUID>","role":"manager","token":"<kode undangan>"}']
  },
  {
    group: 'Sistem utama', title: 'Periksa dan aktifkan modul', menu: 'Fitur → Pengaturan modul',
    steps: [
      'Baca deskripsi setiap fitur. Pilih Persewaan untuk mencatat sewa, Keuangan untuk pembayaran atau Stok untuk mencatat barang masuk dan keluar.',
      'Pemilik membuka Fitur → Langganan modul. Pilih paket dan metode pembayaran. Lewati pilihan promo untuk tarif normal. Jika tersedia, centang harga VIP sebelum memilih paket atau masukkan voucher. Tekan Periksa tagihan. Cocokkan jumlah dan tujuan sebelum membayar, lalu kirim nomor bukti untuk diperiksa Admin.',
      'Sewa berlaku untuk satu Usaha. Perpanjangan menambah waktu dari akhir sewa aktif. Setelah disetujui, cetak bukti pembayaran dan buka Fitur untuk mengaktifkan modul baru. Jika bukti ditolak, hubungi Admin sebelum membayar lagi. Data lama tetap tersimpan.',
      'Modul di Fitur lain masih berupa pratinjau. Hanya modul yang tersedia bagi Usaha yang bisa diaktifkan.',
      'Sebagai Pemilik, pilih modul yang sudah tersedia bagi Usaha. Periksa versinya lalu aktifkan.',
      'Pastikan status berubah menjadi aktif. Untuk pencatatan pembayaran sewa, periksa juga modul Keuangan.'
    ],
    check: 'Jika belum tersedia, hubungi pengelola layanan dengan nama Usaha dan nama modul. Membuat Usaha baru tidak menyelesaikan pembatasan akses.',
    endpoints: [
      ['GET subscriptions?page=1','Khusus Pemilik. Baca paket, level VIP, metode, diskon, pesanan, bukti dan masa aktif. Jika more benar, lanjutkan ke halaman berikutnya.'],
      ['POST subscriptions/trial','Kirim hanya id paket yang menawarkan trial_days. Konfirmasi satu kali per Usaha dan modul sebelum berlangganan. Buka Fitur untuk mengaktifkan modul. Tidak ada perpanjangan atau tagihan otomatis.'],
      ['POST subscriptions/quote','Kirim id paket dan channel. Sertakan salah satu dari discount (ID diskon) atau voucher (kode) jika ada. Pada paket gabungan, lines merinci tagihan setiap modul. Modul yang sudah dimiliki bernilai nol. Periksa amount, destination dan perkiraan masa aktif.'],
      ['POST subscriptions/cancel','Kirim id pengajuan Keuangan yang masih menunggu. Hubungi Admin lebih dahulu jika sudah membayar.'],
      ['POST subscriptions/checkout','Kirim pilihan yang sama beserta revision, amount sebagai teks rupiah bulat dan reference sesuai bukti. Status pending berarti menunggu Admin. Untuk perubahan edisi, periksa credit (nilai sisa), carried (saldo lama), applied (kredit terpakai), remaining (saldo berikutnya) dan batas persetujuan quote_until. Kedua arah langsung berlaku setelah disetujui. Jika terjadi gangguan, periksa riwayat sebelum mencoba lagi.'],
      ['GET modules','Baca katalog dan versi modul.'],
      ['GET module-key','Pemilik membuka Fitur → Hubungkan aplikasi lain dengan kunci API. Periksa masa berlaku. Kunci lama tidak dapat ditampilkan kembali.'],
      ['PUT module-key','Gunakan action issue atau rotate dengan days 7, 30 atau 90. Untuk rotate atau revoke sertakan revision terbaru. Simpan token saat diterbitkan. Mengganti atau mencabut kunci langsung menghentikan akses lama.'],
      ['GET /external/v1/workspaces/{id}/modules','Kirim Authorization: Bearer diikuti kunci API melalui HTTPS. Hanya daftar modules berisi module_id dan status active. Tidak ada parameter atau halaman tambahan. Batas 60 kali per menit. Kode 401 berarti kunci salah atau tidak berlaku. Jika 429, tunggu hingga menit berikutnya.'],
      ['GET finance/edition-preview','Di Fitur, pilih Bandingkan dengan Keuangan Lengkap lalu Lihat pratinjau keuangan. Pemilik dengan Keuangan Sederhana aktif dapat memeriksa saldo rupiah, contoh debit dan kredit, hak akses serta ketergantungan fitur. Untuk Lengkap pilih Jurnal buku kas. report.journal hanya memuat 20 catatan terbaru saat Lengkap aktif. Contoh mengecualikan transaksi yang dibatalkan. Tidak ada perubahan edisi atau posting jurnal.'],
      ['GET modules/{module_id}','Baca status pemasangan modul tertentu.'],
      ['POST modules/{module_id}/activate','Kirim version yang sesuai dengan katalog dan hak Usaha.']
    ],
    sample: ['POST modules/{module_id}/activate', '{"version":"0.1.0"}','{"module_id":"rental.basic","status":"active"}']
  },
  {
    group: 'Sistem utama', title: 'Pelanggan dan barang', menu: 'Pelanggan → Barang',
    steps: [
      'Di Pelanggan, cari nama dahulu untuk menghindari data ganda. Jika belum ada, pilih Tambah pelanggan. Isi nama dan kontak yang tersedia lalu pilih Simpan pelanggan.',
      'Untuk menagih, pilih Sudah jatuh tempo pada bagian Tampilkan lalu tekan Cari. Periksa usulan pembayaran sebelum menghubungi pelanggan. Atur ulang untuk melihat semua pelanggan.',
      'Pilih nama pelanggan untuk melihat profilnya. Buka Sewa untuk melihat denda dan sisa tagihan per barang. Pembayaran menampilkan transaksi yang disetujui dan dibatalkan. Deposit dan Penagihan memiliki riwayat terpisah.',
      'Di Barang, buat jenis barang, misalnya Kamera, kode KAM01 dan satuan unit. Gunakan kode berbeda untuk setiap jenis.',
      'Untuk memperbaiki nama pilih Edit. Pilih Hapus hanya bila data memang tidak diperlukan. Periksa transaksi terkait jika penghapusan ditolak.'
    ],
    check: 'Barang adalah jenis produk. Dua kamera yang sama cukup memiliki satu jenis barang dan dua nomor seri berbeda di menu Unit.',
    endpoints: [
      ['GET customers','Lihat daftar pelanggan.'], ['POST customers','Kirim display_name dan bila perlu contact berisi whatsapp, email dan address.'],
      ['POST customers/search?limit=20&offset=0','Kirim search dan filter. Pilih all untuk semua nama. Pengelola data dapat mencari kontak dan memilih contact atau no_contact. Jika Persewaan dan Keuangan aktif, pengelola dapat memilih outstanding (sisa tagihan rupiah), overdue (jatuh tempo sejak akhir sewa) atau pending (menunggu persetujuan). Excel mengikuti hasil pencarian tanpa menyertakan kontak.'],
      ['POST customers/import','Di Pelanggan, buka Impor pelanggan dari Excel. Cocokkan judul kolom lalu periksa pratinjau. Kirim rows berisi 1 hingga 200 objek name dan contact dengan confirm bernilai false. Perbaiki semua issues. Kirim ulang data yang sama dengan confirm bernilai true setelah pengguna menekan Simpan. Nama ganda membatalkan seluruh impor.'],
      ['POST customers/search/export?offset=0','Kirim search dan filter seperti pada pencarian. Setiap permintaan mengambil hingga 5.000 pelanggan tanpa nomor WhatsApp, email, atau alamat. Lanjutkan offset sebesar 5.000 jika halaman penuh.'],
      ['POST customers/{customer}/contact','Buka profil pelanggan lalu pilih Tambah kontak atau Edit kontak. Kirim whatsapp, email, address dan revision dari contact pada profil. Gunakan teks kosong untuk menghapus isian atau untuk revision saat contact masih null. Jika data berubah, muat ulang profil sebelum mengedit lagi.'],
      ['GET customers/{customer}/profile?page=1','Profil dan saldo deposit rupiah. Pengelola data dengan Persewaan aktif dapat melihat 10 sewa per halaman. Jika Keuangan aktif, due_minor menghitung piutang rupiah setelah serah terima, termasuk barang yang sudah kembali.'],
      ['GET customers/{customer}/payments?page=1','Riwayat pembayaran sewa yang disetujui. Jika reversed_at terisi, pembayaran sudah dibatalkan. Perlu akses pengelola, Persewaan dan Keuangan aktif.'],
      ['GET customers/{customer}/collections?page=1','Riwayat penagihan internal dengan akses yang sama. Setiap catatan memuat jadwal saat dicatat. Buka sewa untuk melihat jadwal terkini. Gunakan has_more untuk mengambil halaman berikutnya.'],
      ['POST customers/{record}/edit','Kirim prior_name dan name baru.'], ['POST customers/{record}/delete','Kirim prior_name sebagai pemeriksaan nama lama.'],
      ['GET catalog/items','Lihat barang, sku dan unit.'],['POST catalog/items','Kirim sku, name dan unit.'],
      ['POST catalog/items/import','Di Barang, pilih Impor barang dari Excel. Gunakan kolom kode barang (sku), nama barang (name), dan satuan (unit). Periksa 1–200 baris dalam rows dengan confirm bernilai false. Jika semua baris siap, tombol Simpan mengirim ulang dengan confirm bernilai true. Kode yang sama membatalkan seluruh impor. Huruf besar dan kecil dibedakan. Stok, nomor unit, dan tarif tidak ikut berubah.'],
      ['POST catalog/items/{record}/edit','Kirim prior_revision, name, sku dan unit.'],['POST catalog/items/{record}/delete','Kirim prior_revision dari daftar terbaru.']
    ],
    sample: ['POST catalog/items', '{"sku":"KAM01","name":"Kamera","unit":"unit"}','{"id":"<UUID>","sku":"KAM01","name":"Kamera","unit":"unit"}']
  },
  {
    group: 'Persewaan', title: 'Tarif, unit dan kelengkapan', menu: 'Tarif → Unit',
    steps: [
      'Pilih barang, isi harga tanpa pemisah ribuan, lalu pilih hari, minggu atau bulan. Contohnya, 10000 berarti Rp10.000,00 per periode.',
      'Sehari dihitung 24 jam, seminggu 7 hari, sebulan mengikuti kalender Jakarta. Periksa jumlah periode di Penawaran harga sebelum menyetujui.',
      'Buka Unit, pilih barang dan isi nomor seri unik untuk setiap benda fisik. Untuk satu set, catat kode, nama dan nilai tiap kelengkapan sebelum diserahkan.'
    ],
    check: 'Jika harga belum muncul, periksa barang dan waktu berlaku tarif. Perubahan tarif tidak mengganti harga yang sudah disepakati.',
    endpoints: [
      ['POST prices/import','Di Tarif, buka Impor tarif dari Excel tanpa memilih barang pada formulir. Gunakan contoh Excel. Pilih Periksa untuk memeriksa semua halaman. Perbaiki baris bermasalah di Excel dan unggah ulang sebelum menyimpan seluruh berkas. Tarif baru berlaku saat disimpan dan tidak mengganti tarif aktif atau terjadwal. Kirim 1–200 rows berisi sku, amount_minor (teks rupiah bulat tanpa pemisah) dan billing_period (day, week, month) dengan confirm bernilai false. Jika semua issues kosong, kirim ulang rows yang sama beserta targets dari pratinjau dan confirm bernilai true setelah menekan Simpan. Jika menerima 409, periksa ulang barang.'],
      ['GET prices','Daftar tarif lintas barang.'],['GET catalog/items/{item_id}/prices','Riwayat tarif barang.'],
      ['POST catalog/items/{item_id}/prices','Kirim amount_minor, currency dan billing_period berupa day, week atau month. Jadwal opsional memakai valid_from dan valid_to.'],
      ['POST catalog/items/{item_id}/prices/{price_id}/edit','Kirim amount_minor, currency dan billing_period baru.'],['POST catalog/items/{item_id}/prices/{price_id}/remove','Kirim {} untuk menghentikan tarif terpilih.'],
      ['POST assets/import','Di Unit, buka Impor unit dari Excel. Pratinjau menampilkan 10 baris per halaman. Periksa dan Simpan berlaku untuk semua halaman. Jika ada kesalahan, hanya baris bermasalah yang ditampilkan. Cocokkan nomornya di Excel, perbaiki, lalu unggah ulang. Masukkan kode barang dan nomor unit yang unik dalam Usaha. Gunakan format teks agar angka nol di depan tetap terbaca. Hanya unit baru yang layak pakai. Kirim 1–200 rows berisi sku, serial dan condition opsional (ready) dengan confirm bernilai false. Perbaiki semua issues. Setelah menekan Simpan, kirim ulang rows yang sama beserta targets dari pratinjau dan confirm bernilai true. Jika menerima 409, periksa kembali barang. Satu kesalahan membatalkan seluruh impor.'],
      ['GET assets','Kondisi unit ditandai ready (baik), damaged (rusak) atau lost (hilang). Untuk memeriksa waktu sewa, buka Unit → Cek jadwal.'],
      ['GET assets/{asset_id}/availability','Isi waktu mulai dan selesai dalam WIB, lalu pilih Periksa ketersediaan. Contoh parameter untuk 08.00–10.00 WIB adalah ?starts_at=2027-01-10T01:00:00Z&ends_at=2027-01-10T03:00:00Z. Hasil available berlaku saat diperiksa. Periode yang sudah berakhir dan barang yang diarsipkan tidak tersedia. Unit yang sedang dipinjam, rusak, hilang atau dipesan untuk waktu yang bertabrakan juga tidak tersedia. Pemeriksaan ini tidak memesan unit.'],
      ['GET assets/{asset_id}/recoveries','Pilih Unit → Riwayat kondisi untuk melihat hingga 20 kejadian terakhir.'],
      ['POST assets/{asset_id}/recoveries','Pemilik dengan Persewaan aktif memeriksa unit, mengisi catatan, mencentang kelayakan dan memilih Simpan pemeriksaan. Kirim rental_contract_id dari riwayat terkini dan note (1–500 karakter). Jika menerima 409, muat ulang riwayat. Tagihan tidak berubah.'],['POST assets','Kirim catalog_item_id dan serial.'],
      ['GET assets/{asset_id}/components','Baca revision dan daftar items.'],['POST assets/{asset_id}/components','Kirim expected_revision dan items berisi code, name dan asset_cost_idr.']
    ],
    sample: ['POST catalog/items/{item_id}/prices', '{"amount_minor":"10000","currency":"IDR","billing_period":"day"}','{"id":"<UUID>","amount_minor":"10000","billing_period":"day"}']
  },
  {
    group: 'Persewaan', title: 'Buat sewa dan sepakati harga', menu: 'Draf sewa → Riwayat draf → Lihat harga',
    steps: [
      'Pilih pelanggan dan barang, lalu isi waktu mulai dan selesai. Pastikan waktu selesai sesudah waktu mulai. Periksa dan simpan draf.',
      'Buka Lihat harga pada draf yang sesuai. Bandingkan tarif, jumlah periode dan total. Dua hari penuh dengan tarif Rp10.000,00 per hari menghasilkan Rp20.000,00.',
      'Jika penawaran sudah sesuai, catat kesepakatan harga. Buka kembali draf untuk memastikan nominal tetap sama sebelum melanjutkan.'
    ],
    check: 'Jika tarif berubah saat Anda memeriksa draf, muat ulang harga dan minta persetujuan kembali atas nominal terbaru.',
    endpoints: [
      ['GET rental/contracts','Daftar draf dan periode sewanya.'],
      ['POST rental/contracts','Kirim customer_id, catalog_item_id, starts_at dan ends_at.'],
      ['GET rental/contracts/{draft_id}/quote','Tampilkan penawaran. Gunakan ?price_basis=current untuk tarif saat ini.'],
      ['POST rental/contracts/{draft_id}/accept-price','Kirim expected_price_version_id dan expected_total_minor sesuai penawaran. Sertakan price_basis bernilai current jika memilih tarif saat ini.'],
      ['GET rental/contracts/{draft_id}/agreed-price','Baca harga yang sudah disepakati.']
    ],
    sample: ['POST rental/contracts', '{"customer_id":"<UUID>","catalog_item_id":"<UUID>","starts_at":"2027-01-05T02:00:00Z","ends_at":"2027-01-07T02:00:00Z"}','{"id":"<UUID>","starts_at":"2027-01-05T02:00:00Z","ends_at":"2027-01-07T02:00:00Z"}']
  },
  {
    group: 'Persewaan', title: 'Pesan, serahkan dan terima kembali unit', menu: 'Draf sewa → Serah terima',
    steps: [
      'Cocokkan draf dan nomor seri. Pesan unit untuk periode draf. Jika sudah dipesan pelanggan lain, pilih unit berbeda.',
      'Saat pelanggan mengambil barang, periksa kelengkapan bersama lalu catat penyerahan unit yang sudah dipesan.',
      'Saat kembali, pilih Utuh, Rusak atau Hilang. Untuk set, tandai bagian yang benar-benar diterima dan cara pengembaliannya. Periksa sisa kelengkapan sebelum menyelesaikan.'
    ],
    check: 'Untuk tukar barang, siapkan draf pengganti dengan harga disepakati dan unit dipesan. Jika lebih murah, selisih mengurangi sisa tagihan terlebih dahulu. Hanya sisanya yang masuk deposit.',
    endpoints: [
      ['GET rental/holds','Periksa pemesanan dan ID unit.'],['POST rental/contracts/{draft_id}/holds','Kirim asset_id untuk memesan unit.'],
      ['GET rental/contracts/{draft_id}/custody','Baca status serah terima.'],['POST rental/contracts/{draft_id}/handover','Kirim asset_id dan hold_id.'],
      ['POST rental/contracts/{draft_id}/return','Kirim outcome berupa returned, damaged atau lost.'],
      ['GET rental/contracts/{draft_id}/component-returns','Periksa kelengkapan yang belum kembali.'],
      ['POST rental/contracts/{draft_id}/component-returns','Kirim item_codes, outcome serta method pickup atau shipping bila diterima. Isi courier_handover_date bila kebijakan memerlukannya.'],
      ['GET rental/contracts/{draft_id}/exchange','Periksa pilihan pengganti dan selisih harga.'],
      ['POST rental/contracts/{draft_id}/exchange','Kirim replacement_draft dan replacement_hold dari pilihan pengganti.']
    ],
    sample: ['POST rental/contracts/{draft_id}/holds', '{"asset_id":"<UUID>"}','{"id":"<UUID>","asset_id":"<UUID>"}']
  },
  {
    group: 'Persewaan', title: 'Keterlambatan dan kerusakan', menu: 'Draf sewa → Pengaturan denda · Draf sewa → Serah terima',
    steps: [
      'Sebagai Pemilik, buka pengaturan denda. Tentukan dasar tarif, aturan per set, pembulatan dan tanggal acuan pengiriman.',
      'Periksa contoh hitungan sebelum menyimpan. Cocokkan tanggal pengembalian dengan waktu selesai sewa.',
      'Jika rusak, catat kondisi saat pengembalian. Pada Denda kerusakan, isi nilai hasil pemeriksaan dan uraikan kerusakan. Periksa nominal sebelum menyimpan.'
    ],
    check: 'Pisahkan nominal kerusakan dari keterlambatan agar tagihan mudah dijelaskan kepada pelanggan.',
    endpoints: [
      ['GET rental/late-fee-settings','Periksa revision dan kebijakan aktif.'],
      ['POST rental/late-fee-settings','Kirim expected_revision, method, rate_value, set_rule, rounding_enabled dan courier_date_basis.'],
      ['GET rental/contracts/{draft_id}/loss-assessment','Lihat status usulan biaya kehilangan.'],
      ['POST rental/contracts/{draft_id}/loss-assessment','Petugas mengirim amount_minor dan reason. Pemilik mengirim proposal_id dan approved untuk menyetujui atau menolak. Saat unit ditemukan dan diperiksa, biaya dibatalkan dan kelebihan masuk deposit.'],
      ['GET rental/contracts/{draft_id}/damage-assessment','Lihat penilaian kerusakan.'],
      ['POST rental/contracts/{draft_id}/damage-assessment','Kirim amount_minor sebagai bilangan bulat dan reason.']
    ],
    sample: ['POST rental/contracts/{draft_id}/damage-assessment', '{"amount_minor":75000,"reason":"Penggantian tutup lensa yang retak"}','{"amount_minor":75000,"reason":"Penggantian tutup lensa yang retak"}']
  },
  {
    group: 'Keuangan', title: 'Laba rugi dan pengeluaran', menu: 'Fitur → Keuangan Sederhana → Laba rugi & pengeluaran',
    steps: [
      'Sebagai Pemilik, pilih bulan laporan. Penerimaan mencakup pembayaran sewa dalam rupiah setelah koreksi. Deposit dan kembalian tidak menambah penerimaan.',
      'Pilih jenis transaksi. Masukkan jumlah positif dan keterangan. Pilih Periksa dulu. Jika kas akan defisit, periksa jumlahnya dan centang persetujuan sebelum Simpan. Tanggal pencatatan mengikuti waktu Jakarta saat disimpan.',
      'Untuk membatalkan biaya yang keliru, pilih Koreksi pada baris asal dan tulis alasannya. Nominal lama tetap terlihat. Jika perlu, catat biaya yang benar secara terpisah.'
    ],
    check: 'Laba berbasis kas adalah penerimaan dikurangi pengeluaran bersih. Koreksi memengaruhi bulan saat disimpan. Dana awal dicatat sebagai Modal masuk. Pokok utang dan piutang pinjaman dihitung terpisah dari laba. Tanyakan kepada Asisten AI mengapa usaha rugi untuk meninjau bulan berjalan.',
    endpoints: [
      ['GET rental/contracts/{draft_id}/collections?page=1','Pembayaran → Riwayat penagihan → Buka riwayat penagihan. Pemilik dan pengelola data dapat melihat 10 catatan per halaman untuk sewa rupiah setelah serah terima. Persewaan dan Keuangan harus aktif. Jadwal terbaru terlihat di Piutang sewa dan Excel. Catatan internal tidak ikut dicetak.'],
      ['POST rental/contracts/{draft_id}/collections','Isi hasil penagihan (note, maksimal 500 karakter). Gunakan revision dan outstanding_minor terbaru dari GET. Isi follow_up untuk menghubungi kembali dan promised_on untuk janji pelunasan dalam format YYYY-MM-DD (WIB). Kirim teks kosong untuk membatalkan tanggal. Simpan catatan penagihan menambah riwayat tanpa mengubah saldo atau jatuh tempo. Jika ditolak, muat ulang dan periksa tagihan. Tagihan lunas dan pembayaran yang menunggu persetujuan tidak dapat ditagih.'],
      ['GET finance/edition-preview','Pemilik dengan Keuangan Sederhana aktif dapat membuka Fitur → Bandingkan dengan Keuangan Lengkap → Lihat pratinjau keuangan. Kirim tanpa parameter. Periksa entitled (hak akses), dependency_conflict (kendala modul lain), report.cash_minor (saldo kas dalam rupiah, bisa negatif) dan report.entries (contoh pasangan debit dan kredit). Cocokkan pembayaran sewa dan deposit secara terpisah. Pratinjau tidak mengubah pembukuan, harga, atau edisi.'],
      ['GET finance/receivables?page=1','Buka Keuangan → Laba rugi & pengeluaran → Piutang sewa. Posisi terkini dalam rupiah untuk Pemilik dengan Keuangan dan Persewaan aktif. Setiap halaman berisi hingga 20 sewa yang sudah diserahkan dan belum lunas. Umur dihitung dari tanggal serah terima dalam WIB. Jatuh tempo mengikuti akhir periode sewa, meskipun barang sudah kembali. Pilih Buka pembayaran → Lihat invoice dan kuitansi → Invoice sewa → Pengingat pembayaran. Periksa nominal dan pilih apakah rekening perlu disertakan. Tekan Salin pengingat lalu tempel di WhatsApp setelah memeriksa penerima. Pesan tidak dikirim otomatis. Pengingat tidak tersedia untuk kuitansi, tagihan lunas atau pembayaran yang masih menunggu persetujuan Pemilik.'],
      ['GET finance/receivables/export?page=1','Unduh Excel piutang untuk semua halaman hingga 10.000 sewa. outstanding_minor adalah sisa tagihan. matured_minor adalah sisa yang sudah jatuh tempo. partial_count menghitung sewa yang baru dibayar sebagian. Pengingat di beranda mencakup tagihan jatuh tempo serta tujuh hari ke depan, kecuali yang menunggu persetujuan pembayaran.'],
      ['GET finance/deposits?month=2026-01&page=1','Pemilik dengan Keuangan Sederhana aktif dapat melihat Deposit pelanggan di Laba rugi & pengeluaran. Pilih bulan WIB. Saldo awal ditambah deposit masuk dikurangi deposit keluar harus sama dengan saldo akhir. Baris pelanggan diurutkan dari yang perlu diperiksa, lalu saldo akhir terbesar. Periksa selisih melalui Riwayat deposit. Saldo yang belum dipakai masih menjadi hak pelanggan.'],
      ['GET finance/deposits/export?month=2026-01&page=1','Unduh Excel deposit mengambil semua pelanggan dalam satu laporan, hingga 10.000 pelanggan. Gunakan halaman 1 untuk ekspor. Nilai dalam rupiah utuh. sources merinci asal mutasi. rows memuat saldo tiap pelanggan. difference_minor adalah hasil perhitungan dikurangi saldo akhir. issues menghitung pelanggan dengan selisih atau saldo negatif.'],
      ['GET finance/results?month=2026-12&page=1','Pilih tahun-bulan dan halaman mulai dari 1. Maksimal 20 catatan per halaman. Saat Persewaan aktif, incidents merangkum barang rusak dan hilang menurut tanggal pencatatan WIB. Nilai modal diambil dari isi set saat diserahkan. Unit tanpa rincian dan komponen bernilai nol dihitung sebagai modal belum diketahui. Denda mengikuti bulan penilaian. Pemulihan unit tidak menghapus kejadian lama. income_minor, expense_minor dan net_minor mencakup seluruh bulan. opening_minor, incoming_minor, outgoing_minor dan closing_minor menunjukkan saldo awal, kas masuk, kas keluar dan saldo akhir bulan WIB. cash_minor, debt_minor, receivable_minor dan parties menunjukkan posisi terkini. annual membandingkan penerimaan dan pengeluaran sejak Januari hingga bulan pilihan dengan periode yang sama tahun lalu. Pilih Desember untuk laporan setahun penuh. Di Laporan tahunan dan simulasi, sesuaikan persentase perubahan terhadap rata-rata tiap bulan termasuk bulan kosong. AI dapat menjelaskan hasil tanpa mengubah transaksi. trend berisi perubahan kas enam bulan sampai bulan pilihan. schedule memuat sisa pinjaman bertanggal dan days_left menurut WIB saat laporan dimuat. Pilih Unduh ringkasan Excel untuk menyimpan laporan.'],
      ['POST finance/budgets','Pemilik mengirim Idempotency-Key UUID, month (YYYY-MM), revision dari budget_revision terakhir dan amount_minor berupa teks rupiah. Nilai 0 menonaktifkan anggaran. Jika ada konflik, perbarui laporan sebelum mengubah anggaran. available_minor negatif berarti melebihi anggaran.'],
      ['POST finance/expenses','Kirim Idempotency-Key berupa UUID. Gunakan kembali kunci yang sama saat mencoba ulang. Untuk expense, category opsional berisi supplies, transport, utilities, maintenance, rent, wages, marketing atau other. Koreksi mengikuti kategori asal. Gunakan kind expense, capital, borrow, repay, lend atau collect. Isi party dengan nama yang sama persis untuk pinjaman dan pelunasannya. Nama wajib untuk pinjaman baru. Tambahkan due_date (YYYY-MM-DD, opsional) saat borrow atau lend untuk pengingat di laporan. Pelunasan mengurangi pinjaman tertua per pihak dan jenis lebih dahulu. Nama kosong saat pelunasan merujuk ke saldo lama tanpa nama. Saat koreksi gunakan pihak asal. Untuk pengurangan kas yang menghasilkan defisit, sertakan approved_balance berupa teks saldo negatif yang disetujui Pemilik. Sertakan reason dan salah satu dari amount_minor (teks rupiah bulat positif) atau reverses_id (UUID pengeluaran asal).']
    ],
    sample: ['POST finance/expenses','{"amount_minor":"25000","reason":"Ongkos kirim"}','{"id":"<UUID>"}']
  },
  {
    group: 'Keuangan', title: 'Pembayaran, persetujuan dan deposit', menu: 'Draf sewa → Pembayaran → Ringkasan pembayaran',
    steps: [
      'Cocokkan pelanggan, tagihan tersisa dan uang diterima. Pilih tunai, transfer, atau saldo deposit. Untuk deposit, masukkan sebagian atau seluruh sisa tagihan sesuai saldo pelanggan. Saldo dipotong setelah persetujuan Pemilik dan dikembalikan jika pembayaran dibatalkan. Lihat Pelanggan lalu Riwayat deposit untuk memeriksa mutasi. Untuk tagihan Rp20.000,00 yang dibayar tunai Rp40.000,00, tentukan apakah selisih Rp20.000,00 menjadi kembalian atau deposit. Kelebihan transfer menjadi deposit. Untuk memakai saldo, kirim method deposit dan currency IDR tanpa tendered_minor atau excess_action.',
      'Periksa lalu kirim usulan. Pemilik dapat mengonfirmasi sendiri. Untuk usulan pegawai, Pemilik membuka Pembayaran pada draf yang sama dan menyetujui usulan setelah memeriksa bukti.',
      'Periksa pembayaran tercatat dan sisa tagihan. Lihat saldo deposit di Pelanggan. Jika perlu koreksi, pilih penyesuaian saldo dan isi alasan.'
    ],
    check: 'Gunakan Ringkasan pembayaran untuk melihat total per mata uang. Usulan menunggu persetujuan belum berarti pembayaran tercatat.',
    endpoints: [
      ['GET / POST rental/document-profile','Pemilik membuka Persewaan → Profil dokumen sewa. Isi kontak, logo, rekening, catatan atau tanda tangan lalu simpan. Semua opsional. Kirim seluruh isian beserta revision dari GET. Gunakan teks kosong untuk menghapus isian dan PNG dalam Base64 tanpa awalan untuk gambar (maksimal 512 × 512 piksel dan 128 KB per gambar). Jika mendapat 409, muat ulang dan periksa perubahan. Cetak ulang memakai profil terbaru.'],
      ['GET rental/contracts/{draft_id}/documents','Pemilik atau petugas yang dapat mengelola data membuka Pembayaran → Lihat invoice dan kuitansi. Persewaan dan Keuangan harus aktif. Pilih invoice setelah barang diserahkan atau kuitansi untuk pembayaran yang disetujui. Pilih Cetak atau simpan PDF lalu tujuan printer atau Simpan sebagai PDF. Matikan header dan footer browser agar alamat halaman tidak ikut tercetak.'],
      ['GET rental/contracts/{draft_id}/payments','Baca riwayat, usulan dan sisa tagihan.'],
      ['POST rental/contracts/{draft_id}/payment-proposals','Kirim amount_minor, currency, method dan reference. Cantumkan tendered_minor serta excess_action berupa change atau deposit untuk kelebihan bayar.'],
      ['POST rental/contracts/{draft_id}/payment-proposals/{proposal_id}/approvals','Pemilik mengirim {} untuk menyetujui.'],
      ['POST rental/contracts/{draft_id}/payments/{payment_id}/reversal-proposals','Koreksi pencatatan dengan reason. Tidak mengirim dana ke pelanggan.'],
      ['GET reversal-proposals/{proposal_id}/evidence','Pemilik atau pengusul membuka Bukti koreksi pada riwayat pembayaran. Periksa apakah gambar sesuai dengan alasan koreksi.'],
      ['POST reversal-proposals/{proposal_id}/evidence','Sebelum disetujui, pengusul dapat menyimpan satu gambar lewat png (base64, maksimal 512 × 512 piksel dan 128 KB). Bukti tidak bisa diganti. Untuk mengirim ulang salinan tersimpan, gunakan {"publish":true}. Ini tidak mengubah saldo.'],
      ['POST rental/contracts/{draft_id}/payments/{payment_id}/reversal-proposals/{proposal_id}/approvals','Pemilik mengirim {}. Jika respons 409 berisi projected_balance negatif, tampilkan defisit dan minta persetujuan Pemilik. Setelah disetujui, kirim ulang dengan header X-Approved-Balance sesuai nilai tersebut.'],
      ['GET customers/{customer}/deposit-history?limit=20&offset=0','Baca saldo rupiah dan mutasi terbaru. delta_minor bernilai positif untuk penambahan dan negatif untuk pengurangan. Gunakan has_more untuk halaman berikutnya.'],
      ['POST customers/{customer}/deposit-adjustments','Kirim direction berupa credit atau debit, amount_minor dan reason.'],
      ['GET finance/summary','Baca currencies untuk ringkasan per mata uang.']
    ],
    sample: ['POST rental/contracts/{draft_id}/payment-proposals', '{"amount_minor":"20000","currency":"IDR","method":"cash","reference":null,"tendered_minor":"40000","excess_action":"change"}','{"id":"<UUID>","amount_minor":"20000","method":"cash"}']
  },
  {
    group: 'Stok', title: 'Barang masuk, keluar dan koreksi', menu: 'Stok → Riwayat mutasi',
    steps: [
      'Aktifkan Stok Sederhana di Fitur. Pilih barang dari katalog. Catat Barang masuk untuk penerimaan atau Barang keluar untuk pengeluaran.',
      'Isi jumlah positif dalam satuan barang dan referensi sumber, misalnya nomor nota. Periksa arah perubahan lalu simpan.',
      'Cocokkan saldo dengan jumlah fisik. Jika salah, pilih pembalikan pada mutasi asal, isi alasan lalu catat kembali jumlah yang benar.'
    ],
    check: 'Jika menu Stok tidak muncul, periksa status modul. Perubahan stok berbeda dari pencatatan nomor seri di menu Unit.',
    endpoints: [
      ['GET inventory/stock','Baca saldo quantity per catalog_item_id.'],
      ['GET inventory/movements','Riwayat mutasi beserta referensi sumber.'],
      ['POST inventory/movements','Kirim kind receipt atau issue dengan quantity. Untuk reversal sertakan reverses_id dan reason sebagai pengganti quantity.']
    ],
    sample: ['POST inventory/movements', '{"catalog_item_id":"<UUID>","kind":"receipt","quantity":"5","source_reference":"NOTA-012"}','{"id":"<UUID>","kind":"receipt","delta":"5"}']
  },
  {
    group: 'AI dan simulasi', title: 'Bertanya dan berlatih tanpa mengubah data', menu: 'Asisten AI · Simulasi',
    steps: [
      'Pemilik dan Pengelola dapat membuka Asisten AI → Pengaturan AI. Gunakan AI UMNIA atau pilih Kunci sendiri (BYOK), tentukan penyedia, isi ID model dan kunci API, lalu simpan. Penyedia menerima pertanyaan dan data terkait serta dapat mengenakan biaya. Kembali ke AI UMNIA untuk menghapus kunci dari Usaha.',
      'Di Asisten AI, sebutkan pertanyaan secara spesifik, misalnya “Tampilkan penyewa dan nilai kontrak aktif”. Periksa sumber jawaban dan periode yang ditampilkan.',
      'Sebagai Pemilik, pilih Periksa piutang sewa dan kirim pertanyaan. Di jawaban terakhir, pilih Lihat piutang dan unduh Excel. Cocokkan posisi terbaru dan usulan pembayaran, lalu pilih Unduh Excel piutang jika ada tagihan. Nama pada laporan tidak ikut dikirim ke AI.',
      'Jika asisten menawarkan pengisian, periksa setiap kolom sebelum menekan Simpan. Tindakan yang disimpan dari chat mengubah data Usaha.',
      'Untuk latihan, buka Simulasi. Pilih kelompok modul, materi tur dan sumber contoh yang tersedia. Jalankan tur, ikuti petunjuk menu dan aktifkan narasi Indonesia bila tersedia.'
    ],
    check: 'Hasil proyeksi simulasi hanya perkiraan. Jika pilihan kurang lengkap, periksa modul aktif, izin akun dan ketersediaan layanan AI.',
    endpoints: [
      ['GET ai-settings','Pemilik dan Pengelola dapat membaca mode, provider, model dan byok_available tanpa melihat kunci. Bagian usage merangkum permintaan per layanan dan model sejak awal bulan WIB. Token hanya dijumlahkan untuk permintaan dengan laporan lengkap.'],
      ['PUT ai-settings','Kirim mode byok dengan provider openai atau deepseek, model dan api_key baru. Kirim hanya mode managed untuk menghapus kunci.'],
      ['GET ai-chat','Baca configured, sources, route dan izin tindakan.'],['POST ai-chat','Kirim message, history dan route dari GET ai-chat. Jika Persewaan dan Keuangan aktif, Pemilik dapat menanyakan piutang sewa, nominal jatuh tempo serta jumlah tagihan yang perlu ditindaklanjuti. Ringkasan ini tidak mengirim identitas pelanggan. Untuk simulasi Pemilik, tambahkan objek scenario dengan through (YYYY-MM hingga bulan berjalan), income_minor dan expense_minor (teks total rupiah sejak Januari, minimal nol), income_change dan expense_change (persen bulat dari -100 hingga 100). Server menghitung rata-rata dan membulatkan tiap proyeksi ke rupiah terdekat. Riwayat chat diabaikan dan tidak ada transaksi yang disimpan. Untuk pertanyaan piutang, receivables bernilai true jika jawaban memakai ringkasan piutang Pemilik. Gunakan GET finance/receivables untuk rincian terbaru. Jika menerima 409, kosongkan percakapan dan muat ulang layanan AI.'],
      ['GET ai-sandbox','Lihat kasus latihan dan simulation_modules.'],['POST ai-sandbox','Kirim case sesuai ID dari cases untuk memperoleh suggestions.'],
      ['GET simulation-snapshot/{module}','Baca data latihan untuk modul terpilih sesuai izin.'],
      ['POST simulation-examples','Kirim module dan workspace_context untuk membuat contoh latihan.']
    ],
    sample: ['POST ai-chat', '{"message":"Tampilkan sewa aktif","history":[]}','{"answer":"<jawaban>","sources":["Kontrak sewa"]}']
  },
  {
    group: 'Cadangan', title: 'Cadangkan dan pulihkan data', menu: 'Fitur → Cadangkan atau pulihkan data',
    steps: [
      'Sebagai Pemilik, pilih data inti, modul tertentu atau seluruh data Usaha yang tersedia. Unduh cadangan dan simpan di lokasi pribadi.',
      'Sebelum koreksi, pilih Semua data usaha, beri nama Titik Aman lalu pilih Unduh Titik Aman. Pastikan unduhan selesai. Pemulihan hanya menambahkan data yang hilang dan tidak membatalkan pembayaran.',
      'Untuk pemulihan, pilih Usaha dan cakupan asal. Pilih berkas asli lalu lihat pratinjau data yang hilang, sama dan berbeda.',
      'Tinjau konflik terlebih dahulu. Jika tidak ada konflik dan ada data yang hilang, konfirmasi pemulihan. Periksa kembali transaksi baru dan data yang dipulihkan.'
    ],
    check: 'Data baru tetap dipertahankan. Akun masuk, hak akses dan pengaktifan modul dikelola terpisah. Jangan kirim berkas cadangan melalui chat.',
    endpoints: [
      ['GET backup','Baca modules dan gunakan ID cakupan, misalnya core.data atau rental.basic.'],
      ['POST backup/{scope}/export','Kirim {} dan simpan arsip JSON tanpa mengubah isinya. Batasnya 10.000 baris dan 5 MiB data, dengan tambahan 10 MiB untuk bukti koreksi di Keuangan dan Semua data usaha.'],
      ['POST backup/{scope}/preview','Kirim arsip asli, periksa konflik dan simpan plan. Maksimal 21 MiB untuk Keuangan atau Semua data usaha dan 8 MiB untuk pilihan lainnya.'],
      ['POST backup/{scope}/restore','Kirim arsip yang sama beserta header X-Restore-Plan dari pratinjau yang disetujui.']
    ],
    sample: ['POST backup/{scope}/preview', '<berkas JSON asli dari export>','{"missing":2,"conflicts":0,"can_restore":true,"plan":"<hasil pratinjau>"}']
  }
]
