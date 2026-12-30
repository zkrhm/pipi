---
id: PBPH-A47
kind: work
type: action
system: pbph
status: warn
owners: [BI, PM]
section: s03
---

### Kartu dengan blok kpi persis seperti contoh di spec.

**problem** Tiga sumber memberi angka berbeda.

**impact** Selisih sampai 28 unit.

**ask** Tetapkan satu definisi.

```kpi
- {num: 368, lab: aktif menurut masa berlaku SK, accent: true}
- {num: 368, lab: aktif menurut STATUS.1}
caption: Kedua aturan memberi 368 pada 2026-10-26.
```
