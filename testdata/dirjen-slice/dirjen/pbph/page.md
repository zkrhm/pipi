---
title: PBPH
eyebrow: Superset a1b2c3d4 · dev id 7
sub: Status implementasi PBPH per 2026-10-26.
---

## Konteks dan posisi terkini {#s01}

> [!notice] Change freeze di data-platform
> 2026-10-23 00:00 sampai 06:00 WIB, untuk epic rename-layer. Hanya
> informasi, bukan action item.

Batch dan speed layer PBPH sudah *verified*; speed terbukti dengan event
sintetis. Tersisa di sisi kami hanya `PBPH-I73`.

## Keputusan {#s02}

```cards
kind: decision
```

## Item kerja {#s03}

```progress
kind: work
by: type
caption: Item kerja per jenis.
```

```cards
kind: work
filter: [type, owner, src, status, system]
```

```tasks
view: dag
section: s03
caption: Dependensi item kerja; kotak putus-putus berada di luar bagian ini.
```

## Rekonsiliasi status izin {#s05a .sub}

```table
caption: Jumlah izin aktif di pusat, akhir tahun
---
Tahun,Dashboard sekarang,Seharusnya,Selisih,Status
2024,374,378,4,*!*Selisih kecil
2025,369,375,6,*!*Selisih kecil
2026,342,342,0,*✓*Cocok
"2025, revisi","**371**",375,"4 (lihat [[PBPH-A53]])"
```

```bars
unit: izin
caption: Izin aktif 2025 menurut sumber.
rows:
  - {label: Hitungan BI, value: 367}
  - {label: Acuan lama BI, value: 340}
  - {label: Data kami, value: 368.5, highlight: true}
```

```flow
caption: Rantai data dari sumber ke dashboard.
steps:
  - {title: Tabel sumber, text: "`sumber.public.kinerja`"}
  - {title: Batch harian, edge: "00:00 WIB"}
  - {title: Snapshot status, text: "cek oleh [[PBPH-A53]]", edge: "98,9 %", status: warn}
  - {title: "1. Verifikasi", edge: "> kutip"}
  - {title: Pemicu, text: tidak diketahui, unknown: true}
```

```flow
caption: Dua jalur dari sumber yang sama.
lanes:
  - name: Jalur kami
    steps: [{title: sumber yang sama}, {title: "`status_snapshot`", edge: pivot}]
  - name: Jalur BI
    steps: [{title: sumber yang sama}, {title: bi_status, edge: "dedup, revisi tertinggi", status: ok}]
```

```diff sql
caption: Kolom baru di akhir OBT, potongan file.
start: 40
--- 1a2b3c4^1
    kolom_a,
    kolom_sub
from {{ ref('fact_permohonan') }}
+++ 1a2b3c4
    kolom_a,
    kolom_sub,
    jenis_pengajuan,
    uraian_jenis_pengajuan
from {{ ref('fact_permohonan') }}
```

```diff
--- (file belum ada)
+++ 5d6e7f8
ALTER TABLE obt_permohonan
    ADD COLUMN IF NOT EXISTS jenis_pengajuan Nullable(Int64);
```

```bars
unit: izin
caption: Izin aktif per sumber, 2025 dan 2026, bertumpuk.
series: ["2025", "2026"]
rows:
  - {label: Puhh, values: [120, 135]}
  - {label: Pashut, values: [80, 92]}
  - {label: PBPH, values: [60, 0]}
```

```bars
unit: izin
caption: Izin aktif menurut sumber, hitungan BI dan data kami.
series: [Hitungan BI, Data kami]
layout: grouped
rows:
  - {label: Puhh, values: [120, 118.5]}
  - {label: Pashut, values: [80, 92]}
```

```table
caption: Bukti query (read-only)
fold: true
---
Query,Baris
`status_snapshot`,375
1. cek manual,0
