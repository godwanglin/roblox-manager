# Theme Guide — Warm Dark Dashboard

Panduan tema untuk dashboard bergaya hangat dan kalem (terinspirasi claude.ai). **Dark mode only.**
Semua UI wajib mengikuti aturan di dokumen ini agar tampilan konsisten dan mudah diubah.

---

## 1. Aturan wajib (ringkas)

| # | Aturan |
|---|--------|
| 1 | **Dark mode only.** Tidak ada light mode, tidak ada toggle tema. |
| 2 | **Warna hanya dari token.** Dilarang menulis hex/rgb langsung di HTML atau class (`bg-[#30302e]`, `text-white`, `bg-gray-800`, dll). |
| 3 | **Ikon wajib Lucide.** Dilarang emoji (🚀 ✅ 📊 dll) di mana pun: UI, label, tombol, notifikasi, data dummy. |
| 4 | **Ikon mengikuti warna teks** (`currentColor`). Atur warnanya lewat class `text-*` di elemen ikon atau induknya. |
| 5 | **Styling pakai Tailwind CSS (v4).** CSS custom hanya untuk token dan hal yang tidak bisa dilakukan Tailwind. |
| 6 | **Satu warna aksen** (`accent`). Warna status (success/danger/warning/info) hanya untuk makna status, bukan dekorasi. |
| 7 | **Flat dan tenang.** Tanpa glow, neon, gradasi mencolok, atau bayangan tebal. Pemisah pakai border tipis. |
| 8 | **Huruf: sentence case.** "Pesanan terbaru", bukan "Pesanan Terbaru" atau "PESANAN TERBARU". |

---

## 2. Setup

### 2.1 Prototipe cepat (CDN, tanpa build)

```html
<!DOCTYPE html>
<html lang="id" class="dark">
<head>
  <meta charset="UTF-8" />
  <meta name="viewport" content="width=device-width, initial-scale=1.0" />
  <title>Dashboard</title>

  <!-- Font -->
  <link rel="preconnect" href="https://fonts.googleapis.com" />
  <link rel="preconnect" href="https://fonts.gstatic.com" crossorigin />
  <link href="https://fonts.googleapis.com/css2?family=Inter:wght@400;500;600&family=Source+Serif+4:opsz,wght@8..60,500&display=swap" rel="stylesheet" />

  <!-- Tailwind v4 (browser build, khusus prototipe) -->
  <script src="https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4"></script>

  <!-- Lucide icons -->
  <script src="https://unpkg.com/lucide@latest"></script>

  <style type="text/tailwindcss">
    /* Tempel isi theme.css (bagian 3) di sini */
  </style>
</head>
<body class="bg-canvas text-fg font-sans antialiased">
  ...
  <script>
    lucide.createIcons({ attrs: { "stroke-width": 1.75 } });
  </script>
</body>
</html>
```

### 2.2 Proyek (Vite / Next.js / dll)

```bash
npm install tailwindcss @tailwindcss/vite lucide
# React: npm install lucide-react
```

`src/app.css`:

```css
@import "tailwindcss";
@import "./theme.css";
```

> Browser build (`@tailwindcss/browser`) hanya untuk prototipe. Untuk produksi, pakai build Tailwind.

---

## 3. Token warna dan desain (`theme.css`)

Struktur dua lapis:

1. **`:root`** berisi nilai mentah (hex/rgba). **Hanya di sini** nilai warna boleh ditulis.
2. **`@theme inline`** memetakan token ke utility Tailwind (`bg-surface`, `text-fg-muted`, `border-line`, dst).

Untuk ganti tema, cukup ubah nilai di `:root`.

```css
/* =========================================================
   1. TOKEN MENTAH — ubah warna HANYA di sini
   ========================================================= */
:root {
  color-scheme: dark;

  /* Permukaan (dari paling gelap ke paling terang) */
  --sidebar:        #1f1e1d;
  --canvas:         #262624;
  --surface:        #30302e;
  --surface-2:      #3a3936;
  --popover:        #1f1e1d;

  /* Interaksi */
  --hover:          rgba(250, 249, 245, 0.05);
  --active:         rgba(250, 249, 245, 0.09);

  /* Garis */
  --line:           rgba(222, 220, 209, 0.10);
  --line-strong:    rgba(222, 220, 209, 0.18);

  /* Teks */
  --fg:             #f5f4ef;
  --fg-muted:       #c2c0b6;
  --fg-subtle:      #8f8d85;
  --fg-inverse:     #1f1e1d;

  /* Aksen utama (terakota) */
  --accent:         #d97757;
  --accent-hover:   #c96a4b;
  --accent-soft:    rgba(217, 119, 87, 0.14);

  /* Tombol primary (krem di atas gelap) */
  --primary:        #f5f4ef;
  --primary-hover:  #e3e1d8;

  /* Status */
  --success:        #7fb88a;
  --success-soft:   rgba(127, 184, 138, 0.13);
  --danger:         #e0857a;
  --danger-soft:    rgba(224, 133, 122, 0.13);
  --warning:        #d9b26f;
  --warning-soft:   rgba(217, 178, 111, 0.13);
  --info:           #8fb0d9;
  --info-soft:      rgba(143, 176, 217, 0.13);

  /* Overlay */
  --overlay:        rgba(0, 0, 0, 0.5);

  /* Ukuran layout */
  --sidebar-w:            248px;
  --sidebar-w-collapsed:  68px;
}

/* =========================================================
   2. PEMETAAN KE TAILWIND — jangan tulis warna mentah di sini
   ========================================================= */
@theme inline {
  /* Warna → bg-*, text-*, border-*, ring-*, fill-*, stroke-* */
  --color-sidebar:        var(--sidebar);
  --color-canvas:         var(--canvas);
  --color-surface:        var(--surface);
  --color-surface-2:      var(--surface-2);
  --color-popover:        var(--popover);
  --color-hover:          var(--hover);
  --color-active:         var(--active);
  --color-line:           var(--line);
  --color-line-strong:    var(--line-strong);
  --color-fg:             var(--fg);
  --color-fg-muted:       var(--fg-muted);
  --color-fg-subtle:      var(--fg-subtle);
  --color-fg-inverse:     var(--fg-inverse);
  --color-accent:         var(--accent);
  --color-accent-hover:   var(--accent-hover);
  --color-accent-soft:    var(--accent-soft);
  --color-primary:        var(--primary);
  --color-primary-hover:  var(--primary-hover);
  --color-success:        var(--success);
  --color-success-soft:   var(--success-soft);
  --color-danger:         var(--danger);
  --color-danger-soft:    var(--danger-soft);
  --color-warning:        var(--warning);
  --color-warning-soft:   var(--warning-soft);
  --color-info:           var(--info);
  --color-info-soft:      var(--info-soft);
  --color-overlay:        var(--overlay);

  /* Font → font-sans, font-serif */
  --font-sans:  "Inter", system-ui, -apple-system, "Segoe UI", sans-serif;
  --font-serif: "Source Serif 4", Georgia, "Times New Roman", serif;

  /* Radius → rounded-control, rounded-card */
  --radius-control: 8px;
  --radius-card:    12px;

  /* Lebar sidebar → w-sidebar, w-sidebar-collapsed, ml-sidebar */
  --spacing-sidebar:           var(--sidebar-w);
  --spacing-sidebar-collapsed: var(--sidebar-w-collapsed);
}

/* =========================================================
   3. BASE
   ========================================================= */
@layer base {
  html { background-color: var(--canvas); }
  body { @apply bg-canvas text-fg font-sans text-sm antialiased; }

  ::selection { background-color: var(--accent-soft); color: var(--fg); }

  ::-webkit-scrollbar { width: 10px; height: 10px; }
  ::-webkit-scrollbar-track { background: transparent; }
  ::-webkit-scrollbar-thumb {
    background: var(--surface-2);
    border-radius: 10px;
    border: 3px solid var(--canvas);
  }
}
```

### 3.1 Tabel token

| Token | Utility | Nilai | Dipakai untuk |
|-------|---------|-------|---------------|
| `--sidebar` | `bg-sidebar` | `#1f1e1d` | Sidebar (lapisan paling gelap) |
| `--canvas` | `bg-canvas` | `#262624` | Latar halaman |
| `--surface` | `bg-surface` | `#30302e` | Kartu, input, panel |
| `--surface-2` | `bg-surface-2` | `#3a3936` | Elemen di dalam kartu (ikon box, track progress, avatar) |
| `--popover` | `bg-popover` | `#1f1e1d` | Dropdown, tooltip, modal |
| `--hover` | `bg-hover` | putih 5% | Hover baris, menu, tombol ghost |
| `--active` | `bg-active` | putih 9% | Menu aktif / item terpilih |
| `--line` | `border-line` | krem 10% | Border default |
| `--line-strong` | `border-line-strong` | krem 18% | Border tombol ghost, focus input |
| `--fg` | `text-fg` | `#f5f4ef` | Teks utama, angka, judul |
| `--fg-muted` | `text-fg-muted` | `#c2c0b6` | Teks pendukung, menu tidak aktif |
| `--fg-subtle` | `text-fg-subtle` | `#8f8d85` | Caption, placeholder, header tabel, label sumbu |
| `--fg-inverse` | `text-fg-inverse` | `#1f1e1d` | Teks di atas `primary` / `accent` |
| `--accent` | `bg-accent`, `text-accent` | `#d97757` | Highlight, grafik utama, badge, dot notifikasi |
| `--accent-soft` | `bg-accent-soft` | aksen 14% | Latar badge aksen |
| `--primary` | `bg-primary` | `#f5f4ef` | Tombol utama (maks. 1 per area) |
| `--success` / `-soft` | `text-success`, `bg-success-soft` | hijau | Naik, lunas, berhasil |
| `--danger` / `-soft` | `text-danger`, `bg-danger-soft` | merah lembut | Turun, batal, error, hapus |
| `--warning` / `-soft` | `text-warning`, `bg-warning-soft` | amber | Menunggu, diproses, peringatan |
| `--info` / `-soft` | `text-info`, `bg-info-soft` | biru lembut | Informasi, seri grafik ke-3 |

### 3.2 Aturan pemakaian warna

- **Hierarki permukaan:** `sidebar` < `canvas` < `surface` < `surface-2`. Elemen di dalam kartu satu tingkat lebih terang dari kartunya.
- **Teks di atas warna soft** memakai warna solid dari keluarga yang sama: `bg-success-soft text-success`, bukan `text-fg`.
- **Teks di atas `primary` atau `accent`** selalu `text-fg-inverse`.
- **Jangan pakai** `text-white`, `text-black`, `bg-gray-*`, `bg-zinc-*`, `bg-neutral-*`, atau arbitrary value warna `bg-[#...]`.
- **Opacity modifier** (`bg-accent/20`) hanya boleh bila token soft tidak cukup. Jika dipakai berulang, jadikan token baru.
- **Jangan** memakai `opacity-*` untuk meredupkan teks. Pakai `text-fg-muted` / `text-fg-subtle`.
- **Grafik:** seri utama `accent`, pembanding `fg-subtle` (garis putus-putus), seri tambahan berurutan `success` → `info` → `warning`.

---

## 4. Ikon (Lucide)

### 4.1 Aturan

- **Hanya Lucide.** Tidak boleh emoji, ikon dari library lain, atau SVG gambar tangan.
- **Stroke 1.75**, warna `currentColor` (mengikuti `text-*`).
- **Ukuran standar:**

| Konteks | Class | Ukuran |
|---------|-------|--------|
| Di dalam tombol kecil, badge, input | `size-4` | 16px |
| Menu sidebar, icon button, topbar | `size-[18px]` | 18px |
| Ikon kartu KPI / empty state kecil | `size-5` | 20px |
| Empty state / ilustrasi | `size-8` | 32px (maksimum) |

- Ikon dekoratif diberi `aria-hidden="true"`. Tombol yang hanya berisi ikon wajib punya `aria-label`.
- Ikon status di pill memakai panah Lucide (`arrow-up`, `arrow-down`), bukan karakter ↑ ↓.

### 4.2 Cara pakai

**HTML (CDN):**

```html
<i data-lucide="shopping-cart" class="size-[18px] text-fg-muted" aria-hidden="true"></i>

<script>
  lucide.createIcons({ attrs: { "stroke-width": 1.75 } });
</script>
```

> Panggil ulang `lucide.createIcons()` setiap kali menambah elemen `data-lucide` lewat JavaScript.

**React (`lucide-react`):**

```jsx
import { ShoppingCart } from "lucide-react";

<ShoppingCart className="size-[18px] text-fg-muted" strokeWidth={1.75} aria-hidden="true" />
```

### 4.3 Kamus ikon

Gunakan nama berikut agar konsisten di seluruh aplikasi.

| Fungsi | Lucide |
|--------|--------|
| Overview / beranda | `layout-dashboard` |
| Analitik | `chart-column` |
| Pesanan | `shopping-cart` |
| Produk | `package` |
| Pelanggan / tim | `users` |
| Pesan | `message-circle` |
| Pengaturan | `settings` |
| Bantuan | `circle-help` |
| Buka/tutup sidebar | `panel-left` |
| Cari | `search` |
| Notifikasi | `bell` |
| Tambah | `plus` |
| Ekspor / unduh | `download` |
| Unggah | `upload` |
| Edit | `pencil` |
| Hapus | `trash-2` |
| Opsi lain | `ellipsis` |
| Filter | `list-filter` |
| Pendapatan | `wallet` |
| Konversi / tren | `trending-up` |
| Naik / turun | `arrow-up` / `arrow-down` |
| Tutup | `x` |
| Berhasil | `circle-check` |
| Peringatan | `triangle-alert` |
| Error | `circle-x` |
| Info | `info` |
| Keluar | `log-out` |
| Kalender / tanggal | `calendar` |

> Nama ikon Lucide bisa berubah antar versi. Cek di [lucide.dev/icons](https://lucide.dev/icons).

---

## 5. Tipografi

| Elemen | Class |
|--------|-------|
| Judul halaman (H1) | `font-serif text-[28px] font-medium tracking-tight leading-tight` |
| Nama brand | `font-serif text-lg font-medium` |
| Judul kartu | `text-[15px] font-medium` |
| Sub-judul kartu | `text-[12.5px] text-fg-subtle` |
| Body | `text-sm text-fg` (14px) |
| Teks pendukung | `text-sm text-fg-muted` |
| Caption / meta | `text-xs text-fg-subtle` |
| Angka KPI | `text-[26px] font-medium tracking-tight` |
| Angka di tabel | `tabular-nums text-right` |

- **Serif hanya untuk H1 dan brand.** Selebihnya sans.
- **Weight:** 400 (normal) dan 500 (medium). Hindari `font-bold`; 600 hanya bila benar-benar perlu.
- **Format angka:** `toLocaleString("id-ID")` → `Rp 1.275.000`, `3,72%`.

---

## 6. Spacing, radius, border

| Hal | Nilai |
|-----|-------|
| Padding konten halaman | `p-7` (desktop), `p-4` / `px-4 py-5` (mobile) |
| Padding kartu | `p-5` |
| Jarak antar kartu | `gap-4` |
| Jarak judul halaman ke konten | `mb-6` |
| Radius kartu | `rounded-card` (12px) |
| Radius tombol, input, menu | `rounded-control` (8px) |
| Radius pill / badge / avatar | `rounded-full` |
| Border | selalu `border border-line` (1px) |
| Shadow | **tidak dipakai**, kecuali dropdown/modal: `shadow-lg shadow-black/30` |
| Transisi | `transition-colors duration-150` |

---

## 7. Komponen (resep Tailwind)

### 7.1 Layout + sidebar

```html
<div id="app" class="group/app flex min-h-screen">
  <!-- Sidebar -->
  <aside class="fixed inset-y-0 left-0 z-40 flex w-sidebar flex-col border-r border-line bg-sidebar px-3 py-3.5
                transition-[width,transform] duration-200
                group-[.collapsed]/app:w-sidebar-collapsed
                max-md:-translate-x-full max-md:group-[.mobile-open]/app:translate-x-0">

    <div class="flex items-center gap-2.5 overflow-hidden px-2 pt-1.5 pb-4">
      <div class="grid size-[30px] shrink-0 place-items-center rounded-control bg-accent font-serif text-[17px] font-medium text-fg-inverse">N</div>
      <span class="font-serif text-lg font-medium group-[.collapsed]/app:hidden">Nusantara</span>
    </div>

    <nav class="flex flex-col gap-0.5">
      <a href="#" class="nav-item is-active">
        <i data-lucide="layout-dashboard" class="size-[18px] shrink-0" aria-hidden="true"></i>
        <span class="group-[.collapsed]/app:hidden">Overview</span>
      </a>
      <a href="#" class="nav-item">
        <i data-lucide="shopping-cart" class="size-[18px] shrink-0" aria-hidden="true"></i>
        <span class="group-[.collapsed]/app:hidden">Pesanan</span>
        <span class="ml-auto rounded-full bg-accent-soft px-1.5 text-[11px] text-accent group-[.collapsed]/app:hidden">12</span>
      </a>
    </nav>

    <p class="px-2.5 pt-3.5 pb-1.5 text-[11.5px] text-fg-subtle group-[.collapsed]/app:hidden">Lainnya</p>
    <!-- nav berikutnya -->
  </aside>

  <!-- Overlay mobile -->
  <div class="fixed inset-0 z-30 bg-overlay opacity-0 pointer-events-none transition-opacity
              max-md:group-[.mobile-open]/app:opacity-100 max-md:group-[.mobile-open]/app:pointer-events-auto"></div>

  <!-- Main -->
  <main class="min-w-0 flex-1 ml-sidebar transition-[margin] duration-200
               group-[.collapsed]/app:ml-sidebar-collapsed max-md:ml-0!">
    ...
  </main>
</div>
```

Class `nav-item` (tambahkan di `theme.css`, karena dipakai berulang):

```css
@layer components {
  .nav-item {
    @apply flex items-center gap-2.5 overflow-hidden whitespace-nowrap rounded-control px-2.5 py-2
           text-fg-muted transition-colors duration-150 hover:bg-hover hover:text-fg;
  }
  .nav-item.is-active { @apply bg-active text-fg; }
}
```

Toggle (JS):

```js
const app = document.getElementById("app");
const isMobile = () => matchMedia("(max-width: 767px)").matches;
toggleBtn.addEventListener("click", () =>
  app.classList.toggle(isMobile() ? "mobile-open" : "collapsed")
);
```

### 7.2 Topbar

```html
<header class="sticky top-0 z-20 flex items-center gap-3 border-b border-line bg-canvas/85 px-7 py-3 backdrop-blur max-md:px-4">
  <button class="icon-btn" aria-label="Buka/tutup sidebar">
    <i data-lucide="panel-left" class="size-[18px]"></i>
  </button>

  <label class="flex h-[38px] max-w-[420px] flex-1 items-center gap-2 rounded-control border border-line bg-surface px-3 text-fg-subtle focus-within:border-line-strong max-sm:hidden">
    <i data-lucide="search" class="size-4" aria-hidden="true"></i>
    <input type="text" placeholder="Cari pesanan, produk, pelanggan…" class="flex-1 bg-transparent text-fg outline-none placeholder:text-fg-subtle" />
  </label>

  <div class="ml-auto flex items-center gap-1.5">
    <button class="icon-btn relative" aria-label="Notifikasi">
      <i data-lucide="bell" class="size-[18px]"></i>
      <span class="absolute top-2 right-2 size-[7px] rounded-full bg-accent ring-2 ring-canvas"></span>
    </button>
  </div>
</header>
```

### 7.3 Tombol

```css
@layer components {
  .btn         { @apply inline-flex h-9 items-center gap-2 rounded-control px-3.5 text-[13.5px] font-medium transition-colors duration-150; }
  .btn-primary { @apply bg-primary text-fg-inverse hover:bg-primary-hover; }
  .btn-accent  { @apply bg-accent text-fg-inverse hover:bg-accent-hover; }
  .btn-ghost   { @apply border border-line-strong text-fg hover:bg-hover; }
  .btn-danger  { @apply bg-danger-soft text-danger hover:bg-danger hover:text-fg-inverse; }
  .icon-btn    { @apply grid size-9 place-items-center rounded-control text-fg-muted transition-colors duration-150 hover:bg-hover hover:text-fg; }
}
```

```html
<button class="btn btn-primary"><i data-lucide="plus" class="size-4" aria-hidden="true"></i>Produk baru</button>
<button class="btn btn-ghost"><i data-lucide="download" class="size-4" aria-hidden="true"></i>Ekspor</button>
```

- Maksimal **satu** `btn-primary` per area (header halaman, modal, form).
- Label tombol: kata kerja di depan, 1–3 kata ("Simpan perubahan", "Tambah produk").

### 7.4 Kartu

```html
<div class="rounded-card border border-line bg-surface p-5">
  <div class="mb-4 flex items-center justify-between gap-3">
    <div>
      <h3 class="text-[15px] font-medium">Pendapatan</h3>
      <p class="mt-0.5 text-[12.5px] text-fg-subtle">Perbandingan dengan periode sebelumnya</p>
    </div>
    <button class="icon-btn" aria-label="Opsi"><i data-lucide="ellipsis" class="size-[18px]"></i></button>
  </div>
  <!-- isi -->
</div>
```

### 7.5 Kartu KPI

```html
<div class="rounded-card border border-line bg-surface p-5">
  <div class="flex items-center justify-between text-[13px] text-fg-muted">
    Pendapatan
    <span class="grid size-8 place-items-center rounded-control bg-surface-2">
      <i data-lucide="wallet" class="size-4" aria-hidden="true"></i>
    </span>
  </div>
  <p class="mt-3.5 mb-1.5 text-[26px] font-medium tracking-tight">Rp 128,4 jt</p>
  <div class="flex items-center gap-1.5 text-[12.5px] text-fg-subtle">
    <span class="pill pill-success"><i data-lucide="arrow-up" class="size-3" aria-hidden="true"></i>12,5%</span>
    dari bulan lalu
  </div>
</div>
```

Grid KPI: `grid grid-cols-4 gap-4 max-xl:grid-cols-2 max-sm:grid-cols-1`

### 7.6 Pill / badge status

```css
@layer components {
  .pill         { @apply inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium; }
  .pill-success { @apply bg-success-soft text-success; }
  .pill-danger  { @apply bg-danger-soft text-danger; }
  .pill-warning { @apply bg-warning-soft text-warning; }
  .pill-info    { @apply bg-info-soft text-info; }
  .pill-accent  { @apply bg-accent-soft text-accent; }
  .pill-neutral { @apply bg-surface-2 text-fg-muted; }
}
```

| Status | Class |
|--------|-------|
| Lunas, aktif, berhasil, naik | `pill-success` |
| Diproses, menunggu, draft | `pill-warning` |
| Batal, gagal, turun | `pill-danger` |
| Baru, info | `pill-info` |
| Nonaktif, arsip | `pill-neutral` |

### 7.7 Input

```css
@layer components {
  .input {
    @apply h-9 w-full rounded-control border border-line bg-surface px-3 text-fg
           placeholder:text-fg-subtle outline-none transition-colors duration-150
           focus:border-line-strong focus:ring-2 focus:ring-accent-soft;
  }
  .label { @apply mb-1.5 block text-[13px] text-fg-muted; }
}
```

```html
<label class="label" for="nama">Nama produk</label>
<input id="nama" class="input" placeholder="Kopi Gayo 250g" />
<p class="mt-1.5 text-xs text-danger">Nama produk wajib diisi.</p>
```

### 7.8 Tabel

```html
<div class="-mx-5 -mb-5 overflow-x-auto">
  <table class="w-full min-w-[640px] border-collapse">
    <thead>
      <tr class="border-y border-line text-left text-[12.5px] text-fg-subtle">
        <th class="px-5 py-2.5 font-medium">Pelanggan</th>
        <th class="px-5 py-2.5 font-medium">Status</th>
        <th class="px-5 py-2.5 text-right font-medium">Total</th>
      </tr>
    </thead>
    <tbody class="text-fg-muted">
      <tr class="border-b border-line transition-colors last:border-0 hover:bg-hover">
        <td class="px-5 py-3.5">
          <div class="flex items-center gap-2.5 text-fg">
            <span class="grid size-7 place-items-center rounded-full bg-surface-2 text-[11px] font-medium">BS</span>
            Budi Santoso
          </div>
        </td>
        <td class="px-5 py-3.5"><span class="pill pill-success">Lunas</span></td>
        <td class="px-5 py-3.5 text-right tabular-nums text-fg">Rp 450.000</td>
      </tr>
    </tbody>
  </table>
</div>
```

### 7.9 Progress bar

```html
<div>
  <div class="mb-2 flex justify-between text-[13px]">
    <span>Pendapatan</span><span class="text-fg-subtle">86%</span>
  </div>
  <div class="h-1.5 overflow-hidden rounded-full bg-surface-2">
    <div class="h-full rounded-full bg-accent" style="width: 86%"></div>
  </div>
</div>
```

> `style="width: …"` diperbolehkan untuk nilai dinamis (lebar progress, posisi tooltip). Warna tetap lewat class token.

### 7.10 Segmented control

```html
<div class="flex rounded-control border border-line bg-canvas p-[3px]">
  <button class="rounded-md px-2.5 py-1 text-[12.5px] text-fg-subtle">7H</button>
  <button class="rounded-md bg-surface-2 px-2.5 py-1 text-[12.5px] text-fg">30H</button>
  <button class="rounded-md px-2.5 py-1 text-[12.5px] text-fg-subtle">90H</button>
</div>
```

### 7.11 Dropdown / popover / tooltip

```html
<div class="min-w-48 rounded-control border border-line-strong bg-popover p-1 shadow-lg shadow-black/30">
  <button class="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-fg-muted hover:bg-hover hover:text-fg">
    <i data-lucide="pencil" class="size-4" aria-hidden="true"></i>Edit
  </button>
  <button class="flex w-full items-center gap-2 rounded-md px-2.5 py-2 text-danger hover:bg-danger-soft">
    <i data-lucide="trash-2" class="size-4" aria-hidden="true"></i>Hapus
  </button>
</div>
```

### 7.12 Alert / notifikasi

```html
<div class="flex gap-3 rounded-control border border-line bg-warning-soft p-3.5 text-sm">
  <i data-lucide="triangle-alert" class="mt-0.5 size-4 shrink-0 text-warning" aria-hidden="true"></i>
  <div>
    <p class="font-medium text-warning">Stok hampir habis</p>
    <p class="text-fg-muted">Kopi Gayo 250g tersisa 8 unit.</p>
  </div>
</div>
```

Pasangan ikon: success → `circle-check`, warning → `triangle-alert`, danger → `circle-x`, info → `info`.

### 7.13 Empty state

```html
<div class="flex flex-col items-center gap-2 py-12 text-center">
  <span class="grid size-12 place-items-center rounded-full bg-surface-2 text-fg-subtle">
    <i data-lucide="package" class="size-6" aria-hidden="true"></i>
  </span>
  <p class="font-medium">Tambahkan produk pertamamu</p>
  <p class="max-w-xs text-sm text-fg-subtle">Produk yang kamu tambahkan akan muncul di sini.</p>
  <button class="btn btn-primary mt-2"><i data-lucide="plus" class="size-4" aria-hidden="true"></i>Tambah produk</button>
</div>
```

---

## 8. Responsif

| Breakpoint | Perilaku |
|------------|----------|
| `xl` ke atas (≥1280px) | KPI 4 kolom, grafik + panel samping 2:1 |
| `< xl` | KPI 2 kolom, grafik dan panel bertumpuk |
| `< md` (<768px) | Sidebar jadi drawer + overlay, padding konten `p-4` |
| `< sm` (<640px) | KPI 1 kolom, search di topbar disembunyikan |

- Grid kolom pakai `minmax(0,1fr)` (default `grid-cols-*` Tailwind sudah aman).
- Tabel selalu dibungkus `overflow-x-auto` dengan `min-w-[640px]`.

---

## 9. Penulisan teks (copy)

- **Bahasa Indonesia, santai tapi rapi.** "Ringkasan performa toko kamu".
- **Sentence case** untuk judul, tombol, label, menu.
- **Tanpa titik** di label dan judul. Kalimat penjelas dan pesan error pakai titik.
- **Pesan error:** apa yang terjadi, lalu apa yang harus dilakukan. "Gagal menyimpan. Coba lagi."
- **Hindari** "Berhasil!!", tanda seru berlebihan, dan **emoji**.
- **Placeholder** berisi contoh nyata: "Kopi Gayo 250g", bukan "Masukkan nama produk…".

---

## 10. Checklist sebelum commit

- [ ] Tidak ada emoji di file mana pun (termasuk data dummy dan komentar UI).
- [ ] Semua ikon dari Lucide, stroke 1.75, ukuran sesuai tabel.
- [ ] Tombol ikon-saja punya `aria-label`.
- [ ] Tidak ada warna mentah (`#…`, `rgb(…)`) di luar `:root` di `theme.css`.
- [ ] Tidak ada `text-white`, `bg-gray-*`, `bg-zinc-*`, `bg-[#…]`, atau palet bawaan Tailwind lain.
- [ ] Teks di atas latar soft memakai warna solid dari keluarga yang sama.
- [ ] Maksimal satu `btn-primary` per area.
- [ ] Sudah dicek di lebar 1440px, 1024px, 768px, dan 390px.

---

## 11. Mengganti tema

Cukup ubah nilai di `:root`. Contoh ganti aksen ke hijau:

```css
:root {
  --accent:       #6fbf8f;
  --accent-hover: #5fae7f;
  --accent-soft:  rgba(111, 191, 143, 0.14);
}
```

Contoh varian latar lebih dingin (slate):

```css
:root {
  --sidebar:   #15171c;
  --canvas:    #1a1d23;
  --surface:   #22262e;
  --surface-2: #2b3039;
  --fg:        #eef0f3;
  --fg-muted:  #b4b9c2;
  --fg-subtle: #7d838d;
}
```

Tidak perlu mengubah satu pun class di HTML.
