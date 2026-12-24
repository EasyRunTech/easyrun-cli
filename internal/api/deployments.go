package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// ---------- riwayat versi & rollback instance ----------
//
// Rute /instances/:id/deployments dan /instances/:id/rollback panel. Riwayat
// adalah satu-satunya sumber kebenaran versi instance: hasil rollback yang
// jawabannya hilang dibaca dari sana, bukan ditebak.

// Status satu versi (Deployment.State).
const (
	// DeploymentBuilding — sedang disiapkan; versi lama tetap melayani.
	DeploymentBuilding = "building"
	// DeploymentReady — pernah aktif. Yang sedang berjalan = Current.
	DeploymentReady = "ready"
	// DeploymentFailed — tidak pernah aktif.
	DeploymentFailed = "failed"
)

// Keadaan alamat satu versi (Deployment.URLState).
const (
	DeploymentURLRunning = "running"
	DeploymentURLStopped = "stopped"
)

// CodeAlreadyCurrent — 409 rollback (`data.code`): isi versi itu sudah yang
// berjalan.
const CodeAlreadyCurrent = "already_current"

// Deployment — satu versi di riwayat instance. Field yang tidak ada = "".
type Deployment struct {
	ID          string `json:"id"`
	State       string `json:"state"`
	StateReason string `json:"state_reason"`
	// Superseded — gagal karena digantikan versi yang lebih baru sebelum
	// sempat aktif. Panel yang menilainya; panel lama tidak mengirimnya.
	Superseded     bool     `json:"superseded"`
	Source         string   `json:"source"`
	Image          string   `json:"image"`
	ChartVersion   string   `json:"chart_version"`
	CommitSHA      string   `json:"commit_sha"`
	RollbackOf     string   `json:"rollback_of"`
	CreatedAt      string   `json:"created_at"`
	Current        bool     `json:"current"`
	CanRollback    bool     `json:"can_rollback"`
	RevokedSecrets []string `json:"revoked_secrets"`
	// URL — alamat versi ini sendiri; "" = tidak punya. URLUntil — versi yang
	// sudah digantikan berhenti paling lambat pada waktu itu.
	URL      string `json:"url"`
	URLState string `json:"url_state"`
	URLUntil string `json:"url_until"`
}

// DeploymentHistory — riwayat versi, terbaru dulu. Enabled=false: platform
// belum mencatat riwayat. NextBefore "" = tidak ada yang lebih lama.
type DeploymentHistory struct {
	Enabled    bool         `json:"enabled"`
	Items      []Deployment `json:"items"`
	NextBefore string       `json:"next_before"`
}

// RollbackResult — versi yang tercatat untuk satu rollback: ready = sudah
// aktif, building = masih disiapkan.
type RollbackResult struct {
	RecordID   string `json:"record_id"`
	RollbackOf string `json:"rollback_of"`
	State      string `json:"state"`
}

// Deployments — GET /instances/:id/deployments?limit= (1–100).
func (c *Client) Deployments(ctx context.Context, instanceID string, limit int) (*DeploymentHistory, error) {
	var out DeploymentHistory
	path := "/instances/" + url.PathEscape(instanceID) + "/deployments?limit=" + strconv.Itoa(limit)
	if err := c.do(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return &out, nil
}

// RollbackDeployment — POST /instances/:id/rollback. State kosong (panel lama)
// = ready: jalur lama memasang saat itu juga. Jawaban sukses yang tidak bisa
// dipakai adalah galat, padahal rollback-nya mungkin sudah tercatat (lihat
// RollbackUncertain).
func (c *Client) RollbackDeployment(ctx context.Context, instanceID, deploymentID string) (*RollbackResult, error) {
	var out RollbackResult
	path := "/instances/" + url.PathEscape(instanceID) + "/rollback"
	if err := c.do(ctx, http.MethodPost, path, map[string]string{"deployment_id": deploymentID}, &out, true); err != nil {
		return nil, err
	}
	if out.RecordID == "" {
		return nil, errors.New("respons rollback tidak lengkap")
	}
	switch out.State {
	case "":
		out.State = DeploymentReady
	case DeploymentReady, DeploymentBuilding:
	default:
		return nil, fmt.Errorf("respons rollback berisi status %q yang tidak dikenal", Clean(out.State))
	}
	return &out, nil
}

// RollbackUncertain — galat RollbackDeployment yang TIDAK membuktikan rollback
// ditolak: jawaban tidak sampai, 5xx, atau jawaban sukses yang tidak terbaca.
// Penolakan (4xx) dan pengalihan yang tidak diikuti pasti tidak dijalankan.
func RollbackUncertain(err error) bool {
	var ae *Error
	var re *RedirectError
	switch {
	case err == nil, errors.As(err, &re):
		return false
	case errors.As(err, &ae):
		return ae.Status >= http.StatusInternalServerError
	}
	return true
}
