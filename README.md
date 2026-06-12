# Fleet — kontrol server lewat Discord

Kontrol banyak server Linux dari Discord: lihat server yang online, jalankan
perintah ke satu server atau semua sekaligus. Arsitekturnya **controller +
agent**, bukan agent-langsung-ke-Discord — jadi token Discord cuma ada di satu
mesin, ada audit log, dan ada allowlist.

```
Discord  ←→  controller  (1 mesin: pegang token Discord, allowlist, audit log)
                 ↑↑↑   WebSocket (wss), tiap agent pakai token
             agent agent agent ...   (di tiap server, via systemd/OpenRC/sysvinit)
```

- **Agent**: satu static ELF binary, nol dependency, jalan di semua distro
  (glibc/musl), auto-detect init system, auto-reconnect.
- **Controller**: satu proses, numpang di salah satu server yang sudah kamu
  punya. Tidak perlu beli server baru.

## Slash command

| Command | Fungsi |
|---|---|
| `/servers` | List semua server yang konek (hostname, distro, arch, uptime, IP) |
| `/run target:all command:<cmd>` | Jalankan ke semua server |
| `/run target:<hostname> command:<cmd>` | Jalankan ke server spesifik |

Output panjang otomatis dikirim sebagai file `output.txt`.

## 1. Bikin bot Discord

1. https://discord.com/developers/applications → **New Application**.
2. Tab **Bot** → **Reset Token** → simpan (ini `DISCORD_TOKEN`).
3. Tab **Installation** / OAuth2 → invite bot ke server Discord-mu dengan scope
   `bot` + `applications.commands`.
4. Di Discord, aktifkan Developer Mode → klik-kanan namamu → **Copy User ID**
   (ini `ALLOWED_USER_IDS`).

## 2. Dapatkan binary

**Cara A — dari GitHub Releases (tanpa build sendiri).** Push satu tag, CI
(`.github/workflows/release.yml`) otomatis build dan attach binary
`fleet-agent-{amd64,arm64,armv7}` + `fleet-controller-{amd64,arm64,armv7}` ke
halaman Releases:

```sh
git tag v1 && git push origin v1
# binary muncul di github.com/<user>/<repo>/releases/download/v1/...
```

Lalu installer cukup nunjuk `--base-url` ke situ, mis.
`--base-url https://github.com/adriyansyah-mf/controller/releases/download/v1`.

**Cara B — build lokal:**

```sh
make dist        # hasil di ./dist: fleet-{agent,controller}-{amd64,arm64,armv7}
```

## 3. Jalankan controller (di salah satu server-mu)

One-liner — `AGENT_TOKEN` di-generate otomatis dan dicetak di akhir. Installer
cari binary lokal `./dist` dulu; kalau tidak ada, download dari `--base-url`:

```sh
# pakai binary lokal (sudah make dist)
sudo sh scripts/install-controller.sh \
  --discord-token  TOKEN_BOT \
  --user-ids       USER_ID_KAMU \
  --guild-id       SERVER_ID        # opsional, biar command langsung muncul

# atau remote dari GitHub Releases (tanpa repo lokal):
curl -fsSL https://github.com/adriyansyah-mf/controller/releases/download/v1/install-controller.sh \
  | sudo sh -s -- --discord-token TOKEN_BOT --user-ids USER_ID_KAMU --guild-id SERVER_ID \
    --base-url https://github.com/adriyansyah-mf/controller/releases/download/v1
```

Script-nya: pasang binary (lokal/download), tulis `/etc/fleet-controller/controller.env`,
deteksi init system (systemd/OpenRC/sysvinit), enable + start service, lalu
cetak `AGENT_TOKEN` + perintah install agent yang siap pakai. **Catat
`AGENT_TOKEN`-nya** — dipakai semua agent.

Cek jalan:

```sh
systemctl status fleet-controller
journalctl -u fleet-controller -f      # harus muncul "discord connected as ..."
```

Tanpa `--guild-id`, slash command bersifat global dan bisa makan waktu sampai
1 jam untuk muncul.

<details><summary>Manual (kalau mau setup sendiri)</summary>

```sh
cp controller.example.env controller.env
openssl rand -hex 32        # tempel ke AGENT_TOKEN; isi juga DISCORD_TOKEN, ALLOWED_USER_IDS
sudo cp dist/fleet-controller /usr/local/bin/
sudo mkdir -p /etc/fleet-controller /var/log/fleet-controller
sudo cp controller.env /etc/fleet-controller/
sudo cp fleet-controller.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now fleet-controller
```
</details>

### TLS (wajib untuk produksi)

Agent dan controller ngobrol arbitrary command — **jangan plaintext** di
internet. Dua cara gampang:

- **Cloudflare Tunnel** (gratis, tanpa buka port): `cloudflared tunnel` arahkan
  ke `localhost:8443`, agent connect ke `wss://nama.domain/agent`.
- **Caddy** sebagai reverse proxy: otomatis dapat sertifikat Let's Encrypt,
  proxy ke `localhost:8443`.

Atau isi `TLS_CERT` + `TLS_KEY` di `controller.env` kalau punya sertifikat
sendiri (agent langsung `wss://host:8443/agent`).

## 4. Host binary agent

`--base-url` menunjuk ke tempat binary di-host. Dua pilihan:

- **GitHub Releases** (paling gampang, sudah otomatis dari §2):
  `--base-url https://github.com/adriyansyah-mf/controller/releases/download/v1`
- **Self-host** dari mesin controller, kalau tak mau lewat GitHub:
  ```sh
  cp scripts/install-agent.sh dist/ && cd dist && python3 -m http.server 8000
  # --base-url http://IP_CONTROLLER:8000
  ```

## 5. Pasang agent (one-liner, di tiap server)

```sh
curl -fsSL https://github.com/adriyansyah-mf/controller/releases/download/v1/install-agent.sh \
  | sudo sh -s -- \
  --server   wss://controller.domain/agent \
  --token    ISI_AGENT_TOKEN \
  --base-url https://github.com/adriyansyah-mf/controller/releases/download/v1
```

Script-nya: deteksi arch (`uname -m`), download binary yang cocok, tulis
`/etc/fleet-agent/agent.env`, deteksi init system, pasang service, enable +
start. Selesai — agent langsung muncul di `/servers` dan auto-start saat reboot.

Install offline / tanpa hosting binary:

```sh
sudo FLEET_BINARY=./dist/fleet-agent-amd64 sh scripts/install-agent.sh \
  --server wss://controller.domain/agent --token ISI_AGENT_TOKEN
```

Uninstall:

```sh
sudo sh scripts/uninstall-agent.sh
```

## Keamanan (baca ini)

Tool ini menjalankan perintah **as root** di seluruh fleet, jadi:

- **`AGENT_TOKEN`** = kunci masuk fleet. Simpan rahasia; rotasi kalau bocor.
- **`ALLOWED_USER_IDS`** membatasi siapa yang boleh ngetik command. Hanya kamu.
- **Pakai TLS.** Tanpa itu token & perintah terkirim plaintext.
- **Audit log** (`/var/log/fleet-controller/audit.log`) mencatat siapa jalanin
  apa ke mana. Jangan dimatikan.
- Mesin controller adalah titik paling sensitif (pegang token Discord). Jaga
  paling ketat, firewall port `8443` hanya untuk agent.

## Layout

```
cmd/controller/   Discord bot + WebSocket hub + audit
cmd/agent/        agent (static binary)
internal/protocol protokol pesan controller↔agent
scripts/          build.sh, install-agent.sh, uninstall-agent.sh
```
