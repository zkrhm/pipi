---
id: PBPH-A54
kind: work
type: action
system: pbph
status: prog
label: Diterima BI, repoint berjalan
owners: [BI]
section: s03
widgets: [901, 902, 903, 904]
---

### BI perlu mengarahkan ulang widget 901, 902, 903, dan 904 ke tiga tabel PBPH baru, lalu mematikan dua tabel buatan sendiri.

**problem** Widget 902 menghitung setiap tahun dengan SK terbaru (dataset 912),
sehingga lima titik pusat menyimpang dari titik sebenarnya.

**impact** Seri 902 salah 1, 10, 4, dan 6 perusahaan untuk 2022 sampai 2025.

**ask** Repoint empat widget dan matikan dua tabel buatan.

Pemeriksaan Superset 2026-10-27: belum berpindah. Dataset 912 masih membaca
`legacy.dim_izin`. Menggantikan bagian repoint dari [[PBPH-A47]]
(lihat [[PBPH-A53|definisi aktif]]); fitur [[V2-F21]] belum jadi kartu.
