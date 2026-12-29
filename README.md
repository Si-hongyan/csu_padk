# csu_padk

中南大学智慧学工「平安打卡」的非官方开源实现，包含 **Windows 桌面端** 和 **Padavan 路由器端** 两个独立运行的程序。

> **非官方项目**：与中南大学及其信息化部门无关，也未获得学校授权或认可。学校可能随时调整接口、增加验证码或风控策略；使用本项目造成的一切后果由使用者自行承担。
>
> 本项目仅用于本人或已获得明确授权的账号，在本人真实符合学校考勤规则的前提下减少重复操作。请勿在不符合规则时使用，也请勿同时在其他设备上为同一账号重复安排自动任务。

![Windows 桌面端界面（离线示例数据）](docs/desktop.png)

## 功能概览

### Windows 桌面端（`desktop/`）

- Windows x64 单文件 EXE，Go 标准库编写，无第三方 Go 模块。
- 本机回环地址提供管理界面，优先使用 Edge 独立应用窗口，也可使用默认浏览器。
- 支持学号/密码登录、图形验证码处理、业务令牌复用、失效重登。
- 支持普通 `PA`、留校 `LX` 和 `lx=3` 其他类型，自动读取学校返回的考勤类型并在 PA/LX 班次间切换；保存账号只登录查状态，不提交打卡。
- 打卡位置通过学校位置接口计算：优先使用楼栋缓存或账号已保存的坐标；缺失或失效时，从基准点向三个方位探点、取得学校返回的距离并反算坐标，复测通过后保存；提交前在验证通过的坐标周围做随机偏移并逐点校验。**不要求电脑实际位于宿舍，也不读取 Windows 定位服务。**
- 使用 Windows 任务计划程序按北京时间调度，支持计划时刻及之后 5、15 分钟重试。
- 本地账号/会话数据使用当前 Windows 用户的 DPAPI 加密保存；支持本机通知和 Server酱推送。
- 已适配 2026-12-29 学校新版 H5 提交协议。

详细使用、隐私说明和构建方法见 [`desktop/README.md`](desktop/README.md)。

### 路由器端（`router/`）

- 面向 Padavan / BusyBox 的 POSIX sh 实现，不需要在路由器上安装 Python、Node.js 或数据库。
- 支持 1–9 个账号槽位，账号串行执行，互不覆盖。
- 每账号独立的加密 vault（ECDSA P-256 签名 + AES-256-CBC/PBKDF2 加密）；可选用外部密钥存储目录。
- 支持普通 `PA`、留校 `LX`、其他 `lx=3` 类型；自动读取学校返回的班次类型并在需要时切换。
- 普通/留校类型支持基于学校位置接口的楼栋缓存、三点探点反算、校验失败重测、位置失效重新定位。
- 提交前在已通过校验的坐标周围做随机抖动，并对每个候选点重新调用位置接口；候选点不写入楼栋缓存。
- 以 5 分钟为粒度轮询调度，当天已完成/免打卡会跳过；支持失败告警、每日汇总、逐账号通知和关闭通知。
- 已适配 2026-12-29 学校新增的 `dkNonce` 临时凭证及定位元数据字段。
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
│  ├─ location.go             楼栋缓存、三点反算、随机偏移、lx=3 流程
│  ├─ buildings.json          楼栋种子坐标（嵌入 exe）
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
   ├─ dk.sh                   状态、位置校验/反算、抖动、提交、回查
   ├─ vault.sh                加密/验签、闪存保存、密钥目录
   ├─ geo.sh                  球面几何（jq 数学函数）
   ├─ diag.sh                 固定格式诊断日志
   ├─ buildings.json          楼栋种子坐标
   └─ README.md
```

## 下载与发布

GitHub 仓库只保存源码、测试和文档，**不提交 exe、zip、账号数据、密钥、日志或缓存**。编译好的 Windows 桌面端通常放在项目的 **Releases** 页面；也可以直接按下面的方法从源码构建。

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

## 2026-12-29 接口协议适配

学校当天更新了智慧学工 H5 打卡协议：

- 状态接口 `queryKqDkbc` 新增 `dkNonce`（一次性打卡凭证）和 `fwqsj`（服务器毫秒时间）。
- 提交接口 `xspadk` 除 `jd`、`wd`、`dkbc`、`dkdz` 外，还要求携带 `dkNonce`、`dksf`、`dkcs`、`accuracy`、`dwsj`、`dwly`、`wxCode` 等字段。
- 旧版客户端缺失这些字段时，即使状态显示可打卡，提交也可能返回业务码 `331`。

桌面端在 `school.go` 中从最新状态响应读取 `dkNonce` 和 `fwqsj`，并在提交载荷中发送上述字段；路由器端在 `dk.sh` 中采用相同做法。`dkNonce` 会变化，不能写死或复用；两个版本都在每次真正执行提交前重新查询状态。

## 隐私、安全与脱敏

本仓库刻意不包含任何真实用户信息。请继续遵守以下规则：

- **不要提交**：`campus.dat`、路由器 `core/private/`（`vault`、`secret`、`sign.pem`、`verify.pem`、`sendkey` 等）、`buildings.learned.json`、`/tmp` 状态、任何学号、密码、验证码、token、SendKey、真实坐标、服务器管理员密码或内网地址。
- `.gitignore` 已忽略上述常见运行数据、密钥、日志、exe/zip 和临时文件，但忽略规则不能代替提交前检查。
- 路由器账号位置和凭据加密保存在 vault 中；`private/` 必须保持管理员专有 `700` 权限。楼栋坐标缓存仅包含公共楼栋坐标，位于 `private/`，不包含账号身份。
- 桌面端凭据由当前 Windows 用户的 DPAPI 保护；同一 Windows 用户权限下的其他程序仍可能访问数据。
- 不要公开暴露桌面端本地管理地址或路由器 `private/`；不要把带真实数据的备份上传到网盘或 issue。
- 学校接口、登录页面和协议可能随时调整。若提交持续失败，请先通过学校官方入口确认自己的打卡状态，再根据诊断日志排查。

## 验证状态

- 桌面端：`go test -count=1 -v .`、`go vet .` 通过；测试覆盖三点定位反算、楼栋缓存、随机偏移与回退、班次自动识别、其他类型和提交载荷；用 Go 1.27.5 按上述构建参数生成 exe，并在隔离用户目录下执行 `--tick` 启动检查。测试使用模拟接口，不会向真实学校提交。
- 2026-12-29：桌面端提交载荷测试断言 `dkNonce`、`dksf`、`dkcs`、`accuracy`、`dwsj`、`dwly`、`wxCode` 字段与最新状态值一致。
- 路由器端：当前仓库保存的是实机定制源码，未附带自动化测试套件；修改后应在测试环境做 `sh -n` 语法检查，并先在暂停状态下验证状态查询、加密存储和通知，再恢复 Cron。

## 已知限制

- 桌面端只支持 Windows x64；依赖任务计划程序，系统权限、时区（UTC+8）、电源设置会影响自动任务执行。
- 两个版本的宿舍位置都依赖学校位置接口返回的定位判定与距离；这不是实时定位，学校接口变化可能导致定位失败。
- 路由器端依赖具体 Padavan 固件提供的 BusyBox、OpenSSL、jq、flock、Cron 和 `/sbin/mtd_storage.sh`；不同固件可能需要调整路径或命令。
- 自动任务要求设备开机、网络可达且当前用户已登录（桌面端）或路由器已启动并运行 Cron（路由器端）。
- 验证码、密码失效、学校接口变更、账号被限制等情况需要人工按学校官方流程处理。
- 本项目不是学校考勤记录系统；本机记录和推送不能代替学校官方结果。

## 贡献

欢迎提交问题、文档改进和经过测试的兼容性修复。提交前请确保：

1. 不包含任何真实账号、密码、token、SendKey、坐标、内网地址或运行数据；
2. 通过相关测试，并在提交说明中写明对学校接口或定时行为的改动；
3. 不删除原有 MIT 许可证和上游署名。

## 许可证与致谢

本项目沿用原项目的 **MIT License**，版权与许可声明见根目录 [`LICENSE`](LICENSE) 和 [`desktop/LICENSE`](desktop/LICENSE)。

- 原始打卡思路与部分实现参考：[barkure/csu_dk](https://github.com/barkure/csu_dk)（MIT）。
- 桌面端业务流程参考了 `csu_dk-main` 与路由器版 V3 系列。
- 感谢所有对学校接口兼容性进行测试和反馈的使用者。

本项目与中南大学无关，不提供任何形式的学校官方支持。
