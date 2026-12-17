package main

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRunRequiresDataDir(t *testing.T) {
	err := run(context.Background(), []string{"PATH=/bin"}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "data_dir_required") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunDataDirNotWritable(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	err := run(context.Background(), []string{"WARDEN_DATA_DIR=" + dir}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "data_dir_not_writable") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunServesHealth(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, []string{"WARDEN_DATA_DIR=" + t.TempDir(), "WARDEN_SERVER_LISTEN=127.0.0.1:0"}, pw)
		_ = pw.Close()
	}()

	var addr string
	var setupCode bool
	sc := bufio.NewScanner(pr)
	for sc.Scan() {
		setupCode = setupCode || strings.Contains(sc.Text(), "setup code: ")
		if a, ok := strings.CutPrefix(sc.Text(), "listening on "); ok {
			addr = a
			break
		}
	}
	go func() { _, _ = io.Copy(io.Discard, pr) }()
	if addr == "" {
		t.Fatalf("no listening line; run returned %v", <-done)
	}
	if !setupCode {
		t.Fatal("a fresh Warden did not print its setup code")
	}

	resp, err := http.Get("http://" + addr + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run returned %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not stop within 5s")
	}
}
