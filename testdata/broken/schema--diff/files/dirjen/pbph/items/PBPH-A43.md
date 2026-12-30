---
id: PBPH-A43
kind: work
type: action
system: pbph
status: ok
owners: [sysfo, DevOps]
section: s03
---

### Pengaturan database PBPH agar perubahan data tertangkap secara realtime sudah dipasang.

**problem** Database sumber perlu pengaturan khusus dan izin baca.

**impact** Jalur realtime PBPH sudah terbukti dengan data uji.

**ask** Sudah selesai 2026-10-22.

```diff sql
select 1
```

```diff
--- before
select 1
```

```diff
start: 0
--- a
x
+++ b
y
```

```diff
colour: red
--- a
x
+++ b
y
```
