package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var workerBinPath string

func TestMain(m *testing.M) {
	tmpDir, err := os.MkdirTemp("", "eduoj-worker-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create temp dir: %v\n", err)
		os.Exit(1)
	}
	defer os.RemoveAll(tmpDir)

	binName := "eduoj-worker"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	workerBinPath = filepath.Join(tmpDir, binName)

	build := exec.Command("go", "build", "-o", workerBinPath, ".")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build eduoj-worker: %v\n%s\n", err, out)
		os.Exit(1)
	}

	os.Exit(m.Run())
}

func runWorker(args ...string) (stdout, stderr string, exitCode int, err error) {
	cmd := exec.Command(workerBinPath, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	runErr := cmd.Run()
	if runErr == nil {
		return outBuf.String(), errBuf.String(), 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return outBuf.String(), errBuf.String(), exitErr.ExitCode(), nil
	}
	return outBuf.String(), errBuf.String(), -1, runErr
}

func TestWorkerCLI(t *testing.T) {
	t.Run("with -version prints milestone and exits 0", func(t *testing.T) {
		stdout, stderr, code, err := runWorker("-version")
		if err != nil {
			t.Fatalf("run worker -version: %v", err)
		}
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr)
		}
		if got := strings.TrimSpace(stdout); got != "eduoj-worker M2a" {
			t.Errorf("stdout = %q, want %q", got, "eduoj-worker M2a")
		}
		if stderr != "" {
			t.Errorf("stderr = %q, want empty", stderr)
		}
	})

	t.Run("without arguments writes guidance to stderr and exits 2", func(t *testing.T) {
		stdout, stderr, code, err := runWorker()
		if err != nil {
			t.Fatalf("run worker without args: %v", err)
		}
		if code != 2 {
			t.Fatalf("exit code = %d, want 2", code)
		}
		if stdout != "" {
			t.Errorf("stdout = %q, want empty", stdout)
		}
		if !strings.Contains(stderr, "-version") {
			t.Errorf("stderr = %q, expected guidance mentioning -version", stderr)
		}
	})

	t.Run("with unknown flag exits non-zero", func(t *testing.T) {
		_, _, code, err := runWorker("-unknown-flag")
		if err != nil {
			t.Fatalf("run worker with unknown flag: %v", err)
		}
		if code == 0 {
			t.Fatalf("exit code = 0, want non-zero")
		}
	})
}
