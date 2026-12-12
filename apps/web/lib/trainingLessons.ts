type Fields = readonly (readonly [label: string, value: string])[]
export interface TrainingStep {
  title: string
  hint: string
  action: string
  fields?: Fields
}

function open(menu: string, hint: string): TrainingStep {
  return { title: 'Menu usaha', hint, action: menu }
}

function result(title: string, hint: string, fields: Fields): TrainingStep {
  return { title, hint, fields, action: 'Selesaikan latihan' }
}

export const trainingLessons = [
  {
    id: 'customer', title: 'Menambah pelanggan', goal: 'Simpan nama pelanggan dan temukan kembali di daftar.',
    steps: [
      open('Pelanggan', 'Pelanggan menyimpan nama orang atau usaha yang menyewa. Buka menu Pelanggan.'),
      { title: 'Tambah pelanggan', hint: 'Isi nama yang mudah dikenali. Nama yang sama dapat muncul lebih dari sekali, jadi periksa ejaannya.', fields: [['Nama pelanggan', 'Sanggar Mentari']], action: 'Simpan pelanggan' },
      { title: 'Pelanggan tersimpan', hint: 'Penyimpanan sudah berhasil. Muat ulang daftar untuk memeriksa hasilnya.', action: 'Muat ulang daftar' },
      result('Daftar pelanggan', 'Saat membuat draf sewa, Anda dapat memilih pelanggan yang sudah tercatat.', [['Nama pelanggan', 'Sanggar Mentari']])
    ]
  },
  {
    id: 'catalog', title: 'Menambah barang', goal: 'Bedakan jenis barang, satuan, dan unit fisiknya.',
    steps: [
      open('Barang', 'Buka katalog untuk mencatat jenis barang. Satu jenis dapat memiliki beberapa unit fisik.'),
      { title: 'Tambah barang', hint: 'Beri kode yang mudah dikenali, nama barang, dan satuan hitung yang akan dipakai di stok.', fields: [['Kode barang (SKU)', 'KAM-01'], ['Nama barang', 'Kamera saku'], ['Satuan', 'buah']], action: 'Simpan barang' },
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
      { title: 'Atur tarif', hint: 'Pilih barang dan periode. Harian dihitung per 24 jam. Untuk contoh ini biarkan “Jadwalkan perubahan harga” kosong agar tarif berlaku sekarang.', fields: [['Barang', 'KAM-01 — Kamera saku'], ['Periode sewa', 'Harian'], ['Harga per periode', 'Rp10.000,00'], ['Mata uang', 'IDR']], action: 'Simpan tarif' },
      { title: 'Tarif tersimpan', hint: 'Cocokkan barang, periode dan harga sebelum memakai tarif saat menawarkan sewa.', action: 'Muat ulang daftar' },
      result('Riwayat tarif', 'Dengan tarif ini, dua periode harian untuk satu kamera menghasilkan penawaran Rp20.000,00 sebelum biaya tambahan.', [['Kamera saku · Harian', 'Rp10.000,00']])
    ]
  },
  {
    id: 'unit', title: 'Mendaftarkan unit fisik', goal: 'Hubungkan satu nomor serial dengan satu barang katalog.',
    steps: [
      open('Unit', 'Dua kamera dengan model yang sama bisa memakai satu kode barang. Buka Unit untuk membedakan masing-masing kamera.'),
      { title: 'Tambah unit', hint: 'Pilih barang aktif lalu isi serial yang ada pada unit atau label fisiknya. Huruf besar dan kecil dibedakan.', fields: [['Barang', 'KAM-01 — Kamera saku'], ['Serial', 'KAM-001-A']], action: 'Simpan unit' },
      { title: 'Unit tersimpan', hint: 'Cocokkan serial hasil penyimpanan dengan label pada kamera, lalu muat ulang daftar unit.', action: 'Muat ulang daftar' },
      result('Daftar unit', 'Gunakan serial ini ketika memilih unit fisik untuk persewaan.', [['Barang', 'Kamera saku'], ['Serial', 'KAM-001-A']])
    ]
  },
  ...(['stock', 'stock-out'] as const).map(id => {
    const incoming = id === 'stock'
    const kind = incoming ? 'Barang masuk' : 'Barang keluar'
    const fields: Fields = [['Barang', 'Kamera saku (KAM-01) · buah'], ['Jenis mutasi', kind], ['Jumlah bulat', '2'], ['Referensi sumber', incoming ? 'Terima-001' : 'Keluar-001']]
    return {
      id, title: incoming ? 'Catat barang masuk' : 'Catat barang keluar', goal: 'Periksa mutasi dan lihat perubahan saldo stok.',
      steps: [
        open('Stok', 'Saldo awal contoh adalah 3 buah. Pilih Stok untuk mencatat pergerakan fisik barang.'),
        { title: 'Catat mutasi', hint: 'Pilih barang dan jenis mutasi. Masukkan jumlah positif dan referensi dokumen untuk menelusuri catatan ini.', fields, action: 'Periksa mutasi' },
        { title: 'Periksa mutasi', hint: 'Periksa arah, jumlah, dan referensi. Gunakan Kembali mengedit jika ada kesalahan sebelum menyimpan.', fields, action: 'Simpan mutasi' },
        result('Saldo stok dan riwayat mutasi', 'Riwayat menunjukkan arah mutasi. Untuk koreksi transaksi tersimpan, gunakan pembalikan sesuai izin.', [['Saldo awal', '3 buah'], [kind, '2 buah'], ['Saldo stok', incoming ? '5 buah' : '1 buah']])
      ]
    }
  }),
  {
    id: 'member', title: 'Mengundang anggota usaha', goal: 'Undang staf ke workspace dan tetapkan peran yang sesuai.',
    steps: [
      open('Anggota', 'Buka Anggota workspace dengan akun yang memiliki izin mengundang staf.'),
      { title: 'Undang staf', hint: 'Masukkan email akun staf, lalu pilih perannya. Contoh ini mengundang Kasir untuk kegiatan operasional.', fields: [['Email staf', 'kasir@example.invalid'], ['Peran', 'Kasir']], action: 'Buat undangan' },
      { title: 'Undangan dibuat', hint: 'Salin tautan untuk membuka halaman penerimaan undangan di workspace yang benar.', action: 'Salin tautan' },
      { title: 'Kode undangan', hint: 'Salin kode secara terpisah sebelum kartu ditutup dan berikan secara pribadi kepada staf yang diundang.', fields: [['Kode undangan (tersembunyi)', '••••••••']], action: 'Salin kode' },
      result('Penerimaan undangan', 'Staf masuk dengan email yang diundang, membuka tautan dan memasukkan kode. Setelah staf menerima, periksa kembali daftar anggota.', [['Anggota contoh', 'kasir@example.invalid'], ['Peran', 'Kasir']])
    ]
  }
] as const satisfies readonly { id: string; title: string; goal: string; steps: readonly TrainingStep[] }[]

export type TrainingLessonId = typeof trainingLessons[number]['id']
