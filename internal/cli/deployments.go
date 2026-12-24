package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/EasyRunTech/easyrun-cli/internal/api"
	"github.com/EasyRunTech/easyrun-cli/internal/sshconf"
)

// `easyrun deployments` dan `easyrun rollback` — riwayat versi satu website/box
// dan kembali ke versi yang pernah berjalan. Versi pengganti bisa disiapkan di
// samping versi yang berjalan, jadi "diterima" belum berarti "berjalan": hanya
// versi `current` atau jawaban `ready` yang boleh disebut berjalan.

const (
	deploymentsDefaultLimit = 20
	deploymentsMaxLimit     = 100
	// shortIDLen — panjang id versi di tabel, sekaligus awalan terpendek yang
	// diterima `rollback`.
	shortIDLen = 8
	// rollbackCheckAttempts — pembacaan riwayat untuk mencari hasil rollback
	// yang jawabannya tidak sampai.
	rollbackCheckAttempts = 5
	// rollbackWaitMax — batas --wait. Platform menutup calon paling lama 30
	// menit, tetapi jamnya mulai lagi bila platform dimulai ulang.
	rollbackWaitMax = 45 * time.Minute
)

const deploymentsMore = `  --limit N   jumlah versi terbaru yang ditampilkan (1–100, bawaan 20)
  <box> boleh nama, hostname, atau id website (UUID). Kolom ID dipakai untuk
  ` + "`easyrun rollback <box> <id versi>`" + `; hanya versi berketerangan "bisa
  dikembalikan" yang bisa dituju. Kolom ALAMAT hanya muncul bila ada versi yang
  punya alamat sendiri.
`

const rollbackMore = `  <id versi>  dari ` + "`easyrun deployments <box>`" + `: awalan minimal 8 karakter atau UUID penuh
  --wait      tunggu sampai versi itu aktif: perubahan status ke stderr, hasil akhir
              ke stdout; kode keluar 1 bila gagal, digantikan perubahan lain, atau
              belum selesai setelah 45 menit
  Yang kembali: aplikasi, variabel lingkungan, dan perintah start versi itu. Paket,
  isi database, dan berkas tidak ikut kembali. Tanpa --wait, kode 0 berarti
  permintaan diterima; versi sekarang tetap berjalan sampai versi itu siap.
`

// deploymentIDRe — awalan (minimal shortIDLen) atau UUID penuh.
var deploymentIDRe = regexp.MustCompile(`^[0-9a-f]{8}[0-9a-f-]{0,28}$`)

// parseMixed — opsi boleh sebelum, di antara, atau sesudah argumen posisi.
func (a *App) parseMixed(cmd string, fs *flag.FlagSet, args []string) (pos []string, code int, ok bool) {
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, a.commandHelpFor(cmd), false
			}
			return nil, a.usageError(cmd, api.Clean(err.Error())), false
		}
		if fs.NArg() == 0 {
			return pos, 0, true
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// ---------- galat ----------

func (a *App) failDeployments(what string, err error) int {
	fmt.Fprintf(a.Stderr, "easyrun: %s: %s\n", what, explainDeployments(err))
	return 1
}

// explainDeployments — penolakan rute riwayat dan rollback. Penolakan 409
// ber-`data.code` sudah membawa kalimat panel, yang diteruskan explain.
func explainDeployments(err error) string {
	var ae *api.Error
	if errors.As(err, &ae) {
		switch {
		case ae.Status == http.StatusUnauthorized && strings.HasPrefix(ae.Message, panelCLITokenRejected):
			return "panel ini belum menerima token CLI untuk riwayat versi dan rollback; pakai panel EasyRun. `easyrun login` ulang tidak membantu"
		case ae.Status == http.StatusServiceUnavailable && isSSHDisabled(ae):
			// Rute ini tidak butuh SSH: 503 ini berarti semua perintah
			// ber-token CLI dimatikan.
			return "perintah easyrun sedang dimatikan di platform; pakai panel EasyRun"
		}
	}
	return explain(err)
}

// instanceClient — sesi + id instance dari <box>. ok=false → keluar dengan code.
func (a *App) instanceClient(ctx context.Context, box string) (c *api.Client, id string, code int, ok bool) {
	d, err := a.dir()
	if err != nil {
		return nil, "", a.fail("", err), false
	}
	if c, err = a.session(d); err != nil {
		return nil, "", a.fail("", err), false
	}
	id, err = a.boxID(ctx, func() (*api.Client, error) { return c, nil }, box)
	if err != nil {
		var ae *api.Error
		if errors.As(err, &ae) && ae.Status == http.StatusServiceUnavailable && isSSHDisabled(ae) {
			fmt.Fprintln(a.Stderr, "easyrun: daftar box tidak tersedia karena SSH sedang dimatikan di platform — pakai id website (UUID, lihat panel EasyRun) sebagai <box>")
			return nil, "", 1, false
		}
		return nil, "", a.fail("", err), false
	}
	return c, id, 0, true
}

// ---------- easyrun deployments ----------

func (a *App) cmdDeployments(ctx context.Context, args []string) int {
	fs := newFlagSet("deployments")
	limit := fs.Int("limit", deploymentsDefaultLimit, "jumlah versi")
	pos, code, ok := a.parseMixed("deployments", fs, args)
	switch {
	case !ok:
		return code
	case len(pos) != 1:
		return a.usageError("deployments", "butuh tepat satu <box>")
	case *limit < 1 || *limit > deploymentsMaxLimit:
		return a.usageError("deployments", fmt.Sprintf("--limit %d tidak sah (1–%d)", *limit, deploymentsMaxLimit))
	}
	c, id, code, ok := a.instanceClient(ctx, pos[0])
	if !ok {
		return code
	}
	hist, err := c.Deployments(ctx, id, *limit)
	if err != nil {
		return a.failDeployments("mengambil riwayat versi "+pos[0], err)
	}
	switch {
	case !hist.Enabled:
		fmt.Fprintln(a.Stdout, "Riwayat versi belum aktif di server ini.")
		return 0
	case len(hist.Items) == 0:
		fmt.Fprintln(a.Stdout, "Belum ada versi yang tercatat.")
		return 0
	}
	idText := shortID
	seen := map[string]bool{}
	withURL := false
	for _, x := range hist.Items {
		withURL = withURL || x.URL != ""
		if s := shortID(x.ID); seen[s] {
			idText = dash
		} else {
			seen[s] = true
		}
	}
	tw := tabwriter.NewWriter(a.Stdout, 0, 4, 2, ' ', 0)
	header := "ID\tSTATUS\tVERSI\tASAL\tDIBUAT\tKETERANGAN"
	if withURL {
		header += "\tALAMAT"
	}
	fmt.Fprintln(tw, header)
	for _, x := range hist.Items {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s", idText(x.ID), deploymentStatusText(x), versionText(x), dash(x.Source), createdAt(x.CreatedAt), deploymentNote(x))
		if withURL {
			fmt.Fprintf(tw, "\t%s", deploymentURLText(x))
		}
		fmt.Fprintln(tw)
	}
	if tw.Flush() != nil {
		return 1
	}
	if hist.NextBefore != "" {
		if *limit < deploymentsMaxLimit {
			fmt.Fprintf(a.Stderr, "easyrun: masih ada versi yang lebih lama; pakai --limit sampai %d\n", deploymentsMaxLimit)
		} else {
			fmt.Fprintln(a.Stderr, "easyrun: masih ada versi yang lebih lama; lihat di panel EasyRun")
		}
	}
	return 0
}

func shortID(id string) string {
	id = dash(id)
	if len(id) > shortIDLen {
		return id[:shortIDLen]
	}
	return id
}

// deploymentStatusText — diperiksa berurutan: current bisa berada di bawah
// versi yang sedang disiapkan atau gagal.
func deploymentStatusText(d api.Deployment) string {
	switch {
	case d.Current:
		return "berjalan"
	case d.State == api.DeploymentBuilding:
		return "sedang disiapkan"
	case d.Superseded:
		return "digantikan"
	case d.State == api.DeploymentFailed:
		return "gagal"
	case d.State == api.DeploymentReady:
		return "pernah berjalan"
	}
	return dash(d.State)
}

// versionText — commit, lalu tag atau digest pendek image, lalu versi chart.
func versionText(d api.Deployment) string {
	if sha := short(d.CommitSHA); sha != "" {
		return sha
	}
	ref, digest, _ := strings.Cut(api.Clean(d.Image), "@")
	if _, tag, ok := strings.Cut(ref[strings.LastIndex(ref, "/")+1:], ":"); ok && tag != "" {
		return tag
	}
	if algo, hex, ok := strings.Cut(digest, ":"); ok && hex != "" {
		return algo + ":" + hex[:min(len(hex), 12)]
	}
	return dash(d.ChartVersion)
}

// deploymentNote — state_reason versi yang masih disiapkan hanya alasan
// menunggu, bukan kegagalan, jadi tidak ditampilkan.
func deploymentNote(d api.Deployment) string {
	switch {
	case d.Current || d.Superseded:
	case d.State == api.DeploymentFailed:
		return dash(d.StateReason)
	case d.State == api.DeploymentReady && len(d.RevokedSecrets) > 0:
		return "secret dicabut: " + dash(strings.Join(d.RevokedSecrets, ", "))
	case d.CanRollback:
		return "bisa dikembalikan"
	}
	return "-"
}

// deploymentURLText — alamat versi, beserta kapan alamat itu berhenti atau
// bahwa versinya sudah tidak berjalan.
func deploymentURLText(d api.Deployment) string {
	u := dash(d.URL)
	switch {
	case d.URL == "":
	case d.URLState == api.DeploymentURLStopped:
		return u + " (tidak berjalan)"
	case d.URLState == api.DeploymentURLRunning && d.URLUntil != "":
		return u + " (paling lama sampai " + createdAt(d.URLUntil) + ")"
	}
	return u
}

// ---------- easyrun rollback ----------

// rollbackRun — satu rollback: box = yang diketik pengguna, target = id versi
// tujuan.
type rollbackRun struct {
	a      *App
	c      *api.Client
	box    string
	id     string
	target string
}

func (a *App) cmdRollback(ctx context.Context, args []string) int {
	fs := newFlagSet("rollback")
	wait := fs.Bool("wait", false, "tunggu sampai aktif")
	pos, code, ok := a.parseMixed("rollback", fs, args)
	switch {
	case !ok:
		return code
	case len(pos) != 2:
		return a.usageError("rollback", "butuh <box> dan <id versi> (lihat: easyrun deployments <box>)")
	}
	want := strings.ToLower(pos[1])
	if !deploymentIDRe.MatchString(want) {
		return a.usageError("rollback", fmt.Sprintf("id versi %q tidak sah — pakai minimal %d karakter pertama id dari `easyrun deployments`", api.Clean(pos[1]), shortIDLen))
	}
	c, id, code, ok := a.instanceClient(ctx, pos[0])
	if !ok {
		return code
	}
	r := &rollbackRun{a: a, c: c, box: pos[0], id: id}
	hist, err := c.Deployments(ctx, id, deploymentsMaxLimit)
	if err != nil {
		return a.failDeployments("mengambil riwayat versi "+r.box, err)
	}
	if !hist.Enabled {
		fmt.Fprintln(a.Stderr, "easyrun: riwayat versi belum aktif di server ini, jadi rollback belum bisa dipakai")
		return 1
	}
	if r.target, err = matchDeployment(hist.Items, want); err != nil {
		fmt.Fprintf(a.Stderr, "easyrun: %v — lihat: easyrun deployments %s\n", err, r.box)
		return 1
	}
	// Hasil sebuah permintaan tidak mungkin versi yang sudah final sebelumnya.
	settled := map[string]bool{}
	for _, x := range hist.Items {
		if x.State != api.DeploymentBuilding {
			settled[x.ID] = true
		}
	}

	res, err := c.RollbackDeployment(ctx, id, r.target)
	var rec api.Deployment
	var ae *api.Error
	switch {
	case err == nil:
		rec = api.Deployment{ID: res.RecordID, State: res.State, Current: res.State == api.DeploymentReady}
	case errors.As(err, &ae) && ae.Status == http.StatusConflict && ae.Code == api.CodeAlreadyCurrent:
		fmt.Fprintln(a.Stdout, "Versi itu sudah berjalan.")
		return 0
	case !api.RollbackUncertain(err):
		return a.failDeployments("rollback "+r.box, err)
	default:
		// Permintaan TIDAK dikirim ulang: riwayat yang tahu hasilnya.
		if ctx.Err() == nil {
			fmt.Fprintf(a.Stderr, "easyrun: jawaban rollback tidak diterima (%s); memeriksa riwayat versi…\n", explainDeployments(err))
		}
		if rec, ok = r.find(ctx, settled); !ok {
			fmt.Fprintf(a.Stderr, "easyrun: hasil rollback tidak diketahui; periksa: easyrun deployments %s\n", r.box)
			return 1
		}
	}
	if *wait && rec.State == api.DeploymentBuilding {
		return r.wait(ctx, rec)
	}
	return r.outcome(rec)
}

// matchDeployment — id penuh versi tujuan. UUID penuh dipakai apa adanya:
// versinya bisa lebih lama dari halaman riwayat yang dibaca.
func matchDeployment(items []api.Deployment, want string) (string, error) {
	if sshconf.IsUUID(want) {
		return want, nil
	}
	found := ""
	for _, x := range items {
		if !strings.HasPrefix(strings.ToLower(x.ID), want) {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("id versi %q cocok dengan lebih dari satu versi; tulis id lebih panjang", want)
		}
		found = x.ID
	}
	if found == "" {
		return "", fmt.Errorf("id versi %q tidak ditemukan di %d versi terbaru", want, deploymentsMaxLimit)
	}
	return found, nil
}

// find — catatan rollback yang jawabannya hilang: yang terbaru dengan tujuan
// ini dan belum final sebelum permintaan dikirim.
func (r *rollbackRun) find(ctx context.Context, settled map[string]bool) (api.Deployment, bool) {
	for n := 0; n < rollbackCheckAttempts; n++ {
		if n > 0 && r.a.Sleep(ctx, deployPollInterval) != nil {
			break
		}
		hist, err := r.c.Deployments(ctx, r.id, deploymentsMaxLimit)
		if err != nil {
			continue
		}
		for _, x := range hist.Items {
			if strings.EqualFold(x.RollbackOf, r.target) && !settled[x.ID] {
				return x, true
			}
		}
	}
	return api.Deployment{}, false
}

// wait — ikuti rec di riwayat sampai final.
func (r *rollbackRun) wait(ctx context.Context, rec api.Deployment) int {
	a := r.a
	start, fails, last := a.Now(), 0, ""
	for {
		if s := deploymentStatusText(rec); s != last {
			last = s
			fmt.Fprintf(a.Stderr, "easyrun: deployment %s: %s\n", shortID(rec.ID), s)
		}
		if rec.State != api.DeploymentBuilding {
			return r.outcome(rec)
		}
		if a.Now().Sub(start) > rollbackWaitMax {
			fmt.Fprintf(a.Stderr, "easyrun: versi %s belum siap setelah %d menit — berhenti menunggu; periksa: easyrun deployments %s\n", shortID(r.target), int(rollbackWaitMax/time.Minute), r.box)
			return 1
		}
		if err := a.Sleep(ctx, deployPollInterval); err != nil {
			return r.stopped(err)
		}
		hist, err := r.c.Deployments(ctx, r.id, deploymentsMaxLimit)
		if err != nil {
			if ctx.Err() != nil {
				return r.stopped(ctx.Err())
			}
			if fails++; fails < deployPollFailMax && transient(err) {
				continue
			}
			return a.failDeployments("memeriksa hasil rollback "+r.box, err)
		}
		fails = 0
		next, ok := r.follow(hist.Items, rec.ID)
		if !ok {
			fmt.Fprintf(a.Stderr, "easyrun: deployment %s tidak lagi ada di riwayat; periksa: easyrun deployments %s\n", shortID(rec.ID), r.box)
			return 1
		}
		if next.ID != rec.ID {
			last = "" // status versi pengganti dicetak walau katanya sama
		}
		rec = next
	}
}

// follow — keadaan versi id. Bila tergeser oleh catatan tepat di atasnya untuk
// rollback yang SAMA (platform menyusun ulang calonnya), catatan itu yang
// diikuti; tergeser oleh perubahan lain = hasil akhir.
func (r *rollbackRun) follow(items []api.Deployment, id string) (api.Deployment, bool) {
	for i, x := range items {
		if x.ID != id {
			continue
		}
		for x.Superseded && i > 0 && strings.EqualFold(items[i-1].RollbackOf, r.target) {
			i--
			x = items[i]
		}
		return x, true
	}
	return api.Deployment{}, false
}

func (r *rollbackRun) stopped(err error) int {
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(r.a.Stderr, "easyrun: berhenti menunggu; rollback tetap berjalan di platform")
		return 1
	}
	return r.a.fail("", err)
}

// outcome — kalimat penutup dan kode keluar untuk keadaan rec.
func (r *rollbackRun) outcome(rec api.Deployment) int {
	a, target := r.a, shortID(r.target)
	switch {
	case rec.Current:
		fmt.Fprintf(a.Stdout, "%s kembali ke versi %s.\n", r.box, target)
		return 0
	case rec.State == api.DeploymentReady:
		fmt.Fprintf(a.Stdout, "%s sempat kembali ke versi %s, lalu diganti perubahan yang lebih baru.\n", r.box, target)
		return 0
	case rec.State == api.DeploymentBuilding:
		fmt.Fprintf(a.Stdout, "Versi %s sedang disiapkan (deployment %s); versi sekarang tetap berjalan.\nPeriksa hasilnya: easyrun deployments %s\n", target, shortID(rec.ID), r.box)
		return 0
	case rec.Superseded:
		fmt.Fprintf(a.Stderr, "easyrun: rollback ke versi %s digantikan perubahan yang lebih baru; periksa: easyrun deployments %s\n", target, r.box)
		return 1
	}
	reason := ""
	if s := api.Clean(rec.StateReason); s != "" {
		reason = ": " + s
	}
	fmt.Fprintf(a.Stderr, "easyrun: versi %s gagal disiapkan%s; versi sebelumnya tetap berjalan\n", target, reason)
	return 1
}
