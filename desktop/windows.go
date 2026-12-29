package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var kernel = syscall.NewLazyDLL("kernel32.dll")

func ptr(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
func alert(s string) {
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(ptr(s))), uintptr(unsafe.Pointer(ptr("校园打卡"))), 64)
}

type blob struct {
	N uint32
	P *byte
}

func protect(b []byte, decrypt bool) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("空数据")
	}
	name := "CryptProtectData"
	if decrypt {
		name = "CryptUnprotectData"
	}
	in := blob{uint32(len(b)), &b[0]}
	var out blob
	r, _, err := syscall.NewLazyDLL("crypt32.dll").NewProc(name).Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer kernel.NewProc("LocalFree").Call(uintptr(unsafe.Pointer(out.P)))
	return bytes.Clone(unsafe.Slice(out.P, out.N)), nil
}
func lock(n string) (func(), error) {
	h, e := syscall.CreateFile(ptr(filepath.Join(home, n)), syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	return func() { syscall.CloseHandle(h) }, e
}
func ps(script string, env ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", "$ErrorActionPreference='Stop'; [Console]::OutputEncoding=[Text.UTF8Encoding]::new($false);"+script)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	c.Env = append(os.Environ(), env...)
	b, e := c.Output()
	return strings.TrimSpace(string(b)), e
}

const scheduler = `
$s=New-Object -ComObject Schedule.Service
$s.Connect()
$f=$s.GetFolder('\')
$id=[Security.Principal.WindowsIdentity]::GetCurrent().User
$name='CSU-Desktop-V3-'+$id.Value
if(!$env:CAMP_SLOTS){
 if($f.GetTasks(1) | Where-Object Name -eq $name){$f.DeleteTask($name,0)}
 return
}
$t=$s.NewTask(0)
$t.Settings.StartWhenAvailable=$true
$t.Settings.DisallowStartIfOnBatteries=$false
$t.Settings.StopIfGoingOnBatteries=$false
$t.Settings.WakeToRun=($env:CAMP_WAKE -eq 'true')
$t.Settings.ExecutionTimeLimit='PT15M'
$t.Settings.MultipleInstances=1
$t.Principal.UserId=$id.Value
$t.Principal.LogonType=3
foreach($at in ($env:CAMP_SLOTS -split ',')){
 $tr=$t.Triggers.Create(2)
 $tr.DaysInterval=1
 $tr.StartBoundary=(Get-Date -Format 'yyyy-MM-dd')+'T'+$at+':00'
}
$a=$t.Actions.Create(0)
$a.Path=$env:CAMP_EXE
$a.Arguments='--tick'
if($env:CAMP_CHECK -eq 'yes'){ $t.XmlText;return }
$null=$f.RegisterTaskDefinition($name,$t,6,$id.Value,$null,3)
`

func schedule(d *Data) error {
	exe, _ := os.Executable()
	_, e := ps(scheduler, "CAMP_SLOTS="+slots(d), "CAMP_EXE="+exe, fmt.Sprint("CAMP_WAKE=", d.Wake), "CAMP_CHECK=no")
	if e != nil {
		return errors.New("Windows 任务计划更新失败，请检查任务计划服务和权限")
	}
	return nil
}
func locate() (float64, float64, error) {
	s, e := ps(`
Add-Type -AssemblyName System.Device
$w=New-Object System.Device.Location.GeoCoordinateWatcher High
try{
 if(!$w.TryStart($true,[TimeSpan]::FromSeconds(15))){throw 'no service'}
 for($i=0;$i -lt 20;$i++){
  $p=$w.Position
  if(!$p.Location.IsUnknown -and $p.Location.HorizontalAccuracy -le 150 -and $p.Timestamp -gt [DateTimeOffset]::Now.AddMinutes(-2)){
   @($p.Location.Longitude,$p.Location.Latitude)|ConvertTo-Json -Compress
   return
  }
  Start-Sleep -Milliseconds 400
 }
 throw 'no fix'
}finally{$w.Dispose()}`)
	var xy []float64
	if e != nil || json.Unmarshal([]byte(s), &xy) != nil || len(xy) != 2 || xy[0] == 0 || xy[1] == 0 {
		return 0, 0, errors.New("无法获得近期精确位置，请检查 Windows 定位权限或使用校方页面")
	}
	return xy[0], xy[1], nil
}
func notice(msg string) error {
	_, e := ps(`Add-Type -AssemblyName System.Windows.Forms
$n=New-Object Windows.Forms.NotifyIcon
$n.Icon=[Drawing.SystemIcons]::Information
$n.Visible=$true
$n.ShowBalloonTip(5000,'校园打卡',$env:CAMP_MSG,[Windows.Forms.ToolTipIcon]::Info)
Start-Sleep -Seconds 5
$n.Dispose()`, "CAMP_MSG="+msg)
	return e
}
