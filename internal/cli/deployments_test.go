package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/EasyRunTech/easyrun-cli/internal/api"
)

const (
	verOld   = "0c9be812-0000-4000-8000-000000000001" // pernah berjalan
	verNow   = "51d0e7b4-0000-4000-8000-000000000002" // berjalan
	recNew   = "9f31c2aa-0000-4000-8000-000000000003" // catatan rollback
	recNext  = "aa31c2aa-0000-4000-8000-000000000004" // calon susunan ulang
	verOther = "bb31c2aa-0000-4000-8000-000000000005"
)

// fakeDeployments — rute riwayat versi dan rollback panel palsu.
type fakeDeployments struct {
	enabled    bool
	items      []map[string]any // terbaru dulu
	nextBefore string

	limits []string
	ids    []string // id instance tiap permintaan
	bodies []map[string]any

	// onHistory — sebelum menjawab GET ke-n (1-based), di bawah p.mu; true =
	// sudah dijawab.
	onHistory func(w http.ResponseWriter, n int) bool
	// rollback — jawaban POST; nil = tercatat building (recNew).
	rollback func(w http.ResponseWriter)
}

func (p *fakePanel) deploymentRoutes(mux *http.ServeMux) {
	g := &fakeDeployments{enabled: true, items: baseHistory()}
	p.dep = g
	mux.HandleFunc("GET /api/v1/instances/{id}/deployments", p.auth(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		g.ids = append(g.ids, r.PathValue("id"))
		g.limits = append(g.limits, r.URL.RawQuery)
		if g.onHistory != nil && g.onHistory(w, len(g.limits)) {
			return
		}
		out := map[string]any{"enabled": g.enabled, "items": g.items}
		if g.items == nil {
			out["items"] = []any{}
		}
		if g.nextBefore != "" {
			out["next_before"] = g.nextBefore
		}
		ok(w, out)
	}))
	mux.HandleFunc("POST /api/v1/instances/{id}/rollback", p.auth(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.ids = append(g.ids, r.PathValue("id"))
		g.bodies = append(g.bodies, body)
		if g.rollback != nil {
			g.rollback(w)
			return
		}
		g.record("building")
		rollbackOK(w, "building")
	}))
}

func baseHistory() []map[string]any {
	return []map[string]any{
		ver(verNow, "ready", "current", true, "commit_sha", "77aa01f0123456789"),
		ver(verOld, "ready", "can_rollback", true, "source", "manual", "commit_sha", "5e5e5e5aaaaaaaaaa"),
	}
}

// ver — satu item riwayat; kv = pasangan field tambahan.
func ver(id, state string, kv ...any) map[string]any {
	m := map[string]any{"id": id, "state": state, "source": "push", "revision": 1, "created_at": "2026-12-20T07:40:00.123456Z", "current": false, "can_rollback": false}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

// record — catat rollback ke verOld (recNew) di puncak riwayat.
func (g *fakeDeployments) record(state string, kv ...any) {
	g.items = append([]map[string]any{ver(recNew, state, append([]any{"source", "rollback", "rollback_of", verOld}, kv...)...)}, g.items...)
}

// activate — recNew aktif, yang lain tidak.
func (g *fakeDeployments) activate() {
	for _, x := range g.items {
		x["current"] = x["id"] == recNew
		if x["id"] == recNew {
			x["state"] = "ready"
		}
	}
}

// rollbackOK — jawaban 200; state "" = panel yang belum mengirimnya.
func rollbackOK(w http.ResponseWriter, state string) {
	d := map[string]any{"id": boxID, "name": "uji-box", "status": "ready", "record_id": recNew, "rollback_of": verOld, "revision": 1}
	if state != "" {
		d["state"] = state
	}
	ok(w, d)
}

func failCode(w http.ResponseWriter, status int, msg, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "message": msg, "data": map[string]string{"code": code}, "request_id": "rq-uji"})
}

// hangUp — putuskan sambungan tanpa jawaban.
func hangUp(http.ResponseWriter) { panic(http.ErrAbortHandler) }

func depHarness(t *testing.T) (*harness, *fakeDeployments) {
	t.Helper()
	h := newHarness(t)
	h.loggedIn(t)
	return h, h.p.dep
}

// expect — kode keluar, potongan stdout, dan potongan stderr ("" = kosong).
func (h *harness) expect(t *testing.T, code, want int, stdout, stderr string) {
	t.Helper()
	if code != want {
		t.Errorf("kode %d, mau %d", code, want)
	}
	for _, x := range []struct{ name, got, want string }{{"stdout", h.stdout.String(), stdout}, {"stderr", h.stderr.String(), stderr}} {
		if (x.want == "" && x.got != "") || !strings.Contains(x.got, x.want) {
			t.Errorf("%s: %q, mau memuat %q", x.name, x.got, x.want)
		}
	}
}

func (h *harness) posts(t *testing.T, want int) {
	t.Helper()
	if n := h.p.n("POST /instances/rollback"); n != want {
		t.Errorf("POST rollback %d kali, mau %d", n, want)
	}
}

// ---------- deployments ----------

func TestDeploymentsTabel(t *testing.T) {
	h, g := depHarness(t)
	g.items = []map[string]any{
		ver("00000001-a", "building", "state_reason", "menunggu giliran", "image", "r.io:5000/x/y:1.2@sha256:0123456789abcdef"),
		ver("00000002-a", "failed", "state_reason", "digantikan deployment yang lebih baru", "superseded", true, "image", "r.io:5000/x/y@sha256:0123456789abcdef"),
		ver("00000003-a", "failed", "state_reason", "pod \x1b[31mmati\u202e", "image", "r.io:5000/x/y", "chart_version", "0.3.0"),
		ver("00000004-a", "ready", "current", true, "commit_sha", "77aa01f0123", "source", "config"),
		ver("00000005-a", "ready", "revoked_secrets", []string{"DB_PASS", "KUNCI\x07"}),
		ver("00000006-a", "ready", "can_rollback", true, "source", "manual"),
		ver("00000007-a", "failed"),
	}
	h.expect(t, h.run("deployments", "uji-box"), 0, "ID", "")
	at := createdAt("2026-12-20T07:40:00.123456Z")
	want := [][]string{
		{"ID", "STATUS", "VERSI", "ASAL", "DIBUAT", "KETERANGAN"},
		{"00000001", "sedang disiapkan", "1.2", "push", at, "-"},
		{"00000002", "digantikan", "sha256:0123456789ab", "push", at, "-"},
		{"00000003", "gagal", "0.3.0", "push", at, "pod [31mmati"},
		{"00000004", "berjalan", "77aa01f", "config", at, "-"},
		{"00000005", "pernah berjalan", "-", "push", at, "secret dicabut: DB_PASS, KUNCI"},
		{"00000006", "pernah berjalan", "-", "manual", at, "bisa dikembalikan"},
		{"00000007", "gagal", "-", "push", at, "-"},
	}
	var got [][]string
	for _, ln := range strings.Split(strings.TrimSpace(h.stdout.String()), "\n") {
		var row []string
		for _, f := range strings.Split(ln, "  ") {
			if f = strings.TrimSpace(f); f != "" {
				row = append(row, f)
			}
		}
		got = append(got, row)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tabel:\n%q\nmau:\n%q", got, want)
	}
	if g.limits[0] != "limit=20" || g.ids[0] != boxID {
		t.Errorf("permintaan: %v %v", g.limits, g.ids)
	}
}

// Kolom ALAMAT hanya ada bila panel mengirim alamat; tanpa itu tabelnya tetap
// (TestDeploymentsTabel).
func TestDeploymentsAlamat(t *testing.T) {
	h, g := depHarness(t)
	const until = "2026-12-20T08:10:00.5Z"
	g.items = []map[string]any{
		ver("00000001-a", "building"),
		ver("00000002-a", "ready", "current", true, "url", "https://dua.uji.test", "url_state", "running"),
		ver("00000003-a", "ready", "can_rollback", true, "url", "https://tiga.uji.test", "url_state", "running", "url_until", until),
		ver("00000004-a", "ready", "url", "https://empat.uji.test\x1b\t", "url_state", "stopped"),
		ver("00000005-a", "ready", "url", "https://lima.uji.test", "url_state", "keadaan-baru"),
	}
	h.expect(t, h.run("deployments", "uji-box"), 0, "ID", "")
	lines := strings.Split(strings.TrimSuffix(h.stdout.String(), "\n"), "\n")
	want := []string{
		"KETERANGAN ALAMAT",
		"- -",
		"- https://dua.uji.test",
		"bisa dikembalikan https://tiga.uji.test (paling lama sampai " + createdAt(until) + ")",
		"- https://empat.uji.test (tidak berjalan)",
		"- https://lima.uji.test",
	}
	if len(lines) != len(want) {
		t.Fatalf("%d baris, mau %d:\n%s", len(lines), len(want), h.stdout)
	}
	for i := range want {
		// Lebar kolom bukan yang diuji di sini.
		if got := strings.Join(strings.Fields(lines[i]), " "); !strings.HasSuffix(got, " "+want[i]) {
			t.Errorf("baris %d: %q, mau berakhir %q", i, got, want[i])
		}
	}
}

func TestDeploymentsIDBertabrakan(t *testing.T) {
	h, g := depHarness(t)
	g.items = []map[string]any{ver("0c9be812-1", "ready", "current", true), ver("0c9be812-2", "ready"), ver("51d0e7b4-3", "ready")}
	h.expect(t, h.run("deployments", "uji-box"), 0, "51d0e7b4-3", "")
	for _, id := range []string{"0c9be812-1", "0c9be812-2"} {
		if !strings.Contains(h.stdout.String(), id) {
			t.Errorf("tanpa id penuh %s:\n%s", id, h.stdout)
		}
	}
}

func TestDeploymentsKosongDanNonaktif(t *testing.T) {
	h, g := depHarness(t)
	g.items = nil
	h.expect(t, h.run("deployments", "uji-box"), 0, "Belum ada versi yang tercatat.\n", "")
	g.enabled = false
	h.expect(t, h.run("deployments", "uji-box"), 0, "Riwayat versi belum aktif di server ini.\n", "")
}

func TestDeploymentsOpsi(t *testing.T) {
	h, g := depHarness(t)
	g.nextBefore = "2026-12-20T07:40:00Z"
	h.expect(t, h.run("deployments", "--limit", "5", "uji-box"), 0, "0c9be812", "pakai --limit sampai 100")
	h.expect(t, h.run("deployments", "uji-box", "--limit=100"), 0, "0c9be812", "lihat di panel EasyRun")
	if !reflect.DeepEqual(g.limits, []string{"limit=5", "limit=100"}) {
		t.Errorf("limit: %v", g.limits)
	}
	before := h.p.total()
	for _, args := range [][]string{
		{"deployments"}, {"deployments", "a", "b"}, {"deployments", "uji-box", "--limit", "0"}, {"deployments", "uji-box", "--limit", "101"},
		{"deployments", "uji-box", "--limit", "x"}, {"deployments", "uji-box", "--ngawur"},
	} {
		if code := h.run(args...); code != 2 || !strings.Contains(h.stderr.String(), "Pemakaian: easyrun deployments") {
			t.Errorf("%v: kode %d, mau 2\n%s", args, code, h.stderr)
		}
	}
	if h.p.total() != before {
		t.Error("salah pemakaian tidak boleh menghubungi panel")
	}
	h.expect(t, h.run("deployments", "uji-box", "--help"), 0, "--limit N", "")
}

// UUID dipakai langsung tanpa /cli/boxes; nama butuh /cli/boxes, yang mati
// bersama saklar SSH.
func TestDeploymentsBoxSaatSSHDimatikan(t *testing.T) {
	h, g := depHarness(t)
	h.p.authFail = func(w http.ResponseWriter) bool { fail(w, 503, "SSH belum tersedia"); return true }
	h.expect(t, h.run("deployments", "uji-box"), 1, "", "pakai id website (UUID, lihat panel EasyRun) sebagai <box>")
	h.expect(t, h.run("deployments", boxID), 1, "", "perintah easyrun sedang dimatikan di platform")
	h.p.authFail = nil
	boxes := h.p.n("GET /api/v1/cli/boxes")
	h.expect(t, h.run("deployments", strings.ToUpper(boxID)), 0, "0c9be812", "")
	if h.p.n("GET /api/v1/cli/boxes") != boxes || g.ids[len(g.ids)-1] != boxID {
		t.Errorf("UUID harus dipakai langsung: %v", g.ids)
	}
}

func TestDeploymentsDanRollbackDitolak(t *testing.T) {
	cases := []struct {
		name, want string
		fail       func(http.ResponseWriter)
	}{
		{"panel lama", "panel ini belum menerima token CLI untuk riwayat versi dan rollback; pakai panel EasyRun. `easyrun login` ulang tidak membantu", func(w http.ResponseWriter) { fail(w, 401, cliToken) }},
		{"token dicabut", "jalankan: easyrun login", func(w http.ResponseWriter) { fail(w, 401, "token CLI sudah dicabut") }},
		{"bekas anggota", "ditolak: akses akun ini sudah berubah", func(w http.ResponseWriter) { failReason(w, 403, "akses akun ini sudah berubah", "membership_lost") }},
		{"bukan tenant", "tidak ditemukan, atau kamu bukan anggota tenant", func(w http.ResponseWriter) { fail(w, 404, "instance tidak ditemukan") }},
		{"nonaktif", "riwayat deployment belum aktif di server ini", func(w http.ResponseWriter) {
			failCode(w, 409, "riwayat deployment belum aktif di server ini", "deployment_history_disabled")
		}},
		{"502", "server EasyRun sedang bermasalah (HTTP 502)", func(w http.ResponseWriter) { fail(w, 502, "x") }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h, g := depHarness(t)
			g.onHistory = func(w http.ResponseWriter, _ int) bool { c.fail(w); return true }
			for _, args := range [][]string{{"deployments", "uji-box"}, {"rollback", "uji-box", verOld}} {
				h.expect(t, h.run(args...), 1, "", c.want)
			}
			h.posts(t, 0)
		})
	}
	h := newHarness(t)
	h.expect(t, h.run("rollback", "uji-box", verOld), 1, "", "belum masuk — jalankan: easyrun login")
}

// ---------- rollback ----------

func TestRollbackID(t *testing.T) {
	h, g := depHarness(t)
	g.rollback = func(w http.ResponseWriter) { rollbackOK(w, "ready") }
	lama := "dddddddd-0000-4000-8000-000000000009" // di luar 100 versi terbaru
	for i, id := range []string{"0c9be812", "0C9BE812-0000", verOld, lama} {
		if code := h.run("rollback", "uji-box", id); code != 0 {
			t.Fatalf("%s: kode %d\n%s", id, code, h.stderr)
		}
		want := verOld
		if id == lama {
			want = lama
		}
		if len(g.bodies) != i+1 || !reflect.DeepEqual(g.bodies[i], map[string]any{"deployment_id": want}) {
			t.Fatalf("%s: badan %v", id, g.bodies)
		}
	}
	if g.limits[0] != "limit=100" {
		t.Errorf("limit: %v", g.limits)
	}
	h.expect(t, h.run("rollback", "uji-box", "12345678"), 1, "", "tidak ditemukan di 100 versi terbaru — lihat: easyrun deployments uji-box")
	g.items = append(g.items, ver("0c9be812-9", "ready"))
	h.expect(t, h.run("rollback", "uji-box", "0c9be812"), 1, "", "cocok dengan lebih dari satu versi")
	h.posts(t, 4)
	g.enabled = false
	h.expect(t, h.run("rollback", "uji-box", verOld), 1, "", "riwayat versi belum aktif")
	h.posts(t, 4)

	before := h.p.total()
	for _, args := range [][]string{
		{"rollback"}, {"rollback", "uji-box"}, {"rollback", "uji-box", verOld, "lebih"}, {"rollback", "uji-box", "0c9be81"},
		{"rollback", "uji-box", "bukan-id"}, {"rollback", "uji-box", verOld + "0"}, {"rollback", "uji-box", verOld, "--ngawur"},
	} {
		if code := h.run(args...); code != 2 || !strings.Contains(h.stderr.String(), "Pemakaian: easyrun rollback") {
			t.Errorf("%v: kode %d, mau 2\n%s", args, code, h.stderr)
		}
	}
	if h.p.total() != before {
		t.Error("salah pemakaian tidak boleh menghubungi panel")
	}
	h.expect(t, h.run("rollback", "uji-box", "-h"), 0, "--wait", "")
}

func TestRollbackJawaban(t *testing.T) {
	for _, state := range []string{"ready", ""} {
		for _, args := range [][]string{{"rollback", "uji-box", "0c9be812"}, {"rollback", "--wait", "uji-box", "0c9be812"}} {
			h, g := depHarness(t)
			g.rollback = func(w http.ResponseWriter) { rollbackOK(w, state) }
			h.expect(t, h.run(args...), 0, "uji-box kembali ke versi 0c9be812.\n", "")
			if len(h.clock.sleeps) != 0 {
				t.Errorf("state %q: tidak perlu menunggu", state)
			}
		}
	}
	h, _ := depHarness(t)
	h.expect(t, h.run("rollback", "uji-box", "0c9be812"), 0, "Versi 0c9be812 sedang disiapkan (deployment 9f31c2aa); versi sekarang tetap berjalan.", "")
	h.expect(t, 0, 0, "easyrun deployments uji-box", "")
	if strings.Contains(h.stdout.String(), "kembali ke versi") {
		t.Errorf("building tidak boleh disebut kembali:\n%s", h.stdout)
	}
	h.posts(t, 1)
}

func TestRollback409(t *testing.T) {
	h, g := depHarness(t)
	g.rollback = func(w http.ResponseWriter) { failCode(w, 409, "sudah terpasang", "already_current") }
	h.expect(t, h.run("rollback", "uji-box", "0c9be812", "--wait"), 0, "Versi itu sudah berjalan.\n", "")
	for _, code := range []string{"secret_revoked", "rollback_unavailable", "deployment_history_disabled", "release_run_active", ""} {
		h, g := depHarness(t)
		g.rollback = func(w http.ResponseWriter) { failCode(w, 409, "alasan panel: ["+code+"]", code) }
		h.expect(t, h.run("rollback", "uji-box", "0c9be812"), 1, "", "easyrun: rollback uji-box: alasan panel: ["+code+"]\n")
		h.posts(t, 1)
		if n := h.p.n("GET /instances/deployments"); n != 1 {
			t.Errorf("%q: penolakan pasti tidak perlu memeriksa riwayat (%d GET)", code, n)
		}
	}
}

func TestRollbackWait(t *testing.T) {
	run := func(t *testing.T, script func(g *fakeDeployments, w http.ResponseWriter, n int) bool) *harness {
		h, g := depHarness(t)
		// GET ke-1 = sebelum POST; ke-2 dst. = pemeriksaan --wait.
		g.onHistory = func(w http.ResponseWriter, n int) bool { return n > 1 && script(g, w, n) }
		return h
	}
	args := []string{"rollback", "uji-box", "0c9be812", "--wait"}
	// tergeser — recNew digantikan catatan tepat di atasnya.
	tergeser := func(g *fakeDeployments, id string, kv ...any) {
		g.items[0]["state"], g.items[0]["state_reason"], g.items[0]["superseded"] = "failed", "digantikan deployment yang lebih baru", true
		g.items = append([]map[string]any{ver(id, "building", kv...)}, g.items...)
	}

	t.Run("berhasil", func(t *testing.T) {
		h := run(t, func(g *fakeDeployments, _ http.ResponseWriter, n int) bool {
			if n == 4 {
				g.activate()
			}
			return false
		})
		h.expect(t, h.run(args...), 0, "uji-box kembali ke versi 0c9be812.\n", "deployment 9f31c2aa: sedang disiapkan\neasyrun: deployment 9f31c2aa: berjalan\n")
		if !reflect.DeepEqual(h.clock.sleeps, []time.Duration{deployPollInterval, deployPollInterval, deployPollInterval}) {
			t.Errorf("jeda: %v", h.clock.sleeps)
		}
		h.posts(t, 1)
	})
	t.Run("aktif lalu diganti versi lain", func(t *testing.T) {
		h := run(t, func(g *fakeDeployments, _ http.ResponseWriter, n int) bool {
			g.items[0]["state"] = "ready"
			return false
		})
		h.expect(t, h.run(args...), 0, "sempat kembali ke versi 0c9be812, lalu diganti", "pernah berjalan")
	})
	t.Run("gagal", func(t *testing.T) {
		h := run(t, func(g *fakeDeployments, _ http.ResponseWriter, n int) bool {
			g.items[0]["state"], g.items[0]["state_reason"] = "failed", "pod tidak\x1b siap"
			return false
		})
		h.expect(t, h.run(args...), 1, "", "versi 0c9be812 gagal disiapkan: pod tidak siap; versi sebelumnya tetap berjalan")
	})
	t.Run("tergeser, rollback sama", func(t *testing.T) {
		h := run(t, func(g *fakeDeployments, _ http.ResponseWriter, n int) bool {
			switch n {
			case 2:
				tergeser(g, recNext, "source", "rollback", "rollback_of", verOld)
			case 3:
				g.items[0]["state"], g.items[0]["current"] = "ready", true
			}
			return false
		})
		h.expect(t, h.run(args...), 0, "uji-box kembali ke versi 0c9be812.\n", "deployment aa31c2aa: sedang disiapkan")
		h.posts(t, 1)
	})
	for name, kv := range map[string][]any{
		"rollback lain":  {"source", "rollback", "rollback_of", verNow},
		"deploy lain":    {"source", "push"},
		"bukan tetangga": nil,
	} {
		t.Run("tergeser, "+name, func(t *testing.T) {
			h := run(t, func(g *fakeDeployments, _ http.ResponseWriter, n int) bool {
				if n == 2 {
					tergeser(g, verOther, kv...)
					if kv == nil {
						// Rollback yang sama lagi, tetapi bukan tepat di atasnya.
						g.items = append([]map[string]any{ver(recNext, "ready", "current", true, "rollback_of", verOld)}, g.items...)
					}
				}
				return false
			})
			h.expect(t, h.run(args...), 1, "", "digantikan perubahan yang lebih baru")
		})
	}
	t.Run("tenggat", func(t *testing.T) {
		h := run(t, func(*fakeDeployments, http.ResponseWriter, int) bool { return false })
		h.expect(t, h.run(args...), 1, "", "belum siap setelah 45 menit — berhenti menunggu; periksa: easyrun deployments uji-box")
		if n := time.Duration(len(h.clock.sleeps)) * deployPollInterval; n < rollbackWaitMax || n > rollbackWaitMax+time.Minute {
			t.Errorf("menunggu %s", n)
		}
	})
	t.Run("Ctrl-C", func(t *testing.T) {
		h := run(t, func(*fakeDeployments, http.ResponseWriter, int) bool { return false })
		h.clock.cancelAt = 2
		h.expect(t, h.run(args...), 1, "", "berhenti menunggu; rollback tetap berjalan di platform")
	})
	t.Run("gangguan sementara", func(t *testing.T) {
		h := run(t, func(g *fakeDeployments, w http.ResponseWriter, n int) bool {
			if n%5 != 1 { // empat gangguan beruntun, lalu satu jawaban
				fail(w, 502, "sibuk")
				return true
			}
			if n > 10 {
				g.activate()
			}
			return false
		})
		h.expect(t, h.run(args...), 0, "kembali ke versi 0c9be812", "berjalan")
	})
	t.Run("gangguan terus", func(t *testing.T) {
		h := run(t, func(_ *fakeDeployments, w http.ResponseWriter, _ int) bool { fail(w, 502, "sibuk"); return true })
		h.expect(t, h.run(args...), 1, "", "memeriksa hasil rollback uji-box: server EasyRun sedang bermasalah (HTTP 502)")
		if len(h.clock.sleeps) != deployPollFailMax {
			t.Errorf("percobaan: %d", len(h.clock.sleeps))
		}
	})
	t.Run("token dicabut di tengah", func(t *testing.T) {
		h := run(t, func(_ *fakeDeployments, w http.ResponseWriter, _ int) bool { fail(w, 401, "dicabut"); return true })
		h.expect(t, h.run(args...), 1, "", "jalankan: easyrun login")
		if len(h.clock.sleeps) != 1 {
			t.Errorf("401 tidak boleh dicoba ulang: %v", h.clock.sleeps)
		}
	})
	t.Run("hilang dari riwayat", func(t *testing.T) {
		h := run(t, func(g *fakeDeployments, _ http.ResponseWriter, _ int) bool { g.items = baseHistory(); return false })
		h.expect(t, h.run(args...), 1, "", "deployment 9f31c2aa tidak lagi ada di riwayat")
	})
}

func TestRollbackHasilTakPasti(t *testing.T) {
	jawaban := map[string]func(http.ResponseWriter){
		"putus":         hangUp,
		"502":           func(w http.ResponseWriter) { fail(w, 502, "orchestrator tidak menjawab") },
		"tidak lengkap": func(w http.ResponseWriter) { ok(w, map[string]any{"state": "ready"}) },
		"status asing":  func(w http.ResponseWriter) { rollbackOK(w, "aneh") },
	}
	for name, reply := range jawaban {
		t.Run(name+", ditemukan", func(t *testing.T) {
			h, g := depHarness(t)
			g.rollback = func(w http.ResponseWriter) {
				g.record("building")
				reply(w)
			}
			h.expect(t, h.run("rollback", "uji-box", "0c9be812"), 0, "Versi 0c9be812 sedang disiapkan (deployment 9f31c2aa)", "jawaban rollback tidak diterima")
			h.posts(t, 1)
		})
		t.Run(name+", tidak ditemukan", func(t *testing.T) {
			h, g := depHarness(t)
			// Rollback lama ke versi yang sama bukan hasil permintaan ini.
			g.record("ready", "id", verOther)
			g.rollback = reply
			h.expect(t, h.run("rollback", "uji-box", "0c9be812", "--wait"), 1, "", "hasil rollback tidak diketahui; periksa: easyrun deployments uji-box")
			h.posts(t, 1)
			if n := h.p.n("GET /instances/deployments"); n != 1+rollbackCheckAttempts || len(h.clock.sleeps) != rollbackCheckAttempts-1 {
				t.Errorf("%d GET, jeda %v", n, h.clock.sleeps)
			}
		})
	}
	t.Run("muncul belakangan lalu --wait", func(t *testing.T) {
		h, g := depHarness(t)
		g.rollback = hangUp
		g.onHistory = func(w http.ResponseWriter, n int) bool {
			switch n {
			case 2:
				fail(w, 502, "sibuk")
				return true
			case 4:
				g.record("building")
			case 6:
				g.activate()
			}
			return false
		}
		h.expect(t, h.run("rollback", "uji-box", "0c9be812", "--wait"), 0, "uji-box kembali ke versi 0c9be812.\n", "deployment 9f31c2aa: berjalan")
		h.posts(t, 1)
	})
	t.Run("ditemukan sudah gagal", func(t *testing.T) {
		h, g := depHarness(t)
		g.rollback = func(w http.ResponseWriter) { g.record("failed", "state_reason", "pemasangan gagal"); hangUp(w) }
		h.expect(t, h.run("rollback", "uji-box", "0c9be812"), 1, "", "gagal disiapkan: pemasangan gagal; versi sebelumnya tetap berjalan")
	})
	t.Run("ditemukan sudah aktif", func(t *testing.T) {
		h, g := depHarness(t)
		g.rollback = func(w http.ResponseWriter) { g.record("building"); g.activate(); hangUp(w) }
		h.expect(t, h.run("rollback", "uji-box", "0c9be812"), 0, "uji-box kembali ke versi 0c9be812.\n", "jawaban rollback tidak diterima")
	})
	// Permintaan identik dengan calon mengembalikan calon yang sama, dan calon
	// itu bisa menjadi aktif sebelum riwayat sempat dibaca lagi.
	t.Run("calon lama yang sama", func(t *testing.T) {
		h, g := depHarness(t)
		g.record("building")
		g.rollback = func(w http.ResponseWriter) { g.activate(); hangUp(w) }
		h.expect(t, h.run("rollback", "uji-box", "0c9be812"), 0, "uji-box kembali ke versi 0c9be812.\n", "jawaban rollback tidak diterima")
	})
	t.Run("Ctrl-C saat permintaan dikirim", func(t *testing.T) {
		h, g := depHarness(t)
		ctx, cancel := context.WithCancel(context.Background())
		g.rollback = func(w http.ResponseWriter) { cancel(); hangUp(w) }
		h.a.Sleep = sleepCtx
		h.stdout.Reset()
		h.stderr.Reset()
		h.expect(t, h.a.Run(ctx, []string{"rollback", "uji-box", "0c9be812"}), 1, "", "hasil rollback tidak diketahui")
		h.posts(t, 1)
	})
}

// Teks server tidak pernah mencapai terminal tanpa dibersihkan.
func TestRollbackPesanBersih(t *testing.T) {
	h, g := depHarness(t)
	g.rollback = func(w http.ResponseWriter) { failCode(w, 409, "secret \x1b]0;x\x07dicabut", "secret_revoked") }
	h.expect(t, h.run("rollback", "uji-box", "0c9be812"), 1, "", "dicabut")
	if strings.ContainsAny(h.stderr.String(), "\x1b\x07") {
		t.Errorf("karakter kendali lolos: %q", h.stderr)
	}
	if api.RollbackUncertain(nil) || api.RollbackUncertain(fmt.Errorf("x: %w", &api.RedirectError{Status: 302})) {
		t.Error("tanpa galat dan pengalihan yang tidak diikuti = hasil pasti")
	}
}
