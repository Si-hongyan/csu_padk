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