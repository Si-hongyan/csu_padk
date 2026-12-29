package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

var home string
var zone = time.FixedZone("CST", 28800)

func now() time.Time { return time.Now().In(zone) }
func today() string  { return now().Format("2006-01-02") }

type View struct {
	ID, Mask, Kind, LX, At, Until, State, Message, Last, Place string
	Auto, Block                                                bool
}
type Account struct {
	View
	User, Pass, Token, Key, Sent, Attempt string
	Location                              *Coord
}
type Event struct{ ID, Mask, Stamp, State, Message string }
type Prefs struct {
	Mode, Theme                  string
	Desktop, Wake, Tray, Startup bool
}
type Data struct {
	Prefs
	Accounts         []Account
	History          []Event
	Learned          map[string]Coord
	SendKey, Warning string
}
type Request struct {
	Prefs
	Op, ID, User, Pass, Kind, At, Until, Answer, Key string
	Auto, Forget                                     bool
}

func filepathDB() string { return filepath.Join(home, "campus.dat") }
func load() (*Data, error) {
	d := &Data{Prefs: Prefs{Mode: "errors", Theme: "auto", Desktop: true}}
	b, e := os.ReadFile(filepathDB())
	if os.IsNotExist(e) {
		return d, nil
	}
	b, e = protect(b, true)
	if e != nil || json.Unmarshal(b, d) != nil {
		return nil, errors.New("本地数据不可读，请使用原 Windows 账户打开，未覆盖原文件")
	}
	return d, nil
}
func (d *Data) save() error {
	b, e := json.Marshal(d)
	if e != nil {
		return e
	}
	b, e = protect(b, false)
	if e != nil {
		return errors.New("Windows 凭据保护失败")
	}
	f := filepathDB()
	if os.WriteFile(f+".new", b, 0600) != nil || os.Rename(f+".new", f) != nil {
		return errors.New("无法保存，请检查磁盘空间")
	}
	return nil
}
func (d *Data) view() obj {
	list := []View{}
	for _, a := range d.Accounts {
		list = append(list, a.View)
	}
	return obj{"Accounts": list, "History": d.History, "Prefs": d.Prefs, "HasKey": d.SendKey != "", "Date": today(), "Warning": d.Warning}
}
func minutes(s string) int { var h, m int; fmt.Sscanf(s, "%d:%d", &h, &m); return h*60 + m }
func slots(d *Data) string {
	seen := map[string]bool{}
	var times []string
	for _, a := range d.Accounts {
		if !a.Auto || a.Until != "" && a.Until < today() {
			continue
		}
		for _, delta := range []int{0, 5, 15} {
			v := minutes(a.At) + delta
			s := fmt.Sprintf("%02d:%02d", v/60, v%60)
			if !seen[s] {
				times = append(times, s)
				seen[s] = true
			}
		}
	}
	sort.Strings(times)
	return strings.Join(times, ",")
}
func (d *Data) record(a *Account, st, msg string) {
	a.State = st
	a.Message = msg
	a.Last = now().Format("2006-01-02 15:04:05")
	d.History = append([]Event{{a.ID, a.Mask, a.Last, st, msg}}, d.History...)
	if len(d.History) > 600 {
		d.History = d.History[:600]
	}
}
func push(key, msg string) error {
	if !regexp.MustCompile("^SCT[A-Za-z0-9_-]{12,180}$").MatchString(key) {
		return errors.New("请先配置有效的 Server酱 SendKey")
	}
	c := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, e := c.PostForm("https://sctapi.ftqq.com/"+key+".send", url.Values{"title": {"校园打卡"}, "desp": {msg}})
	if e == nil {
		defer r.Body.Close()
		var out struct{ Code *int }
		if r.StatusCode == 200 && json.NewDecoder(r.Body).Decode(&out) == nil && out.Code != nil && *out.Code == 0 {
			return nil
		}
	}
	return errors.New("微信请求未确认，请检查 SendKey 和网络")
}
func (d *Data) attempt(a *Account, submit bool) error {
	st, msg := d.run(a, submit, d.save)
	d.record(a, st, msg)
	return d.save()
}
func due(a Account, t time.Time) string {
	day := t.Format("2006-01-02")
	if !a.Auto || a.Until != "" && day > a.Until || a.Block {
		return ""
	}
	if strings.HasPrefix(a.Last, day) && (a.State == "done" || a.State == "free") {
		return ""
	}
	delay := t.Hour()*60 + t.Minute() - minutes(a.At)
	if delay < 0 {
		return ""
	}
	slot := 0
	if delay >= 15 {
		slot = 15
	} else if delay >= 5 {
		slot = 5
	}
	tag := fmt.Sprint(day, "/", a.At, "/", slot)
	if tag == a.Attempt {
		return ""
	}
	return tag
}
func (d *Data) tick() error {
	for i := range d.Accounts {
		a := &d.Accounts[i]
		tag := due(*a, now())
		if tag == "" {
			continue
		}
		a.Attempt = tag
		if e := d.attempt(a, true); e != nil {
			return e
		}
		if d.Mode == "off" || d.Mode == "errors" && (a.State == "done" || a.State == "free") {
			continue
		}
		msg := a.Mask + " · " + a.Message
		if d.SendKey != "" {
			if e := push(d.SendKey, msg); e != nil {
				d.Warning = e.Error()
				d.save()
			}
		}
		if d.Desktop {
			notice(msg)
		}
	}
	return nil
}

var setTask = schedule

func (d *Data) apply(r Request) error {
	var a *Account
	idx := -1
	for i := range d.Accounts {
		if d.Accounts[i].ID == r.ID {
			idx = i
			a = &d.Accounts[i]
		}
	}
	prev := *d
	prev.Accounts = append([]Account{}, d.Accounts...)
	syncTask := false
	switch r.Op {
	case "list":
		return nil
	case "test":
		return push(d.SendKey, "来自 Windows 版的测试通知")
	case "clear":
		if e := setTask(&Data{}); e != nil {
			return e
		}
		if d.Startup {
			if e := startup(false); e != nil {
				return e
			}
		}
		pending = nil
		*d = Data{Prefs: Prefs{Mode: "errors", Theme: "auto", Desktop: true}}
		for _, path := range []string{filepathDB() + ".new", filepathDB()} {
			if e := os.Remove(path); e != nil && !os.IsNotExist(e) {
				return errors.New("数据删除失败")
			}
		}
		return nil
	case "settings":
		if !regexp.MustCompile("^(all|off|errors)$").MatchString(r.Mode) || !regexp.MustCompile("^(auto|light|dark)$").MatchString(r.Theme) {
			return errors.New("设置无效")
		}
		if r.Forget {
			d.SendKey = ""
		} else if r.Key != "" {
			if !regexp.MustCompile("^SCT[A-Za-z0-9_-]{12,180}$").MatchString(r.Key) {
				return errors.New("SendKey 格式不正确")
			}
			d.SendKey = r.Key
		}
		syncTask = slots(d) != ""
		d.Prefs = r.Prefs
		d.Warning = ""
	case "save":
		if !regexp.MustCompile("^([01][0-9]|2[0-3]):[0-5][0-9]$").MatchString(r.At) || r.At > "23:44" {
			return errors.New("执行时间需在 00:00 至 23:44 之间")
		}
		if r.Until != "" {
			if _, e := time.Parse("2006-01-02", r.Until); e != nil || r.Auto && r.Until < today() {
				return errors.New("请检查截止日期")
			}
		}
		if r.Kind != "" && r.Kind != "PA" && r.Kind != "LX" {
			return errors.New("考勤类型无效")
		}
		fresh := r.ID == ""
		if fresh {
			if len(d.Accounts) >= 9 {
				return errors.New("最多添加 9 个账号")
			}
			if !regexp.MustCompile("^[0-9]{5,20}$").MatchString(r.User) || r.Pass == "" {
				return errors.New("请输入学号和校园密码")
			}
			for _, other := range d.Accounts {
				if other.User == r.User {
					return errors.New("账号已存在")
				}
			}
			a = &Account{User: r.User}
			a.ID = random(8)
			a.Mask = "尾号 " + r.User[len(r.User)-4:]
			a.Kind = r.Kind
			if a.Kind == "" {
				a.Kind = "PA"
			}
		} else if a == nil {
			return errors.New("账号不存在")
		}
		if a.At != r.At {
			a.Attempt = ""
		}
		a.At = r.At
		a.Until = r.Until
		a.Auto = r.Auto
		if fresh || r.Pass != "" || a.Block || r.Answer != "" {
			if r.Pass != "" {
				a.Pass = r.Pass
			}
			if e := a.login(r.Answer, true); e != nil {
				return e
			}
			st, _, e := status(a)
			if e != nil {
				return e
			}
			d.record(a, st, labels[st])
		}
		if fresh {
			d.Accounts = append(d.Accounts, *a)
		}
		syncTask = r.Auto || !fresh && prev.Accounts[idx].Auto
	case "delete", "query", "submit", "toggle":
		if a == nil {
			return errors.New("请选择账号")
		}
		switch r.Op {
		case "delete":
			syncTask = a.Auto
			d.Accounts = append(d.Accounts[:idx], d.Accounts[idx+1:]...)
			var keep []Event
			for _, h := range d.History {
				if h.ID != r.ID {
					keep = append(keep, h)
				}
			}
			d.History = keep
		case "toggle":
			if r.Auto && (a.Block || a.Until != "" && a.Until < today()) {
				return errors.New("请先更新登录或截止日期")
			}
			a.Auto = r.Auto
			syncTask = true
		default:
			return d.attempt(a, r.Op == "submit")
		}
	default:
		return errors.New("操作无效")
	}
	if syncTask {
		_, offset := time.Now().Zone()
		if slots(d) != "" && offset != 28800 {
			return errors.New("自动计划需要 Windows 时区为 UTC+8")
		}
		if e := setTask(d); e != nil {
			return e
		}
	}
	if d.Startup != prev.Startup || r.Op == "settings" && d.Startup {
		if e := startup(d.Startup); e != nil {
			if syncTask {
				setTask(&prev)
			}
			return e
		}
	}
	e := d.save()
	if e != nil && d.Startup != prev.Startup {
		startup(prev.Startup)
	}
	if e != nil && syncTask {
		setTask(&prev)
	}
	return e
}
