package main

import (
	"errors"
	"testing"
	"time"
	"unsafe"
)

func TestTray(t *testing.T) {
	if unsafe.Sizeof(trayData{}) < 976 {
		t.Fatal("invalid tray layout")
	}
	ready := make(chan bool, 1)
	done := make(chan bool, 1)
	go func() { startTray("about:blank", ready); done <- true }()
	if !<-ready {
		t.Fatal("tray initialization")
	}
	user32.NewProc("PostMessageW").Call(window, 0x8052, 0, 0)
	select {
	case <-done:
	case <-time.After(4 * time.Second):
		t.Fatal("tray shutdown")
	}
}
func TestManage(t *testing.T) {
	home = t.TempDir()
	d, _ := load()
	old := setTask
	defer func() { setTask = old }()
	var scheduled string
	setTask = func(d *Data) error { scheduled = slots(d); return nil }
	d.Accounts = []Account{{View: View{ID: "abc", At: "20:00", Kind: "PA"}, Pass: "private", User: "10001"}}
	if e := d.save(); e != nil {
		t.Fatal(e)
	}
	e := d.apply(Request{Op: "save", ID: "abc", At: "21:00", Kind: "PA"})
	if e != nil {
		t.Fatal(e)
	}
	if _, offset := time.Now().Zone(); offset == 28800 {
		if e = d.apply(Request{Op: "toggle", ID: "abc", Auto: true}); e != nil || scheduled != "21:00,21:05,21:15" {
			t.Fatal("plan", e)
		}
		setTask = func(d *Data) error { return errors.New("test failure") }
		if d.apply(Request{Op: "delete", ID: "abc"}) == nil {
			t.Fatal("task error not returned")
		}
		d, e = load()
		if e != nil || len(d.Accounts) != 1 {
			t.Fatal("rolled back", e)
		}
		setTask = func(d *Data) error { return nil }
	}
	if e = d.apply(Request{Op: "clear"}); e != nil {
		t.Fatal(e)
	}
	if d, e = load(); e != nil || len(d.Accounts) != 0 {
		t.Fatal("clear", e)
	}
}
func TestSessionLock(t *testing.T) {
	home = t.TempDir()
	release, e := lock("data.lock")
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	if _, e = lock("data.lock"); e == nil {
		t.Fatal("duplicate")
	}
}
