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

```bars
series: [2025, 2026]
rows:
  - {label: Jan, values: [1399]}
  - {label: Mei, value: 3}
```

```bars
rows:
  - {label: Jan, values: [1, 2]}
```

```bars
layout: grouped
rows:
  - {label: Jan, value: 1}
```

```bars
series: [2025]
layout: sideways
rows:
  - {label: Jan, values: [1]}
```

```bars
series: [2025, 2026]
rows:
  - {label: Jan, values: [1, -2]}
```

```bars
series: [2025]
rows:
  - {label: Jan, values: [1], highlight: true}
```

```bars
series: [2025, 2026]
layout: grouped
rows:
  - {label: Jan, values: [1, 2], text: sebulan}
```

```bars
rows:
  - {label: Jan, text: sebulan}
```
