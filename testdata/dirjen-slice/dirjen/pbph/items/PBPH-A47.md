---
id: PBPH-A47
kind: work
type: action
system: pbph
status: warn
owners: [BI, PM]
section: s03
src: {tag: E-10, change: updated, date: 2026-10-26}
widgets: [901, 902]
---

### BI dan PM perlu memilih definisi "PBPH aktif" dan mengarahkan ulang widget 901 dan 902.

**problem** Tiga sumber memberi angka PBPH aktif berbeda: 367 (hitungan BI),
340 (acuan lama di dokumen BI), dan 368 (data kami).

**impact** Selisih antar definisi sampai 28 unit (368 berbanding 340).

**ask** Tetapkan satu definisi "PBPH aktif" yang tertulis, lalu arahkan ulang widget.

```kpi
- {num: 368, lab: data kami, accent: true}
- {num: 367, lab: hitungan BI}
- {num: 340, lab: acuan lama dokumen BI}
```
