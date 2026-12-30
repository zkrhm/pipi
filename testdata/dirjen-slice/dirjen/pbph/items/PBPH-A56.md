---
id: PBPH-A56
kind: work
type: action
system: pbph
status: warn
owners: [PM]
section: s03
src: {tag: E-06, change: new, date: 2026-10-26}
widgets: [905, 906, 907, 908, 909, 910]
---

### PM perlu memutuskan apakah data layanan / SLA permohonan masuk scope, dan di fase mana.

**problem** Tab Pemantauan Pelayanan belum bisa membaca CDC karena tabel yang
di-serve hanya menyimpan status permohonan saat ini, tanpa riwayat.

**impact** Enam chart tetap memakai tabel buatan BI.

**ask** Putuskan masuk scope atau tidak, dan fasenya. BI adalah peminta.
