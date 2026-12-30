---
id: PBPH-A44
kind: work
type: action
system: pbph
status: warn
owners: [BI]
section: s03
---

### Satu perusahaan PBPH bisa berada di beberapa KPH, tetapi filter KPH butuh SATU KPH per perusahaan. Untuk 74 dari 329 perusahaan, KPH itu dipilih secara arbitrer.

**problem** PT Contoh Rimba punya areal di KPH 0101KPHP dan 0102KPHP,
tetapi dashboard menampilkan 0101KPHP saja, hanya karena kodenya lebih kecil.

**impact** Total jumlah perusahaan (329, 106) tidak berubah. Yang bisa bergeser
adalah jumlah per KPH saat filter KPH dipakai.

**ask** Pilih aturan penentu KPH dominan.

```options
- {title: "A) Kode KPH terkecil", what: Aturan sekarang tetap., risk: Arbitrer untuk 74 perusahaan.}
- {title: "B) Tampilkan semua KPH", what: Perusahaan muncul di setiap KPH-nya., risk: Jumlah per KPH tidak lagi menjumlah ke total., rec: true}
```
