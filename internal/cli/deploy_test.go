package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/EasyRunTech/easyrun-cli/internal/api"
)

const (
	appID    = "pv-toko"
	linkID   = "aaaaaaaa-0000-4000-8000-000000000001"
	buildID  = "bbbbbbbb-0000-4000-8000-000000000001"
	headSHA  = "0123456789abcdef0123456789abcdef01234567"
	cliToken = "token CLI hanya berlaku untuk perintah easyrun (SSH box), bukan untuk API panel ini"
)

// fakeGitHub — rute /github/* panel palsu, bentuk JSON persis kontrak G4/B3
// (LinkView, DeployView, BuildView; field kosong = null).
type fakeGitHub struct {
	link    map[string]any   // nil = belum ditautkan
	deploys []map[string]any // terbaru dulu
	seq     int

	linkQueries  []string
	deployBodies []map[string]any
	deployLinks  []string
	logCalls     []string // "<deploy_id>?<query>"
	buildCalls   int

	// onLinks — sebelum menjawab GET /github/links ke-n (1-based), di bawah
	// p.mu: skrip perubahan status. linksFail: true = sudah dijawab.
	onLinks    func(n int)
	linksFail  func(w http.ResponseWriter, n int) bool
	deployFail func(http.ResponseWriter) bool
	// logs — nil = dua baris lalu "end". n = urutan panggilan (1-based).
	logs      func(w http.ResponseWriter, r *http.Request, n int)
	build     map[string]any
	buildFail func(http.ResponseWriter) bool
}

func (p *fakePanel) githubRoutes(mux *http.ServeMux) {
	p.gh = &fakeGitHub{
		link: map[string]any{
			"id": linkID, "target_kind": "app_source", "target_id": appID,
			"repo_full_name": "Contoh/Toko", "branch": "main", "root_dir": "/",
			"auto_deploy": true, "build_mode": "dockerfile", "dockerfile_path": "Dockerfile",
			"disabled_reason": nil,
		},
		build: map[string]any{"id": buildID, "status": "succeeded", "wall_seconds": 125, "image_size_bytes": 123400000},
	}
	g := p.gh
	mux.HandleFunc("GET /api/v1/github/links", p.auth(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		g.linkQueries = append(g.linkQueries, r.URL.RawQuery)
		n := len(g.linkQueries)
		if g.linksFail != nil && g.linksFail(w, n) {
			return
		}
		if g.onLinks != nil {
			g.onLinks(n)
		}
		deploys := g.deploys
		if deploys == nil {
			deploys = []map[string]any{}
		}
		ok(w, map[string]any{"link": g.link, "can_manage": true, "deploys": deploys})
	}))
	mux.HandleFunc("POST /api/v1/github/links/{id}/deploy", p.auth(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		g.deployBodies = append(g.deployBodies, body)
		g.deployLinks = append(g.deployLinks, r.PathValue("id"))
		if g.deployFail != nil && g.deployFail(w) {
			return
		}
		g.seq++
		d := deployJSON(fmt.Sprintf("dddddddd-0000-4000-8000-%012d", g.seq), "queued")
		d["commit_sha"] = body["commit_sha"]
		g.deploys = append([]map[string]any{d}, g.deploys...)
		ok(w, map[string]any{"deploy": d})
	}))
	mux.HandleFunc("GET /api/v1/github/deploys/{id}/build", p.auth(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		g.buildCalls++
		if g.buildFail != nil && g.buildFail(w) {
			return
		}
		ok(w, map[string]any{"build": g.build})
	}))
	mux.HandleFunc("GET /api/v1/github/deploys/{id}/build/logs", p.auth(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		g.logCalls = append(g.logCalls, r.PathValue("id")+"?"+r.URL.RawQuery)
		n, logs := len(g.logCalls), g.logs
		p.mu.Unlock()
		if logs != nil {
			logs(w, r, n)
			return
		}
		sse(w, "log:#1 [internal] load build definition from Dockerfile", "log:#2 DONE 0.4s", "end:{}")
	}))
}

// deployJSON — DeployView kontrak dengan semua field opsional null.
func deployJSON(id, status string) map[string]any {
	return map[string]any{
		"id": id, "link_id": linkID, "target_kind": "app_source", "target_id": appID,
		"trigger": "manual", "commit_sha": nil, "commit_message": nil, "image": nil,
		"status": status, "error_code": nil, "release": nil, "build_id": nil,
		"started_at": nil, "finished_at": nil, "created_at": "2026-11-11T10:00:00Z",
	}
}

// sse — tulis event persis seperti controller panel ("event: %s\ndata: %s\n\n").
// Tiap isian "nama:data".
func sse(w http.ResponseWriter, events ...string) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	for _, e := range events {
		name, data, _ := strings.Cut(e, ":")
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
}

// script — status deploy terbaru per GET /github/links ke-n (n ≥ 2; ke-1
// dipakai `deploy` membaca tautan sebelum memicu).
func (g *fakeGitHub) script(steps map[int]map[string]any) {
	g.onLinks = func(n int) {
		if len(g.deploys) == 0 {
			return
		}
		for k, v := range steps[n] {
			g.deploys[0][k] = v
		}
	}
}

func (h *harness) ghState() (bodies []map[string]any, logCalls []string, queries []string) {
	h.p.mu.Lock()
	defer h.p.mu.Unlock()
	return append([]map[string]any(nil), h.p.gh.deployBodies...), append([]string(nil), h.p.gh.logCalls...), append([]string(nil), h.p.gh.linkQueries...)
}

// fakeGit — jawaban git palsu per argumen (digabung spasi); selain itu gagal.
func fakeGit(answers map[string]string) func(context.Context, string, ...string) (string, error) {
	return func(_ context.Context, _ string, args ...string) (string, error) {
		if out, ok := answers[strings.Join(args, " ")]; ok {
			return out + "\n", nil
		}
		return "", errors.New("exit status 1")
	}
}

const (
	gitRemotes  = `config --get-regexp ^remote\..*\.url$`
	gitHead     = "rev-parse HEAD"
	gitContains = "branch -r --contains " + headSHA
	gitOnBranch = gitContains + " --list origin/main"
	gitApp      = "config --get easyrun.app"
)

func TestDeployTanpaFollow(t *testing.T) {
	h := newHarness(t)
	h.loggedIn(t)
	if code := h.run("deploy", "--app", appID); code != 0 {
		t.Fatalf("kode %d\n%s", code, h.stderr)
	}
	out := h.stdout.String()
	for _, want := range []string{"Deploy dddddddd-0000-4000-8000-000000000001 diantrekan", "pv-toko ← Contoh/Toko", "commit terbaru branch main", "easyrun builds logs -f --deploy dddddddd-0000-4000-8000-000000000001"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout tanpa %q:\n%s", want, out)
		}
	}
	bodies, logCalls, queries := h.ghState()
	if len(bodies) != 1 || len(bodies[0]) != 0 {
		t.Fatalf("badan POST deploy harus {} tanpa commit_sha: %v", bodies)
	}
	if h.p.gh.deployLinks[0] != linkID {
		t.Fatalf("link_id: %v", h.p.gh.deployLinks)
	}
	if len(queries) != 1 || queries[0] != "target_id=pv-toko&target_kind=app_source" {
		t.Fatalf("kueri tautan: %v", queries)
	}
	if len(logCalls) != 0 || len(h.clock.sleeps) != 0 {
		t.Fatalf("tanpa --follow tidak boleh mengikuti: %v %v", logCalls, h.clock.sleeps)
	}
}

func TestDeployCommitDanArgumen(t *testing.T) {
	h := newHarness(t)
	h.loggedIn(t)
	if code := h.run("deploy", "--app", appID, "--commit", "ABCDEF1"); code != 0 {
		t.Fatalf("kode %d\n%s", code, h.stderr)
	}
	if bodies, _, _ := h.ghState(); len(bodies) != 1 || bodies[0]["commit_sha"] != "abcdef1" {
		t.Fatalf("commit_sha: %v", bodies)
	}
	if !strings.Contains(h.stdout.String(), "commit abcdef1.") {
		t.Fatalf("stdout:\n%s", h.stdout)
	}
	for _, args := range [][]string{
		{"deploy", "--app", appID, "--commit", "bukan-hex"},
		{"deploy", "--app", appID, "--commit", "abc"},
		{"deploy", "--app", appID, "--commit", ""},
		{"deploy", "--app", appID, "--commit", "abcdef1", "--latest"},
		{"deploy", "--app", appID, "lebih"},
		{"deploy", "--app", ""},
		{"deploy", "--app", "toko"},
		{"deploy", "--tidak-ada"},
		{"deploy"},
	} {
		if code := h.run(args...); code != 2 || !strings.Contains(h.stderr.String(), "Pemakaian: easyrun deploy") {
			t.Errorf("%v: kode %d, mau 2\n%s", args, code, h.stderr)
		}
	}
	if bodies, _, _ := h.ghState(); len(bodies) != 1 {
		t.Fatalf("argumen salah tidak boleh memicu deploy: %d POST", len(bodies))
	}
	if code := h.run("deploy", "--help"); code != 0 || !strings.Contains(h.stdout.String(), "--follow") {
		t.Fatalf("bantuan: %d\n%s", code, h.stdout)
	}
	if code := h.run("deploy", "--app", appID, "-h"); code != 0 || !strings.Contains(h.stdout.String(), "--latest") {
		t.Fatalf("-h di tengah: %d\n%s", code, h.stdout)
	}
}

func TestDeployAppBawaan(t *testing.T) {
	h := newHarness(t)
	h.loggedIn(t)
	h.env[EnvApp] = appID
	if code := h.run("deploy"); code != 0 {
		t.Fatalf("env: kode %d\n%s", code, h.stderr)
	}
	delete(h.env, EnvApp)
	h.a.Git = fakeGit(map[string]string{gitApp: "pv-dari-git"})
	if code := h.run("deploy"); code != 0 {
		t.Fatalf("git config: kode %d\n%s", code, h.stderr)
	}
	_, _, queries := h.ghState()
	if len(queries) != 2 || !strings.Contains(queries[0], "target_id=pv-toko") || !strings.Contains(queries[1], "target_id=pv-dari-git") {
		t.Fatalf("kueri: %v", queries)
	}
	// --app menang atas env dan git config.
	h.env[EnvApp] = "pv-env"
	if code := h.run("deploy", "--app", appID); code != 0 {
		t.Fatalf("kode %d\n%s", code, h.stderr)
	}
	if _, _, q := h.ghState(); !strings.Contains(q[2], "target_id=pv-toko") {
		t.Fatalf("kueri: %v", q)
	}
	h.env[EnvApp] = "bukan id"
	if code := h.run("deploy"); code != 2 || !strings.Contains(h.stderr.String(), "dari env EASYRUN_APP") {
		t.Fatalf("env tidak sah: %d\n%s", code, h.stderr)
	}
}

func TestDeployBelumDitautkan(t *testing.T) {
	h := newHarness(t)
	h.loggedIn(t)
	h.p.gh.link = nil
	if code := h.run("deploy", "--app", appID); code != 1 || !strings.Contains(h.stderr.String(), "belum ditautkan ke repo GitHub") {
		t.Fatalf("kode %d\n%s", code, h.stderr)
	}
	if bodies, _, _ := h.ghState(); len(bodies) != 0 {
		t.Fatal("tidak boleh memicu deploy tanpa tautan")
	}
	h2 := newHarness(t)
	if code := h2.run("deploy", "--app", appID); code != 1 || !strings.Contains(h2.stderr.String(), "belum masuk — jalankan: easyrun login") {
		t.Fatalf("belum login: %d\n%s", code, h2.stderr)
	}
}

func TestDeployCommitLokal(t *testing.T) {
	cocok := map[string]string{
		gitRemotes:  "remote.upstream.url https://example.com/lain/repo.git\nremote.origin.url git@github.com:contoh/toko.git",
		gitHead:     headSHA,
		gitContains: "  origin/main",
		gitOnBranch: "  origin/main",
	}
	t.Run("remote cocok dan sudah di-push", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.a.Git = fakeGit(cocok)
		if code := h.run("deploy", "--app", appID); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if bodies, _, _ := h.ghState(); bodies[0]["commit_sha"] != headSHA {
			t.Fatalf("commit_sha: %v", bodies)
		}
		if !strings.Contains(h.stdout.String(), "commit 0123456 (HEAD repo lokal)") {
			t.Fatalf("stdout:\n%s", h.stdout)
		}
	})
	t.Run("--latest mengabaikan repo lokal", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.a.Git = fakeGit(cocok)
		if code := h.run("deploy", "--app", appID, "--latest"); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if bodies, _, _ := h.ghState(); len(bodies[0]) != 0 {
			t.Fatalf("badan: %v", bodies)
		}
	})
	t.Run("repo lain", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.a.Git = fakeGit(map[string]string{gitRemotes: "remote.origin.url https://github.com/contoh/lain.git", gitHead: headSHA, gitContains: "origin/main"})
		if code := h.run("deploy", "--app", appID); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if bodies, _, _ := h.ghState(); len(bodies[0]) != 0 {
			t.Fatalf("repo lain tidak boleh mengirim commit lokal: %v", bodies)
		}
	})
	t.Run("belum di-push", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.a.Git = fakeGit(map[string]string{gitRemotes: cocok[gitRemotes], gitHead: headSHA, gitContains: ""})
		if code := h.run("deploy", "--app", appID); code != 1 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		for _, want := range []string{"commit HEAD lokal 0123456 belum di-push ke Contoh/Toko", "git push", "--latest"} {
			if !strings.Contains(h.stderr.String(), want) {
				t.Errorf("stderr tanpa %q:\n%s", want, h.stderr)
			}
		}
		if bodies, _, _ := h.ghState(); len(bodies) != 0 {
			t.Fatal("commit belum di-push tidak boleh memicu deploy")
		}
		// --commit tetap bisa memaksa.
		if code := h.run("deploy", "--app", appID, "--commit", headSHA); code != 0 {
			t.Fatalf("--commit: kode %d\n%s", code, h.stderr)
		}
	})
	t.Run("sudah di-push tetapi di luar branch tautan", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		// HEAD ada di origin/fitur-x (dan di remote lain), bukan di origin/main.
		h.a.Git = fakeGit(map[string]string{gitRemotes: cocok[gitRemotes], gitHead: headSHA, gitContains: "  origin/fitur-x\n  upstream/main", gitOnBranch: ""})
		if code := h.run("deploy", "--app", appID); code != 1 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		for _, want := range []string{"commit HEAD lokal 0123456 tidak termuat di branch tautan main (Contoh/Toko)", "--latest", "--commit 0123456"} {
			if !strings.Contains(h.stderr.String(), want) {
				t.Errorf("stderr tanpa %q:\n%s", want, h.stderr)
			}
		}
		if bodies, _, _ := h.ghState(); len(bodies) != 0 {
			t.Fatal("commit di luar branch tautan tidak boleh memicu deploy tanpa flag")
		}
		// --latest dan --commit tetap jalan.
		if code := h.run("deploy", "--app", appID, "--latest"); code != 0 {
			t.Fatalf("--latest: kode %d\n%s", code, h.stderr)
		}
		if code := h.run("deploy", "--app", appID, "--commit", headSHA); code != 0 {
			t.Fatalf("--commit: kode %d\n%s", code, h.stderr)
		}
	})
	t.Run("pemeriksaan push gagal tidak menghalangi", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.a.Git = fakeGit(map[string]string{gitRemotes: cocok[gitRemotes], gitHead: headSHA})
		if code := h.run("deploy", "--app", appID); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if bodies, _, _ := h.ghState(); bodies[0]["commit_sha"] != headSHA {
			t.Fatalf("commit_sha: %v", bodies)
		}
	})
}

// TestDeployCommitLokalGitSungguhan — localCommit terhadap git asli.
func TestDeployCommitLokalGitSungguhan(t *testing.T) {
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git tidak ada")
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(bin, append([]string{"-c", "user.name=uji", "-c", "user.email=uji@contoh.test", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	h := newHarness(t)
	h.a.Getwd = func() (string, error) { return dir, nil }
	h.a.LookPath = exec.LookPath
	h.a.Environ = func() []string {
		return append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	}
	link := &api.GitHubLink{RepoFullName: "Contoh/Toko", Branch: "main"}
	ctx := context.Background()
	if sha, err := h.a.localCommit(ctx, link); sha != "" || err != nil {
		t.Fatalf("bukan repo git: %q %v", sha, err)
	}
	git("init", "-q")
	git("remote", "add", "origin", "https://github.com/contoh/toko.git")
	if sha, err := h.a.localCommit(ctx, link); sha != "" || err != nil {
		t.Fatalf("repo tanpa commit: %q %v", sha, err)
	}
	git("commit", "-q", "--allow-empty", "-m", "awal")
	head := git("rev-parse", "HEAD")
	var ue *unpushedError
	if _, err := h.a.localCommit(ctx, link); !errors.As(err, &ue) || ue.sha != head {
		t.Fatalf("belum di-push: %v", err)
	}
	git("update-ref", "refs/remotes/origin/main", head)
	if sha, err := h.a.localCommit(ctx, link); sha != head || err != nil {
		t.Fatalf("sudah di-push: %q %v (mau %s)", sha, err, head)
	}
	// Commit baru yang hanya ada di origin/fitur-x: sudah di-push, tetapi di
	// luar branch tautan (main).
	git("commit", "-q", "--allow-empty", "-m", "fitur")
	fitur := git("rev-parse", "HEAD")
	git("update-ref", "refs/remotes/origin/fitur-x", fitur)
	var oe *offBranchError
	if _, err := h.a.localCommit(ctx, link); !errors.As(err, &oe) || oe.sha != fitur || oe.branch != "main" {
		t.Fatalf("di luar branch tautan: %v", err)
	}
	if sha, err := h.a.localCommit(ctx, &api.GitHubLink{RepoFullName: "Contoh/Toko", Branch: "fitur-x"}); sha != fitur || err != nil {
		t.Fatalf("tautan ke fitur-x: %q %v", sha, err)
	}
	// Branch tautan yang sama di remote LAIN (fork) tidak dihitung.
	git("remote", "add", "fork", "https://github.com/orang/toko.git")
	git("update-ref", "refs/remotes/fork/main", fitur)
	if _, err := h.a.localCommit(ctx, link); !errors.As(err, &oe) {
		t.Fatalf("main di remote lain tidak boleh meloloskan: %v", err)
	}
	git("update-ref", "refs/remotes/origin/main", fitur)
	if sha, err := h.a.localCommit(ctx, link); sha != fitur || err != nil {
		t.Fatalf("setelah masuk main: %q %v", sha, err)
	}
	if sha, err := h.a.localCommit(ctx, &api.GitHubLink{RepoFullName: "contoh/lain"}); sha != "" || err != nil {
		t.Fatalf("repo lain: %q %v", sha, err)
	}
	git("config", "easyrun.app", "pv-dari-git")
	if out, err := h.a.git(ctx, "config", "--get", gitConfigApp); out != "pv-dari-git" || err != nil {
		t.Fatalf("easyrun.app: %q %v", out, err)
	}
}

func TestGitHubRepoOf(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/Contoh/Toko.git":            "contoh/toko",
		"https://github.com/contoh/toko":                "contoh/toko",
		"https://github.com/contoh/toko/":               "contoh/toko",
		"https://token@github.com/contoh/toko.git":      "contoh/toko",
		"git@github.com:contoh/toko.git":                "contoh/toko",
		"ssh://git@github.com/contoh/toko.git":          "contoh/toko",
		"ssh://git@ssh.github.com:443/contoh/toko.git":  "contoh/toko",
		"git://github.com/contoh/toko.git":              "contoh/toko",
		"https://gitlab.com/contoh/toko.git":            "",
		"https://github.com.jahat.test/contoh/toko.git": "",
		"https://jahat.test/github.com/contoh/toko":     "",
		"git@jahat.test:github.com/contoh/toko.git":     "",
		"https://github.com/contoh":                     "",
		"https://github.com/contoh/toko/lebih":          "",
		"/srv/git/contoh/toko.git":                      "",
		"":                                              "",
	} {
		if got := githubRepoOf(in); got != want {
			t.Errorf("githubRepoOf(%q) = %q, mau %q", in, got, want)
		}
	}
}

func TestDeployFollowBerhasil(t *testing.T) {
	h := newHarness(t)
	h.loggedIn(t)
	h.p.gh.script(map[int]map[string]any{
		2: {"status": "fetching"},
		3: {"status": "building", "build_id": buildID},
		4: {"status": "building"},
		5: {"status": "deploying"},
		6: {"status": "ready", "image": "registry.easyrun.io/t/toko@sha256:abc"},
	})
	h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
		sse(w, "log:#1 [internal] load build definition", "log:\x1b[32m#2 DONE\x1b[0m 0.4s\x1b]0;judul\x07", "log:", "end:{}")
	}
	if code := h.run("deploy", "--app", appID, "--follow"); code != 0 {
		t.Fatalf("kode %d\n%s", code, h.stderr)
	}
	id := "dddddddd-0000-4000-8000-000000000001"
	wantOut := "Deploy " + id + " diantrekan: pv-toko ← Contoh/Toko, commit terbaru branch main.\n" +
		"#1 [internal] load build definition\n#2 DONE 0.4s\n\n" +
		"Deploy " + id + " selesai: versi baru terpasang (registry.easyrun.io/t/toko@sha256:abc).\n"
	if h.stdout.String() != wantOut {
		t.Fatalf("stdout:\n%q\nmau:\n%q", h.stdout.String(), wantOut)
	}
	wantErr := ""
	for _, s := range []string{"antre", "menyiapkan (mengambil commit)", "membangun image", "memasang ke aplikasi", "terpasang"} {
		wantErr += "easyrun: deploy " + id + ": " + s + "\n"
	}
	if h.stderr.String() != wantErr {
		t.Fatalf("stderr:\n%s\nmau:\n%s", h.stderr, wantErr)
	}
	_, logCalls, queries := h.ghState()
	if !reflect.DeepEqual(logCalls, []string{id + "?follow=true"}) {
		t.Fatalf("log diminta: %v", logCalls)
	}
	if len(queries) != 6 || len(h.clock.sleeps) != 5 {
		t.Fatalf("%d GET tautan, %d jeda", len(queries), len(h.clock.sleeps))
	}
	for _, d := range h.clock.sleeps {
		if d != deployPollInterval {
			t.Fatalf("jeda: %v", h.clock.sleeps)
		}
	}
}

func TestDeployFollowHasilAkhir(t *testing.T) {
	id := "dddddddd-0000-4000-8000-000000000001"
	for _, tc := range []struct {
		name    string
		final   map[string]any
		build   map[string]any
		code    int
		stdout  string
		stderrs []string
	}{
		{"build gagal", map[string]any{"status": "failed", "error_code": "build_build_failed", "build_id": buildID},
			map[string]any{"id": buildID, "status": "failed", "error_code": "build_failed", "error_message": "RUN npm run build: exit code 1\x1b[31m"}, 1, "",
			[]string{"deploy " + id + " gagal: build gagal: ada langkah di Dockerfile yang gagal — periksa log build — rincian: RUN npm run build: exit code 1[31m\n", "Log build: easyrun builds logs --deploy " + id}},
		{"kuota habis sebelum build", map[string]any{"status": "failed", "error_code": "build_quota_exceeded"}, nil, 1, "",
			[]string{"gagal: kuota menit build tenant untuk bulan ini sudah habis\n"}},
		{"kode tak dikenal", map[string]any{"status": "failed", "error_code": "build_kode_baru"}, nil, 1, "",
			[]string{"gagal: build gagal (kode build_kode_baru) — periksa log build"}},
		{"digantikan", map[string]any{"status": "superseded"}, nil, 1, "", []string{"digantikan deploy yang lebih baru"}},
		{"dibatalkan", map[string]any{"status": "cancelled"}, nil, 1, "", []string{"deploy " + id + " dibatalkan"}},
		{"menunggu tinjauan", map[string]any{"status": "pending_review", "image": "r.io/a@sha256:1"}, nil, 0,
			"image selesai dibangun (r.io/a@sha256:1) dan menunggu persetujuan tinjauan di panel EasyRun", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.loggedIn(t)
			h.p.gh.script(map[int]map[string]any{2: tc.final})
			if tc.build != nil {
				h.p.gh.build = tc.build
			}
			if code := h.run("deploy", "--app", appID, "-f"); code != tc.code {
				t.Fatalf("kode %d, mau %d\n%s", code, tc.code, h.stderr)
			}
			if !strings.Contains(h.stdout.String(), tc.stdout) {
				t.Errorf("stdout tanpa %q:\n%s", tc.stdout, h.stdout)
			}
			for _, want := range tc.stderrs {
				if !strings.Contains(h.stderr.String(), want) {
					t.Errorf("stderr tanpa %q:\n%s", want, h.stderr)
				}
			}
			if strings.Contains(h.stderr.String(), "\x1b") {
				t.Errorf("escape terminal lolos ke stderr: %q", h.stderr.String())
			}
		})
	}
}

func TestDeployFollowGangguan(t *testing.T) {
	id := "dddddddd-0000-4000-8000-000000000001"
	t.Run("log tak tersedia dan status sempat 5xx", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.script(map[int]map[string]any{2: {"status": "building", "build_id": buildID}, 7: {"status": "ready"}})
		h.p.gh.linksFail = func(w http.ResponseWriter, n int) bool {
			if n == 3 || n == 4 {
				fail(w, 502, "bad gateway")
				return true
			}
			return false
		}
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) { fail(w, 502, "orchestrator tidak menjawab") }
		if code := h.run("deploy", "--app", appID, "--follow"); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if _, logCalls, _ := h.ghState(); len(logCalls) != deployLogAttempts {
			t.Fatalf("percobaan log: %d, mau %d", len(logCalls), deployLogAttempts)
		}
		if n := strings.Count(h.stderr.String(), "log build tidak bisa diambil"); n != 1 || !strings.Contains(h.stderr.String(), "status tetap diikuti") {
			t.Fatalf("peringatan log (%d):\n%s", n, h.stderr)
		}
	})
	t.Run("aliran log putus disambung tanpa baris ganda", func(t *testing.T) {
		for _, kasar := range []bool{false, true} {
			h := newHarness(t)
			h.loggedIn(t)
			h.p.gh.script(map[int]map[string]any{2: {"status": "building", "build_id": buildID}, 4: {"status": "ready"}})
			h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
				if n > 1 {
					sse(w, "log:baris A", "log:baris B", "log:baris C", "end:{}")
					return
				}
				sse(w, "log:baris A", "log:baris B")
				if kasar {
					panic(http.ErrAbortHandler) // sambungan diputus di tengah respons
				}
			}
			if code := h.run("deploy", "--app", appID, "--follow"); code != 0 {
				t.Fatalf("kasar=%v: kode %d\n%s", kasar, code, h.stderr)
			}
			if !strings.Contains(h.stdout.String(), "\nbaris A\nbaris B\nbaris C\nDeploy ") || strings.Count(h.stdout.String(), "baris A") != 1 {
				t.Fatalf("kasar=%v: stdout:\n%s", kasar, h.stdout)
			}
			if strings.Contains(h.stderr.String(), "log build") {
				t.Fatalf("kasar=%v: stderr:\n%s", kasar, h.stderr)
			}
			if _, logCalls, _ := h.ghState(); len(logCalls) != 2 {
				t.Fatalf("kasar=%v: panggilan log: %v", kasar, logCalls)
			}
		}
	})
	t.Run("aliran log putus lalu deploy selesai: sisa log diambil sekali", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.script(map[int]map[string]any{2: {"status": "building", "build_id": buildID}, 3: {"status": "ready"}})
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
			if n == 1 {
				sse(w, "log:setengah jalan")
				return
			}
			sse(w, "log:setengah jalan", "log:sisanya", "end:{}")
		}
		if code := h.run("deploy", "--app", appID, "--follow"); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if !strings.Contains(h.stdout.String(), "\nsetengah jalan\nsisanya\nDeploy ") {
			t.Fatalf("stdout:\n%s", h.stdout)
		}
		id := "dddddddd-0000-4000-8000-000000000001"
		if _, logCalls, _ := h.ghState(); !reflect.DeepEqual(logCalls, []string{id + "?follow=true", id + "?follow=false"}) {
			t.Fatalf("panggilan log: %v", logCalls)
		}
	})
	t.Run("aliran terus putus tanpa baris baru: menyerah", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.script(map[int]map[string]any{2: {"status": "building", "build_id": buildID}, 8: {"status": "ready"}})
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) { sse(w, "log:itu saja") }
		if code := h.run("deploy", "--app", appID, "--follow"); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if strings.Count(h.stdout.String(), "itu saja") != 1 || strings.Count(h.stderr.String(), "aliran log build terus terputus") != 1 {
			t.Fatalf("stdout:\n%s\nstderr:\n%s", h.stdout, h.stderr)
		}
		if _, logCalls, _ := h.ghState(); len(logCalls) != deployLogAttempts {
			t.Fatalf("panggilan log: %v", logCalls)
		}
	})
	t.Run("build masih antre: log ditunggu, tidak dihitung percobaan", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.script(map[int]map[string]any{2: {"status": "building", "build_id": buildID}, 9: {"status": "ready"}})
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
			switch {
			case n <= 3:
				fail(w, 409, "build masih antre")
			case n <= 5:
				fail(w, 409, "pod build belum dibuat")
			default:
				sse(w, "log:#1 akhirnya jalan", "end:{}")
			}
		}
		if code := h.run("deploy", "--app", appID, "--follow"); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if !strings.Contains(h.stdout.String(), "#1 akhirnya jalan\n") || strings.Contains(h.stderr.String(), "log build tidak bisa diambil") {
			t.Fatalf("stdout:\n%s\nstderr:\n%s", h.stdout, h.stderr)
		}
		if _, logCalls, _ := h.ghState(); len(logCalls) != 6 {
			t.Fatalf("panggilan log: %v", logCalls)
		}
	})
	t.Run("status terus gagal", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.linksFail = func(w http.ResponseWriter, n int) bool {
			if n >= 2 {
				fail(w, 500, "rusak")
				return true
			}
			return false
		}
		if code := h.run("deploy", "--app", appID, "--follow"); code != 1 || !strings.Contains(h.stderr.String(), "memeriksa status deploy "+id+": server EasyRun sedang bermasalah (HTTP 500)") {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if _, _, q := h.ghState(); len(q) != 1+deployPollFailMax {
			t.Fatalf("GET tautan: %d", len(q))
		}
	})
	t.Run("saklar dimatikan di tengah jalan", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.linksFail = func(w http.ResponseWriter, n int) bool {
			if n >= 2 {
				failReason(w, 503, "deploy dari GitHub belum tersedia di platform ini", api.ReasonGitHubDeployDisabled)
				return true
			}
			return false
		}
		if code := h.run("deploy", "--app", appID, "--follow"); code != 1 || !strings.Contains(h.stderr.String(), "deploy dari GitHub belum diaktifkan di platform ini") {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if _, _, q := h.ghState(); len(q) != 2 {
			t.Fatalf("penolakan ber-alasan tidak dicoba ulang: %d GET", len(q))
		}
	})
	t.Run("Ctrl-C", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.clock.cancelAt = 1
		if code := h.run("deploy", "--app", appID, "--follow"); code != 1 || !strings.Contains(h.stderr.String(), "berhenti mengikuti; deploy "+id+" tetap berjalan di platform") {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
	})
	t.Run("batas waktu menunggu", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.onLinks = func(n int) { h.clock.Advance(time.Hour) }
		if code := h.run("deploy", "--app", appID, "--follow"); code != 1 || !strings.Contains(h.stderr.String(), "belum selesai setelah 2h0m0s (status: antre)") {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
	})
	t.Run("deploy hilang dari riwayat", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.onLinks = func(n int) {
			if n == 2 {
				h.p.gh.deploys = nil
			}
		}
		if code := h.run("deploy", "--app", appID, "--follow"); code != 1 || !strings.Contains(h.stderr.String(), "tidak lagi ada di riwayat") {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
	})
}

func TestDeployPemetaanGalatAPI(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		msg    string
		reason string
		retry  string
		want   string
	}{
		{"saklar deploy mati", 503, "deploy dari GitHub belum tersedia di platform ini", api.ReasonGitHubDeployDisabled, "", "deploy dari GitHub belum diaktifkan di platform ini — tidak ada yang rusak di sisimu"},
		{"saklar build mati", 503, "build dari source belum diaktifkan di platform ini", api.ReasonGitHubBuildDisabled, "", "build dari source belum diaktifkan di platform ini — tidak ada yang rusak di sisimu"},
		{"bukan owner", 403, "hanya owner tenant yang bisa mengubah deploy dari GitHub", api.ReasonGitHubOwnerOnly, "", "hanya owner tenant yang boleh memicu deploy"},
		{"sedang sibuk", 409, "deploy lain sedang berjalan untuk tautan ini — tunggu selesai atau batalkan", api.ReasonGitHubDeployBusy, "", "deploy lain sedang berjalan untuk aplikasi ini — tunggu selesai (lihat: easyrun builds list)"},
		{"batas per jam", 429, "batas deploy manual per jam tercapai (6) — coba lagi nanti", api.ReasonGitHubRateLimited, "120", "batas deploy manual per jam tercapai (6) — coba lagi nanti (tunggu 120 detik)"},
		{"rem per IP", 429, "terlalu banyak permintaan", api.ReasonRateLimited, "7", "terlalu banyak permintaan (tunggu 7 detik)"},
		{"tautan nonaktif", 409, "tautan nonaktif (repository_removed) — tautkan ulang repo", api.ReasonGitHubRepoUnreachable, "", "repo tautan tidak terjangkau: tautan nonaktif (repository_removed) — tautkan ulang repo — periksa akses GitHub App"},
		{"GitHub belum terhubung", 409, "instalasi GitHub App sudah dicopot atau tidak dikenal — hubungkan GitHub lagi", api.ReasonGitHubNotConnected, "", "GitHub belum terhubung ke tenant ini: instalasi GitHub App sudah dicopot"},
		{"tidak ditemukan", 404, "tautan GitHub tidak ditemukan", api.ReasonGitHubNotFound, "", "tautan atau deploy tidak ditemukan di tenant token CLI ini"},
		{"isian salah", 400, "commit_sha harus 7–40 karakter hex", api.ReasonGitHubInvalidInput, "", "memicu deploy pv-toko: commit_sha harus 7–40 karakter hex\n"},
		{"token CLI ditolak rute JWT", 401, cliToken, "", "", "panel ini belum menerima token CLI untuk deploy dan build"},
		{"token dicabut", 401, "token CLI sudah dicabut", "", "", "sesi CLI tidak berlaku (kedaluwarsa atau dicabut) — jalankan: easyrun login"},
		{"akun diblokir", 401, "akun Anda diblokir", api.ReasonUserBanned, "", userBannedText},
		{"server rusak", 500, "internal", "", "", "server EasyRun sedang bermasalah (HTTP 500), request_id rq-uji"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.loggedIn(t)
			h.p.gh.deployFail = func(w http.ResponseWriter) bool {
				if tc.retry != "" {
					w.Header().Set("Retry-After", tc.retry)
				}
				if tc.reason == "" {
					fail(w, tc.status, tc.msg)
				} else {
					failReason(w, tc.status, tc.msg, tc.reason)
				}
				return true
			}
			if code := h.run("deploy", "--app", appID, "--follow"); code != 1 {
				t.Fatalf("kode %d, mau 1\n%s", code, h.stderr)
			}
			if !strings.Contains(h.stderr.String(), "easyrun: memicu deploy pv-toko: ") || !strings.Contains(h.stderr.String(), tc.want) {
				t.Fatalf("stderr tanpa %q:\n%s", tc.want, h.stderr)
			}
			if h.stdout.Len() != 0 {
				t.Fatalf("stdout harus kosong:\n%s", h.stdout)
			}
		})
	}
	// Saklar mati dipasang PALING DEPAN di panel: GET tautan pun 503.
	h := newHarness(t)
	h.loggedIn(t)
	h.p.gh.linksFail = func(w http.ResponseWriter, n int) bool {
		failReason(w, 503, "deploy dari GitHub belum tersedia di platform ini", api.ReasonGitHubDeployDisabled)
		return true
	}
	for _, args := range [][]string{{"deploy", "--app", appID}, {"builds", "list", "--app", appID}, {"builds", "logs", "--app", appID}} {
		if code := h.run(args...); code != 1 || !strings.Contains(h.stderr.String(), "deploy dari GitHub belum diaktifkan di platform ini") {
			t.Errorf("%v: kode %d\n%s", args, code, h.stderr)
		}
	}
}

func TestDeployErrorText(t *testing.T) {
	seen := map[string]string{}
	for _, code := range []string{
		"build_start_failed", "build_quota_exceeded", "build_lost", "build_build_failed", "build_fetch_failed",
		"build_timeout", "build_out_of_memory", "build_evicted", "build_job_lost", "build_image_missing",
		"build_queue_timeout", "build_source_token_missing", "build_prepare_failed",
		"timeout", "image_upgrade_failed", "github_fetch_failed",
	} {
		got := deployErrorText(code)
		if got == "" || strings.Contains(got, "(kode ") {
			t.Errorf("%s belum punya kalimat sendiri: %q", code, got)
		}
		if prev, dup := seen[got]; dup {
			t.Errorf("%s dan %s berkalimat sama: %q", code, prev, got)
		}
		seen[got] = code
	}
	// Kode yang dibentuk panel dari status build saat orchestrator tidak
	// mengirim error_code, dan gagal verifikasi registry.
	for code, same := range map[string]string{"build_timed_out": "build_timeout", "build_failed": "build_build_failed"} {
		if deployErrorText(code) != deployErrorText(same) {
			t.Errorf("%s harus berkalimat sama dengan %s: %q", code, same, deployErrorText(code))
		}
	}
	if got := deployErrorText("build_verify_failed"); !strings.Contains(got, "verifikasi") || strings.Contains(got, "(kode ") {
		t.Errorf("build_verify_failed: %q", got)
	}
	if got := deployErrorText("build_kode\x1b[31m_baru"); got != "build gagal (kode build_kode[31m_baru) — periksa log build" {
		t.Errorf("kode build tak dikenal: %q", got)
	}
	if got := deployErrorText("site_upload_failed"); got != "deploy gagal (kode site_upload_failed)" {
		t.Errorf("kode tak dikenal: %q", got)
	}
	if got := deployErrorText(""); !strings.Contains(got, "tanpa keterangan") {
		t.Errorf("kode kosong: %q", got)
	}
}

func TestCleanLogLine(t *testing.T) {
	for in, want := range map[string]string{
		"biasa\tdengan tab":                      "biasa\tdengan tab",
		"\x1b[1;32mhijau\x1b[0m":                 "hijau",
		"\x1b]0;judul jendela\x07teks":           "teks",
		"\x1b]8;;https://jahat.test\x1b\\tautan": "tautan",
		"maju\rtimpa\x08\x00\x7f":                "majutimpa",
		"hapus\x1b[2K\x1b[1Abaris":               "hapusbaris",
		"arah\u202eterbalik\u2066":               "arahterbalik",
		"csi 8-bit \u009b31m":                    "csi 8-bit 31m",
		"ünïcödé 日本語 ✓":                          "ünïcödé 日本語 ✓",
		"\x1b":                                   "",
	} {
		if got := cleanLogLine(in); got != want {
			t.Errorf("cleanLogLine(%q) = %q, mau %q", in, got, want)
		}
	}
}

func TestBuildsList(t *testing.T) {
	h := newHarness(t)
	h.loggedIn(t)
	if code := h.run("builds", "list", "--app", appID); code != 0 || !strings.Contains(h.stdout.String(), "Belum ada deploy untuk pv-toko. Mulai: easyrun deploy --app pv-toko") {
		t.Fatalf("kosong: %d\n%s%s", code, h.stdout, h.stderr)
	}
	a := deployJSON("dddddddd-0000-4000-8000-000000000002", "ready")
	a["commit_sha"], a["commit_message"], a["trigger"] = headSHA, "perbaiki keranjang\n\nrincian panjang", "push"
	b := deployJSON("dddddddd-0000-4000-8000-000000000001", "failed")
	b["commit_sha"], b["error_code"], b["commit_message"] = "fedcba9876543210fedcba9876543210fedcba98", "build_timeout", "pesan"
	h.p.gh.deploys = []map[string]any{a, b}
	for _, args := range [][]string{{"builds", "list", "--app", appID}, {"builds", "--app", appID}, {"builds", "ls", "--app", appID}} {
		if code := h.run(args...); code != 0 {
			t.Fatalf("%v: kode %d\n%s", args, code, h.stderr)
		}
		lines := strings.Split(strings.TrimSpace(h.stdout.String()), "\n")
		if len(lines) != 3 || !strings.HasPrefix(lines[0], "ID DEPLOY") {
			t.Fatalf("tabel:\n%s", h.stdout)
		}
		if f := strings.Fields(lines[1]); f[0] != a["id"] || f[1] != "terpasang" || f[2] != "0123456" || f[3] != "push" || !strings.HasSuffix(lines[1], "perbaiki keranjang") {
			t.Fatalf("baris 1: %q", lines[1])
		}
		if f := strings.Fields(lines[2]); f[0] != b["id"] || f[1] != "gagal" || f[2] != "fedcba9" || !strings.HasSuffix(lines[2], "build_timeout") {
			t.Fatalf("baris 2: %q", lines[2])
		}
	}
	h.p.gh.link, h.p.gh.deploys = nil, nil
	if code := h.run("builds", "list", "--app", appID); code != 0 || !strings.Contains(h.stdout.String(), "belum ditautkan ke repo GitHub") {
		t.Fatalf("tanpa tautan: %d\n%s", code, h.stdout)
	}
	for _, args := range [][]string{{"builds"}, {"builds", "list"}, {"builds", "hapus"}, {"builds", "list", "lebih", "--app", appID}, {"builds", "logs"}, {"builds", "logs", "--deploy", ""}, {"builds", "logs", "--deploy", "a/b"}} {
		if code := h.run(args...); code != 2 || !strings.Contains(h.stderr.String(), "Pemakaian: easyrun builds") {
			t.Errorf("%v: kode %d, mau 2\n%s", args, code, h.stderr)
		}
	}
	if code := h.run("builds", "--help"); code != 0 || !strings.Contains(h.stdout.String(), "logs [-f]") {
		t.Fatalf("bantuan: %d\n%s", code, h.stdout)
	}
}

func TestBuildsLogs(t *testing.T) {
	const dep = "dddddddd-0000-4000-8000-000000000009"
	t.Run("potret dengan --deploy", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		if code := h.run("builds", "logs", "--deploy", dep); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if got := h.stdout.String(); got != "#1 [internal] load build definition from Dockerfile\n#2 DONE 0.4s\n" {
			t.Fatalf("stdout hanya boleh berisi log:\n%q", got)
		}
		if h.stderr.Len() != 0 {
			t.Fatalf("stderr:\n%s", h.stderr)
		}
		_, logCalls, queries := h.ghState()
		if !reflect.DeepEqual(logCalls, []string{dep + "?follow=false"}) || len(queries) != 0 || h.p.gh.buildCalls != 0 {
			t.Fatalf("panggilan: log %v, tautan %v, build %d", logCalls, queries, h.p.gh.buildCalls)
		}
	})
	t.Run("-f berhasil", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		if code := h.run("builds", "logs", "-f", "--deploy", dep); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if _, logCalls, _ := h.ghState(); !reflect.DeepEqual(logCalls, []string{dep + "?follow=true"}) {
			t.Fatalf("log: %v", logCalls)
		}
		if !strings.Contains(h.stderr.String(), "build deploy "+dep+" berhasil (durasi 2m5s, image 123.4 MB)") {
			t.Fatalf("stderr:\n%s", h.stderr)
		}
	})
	t.Run("-f build gagal → kode 1", func(t *testing.T) {
		for status, want := range map[string]string{
			"failed":    "gagal: build kehabisan memori",
			"timed_out": "gagal: build melewati batas waktu",
			"cancelled": "gagal: build dibatalkan atau digantikan build yang lebih baru",
		} {
			h := newHarness(t)
			h.loggedIn(t)
			h.p.gh.build = map[string]any{"id": buildID, "status": status}
			if status == "failed" {
				h.p.gh.build["error_code"] = "out_of_memory"
			}
			if code := h.run("builds", "logs", "--follow", "--deploy", dep); code != 1 || !strings.Contains(h.stderr.String(), want) {
				t.Errorf("%s: kode %d\n%s", status, code, h.stderr)
			}
		}
	})
	t.Run("-f aliran putus selagi build berjalan", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.build = map[string]any{"id": buildID, "status": "building"}
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) { sse(w, "log:baru mulai") }
		if code := h.run("builds", "logs", "-f", "--deploy", dep); code != 1 || !strings.Contains(h.stderr.String(), "aliran log terputus sementara build deploy "+dep+" masih berjalan") {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if h.stdout.String() != "baru mulai\n" {
			t.Fatalf("stdout: %q", h.stdout.String())
		}
	})
	t.Run("-f menunggu status build final setelah log habis", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		// Log berakhir saat container build selesai; push + verifikasi image
		// membuat status build baru final beberapa saat kemudian.
		h.p.gh.build = map[string]any{"id": buildID, "status": "verifying"}
		h.p.gh.buildFail = func(http.ResponseWriter) bool {
			if h.p.gh.buildCalls == 3 {
				h.p.gh.build = map[string]any{"id": buildID, "status": "succeeded", "wall_seconds": 125}
			}
			return false
		}
		if code := h.run("builds", "logs", "-f", "--deploy", dep); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if !strings.Contains(h.stderr.String(), "build deploy "+dep+" berhasil (durasi 2m5s)") || strings.Contains(h.stderr.String(), "terputus") {
			t.Fatalf("stderr:\n%s", h.stderr)
		}
		if _, logCalls, _ := h.ghState(); len(logCalls) != 1 || h.p.gh.buildCalls != 3 || len(h.clock.sleeps) != 2 {
			t.Fatalf("log %v, build %d, jeda %v", logCalls, h.p.gh.buildCalls, h.clock.sleeps)
		}
	})
	t.Run("-f hasil build tak kunjung final setelah log habis", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.build = map[string]any{"id": buildID, "status": "verifying"}
		if code := h.run("builds", "logs", "-f", "--deploy", dep); code != 1 || !strings.Contains(h.stderr.String(), "hasil build belum final setelah 10m0s") {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if _, logCalls, _ := h.ghState(); len(logCalls) != 1 {
			t.Fatalf("log tidak boleh dibuka ulang setelah end: %v", logCalls)
		}
	})
	t.Run("-f --deploy menunggu build yang belum ada/antre", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.build = map[string]any{"id": buildID, "status": "queued"}
		h.p.gh.buildFail = func(w http.ResponseWriter) bool {
			if h.p.gh.buildCalls <= 2 {
				failReason(w, 404, "deploy ini tidak memiliki build", api.ReasonGitHubNoBuild)
				return true
			}
			if h.p.gh.buildCalls >= 5 {
				h.p.gh.build = map[string]any{"id": buildID, "status": "succeeded"}
			}
			return false
		}
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
			switch {
			case n <= 2:
				failReason(w, 404, "deploy ini tidak memiliki build", api.ReasonGitHubNoBuild)
			case n <= 4:
				fail(w, 409, "build masih antre")
			default:
				sse(w, "log:#1 mulai", "end:{}")
			}
		}
		if code := h.run("builds", "logs", "-f", "--deploy", dep); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if h.stdout.String() != "#1 mulai\n" || strings.Count(h.stderr.String(), "belum mulai — menunggu") != 1 || !strings.Contains(h.stderr.String(), "berhasil") {
			t.Fatalf("stdout: %q\nstderr:\n%s", h.stdout.String(), h.stderr)
		}
	})
	t.Run("-f --deploy: deploy tak kunjung punya build", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		no := func(w http.ResponseWriter) {
			failReason(w, 404, "deploy ini tidak memiliki build", api.ReasonGitHubNoBuild)
		}
		h.p.gh.buildFail = func(w http.ResponseWriter) bool { no(w); return true }
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) { no(w) }
		if code := h.run("builds", "logs", "-f", "--deploy", dep); code != 1 || !strings.Contains(h.stderr.String(), "mengambil log build deploy "+dep+": deploy ini tidak (atau belum) memiliki build") {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if waited := time.Duration(len(h.clock.sleeps)) * deployPollInterval; waited < buildStartWait || waited > buildStartWait+2*deployPollInterval {
			t.Fatalf("menunggu %s, mau sekitar %s", waited, buildStartWait)
		}
	})
	t.Run("-f aliran putus kasar disambung tanpa baris ganda", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.build = map[string]any{"id": buildID, "status": "running"}
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
			if n == 1 {
				sse(w, "log:baris A", "log:baris B")
				panic(http.ErrAbortHandler)
			}
			h.p.mu.Lock()
			h.p.gh.build = map[string]any{"id": buildID, "status": "succeeded"}
			h.p.mu.Unlock()
			sse(w, "log:baris A", "log:baris B", "log:baris C", "end:{}")
		}
		if code := h.run("builds", "logs", "-f", "--deploy", dep); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if h.stdout.String() != "baris A\nbaris B\nbaris C\n" {
			t.Fatalf("stdout: %q", h.stdout.String())
		}
	})
	t.Run("tanpa --deploy: selalu deploy terbaru", func(t *testing.T) {
		const baru, lama = "dddddddd-0000-4000-8000-000000000003", "dddddddd-0000-4000-8000-000000000002"
		mk := func(status string) (*harness, map[string]any) {
			h := newHarness(t)
			h.loggedIn(t)
			top := deployJSON(baru, status)
			old := deployJSON(lama, "ready")
			old["build_id"] = buildID
			h.p.gh.deploys = []map[string]any{top, old}
			h.env[EnvApp] = appID
			return h, top
		}
		// Deploy terbaru masih antre, tanpa -f: galat, bukan log deploy lama.
		h, _ := mk("queued")
		if code := h.run("builds", "logs"); code != 1 || !strings.Contains(h.stderr.String(), "deploy terbaru "+baru+" masih antre dan build-nya belum mulai") {
			t.Fatalf("antre tanpa -f: kode %d\n%s", code, h.stderr)
		}
		if _, logCalls, _ := h.ghState(); len(logCalls) != 0 {
			t.Fatalf("log deploy lama tidak boleh diambil: %v", logCalls)
		}
		// Dengan -f: menunggu sampai deploy terbaru punya build.
		h, _ = mk("queued")
		h.p.gh.script(map[int]map[string]any{2: {"status": "fetching"}, 3: {"status": "building", "build_id": buildID}})
		if code := h.run("builds", "logs", "-f"); code != 0 {
			t.Fatalf("antre dengan -f: kode %d\n%s", code, h.stderr)
		}
		if _, logCalls, _ := h.ghState(); !reflect.DeepEqual(logCalls, []string{baru + "?follow=true"}) {
			t.Fatalf("log: %v", logCalls)
		}
		if strings.Count(h.stderr.String(), "menunggu build deploy "+baru+" mulai (status: antre)") != 1 || !strings.Contains(h.stderr.String(), "build deploy "+baru+" berhasil") {
			t.Fatalf("stderr:\n%s", h.stderr)
		}
		// Deploy terbaru sudah punya build: itu yang dipakai.
		h, top := mk("building")
		top["build_id"] = buildID
		if code := h.run("builds", "logs"); code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
		if _, logCalls, _ := h.ghState(); !reflect.DeepEqual(logCalls, []string{baru + "?follow=false"}) || !strings.Contains(h.stderr.String(), "log build deploy "+baru) {
			t.Fatalf("log: %v\n%s", logCalls, h.stderr)
		}
		// Deploy terbaru gagal sebelum build: -f tidak boleh hijau dari build lama.
		h, top = mk("failed")
		top["error_code"] = "build_quota_exceeded"
		if code := h.run("builds", "logs", "-f"); code != 1 || !strings.Contains(h.stderr.String(), "deploy terbaru "+baru+" gagal sebelum build mulai: kuota menit build") {
			t.Fatalf("gagal tanpa build: kode %d\n%s", code, h.stderr)
		}
		if _, logCalls, _ := h.ghState(); len(logCalls) != 0 {
			t.Fatalf("log: %v", logCalls)
		}
		// Tanpa -f (atau deploy terbaru = pasang ulang tanpa build): deploy
		// sebelumnya yang punya build, disebut jelas.
		h, _ = mk("failed")
		if code := h.run("builds", "logs"); code != 0 || !strings.Contains(h.stderr.String(), "deploy terbaru "+baru+" (gagal) tidak punya build; menampilkan log build deploy sebelumnya "+lama) {
			t.Fatalf("mundur dengan catatan: kode %d\n%s", code, h.stderr)
		}
		h, _ = mk("ready")
		if code := h.run("builds", "logs", "-f"); code != 0 || !strings.Contains(h.stderr.String(), "tidak punya build; menampilkan log build deploy sebelumnya "+lama) {
			t.Fatalf("pasang ulang: kode %d\n%s", code, h.stderr)
		}
		// Tidak ada deploy ber-build sama sekali.
		h, _ = mk("failed")
		h.p.gh.deploys = h.p.gh.deploys[:1]
		if code := h.run("builds", "logs", "--app", appID); code != 1 || !strings.Contains(h.stderr.String(), "belum ada deploy dengan build untuk pv-toko") {
			t.Fatalf("tanpa build: %d\n%s", code, h.stderr)
		}
	})
	t.Run("penolakan panel", func(t *testing.T) {
		for _, tc := range []struct {
			status      int
			msg, reason string
			want        string
		}{
			{404, "deploy ini tidak memiliki build", api.ReasonGitHubNoBuild, "deploy ini tidak (atau belum) memiliki build"},
			{503, "build dari source belum tersedia di platform ini", api.ReasonGitHubBuildDisabled, "build dari source belum diaktifkan di platform ini"},
			{400, "deploy_id harus uuid", api.ReasonGitHubInvalidInput, "deploy_id harus uuid"},
			{429, "terlalu banyak koneksi log build; tutup tab lain", "", "terlalu banyak koneksi log build; tutup tab lain"},
			{503, "kapasitas stream penuh, coba lagi", "", "kapasitas stream penuh, coba lagi"},
			{502, "", "", "layanan build platform tidak menjawab — coba lagi sebentar lagi"},
			{401, cliToken, "", "panel ini belum menerima token CLI untuk deploy dan build"},
		} {
			h := newHarness(t)
			h.loggedIn(t)
			h.p.gh.build = map[string]any{"id": buildID, "status": "running"}
			if tc.reason == api.ReasonGitHubNoBuild {
				h.p.gh.buildFail = func(w http.ResponseWriter) bool {
					failReason(w, tc.status, tc.msg, tc.reason)
					return true
				}
			}
			h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
				if tc.reason == "" {
					fail(w, tc.status, tc.msg)
				} else {
					failReason(w, tc.status, tc.msg, tc.reason)
				}
			}
			if code := h.run("builds", "logs", "-f", "--deploy", dep); code != 1 || !strings.Contains(h.stderr.String(), "mengambil log build deploy "+dep+": ") || !strings.Contains(h.stderr.String(), tc.want) {
				t.Errorf("%d %s: kode %d\n%s", tc.status, tc.reason, code, h.stderr)
			}
			if h.stdout.Len() != 0 {
				t.Errorf("stdout harus kosong: %q", h.stdout.String())
			}
		}
	})
	t.Run("jawaban bukan SSE dan pengalihan", func(t *testing.T) {
		h := newHarness(t)
		h.loggedIn(t)
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) { ok(w, map[string]any{}) }
		if code := h.run("builds", "logs", "--deploy", dep); code != 1 || !strings.Contains(h.stderr.String(), "bukan text/event-stream") {
			t.Fatalf("bukan SSE: %d\n%s", code, h.stderr)
		}
		h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
			http.Redirect(w, r, "https://jahat.test/curi", http.StatusFound)
		}
		if code := h.run("builds", "logs", "--deploy", dep); code != 1 || !strings.Contains(h.stderr.String(), "pengalihan tidak diikuti") {
			t.Fatalf("pengalihan: %d\n%s", code, h.stderr)
		}
	})
}

// TestBuildsLogsAliranLangsung — baris log dicetak begitu tiba, tanpa
// menunggu aliran selesai, dan batas waktu 30 detik klien tidak memutus
// aliran yang panjang.
func TestBuildsLogsAliranLangsung(t *testing.T) {
	h := newHarness(t)
	h.loggedIn(t)
	first := make(chan struct{})
	release := make(chan struct{})
	h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: log\ndata: baris pertama\n\n")
		w.(http.Flusher).Flush()
		close(first)
		select {
		case <-release:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "event: log\ndata: baris kedua\n\nevent: end\ndata: {}\n\n")
	}
	// Batas klien sangat pendek: aliran harus tetap hidup melewatinya.
	hc := *h.a.HTTP
	hc.Timeout = 50 * time.Millisecond
	h.a.HTTP = &hc
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	h.a.Stdout = pw
	done := make(chan int, 1)
	go func() {
		done <- h.a.Run(context.Background(), []string{"builds", "logs", "--deploy", "dddddddd-0000-4000-8000-000000000009"})
		pw.Close()
	}()
	<-first
	buf := make([]byte, 64)
	_ = pr.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, err := pr.Read(buf)
	if err != nil || string(buf[:n]) != "baris pertama\n" {
		t.Fatalf("baris pertama belum tercetak selagi aliran terbuka: %q %v", buf[:n], err)
	}
	time.Sleep(120 * time.Millisecond)
	close(release)
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("kode %d\n%s", code, h.stderr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tidak selesai")
	}
	n, _ = pr.Read(buf)
	if string(buf[:n]) != "baris kedua\n" {
		t.Fatalf("baris kedua: %q", buf[:n])
	}
}

func TestBuildsLogsDibatalkan(t *testing.T) {
	h := newHarness(t)
	h.loggedIn(t)
	ctx, cancel := context.WithCancel(context.Background())
	h.p.gh.logs = func(w http.ResponseWriter, r *http.Request, n int) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: log\ndata: jalan\n\n")
		w.(http.Flusher).Flush()
		cancel()
		<-r.Context().Done()
	}
	h.stdout.Reset()
	h.stderr.Reset()
	if code := h.a.Run(ctx, []string{"builds", "logs", "-f", "--deploy", "dddddddd-0000-4000-8000-000000000009"}); code != 1 || !strings.Contains(h.stderr.String(), "dibatalkan") {
		t.Fatalf("kode %d\n%s", code, h.stderr)
	}
}
