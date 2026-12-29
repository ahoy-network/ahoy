package server_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path"
	"runtime"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/server"
)

// An agent runs the script without a terminal: with --yes it goes all the way,
// and its options reach `ahoy setup`.
func TestAnAgentInstallsWithoutATerminal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the script is for macOS and Linux")
	}
	app := server.New(server.Deps{Log: slog.New(slog.DiscardHandler), Auth: authOf(t), DB: pinger{}, AllowedOrigins: []string{"http://localhost:5173"}, PublicURL: "https://ahoy.test"})
	res, err := app.Test(httptest.NewRequest(http.MethodGet, "/install.sh", nil))
	if err != nil {
		t.Fatal(err)
	}
	script, _ := io.ReadAll(res.Body)

	// A program that only says how it was called.
	const program = "#!/bin/sh\necho \"called: $*\"\n"
	var pack bytes.Buffer
	zipped := gzip.NewWriter(&pack)
	files := tar.NewWriter(zipped)
	_ = files.WriteHeader(&tar.Header{Name: "ahoy", Mode: 0o755, Size: int64(len(program))})
	_, _ = files.Write([]byte(program))
	_ = files.Close()
	_ = zipped.Close()
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Base(r.URL.Path) != "checksums.txt" {
			_, _ = w.Write(pack.Bytes())
			return
		}
		for _, os := range []string{"darwin", "linux"} {
			for _, arch := range []string{"amd64", "arm64"} {
				_, _ = fmt.Fprintf(w, "%x  ahoy_%s_%s.tar.gz\n", sha256.Sum256(pack.Bytes()), os, arch)
			}
		}
	}))
	defer releases.Close()

	run := exec.Command("sh", "-s", "--", "--yes", "--no-sessions")
	run.Stdin = bytes.NewReader(script)
	run.Env = append(run.Environ(), "HOME="+t.TempDir(), "AHOY_RELEASES="+releases.URL, "AHOY_INSTALL_DIR=")
	out, err := run.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "called: setup --server https://ahoy.test --yes --no-sessions\n") {
		t.Fatalf("%v\n%s", err, out)
	}
}
