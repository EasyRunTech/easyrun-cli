# easyrun

Program baris perintah EasyRun.

## Pasang

macOS dan Linux (x86_64, arm64):

```bash
curl -fsSL https://easyrun.io/cli/install.sh | bash
```

Setelan opsional:

| Env | Arti | Bawaan |
|---|---|---|
| `EASYRUN_VERSION` | pasang versi tertentu, mis. `v0.1.0` | terbaru |
| `EASYRUN_INSTALL_DIR` | folder tujuan | `/usr/local/bin` (memakai `sudo` bila tidak bisa ditulis) |
| `EASYRUN_DOWNLOAD_BASE` | unduh dari mirror/server uji; folder itu langsung berisi `<aset>` dan `<aset>.sha256` (`EASYRUN_VERSION` diabaikan) | `https://easyrun.io/cli/latest` atau `https://easyrun.io/cli/<versi>` |

Contoh tanpa `sudo`:

```bash
curl -fsSL https://easyrun.io/cli/install.sh | EASYRUN_INSTALL_DIR="$HOME/.local/bin" bash
```

Windows: unduh [`easyrun-windows-x86_64.exe`](https://easyrun.io/cli/latest/easyrun-windows-x86_64.exe) (cek dengan `.sha256` di sebelahnya), ganti namanya menjadi `easyrun.exe`, lalu taruh di folder yang ada di PATH.

Pemasang selalu memeriksa checksum SHA-256 dan membatalkan bila tidak cocok atau tidak ada.

## Perbarui

```bash
easyrun --self-update
```

## Mulai

```bash
easyrun login                        # buka halaman aktivasi, ketik kode dari terminal
easyrun boxes                        # daftar box yang bisa kamu akses
easyrun ssh contoh-box.easyrun.io    # masuk ke box
```

`easyrun login` mencetak alamat halaman aktivasi dan kode login secara terpisah. Ketik kode itu sendiri di halaman tersebut; tautannya sengaja tidak memuat kode. Jangan setujui kode yang dikirim orang lain: siapa pun yang memegang kode yang kamu setujui mendapat akses SSH atas namamu.

`<box>` boleh berupa nama, hostname lengkap (`contoh-box.easyrun.io`), label pertama hostname (`contoh-box`), atau id dari `easyrun boxes`, tanpa beda huruf besar/kecil. Bila cocok dengan lebih dari satu box, easyrun mendaftar pilihannya dan berhenti.

Supaya `ssh`, `scp`, `rsync`, `sftp`, dan VS Code Remote-SSH langsung jalan tanpa `easyrun` di depannya:

```bash
easyrun ssh-config contoh-box --write
ssh contoh-box
scp berkas.txt contoh-box:~/
```

`--write` menulis blok box ke `~/.ssh/easyrun/<id-box>.conf` (0600) dan memastikan `~/.ssh/config` memuat satu baris ini di paling atas:

```
Include ~/.ssh/easyrun/*.conf
```

Selain menyisipkan baris itu, isi `~/.ssh/config` tidak diubah atau diurutkan ulang. Isi lamanya disalin sekali ke `~/.ssh/config.easyrun.bak` sebelum perubahan pertama. Berkas yang belum ada dibuat dengan izin 0600, izin berkas yang sudah ada tidak diubah, dan symlink (dotfiles) diikuti. Menjalankan `--write` berulang kali aman: baris Include tidak digandakan.

Barisnya harus di atas karena ssh memakai nilai **pertama** yang ditemukannya untuk tiap opsi. Blok yang ditempel di bawah (`>> ~/.ssh/config`) kalah oleh `Host *` yang lebih dulu menyetel `User`, `ProxyJump`, atau `ForwardAgent`. Tanpa `--write`, `easyrun ssh-config contoh-box` hanya mencetak bloknya. Kalau menyalinnya sendiri, taruh di atas semua blok `Host *` / `Match all`.

## Perintah

| Perintah | Isi |
|---|---|
| `easyrun login [--api-url URL] [--no-browser]` | Login lewat kode perangkat. Tautan halaman aktivasi (tanpa kode) dan kode login dicetak terpisah, lalu kodenya diketik sendiri. Browser dibuka ke halaman itu bila bisa. `--api-url` disimpan ke `config.json`. Sertifikat SSH tersimpan dibuang, karena terikat token lama. |
| `easyrun logout` | Cabut token CLI di server, hapus token dan sertifikat dari laptop. |
| `easyrun boxes` | Tabel box: nama, hostname, tenant, status, SSH tersedia, id. |
| `easyrun ssh <box> [-- argumen ssh…]` | Perbarui sertifikat bila sisa < 5 menit, lalu jalankan `ssh` sistem. Argumen setelah `--` diteruskan apa adanya, mis. `-- -L 8080:localhost:8080`. |
| `easyrun ssh-config <box> [--write]` | Blok `Match host … exec "easyrun --config-dir … ssh-prepare …"` + `Host …`. Folder data (dan alamat API bila diisi lewat env/opsi) ikut ditulis di perintahnya, karena `ssh`, `scp`, dan VS Code tidak selalu mewarisi env shell. Tanpa `--write` blok dicetak. Dengan `--write` blok ditulis ke `~/.ssh/easyrun/<id>.conf`, blok lama untuk nama yang sama (box lain) dihapus, dan satu baris `Include` ditambahkan di puncak `~/.ssh/config`. `~` = home akun yang dibaca OpenSSH. |
| `easyrun ssh-prepare <box>` | Hanya memperbarui sertifikat bila perlu (dipanggil blok `Match exec`). Tanpa jaringan selama sertifikat masih segar. |
| `easyrun tunnel <box>` | ProxyCommand: saluran SSH lewat WebSocket HTTPS panel. Dipanggil `ssh`, bukan untuk diketik. |
| `easyrun --version`, `--help`, `--self-update` | Versi, bantuan, pembaruan. |
| `easyrun --config-dir DIR --api-url URL <perintah> …` | Opsi global (sebelum nama perintah), menggantikan `EASYRUN_CONFIG_DIR` / `EASYRUN_API_URL`. |
| `easyrun claude <box> …` | Claude Code di box, berkas & perintah di laptop ini. Lihat [Claude Code di box](#claude-code-di-box-easyrun-claude). |
| `easyrun expose <port> [--name NAMA] [--host HOST] [--rewrite-host]` | Buka aplikasi lokal ke internet lewat alamat publik https. Lihat [Tunnel publik](#tunnel-publik-easyrun-expose). |
| `easyrun tunnels [rm <nama>]` | Tabel tunnel publik tenant token CLI ini, yaitu tenant yang aktif saat login disetujui, bukan semua tenant-mu (nama, URL, sementara, status, tersambung, dibuat, id), atau hapus satu (nama atau id). Kolom tersambung berisi `-` bila panel belum mengirim datanya. |
| `easyrun deploy [--app ID] [--commit SHA] [--latest] [--follow]` | Bangun aplikasi dari repo GitHub tautannya lalu pasang. Lihat [Build dari source](#build-dari-source-easyrun-deploy-easyrun-builds). |
| `easyrun builds [list] [--app ID]`, `easyrun builds logs [-f] [--deploy ID] [--app ID]` | Riwayat deploy aplikasi, dan log build ke stdout. Lihat [Build dari source](#build-dari-source-easyrun-deploy-easyrun-builds). |
| `easyrun deployments <box> [--limit N]` | Riwayat versi satu website/box: id, status, versi, asal, waktu, keterangan. Lihat [Riwayat versi dan rollback](#riwayat-versi-dan-rollback-easyrun-deployments-easyrun-rollback). |
| `easyrun rollback <box> <id versi> [--wait]` | Kembali ke versi yang pernah berjalan. Lihat [Riwayat versi dan rollback](#riwayat-versi-dan-rollback-easyrun-deployments-easyrun-rollback). |

Butuh OpenSSH (`ssh`) di PATH: sudah ada di macOS dan kebanyakan Linux; Windows: fitur "OpenSSH Client".

Env:

| Env | Arti | Bawaan |
|---|---|---|
| `EASYRUN_API_URL` | alamat API panel (https; http hanya untuk localhost) | `config.json`, lalu `https://api.easyrun.io` |
| `EASYRUN_CONFIG_DIR` | folder data easyrun | `~/.easyrun` |
| `EASYRUN_NO_BROWSER` | isi apa pun supaya `login` tidak membuka browser | — |
| `EASYRUN_APP` | id aplikasi (`pv-…`) bawaan untuk `deploy` dan `builds` bila `--app` tidak diberikan | `git config easyrun.app` repo ini |

## Claude Code di box (`easyrun claude`)

Claude Code berjalan di EasyBox (pane herdr, login Claude di box), tetapi berkas dan perintahnya dijalankan di **folder laptop tempat perintah diketik**. Tool bawaan claude di box dimatikan; ia hanya punya tool `Bash`/`Read`/`Edit`/`Write` yang diteruskan ke laptop lewat MCP, melewati penjaga di laptop.

```
  EasyBox                                 laptop (folder proyek = root)
  +----------------------------+          +-------------------------------+
  | claude (pane herdr)        |          | easyrun claude … attach|hand  |
  |   | stdio (MCP "laptop")   |          |   PENJAGA: allowlist, jail    |
  |   v                        |  1 sesi  |   root, folder rahasia, audit |
  | easybox-bridge             |   SSH    |   |                           |
  |   ^ soket unix             |          |   v                           |
  | easybox-hand-connect <pane>+<========>+ claude mcp serve (cwd = root) |
  +----------------------------+          +-------------------------------+
```

```bash
cd ~/proyek/toko                         # root = folder ini
easyrun claude contoh-box w1 attach      # buka pane w1 (sesi "default", sama dengan Konsol mode herdr); lepas dari herdr = selesai
easyrun claude contoh-box kerja:w2 hand  # tangan saja; lihat pane lewat Konsol di browser; Ctrl-C = lepas
easyrun claude contoh-box ls             # pane, sesi, jalan?, laptop yang tersambung
easyrun claude contoh-box w1 stop        # hentikan claude di pane itu
```

| Aksi | Yang terjadi |
|---|---|
| `attach [--read-only] [--allow-home]` | Periksa laptop (root sah, `claude` ada dan `claude mcp serve` jalan, ada terminal) → satu sambungan ssh master (ControlMaster) → `easybox version` (protokol 1, claude terpasang & login) → `easybox ensure <sesi> <pane>` → tangan berjalan di latar lewat `easybox-hand-connect <pane> --wait 60`, disambung ulang otomatis (jeda 1–30 dtk) selama UI hidup → UI `ssh -t … easybox attach-ui <sesi> <pane>`. Saat UI keluar: tangan dilepas, master ditutup, ringkasan dicetak (jumlah panggilan, yang ditolak, path log audit). |
| `hand [--read-only] [--allow-home]` | Sama tanpa UI; setiap aksi dicetak di terminal. Bila master ssh putus, sertifikat diperbarui dulu (bawaan berumur 1 jam) lalu master dibuka ulang; ditolak autentikasi 3× berturut-turut → berhenti dengan catatan (`easyrun login`). |
| `ls` | `easybox ls`, satu sambungan ssh biasa. |
| `stop` | `easybox stop <pane>`. |

`<sesi>` dan `<pane>`: diawali huruf/angka, sisanya huruf/angka/`._-`, maks 40 karakter (`-h`, `.`, `..`, `.x` ditolak). Sambung ulang tangan (keduanya): setelah pernah tersambung, `easybox ls` diperiksa dulu — bila pane kini dipegang tangan lain (laptop lain, atau laptop & folder yang sama dari proses easyrun lain; dibedakan lewat host/user/root/mode hello + `connected_at` sambungan ini), tangan berhenti dan tidak merebutnya kembali walau pemberitahuan "digantikan" hilang (laptop tidur, jaringan putus). Bila tangan tidak pernah tersambung, ringkasan akhir menyebut galat terakhirnya.

Penjaga laptop (laptop tidak percaya box):

- Hanya `Bash`, `Read`, `Edit`, `Write` (`--read-only`: hanya `Read`); daftar tool dari `claude mcp serve` disaring ke daftar itu, tool lain ditolak.
- `file_path` wajib di dalam root setelah symlink diikuti (termasuk symlink yang targetnya belum ada); komponen `..` ditolak; berkas baru di folder baru boleh.
- Folder rahasia ditolak walau di dalam root: `~/.ssh ~/.aws ~/.gnupg ~/Library/Keychains ~/.config/gh ~/.kube ~/.docker ~/.netrc ~/.easyrun ~/.claude ~/.claude.json ~/.password-store ~/.config/gcloud ~/.azure ~/.npmrc ~/.pypirc ~/.git-credentials`, folder config easyrun yang dipakai, config tangan, dan `$CLAUDE_CONFIG_DIR` (tanpa beda huruf besar/kecil; symlink ke folder itu juga).
- Root ditolak bila `/`, home, folder yang memuat home (kecuali `--allow-home`), atau di dalam folder rahasia.
- `Bash` dengan `run_in_background` / `dangerouslyDisableSandbox` ditolak. **Perintah Bash sendiri tidak dibatasi ke root** (sama dengan terminal biasa); pakai `--read-only` bila ragu.
- Permintaan dari `claude mcp serve` ke klien dijawab "tidak didukung" di laptop; hanya `notifications/tools/list_changed` yang diteruskan ke box.
- `claude mcp serve` dijalankan dengan cwd = root, `CLAUDE_CONFIG_DIR` terpisah, tanpa `ANTHROPIC_API_KEY`/`CLAUDE_CODE_OAUTH_TOKEN`/`ANTHROPIC_AUTH_TOKEN`. Perintah itu tidak terdokumentasi resmi; bila tool yang diharapkan hilang atau skemanya berubah, easyrun memperingatkan (panggilan yang tidak cocok ditolak, bukan diloloskan).
- `CLAUDE.md`, `.claude/CLAUDE.md`, `CLAUDE.local.md` di root (≤ 20.000 karakter) dikirim ke box sebagai instruksi proyek, lewat pemeriksaan path yang sama.
- Teks dari box (perintah Bash, path, nama tool) yang dicetak ke terminal atau ditulis ke log audit dinetralkan: karakter kontrol C0/C1, DEL, pemisah baris Unicode, dan penanda arah teks (bidi) tampil sebagai escape (`\x1b`, `\r`, `\u202e`), jadi box tidak bisa menyamarkan aksinya dengan escape ANSI/OSC. Teks Unicode biasa tidak diubah.

Butuh: Claude Code di laptop (tidak perlu login) dan di box (sudah login: `easyrun ssh <box>` lalu `claude`), box versi terbaru (perintah `easybox`). Belum didukung di Windows (OpenSSH Windows tidak punya ControlMaster); `ls` dan `stop` tetap jalan.

## Tunnel publik (`easyrun expose`)

Membuka aplikasi yang jalan di laptop ke internet lewat alamat publik https milik EasyRun, tanpa membuka port di router.

```
  laptop                                   EasyRun
  +-----------------------------+   1    +---------------------------+
  | easyrun expose 3000         |------->| panel: buat tunnel,       |
  |                             |<-------| tiket sekali pakai        |
  |                             |   2    +---------------------------+
  |  agen tunnel                |   3 WSS (tiket)  +----------------+
  |   ^ stream per pengunjung   |<================>| gerbang tunnel |<--- pengunjung
  |   v                         |                  +----------------+     https://<nama>-tunnel…
  | aplikasi localhost:3000     |
  +-----------------------------+
```

```bash
easyrun expose 3000                          # nama acak, dihapus saat berhenti
easyrun expose 3000 --name demo              # alamat tetap, dipakai ulang lain kali
easyrun expose 5173 --rewrite-host           # dev server yang menolak host asing (Vite)
easyrun expose 8080 --host 192.168.1.20      # aplikasi di mesin lain di jaringan lokal
easyrun tunnels                              # daftar tunnel tenant token CLI ini
easyrun tunnels rm demo                      # hapus; alamatnya langsung tidak berlaku
```

| Opsi | Arti | Bawaan |
|---|---|---|
| `<port>` | port aplikasi lokal (1–65535) | wajib |
| `--name NAMA` | tunnel bernama: tetap ada setelah berhenti; tunnel kamu sendiri dengan nama itu dipakai ulang (easyrun memberi tahu "memakai tunnel … yang sudah ada"). Nama diperiksa panel (huruf kecil, angka, `-`); nama tunnel sementara tidak bisa dipakai. `--name ""` (kosong) ditolak | nama acak dari panel, tunnel **sementara** |
| `--host HOST` | alamat aplikasi lokal | `localhost`: `::1` dan `127.0.0.1` sama-sama dicoba, jadi dev server yang hanya listen di `::1` (mis. Vite di Node ≥ 17 macOS) maupun aplikasi yang hanya listen di `127.0.0.1` terjangkau |
| `--rewrite-host` | header `Host` diganti menjadi `HOST:PORT` (tanpa `--host`: `localhost:PORT`) sebelum sampai ke aplikasi. `HOST` di sini hanya boleh huruf, angka, titik, tanda hubung, atau alamat IP tanpa zona (`%`); selain itu ditolak sebelum tunnel dibuat | `Host` asli pengunjung |

Opsi boleh ditulis sebelum atau sesudah `<port>`. `-h`/`--help` di posisi mana pun mencetak bantuan `easyrun expose`.

- Alamat publik dicetak (stdout) begitu tunnel siap. Pesan sambung ulang dan catatan lain ke stderr.
- Sebelum tunnel pertama kali siap, gangguan sesaat (tiket ditolak 429 dengan `Retry-After`, 5xx, jaringan, gerbang tidak terjangkau atau sedang restart/deploy, DNS salah) dicoba ulang selama maks. 60 detik sejak permintaan tiket pertama. Jedanya makin panjang (atau sesuai `Retry-After`), tetapi tidak melewati sisa waktu itu. Pesannya "gagal menyambung tunnel … (sisa waktu menyambung N detik)". Lewat batas itu easyrun berhenti dengan exit ≠ 0, menyebut alamat yang gagal (panel atau gerbang) beserta sebabnya, dan menghapus tunnel sementara buatannya. Penolakan pasti tetap langsung berhenti.
- Setelah pernah siap, sambungan yang putus ("tunnel terputus …") disambung ulang otomatis tanpa batas, dengan jeda yang makin panjang (maks. 30 detik). Setiap sambungan memakai tiket baru dari panel (sekali pakai, berumur pendek); token CLI tidak pernah dikirim ke gerbang.
- Alamat gerbang (`agent_url`) diperiksa di setiap tiket. Bila panel memindahkan tunnel ke gerbang lain, easyrun menyambung ke alamat baru itu ("panel memindahkan tunnel ke gerbang …").
- Berhenti tanpa sambung ulang (exit ≠ 0), sebelum maupun sesudah tunnel siap, bila panel menolak dengan alasan yang tidak sembuh dengan mencoba lagi: token dicabut, akun diblokir, tunnel dihapus atau dinonaktifkan admin, akses tunnel tenant dimatikan, bukan pembuat/owner tunnel, atau saklar tunnel publik platform dimatikan (503 `tunnel_disabled`: "tunnel publik sedang dimatikan di platform — jalankan perintahnya lagi nanti"; easyrun tidak menunggu saklar dinyalakan). Tunnel sementara buatan perintah ini tetap dicoba dihapus. Saat saklar mati, panel juga menolak penghapusannya, jadi easyrun memberi tahu bahwa tunnel itu tertinggal dan bisa dihapus dengan `easyrun tunnels rm <nama>` setelah saklar dinyalakan lagi. Batas laju (429, dengan `Retry-After`) dan gangguan sesaat (5xx tanpa alasan, jaringan) dicoba ulang.
- Gerbang yang menolak tiket sambungan (401, mis. tiket kedaluwarsa saat jabat tangan lambat) dicoba ulang dengan tiket baru maksimal 3 kali berturut-turut; bila tetap ditolak, easyrun berhenti dengan saran mengulang perintahnya (bukan `easyrun login`: token CLI tidak pernah dikirim ke gerbang).
- Ctrl-C atau SIGTERM (mis. `kill <pid>`) menghentikan tunnel dengan rapi; tunnel sementara yang **dibuat perintah ini** dihapus (upaya terbaik, batas 5 detik). Tunnel yang sudah ada sebelumnya (dipakai ulang lewat `--name`) tidak pernah dihapus. Ctrl-C yang jatuh tepat saat tunnel sementara sedang dibuat tetap menunggu jawaban panel (maks. 10 detik, dengan pesan) supaya tunnel itu tidak tertinggal; dengan `--name` tidak ada yang ditunggu. Sebelum ada Ctrl-C, pembuatan tunnel sementara hanya dibatasi batas waktu permintaan biasa (30 detik), karena panel bisa sah butuh lebih dari 10 detik. Bila panel tidak menjawab dalam batas itu, atau dalam 10 detik setelah Ctrl-C, easyrun berhenti dengan exit 1 dan memberi tahu bahwa tunnel itu mungkin sudah terbuat; periksa dengan `easyrun tunnels`, lalu hapus dengan `easyrun tunnels rm <nama>` bila ada. Tidak ada pembersihan otomatis untuk kasus ini. Dengan `--name` berlaku batas waktu permintaan biasa. Ctrl-C kedua keluar paksa tanpa menunggu pembersihan. Bila gagal dihapus, easyrun menyebut perintah `easyrun tunnels rm <nama>`-nya — kecuali tunnel itu sedang dinonaktifkan admin (tidak bisa dihapus siapa pun dan tidak melayani pengunjung selama itu).
- Belum ada `--detach`. Untuk berjalan di latar pakai tmux/screen (`tmux new -d -s tunnel 'easyrun expose 3000 --name demo'`) atau nohup (`nohup easyrun expose 3000 --name demo > expose.log 2>&1 &`; tetap jalan setelah terminal ditutup karena SIGHUP yang diabaikan nohup tidak dipasang ulang), lalu hentikan dengan `kill <pid>`.
- Bila belum ada aplikasi di `HOST:PORT`, easyrun memperingatkan tetapi tunnel tetap dibuka; pengunjung melihat halaman galat sampai aplikasinya jalan.
- Alamat gerbang (`agent_url`) dari panel wajib `wss://` (`ws://` hanya ke localhost untuk uji), juga di tiket sambung ulang.
- Tunnel bernama hanya dilayani satu sesi. Sambungan baru menggantikan sesi lama di gerbang, jadi `easyrun expose --name demo` yang jalan di dua tempat akan saling memutus terus. Bila panel menandai tunnel yang dipakai ulang masih aktif (field `active`, beserta `last_seen_at` bila ada), easyrun mencetak peringatan sebelum menyambung lalu tetap lanjut. Hentikan salah satu sesinya. Panel lama tanpa field ini tidak memicu peringatan.

Tunnel publik belum tersedia untuk semua tenant. Setiap alasan penolakan panel (`data.reason`) dijelaskan dengan kalimat dan langkah berikutnya: tunnel dimatikan di platform (`tunnel_disabled`; `expose` berhenti), belum diizinkan untuk tenant (`tunnel_not_allowed`), nama tidak sah (`tunnel_name_invalid`), nama/alamat sudah dipakai (`tunnel_name_taken`), batas jumlah tunnel tercapai (`tunnel_limit_reached`, dengan petunjuk `easyrun tunnels`; tunnel yang dinonaktifkan admin ikut dihitung dan disebut namanya), tunnel milik anggota lain (`tunnel_forbidden`; owner org menghapusnya lewat panel, karena lewat CLI "owner" hanya berlaku untuk tenant pribadi), dinonaktifkan admin (`tunnel_revoked`), sudah dihapus (`tunnel_not_found`), dan terlalu banyak permintaan (`rate_limited`, dengan lama tunggunya bila disebut panel). Pesan dari panel dan gerbang dibersihkan dari karakter kendali sebelum dicetak.

## Build dari source (`easyrun deploy`, `easyrun builds`)

Untuk aplikasi pribadi (`pv-…`) yang sudah ditautkan ke repo GitHub lewat panel EasyRun (target `app_source`): platform membangun image dari Dockerfile di commit yang diminta, lalu memasangnya ke aplikasi.

```sh
easyrun deploy --app pv-toko                  # picu build + pasang, cetak id deploy
easyrun deploy --app pv-toko --follow         # ikuti sampai selesai (cocok untuk CI)
easyrun deploy --app pv-toko --commit 1a2b3c4 # bangun commit tertentu
easyrun builds list --app pv-toko             # riwayat deploy (terbaru dulu)
easyrun builds logs -f --app pv-toko          # log build deploy terbaru, ikuti sampai selesai
easyrun builds logs --deploy <id deploy>      # log build satu deploy (potret saat ini)
git config easyrun.app pv-toko                # sekali per repo: --app tidak perlu diketik lagi
```

- **Aplikasi.** `--app`, lalu env `EASYRUN_APP`, lalu `git config easyrun.app` di folder ini. Tautan repo, branch, folder, dan Dockerfile diatur di panel; CLI tidak membuat atau mengubah tautan.
- **Commit yang dibangun.** `--commit SHA` (7–40 karakter hex) bila diberikan. Tanpa itu: bila folder ini repo git yang salah satu remote-nya adalah repo tautan (`github.com/<owner>/<repo>`), yang dibangun commit `HEAD` lokal. Commit itu harus sudah di-push: bila tidak termuat di branch remote mana pun (`git branch -r --contains HEAD` kosong), easyrun berhenti sebelum memicu apa pun dan menyarankan `git push`. Commit itu juga harus termuat di branch tautan pada remote repo tautan (mis. `origin/main`, menurut ref remote di repo lokal): bila kamu sedang di branch lain yang sudah di-push, easyrun berhenti dan menyarankan `--latest` atau `--commit <sha>`, supaya kode di luar branch tautan tidak terpasang tanpa disengaja (`--commit` tetap memasang commit mana pun yang kamu sebut). Di luar repo itu, atau dengan `--latest`, yang dibangun commit terbaru branch tautan di GitHub. Perubahan yang belum di-commit tidak pernah ikut: sumber selalu diambil platform dari GitHub.
- **`--follow` / `-f`.** Perubahan status dicetak ke stderr (antre → menyiapkan → membangun image → memasang → terpasang), log build ke stdout begitu build ada (selagi build masih antre, log ditunggu; aliran yang terputus disambung ulang tanpa mengulang baris yang sudah dicetak). Kode keluar 0 bila versi baru terpasang atau image menunggu persetujuan tinjauan di panel; 1 bila build/deploy gagal, dibatalkan, digantikan deploy yang lebih baru, panel menolak, atau belum selesai setelah 2 jam. Gangguan sesaat saat memeriksa status (jaringan, 5xx) dicoba ulang sampai 5 kali berturut-turut. Ctrl-C hanya berhenti mengikuti; deploy tetap berjalan di platform (batalkan lewat panel).
- **`builds logs`.** Tanpa `-f`: log yang sudah ada saat ini, lalu selesai. Dengan `-f`: build yang belum mulai atau masih antre ditunggu (deploy yang belum punya build: paling lama 5 menit), log diikuti sampai habis, lalu status build ditunggu sampai final (image masih diunggah dan diverifikasi setelah log berakhir; paling lama 10 menit). Hasilnya (durasi, ukuran image, atau sebab gagal) dicetak ke stderr dan kode keluar 1 bila build gagal, kehabisan waktu, atau dibatalkan. Tanpa `--deploy`: selalu deploy terbaru aplikasi. Bila deploy terbaru masih berjalan dan build-nya belum mulai, `-f` menunggunya, dan tanpa `-f` easyrun berhenti dengan kode 1 (tidak mundur diam-diam ke deploy lama). Bila deploy terbaru berakhir tanpa build, yang ditampilkan log build deploy sebelumnya dengan catatan di stderr, kecuali `-f` saat deploy terbaru gagal, dibatalkan, atau digantikan: itu kode keluar 1. stdout hanya berisi baris log, jadi aman di-pipe (`| grep`, `> build.log`). Panel membatasi 4 aliran log per tenant dan 30 menit per sambungan; aliran yang terputus selagi build masih berjalan disambung ulang dan baris yang sudah dicetak dilewati (berdasarkan jumlah baris). Bila tiga sambungan beruntun gagal atau tidak membawa baris baru, easyrun berhenti dengan kode 1.
- **Log tidak dipercaya.** Baris log berasal dari proses build (isi repo), jadi urutan escape terminal (warna, kursor, judul jendela, tautan) dan karakter kendali dibuang sebelum dicetak.
- **Hak.** Memicu deploy hanya untuk owner tenant; riwayat dan log bisa dibaca anggota. Yang dipakai adalah tenant token CLI ini (tenant yang aktif saat login disetujui).

Penolakan panel (`data.reason`) dijelaskan dengan kalimat dan langkah berikutnya: fitur dimatikan di platform (503 `github_deploy_disabled` / `github_build_disabled`: "… belum diaktifkan di platform ini — tidak ada yang rusak di sisimu"; tidak ada yang dipicu dan tidak ada yang dicoba ulang), bukan owner (`github_owner_only`), deploy lain sedang berjalan (`github_deploy_busy`), batas deploy manual per jam (`github_rate_limited`, dengan lama tunggu dari `Retry-After`), GitHub belum terhubung (`github_not_connected`), repo tautan tidak terjangkau atau tautan nonaktif (`github_repo_unreachable`), tautan/deploy tidak ditemukan (`github_not_found`), deploy belum punya build (`github_no_build`), dan isian salah (`github_invalid_input`, kalimat panel apa adanya).

Deploy yang gagal membawa `error_code`; easyrun menerjemahkannya:

| `error_code` | Yang dicetak easyrun |
|---|---|
| `build_build_failed`, `build_failed` | build gagal: ada langkah di Dockerfile yang gagal — periksa log build (ditambah ringkasan galat dari platform bila ada) |
| `build_fetch_failed`, `github_fetch_failed` | sumber/commit tidak bisa diambil dari GitHub — pastikan commit sudah di-push dan GitHub App EasyRun masih punya akses |
| `build_timeout`, `build_timed_out`, `build_queue_timeout`, `timeout` | build melewati batas waktu / terlalu lama menunggu giliran / deploy melewati batas waktu |
| `build_out_of_memory` | build kehabisan memori |
| `build_quota_exceeded` | kuota menit build tenant untuk bulan ini sudah habis |
| `build_start_failed`, `build_prepare_failed` | build tidak bisa dimulai / disiapkan di platform — coba lagi; bila berulang, hubungi dukungan |
| `build_lost`, `build_job_lost`, `build_evicted`, `build_image_missing`, `build_verify_failed`, `build_source_token_missing` | gangguan di sisi platform — jalankan deploy lagi |
| `image_upgrade_failed` | image berhasil dibangun, tetapi gagal dipasang ke aplikasi |
| kode lain | "build gagal (kode …)" atau "deploy gagal (kode …)" |

> **Catatan kecocokan panel.** Rute `/api/v1/github/*` panel saat ini hanya menerima sesi panel (browser) dan menolak token CLI dengan 401 "token CLI hanya berlaku untuk perintah easyrun (SSH box) …". Sampai panel membuka rute itu untuk token CLI, `deploy` dan `builds` berhenti dengan "panel ini belum menerima token CLI untuk deploy dan build … `easyrun login` ulang tidak membantu". Perintahnya sudah mengikuti kontrak rute itu, jadi tidak perlu rilis CLI baru saat panel membukanya.

## Riwayat versi dan rollback (`easyrun deployments`, `easyrun rollback`)

```sh
easyrun deployments contoh-box                 # 20 versi terbaru; --limit sampai 100
easyrun rollback contoh-box 0c9be812           # minta kembali ke versi itu
easyrun rollback contoh-box 0c9be812 --wait    # tunggu sampai aktif (cocok untuk CI)
```

```
ID        STATUS            VERSI    ASAL    DIBUAT                KETERANGAN
9f31c2aa  sedang disiapkan  a1b2c3d  push    2026-12-24 10:02 WIB  -
51d0e7b4  berjalan          77aa01f  push    2026-12-23 09:11 WIB  -
0c9be812  pernah berjalan   5e5e5e5  manual  2026-12-20 14:40 WIB  bisa dikembalikan
```

- **`<box>`.** Sama seperti perintah lain. Nama dan hostname dicari lewat daftar box, yang tidak tersedia selama SSH dimatikan di platform; id website (UUID) selalu bisa dipakai. Opsi boleh ditulis sebelum atau sesudah argumen.
- **Status.** `berjalan` hanya untuk versi yang sedang melayani. `sedang disiapkan`: versi `berjalan` tetap melayani sampai versi ini siap. `gagal`: tidak pernah aktif, alasannya di kolom keterangan. `digantikan`: tidak sempat aktif karena ada perubahan yang lebih baru.
- **Kolom.** VERSI = commit (7 karakter), lalu tag atau digest image, lalu versi chart. ID = 8 karakter pertama; bila ada yang sama di daftar itu, semua id dicetak penuh.
- **Alamat tiap versi.** Kolom ALAMAT di ujung tabel hanya muncul bila ada versi yang punya alamat sendiri. `(paling lama sampai …)`: versi itu sudah digantikan dan berhenti paling lambat pada waktu itu. `(tidak berjalan)`: alamatnya masih tercatat, tetapi versinya sudah berhenti.
- **Yang kembali.** Aplikasi, variabel lingkungan, dan perintah start versi itu. Paket, isi database, dan berkas tidak ikut kembali.
- **`<id versi>` wajib.** UUID penuh atau awalan minimal 8 karakter yang cocok dengan tepat satu dari 100 versi terbaru; easyrun tidak memilih "versi sebelumnya" sendiri. Boleh-tidaknya diputuskan panel, dan kalimat penolakannya dicetak apa adanya (mis. secret versi itu sudah dicabut, atau perintah release sedang berjalan).
- **Tanpa `--wait`**, kode keluar 0 berarti permintaan diterima. Versi itu bisa langsung aktif ("kembali ke versi …") atau masih disiapkan ("sedang disiapkan …").
- **`--wait`** memeriksa riwayat tiap 3 detik: perubahan status ke stderr, hasil akhir ke stdout. Kode 0 bila versi itu aktif; 1 bila gagal (versi sebelumnya tetap berjalan), digantikan perubahan lain, atau belum siap setelah 45 menit. Gangguan sesaat (jaringan, 5xx) dicoba ulang sampai 5 kali berturut-turut. Ctrl-C hanya berhenti menunggu; rollback tetap berjalan di platform.
- **Jawaban yang hilang.** Permintaan rollback dikirim tepat satu kali. Bila jawabannya tidak sampai atau 5xx, easyrun mencari hasilnya di riwayat (5 kali, jeda 3 detik). Bila tidak ditemukan: "hasil rollback tidak diketahui", kode 1; periksa dengan `easyrun deployments` sebelum mengulang.

Kode keluar kedua perintah: 0 berhasil atau diterima (termasuk versi yang memang sudah berjalan), 1 gagal, ditolak, atau tidak diketahui, 2 salah pemakaian.

Token CLI bisa mengembalikan versi atas nama setiap anggota tenant, sama dengan haknya di panel. Panel yang belum membuka kedua rute ini untuk token CLI dijawab dengan "panel ini belum menerima token CLI untuk riwayat versi dan rollback".

## Yang disimpan, dan di mana

Semua di `~/.easyrun/` (folder 0700):

| Berkas | Isi | Izin |
|---|---|---|
| `config.json` | `api_url` (hanya bila diisi lewat `login --api-url`) | 0600 |
| `credentials.json` | token CLI (`erc_…`), id token, email, kedaluwarsa, dan alamat API penerbitnya | 0600 |
| `ssh/id_ed25519`, `ssh/id_ed25519.pub` | kunci SSH khusus easyrun, dibuat otomatis | 0600 / 0644 |
| `ssh/<id-box>-cert.pub` | sertifikat SSH berumur pendek (bawaan 1 jam) untuk satu box | 0600 |
| `known_hosts` | kunci host box (`StrictHostKeyChecking accept-new`, per id box: tetap berlaku bila alamat box diganti, dan hostname bekas box lain tidak memicu "host key changed") | dibuat `ssh` |
| `clock.json` | selisih jam laptop dengan server (dari header `Date`), supaya umur sertifikat dinilai dengan jam server | 0600 |
| `claude-audit.log` | `easyrun claude`: satu baris per aksi (waktu lokal, path atau perintah Bash, penolakan, sambung/lepas) — tanpa isi berkas atau keluaran perintah; dipindah ke `.1` setelah 10 MiB | 0600 |
| `claude-hand/` | `CLAUDE_CONFIG_DIR` untuk `claude mcp serve` milik tangan (terpisah dari config Claude-mu) | 0700 |
| `cm/` | soket ssh ControlMaster per jalan `easyrun claude` + `<soket>.pid` (pid easyrun pemilik dan pid master), dihapus saat selesai (bila path folder config terlalu panjang untuk soket unix: `$TMPDIR/easyrun-<uid>/`). Master yatim dari jalan yang mati mendadak (SIGKILL/panic) dibersihkan di jalan berikutnya: hanya bila pemiliknya sudah mati (`ssh -O exit` lewat soketnya); di Linux master juga menerima SIGTERM saat easyrun mati | 0700 |

`ssh-config --write` juga menulis di luar `~/.easyrun/`:

| Berkas | Isi | Izin |
|---|---|---|
| `~/.ssh/easyrun/<id-box>.conf` | blok satu box, ditimpa setiap `--write` | 0600 (folder 0700) |
| `~/.ssh/config` | hanya satu baris `Include ~/.ssh/easyrun/*.conf` di puncaknya | 0600 bila baru dibuat; selain itu tidak diubah |
| `~/.ssh/config.easyrun.bak` | salinan `~/.ssh/config` sebelum diubah pertama kali, dibuat sekali | 0600 |

Catatan keamanan:

- Login: tautan aktivasi tidak memuat kode, dan halaman aktivasi tidak mengisinya otomatis. Kode harus diketik dari terminalmu sendiri, jadi tautan dari penipu tidak bisa membuatmu menyetujui perangkatnya tanpa sadar. Jangan setujui kode yang tidak kamu lihat di terminalmu.
- Kunci privat tidak pernah dicetak atau dikirim; panel hanya menerima kunci publiknya untuk ditandatangani.
- `easyrun ssh` dan blok `ssh-config` selalu memasang `ForwardAgent no` dan `ForwardX11 no`, jadi agent SSH dan X11 laptop tidak terbawa ke box walau `Host *` milikmu menyalakannya. Box juga mematikan keduanya di sshd. `ClearAllForwardings` sengaja tidak dipakai, karena opsi itu juga mematikan `-L`, yang dibutuhkan VS Code Remote-SSH.
- Pengalihan HTTP (3xx) dari server API tidak pernah diikuti, supaya token tidak terkirim ke alamat lain. Pengalihan dilaporkan sebagai galat beserta tujuannya.
- Sertifikat box terikat ke token yang memintanya. `login` dan `logout` membuang semua `ssh/*-cert.pub`, sehingga pengguna berikutnya di laptop yang sama tidak bisa memakai sertifikat pengguna sebelumnya.
- Token hanya dikirim ke alamat API yang menerbitkannya. Bila `EASYRUN_API_URL` menunjuk server lain, easyrun meminta login ulang alih-alih mengirim token.
- `credentials.json` atau kunci privat yang bisa dibaca grup/pengguna lain ditolak dipakai (seperti OpenSSH), dengan petunjuk `chmod 600`. `logout` tetap jalan supaya token seperti itu bisa dicabut.
- Berkas ditulis atomik (berkas sementara 0600 lalu rename), jadi tidak pernah setengah jadi atau sempat terbuka.
- Token bisa dicabut kapan saja dari panel: Pengaturan akun → Perangkat CLI. Setelah dicabut, sambungan baru ditolak (setiap sambungan butuh tiket yang diminta dengan token, walau sertifikatnya belum kedaluwarsa), dan sesi yang sedang berjalan diputus panel pada pemeriksaan ulang berkala.
- Di Windows, izin berkas mengikuti ACL folder pengguna; pemeriksaan bit izin Unix dilewati.

## Pesan penolakan

| Situasi | Yang dicetak easyrun |
|---|---|
| Panel menolak dengan 409 (aplikasi tanpa SSH, box belum siap, alamat sedang diganti, sedang diproses) | kalimat panel apa adanya, karena panel yang tahu alasannya |
| Batas jumlah sesi SSH (429 saat membuka sambungan) | "batas sesi SSH tercapai (untuk box ini, tenant, atau platform); tutup sesi lain atau coba lagi …" |
| Terlalu sering meminta sertifikat/tiket (429) | kalimat batas laju dari panel + lama tunggu dari `Retry-After` |
| Saklar SSH platform mati (503 "SSH belum tersedia") | "SSH sedang dimatikan di platform" |
| Token CLI ditolak saat meminta daftar box, sertifikat, atau tiket (401) | "sesi CLI tidak berlaku (kedaluwarsa atau dicabut) — jalankan: easyrun login" |
| Akun diblokir di EasyRun (401 `data.reason: user_banned`, atau pesan "akun Anda diblokir" dari panel lama; juga penolakan tiket di gerbang), di semua perintah | "akun ini diblokir di EasyRun — hubungi admin atau dukungan EasyRun (login ulang tidak membantu)", tanpa saran `easyrun login` |
| Panel menolak saat membuka sambungan (401; biasanya tiket sekali pakai 30 detik sudah kedaluwarsa) | kalimat panel, lalu "ulangi perintahnya; bila tetap gagal, jalankan: easyrun login" |
| `expose`: gerbang tunnel tetap menolak tiket sambungan (401) setelah dicoba ulang dengan tiket baru | "gerbang tunnel berulang kali menolak tiket sambungan", kalimat gerbang, lalu "ulangi perintahnya" |
| `expose`: tunnel belum tersambung dalam 60 detik (panel tidak memberi tiket, atau gerbang tidak terjangkau) | "gagal menyambung tunnel: panel … tidak memberi tiket dalam 60 detik: …" atau "gagal menyambung tunnel ke gerbang … dalam 60 detik: …", dengan sebab percobaan terakhir (penolakan tiket gerbang: "… ulangi perintahnya") |
| Box mengirim galat lewat saluran (mis. image belum mendukung SSH) | kalimatnya apa adanya, tercetak sebelum pesan "Connection closed" milik ssh, dan keluar dengan kode ≠ 0 |

## Pengembangan

Modul `github.com/EasyRunTech/easyrun-tunnel-agent` privat. Sekali saja di mesin pengembang:

```bash
go env -w GOPRIVATE='github.com/EasyRunTech/*'
# lalu pastikan git bisa membaca repo EasyRunTech (ssh key, gh auth, atau token)
```

```bash
go test ./...
bash scripts/test-install.sh    # uji pemasang terhadap server lokal, tanpa jaringan luar
bash scripts/test-dist.sh       # uji image server distribusi (butuh docker)
```

Semua uji memakai panel palsu (`httptest`), tidak pernah server EasyRun. Uji `expose` juga memakai gerbang tunnel palsu (WebSocket + yamux, kontrak kabel modul `easyrun-tunnel-agent`) yang membuka stream dan melakukan GET HTTP sampai aplikasi lokal. Uji `TestE2ESSHLewatTunnelKeSshd` menjalankan `ssh` dan `sshd -i` sungguhan bila keduanya terpasang (dilewati bila tidak): di Linux sampai perintah jalan dan 4 MiB bolak-balik; di macOS sampai autentikasi sertifikat (sshd non-root ditolak audit BSM setelah login).

`easyrun claude`: uji penjaga di `internal/claudehand`; uji alur CLI memakai `ssh`/`claude` palsu (biner uji); `TestE2EClaudeLewatControlMaster` (Linux, ssh + `sshd -i` sungguhan) membuktikan semua saluran berbagi satu tiket/WebSocket/autentikasi. Uji silang dengan jembatan python rujukan P1 dan `claude mcp serve` sungguhan (dilewati di CI):

```bash
EASYBOX_P1_DIR=/path/ke/easybox-poc go test ./internal/claudehand -run TestSilangJembatanP1 -v
```

## Rilis dan distribusi

Repo ini privat, jadi program dibagikan lewat server distribusi sendiri di `https://easyrun.io/cli` (Deployment `cli-dist` di namespace `easyrun-system`, path `/cli` di ingress `web`), bukan lewat GitHub.

1. Dorong tag `vX.Y.Z`. Workflow `release` membangun program untuk tiap sistem (`go build -trimpath -ldflags "-s -w -X …/internal/version.Version=<tag>"`) beserta `.sha256`, lalu:
   - menerbitkannya sebagai rilis GitHub (seperti sebelumnya);
   - membangun image `dist/` dan push ke Harbor: `registry.easyrun.io/easyrun-cli/easyrun-cli-dist:sha-<commit tag>`.
2. Jalankan workflow `deploy-primary` (manual) dengan `sha` = commit tag tersebut (40 hex). Gagal rollout → otomatis undo.

Tata letak yang disajikan (kontrak dengan `install.sh` dan `dist/nginx.conf`; nama aset tidak berubah):

| Path | Isi | Cache |
|---|---|---|
| `/cli/install.sh` | pemasang | 5 menit |
| `/cli/latest/<aset>`, `<aset>.sha256` | salinan versi terbaru | 5 menit |
| `/cli/latest/VERSION` | tag versi terbaru | 5 menit |
| `/cli/vX.Y.Z/<aset>`, `<aset>.sha256` | versi tertentu, termasuk rilis lama `v0.3.0` (env `LEGACY_VERSIONS` di `release.yml`, diunduh dari rilis GitHub repo ini) | 1 tahun, immutable |

Secret repo yang dibutuhkan (tidak dibuat otomatis):

| Secret | Dipakai di | Isi |
|---|---|---|
| `MODULE_READ_TOKEN` | `ci`, `release` | token GitHub hanya-baca (fine-grained, Contents: read) untuk repo modul privat `EasyRunTech/*`, dipakai lewat `git config url.…insteadOf` dengan `GOPRIVATE=github.com/EasyRunTech/*` |
| `HARBOR_USERNAME` / `HARBOR_PASSWORD` | `release` | robot Harbor dengan hak push ke project `easyrun-cli` |
| `HARBOR_PULL_USERNAME` / `HARBOR_PULL_PASSWORD` | `deploy-primary` | robot Harbor hanya-pull, untuk menunggu image dan mengambil digest |

Repo var opsional `HARBOR_REGISTRY` (bawaan `registry.easyrun.io`) dan `HARBOR_PROJECT` (bawaan `easyrun-cli`). Manifest k8s (Deployment/Service `cli-dist`, path `/cli` di ingress `web`, imagePullSecret) dan izin runner deploy untuk `cli-dist` ada di easyrun-ops.
