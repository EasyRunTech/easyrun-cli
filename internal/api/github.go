package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// ---------- deploy dari GitHub & build dari source (kontrak F1, B3) ----------
//
// Rute /github/* panel. Saat berkas ini ditulis rute itu hanya menerima JWT
// panel (middleware JWTAuthWithAccount menolak token CLI dengan 401 "token
// CLI hanya berlaku …"); klien ini tetap mengirim token CLI sesuai kontrak
// dan perintahnya menjelaskan penolakan itu (lihat cli.explainGitHub).

// TargetAppSource — target_kind tautan "build dari source" (aplikasi pv-…).
const TargetAppSource = "app_source"

// Alasan penolakan rute /github/* (`data.reason`).
const (
	ReasonGitHubDeployDisabled  = "github_deploy_disabled"
	ReasonGitHubBuildDisabled   = "github_build_disabled"
	ReasonGitHubOwnerOnly       = "github_owner_only"
	ReasonGitHubNotConnected    = "github_not_connected"
	ReasonGitHubRepoUnreachable = "github_repo_unreachable"
	ReasonGitHubInvalidInput    = "github_invalid_input"
	ReasonGitHubDeployBusy      = "github_deploy_busy"
	ReasonGitHubRateLimited     = "github_rate_limited"
	ReasonGitHubNotFound        = "github_not_found"
	ReasonGitHubNoBuild         = "github_no_build"
)

// Status deploy (Deploy.status).
const (
	DeployQueued        = "queued"
	DeployFetching      = "fetching"
	DeployBuilding      = "building"
	DeployUploading     = "uploading"
	DeployDeploying     = "deploying"
	DeployReady         = "ready"
	DeployFailed        = "failed"
	DeploySuperseded    = "superseded"
	DeployCancelled     = "cancelled"
	DeployPendingReview = "pending_review"
)

// DeployFinal — status deploy yang tidak akan berubah lagi dengan sendirinya
// (pending_review menunggu persetujuan manusia di panel).
func DeployFinal(status string) bool {
	switch status {
	case DeployReady, DeployFailed, DeploySuperseded, DeployCancelled, DeployPendingReview:
		return true
	}
	return false
}

// Status build orchestrator (Build.status).
const (
	BuildSucceeded = "succeeded"
	BuildFailed    = "failed"
	BuildCancelled = "cancelled"
	BuildTimedOut  = "timed_out"
)

// BuildFinal — status final build.
func BuildFinal(status string) bool {
	switch status {
	case BuildSucceeded, BuildFailed, BuildCancelled, BuildTimedOut:
		return true
	}
	return false
}

// GitHubLink — tautan repo ↔ target (`Link` kontrak G4), bagian yang dipakai CLI.
type GitHubLink struct {
	ID             string `json:"id"`
	TargetKind     string `json:"target_kind"`
	TargetID       string `json:"target_id"`
	RepoFullName   string `json:"repo_full_name"`
	Branch         string `json:"branch"`
	RootDir        string `json:"root_dir"`
	AutoDeploy     bool   `json:"auto_deploy"`
	BuildMode      string `json:"build_mode"`
	DockerfilePath string `json:"dockerfile_path"`
	// DisabledReason — "" = aktif (panel mengirim null).
	DisabledReason string `json:"disabled_reason"`
}

// GitHubDeploy — satu deploy (`Deploy` kontrak G4). Field null = "".
type GitHubDeploy struct {
	ID            string `json:"id"`
	LinkID        string `json:"link_id"`
	Trigger       string `json:"trigger"`
	CommitSHA     string `json:"commit_sha"`
	CommitMessage string `json:"commit_message"`
	Image         string `json:"image"`
	Status        string `json:"status"`
	ErrorCode     string `json:"error_code"`
	BuildID       string `json:"build_id"`
	StartedAt     string `json:"started_at"`
	FinishedAt    string `json:"finished_at"`
	CreatedAt     string `json:"created_at"`
}

// GitHubLinkState — jawaban GET /github/links: tautan target (nil = belum
// ditautkan), boleh-tidaknya pengguna mengubah, dan riwayat deploy (terbaru
// dulu).
type GitHubLinkState struct {
	Link      *GitHubLink    `json:"link"`
	CanManage bool           `json:"can_manage"`
	Deploys   []GitHubDeploy `json:"deploys"`
}

// Build — detail build orchestrator (GET /github/deploys/:id/build).
type Build struct {
	ID              string            `json:"id"`
	Status          string            `json:"status"`
	CommitSHA       string            `json:"commit_sha"`
	PhaseTimestamps map[string]string `json:"phase_timestamps"`
	SourceFetched   bool              `json:"source_fetched"`
	ErrorCode       string            `json:"error_code"`
	ErrorMessage    string            `json:"error_message"`
	Image           string            `json:"image"`
	ImageSizeBytes  int64             `json:"image_size_bytes"`
	WallSeconds     int64             `json:"wall_seconds"`
	TimeoutSeconds  int               `json:"timeout_seconds"`
	LogArchived     bool              `json:"log_archived"`
}

// GitHubLinkState — GET /github/links?target_kind=&target_id=.
func (c *Client) GitHubLinkState(ctx context.Context, kind, targetID string) (*GitHubLinkState, error) {
	q := url.Values{"target_kind": {kind}, "target_id": {targetID}}
	var out GitHubLinkState
	if err := c.do(ctx, http.MethodGet, "/github/links?"+q.Encode(), nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// TriggerGitHubDeploy — POST /github/links/:link_id/deploy. commit kosong =
// commit terbaru branch tautan.
func (c *Client) TriggerGitHubDeploy(ctx context.Context, linkID, commit string) (*GitHubDeploy, error) {
	in := map[string]string{}
	if commit != "" {
		in["commit_sha"] = commit
	}
	var out struct {
		Deploy *GitHubDeploy `json:"deploy"`
	}
	path := "/github/links/" + url.PathEscape(linkID) + "/deploy"
	if err := c.do(ctx, http.MethodPost, path, in, &out, true); err != nil {
		return nil, err
	}
	if out.Deploy == nil || out.Deploy.ID == "" {
		return nil, errors.New("respons deploy tidak lengkap")
	}
	return out.Deploy, nil
}

// DeployBuild — GET /github/deploys/:deploy_id/build.
func (c *Client) DeployBuild(ctx context.Context, deployID string) (*Build, error) {
	var out struct {
		Build *Build `json:"build"`
	}
	path := "/github/deploys/" + url.PathEscape(deployID) + "/build"
	if err := c.do(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	if out.Build == nil {
		return nil, errors.New("respons build tidak lengkap")
	}
	return out.Build, nil
}

// BuildLogs — GET /github/deploys/:deploy_id/build/logs (SSE). Tiap event
// "log" = satu baris, diteruskan ke line apa adanya (BELUM dibersihkan dari
// karakter kendali); event "end" menutup aliran. follow=false = potret log
// saat ini tanpa menunggu build selesai.
//
// ended=true hanya bila server mengirim "end". Aliran yang habis tanpa "end"
// (server memutus setelah batas waktunya, proxy, jaringan) mengembalikan
// ended=false — dengan err nil bila putusnya bersih, *NetError bila tidak.
// Batas waktu RequestTimeout hanya berlaku sampai header jawaban tiba;
// setelah itu aliran hidup selama ctx.
func (c *Client) BuildLogs(ctx context.Context, deployID string, follow bool, line func(string) error) (ended bool, err error) {
	if c.Token == "" {
		return false, &Error{Status: http.StatusUnauthorized, Message: "belum masuk"}
	}
	path := "/github/deploys/" + url.PathEscape(deployID) + "/build/logs?follow=" + fmt.Sprint(follow)
	parent := ctx
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+apiPrefix+path, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	hc := c.HTTP
	if hc == nil {
		hc = NewHTTPClient()
	}
	stream := *hc
	stream.CheckRedirect = noRedirect
	stream.Timeout = 0 // batas klien mencakup pembacaan badan; aliran bisa puluhan menit
	var timedOut atomic.Bool
	headerTimer := time.AfterFunc(RequestTimeout, func() { timedOut.Store(true); cancel() })
	resp, err := stream.Do(req)
	if !headerTimer.Stop() && err == nil {
		// Timer sudah menembak tepat saat header tiba: ctx telanjur batal.
		resp.Body.Close()
		err = context.Canceled
	}
	if err != nil {
		if e := parent.Err(); e != nil {
			return false, e
		}
		if timedOut.Load() {
			return false, &NetError{Host: hostOf(c.BaseURL), Err: ErrTimeout}
		}
		return false, &NetError{Host: hostOf(c.BaseURL), Err: unwrapURLError(err)}
	}
	defer resp.Body.Close()
	if err := RedirectFromResponse(resp.StatusCode, resp.Header); err != nil {
		return false, err
	}
	if resp.StatusCode >= 400 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		return false, ErrorFromResponse(resp.StatusCode, resp.Header, raw, time.Now())
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(strings.ToLower(ct), "text/event-stream") {
		return false, fmt.Errorf("respons log build tidak sesuai kontrak (Content-Type %q, bukan text/event-stream)", Clean(ct))
	}
	errEnd := errors.New("end")
	err = ReadSSE(resp.Body, func(ev SSEEvent) error {
		switch ev.Event {
		case "log":
			if err := line(ev.Data); err != nil {
				return lineError{err}
			}
		case "end":
			return errEnd
		}
		return nil // event lain (aditif) diabaikan
	})
	switch {
	case errors.Is(err, errEnd):
		return true, nil
	case err == nil:
		return false, nil
	case parent.Err() != nil:
		return false, parent.Err()
	}
	// Galat dari line (mis. stdout tertutup) dikembalikan apa adanya; galat
	// baca badan = sambungan putus.
	var le lineError
	if errors.As(err, &le) {
		return false, le.err
	}
	return false, &NetError{Host: hostOf(c.BaseURL), Err: err}
}

// lineError — penanda galat yang berasal dari callback line, bukan dari
// pembacaan aliran.
type lineError struct{ err error }

func (e lineError) Error() string { return e.err.Error() }
func (e lineError) Unwrap() error { return e.err }
