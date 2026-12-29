package main

import (
	"errors"
	"os"
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"
)

var user32 = syscall.NewLazyDLL("user32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")
var retain, quit atomic.Bool
var window uintptr

type point struct{ X, Y int32 }
type msg struct {
	H     uintptr
	M     uint32
	W, L  uintptr
	T     uint32
	P     point
	Extra uint32
}
type trayData struct {
	Size                uint32
	H                   uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	Padding             [704]byte
}

func startTray(link string, ready chan bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h, _, _ := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(ptr("STATIC"))), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	if h == 0 {
		ready <- false
		return
	}
	window = h
	inst, _, _ := kernel.NewProc("GetModuleHandleW").Call(0)
	icon, _, _ := user32.NewProc("LoadIconW").Call(inst, 1)
	if icon == 0 {
		icon, _, _ = user32.NewProc("LoadIconW").Call(0, 32512)
	}
	var old uintptr
	const callback = 0x8051
	proc := syscall.NewCallback(func(hwnd, m, w, l uintptr) uintptr {
		if m == callback {
			switch l {
			case 0x202:
				go openBrowser(link)
			case 0x205:
				var pt point
				user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pt)))
				menu, _, _ := user32.NewProc("CreatePopupMenu").Call()
				for i, label := range []string{"打开校园打卡", "查看记录", "退出界面，保留定时任务"} {
					user32.NewProc("AppendMenuW").Call(menu, 0, uintptr(i+1), uintptr(unsafe.Pointer(ptr(label))))
				}
				user32.NewProc("SetForegroundWindow").Call(hwnd)
				choice, _, _ := user32.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
				user32.NewProc("DestroyMenu").Call(menu)
				switch choice {
				case 1:
					go openBrowser(link)
				case 2:
					go openBrowser(link + "&logs")
				case 3:
					quit.Store(true)
				}
			}
			return 0
		}
		if m == 0x8052 {
			user32.NewProc("PostQuitMessage").Call(0)
			return 0
		}
		res, _, _ := user32.NewProc("CallWindowProcW").Call(old, hwnd, m, w, l)
		return res
	})
	old, _, _ = user32.NewProc("SetWindowLongPtrW").Call(h, ^uintptr(3), proc)
	if old == 0 {
		ready <- false
		return
	}
	t := trayData{Size: 976, H: h, ID: 1, Flags: 7, Callback: callback, Icon: icon}
	copy(t.Tip[:], syscall.StringToUTF16("校园打卡"))
	call := func(op uintptr) bool {
		r, _, _ := shell.NewProc("Shell_NotifyIconW").Call(op, uintptr(unsafe.Pointer(&t)))
		return r != 0
	}
	if !call(0) {
		ready <- false
		return
	}
	ready <- true
	var message msg
	for {
		r, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&message)))
	}
	call(2)
	user32.NewProc("DestroyWindow").Call(h)
}
func startup(enable bool) error {
	exe, _ := os.Executable()
	if !enable {
		exe = ""
	}
	_, e := ps(`$key=[Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Software\Microsoft\Windows\CurrentVersion\Run',$true)
try{
 if($env:CAMP_PATH){$key.SetValue('CSU-Campus-Desktop-V3','"'+$env:CAMP_PATH+'" --startup')}
 else{$key.DeleteValue('CSU-Campus-Desktop-V3',$false)}
}finally{$key.Dispose()}`, "CAMP_PATH="+exe)
	if e != nil {
		return errors.New("无法更新 Windows 启动项")
	}
	return nil
}
