package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/EasyRunTech/easyrun-cli/internal/api"
)

// Perintah "build dari source" (easyrun-docs#6 B3): `easyrun deploy` dan
// `easyrun builds`. Keduanya memakai rute /github/* panel untuk target
// app_source (aplikasi pribadi pv-… yang ditautkan ke repo GitHub).

// EnvApp — id aplikasi (pv-…) bawaan untuk `deploy` dan `builds` bila --app
// tidak diberikan.
const EnvApp = "EASYRUN_APP"

// gitConfigApp — kunci `git config` per repo untuk id aplikasi bawaan.
const gitConfigApp = "easyrun.app"

const (
	// deployPollInterval — jeda antar-pemeriksaan status saat --follow.
	deployPollInterval = 3 * time.Second
	// deployFollowMax — --follow berhenti menunggu setelah selama ini (build
	// dibatasi panel maks. 60 menit, ditambah antrean dan pemasangan).
	deployFollowMax = 2 * time.Hour
	// deployPollFailMax — gangguan beruntun (jaringan/5xx) yang ditoleransi
	// saat memeriksa status sebelum --follow menyerah.
	deployPollFailMax = 5
	// deployLogAttempts — percobaan membuka log build saat --follow (log
	// bisa belum tersedia tepat setelah build dibuat).
	deployLogAttempts = 3
	// gitTimeout — batas satu perintah git lokal.
	gitTimeout = 5 * time.Second
)

const deployMore = `  --app ID        id aplikasi (pv-…). Bawaan: env ` + EnvApp + `, lalu ` + "`git config " + gitConfigApp + "`" + ` repo ini
  --commit SHA    bangun commit ini (7–40 karakter hex)
  --latest        bangun commit terbaru branch tautan di GitHub, abaikan repo lokal
  -f, --follow    ikuti sampai selesai: status ke stderr, log build ke stdout;
                  kode keluar ≠ 0 bila build/deploy gagal, dibatalkan, atau digantikan
  Tanpa --commit/--latest: bila folder ini repo git yang remote-nya repo tautan,
  yang dibangun commit HEAD lokal (harus sudah di-push); selain itu commit terbaru
  branch tautan. Aplikasi harus sudah ditautkan ke repo lewat panel EasyRun, dan
  hanya owner tenant yang boleh memicu deploy.
`

const buildsMore = `  list [--app ID]                        riwayat deploy aplikasi (terbaru dulu)
  logs [-f] [--deploy ID] [--app ID]     log build ke stdout
    -f, --follow   ikuti sampai build selesai; kode keluar ≠ 0 bila build gagal
    --deploy ID    id deploy (dari ` + "`easyrun deploy`" + ` atau ` + "`easyrun builds list`" + `);
                   tanpa ini: deploy terbaru aplikasi yang punya build
  --app: lihat ` + "`easyrun deploy --help`" + `. Tanpa sub-perintah = list.
`

var (
	appIDRe     = regexp.MustCompile(`^pv-[A-Za-z0-9][A-Za-z0-9._-]{0,125}$`)
	commitSHARe = regexp.MustCompile(`^[0-9a-fA-F]{7,40}$`)
	fullSHARe   = regexp.MustCompile(`^[0-9a-f]{40}$`)
	ansiRe      = regexp.MustCompile("\x1b(?:\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\)?|[@-Z\\\\-_])")
)

// ---------- argumen ----------

// newFlagSet — paket flag tanpa keluaran bahasa Inggrisnya (lihat
// parseExposeArgs).
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	return fs
}

// parseFlags — ok=false → keluar dengan code. Argumen posisi tidak diterima.
func (a *App) parseFlags(cmd string, fs *flag.FlagSet, args []string) (code int, ok bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return a.commandHelpFor(cmd), false
		}
		return a.usageError(cmd, api.Clean(err.Error())), false
	}
	if fs.NArg() > 0 {
		return a.usageError(cmd, "argumen tak terduga: "+api.Clean(strings.Join(fs.Args(), " "))), false
	}
	return 0, true
}

func flagSet(fs *flag.FlagSet, name string) bool {
	set := false
	fs.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

// resolveApp — id aplikasi: --app → env EASYRUN_APP → `git config
// easyrun.app` di folder ini. Galat = kalimat galat pemakaian.
func (a *App) resolveApp(ctx context.Context, fs *flag.FlagSet, val string) (string, error) {
	src := "--app"
	if !flagSet(fs, "app") {
		src, val = "env "+EnvApp, a.Getenv(EnvApp)
		if strings.TrimSpace(val) == "" {
			src = "git config " + gitConfigApp
			val, _ = a.git(ctx, "config", "--get", gitConfigApp)
		}
	}
	val = strings.TrimSpace(val)
	if val == "" {
		if src == "--app" {
			return "", errors.New("--app tidak boleh kosong")
		}
		return "", fmt.Errorf("butuh --app <id aplikasi pv-…> (atau env %s, atau `git config %s pv-…` di repo ini)", EnvApp, gitConfigApp)
	}
	if !appIDRe.MatchString(val) {
		return "", fmt.Errorf("id aplikasi %q (dari %s) tidak sah — id aplikasi pribadi berbentuk pv-…, lihat halaman aplikasi di panel EasyRun", api.Clean(val), src)
	}
	return val, nil
}

// ---------- git lokal ----------

// git — jalankan git di folder kerja; keluaran tanpa spasi tepi. Galat bila
// git tidak ada, folder ini bukan repo, atau perintahnya gagal.
func (a *App) git(ctx context.Context, args ...string) (string, error) {
	wd := a.Getwd
	if wd == nil {
		wd = os.Getwd
	}
	dir, err := wd()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	if a.Git != nil {
		out, err := a.Git(ctx, dir, args...)
		return strings.TrimSpace(out), err
	}
	look := a.LookPath
	if look == nil {
		look = exec.LookPath
	}
	bin, err := look("git")
	if err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	env := os.Environ
	if a.Environ != nil {
		env = a.Environ
	}
	cmd.Env = append(env(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// githubRepoOf — "owner/repo" (huruf kecil) dari URL remote GitHub
// (https://github.com/o/r(.git), git@github.com:o/r.git,
// ssh://git@github.com[:port]/o/r.git, git://…); "" bila bukan github.com.
func githubRepoOf(remote string) string {
	s := strings.TrimSpace(remote)
	var host, path string
	if i := strings.Index(s, "://"); i >= 0 {
		rest := s[i+3:]
		host, path, _ = strings.Cut(rest, "/")
	} else {
		// Bentuk scp: [user@]host:path
		var ok bool
		host, path, ok = strings.Cut(s, ":")
		if !ok || strings.Contains(host, "/") {
			return ""
		}
	}
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	host, _, _ = strings.Cut(host, ":")
	switch strings.ToLower(host) {
	case "github.com", "www.github.com", "ssh.github.com":
	default:
		return ""
	}
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if strings.Count(path, "/") != 1 {
		return ""
	}
	return strings.ToLower(path)
}

// unpushedError — HEAD lokal belum ada di remote mana pun.
type unpushedError struct{ sha, repo string }

func (e *unpushedError) Error() string {
	return fmt.Sprintf("commit HEAD lokal %s belum di-push ke %s, jadi tidak bisa dibangun — jalankan `git push` dulu, atau pakai --latest (commit terbaru branch tautan) / --commit <sha>", short(e.sha), e.repo)
}

// localCommit — commit HEAD repo git di folder ini BILA salah satu remote-nya
// adalah repo tautan; "" bila bukan (bukan repo git, git tidak ada, atau
// repo lain). HEAD yang tidak termuat di branch remote mana pun (belum
// di-push) → *unpushedError: build pasti gagal mengambil sumbernya.
func (a *App) localCommit(ctx context.Context, link *api.GitHubLink) (string, error) {
	want := strings.ToLower(strings.TrimSpace(link.RepoFullName))
	if want == "" {
		return "", nil
	}
	remotes, err := a.git(ctx, "config", "--get-regexp", `^remote\..*\.url$`)
	if err != nil {
		return "", nil
	}
	match := false
	for _, ln := range strings.Split(remotes, "\n") {
		if f := strings.Fields(ln); len(f) == 2 && githubRepoOf(f[1]) == want {
			match = true
		}
	}
	if !match {
		return "", nil
	}
	sha, err := a.git(ctx, "rev-parse", "HEAD")
	if err != nil || !fullSHARe.MatchString(sha) {
		return "", nil
	}
	if branches, err := a.git(ctx, "branch", "-r", "--contains", sha); err == nil && branches == "" {
		return "", &unpushedError{sha: sha, repo: api.Clean(link.RepoFullName)}
	}
	return sha, nil
}

func short(sha string) string {
	sha = api.Clean(sha)
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// ---------- galat ----------

// panelCLITokenRejected — awal pesan 401 middleware JWT panel saat rute
// hanya menerima sesi panel dan menolak token CLI (erc_…).
const panelCLITokenRejected = "token CLI hanya berlaku"

func (a *App) failGitHub(what string, err error) int {
	fmt.Fprintf(a.Stderr, "easyrun: %s: %s\n", what, explainGitHub(err))
	return 1
}

// explainGitHub — kalimat untuk penolakan rute /github/* (`data.reason`);
// selain itu explain biasa.
func explainGitHub(err error) string {
	var ae *api.Error
	if !errors.As(err, &ae) {
		return explain(err)
	}
	if isUserBanned(ae) {
		return userBannedText
	}
	secs := int(ae.RetryAfter.Round(time.Second) / time.Second)
	wait := ""
	if secs > 0 {
		wait = fmt.Sprintf(" (tunggu %d detik)", secs)
	}
	withMsg := func(base string) string {
		if ae.Message != "" {
			return base + ": " + ae.Message
		}
		return base
	}
	switch ae.Reason {
	case api.ReasonGitHubDeployDisabled:
		return "deploy dari GitHub belum diaktifkan di platform ini — tidak ada yang rusak di sisimu; hubungi admin EasyRun atau coba lagi nanti"
	case api.ReasonGitHubBuildDisabled:
		return "build dari source belum diaktifkan di platform ini — tidak ada yang rusak di sisimu; hubungi admin EasyRun atau coba lagi nanti"
	case api.ReasonGitHubOwnerOnly:
		return "hanya owner tenant yang boleh memicu deploy — minta owner menjalankannya, atau push ke branch tautan (deploy otomatis)"
	case api.ReasonGitHubNotConnected:
		return withMsg("GitHub belum terhubung ke tenant ini") + " — hubungkan lewat panel EasyRun"
	case api.ReasonGitHubRepoUnreachable:
		return withMsg("repo tautan tidak terjangkau") + " — periksa akses GitHub App EasyRun ke repo itu, lalu tautkan ulang lewat panel"
	case api.ReasonGitHubDeployBusy:
		return "deploy lain sedang berjalan untuk aplikasi ini — tunggu selesai (lihat: easyrun builds list) atau batalkan lewat panel"
	case api.ReasonGitHubRateLimited, api.ReasonRateLimited:
		if ae.Message != "" {
			return ae.Message + wait
		}
		return "terlalu sering memicu deploy — coba lagi nanti" + wait
	case api.ReasonGitHubNotFound:
		return "tautan atau deploy tidak ditemukan di tenant token CLI ini (tenant yang aktif saat login disetujui) — periksa id-nya dengan: easyrun builds list"
	case api.ReasonGitHubNoBuild:
		return "deploy ini tidak (atau belum) memiliki build — build baru ada setelah deploy mulai dikerjakan; lihat: easyrun builds list"
	case api.ReasonGitHubInvalidInput:
		if ae.Message != "" {
			return ae.Message
		}
		return "permintaan tidak sah"
	}
	switch {
	case ae.Status == http.StatusUnauthorized && strings.HasPrefix(ae.Message, panelCLITokenRejected):
		return "panel ini belum menerima token CLI untuk deploy dan build (baru sesi panel di browser) — pakai panel EasyRun untuk sementara; `easyrun login` ulang tidak membantu"
	case ae.Status == http.StatusBadRequest && ae.Message != "":
		return ae.Message
	case ae.Status == http.StatusBadGateway:
		return withMsg("layanan build platform tidak menjawab") + " — coba lagi sebentar lagi"
	}
	return explain(err)
}

// deployErrorText — Deploy.error_code dalam bahasa awam.
func deployErrorText(code string) string {
	code = api.Clean(code)
	switch code {
	case "":
		return "deploy gagal tanpa keterangan dari panel"
	case "build_start_failed":
		return "build tidak bisa dimulai di platform — coba lagi; bila berulang, hubungi dukungan EasyRun"
	case "build_quota_exceeded":
		return "kuota menit build tenant untuk bulan ini sudah habis"
	case "build_lost":
		return "status build tidak lagi terbaca di platform — jalankan deploy lagi"
	case "build_build_failed":
		return "build gagal: ada langkah di Dockerfile yang gagal — periksa log build"
	case "build_fetch_failed":
		return "sumber tidak bisa diambil dari GitHub — pastikan commit sudah di-push dan GitHub App EasyRun masih punya akses ke repo"
	case "build_timeout":
		return "build melewati batas waktu — percepat build (cache, image dasar lebih kecil) atau coba lagi"
	case "build_out_of_memory":
		return "build kehabisan memori — kurangi pekerjaan paralel saat build atau perkecil langkah yang berat"
	case "build_evicted":
		return "build dihentikan platform karena server build kehabisan sumber daya — jalankan deploy lagi"
	case "build_job_lost":
		return "pekerjaan build hilang di platform — jalankan deploy lagi"
	case "build_image_missing":
		return "image hasil build tidak ditemukan di registry — jalankan deploy lagi"
	case "build_queue_timeout":
		return "build terlalu lama menunggu giliran — coba lagi nanti"
	case "build_source_token_missing":
		return "akses sumber untuk build sudah tidak tersedia di panel — jalankan deploy lagi"
	case "build_prepare_failed":
		return "persiapan build gagal di platform — jalankan deploy lagi; bila berulang, hubungi dukungan EasyRun"
	case "timeout":
		return "deploy melewati batas waktu"
	case "image_upgrade_failed":
		return "image berhasil dibangun, tetapi gagal dipasang ke aplikasi — periksa aplikasi di panel EasyRun"
	case "github_fetch_failed":
		return "gagal mengambil commit dari GitHub — pastikan commit/branch ada dan GitHub App EasyRun masih punya akses ke repo"
	}
	if strings.HasPrefix(code, "build_") {
		return "build gagal (kode " + code + ") — periksa log build"
	}
	return "deploy gagal (kode " + code + ")"
}

func deployStatusText(status string) string {
	switch status {
	case api.DeployQueued:
		return "antre"
	case api.DeployFetching:
		return "menyiapkan (mengambil commit)"
	case api.DeployBuilding:
		return "membangun image"
	case api.DeployUploading:
		return "mengunggah"
	case api.DeployDeploying:
		return "memasang ke aplikasi"
	case api.DeployReady:
		return "terpasang"
	case api.DeployFailed:
		return "gagal"
	case api.DeploySuperseded:
		return "digantikan deploy yang lebih baru"
	case api.DeployCancelled:
		return "dibatalkan"
	case api.DeployPendingReview:
		return "menunggu tinjauan"
	}
	return dash(status)
}

// ---------- log ----------

// cleanLogLine — baris log build untuk terminal: urutan escape ANSI (warna,
// kursor, judul jendela) dan karakter kendali lain dibuang, tab dipertahankan.
// Log berasal dari proses build (isi repo), jadi tidak dipercaya.
func cleanLogLine(s string) string {
	s = ansiRe.ReplaceAllString(s, "")
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return r
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == '\u2028' || r == '\u2029' ||
			(r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069') {
			return -1
		}
		return r
	}, s)
}

// streamLogs — alirkan log build deploy ke stdout.
func (a *App) streamLogs(ctx context.Context, c *api.Client, deployID string, follow bool) (ended bool, err error) {
	return c.BuildLogs(ctx, deployID, follow, func(line string) error {
		_, err := fmt.Fprintln(a.Stdout, cleanLogLine(line))
		return err
	})
}

// ---------- easyrun deploy ----------

func (a *App) cmdDeploy(ctx context.Context, args []string) int {
	fs := newFlagSet("deploy")
	var app, commit string
	var follow, latest bool
	fs.StringVar(&app, "app", "", "id aplikasi")
	fs.StringVar(&commit, "commit", "", "commit")
	fs.BoolVar(&latest, "latest", false, "commit terbaru branch tautan")
	fs.BoolVar(&follow, "follow", false, "ikuti")
	fs.BoolVar(&follow, "f", false, "ikuti")
	if code, ok := a.parseFlags("deploy", fs, args); !ok {
		return code
	}
	commit = strings.ToLower(strings.TrimSpace(commit))
	switch {
	case flagSet(fs, "commit") && latest:
		return a.usageError("deploy", "--commit dan --latest tidak bisa dipakai bersamaan")
	case flagSet(fs, "commit") && !commitSHARe.MatchString(commit):
		return a.usageError("deploy", fmt.Sprintf("--commit %q tidak sah (7–40 karakter hex)", api.Clean(commit)))
	}
	app, err := a.resolveApp(ctx, fs, app)
	if err != nil {
		return a.usageError("deploy", err.Error())
	}
	d, err := a.dir()
	if err != nil {
		return a.fail("", err)
	}
	c, err := a.session(d)
	if err != nil {
		return a.fail("", err)
	}
	st, err := c.GitHubLinkState(ctx, api.TargetAppSource, app)
	if err != nil {
		return a.failGitHub("membaca tautan GitHub aplikasi "+app, err)
	}
	link := st.Link
	if link == nil || link.ID == "" {
		fmt.Fprintf(a.Stderr, "easyrun: aplikasi %s belum ditautkan ke repo GitHub untuk build dari source (atau bukan milik tenant token CLI ini) — tautkan repo lewat halaman aplikasi di panel EasyRun\n", app)
		return 1
	}
	source := "commit terbaru branch " + dash(link.Branch)
	switch {
	case commit != "":
		source = "commit " + short(commit)
	case !latest:
		sha, err := a.localCommit(ctx, link)
		if err != nil {
			return a.fail("", err)
		}
		if sha != "" {
			commit, source = sha, "commit "+short(sha)+" (HEAD repo lokal)"
		}
	}
	dep, err := c.TriggerGitHubDeploy(ctx, link.ID, commit)
	if err != nil {
		return a.failGitHub("memicu deploy "+app, err)
	}
	id := dash(dep.ID)
	fmt.Fprintf(a.Stdout, "Deploy %s diantrekan: %s ← %s, %s.\n", id, app, dash(link.RepoFullName), source)
	if !follow {
		fmt.Fprintf(a.Stdout, "Ikuti log build: easyrun builds logs -f --deploy %s\nRiwayat:         easyrun builds list --app %s\n", id, app)
		return 0
	}
	return a.followDeploy(ctx, c, app, *dep)
}

// followDeploy — ikuti satu deploy sampai statusnya final: perubahan status
// ke stderr, log build (begitu build ada) ke stdout. 0 hanya bila terpasang
// atau menunggu tinjauan.
func (a *App) followDeploy(ctx context.Context, c *api.Client, app string, dep api.GitHubDeploy) int {
	id := dash(dep.ID)
	start := a.Now()
	last, logsDone, logTries, fails := "", false, 0, 0
	for {
		if dep.Status != last {
			last = dep.Status
			fmt.Fprintf(a.Stderr, "easyrun: deploy %s: %s\n", id, deployStatusText(dep.Status))
		}
		if api.DeployFinal(dep.Status) {
			return a.deployOutcome(ctx, c, dep)
		}
		if dep.BuildID != "" && !logsDone {
			logTries++
			ended, err := a.streamLogs(ctx, c, dep.ID, true)
			switch {
			case ended:
				logsDone = true
			case ctx.Err() != nil:
				return a.followStopped(id, ctx.Err())
			case err == nil:
				// Aliran habis tanpa penutup; menyambung ulang akan
				// mengulang log dari awal, jadi cukup status yang diikuti.
				logsDone = true
				fmt.Fprintf(a.Stderr, "easyrun: aliran log build terputus sebelum selesai; status tetap diikuti (log lengkap: easyrun builds logs --deploy %s)\n", id)
			case logTries >= deployLogAttempts || isReason(err, api.ReasonGitHubBuildDisabled):
				logsDone = true
				fmt.Fprintf(a.Stderr, "easyrun: log build tidak bisa diambil: %s; status tetap diikuti\n", explainGitHub(err))
			}
		}
		if a.Now().Sub(start) > deployFollowMax {
			fmt.Fprintf(a.Stderr, "easyrun: deploy %s belum selesai setelah %s (status: %s) — berhenti menunggu; periksa: easyrun builds list --app %s\n", id, deployFollowMax, deployStatusText(dep.Status), app)
			return 1
		}
		if err := a.Sleep(ctx, deployPollInterval); err != nil {
			return a.followStopped(id, err)
		}
		st, err := c.GitHubLinkState(ctx, api.TargetAppSource, app)
		if err != nil {
			if ctx.Err() != nil {
				return a.followStopped(id, ctx.Err())
			}
			if fails++; fails < deployPollFailMax && transient(err) {
				continue
			}
			return a.failGitHub("memeriksa status deploy "+id, err)
		}
		fails = 0
		found := false
		for _, x := range st.Deploys {
			if x.ID == dep.ID {
				dep, found = x, true
				break
			}
		}
		if !found {
			fmt.Fprintf(a.Stderr, "easyrun: deploy %s tidak lagi ada di riwayat aplikasi %s — periksa di panel EasyRun\n", id, app)
			return 1
		}
	}
}

func (a *App) followStopped(id string, err error) int {
	if errors.Is(err, context.Canceled) {
		fmt.Fprintf(a.Stderr, "easyrun: berhenti mengikuti; deploy %s tetap berjalan di platform (batalkan lewat panel EasyRun)\n", id)
		return 1
	}
	return a.fail("", err)
}

// transient — gangguan yang layak dicoba lagi saat memeriksa status.
func transient(err error) bool {
	var ne *api.NetError
	var ae *api.Error
	switch {
	case errors.As(err, &ne):
		return true
	case errors.As(err, &ae):
		return ae.Reason == "" && (ae.Status >= 500 || ae.Status == http.StatusTooManyRequests)
	}
	return false
}

func isReason(err error, reason string) bool {
	var ae *api.Error
	return errors.As(err, &ae) && ae.Reason == reason
}

// deployOutcome — kalimat penutup dan kode keluar untuk deploy berstatus final.
func (a *App) deployOutcome(ctx context.Context, c *api.Client, dep api.GitHubDeploy) int {
	id := dash(dep.ID)
	switch dep.Status {
	case api.DeployReady:
		fmt.Fprintf(a.Stdout, "Deploy %s selesai: versi baru terpasang%s.\n", id, imageNote(dep.Image))
		return 0
	case api.DeployPendingReview:
		fmt.Fprintf(a.Stdout, "Deploy %s: image selesai dibangun%s dan menunggu persetujuan tinjauan di panel EasyRun sebelum dipasang.\n", id, imageNote(dep.Image))
		return 0
	case api.DeployFailed:
		msg := deployErrorText(dep.ErrorCode)
		if dep.BuildID != "" {
			// Ringkasan galat dari orchestrator (mis. langkah yang gagal).
			if b, err := c.DeployBuild(ctx, dep.ID); err == nil && b.ErrorMessage != "" {
				msg += " — rincian: " + cleanLogLine(api.Clean(b.ErrorMessage))
			}
		}
		fmt.Fprintf(a.Stderr, "easyrun: deploy %s gagal: %s\n", id, msg)
		if dep.BuildID != "" {
			fmt.Fprintf(a.Stderr, "Log build: easyrun builds logs --deploy %s\n", id)
		}
		return 1
	case api.DeploySuperseded:
		fmt.Fprintf(a.Stderr, "easyrun: deploy %s digantikan deploy yang lebih baru (ada push atau deploy lain sesudahnya) — lihat: easyrun builds list\n", id)
		return 1
	case api.DeployCancelled:
		fmt.Fprintf(a.Stderr, "easyrun: deploy %s dibatalkan\n", id)
		return 1
	}
	fmt.Fprintf(a.Stderr, "easyrun: deploy %s berakhir dengan status %s\n", id, dash(dep.Status))
	return 1
}

func imageNote(image string) string {
	if image = api.Clean(image); image != "" {
		return " (" + image + ")"
	}
	return ""
}

// ---------- easyrun builds ----------

func (a *App) cmdBuilds(ctx context.Context, args []string) int {
	if len(args) > 0 {
		switch args[0] {
		case "logs":
			return a.buildsLogs(ctx, args[1:])
		case "list", "ls":
			return a.buildsList(ctx, args[1:])
		}
		if !strings.HasPrefix(args[0], "-") {
			return a.usageError("builds", fmt.Sprintf("sub-perintah %q tidak dikenal (list atau logs)", api.Clean(args[0])))
		}
	}
	return a.buildsList(ctx, args)
}

func (a *App) buildsList(ctx context.Context, args []string) int {
	fs := newFlagSet("builds")
	var app string
	fs.StringVar(&app, "app", "", "id aplikasi")
	if code, ok := a.parseFlags("builds", fs, args); !ok {
		return code
	}
	app, err := a.resolveApp(ctx, fs, app)
	if err != nil {
		return a.usageError("builds", err.Error())
	}
	d, err := a.dir()
	if err != nil {
		return a.fail("", err)
	}
	c, err := a.session(d)
	if err != nil {
		return a.fail("", err)
	}
	st, err := c.GitHubLinkState(ctx, api.TargetAppSource, app)
	if err != nil {
		return a.failGitHub("mengambil riwayat deploy "+app, err)
	}
	if len(st.Deploys) == 0 {
		if st.Link == nil {
			fmt.Fprintf(a.Stdout, "Aplikasi %s belum ditautkan ke repo GitHub untuk build dari source (atau bukan milik tenant token CLI ini).\n", app)
		} else {
			fmt.Fprintf(a.Stdout, "Belum ada deploy untuk %s. Mulai: easyrun deploy --app %s\n", app, app)
		}
		return 0
	}
	tw := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID DEPLOY\tSTATUS\tCOMMIT\tPEMICU\tDIBUAT\tKETERANGAN")
	for _, x := range st.Deploys {
		note := firstLine(x.CommitMessage)
		if x.Status == api.DeployFailed {
			note = dash(x.ErrorCode)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", dash(x.ID), deployStatusText(x.Status), dash(short(x.CommitSHA)), dash(x.Trigger), createdAt(x.CreatedAt), note)
	}
	return boolCode(tw.Flush() == nil)
}

// firstLine — baris pertama pesan commit, dipotong untuk tabel.
func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	s = api.Clean(s)
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60]) + "…"
	}
	return dash(s)
}

func (a *App) buildsLogs(ctx context.Context, args []string) int {
	fs := newFlagSet("builds")
	var app, deployID string
	var follow bool
	fs.StringVar(&app, "app", "", "id aplikasi")
	fs.StringVar(&deployID, "deploy", "", "id deploy")
	fs.BoolVar(&follow, "follow", false, "ikuti")
	fs.BoolVar(&follow, "f", false, "ikuti")
	if code, ok := a.parseFlags("builds", fs, args); !ok {
		return code
	}
	deployID = strings.TrimSpace(deployID)
	if flagSet(fs, "deploy") {
		if deployID == "" || strings.ContainsAny(deployID, "/?# \t") {
			return a.usageError("builds", fmt.Sprintf("--deploy %q tidak sah (id deploy dari `easyrun builds list`)", api.Clean(deployID)))
		}
	} else {
		var err error
		if app, err = a.resolveApp(ctx, fs, app); err != nil {
			return a.usageError("builds", err.Error()+"; atau sebut deploy-nya dengan --deploy <id>")
		}
	}
	d, err := a.dir()
	if err != nil {
		return a.fail("", err)
	}
	c, err := a.session(d)
	if err != nil {
		return a.fail("", err)
	}
	if deployID == "" {
		st, err := c.GitHubLinkState(ctx, api.TargetAppSource, app)
		if err != nil {
			return a.failGitHub("mencari deploy terbaru "+app, err)
		}
		for _, x := range st.Deploys {
			if x.BuildID != "" {
				deployID = x.ID
				break
			}
		}
		if deployID == "" {
			fmt.Fprintf(a.Stderr, "easyrun: belum ada deploy dengan build untuk %s — build muncul setelah deploy mulai dikerjakan (lihat: easyrun builds list --app %s)\n", app, app)
			return 1
		}
		fmt.Fprintf(a.Stderr, "easyrun: log build deploy %s\n", dash(deployID))
	}
	id := dash(deployID)
	ended, err := a.streamLogs(ctx, c, deployID, follow)
	if err != nil {
		return a.failGitHub("mengambil log build deploy "+id, err)
	}
	if !follow {
		if !ended {
			fmt.Fprintf(a.Stderr, "easyrun: aliran log build deploy %s terputus sebelum selesai — ulangi perintahnya\n", id)
			return 1
		}
		return 0
	}
	// -f: kode keluar mengikuti hasil build.
	b, err := c.DeployBuild(ctx, deployID)
	if err != nil {
		return a.failGitHub("memeriksa hasil build deploy "+id, err)
	}
	switch {
	case b.Status == api.BuildSucceeded:
		fmt.Fprintf(a.Stderr, "easyrun: build deploy %s berhasil%s\n", id, buildStats(b))
		return 0
	case api.BuildFinal(b.Status):
		msg := deployErrorText("build_" + b.ErrorCode)
		switch {
		case b.Status == api.BuildCancelled:
			msg = "build dibatalkan atau digantikan build yang lebih baru"
		case b.ErrorCode == "" && b.Status == api.BuildTimedOut:
			msg = deployErrorText("build_timeout")
		case b.ErrorCode == "":
			msg = "build gagal — periksa log di atas"
		}
		if b.ErrorMessage != "" {
			msg += " — rincian: " + cleanLogLine(api.Clean(b.ErrorMessage))
		}
		fmt.Fprintf(a.Stderr, "easyrun: build deploy %s gagal: %s\n", id, msg)
		return 1
	}
	fmt.Fprintf(a.Stderr, "easyrun: aliran log terputus sementara build deploy %s masih berjalan — ulangi: easyrun builds logs -f --deploy %s\n", id, id)
	return 1
}

// buildStats — " (durasi 2m5s, image 123.4 MB)" bila panel mengirimnya.
func buildStats(b *api.Build) string {
	var parts []string
	if b.WallSeconds > 0 {
		parts = append(parts, "durasi "+(time.Duration(b.WallSeconds)*time.Second).String())
	}
	if b.ImageSizeBytes > 0 {
		parts = append(parts, fmt.Sprintf("image %.1f MB", float64(b.ImageSizeBytes)/1e6))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}
