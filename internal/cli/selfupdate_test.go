package cli

import "testing"

// Kontrak dengan README dan dist/: repo GitHub privat, jadi pemasang harus
// diambil dari server distribusi EasyRun, bukan raw.githubusercontent.
func TestInstallerURLServerDistribusi(t *testing.T) {
	if installerURL != "https://easyrun.io/cli/install.sh" {
		t.Fatalf("installerURL = %q, mau https://easyrun.io/cli/install.sh", installerURL)
	}
}
