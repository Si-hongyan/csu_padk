package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const ca = "https://ca.csu.edu.cn/authserver/"
const origin = "https://zhxg.csu.edu.cn"
const loginURL = ca + "login?service=https%3A%2F%2Fzhxg.csu.edu.cn%2Ffdcwonsun%2Fcaslogin_h5.jsp"

var network = errors.New("学校服务暂时无法访问")
var auth = errors.New("登录已失效，请重新验证")
var manual = errors.New("需要人工验证码，请打开账号设置重新验证")
var invalid = errors.New("学校未确认登录，请到统一身份认证页面核实")
var denied = errors.New("学校拒绝本次登录（HTTP 401），未提供明确原因，请先在学校门户核实")
var forbidden = errors.New("学校拒绝访问登录服务（HTTP 403），请在学校门户核实")
var locked = errors.New("学校提示账号锁定或访问被冻结，请先在学校门户处理")
var badLogin = errors.New("学校提示账号或密码错误，请在学校门户核实")
var inactive = errors.New("学校提示账号未激活，请先在学校门户处理")
var uncertain = errors.New("登录请求未获确认，已停止自动登录，请手动检查")
var expiredForm = errors.New("登录表单已过期，请重新验证")
var rejectedCode = errors.New("学校提示验证码无效，请清空验证码后重新获取")

var exchangeFailure = errors.New("统一认证已通过，但智慧学工未签发会话")

func callbackField(value string) string {
	// Same encoding as quote(quote(value), safe="") in the Python client.
	first := strings.ReplaceAll(strings.ReplaceAll(url.QueryEscape(value), "+", "%20"), "%2F", "/")
	return url.QueryEscape(first)
}
func loginFailure(err error) bool {
	if errors.Is(err, exchangeFailure) {
		return true
	}
	switch err {
	case invalid, manual, auth, denied, forbidden, locked, badLogin, inactive, uncertain, expiredForm, rejectedCode:
		return true
	}
	return false
}

var errorTag = regexp.MustCompile("(?is)<[a-z][^>]*\\bid\\s*=\\s*[\"']showErrorTip[\"'][^>]*>(.*?)</(?:div|p|span|label|li|strong|em|small|font)>")
var formTag = regexp.MustCompile("(?is)<form\\b[^>]*>.*?</form>")
var passwordForm = regexp.MustCompile("(?i)(?:id\\s*=\\s*[\"']pwdFromId[\"']|name\\s*=\\s*[\"']password[\"'])")

func loginFields(page string) (string, string) {
	forms := formTag.FindAllString(page, -1)
	if len(forms) > 0 {
		page = ""
		for _, f := range forms {
			if passwordForm.MatchString(f) {
				page = f
				break
			}
		}
	}
	return field(page, "execution"), field(page, "pwdEncryptSalt")
}

// Map only recognized school errors. Never pass the response or a reflected identifier to logs.
func loginMessage(body string, code int) error {
	if strings.Contains(body, "IP冻结") || strings.Contains(body, "已被冻结") {
		return locked
	}
	if m := errorTag.FindStringSubmatch(body); len(m) > 1 {
		tip := strings.TrimSpace(html.UnescapeString(regexp.MustCompile("<[^>]*>").ReplaceAllString(m[1], "")))
		switch {
		case strings.Contains(tip, "锁定") || strings.Contains(tip, "冻结"):
			return locked
		case strings.Contains(tip, "未激活"):
			return inactive
		case strings.Contains(tip, "验证码"):
			return rejectedCode
		case strings.Contains(tip, "密码错误") || strings.Contains(tip, "密码有误") || strings.Contains(tip, "用户名或密码错"):
			return badLogin
		case strings.Contains(tip, "会话失效") || strings.Contains(tip, "会话已失效"):
			return expiredForm
		}
	}
	switch code {
	case 401:
		return denied
	case 403:
		return forbidden
	}
	return nil
}

func random(n int) string { p := make([]byte, n); rand.Read(p); return hex.EncodeToString(p) }
func pad(p []byte, n int) []byte {
	k := n - len(p)%n
	return append(p, bytes.Repeat([]byte{byte(k)}, k)...)
}

// Match the CAS password form's printable random prefix and IV.
const casAlphabet = "ABCDEFGHJKMNPQRSTWXYZabcdefhijkmnprstwxyz2345678"

func casRandom(n int) string {
	out := make([]byte, 0, n)
	var b [96]byte
	for len(out) < n {
		rand.Read(b[:])
		for _, x := range b {
			if int(x) >= 256-256%len(casAlphabet) {
				continue
			}
			out = append(out, casAlphabet[int(x)%len(casAlphabet)])
			if len(out) == n {
				break
			}
		}
	}
	return string(out)
}
func encPassword(salt, pass string) (string, error) {
	return casPayload(salt, pass, casRandom(64), casRandom(16))
}
func casPayload(salt, pass, prefix, iv string) (string, error) {
	b, e := aes.NewCipher([]byte(strings.TrimSpace(salt)))
	if e != nil || len(prefix) != 64 || len(iv) != aes.BlockSize {
		return "", auth
	}
	raw := pad([]byte(prefix+pass), aes.BlockSize)
	cipher.NewCBCEncrypter(b, []byte(iv)).CryptBlocks(raw, raw)
	return base64.StdEncoding.EncodeToString(raw), nil
}
func encrypted(k string, v any) (string, error) {
	if len(k) < 8 {
		return "", auth
	}
	d, e := des.NewCipher([]byte(k[:8]))
	if e != nil {
		return "", auth
	}
	b, e := json.Marshal(v)
	if e != nil {
		return "", network
	}
	p := pad(b, 8)
	for i := 0; i < len(p); i += 8 {
		d.Encrypt(p[i:i+8], p[i:i+8])
	}
	return hex.EncodeToString(p), nil
}

type obj = map[string]any
type client struct {
	*http.Client
	exec, salt, user string
	expires          time.Time
}

var pending *client
var challenge string
var newClient = func() *client {
	j, _ := cookiejar.New(nil)
	return &client{Client: &http.Client{Jar: j, Timeout: 18 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 0 && via[0].Header.Get("token") != "" {
			return http.ErrUseLastResponse
		}
		if len(via) > 7 || r.URL.Scheme != "https" || (r.URL.Host != "zhxg.csu.edu.cn" && r.URL.Host != "ca.csu.edu.cn") || r.Method != "GET" {
			return http.ErrUseLastResponse
		}
		return nil
	}}}
}

func (c *client) request(path, body, typ, token string) (string, string, error) {
	m := "GET"
	if body != "" {
		m = "POST"
	}
	r, e := http.NewRequest(m, path, strings.NewReader(body))
	if e != nil {
		return "", "", network
	}
	if typ != "" {
		r.Header.Set("Content-Type", typ)
	}
	if path == loginURL && m == "POST" {
		r.Header.Set("Origin", "https://ca.csu.edu.cn")
		r.Header.Set("Referer", loginURL)
	}
	if strings.HasPrefix(path, origin) {
		r.Header.Set("deviceType", "4")
	}
	if token != "" {
		r.Header.Set("token", token)
		r.Header.Set("Authorization", token)
		r.Header.Set("AppCode", "znzhxgpt")
	}
	resp, e := c.Do(r)
	if e != nil {
		return "", "", network
	}
	defer resp.Body.Close()
	if path == loginURL && strings.HasPrefix(resp.Request.URL.String(), ca+"login") {
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return "", "", network
		}
		if err = loginMessage(string(b), resp.StatusCode); err != nil {
			return "", "", err
		}
		if resp.StatusCode != 200 {
			return "", "", network
		}
		return string(b), resp.Request.URL.String(), nil
	}
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		return "", "", auth
	}
	if resp.StatusCode != 200 {
		return "", "", network
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if e != nil {
		return "", "", network
	}
	return string(b), resp.Request.URL.String(), nil
}
func field(p, n string) string {
	for _, i := range regexp.MustCompile("(?i)<input[^>]*>").FindAllString(p, -1) {
		if regexp.MustCompile("(?i)(id|name)\\s*=\\s*['\"]" + n + "['\"]").MatchString(i) {
			v := regexp.MustCompile("(?i)value\\s*=\\s*['\"]([^'\"]+)").FindStringSubmatch(i)
			if len(v) > 1 {
				return html.UnescapeString(v[1])
			}
		}
	}
	return ""
}
func (a *Account) login(answer string, interactive bool) error {
	var page, dest string
	var e error
	c := newClient()
	if answer != "" {
		if pending == nil || pending.user != a.User || time.Now().After(pending.expires) {
			return errors.New("验证码已过期，请留空重新获取")
		}
		c = pending
		pending = nil
		dest = loginURL
	} else {
		page, dest, e = c.request(loginURL, "", "", "")
		if e != nil {
			return e
		}
		if strings.HasPrefix(dest, ca+"login") {
			c.exec, c.salt = loginFields(page)
			if c.exec == "" || c.salt == "" {
				return auth
			}
			b, _, err := c.request(ca+"checkNeedCaptcha.htl?username="+a.User+fmt.Sprint("&_=", time.Now().UnixMilli()), "", "", "")
			var check struct{ IsNeed *bool }
			if err != nil || json.Unmarshal([]byte(b), &check) != nil || check.IsNeed == nil {
				return network
			}
			if *check.IsNeed {
				if !interactive {
					return manual
				}
				img, _, err := c.request(ca+"getCaptcha.htl?"+fmt.Sprint(time.Now().UnixMilli()), "", "", "")
				if err != nil || !strings.HasPrefix(http.DetectContentType([]byte(img)), "image/") {
					return manual
				}
				c.user = a.User
				c.expires = time.Now().Add(3 * time.Minute)
				pending = c
				challenge = "data:" + http.DetectContentType([]byte(img)) + ";base64," + base64.StdEncoding.EncodeToString([]byte(img))
				return manual
			}
		}
	}
	if strings.HasPrefix(dest, ca+"login") {
		pw, err := encPassword(c.salt, a.Pass)
		if err != nil {
			return err
		}
		form := url.Values{"username": {a.User}, "password": {pw}, "captcha": {answer}, "execution": {c.exec}, "_eventId": {"submit"}, "cllt": {"userNameLogin"}, "dllt": {"generalLogin"}, "lt": {""}, "rememberMe": {"true"}}
		page, dest, e = c.request(loginURL, form.Encode(), "application/x-www-form-urlencoded", "")
		if e != nil {
			if e == network {
				return uncertain
			}
			return e
		}
	}
	if !strings.HasPrefix(dest, origin+"/fdcwonsun/caslogin_h5.jsp") {
		return invalid
	}
	get := func(name string) string {
		m := regexp.MustCompile("var\\s+" + name + "\\s*=\\s*['\"]([^'\"]*)").FindStringSubmatch(page)
		if len(m) < 2 {
			return ""
		}
		return callbackField(m[1])
	}
	k := random(8)
	if get("uid") == "" {
		return invalid
	}
	payload, _ := json.Marshal(obj{"tyrzpt": "1", "channeld": "1", "yhzh": get("uid"), "lzc": get("lzc"), "caasual": k})
	out, _, e := c.request(origin+"/znzhxgpt/basesys/rbac-yh/login-other", string(payload), "application/json; charset=utf-8", "")
	if e != nil {
		return e
	}
	var res struct {
		Code any
		Data struct{ Token string }
	}
	if json.Unmarshal([]byte(out), &res) != nil || res.Data.Token == "" {
		code := fmt.Sprint(res.Code)
		if regexp.MustCompile("^[0-9]{1,6}$").MatchString(code) {
			return fmt.Errorf("%w（业务码 %s）", exchangeFailure, code)
		}
		return exchangeFailure
	}
	a.Key = k
	a.Token = res.Data.Token
	a.Block = false
	return nil
}

type result struct {
	Code         any
	Data         json.RawMessage
	Message, Msg string
}

var api = func(a *Account, method string, p obj) (obj, error) {
	body, e := encrypted(a.Key, p)
	if e != nil {
		return nil, e
	}
	s, u, e := newClient().request(origin+"/znzhxgpt/qxj/qxj-padkglxx/"+method, body, "application/json; charset=utf-8", a.Token)
	if e != nil {
		return nil, e
	}
	if !strings.HasPrefix(u, origin+"/znzhxgpt/") {
		return nil, auth
	}
	var r result
	if json.Unmarshal([]byte(s), &r) != nil {
		return nil, network
	}
	switch fmt.Sprint(r.Code) {
	case "203":
		if strings.Contains(r.Message+r.Msg, "未登录") || strings.Contains(r.Message+r.Msg, "未登陆") {
			return nil, auth
		}
		return nil, network
	case "401", "403":
		return nil, auth
	case "331":
		return obj{}, nil
	case "200":
	default:
		return nil, network
	}
	var data obj
	json.Unmarshal(r.Data, &data)
	return data, nil
}

func yes(v any) bool { return v == true || v == float64(1) || v == "1" }
func serverMS(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case string:
		if i, e := strconv.ParseInt(n, 10, 64); e == nil {
			return i
		}
	}
	return 0
}
func statusTicket(a *Account) (string, string, string, int64, error) {
	if a.Block {
		return "", "", "", 0, auth
	}
	if a.Token == "" {
		return "", "", "", 0, auth
	}
	d, e := api(a, "queryKqDkbc", obj{"paramsData": obj{"dklb": a.Kind}})
	if e != nil {
		return "", "", "", 0, e
	}
	nonce, _ := d["dkNonce"].(string)
	fw := serverMS(d["fwqsj"])
	if yes(d["sfmdk"]) {
		return "free", "", nonce, fw, nil
	}
	if yes(d["sfydk"]) {
		return "done", "", nonce, fw, nil
	}
	v := d["sfydk"]
	id := fmt.Sprint(d["dkbc"])
	if (v == false || v == float64(0) || v == "0") && yes(d["kdk"]) && id != "" && id != "<nil>" {
		return "ready", id, nonce, fw, nil
	}
	return "wait", "", nonce, fw, nil
}
func status(a *Account) (string, string, error) {
	st, id, _, _, e := statusTicket(a)
	return st, id, e
}

var gps = locate
var labels = map[string]string{"free": "今日免打卡", "done": "校方已确认打卡", "wait": "暂无可用班次", "ready": "当前可以打卡", "pending": "提交待确认，仅回查，不重复提交", "unknown": "尚未查询"}

func run(a *Account, submit bool, save func() error) (string, string) {
	st, id, nonce, fw, e := statusTicket(a)
	if e == auth && !a.Block {
		e = a.login("", false)
		if e == nil {
			st, id, nonce, fw, e = statusTicket(a)
		}
	}
	if e != nil {
		if loginFailure(e) {
			a.Block = true
			return "auth", e.Error()
		}
		return "network", e.Error()
	}
	if st == "done" || st == "free" {
		return st, labels[st]
	}
	if a.Sent == today() {
		return "pending", labels["pending"]
	}
	if !submit || st != "ready" {
		return st, labels[st]
	}
	x, y, e := gps()
	if e != nil {
		return "location", e.Error()
	}
	d, e := api(a, "jcqqwzsjsfndk", obj{"paramsData": obj{"jd": x, "wd": y, "dklb": a.Kind}})
	if e != nil {
		return "network", "位置校验请求失败，未提交"
	}
	name, _ := d["yxMc"].(string)
	if !yes(d["canDk"]) || name == "" {
		return "location", "当前位置未通过校方校验，未提交"
	}
	a.Place = name
	a.Sent = today()
	if save() != nil {
		a.Sent = ""
		return "error", "无法记录提交状态，已停止"
	}
	dwsj := fw
	if dwsj <= 0 {
		dwsj = time.Now().UnixMilli()
	}
	api(a, "xspadk", obj{"jd": x, "wd": y, "dkbc": id, "dkdz": name, "dksf": "湖南省", "dkcs": "长沙市", "dkNonce": nonce, "accuracy": 10, "dwsj": dwsj, "dwly": "navigator", "wxCode": ""})
	st, _, _, _, e = statusTicket(a)
	if e == nil && (st == "done" || st == "free") {
		return st, labels[st]
	}
	return "pending", labels["pending"]
}
