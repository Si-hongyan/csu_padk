package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWindowHTML(t *testing.T) {
	edge := filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe")
	if _, err := os.Stat(edge); err != nil {
		t.Skip("Edge unavailable")
	}
	home = t.TempDir()
	srv := httptest.NewUnstartedServer(nil)
	h := server(srv.Listener.Addr().String(), "example", &atomic.Int64{})
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h(w, r) })
	srv.Start()
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, edge, "--headless", "--disable-gpu", "--disable-background-networking", "--no-first-run", "--user-data-dir="+filepath.Join(home, "edge"), "--virtual-time-budget=2000", "--dump-dom", srv.URL+"/#example")
	out, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	page := strings.Split(string(out), "<script>")[0]
	if !strings.Contains(page, "尚未绑定校园账号") || strings.Contains(page, "尾号 1024") {
		t.Fatal("empty dashboard failed")
	}
}
