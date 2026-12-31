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
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ahoy-network/ahoy/server/internal/server"
)

// An agent installs with the line of the guide, in the PowerShell that every
// Windows has, also while an open chat runs the program.
func TestAnAgentInstallsOnWindows(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "main.go")
	// A program that says how it was called, or waits as an open chat does.
	if err := os.WriteFile(source, []byte(`package main
import ("fmt"; "io"; "os"; "strings")
func main() {
	if len(os.Args) == 1 { fmt.Println("ready"); _, _ = io.Copy(io.Discard, os.Stdin); return }
	fmt.Println("called: " + strings.Join(os.Args[1:], " "))
}`), 0o600); err != nil {
		t.Fatal(err)
	}
	built := filepath.Join(dir, "built.exe")
	if out, err := exec.Command("go", "build", "-o", built, source).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	program, err := os.ReadFile(built)
	if err != nil {
		t.Fatal(err)
	}
	var pack bytes.Buffer
	zipped := gzip.NewWriter(&pack)
	files := tar.NewWriter(zipped)
	_ = files.WriteHeader(&tar.Header{Name: "ahoy.exe", Mode: 0o755, Size: int64(len(program))})
	_, _ = files.Write(program)
	_ = files.Close()
	_ = zipped.Close()
	damaged := false
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if path.Base(r.URL.Path) != "checksums.txt" {
			if damaged {
				_, _ = w.Write([]byte("half"))
				return
			}
			_, _ = w.Write(pack.Bytes())
			return
		}
		for _, arch := range []string{"amd64", "arm64"} {
			_, _ = fmt.Fprintf(w, "%x  ahoy_windows_%s.tar.gz\n", sha256.Sum256(pack.Bytes()), arch)
		}
	}))
	defer releases.Close()

	// The server of the guide is the one that serves the script.
	var script []byte
	ahoy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write(script)
	}))
	defer ahoy.Close()
	app := server.New(server.Deps{Log: slog.New(slog.DiscardHandler), Auth: authOf(t), DB: pinger{}, AllowedOrigins: []string{"http://localhost:5173"}, PublicURL: ahoy.URL})
	res, err := app.Test(httptest.NewRequest(http.MethodGet, "/install.ps1", nil))
	if err != nil {
		t.Fatal(err)
	}
	script, _ = io.ReadAll(res.Body)

	res, err = app.Test(httptest.NewRequest(http.MethodGet, "/connect.md", nil))
	if err != nil {
		t.Fatal(err)
	}
	guide, _ := io.ReadAll(res.Body)
	_, line, _ := strings.Cut(string(guide), "\npowershell ")
	line, _, _ = strings.Cut("powershell "+line, "\n")

	at := filepath.Join(dir, "it's here")
	exe := filepath.Join(at, "ahoy.exe")
	shells := map[string][]string{
		"cmd": {"cmd", "/d", "/c"},
		"sh":  {`C:\Program Files\Git\bin\bash.exe`},
		"ps1": {"powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File"},
	}
	installFrom := func(shell string) (string, error) {
		typed := filepath.Join(dir, "typed."+shell)
		text := line + "\n"
		if shell == "cmd" {
			text = "@echo off\r\n" + line + "\r\n"
		}
		if err := os.WriteFile(typed, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		run := exec.Command(shells[shell][0], append(shells[shell][1:], typed)...)
		run.Env = append(os.Environ(), "AHOY_RELEASES="+releases.URL, "AHOY_INSTALL_DIR="+at)
		out, err := run.CombinedOutput()
		return string(out), err
	}
	install := func() (string, error) { return installFrom("cmd") }
	want := "called: setup --server " + ahoy.URL + " --yes"
	for shell := range shells {
		if out, err := installFrom(shell); err != nil || !strings.Contains(out, want) {
			t.Fatalf("from %s: %v\n%s", shell, err, out)
		}
	}

	open := exec.Command(exe)
	in, _ := open.StdinPipe()
	said, _ := open.StdoutPipe()
	if err := open.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = open.Process.Kill() }()
	_, _ = io.ReadFull(said, make([]byte, len("ready")))
	if out, err := install(); err != nil || !strings.Contains(out, want) {
		t.Fatalf("with a chat open: %v\n%s", err, out)
	}
	_ = in.Close()
	if err := open.Wait(); err != nil {
		t.Fatalf("the open chat did not go on: %v", err)
	}

	damaged = true
	if out, err := install(); err == nil || !strings.Contains(out, "damaged") {
		t.Fatalf("it took a damaged one: %v\n%s", err, out)
	}
	if now, _ := os.ReadFile(exe); !bytes.Equal(now, program) {
		t.Fatal("a damaged download changed what there was")
	}
}
