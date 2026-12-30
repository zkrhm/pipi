---
id: PBPH-A53
kind: work
type: action
system: pbph
status: warn
owners: [BI, PM]
section: s03
src: {tag: E-10, change: updated, date: 2026-10-26}
widgets: [901, 902]
---

### BI dan PM perlu mengonfirmasi bahwa "aktif" berarti masa berlaku SK mencakup tanggal ukur, bukan sekadar status izin saat ini.

**problem** Seri status per tanggal ukur di `status_snapshot` memakai
aturan W05 BI: SK terakhir bukan penghentian dan
`tgl_berlaku <= tanggal ukur <= tgl_berakhir`. Hari ini hasilnya sama dengan
`status_kode = STATUS.1` (368), tetapi kedua aturan tidak identik.

**impact** Selisih hari ini 0. Aturan yang dipilih menentukan seri 2021 sampai
2025 di widget 902 dan angka 368 di widget 901.

**ask** Tetapkan secara tertulis aturan mana yang menjadi arti "aktif".

```kpi
tiles:
  - {num: 368, lab: aktif menurut masa berlaku SK, sub: "status_snapshot, 2026-10-26", accent: true}
  - {num: 368, lab: aktif menurut STATUS.1, sub: "definisi lama, sama hari ini"}
caption: Kedua aturan memberi 368 pada 2026-10-26; keduanya berbeda dalam cara menghitung, bukan dalam hasil hari ini.
```

```options
- title: A) Masa berlaku SK (dipakai sekarang)
  what: Seri 357/354/378/375/342 tetap berlaku; 901 dan 902 membaca status_snapshot.
  risk: Bila suatu SK berstatus STATUS.1 tetapi masa berlakunya lewat, SK itu tidak dihitung aktif.
  rec: true
- title: B) STATUS.1
  what: 901 dan 902 mengikuti status izin saat ini.
  risk: Seri historis yang sudah direproduksi harus dihitung ulang dengan aturan itu.
```

```details sql
select tanggal_ukur, countIf(is_aktif), countIf(is_aktif and is_pusat)
from analytics.status_snapshot
group by 1 order by 1
```
