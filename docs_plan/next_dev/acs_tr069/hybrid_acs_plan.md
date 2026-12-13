# Rencana Arsitektur Hybrid ACS & Manajemen Port Terstandar — ERP_NET

Dokumen ini menyimpan blueprint pengembangan lanjutan untuk sistem TR-069 (GenieACS) agar tetap hemat biaya untuk tenant standar, aman dari blokir ISP, dan siap di-upgrade ke arsitektur **Hybrid (Shared + Dedicated)**.

---

## 1. Strategi Multi-Port & Failover Sekarang (Anti-Blokir ISP)

Karena beberapa ISP upstream memblokir port standar TR-069 (`7547`) untuk mencegah botnet/Mirai, sistem menetapkan port baku yang dikelola terpusat di [`docker-compose.acs.yml`](../../../docker-compose.acs.yml):

| Peran | Port Host | Target Container | Keterangan |
|---|---|---|---|
| **CWMP Standard** | `7547` | `7547` | Port standar global TR-069 (untuk modem/ISP yang tidak memblokir `7547`) |
| **CWMP Primary (Anti-Blokir)** | `7548` | `7547` | URL utama rekomendasi (`http://billrrnet.tech:7548` jika `7547` diblokir ISP) |
| **CWMP Backup / Failover** | `7549` | `7547` | Port cadangan aktif paralel jika ada ISP tertentu yang memblokir `7548` |
| **NBI (REST API)** | `127.0.0.1:7557` | `7557` | Dikunci hanya untuk `localhost` (Backend Go di host) agar tidak bisa ditembak publik |
| **File Server (FS)** | `7567` | `7567` | File server firmware / XML config |
| **GenieACS Web UI** | `7558` | `3000` | Dashboard admin GenieACS |

> [!NOTE]
> Karena `7547` tetap dibuka untuk kompatibilitas standar TR-069, botnet scanner (`DISCOVERYSERVICE`) tetap bisa tercatat di log, tetapi sudah otomatis difilter oleh backend (`isNonONTDevice`) dan aman karena NBI `7557` dikunci ke localhost.

### Opsi Upgrade Anti-Blokir Maksimal (Nginx Port 80)
Jika ke depan ada ISP yang memblokir hampir semua port non-standar (`7548`, `7549`), langkah berikutnya adalah menambahkan server block HTTP port `80` khusus subdomain `acs.billrrnet.tech` di `nginx/nginx.conf` (tanpa redirect ke HTTPS agar ONT lama tidak gagal sertifikat TLS) yang melakukan `proxy_pass http://127.0.0.1:7548`.

### Mekanisme Ganti Port Terkelola Sistem
1. Untuk modem yang **sudah online**, sistem dapat mengirim task `SetParameterValues` ke `InternetGatewayDevice.ManagementServer.URL` (TR-098) / `Device.ManagementServer.URL` (TR-181) ke port backup (`7549`) sebelum port lama dinonaktifkan.
2. Untuk modem baru atau kasus ISP memblokir port primary dari awal, admin/tenant cukup memilih port dari daftar resmi yang sudah dialokasikan sistem (`7548` → `7549`) tanpa perlu edit container atau menebak port bebas.

---

## 2. Blueprint Hybrid ACS (Shared + Dedicated per Tier Subscription)

### Konsep
- **Tier Reguler / Standard:** Menggunakan **Shared GenieACS** (`127.0.0.1:7557`) dengan isolasi data kepemilikan per `tenant_id` di tabel PostgreSQL `acs_device_tenants`. Hemat RAM (~1.7 GB untuk ribuan modem).
- **Tier Enterprise / Dedicated Subscription:** Mendapatkan **Dedicated GenieACS instance** (container GenieACS + MongoDB terpisah) sehingga:
  - Perubahan provision/preset atau error di satu tenant dedicated **tidak mengganggu** tenant lain.
  - Dapat memiliki port CWMP, credential auth CWMP, dan SLA terpisah.

### Skema Alokasi Port Anti-Bentrok (System-Managed Registry)

Agar penambahan instance Dedicated tidak pernah bentrok antar-tenant maupun dengan service lain:

- **00 — Shared Default:**
  - CWMP: `7547` (Standard), `7548` (Primary Anti-Blokir), `7549` (Backup)
  - NBI: `127.0.0.1:7557`
  - FS: `7567`
  - UI: `7558`
- **Slot Dedicated `N` (`N = 1, 2, 3, ...`, block +10 mulai `7600`):**
  - `base = 7600 + (N * 10)`
  - CWMP Primary: `base + 0` (contoh Slot 1: `7610`, Slot 2: `7620`)
  - CWMP Backup: `base + 1` (contoh Slot 1: `7611`, Slot 2: `7621`)
  - NBI (localhost only): `127.0.0.1:(base + 2)` (contoh Slot 1: `7612`)
  - FS: `base + 3` (contoh Slot 1: `7613`)
  - UI (localhost / restricted): `base + 4` (contoh Slot 1: `7614`)

*(Estimasi resource VPS: ~1.5–1.7 GB RAM per instance Dedicated, sehingga penyediaan Dedicated sebaiknya dibatasi khusus paket Enterprise / berbayar).*

---

## 3. Perubahan Backend Go Saat Mengaktifkan Mode Hybrid Nanti

Saat fitur Hybrid diaktifkan di masa depan, perubahan cukup terpusat pada layer config & resolver:
1. **Tabel `tenant_acs_configs` (PostgreSQL):**
   - `tenant_id` (PK/FK)
   - `mode` (`shared` | `dedicated`)
   - `slot_index` (unique integer, auto-assigned oleh sistem untuk mencegah bentrok port)
   - `cwmp_port` & `cwmp_backup_port`
   - `nbi_url` (contoh: `http://127.0.0.1:7612`, default fallback ke `ACS_NBI_URL`)
   - `cwmp_auth_username` / `cwmp_auth_password` (opsional per tenant)
2. **`ACSClientResolver` di Backend Go:**
   - Menyimpan pool `*genieacs.Client` per `nbi_url` (default tetap memakai client Shared yang sudah ada sekarang).
   - `ACSService` memanggil `resolver.ClientForTenant(ctx, tenantID)` alih-alih satu `s.client` tunggal.
3. **Frontend UI:**
   - Menampilkan **ACS Connection Info** (URL & port CWMP resmi milik tenant + opsi port backup resmi dari sistem) di halaman `/acs` agar teknisi tinggal copy-paste ke ONT tanpa salah port.
