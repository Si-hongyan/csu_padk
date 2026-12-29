package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestExchangeEncoding(t *testing.T) {
	if callbackField("A+B/C=:@ &?~") != "A%252BB%2FC%253D%253A%2540%2520%2526%253F~" {
		t.Fatal("encoding differs from reference")
	}
}
func TestExchangeRejected(t *testing.T) {
	orig := newClient
	defer func() { newClient = orig }()
	newClient = func() *client {
		c := orig()
		c.Transport = transport(func(r *http.Request) (*http.Response, error) {
			h := http.Header{}
			status := 200
			s := ""
			switch r.URL.Path {
			case "/authserver/login":
				status = 302
				h.Set("Location", origin+"/fdcwonsun/caslogin_h5.jsp")
			case "/fdcwonsun/caslogin_h5.jsp":
				s = "var uid='abc';var lzc='test'"
			case "/znzhxgpt/basesys/rbac-yh/login-other":
				s = `{"code":600,"message":"private-data"}`
			default:
				t.Fatal("unexpected request")
			}
			return &http.Response{StatusCode: status, Header: h, Request: r, Body: io.NopCloser(strings.NewReader(s))}, nil
		})
		return c
	}
	a := &Account{}
	st, msg := run(a, false, nil)
	if st != "auth" || !a.Block || !strings.Contains(msg, "600") || strings.Contains(msg, "private-data") {
		t.Fatal(st, msg)
	}
}
