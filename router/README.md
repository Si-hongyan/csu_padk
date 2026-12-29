# 路由器端（Padavan / BusyBox）

`router/` 是运行在 Padavan 路由器上的 POSIX sh 实现。仓库中的文件对应路由器上 `/etc/storage/csu_padk_router/core/` 的内容；不包含 `private/`、运行状态或任何真实凭据。

> 仅用于本人或已获授权的账号，并须遵守学校考勤规则。启用前先备份路由器的旧程序、`/etc/storage` 配置与 Cron 表。

## 文件

| 文件 | 作用 |
| --- | --- |
| `v3` | 主入口：参数解析、互斥锁、加密封存、结果/通知、调度、命令分发 |
| `auth.sh` | CAS 登录、会话刷新、验证码需求判断、业务 token 交换 |
| `dk.sh` | 状态查询、班次识别、位置校验/反算、随机抖动、提交与即时回查 |
| `vault.sh` | vault 解密/签名校验/重加密、闪存保存、可选外部密钥目录 |
| `geo.sh` | 球面模型距离、探点、三点交会、随机偏移（使用 jq 数学函数） |
| `diag.sh` | 只记录固定事件名与数字分类的轻量诊断日志 |
| `buildings.json` | 44 个种子楼栋坐标和基准点 |

运行时会在 `core/private/` 下生成账号 vault、密钥、`buildings.learned.json` 等状态文件；这些文件**不在仓库中**，也必须保持私有。

## 依赖

- Padavan / BusyBox，`sh`、`awk`、`flock`、`grep`、`sed`、`stat`、`whoami`、`crontab`
- `curl`
- `jq` 1.6 或更高，且带 `sin`、`cos`、`atan2`、`sqrt` 数学函数
- OpenSSL 3，含 legacy provider（`openssl enc -provider legacy -des-ecb`）
- `/sbin/mtd_storage.sh`（闪存持久化）
- Cron 服务已启用

## 部署

将 `router/` 内的文件放到路由器 `/etc/storage/csu_padk_router/core/`，由管理员拥有，目录权限 700，脚本保持 LF 换行：

```sh
# 在路由器上（以管理员身份）
mkdir -p /etc/storage/csu_padk_router/core
cd /etc/storage/csu_padk_router
chmod 700 . core
chmod 700 core/v3 core/auth.sh core/dk.sh core/vault.sh core/geo.sh core/diag.sh
chmod 600 core/buildings.json
```

不要将 `core/` 或 `private/` 放入网页根目录。首次运行需要创建 `private/`（权限 700）；脚本会检查目录属主与权限，不要放宽权限。

## 账号配置

`v3 save <槽位>` 从标准输入读取 JSON。槽位为 1–9。新账号位置由学校位置接口自动定位并保存，不需要填经纬度。

```sh
cd /etc/storage/csu_padk_router
printf '%s' '{"user":"<学号>","password":"<密码>","at":"20:30","until":""}' |
  sh core/v3 save 1
```

字段：`user`（学号）、`password`（校园密码）、`at`（每日计划时间，整 5 分钟，最晚 23:40）、`until`（可选截止日期 `YYYY-MM-DD`，留空表示长期）。保存时会尝试登录并查状态；若需要验证码或学校风控，路由器端会停止并提示，需本人按学校官方流程处理。

`save` 成功后账号默认暂停。确认无误后启用：

```sh
sh core/v3 resume 1
sh core/v3 cron-on
```

`cron-on` 会按已启用账号的计划生成 5 分钟粒度的 Cron 任务。首次启用前请确认路由器时间是北京时间、Cron 已运行、管理员任务表存在，并先停用其他同类打卡程序，避免重复提交。

## 常用命令

```sh
sh core/v3 list                 # 查看全部账号最近结果
sh core/v3 query 1              # 只查询校方状态，不提交
sh core/v3 pause 1              # 暂停账号
sh core/v3 resume 1             # 启用账号
sh core/v3 save 1               # 重新验证/更新密码或计划
sh core/v3 delete 1             # 删除前需先暂停
sh core/v3 diagnostics 1        # 查看脱敏诊断日志
sh core/v3 cron-on              # 生成/同步 Cron 并开启自动调度
sh core/v3 cron-off             # 移除 V3 的 Cron 任务
```

通知配置（`id` 固定为 0）：

```sh
printf '%s' '{"mode":"error","key":"<Server酱 SendKey>"}' | sh core/v3 notify 0
sh core/v3 test 0
```

模式：`error` 仅在异常时提醒（默认，无 `private/mode` 文件时生效）；`all` 每个账号每次结果通知；`digest` 每日汇总；`off` 关闭。`error` 模式如果当天先发送过失败提醒、随后恢复成功，会补发一条成功确认。测试按钮/命令会真实发送请求。

## 工作流程

1. 读取加密 vault，校验签名并解密到 `/tmp/csu_padk_router` 下的 700 临时目录。
2. 查询校方状态；必要时自动重登，读取 `lx` 并在 PA / LX 班次之间切换。
3. 普通 PA / LX：
   - 先用已知楼栋缓存或账号保存的坐标请求学校位置接口；
   - 缺失或位置失效时，从基准点周边三点探点取得距离，反算坐标并复测（`pcMi ≤ 50` 米），最多 3 轮；
   - 社区楼栋名满足条件时写入共享楼栋缓存，否则保存到账号；
   - 提交前在已通过坐标的半径内随机取点并逐点验证，候选点不写入缓存。
4. 其他 `lx=3` 类型不做位置校验：优先取缓存/账号坐标，否则使用基准点；取本月最近有效地点名，没有历史时使用“中南大学”，随机偏移后提交。
5. 提交后立即回查；当天确认完成/免打卡后跳过；当前定制版在结果未确认时，下一次轮询会重新查询并再次尝试提交（这是本仓库从实机导出的行为；请勿与其他设备并发调度同一账号）。
6. 同一天已完成/免打卡的账号在后续轮询中跳过。

## 2026-12-29 新版协议

`dk.sh` 从状态响应读取：

- `dkNonce`：一次性打卡凭证；
- `fwqsj`：服务器毫秒时间。

提交 `xspadk` 时携带：

```json
{
  "jd": 0,
  "wd": 0,
  "dkbc": "校内住宿打卡",
  "dkdz": "学校位置名称",
  "dksf": "湖南省",
  "dkcs": "长沙市",
  "dkNonce": "本次状态返回的 dkNonce",
  "accuracy": 10,
  "dwsj": 1700000000000,
  "dwly": "navigator",
  "wxCode": ""
}
```

`dkNonce` 每次状态查询可能变化，必须使用本次查询的最新值。`dwsj` 使用状态响应中的 `fwqsj`；若缺失则回退本机当前毫秒时间。

## 安全模型与限制

- `private/` 下每个账号有独立密钥；账号 vault 使用 ECDSA P-256 签名校验、AES-256-CBC/PBKDF2 加密。可选 `core/key-store` 指定独立密钥存储目录（管理员专有 700）。
- 路由器管理员权限仍可读取内存中的解密数据；`/tmp` 在每个操作结束后清理。若异常中断遗留锁或工作目录，确认没有任务运行后再处理。
- `private/buildings.learned.json` 是明文的楼栋名称到坐标缓存（仅公共楼栋坐标，不含账号身份），必须留在权限 700 的 `private/` 中。
- 仅支持当前代码覆盖的接口行为；学校验证码、风控、接口字段变化需要人工处理或后续更新。
- 本目录没有附带自动化测试套件。修改后请先做 `sh -n` 语法检查，在暂停状态下验证查询、加密和通知，最后再启用 Cron。
