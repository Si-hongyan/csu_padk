package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestSpecificLoginForm(t *testing.T) {
	p := "<form id='phoneFromId'><input id='execution' value='phone'><input id='pwdEncryptSalt' value='wrong'></form><form id='pwdFromId'><input id='execution' value='real'><input id='pwdEncryptSalt' value='right'></form>"
	if a, b := loginFields(p); a != "real" || b != "right" {
		t.Fatal("wrong form")
	}
}
func TestCASMessages(t *testing.T) {
	for tip, want := range map[string]error{"": denied, "用户已锁定": locked, "用户名或密码错误": badLogin, "验证码不正确": rejectedCode, "账号未激活": inactive, "会话已失效": expiredForm, "other": denied} {
		e := loginMessage("<span id='showErrorTip'>"+tip+" private-value</span>", 401)
		if e != want || !loginFailure(e) || strings.Contains(e.Error(), "private-value") {
			t.Fatal(e)
		}
	}
	if loginMessage("<script>验证码</script>", 200) != nil {
		t.Fatal("non error")
	}
}
func TestLoginDeniedStops(t *testing.T) {
	orig := newClient
	defer func() { newClient = orig }()
	posts := 0
	newClient = func() *client {
		c := orig()
		c.Transport = transport(func(r *http.Request) (*http.Response, error) {
			b := "<input id='execution' value='x'><input id='pwdEncryptSalt' value='1234567890123456'>"
			code := 200
			if r.Method == "POST" {
				posts++
				code = 401
				b = "<div id='showErrorTip'>账号已锁定</div>"
			} else if strings.Contains(r.URL.Path, "checkNeedCaptcha") {
				b = "{\"isNeed\":false}"
			}
			return &http.Response{StatusCode: code, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(b))}, nil
		})
		return c
	}
	a := &Account{User: "10001", Pass: "fixture"}
	st, msg := run(a, false, nil)
	if st != "auth" || !a.Block || msg != locked.Error() {
		t.Fatal(st, msg)
	}
	run(a, false, nil)
	if posts != 1 {
		t.Fatal("unexpected retry")
	}
}
