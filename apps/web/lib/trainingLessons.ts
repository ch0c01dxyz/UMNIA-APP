type Fields = readonly (readonly [label: string, value: string, guide?: string])[]
export interface TrainingStep {
  title: string
  hint: string
  action: string
  fields?: Fields
  section?: string
}

function open(menu: string, hint: string): TrainingStep {
  return { title: 'Menu usaha', hint, action: menu }
}

function result(title: string, hint: string, fields: Fields): TrainingStep {
  return { title, hint, fields, action: 'Selesaikan latihan' }
}

export const trainingLessons = [
  {
    id: 'rental-draft', title: 'Menyiapkan sewa dan menyepakati harga', goal: 'Buat satu draf, periksa periode, lalu catat harga yang disepakati pelanggan.',
    steps: [
      open('Draf sewa', 'Siapkan pelanggan, barang, dan tarif. Dalam contoh ini Sanggar Mentari menyewa satu kamera selama dua hari.'),
      { title: 'Buat draf sewa', hint: 'Pilih pelanggan dan barang. Periksa tanggal dan jam mulai serta akhir sebelum menyimpan.', fields: [['Pelanggan', 'Sanggar Mentari', 'Buka daftar pelanggan lalu pilih Sanggar Mentari, penyewa dalam latihan ini.'], ['Barang', 'Kamera saku', 'Pilih Kamera saku dari daftar barang yang akan disewa.'], ['Mulai', '10 Mei, 09.00', 'Isi tanggal dan jam mulai sewa: 10 Mei pukul 09.00.'], ['Berakhir', '12 Mei, 09.00', 'Isi tanggal dan jam selesai: 12 Mei pukul 09.00, dua hari setelah waktu mulai.']], action: 'Simpan draf sewa' },
      { title: 'Daftar draf', hint: 'Temukan draf pelanggan tadi dan buka penawaran untuk periode yang sama.', action: 'Lihat harga' },
      { title: 'Penawaran harga', hint: 'Periksa tarif dan jumlah periode. Jika harga sesuai, buka konfirmasi pencatatan.', fields: [['Tarif per hari', 'Rp10.000,00'], ['Dua hari', 'Rp20.000,00']], action: 'Catat harga ini' },
      { title: 'Konfirmasi pencatatan harga', hint: 'Cocokkan pelanggan, barang, periode, dan total dengan kesepakatan sebelum mengonfirmasi.', action: 'Catat harga ini' },
      result('Harga tercatat', 'Gunakan draf ini untuk serah terima dan pembayaran. Harga tercatat menjadi dasar tagihan.', [['Harga sewa', 'Rp20.000,00']])
    ]
  },
  {
    id: 'rental-handover', title: 'Menahan dan menyerahkan unit', goal: 'Pastikan unit fisik yang benar diserahkan kepada penyewa.',
    steps: [
      open('Serah terima', 'Pada daftar draf, buka Serah terima untuk sewa yang sudah memiliki harga tercatat.'),
      { title: 'Pilih unit', hint: 'Cocokkan nomor unit dengan label fisik. Pilih unit tersedia dari jenis barang yang disewa.', fields: [['Unit', 'Kamera saku · KAM-001', 'Pilih kamera bernomor KAM-001. Cocokkan nomornya dengan label pada unit yang diserahkan.']], action: 'Buat hold' },
      { title: 'Konfirmasi pembuatan hold', hint: 'Periksa unit dan periode. Hold mencadangkan unit untuk draf ini.', action: 'Buat hold' },
      { title: 'Hold aktif', hint: 'Saat penyewa datang, periksa kondisi dan kelengkapan unit bersama pelanggan.', action: 'Serahkan unit' },
      { title: 'Konfirmasi serah terima', hint: 'Setelah unit fisik benar-benar diserahkan, konfirmasikan penyerahan tersebut.', action: 'Serahkan unit' },
      result('Unit diserahkan', 'Unit berada pada penyewa. Saat unit kembali, buka Serah terima dari draf yang sama.', [['Unit contoh', 'KAM-001'], ['Penyewa', 'Sanggar Mentari']])
    ]
  },
  {
    id: 'rental-return', title: 'Menerima pengembalian dan memeriksa kondisi', goal: 'Cocokkan unit kembali dan catat kondisi sebenarnya.',
    steps: [
      open('Serah terima', 'Buka draf sewa yang unitnya sudah diserahkan. Periksa nomor unit dan semua kelengkapannya.'),
      { title: 'Hasil pengembalian', hint: 'Pilih Utuh, Rusak, atau Hilang sesuai pemeriksaan. Pada contoh ini dudukan kamera retak.', fields: [['Unit', 'KAM-001'], ['Hasil', 'Rusak', 'Pilih Rusak karena dudukan kamera retak. Pilih Utuh jika unit tanpa kerusakan.']], action: 'Kembalikan unit' },
      { title: 'Konfirmasi pengembalian', hint: 'Baca kembali hasilnya. Unit rusak atau hilang tidak tersedia untuk disewakan lagi sebelum ditangani.', action: 'Kembalikan unit' },
      result('Pengembalian tercatat', 'Lanjutkan ke penilaian denda jika ditemukan kerusakan. Status kondisi dan nominal kerugian dicatat terpisah.', [['Hasil pemeriksaan', 'Rusak']])
    ]
  },
  {
    id: 'rental-penalty', title: 'Memeriksa keterlambatan dan menilai kerusakan', goal: 'Bedakan denda karena waktu kembali dari biaya kerusakan yang dinilai petugas.',
    steps: [
      open('Serah terima', 'Periksa waktu pengembalian dan kebijakan denda usaha. Contoh: satu barang terlambat satu hari dengan denda tetap Rp5.000,00 per barang per hari.'),
      { title: 'Pengembalian rusak', hint: 'Sesudah kondisi rusak tercatat, periksa semua kerusakan sebelum membuat satu penilaian.', fields: [['Biaya kerusakan (Rp)', '15.000', 'Ketik 15000 untuk biaya kerusakan Rp15.000,00. Biaya keterlambatan dihitung terpisah.'], ['Kerusakan yang ditemukan', 'Dudukan kamera retak', 'Ketik Dudukan kamera retak agar alasan penilaian bisa diperiksa kembali.']], action: 'Periksa denda' },
      { title: 'Periksa denda', hint: 'Cocokkan nominal dengan temuan. Keterlambatan sudah dihitung menurut kebijakan usaha, jadi jangan memasukkannya lagi ke biaya kerusakan.', action: 'Catat denda' },
      result('Rincian tagihan contoh', 'Jika belum ada pembayaran, sisa tagihan adalah harga sewa ditambah kedua denda. Periksa rinciannya saat mencatat pembayaran.', [['Harga sewa', 'Rp20.000,00'], ['Keterlambatan', 'Rp5.000,00'], ['Kerusakan', 'Rp15.000,00'], ['Sisa tagihan', 'Rp40.000,00']])
    ]
  },
  {
    id: 'rental-payment', title: 'Mencatat dan mengusulkan pembayaran sewa', goal: 'Periksa sisa tagihan, metode bayar, dan kelebihan uang sebelum membuat usulan.',
    steps: [
      open('Pembayaran', 'Buka Pembayaran pada draf yang sudah memiliki harga tercatat. Contoh ini memakai tagihan sewa Rp20.000,00 tanpa denda.'),
      { title: 'Usulan pembayaran', hint: 'Catat jumlah yang benar-benar diterima. Untuk kelebihan tunai, pilih kembalian atau deposit pelanggan. Kelebihan transfer masuk ke deposit.', fields: [['Jumlah diterima', 'Rp40.000,00', 'Ketik 40000 sesuai uang yang diterima dari pelanggan, termasuk kelebihannya.'], ['Metode', 'Tunai', 'Pilih Tunai karena pelanggan membayar dengan uang tunai.'], ['Kelebihan', 'Kembalian tunai', 'Pilih Kembalian tunai untuk mengembalikan sisa Rp20.000,00 kepada pelanggan.']], action: 'Usulkan pembayaran' },
      { title: 'Konfirmasi usulan pembayaran', hint: 'Periksa pembagian uang: Rp20.000,00 membayar sewa dan Rp20.000,00 dikembalikan. Konfirmasikan usulan satu kali.', action: 'Usulkan pembayaran' },
      result('Usulan menunggu persetujuan', 'Jika Anda Manajer, Pemilik memeriksa dan menyetujui usulan ini. Jika Anda Pemilik, lanjutkan sendiri ke tur konfirmasi pembayaran.', [['Usulan untuk tagihan', 'Rp20.000,00'], ['Status', 'Menunggu persetujuan Pemilik']])
    ]
  },
  {
    id: 'rental-approval', title: 'Menyetujui dan mengonfirmasi pembayaran sebagai Pemilik', goal: 'Periksa usulan, setujui pembayaran, lalu pastikan sisa tagihan diperbarui.',
    steps: [
      open('Pembayaran', 'Masuk sebagai Pemilik dan buka draf terkait. Anda dapat menyetujui usulan sendiri maupun usulan dari Manajer.'),
      { title: 'Usulan pembayaran', hint: 'Cocokkan metode, uang diterima, nilai pembayaran sewa dan pilihan kelebihan uang dengan bukti penerimaan.', fields: [['Metode', 'Tunai'], ['Diterima', 'Rp40.000,00'], ['Untuk tagihan', 'Rp20.000,00'], ['Kembalian', 'Rp20.000,00']], action: 'Setujui' },
      { title: 'Konfirmasi persetujuan pembayaran', hint: 'Jika semua rincian benar, pilih Setujui untuk mencatat pembayaran. Pilih Batalkan jika masih perlu diperiksa.', action: 'Setujui' },
      result('Pembayaran tercatat', 'Periksa riwayat dan sisa tagihan. Dalam contoh ini pembayaran melunasi seluruh harga sewa.', [['Pembayaran aktif', 'Rp20.000,00'], ['Sisa tagihan', 'Rp0,00'], ['Deposit dari pembayaran ini', 'Rp0,00']])
    ]
  },
  {
    id: 'rental-exchange', title: 'Menukar barang sewa sebagai Pemilik', goal: 'Periksa selisih harga dan deposit sebelum menyerahkan pengganti.',
    steps: [
      open('Serah terima', 'Buka sewa lama setelah menyiapkan draf pengganti untuk pelanggan dan periode yang sama, menyepakati harga, serta menahan unit pengganti.'),
      { title: 'Tukar barang sewa', hint: 'Siapkan nomor seri unit baru. Pastikan semua bagian barang lama sudah kembali utuh.', action: 'Cari unit pengganti' },
      { title: 'Tukar barang sewa', hint: 'Dari harga lama Rp150.000,00, pelanggan sudah membayar Rp120.000,00. Harga baru Rp100.000,00. Selisih melunasi sisa tagihan dahulu.', fields: [['Unit pengganti', 'Kamera mini · KM02', 'Pilih Kamera mini dan cocokkan nomor seri KM02 dengan barang yang diterima pelanggan.'], ['Pengurangan sisa tagihan', 'Rp30.000,00'], ['Tambahan deposit pelanggan', 'Rp20.000,00']], action: 'Konfirmasi penukaran' },
      result('Tukar barang sewa', 'Periksa serah terima pengganti. Jika harga pengganti lebih mahal, selisihnya menjadi tambahan tagihan.', [['Barang lama', 'Kembali'], ['Kamera mini', 'Diserahkan']])
    ]
  },
  {
    id: 'rental-loss', title: 'Mengusulkan biaya barang hilang', goal: 'Cantumkan nominal dan alasan untuk diperiksa Pemilik.',
    steps: [
      open('Serah terima', 'Pilih sewa rupiah yang sudah dilaporkan hilang.'),
      { title: 'Biaya kehilangan', hint: 'Periksa barang yang hilang. Ajukan satu jumlah untuk seluruh barang yang hilang pada sewa ini.', fields: [['Biaya kehilangan (Rp)', '50000', 'Ketik 50000 tanpa titik sesuai penilaian petugas.'], ['Alasan dan barang yang hilang', 'Kamera KS01 hilang saat perjalanan', 'Ketik nama barang, nomor seri, dan alasan kehilangan.']], action: 'Ajukan biaya kehilangan' },
      result('Biaya kehilangan', 'Tagihan belum berubah. Tunggu keputusan Pemilik sebelum menagih biaya ini.', [['Status', 'Menunggu persetujuan Pemilik']])
    ]
  },
  {
    id: 'rental-loss-approval', title: 'Memeriksa biaya kehilangan sebagai Pemilik', goal: 'Cocokkan usulan dengan laporan kehilangan sebelum menagih.',
    steps: [
      open('Serah terima', 'Cari sewa yang dilaporkan hilang dan buka usulan biaya.'),
      { title: 'Biaya kehilangan', hint: 'Periksa nomor seri, laporan dan nominal. Pilih Tolak usulan jika ada kekeliruan. Pada latihan ini usulan sudah sesuai.', fields: [['Barang', 'Kamera KS01'], ['Usulan biaya', 'Rp50.000,00']], action: 'Setujui dan tagihkan' },
      result('Biaya kehilangan', 'Jika barang ditemukan dan selesai diperiksa, tagihan kehilangan dibatalkan. Kelebihan pembayaran masuk ke deposit pelanggan.', [['Tambahan tagihan', 'Rp50.000,00']])
    ]
  },
  {
    id: 'rental-deposit', title: 'Membayar sewa dengan deposit', goal: 'Gunakan sebagian saldo pelanggan sesuai sisa tagihan rupiah.',
    steps: [
      open('Pembayaran', 'Periksa nama pelanggan, saldo deposit dan sisa tagihan. Contoh ini memiliki saldo Rp30.000,00 dan tagihan Rp20.000,00.'),
      { title: 'Usulan pembayaran', hint: 'Jumlah yang dipakai tidak boleh melebihi saldo atau sisa tagihan.', fields: [['Metode', 'Saldo deposit', 'Pilih Saldo deposit untuk memakai uang pelanggan yang sudah tersimpan.'], ['Jumlah deposit yang dipakai', '20.000', 'Ketik 20000 untuk melunasi sewa.']], action: 'Usulkan pembayaran' },
      { title: 'Konfirmasi usulan pembayaran', hint: 'Periksa pelanggan dan jumlah sekali lagi. Saldo baru berkurang setelah Pemilik menyetujui.', action: 'Usulkan pembayaran' },
      result('Usulan menunggu persetujuan', 'Pemilik dapat menyetujui sendiri. Sesudah disetujui, cocokkan sisa deposit dengan riwayat pelanggan.', [['Perkiraan saldo setelah persetujuan', 'Rp10.000,00'], ['Perkiraan sisa tagihan', 'Rp0,00']])
    ]
  },
  {
    id: 'rental-invoice', title: 'Menyiapkan invoice dan pengingat pembayaran', goal: 'Periksa sisa tagihan dan penerima sebelum membagikan pengingat.',
    steps: [
      open('Pembayaran', 'Pilih sewa yang belum lunas dan tidak memiliki usulan pembayaran yang menunggu persetujuan.'),
      { title: 'Dokumen sewa', hint: 'Buka dokumen untuk memeriksa tagihan terbaru.', action: 'Lihat invoice dan kuitansi' },
      { title: 'Dokumen sewa', hint: 'Invoice menunjukkan tagihan. Kuitansi adalah bukti pembayaran yang disetujui. Gunakan Cetak atau simpan PDF jika membutuhkan salinan.', fields: [['Pilih dokumen', 'Invoice sewa', 'Pilih Invoice sewa untuk memeriksa sisa pembayaran.'], ['Sisa tagihan', 'Rp30.000,00']], action: 'Pengingat pembayaran' },
      { title: 'Pengingat pembayaran', section: 'Dokumen sewa', hint: 'Cocokkan nama, jumlah dan tanggal akhir sewa. Sertakan rekening hanya bila diperlukan.', fields: [['Pelanggan', 'Sanggar Mentari'], ['Sisa pembayaran', 'Rp30.000,00']], action: 'Salin pengingat' },
      result('Dokumen sewa', 'Periksa nomor penerima sebelum menempel pesan di WhatsApp. Latihan ini tidak menyalin atau mengirim pesan.', [['Pengiriman', 'Manual']])
    ]
  },
  {
    id: 'rental-collection', title: 'Mencatat hasil penagihan dan janji bayar', goal: 'Jadwalkan tindak lanjut tanpa mengubah jatuh tempo.',
    steps: [
      open('Pembayaran', 'Buka sewa yang sudah diserahkan dan belum lunas. Pastikan tidak ada pembayaran yang menunggu persetujuan.'),
      { title: 'Riwayat penagihan', hint: 'Baca catatan terakhir sebelum menghubungi pelanggan agar tidak menagih dua kali.', action: 'Buka riwayat penagihan' },
      { title: 'Riwayat penagihan', hint: 'Misalnya hari ini 10 Mei. Pelanggan menjanjikan pelunasan dua hari lagi.', fields: [['Hasil penagihan', 'Pelanggan akan melunasi lewat transfer', 'Ketik hasil percakapan secara singkat.'], ['Hubungi lagi pada (opsional)', '11 Mei', 'Pilih tanggal tim perlu menghubungi pelanggan lagi.'], ['Janji pelunasan (opsional)', '12 Mei', 'Pilih tanggal yang disepakati dengan pelanggan.']], action: 'Simpan catatan penagihan' },
      result('Riwayat penagihan', 'Catatan hanya untuk tim. Janji bayar belum berarti lunas. Jatuh tempo tetap mengikuti akhir sewa.', [['Tindak lanjut', '11 Mei'], ['Janji pelunasan', '12 Mei']])
    ]
  },
  {
    id: 'customer-contact', title: 'Mencari pelanggan dan melengkapi kontak', goal: 'Temukan pelanggan yang tepat dan lengkapi kontak pada profilnya.',
    steps: [
      open('Pelanggan', 'Periksa dahulu apakah pelanggan sudah ada dalam daftar.'),
      { title: 'Daftar pelanggan', hint: 'Gunakan nama atau sebagian nomor WhatsApp. Nomor berawalan 08 juga dapat ditemukan dengan awalan +62.', fields: [['Cari pelanggan', 'Sanggar Mentari', 'Ketik Sanggar Mentari pada kolom pencarian.']], action: 'Cari' },
      { title: 'Daftar pelanggan', hint: 'Jika nama sama, cocokkan identitas pelanggan dahulu. Tekan namanya untuk membuka profil.', action: 'Sanggar Mentari' },
      { title: 'Kontak pelanggan', section: 'Profil pelanggan', hint: 'Pilih Tambah kontak jika masih kosong. Jika data sudah ada, pilih Edit kontak.', action: 'Tambah kontak' },
      { title: 'Kontak pelanggan', section: 'Profil pelanggan', hint: 'Semua isian kontak bersifat opsional. Gunakan data contoh saat latihan.', fields: [['Nomor WhatsApp', '0812 0000 0000', 'Ketik nomor yang diberikan pelanggan.'], ['Email pelanggan', 'latihan@example.invalid', 'Ketik alamat email bila tersedia.']], action: 'Simpan kontak' },
      result('Profil pelanggan', 'Cocokkan data yang tampil. Kembali ke daftar untuk mencari pelanggan lain.', [['Nama', 'Sanggar Mentari']])
    ]
  },
  {
    id: 'finance-overdue', title: 'Menemukan pelanggan yang sudah jatuh tempo', goal: 'Periksa tagihan dan usulan pembayaran sebelum menagih.',
    steps: [
      open('Pelanggan', 'Gunakan daftar pelanggan untuk menyaring tagihan sewa rupiah yang telah jatuh tempo.'),
      { title: 'Daftar pelanggan', hint: 'Piutang dihitung sejak serah terima. Jatuh tempo mengikuti akhir masa sewa meskipun barang sudah kembali.', fields: [['Tampilkan', 'Sudah jatuh tempo', 'Pilih Sudah jatuh tempo lalu tekan Cari.']], action: 'Cari' },
      { title: 'Daftar pelanggan', hint: 'Periksa kolom Piutang sewa. Bila muncul Periksa usulan pembayaran, tunggu keputusan Pemilik sebelum menagih.', fields: [['Sanggar Mentari', 'Jatuh tempo Rp30.000,00']], action: 'Sanggar Mentari' },
      result('Profil pelanggan', 'Cocokkan sisa tagihan per barang di bagian Sewa. Baca riwayat Penagihan sebelum menghubungi pelanggan.', [['Sudah jatuh tempo', 'Rp30.000,00']])
    ]
  },
  {
    id: 'finance-deposits', title: 'Mencocokkan deposit bulanan sebagai Pemilik', goal: 'Cocokkan saldo awal, uang masuk, uang keluar dan saldo akhir.',
    steps: [
      open('Fitur', 'Temukan kartu Keuangan Sederhana yang aktif.'),
      { title: 'Keuangan Sederhana', hint: 'Buka laporan keuangan dari kartu fitur.', action: 'Laba rugi & pengeluaran' },
      { title: 'Laba rugi & pengeluaran', hint: 'Pilih bulan laporan, lalu cari bagian Deposit pelanggan. Periksa transaksi pada baris pelanggan.', fields: [['Bulan laporan', 'Mei', 'Pilih bulan yang ingin diperiksa.'], ['Saldo awal', 'Rp10.000,00'], ['Deposit masuk', 'Rp30.000,00'], ['Deposit keluar', 'Rp20.000,00']], action: 'Sanggar Mentari · Riwayat' },
      { title: 'Deposit pelanggan', hint: 'Saldo awal ditambah deposit masuk dikurangi deposit keluar menghasilkan saldo akhir. Bila ada selisih, periksa riwayat mutasinya.', fields: [['Saldo akhir', 'Rp20.000,00'], ['Selisih', 'Cocok']], action: 'Unduh Excel deposit' },
      result('Deposit pelanggan', 'Bandingkan laporan dengan catatan usaha. Dalam latihan ini tidak ada berkas yang diunduh.', [['Saldo akhir', 'Rp20.000,00']])
    ]
  },
  {
    id: 'customer', title: 'Menambah pelanggan', goal: 'Simpan nama pelanggan dan temukan kembali di daftar.',
    steps: [
      open('Pelanggan', 'Pelanggan menyimpan nama orang atau usaha yang menyewa. Buka menu Pelanggan.'),
      { title: 'Tambah pelanggan', hint: 'Isi nama yang mudah dikenali. Nama yang sama dapat muncul lebih dari sekali, jadi periksa ejaannya.', fields: [['Nama pelanggan', 'Sanggar Mentari', 'Ketik Sanggar Mentari sebagai nama pelanggan yang akan dicari saat membuat draf sewa.']], action: 'Simpan pelanggan' },
      { title: 'Pelanggan tersimpan', hint: 'Penyimpanan sudah berhasil. Muat ulang daftar untuk memeriksa hasilnya.', action: 'Muat ulang daftar' },
      result('Daftar pelanggan', 'Saat membuat draf sewa, Anda dapat memilih pelanggan yang sudah tercatat.', [['Nama pelanggan', 'Sanggar Mentari']])
    ]
  },
  {
    id: 'catalog', title: 'Menambah barang', goal: 'Bedakan jenis barang, satuan, dan unit fisiknya.',
    steps: [
      open('Barang', 'Buka katalog untuk mencatat jenis barang. Satu jenis dapat memiliki beberapa unit fisik.'),
      { title: 'Tambah barang', hint: 'Beri kode yang mudah dikenali, nama barang, dan satuan hitung yang akan dipakai di stok.', fields: [['Kode barang (SKU)', 'KAM-01', 'Ketik KAM-01 sebagai kode untuk mengenali jenis barang ini.'], ['Nama barang', 'Kamera saku', 'Ketik Kamera saku sebagai nama yang akan muncul di daftar barang.'], ['Satuan', 'buah', 'Ketik buah sebagai satuan hitung untuk jenis barang ini.']], action: 'Simpan barang' },
      { title: 'Barang tersimpan', hint: 'Nama barang kini tercatat. Muat ulang daftar untuk menemukannya.', action: 'Muat ulang daftar' },
      result('Daftar barang', 'Pencatatan ini membuat jenis barang. Catat barang masuk di Stok untuk memberi saldo, atau daftarkan nomor serial di Unit.', [['Kode barang (SKU)', 'KAM-01'], ['Nama barang', 'Kamera saku'], ['Satuan', 'buah']])
    ]
  },
  {
    id: 'catalog-removal', title: 'Memeriksa barang yang ingin dihapus', goal: 'Kenali perbedaan menghapus jenis barang dan mencatat barang keluar.',
    steps: [
      open('Barang', 'Periksa dulu kode barang yang dimaksud supaya tidak tertukar dengan unit fisik atau jumlah yang tersedia.'),
      { title: 'Daftar barang', hint: 'Menu Barang saat ini menyediakan tambah dan lihat. Penghapusan atau pengarsipan jenis barang belum tersedia di layar ini.', fields: [['Kode barang (SKU)', 'KAM-01'], ['Nama barang', 'Kamera saku']], action: 'Lihat panduan stok' },
      result('Jika jumlah fisik berkurang', 'Saat modul Stok aktif, ikuti latihan Catat barang keluar untuk mengurangi saldo. Nama barang dan riwayat mutasinya tetap tercatat.', [['Tujuan', 'Mengurangi jumlah fisik'], ['Latihan terkait', 'Catat barang keluar']])
    ]
  },
  {
    id: 'rate', title: 'Mengatur tarif sewa', goal: 'Tentukan harga per periode dan periksa riwayat tarif.',
    steps: [
      open('Tarif', 'Siapkan satu barang aktif di katalog, lalu buka Tarif.'),
      { title: 'Atur tarif', hint: 'Pilih barang dan periode. Harian dihitung per 24 jam. Untuk contoh ini biarkan “Jadwalkan perubahan harga” kosong agar tarif berlaku sekarang.', fields: [['Barang', 'KAM-01 — Kamera saku', 'Pilih KAM-01 — Kamera saku dari daftar barang aktif.'], ['Periode sewa', 'Harian', 'Pilih Harian agar harga berlaku untuk satu periode 24 jam.'], ['Harga per periode', 'Rp10.000,00', 'Ketik 10000 untuk menetapkan tarif Rp10.000,00 per hari.'], ['Mata uang', 'IDR', 'Isi IDR, kode tiga huruf untuk rupiah.']], action: 'Simpan tarif' },
      { title: 'Tarif tersimpan', hint: 'Cocokkan barang, periode dan harga sebelum memakai tarif saat menawarkan sewa.', action: 'Muat ulang daftar' },
      result('Riwayat tarif', 'Dengan tarif ini, dua periode harian untuk satu kamera menghasilkan penawaran Rp20.000,00 sebelum biaya tambahan.', [['Kamera saku · Harian', 'Rp10.000,00']])
    ]
  },
  {
    id: 'unit', title: 'Mendaftarkan unit fisik', goal: 'Hubungkan satu nomor serial dengan satu barang katalog.',
    steps: [
      open('Unit', 'Dua kamera dengan model yang sama bisa memakai satu kode barang. Buka Unit untuk membedakan masing-masing kamera.'),
      { title: 'Tambah unit', hint: 'Pilih barang aktif lalu isi serial yang ada pada unit atau label fisiknya. Huruf besar dan kecil dibedakan.', fields: [['Barang', 'KAM-01 — Kamera saku', 'Pilih KAM-01 — Kamera saku sebagai jenis barang untuk unit ini.'], ['Serial', 'KAM-001-A', 'Ketik KAM-001-A sesuai label pada kamera. Salin huruf besar dan tanda hubungnya.']], action: 'Simpan unit' },
      { title: 'Unit tersimpan', hint: 'Cocokkan serial hasil penyimpanan dengan label pada kamera, lalu muat ulang daftar unit.', action: 'Muat ulang daftar' },
      result('Daftar unit', 'Gunakan serial ini ketika memilih unit fisik untuk persewaan.', [['Barang', 'Kamera saku'], ['Serial', 'KAM-001-A']])
    ]
  },
  ...(['stock', 'stock-out'] as const).map(id => {
    const incoming = id === 'stock'
    const kind = incoming ? 'Barang masuk' : 'Barang keluar'
    const fields: Fields = [['Barang', 'Kamera saku (KAM-01) · buah', 'Pilih kamera dengan kode KAM-01 agar mutasi tercatat pada barang yang tepat.'],
      ['Jenis mutasi', kind, 'Pilih ' + kind + ' sesuai arah perpindahan barang.'],
      ['Jumlah bulat', '2', 'Ketik 2 untuk dua buah kamera. Isi angka positif untuk barang masuk maupun keluar.'],
      ['Referensi sumber', incoming ? 'Terima-001' : 'Keluar-001', 'Ketik nomor dokumen yang mencatat mutasi, misalnya ' + (incoming ? 'Terima-001.' : 'Keluar-001.') ]]
    return {
      id, title: incoming ? 'Catat barang masuk' : 'Catat barang keluar', goal: 'Periksa mutasi dan lihat perubahan saldo stok.',
      steps: [
        open('Stok', 'Saldo awal contoh adalah 3 buah. Pilih Stok untuk mencatat pergerakan fisik barang.'),
        { title: 'Catat mutasi', hint: 'Pilih barang dan jenis mutasi. Masukkan jumlah positif dan referensi dokumen untuk menelusuri catatan ini.', fields, action: 'Periksa mutasi' },
        { title: 'Periksa mutasi', hint: 'Periksa arah, jumlah, dan referensi. Gunakan Kembali mengedit jika ada kesalahan sebelum menyimpan.', fields: fields.map(([label, value]) => [label, value] as const), action: 'Simpan mutasi' },
        result('Saldo stok dan riwayat mutasi', 'Riwayat menunjukkan arah mutasi. Untuk koreksi transaksi tersimpan, gunakan pembalikan sesuai izin.', [['Saldo awal', '3 buah'], [kind, '2 buah'], ['Saldo stok', incoming ? '5 buah' : '1 buah']])
      ]
    }
  }),
  {
    id: 'member-access', title: 'Mengubah hak akses pegawai', goal: 'Sebagai Pemilik, sesuaikan peran pegawai dengan tugasnya di usaha Anda.',
    steps: [
      open('Anggota', 'Buka daftar Anggota di usaha yang ingin Anda kelola.'),
      { title: 'Pilih pegawai', hint: 'Temukan baris Rina. Cocokkan nama dan email agar Anda mengubah orang yang tepat.', fields: [['Nama pegawai', 'Rina'], ['Peran', 'Kasir']], action: 'Edit' },
      { title: 'Edit pegawai', hint: 'Rina sekarang bertugas mengelola pelanggan dan barang. Baca keterangan peran sebelum menyimpan.', fields: [['Hak akses', 'Staf operasional', 'Pilih Staf operasional pada daftar Hak akses.'], ['Status pegawai', 'Aktif']], action: 'Simpan perubahan' },
      result('Periksa hak akses', 'Lihat kolom Peran pada baris Rina. Peran barunya berlaku di usaha ini.', [['Nama pegawai', 'Rina'], ['Peran', 'Staf operasional'], ['Status', 'Aktif']])
    ]
  },
  {
    id: 'member-deactivate', title: 'Menonaktifkan dan mengaktifkan kembali pegawai', goal: 'Sebagai Pemilik, hentikan akses pegawai ke usaha ini dan pulihkan saat dibutuhkan.',
    steps: [
      open('Anggota', 'Buka daftar Anggota di usaha tempat pegawai bekerja.'),
      { title: 'Pilih pegawai', hint: 'Rina akan berhenti sementara. Cocokkan nama dan email pada barisnya.', fields: [['Nama pegawai', 'Rina'], ['Status', 'Aktif']], action: 'Edit' },
      { title: 'Nonaktifkan pegawai', hint: 'Setelah disimpan, Rina kehilangan akses ke usaha ini. Riwayat transaksinya tetap tersimpan.', fields: [['Status pegawai', 'Nonaktif', 'Pilih Nonaktif pada daftar Status pegawai.']], action: 'Simpan perubahan' },
      { title: 'Pegawai nonaktif', hint: 'Pastikan kolom Status menampilkan Nonaktif. Saat Rina kembali bekerja, buka lagi baris yang sama.', fields: [['Nama pegawai', 'Rina'], ['Status', 'Nonaktif']], action: 'Edit' },
      { title: 'Aktifkan kembali pegawai', hint: 'Periksa kembali hak akses yang sesuai dengan tugas Rina sebelum mengaktifkannya.', fields: [['Hak akses', 'Staf operasional'], ['Status pegawai', 'Aktif', 'Pilih Aktif pada daftar Status pegawai.']], action: 'Simpan perubahan' },
      result('Periksa status pegawai', 'Cocokkan nama, peran, dan status. Rina sudah dapat membuka usaha ini sesuai perannya.', [['Nama pegawai', 'Rina'], ['Peran', 'Staf operasional'], ['Status', 'Aktif']])
    ]
  },
  {
    id: 'member', title: 'Mengundang anggota usaha', goal: 'Undang staf ke usaha dan tetapkan peran yang sesuai.',
    steps: [
      open('Anggota', 'Buka Anggota usaha dengan akun yang memiliki izin mengundang staf.'),
      { title: 'Undang staf', hint: 'Masukkan email akun staf, lalu pilih perannya. Contoh ini mengundang Kasir untuk kegiatan operasional.', fields: [['Email staf', 'kasir@example.invalid', 'Ketik alamat email akun staf. Contoh latihan ini memakai kasir@example.invalid.'], ['Peran', 'Kasir', 'Pilih Kasir sebagai peran staf untuk undangan contoh ini.']], action: 'Buat undangan' },
      { title: 'Undangan dibuat', hint: 'Salin tautan untuk membuka halaman penerimaan undangan di usaha yang benar.', action: 'Salin tautan' },
      { title: 'Kode undangan', hint: 'Salin kode secara terpisah sebelum kartu ditutup dan berikan secara pribadi kepada staf yang diundang.', fields: [['Kode undangan (tersembunyi)', '••••••••']], action: 'Salin kode' },
      result('Penerimaan undangan', 'Staf masuk dengan email yang diundang, membuka tautan dan memasukkan kode. Setelah staf menerima, periksa kembali daftar anggota.', [['Anggota contoh', 'kasir@example.invalid'], ['Peran', 'Kasir']])
    ]
  }
] as const satisfies readonly { id: string; title: string; goal: string; steps: readonly TrainingStep[] }[]

export type TrainingLessonId = typeof trainingLessons[number]['id']
