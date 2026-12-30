---
id: PBPH-T80
kind: work
type: task
system: pbph
status: prog
owners: [agent]
section: s03
depends_on: [PBPH-T79, PBPH-T82]
---

### Fact status izin harian dengan masa berlaku SK

```subtasks
- id: PBPH-T80-1
  task: "Hitung masa berlaku SK per izin dari kolom tanggal"
  agent: agent
  status: ok
  result: "Selesai 2026-12-05 · 2 baris tidak cocok"
  detail: |
    Sumber: tabel sk_wilayah_kph, read-only.
    1. Ambil tanggal berlaku dari kolom masa_berlaku.
    2. Bandingkan dengan tanggal hari ini.
- id: PBPH-T80-2
  task: "Tulis aturan status **kedaluwarsa** di pipeline"
  agent: agent
  status: prog
- id: PBPH-T80-3
  task: "Tampilkan status di halaman PBPH"
  status: wait
  result: "Menunggu [[PBPH-T79]]"
```
