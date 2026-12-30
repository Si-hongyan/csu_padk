# csu_padk

中南大学智慧学工「平安打卡」自动打卡的开源实现，包含 **Windows 桌面端** 和 **Padavan 路由器端** 两个独立运行的程序。

> **非官方项目**：与中南大学无关。学校可能随时调整接口、增加验证码或风控策略；使用本项目造成的一切后果由使用者自行承担。
>
> 本项目仅用于本人或已获得明确授权的账号，在本人真实符合学校考勤规则的前提下减少重复操作。请勿在不符合规则时使用。

![Windows 桌面端界面（离线示例数据）](docs/desktop.png)

## 功能概览

### Windows 桌面端（`desktop/`）

- Windows x64 单文件 EXE，Go 标准库编写，无第三方 Go 模块。
- 本软件可以不常驻桌面，定时自动启动
- 本机回环地址提供管理界面，优先使用 Edge 独立应用窗口，也可使用默认浏览器。
- 支持学号/密码登录、图形验证码处理、业务令牌复用、失效重登。
- 支持普通 `PA`、留校 `LX` 和 `lx=3` 其他类型，自动读取学校返回的考勤类型并在 PA/LX 班次间切换。
- 使用 Windows 任务计划程序按北京时间调度，支持计划时刻及之后 5、15 分钟重试。
- 本地账号/会话数据使用当前 Windows 用户的 DPAPI 加密保存；支持本机通知和 Server酱推送。

详细使用、隐私说明和构建方法见 [`desktop/README.md`](desktop/README.md)。

### 路由器端（`router/`）

- 面向 Padavan / BusyBox 的 POSIX sh 实现，不需要在路由器上安装 Python、Node.js 或数据库。
- 支持 1–9 个账号槽位，账号串行执行，互不覆盖。
- 每账号独立的加密 vault（ECDSA P-256 签名 + AES-256-CBC/PBKDF2 加密）；可选用外部密钥存储目录。
- 支持普通 `PA`、留校 `LX`、其他 `lx=3` 类型；自动读取学校返回的班次类型并在需要时切换。
- 以 5 分钟为粒度轮询调度，当天已完成/免打卡会跳过；支持失败告警、每日汇总、逐账号通知和关闭通知。
- 只读查询不提交打卡；提交后立即回查，当天确认完成/免打卡后停止；当前定制版在结果未确认时会继续按轮询间隔查询并重试提交，请勿与其他设备并发调度同一账号。

详细依赖、部署、命令、安全模型和接口适配说明见 [`router/README.md`](router/README.md)。

## 仓库结构

```text
csu_padk/
├─ README.md                  本文件
├─ LICENSE                    MIT 许可证
├─ .gitignore                 构建产物、运行数据、密钥的忽略规则
├─ .gitattributes             统一文本换行与二进制识别
├─ docs/
│  └─ desktop.png             桌面端离线示例截图
├─ desktop/                   Windows 桌面端 Go 源码
│  ├─ main.go                 程序入口、本地 HTTP 服务
│  ├─ school.go               CAS 登录、学校接口、状态/班次识别、提交流程
│  ├─ location.go             
│  ├─ buildings.json          
│  ├─ data.go                 账号存储、操作分发、调度与通知
│  ├─ tray.go / windows.go    系统托盘、任务计划、DPAPI、Windows 通知
│  ├─ index.html              本地管理界面
│  ├─ *_test.go               Go 测试
│  ├─ go.mod
│  ├─ app.ico / app.rc / app_windows_amd64.syso / icon.ps1
│  ├─ README.md
│  └─ LICENSE
└─ router/                    路由器端 POSIX sh 源码
   ├─ v3                      主入口：加密存储、调度、通知、执行流程
   ├─ auth.sh                 CAS 登录、会话刷新、验证码判断
   ├─ dk.sh                   
   ├─ vault.sh                加密/验签、闪存保存、密钥目录
   ├─ geo.sh                  
   ├─ diag.sh                 固定格式诊断日志
   ├─ buildings.json          
   └─ README.md
```

## 下载与发布

**Releases** 页面进行下载；也可以直接按下面的方法从源码构建。

## 快速开始

### Windows 桌面端

环境要求：Windows x64、Go 1.23 或更高版本（实际构建使用 Go 1.27.5）、Windows PowerShell 5.1。构建桌面端不需要第三方 Go 模块。

```powershell
cd desktop
go test -count=1 -v .
go vet .
go build -trimpath -ldflags "-s -w -H=windowsgui" -o CSU-Desktop-V3.exe .
```

运行产生的账号数据保存于当前用户的 `%APPDATA%\CSU-Campus-Desktop-V3\campus.dat`，不会写入仓库目录。使用说明、功能限制、隐私和提醒规则见 [`desktop/README.md`](desktop/README.md)。

### 路由器端

环境要求：支持 Padavan 的 Linux 路由器，具备 POSIX sh、BusyBox（含 sh/awk/flock/httpd 可选）、curl、jq 1.6（需带 `sin`/`cos`/`atan2`/`sqrt` 数学函数）、OpenSSL 3（含 legacy provider）、`/sbin/mtd_storage.sh` 和 Cron。jq 在路由器端用于计算，若固件自带 jq 缺少数学函数，需要替换为带数学支持的版本。

部署目录约定为 `/etc/storage/csu_padk_router`，其中 `core/` 对应本仓库的 `router/` 目录。必须由管理员部署，设置目录权限为 `700`，脚本保持 LF 换行，不要把 `core/`、`private/` 或备份放到网页根目录。部署前先保留旧程序和定时任务备份。

```sh
# 以下命令在路由器上以管理员身份执行
cd /etc/storage/csu_padk_router

# 首次配置：示例字段，替换为授权账号的真实信息
printf '%s' '{"user":"<学号>","password":"<密码>","at":"20:30","until":""}' |
  sh core/v3 save 1
sh core/v3 resume 1
sh core/v3 cron-on

# 查看与排错
sh core/v3 list
sh core/v3 query 1
sh core/v3 diagnostics 1
```

若学校要求验证码或额外的风险验证，桌面端应按界面提示由本人完成验证；路由器端不会自动识别验证码，此时应暂停自动任务并在学校官方页面处理。完整命令和安全注意事项见 [`router/README.md`](router/README.md)。



## 隐私、安全与脱敏


- 路由器账号位置和凭据加密保存在 vault 中；`private/` 必须保持管理员专有 `700` 权限。
- 桌面端凭据由当前 Windows 用户的 DPAPI 保护；同一 Windows 用户权限下的其他程序仍可能访问数据。


## 已知限制

- 桌面端只支持 Windows x64；依赖任务计划程序，系统权限、时区（UTC+8）、电源设置会影响自动任务执行。
- 路由器端依赖具体 Padavan 固件提供的 BusyBox、OpenSSL、jq、flock、Cron 和 `/sbin/mtd_storage.sh`；不同固件可能需要调整路径或命令。
- 自动任务要求设备开机、网络可达且当前用户已登录（桌面端）或路由器已启动并运行 Cron（路由器端）。
- 本项目不是学校考勤记录系统；本机记录和推送不能代替学校官方结果。

## 贡献

欢迎提交问题、文档改进和经过测试的兼容性修复


## 许可证与致谢

 **MIT License**，版权与许可声明见根目录 [`LICENSE`](LICENSE) 和 [`desktop/LICENSE`](desktop/LICENSE)。
本项目与中南大学无关，不提供任何形式的学校官方支持。
