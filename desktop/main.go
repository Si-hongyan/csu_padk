package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed index.html
var ui string

func process(r Request) (obj, error) {
	release, e := lock("data.lock")
	if e != nil {
		return nil, errors.New("另一个任务运行中，请稍后重试")
	}
	defer release()
	d, e := load()
	if e != nil {
		return nil, e
	}
	if r.Op == "tick" {
		return nil, d.tick()
	}
	challenge = ""
	e = d.apply(r)
	if e != nil {
		return obj{"Error": e.Error(), "Captcha": challenge}, nil
	}
	retain.Store(d.Tray)
	return d.view(), nil
}
func openBrowser(link string) {
	for _, root := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		path := filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, e := os.Stat(path); e == nil && exec.Command(path, "--app="+link, "--window-size=1160,810").Start() == nil {
			return
		}
	}
	c := exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", link)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if c.Start() != nil {
		alert("无法启动浏览器")
	}
}
func server(addr, token string, beat *atomic.Int64) http.HandlerFunc {
	return func(w http.ResponseWriter, q *http.Request) {
		if q.Host != addr {
			http.Error(w, "Forbidden", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; img-src data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if q.Method == "GET" && q.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html;charset=utf-8")
			fmt.Fprint(w, ui)
			return
		}
		if q.Method != "POST" || q.URL.Path != "/api" || q.Header.Get("Origin") != "http://"+addr || q.Header.Get("X-Campus") != token {
			http.Error(w, "Forbidden", 403)
			return
		}
		var r Request
		if json.NewDecoder(http.MaxBytesReader(w, q.Body, 8192)).Decode(&r) != nil || r.Op == "tick" {
			http.Error(w, "Invalid", 400)
			return
		}
		beat.Store(time.Now().Unix())
		if r.Op == "ping" {
			fmt.Fprint(w, "{}")
			return
		}
		out, e := process(r)
		if e != nil {
			out = obj{"Error": e.Error()}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	}
}
func main() {
	dir, e := os.UserConfigDir()
	if e != nil {
		return
	}
	home = filepath.Join(dir, "CSU-Campus-Desktop-V3")
	if os.MkdirAll(home, 0700) != nil {
		alert("无法创建用户数据目录")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--tick" {
		for i := 0; i < 30; i++ {
			if _, e := process(Request{Op: "tick"}); e == nil {
				return
			}
			time.Sleep(time.Second)
		}
		return
	}
	file := filepath.Join(home, "window")
	release, e := lock("window.lock")
	if e != nil {
		b, _ := os.ReadFile(file)
		if strings.HasPrefix(string(b), "http://127.0.0.1:") {
			openBrowser(string(b))
		}
		return
	}
	defer release()
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		alert("无法启动本地界面")
		return
	}
	addr := l.Addr().String()
	token := random(24)
	link := "http://" + addr + "/#" + token
	if os.WriteFile(file, []byte(link), 0600) != nil {
		alert("无法写入配置目录")
		return
	}
	defer os.Remove(file)
	var beat atomic.Int64
	beat.Store(time.Now().Unix())
	srv := http.Server{Handler: server(addr, token, &beat), ReadHeaderTimeout: 4 * time.Second, IdleTimeout: 20 * time.Second}
	go srv.Serve(l)
	ready := make(chan bool, 1)
	go startTray(link, ready)
	tray := <-ready
	if tray {
		defer user32.NewProc("PostMessageW").Call(window, 0x8052, 0, 0)
	}
	if d, e := load(); e == nil {
		retain.Store(d.Tray)
	}
	if !tray || !retain.Load() || len(os.Args) < 2 || os.Args[1] != "--startup" {
		openBrowser(link)
	}
	for !quit.Load() && (tray && retain.Load() || time.Now().Unix()-beat.Load() < 95) {
		time.Sleep(3 * time.Second)
	}
	srv.Shutdown(context.Background())
}
