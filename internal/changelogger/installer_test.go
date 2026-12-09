package changelogger

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAppUpdateVerifiesBinaryBeforeReplacingIt(t *testing.T) {
	var artifact string
	switch {
	case runtime.GOOS == "darwin" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"):
		artifact = "changelogger-darwin-universal"
	case runtime.GOOS == "linux" && runtime.GOARCH == "amd64":
		artifact = "changelogger-linux-amd64"
	default:
		t.Skip("unsupported installer platform")
	}
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("installer fixture requires curl with file URL support")
	}
	installer, err := filepath.Abs("../../changelogger-install")
	if err != nil {
		t.Fatal(err)
	}
	const existing = "previous binary\n"
	const downloaded = "downloaded binary\n"
	checksum := fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(downloaded)), artifact)
	for _, tt := range []struct {
		name     string
		manifest string
		wantErr  string
	}{
		{name: "matches", manifest: fmt.Sprintf("%064d  other-artifact\n", 0) + checksum},
		{name: "does not match", manifest: fmt.Sprintf("%064d  %s\n", 0, artifact), wantErr: "SHA-256 не совпадает"},
		{name: "wrong artifact", manifest: fmt.Sprintf("%x  %s-extra\n", sha256.Sum256([]byte(downloaded)), artifact), wantErr: "корректную SHA-256"},
		{name: "duplicate checksum", manifest: checksum + checksum, wantErr: "корректную SHA-256"},
		{name: "missing manifest", wantErr: "скачать checksums.txt"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			assets := filepath.Join(dir, "release assets")
			writeFile(t, filepath.Join(assets, artifact), downloaded)
			if tt.manifest != "" {
				writeFile(t, filepath.Join(assets, "checksums.txt"), tt.manifest)
			}
			installDir := filepath.Join(dir, "bin")
			target := filepath.Join(installDir, "changelogger")
			writeFile(t, target, existing)

			t.Setenv("CHANGELOGGER_INSTALL_URL", (&url.URL{Scheme: "file", Path: installer}).String())
			t.Setenv("CHANGELOGGER_BASE_URL", (&url.URL{Scheme: "file", Path: assets}).String())
			t.Setenv("CHANGELOGGER_INSTALL_DIR", installDir)
			var output bytes.Buffer
			err := NewApp([]string{"update"}, strings.NewReader(""), &output, fixedTime, OSRunner{}).Run()

			want := downloaded
			if tt.wantErr != "" {
				want = existing
			}
			if got := readFile(t, target); got != want {
				t.Fatalf("installed file = %q, want %q\noutput:\n%s", got, want, output.String())
			}
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("update failed: %v", err)
				}
			} else if err == nil || !strings.Contains(output.String(), tt.wantErr) {
				t.Fatalf("update did not report %q: error = %v\noutput:\n%s", tt.wantErr, err, output.String())
			}
		})
	}
}
