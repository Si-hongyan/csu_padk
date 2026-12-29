package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestVault(t *testing.T) {
	home = t.TempDir()
	d, _ := load()
	d.Accounts = []Account{{User: "123456789", Pass: "private-secret", Token: "mock-token", View: View{Mask: "尾号 6789"}}}
	if e := d.save(); e != nil {
		t.Fatal(e)
	}
	b, _ := os.ReadFile(filepathDB())
	if bytes.Contains(b, []byte("private-secret")) {
		t.Fatal("plaintext")
	}
	q, e := load()
	if e != nil || q.Accounts[0].Pass != "private-secret" {
		t.Fatal("roundtrip", e)
	}
	raw, _ := json.Marshal(q.view())
	for _, s := range []string{"private-secret", "mock-token", "123456789"} {
		if bytes.Contains(raw, []byte(s)) {
			t.Fatal("leaked")
		}
	}
	b[len(b)-1] ^= 1
	os.WriteFile(filepathDB(), b, 0600)
	if _, e := load(); e == nil {
		t.Fatal("tamper")
	}
}
func TestSchedule(t *testing.T) {
	d := &Data{Accounts: []Account{{View: View{At: "20:30", Auto: true}}, {View: View{At: "20:35", Auto: true}}}}
	if slots(d) != "20:30,20:35,20:40,20:45,20:50" {
		t.Fatal(slots(d))
	}
	a := d.Accounts[0]
	tm := time.Date(2026, 12, 1, 20, 30, 0, 0, zone)
	a.Attempt = due(a, tm)
	if a.Attempt == "" || due(a, tm) != "" || due(a, tm.Add(5*time.Minute)) == "" {
		t.Fatal("dedup")
	}
	a.Until = "2026-11-30"
	if due(a, tm) != "" {
		t.Fatal("expired")
	}
	s, e := ps(scheduler, "CAMP_SLOTS="+slots(d), "CAMP_WAKE=false", "CAMP_EXE=C:\\Example App\\test.exe", "CAMP_CHECK=yes")
	if e != nil || !strings.Contains(s, "--tick") || strings.Count(s, "<CalendarTrigger") != 5 {
		t.Fatal("task dry run", e, s)
	}
}
func TestSubmit(t *testing.T) {
	orig := api
	defer func() { api = orig }()
	t.Setenv("CSU_V3_JITTER_METERS", "0")
	submits := 0
	done, free, stored := false, false, false
	var submitted obj
	api = func(a *Account, m string, p obj) (obj, error) {
		switch m {
		case "queryKqDkbc":
			return obj{"sfydk": done, "sfmdk": free, "kdk": true, "dkbc": "test", "lx": "0", "dkNonce": "nonce-123", "fwqsj": float64(1700000000000)}, nil
		case "jcqqwzsjsfndk":
			return obj{"canDk": true, "yxMc": "模拟楼栋", "pcMi": float64(5)}, nil
		case "xspadk":
			if !stored {
				t.Fatal("marker missing")
			}
			submits++
			submitted = p
			return nil, network
		}
		panic("bad route")
	}
	d := &Data{}
	a := &Account{Token: "demo", View: View{Kind: "PA"}, Location: &Coord{Lon: 10, Lat: 20}}
	check := func(submit bool, want string) {
		t.Helper()
		st, _ := d.run(a, submit, func() error { stored = true; return nil })
		if st != want {
			t.Fatal(want, st)
		}
	}
	check(false, "ready")
	check(true, "pending")
	check(true, "pending")
	done = true
	check(true, "done")
	done = false
	free = true
	check(true, "free")
	if submits != 1 {
		t.Fatal(submits)
	}
	if submitted == nil {
		t.Fatal("missing submit payload")
	}
	want := map[string]any{
		"jd": 10.0, "wd": 20.0, "dkbc": "test", "dkdz": "模拟楼栋",
		"dksf": "湖南省", "dkcs": "长沙市", "dkNonce": "nonce-123",
		"accuracy": 10, "dwsj": int64(1700000000000), "dwly": "navigator", "wxCode": "",
	}
	for k, v := range want {
		if submitted[k] != v {
			t.Fatalf("submit field %s = %#v, want %#v", k, submitted[k], v)
		}
	}
	for _, k := range []string{"smsy", "smfj", "sfwcdk"} {
		if _, ok := submitted[k]; ok {
			t.Fatalf("legacy submit field %s should be removed", k)
		}
	}
}
func TestLocal(t *testing.T) {
	home = t.TempDir()
	h := server("localhost", "test", &atomic.Int64{})
	for _, ok := range []bool{false, true} {
		req := httptest.NewRequest("POST", "http://localhost/api", strings.NewReader("{\"Op\":\"list\"}"))
		req.Header.Set("Origin", "http://localhost")
		if ok {
			req.Header.Set("X-Campus", "test")
		}
		w := httptest.NewRecorder()
		h(w, req)
		if (w.Code == 200) != ok {
			t.Fatal(w.Code)
		}
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestLogin(t *testing.T) {
	old := newClient
	defer func() { newClient = old }()
	posted := 0
	newClient = func() *client {
		c := old()
		c.Transport = transport(func(r *http.Request) (*http.Response, error) {
			s := ""
			h := http.Header{}
			code := 200
			switch r.URL.Path {
			case "/authserver/login":
				if r.Method == "GET" {
					s = "<input id='execution' value='x'><input value='1234567890123456' id='pwdEncryptSalt'>"
				} else {
					posted++
					code = 302
					h.Set("Location", origin+"/fdcwonsun/caslogin_h5.jsp?ticket=test")
				}
			case "/authserver/checkNeedCaptcha.htl":
				s = "{\"isNeed\":true}"
			case "/authserver/getCaptcha.htl":
				s = "GIF89aTEST"
			case "/fdcwonsun/caslogin_h5.jsp":
				s = "var uid='mock'; var lzc='test'"
			case "/znzhxgpt/basesys/rbac-yh/login-other":
				s = "{\"data\":{\"token\":\"demo\"}}"
			case "/znzhxgpt/qxj/qxj-padkglxx/queryKqDkbc":
				s = "{\"code\":200,\"data\":{\"sfydk\":1}}"
			default:
				return nil, fmt.Errorf("unexpected")
			}
			return &http.Response{StatusCode: code, Header: h, Request: r, Body: io.NopCloser(strings.NewReader(s))}, nil
		})
		return c
	}
	a := &Account{User: "100123", Pass: "sample"}
	if a.login("", false) != manual || posted != 0 {
		t.Fatal("captcha gate")
	}
	if a.login("", true) != manual || challenge == "" {
		t.Fatal("missing captcha")
	}
	if e := a.login("sample", true); e != nil {
		t.Fatal(e)
	}
	if state, _, _ := status(a); state != "done" || posted != 1 {
		t.Fatal("status", state)
	}
}
