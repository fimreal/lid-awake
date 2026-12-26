# lid-awake 功能与架构规格说明书（SDD 基线）

- **状态**：基线演进（MVP + 合盖自动熄屏/锁屏 + `run` 租约管理与租约级策略覆盖 + `upgrade` 自更新 + 温度护栏 v1.1 + CLI 多语言自动切换 + 命令行补全 / Homebrew 升级自动 `install` / 菜单栏 GUI 规格）
- **关联议题**：QEST-205 / QEST-209 / QEST-210 / QEST-213 / QEST-214 / QEST-235 / QEST-236 / QEST-249 / QEST-250 / QEST-292 / QEST-297 / QEST-302 / QEST-303 / QEST-317 / QEST-326 / QEST-327
- **目标平台**：Apple Silicon MacBook（macOS）
- **实现语言**：Go（单二进制 CLI + LaunchDaemon；菜单栏 GUI 为独立非特权客户端，复用同一 daemon 与 UDS 协议）

---

## 1. 概述与范围

### 1.1 项目目标

`lid-awake` 是一个纯软件工具，用于让 Apple Silicon MacBook 在**不连接外接显示器或假显示器转接头**的情况下，合上盒盖后不进入睡眠、保持系统持续运行（clamshell mode）；同时在合盖保活期间默认自动熄屏并锁屏，兼顾后台任务持续运行与桌面隐私安全。

项目面向个人日常使用，同时按可分发给外部用户的工程标准设计（安全默认值、清晰错误提示、免密日常操作、干净卸载）。

### 1.2 核心技术前提

1. **系统防睡统一使用 `pmset -a disablesleep 1/0`**：
   - 在 Apple Silicon 上，合盖会触发硬件级 `AppleClamshellState` 强制睡眠。`caffeinate`（含 `-i` / `-s`）及公开 `IOPMAssertion` 仅能阻止空闲睡眠，**无法**阻止无外接显示器时的合盖睡眠。
   - 因此，`enable` 与 `run` 底层**均由 `pmset -a disablesleep` 驱动**，规格不承诺任何基于 `caffeinate` 的合盖防睡方案。
   - `enable` 与 `run` 拆分为两个命令的依据是**生命周期模型不同**（持久/定时策略 vs. 绑定子进程的临时租约），而非底层机制不同。
2. **显示睡眠与系统睡眠分离控制**：
   - `pmset -a disablesleep 1` 仅关闭系统睡眠，不影响独立显示睡眠计时器；显示睡眠通过 `pmset -a displaysleep <分钟>` 单独控制，两者互不干扰。
   - 当 `lid-awake` 处于生效保活态且合盖（无外接显示器）时，按配置的 `display-sleep` 分钟数控制显示睡眠；开盖、停用、外接屏接入或卸载时还原原始 `displaysleep` 值。
   - 该机制参考开源项目 `Erchoc/lidctl`（MIT）已验证的 macOS 实践。
3. **合盖自动锁屏（零辅助功能权限 + 失败回退）**：
   - 锁屏通过 macOS 系统私有框架 `/System/Library/PrivateFrameworks/login.framework/Versions/Current/login` 中的 `SACLockScreenImmediate` 符号执行（运行时经 `dlopen` + `dlsym` 动态解析并直接调用），**无需辅助功能（Accessibility）或屏幕录制权限**。
   - 因 daemon 以 `root` 运行在系统域，无法直接访问用户 Aqua/WindowServer 图形会话，锁屏必须通过 `launchctl asuser <console_uid>` 在当前活跃控制台登录用户的图形会话中执行固定内部子命令 `lid-awake __lock-screen`。
   - `SACLockScreenImmediate` 锁屏主路径与 IOKit 合盖/电源实时事件监听均依赖 `darwin && cgo`（`CGO_ENABLED=1`）编译条件。官方 GitHub Release 优先采用 macOS arm64 runner 原生 `CGO_ENABLED=1` 构建以启用主路径；当 macOS runner 不可用、超时或构建失败时，自动 fallback 到 Ubuntu `CGO_ENABLED=0` 交叉编译（详见 §8）。
   - 若 `SACLockScreenImmediate` 调用失败（含无 cgo 的 fallback 构建），自动回退执行 `pmset displaysleepnow` 立即熄屏，并结合 `sysadminctl -screenLock status` 读取系统当前锁屏策略（立即 / 延迟 N 秒 / 关闭）判定回退安全性与告警文案，且保持 `disablesleep 1` 防睡保活不受影响（详见 §4.5.4）。
4. **热保护机制（温度护栏，纯命令 `CGO_ENABLED=0` 原生热压力探测）**：
   - **不采用摄氏度阈值或 `pmset -g therm`**；通过 macOS 系统内置命令 `/usr/bin/notifyutil`（`notifyutil -g com.apple.system.thermalpressurelevel`）读取 `notifyd(8)` 维护的 Darwin 原生热压力通知状态键 `com.apple.system.thermalpressurelevel`（即 `<libkern/OSThermalNotification.h>` 中的 `kOSThermalNotificationPressureLevelName`），映射 `OSThermalPressureLevel` 原生等级（`0=nominal`、`1=moderate`、`2=heavy`、`3=trapping`、`4=sleeping`；命令失败/超时/非预期值安全降级为 `unknown`）。
   - 该方案**无需 `cgo`、无需 `root`、无需辅助功能权限**，在 macOS 原生构建（`CGO_ENABLED=1`）与 Ubuntu 交叉编译 fallback（`CGO_ENABLED=0`，见 §8 与 `.github/workflows/release.yml`）中均完整可用，并配合纯 Go `notifyutil -w com.apple.system.thermalpressurelevel` 实时监听与 30 秒周期巡检兜底。
   - 等级达到 `trapping` 及以上（`trapping` / `sleeping`）时，默认（`thermal-guardrail=on`）打印 warn 日志并立即还原 `displaysleep`、置 `pmset -a disablesleep 0`，将持久策略关闭落盘并**锁定且不自动恢复**（即使温度下降也保持关闭，不可被 `run` 租约覆盖，需用户待设备降温后再次显式执行 `lid-awake enable`）。`heavy`（2）仅属 Apple Silicon 持续高负载下的正常主动降频，默认不告警不干预。无人值守远程场景可在明确了解物理散热风险的前提下，于运行前通过 `lid-awake config set thermal-guardrail off` 关闭温度护栏（`off` 模式下仅探测与展示，任何等级都不告警、不强制关闭、不锁定，详见 §3.3.3 与 §4.2.5）。

### 1.3 范围与不做项

**当前规格包含**：
- 核心命令：`enable`、`disable`、`run`、`lease list`、`lease stop`、`status`、`config get`、`config set <min-battery|display-sleep|lock-on-lid-close|thermal-guardrail>`、`install`（含幂等开关 `--idempotent` / Formula 钩子入口 `--from-brew`）、`uninstall`、`completion <bash|zsh|fish>`、`help`、`version`、`upgrade`（别名 `update`）。
- 架构：单二进制双角色（root LaunchDaemon + 非特权 CLI，经 UDS 通信），运行期免密；可选独立非特权菜单栏 GUI 客户端复用同一 daemon 与 UDS 协议（详见 §14）。
- 安全护栏：默认仅接电源生效；`--on battery` 下内置低电量滞回保护（默认 20% 停 / 25% 恢复，阈值可配，全局生效）；内置原生 Thermal Pressure 温度护栏（默认 `thermal-guardrail=on`，`heavy` 及以下不告警不干预，`trapping` 及以上打印 warn、立即还原 `displaysleep` 并置 `disablesleep 0`，锁定且不自动恢复，全局生效且 `CGO_ENABLED=0` 完整可用；无人值守远程场景可通过 `config set thermal-guardrail off` 关闭护栏，任何等级均不告警不阻断）；`enable --for` 绝对到期时间；`run` 租约仅存内存不干扰持久策略、基于 UDS EOF 防崩溃残留，并支持 `--detach` 脱离终端后台运行（SSH 断开不丢失租约）。
- `run` 租约管理与租约级策略覆盖：提供 `lease list [--json]` 与 `lease stop <lease_id>` 作为活跃租约的一等观测与停止入口（基于 `LOCAL_PEERCRED` 校验归属，仅允许本人或 `root` 停止，释放租约并终止对应 wrapper/子进程）；支持 `run` 在 `--` 前通过 `--on ac|battery`、`--display-sleep <0..180>`、`--lock-on-lid-close on|off` 声明租约级策略覆盖，在统一状态机中与全局策略和多租约按“更激进”规则合并求值，租约结束/UDS EOF 时随租约回收，不修改全局 `state.json`。
- 合盖自动熄屏与锁屏（默认开启，可配置、可关闭）：合盖 `open → closed` 边沿检测与防抖、独立 `displaysleep` 控屏（默认 `1` 分钟，`0` = 不主动熄灭保留现状）、`SACLockScreenImmediate` 锁屏（默认 `on`）与 `pmset displaysleepnow` 失败回退、外接显示器自动跳过保护、卸载时连同 `disablesleep` 一并还原安装前 `displaysleep`。
- 分发与自更新：Homebrew tap 为主（含静态 shell 补全安装与非特权、非阻断、幂等的升级后 `install` 钩子，详见 §8、§12、§13），GitHub Release（`fimreal/lid-awake`，`darwin/arm64` ad-hoc 签名包 + `SHA256SUMS`，macOS 原生路径可选附带独立菜单栏 app bundle）配合 `lid-awake upgrade [tag]` 提供自更新能力，`go install` 作为开发者构建方式。
- QEST-326 演进规格（按实现优先级排序，先评审后依次实现）：
  1. **命令行补全**（优先级中，详见 §12）：纯静态生成 `bash` / `zsh` / `fish` 补全脚本，不查询系统状态、不要求 root。
  2. **Homebrew 升级自动执行 `install`**（优先级中，详见 §13）：`Formula/lid-awake.rb` 在 `brew install` / `brew upgrade` 后非特权、幂等、非阻断触发 `lid-awake install --from-brew`。
  3. **macOS 菜单栏（Menu Bar）GUI**（优先级低，详见 §14）：独立非特权 `LSUIElement` 菜单栏图标客户端，复用既有 UDS IPC 协议，不破坏单二进制 CLI 与 LaunchDaemon 契约。

**明确不做（Out of Scope）**：
- `reset` 命令（推迟至 v2）。
- 登录时自动开启防睡（仅在用户曾显式 `enable` 且未过期时由 daemon 开机恢复；菜单栏 GUI 登录自启仅拉起图标本身，绝不自动开启防睡）。
- 新增运行模式（如 auto/continuous/limited）或 Agent 活动感知（现有 `enable` / `enable --for` / `run` 三种生命周期已覆盖主要场景；Agent 活动感知留作远期探索）。
- 菜单栏 GUI 非 MVP 扩展项（独立偏好设置窗口、图表监控面板、在 GUI 内执行任意 `run` 命令或触发 `sudo` 提权安装/卸载/升级、远程多机管理等，详见 §14.7）。
- Apple Developer ID 正式签名与 Notarization 公证包（当前 GitHub Release 的 CLI 与菜单栏 GUI 产物仅做 ad-hoc 签名，正式签名与公证留待后续）。

---

## 2. 系统架构与安全模型

### 2.1 单二进制双角色

编译产出单个 Go 二进制 `lid-awake`，承担两个角色及受控内部入口：

| 角色 | 运行身份 | 入口 | 职责 |
|---|---|---|---|
| **Daemon** | `root`（LaunchDaemon） | `lid-awake daemon` | 维护持久状态、管理活跃 `run` 租约（含租约级策略与按 `lease_id` 停止并终止 wrapper/子进程）、监听电源/电量与盒盖变化、执行状态机对账、调用 `pmset -a disablesleep` / `pmset displaysleep`，并在合盖边沿通过 `launchctl asuser <uid>` 触发锁屏 |
| **CLI 客户端** | 当前非特权用户 | `lid-awake <cmd>` | 解析参数、通过 UDS 与 daemon 通信、展示状态与管理租约（`lease list` / `lease stop`）；执行 `run` 时在本地以当前用户身份拉起并管理子进程；提供纯静态 `completion` 生成 |
| **内部锁屏辅助入口** | 当前活跃控制台用户（由 daemon 通过 `launchctl asuser <uid>` 拉起） | `lid-awake __lock-screen` | 仅在用户图形会话内通过 `dlopen`/`dlsym` 调用 `SACLockScreenImmediate` 立即锁屏并退出，不接受任何外部命令参数 |
| **菜单栏 GUI 客户端（可选，见 §14）** | 当前活跃控制台用户（独立非特权 app bundle） | `Lid Awake.app`（`LSUIElement=true`） | 作为同一 root LaunchDaemon 的独立非特权 UDS 客户端，渲染 5 态菜单栏图标并提供受控快捷交互；与单二进制 CLI 与 LaunchDaemon 严格解耦 |

```
+---------------------------+        JSON-over-UDS         +---------------------------------------+
|  非特权 CLI (当前用户)      | <=========================>  |  lid-awake daemon (root)              |
|  - enable/disable/status  |   /var/run/lid-awake.sock    |  - LOCAL_PEERCRED UID 校验             |
|  - config / lease list|stop|   (run 使用长连接维持租约)     |  - StateStore (state.json)            |
|  - run: 本地拉起子进程      |                              |  - Reconcile & 策略合并 / Lid 状态机    |
+---------------------------+                              |  - PowerController (pmset disablesleep|
            |                                              |                     & displaysleep)   |
            v                                              |  - SystemProbe (ioreg/pmset/displays/ |
   子进程 (以当前用户身份运行)                                 |                 sysadminctl/notifyutil)|
                                                           |  - ScreenLocker                       |
                                                           +---------------------------------------+
                                                                               |
                                                       launchctl asuser <uid>  |  (固定调用已安装二进制
                                                                               |   __lock-screen 入口)
                                                                               v
                                                           +---------------------------------------+
                                                           |  lid-awake __lock-screen (控制台用户)  |
                                                           |  - dlopen(login.framework)            |
                                                           |  - dlsym("SACLockScreenImmediate")    |
                                                           +---------------------------------------+
```

### 2.2 LaunchDaemon 部署配置

- **Plist 路径**：`/Library/LaunchDaemons/com.lid-awake.daemon.plist`
- **Label**：`com.lid-awake.daemon`
- **文件属主与权限**：`root:wheel`，`0644`
- **root 托管固定二进制路径**：`/Library/Application Support/lid-awake/lid-awake`（父目录 `/Library/Application Support/lid-awake` 与二进制本身均属 `root:wheel`，权限 `0755`，普通用户不可写，严禁软链）
- **关键配置项**：
  - `ProgramArguments`：`["/Library/Application Support/lid-awake/lid-awake", "daemon"]`（plist 仅引用该 root 管理的固定路径，严禁指向 Homebrew `opt`/Cellar 或任意非 root 可写路径，详见 §13.3）
  - `RunAtLoad`：`true`
  - `KeepAlive`：`true`
  - `StandardOutPath` / `StandardErrorPath`：`/var/log/lid-awake.log`（或统一日志路径，由 daemon 控制日志精简输出）
- **升级与幂等约束**：Homebrew `brew install` / `brew upgrade` 触发的 `post_install` 钩子仅作只读检查与提示，遵循 §13 幂等与非特权边界；部署新版 daemon 或迁移旧 plist（曾指向 Cellar / `/usr/local/bin` 等路径）必须显式运行 `sudo lid-awake install`，不能仅靠 `launchctl kickstart`。

### 2.3 安全边界

1. **调用方鉴权与租约归属隔离**：
   - daemon 监听 `/var/run/lid-awake.sock`（socket 权限 `0666` 或同组可写，由 daemon 启动时创建并清理陈旧 socket 文件），每次连接通过 `getsockopt(SOL_LOCAL, LOCAL_PEERCRED)` 获取并校验调用方有效 UID/GID，通过 `LOCAL_PEERPID` 获取对端 PID 用于租约追踪与审计。仅接受本地有效用户（UID `0` 或系统常规登录用户，拒绝匿名/无效凭证及 `nobody`）。
   - 租约创建（`acquire_lease`）时，daemon 仅以内核验证的 `cred.UID` 记录该租约的 `owner_uid`（绝不信任客户端 payload 自报），并在 `lease_stop` 时严格强制归属校验：**仅允许 `cred.UID == lease.owner_uid`（租约归属用户本人）或 `cred.UID == 0`（`root`）停止该租约**，非本用户请求一律拒绝（IPC `forbidden`，CLI 退出码 `3`）。
   - daemon 按 `lease_stop` 终止目标 wrapper/子进程时，发送信号前必须校验目标进程存在且其进程属主 UID 与 `lease.owner_uid` 一致（防止极端情况下的 PID 复用误杀无关系统或他人进程）。
2. **禁止提权执行任意命令**：
   - daemon **绝不**接受或执行客户端发来的任意命令字符串。无论是前台 `lid-awake run -- <cmd>` 还是后台 `lid-awake run --detach -- <cmd>`，子进程均必须由非特权 CLI 进程（`--detach` 时为 CLI 经 double-fork + setsid 脱离终端后的后台 wrapper 进程）直接启动，完全继承当前用户的 UID、环境变量与工作目录。
   - daemon 通过 `launchctl asuser <console_uid>` 跨会话执行锁屏或查询系统锁屏策略时，**仅允许执行硬编码的固定命令**：
     - 锁屏：`launchctl asuser <uid> <installed-binary-path> __lock-screen`（其中 `<installed-binary-path>` 来自 daemon 自身可执行文件绝对路径，不接受任何 UDS 客户端输入）；
     - 查询锁屏策略：`launchctl asuser <uid> /usr/sbin/sysadminctl -screenLock status`（只读查询）。
   - 温度护栏探测仅由 daemon（或离线 `status` 的非特权 CLI）执行硬编码的只读系统命令 `notifyutil -g com.apple.system.thermalpressurelevel`（及 daemon 内只读事件监听 `notifyutil -w com.apple.system.thermalpressurelevel`），不拼接任何客户端输入，不新增特权或外部可控命令入口。
3. **零辅助功能权限要求**：锁屏通过 `login.framework` 的 `SACLockScreenImmediate` 实现，不依赖 AppleScript / CGEvent 模拟按键，无需向用户索取辅助功能（Accessibility）权限；菜单栏 GUI 同样零辅助功能、零屏幕录制权限要求（详见 §14.5）。
4. **最小化 `sudo` 暴露**：仅 `install` 与 `uninstall` 需要一次 `sudo`。日常 `enable` / `disable` / `run` / `status` / `config` / `completion` 与菜单栏 GUI 全部免密执行，无需配置 `sudoers`；Homebrew `Formula/lid-awake.rb` 的 `install` 与 `post_install` 严禁调用 `sudo` 或 `sudo -n` 进行静默提权（详见 §13.4）。
5. **静态补全与独立 GUI 隔离边界**：`lid-awake completion` 仅输出静态脚本，不访问 UDS、不执行系统探测命令、不要求 `root`（详见 §12.4–§12.5）；菜单栏 GUI 仅以当前登录用户非特权身份经 `LOCAL_PEERCRED` 访问受限 IPC 白名单，不读取其他用户日志或私密文件（详见 §14.4–§14.5）。

---

## 3. CLI 命令规格

### 3.1 命令总览

```text
lid-awake enable [--on ac|battery] [--for <duration>]
lid-awake disable
lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]
lid-awake lease list [--json]
lid-awake lease stop <lease_id>
lid-awake status [--verbose] [--json]
lid-awake config get
lid-awake config set min-battery <pct>
lid-awake config set display-sleep <minutes>
lid-awake config set lock-on-lid-close <on|off>
lid-awake config set thermal-guardrail <on|off>
lid-awake install [--idempotent]
lid-awake uninstall
lid-awake completion <bash|zsh|fish>
lid-awake help [cmd] / --help / -h
lid-awake version
lid-awake upgrade [tag]            # 对接 GitHub Release 自更新（别名：update）
```

> 内部命令与钩子参数：`lid-awake daemon`（仅供 LaunchDaemon 调用）、`lid-awake __lock-screen`（仅供 daemon 经 `launchctl asuser` 在控制台用户会话内触发锁屏）、`lid-awake __detach-stage1` / `__detach-wrapper`（仅供 `run --detach` 内部脱离终端使用）、`lid-awake install --from-brew`（仅供 Homebrew Formula `post_install` 钩子以非特权幂等方式调用，见 §13）。以上内部入口不在面向用户的根 help 常用命令列表中突出推荐。

### 3.2 Help 约定

1. **发现入口**：`lid-awake`（无参数）与 `lid-awake help` 行为一致，输出工具简介与所有可用子命令列表（退出码 `0`）。
2. **子命令帮助等价**：`lid-awake help <cmd>` 与 `lid-awake <cmd> --help` 完全等价；`-h` 是 `--help` 的别名，适用于根命令及所有子命令。
3. **内容结构要求**：每个命令的 help 必须包含「**一行作用说明 + 至少一个典型使用示例**」。
4. **必须写死的三句提示**：以下三项核心语义必须在对应 help 文案中显式出现，不得省略：
   - `--for` 不传 = 一直生效直到 `disable`
   - `run` 不能带 `--for`（定时保活请使用 `enable --for`；租约级策略可用 `--on` / `--display-sleep` / `--lock-on-lid-close`）
   - 温度护栏：热压力达到 `trapping` 及以上自动关闭防睡、还原 `displaysleep` 并锁定（不自动恢复，需降温后重新 `enable`）
5. **`--on battery` 语义防误读**：`enable --help` 必须明确写明 `battery` 表示「**插电和电池供电都生效**」（即「电池供电也生效」），避免用户误读为「仅电池生效、插电反而关闭」。
6. **合盖熄屏/锁屏默认行为说明**：`enable --help` 与 `config --help` 需清晰说明保活期间合盖默认会自动熄屏（`display-sleep=1` 分钟）并锁屏（`lock-on-lid-close=on`），且可通过 `config set` 调整或关闭。

#### `lid-awake enable --help` 规范示例

```text
lid-awake enable [flags]

  合上盖子后不进入睡眠。默认只在接电源时生效，拔掉电源后暂时失效，
  接回电源后自动恢复。合盖保活期间默认自动熄屏（1 分钟）并锁屏。

Flags:
  --on <ac|battery>   在哪种供电下生效（默认 ac）
                        ac       仅接电源时生效
                        battery  插电和电池供电都生效；电池电量低于下限（默认 20%）
                                 自动暂停，充回 +5%（默认 25%）自动恢复
  --for <duration>    生效多久，到期自动失效（不传 = 一直生效直到 disable）
                        例：30m / 2h / 1h30m
  -h, --help          显示帮助信息

示例:
  lid-awake enable                     仅接电源生效，一直生效直到 disable
  lid-awake enable --on battery        插电和电池供电都生效
  lid-awake enable --for 2h            2 小时后自动失效

说明:
  - --for 不传 = 一直生效直到 disable。
  - run 不能带 --for，定时保活请使用 enable --for；单次任务如需临时覆盖供电/熄屏/锁屏策略，可在 run -- 前传 --on / --display-sleep / --lock-on-lid-close。
  - 合盖熄屏与锁屏默认开启，可通过 lid-awake config set display-sleep / lock-on-lid-close 调整或关闭。
  - 温度护栏：热压力达到 trapping 及以上自动关闭防睡、还原 displaysleep 并锁定（不自动恢复，需降温后重新 enable）；仍请保持设备通风良好。
```

#### `lid-awake run --help` 规范示例

```text
lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]

  在指定命令运行期间保持合盖不睡眠，命令结束或异常终止后自动释放保活。
  子进程以当前用户身份运行；默认前台执行，传 --detach 可脱离终端后台运行。
  可通过租约级 flag 为本次任务临时覆盖供电、合盖熄屏或锁屏策略，任务结束后自动回收，不修改全局配置。

Flags:
  --detach                        后台模式：脱离控制终端（SSH 注销/终端关闭不中断任务与保活），
                                  stdout/stderr 写入 ~/.lid-awake/logs/run-<lease_id>.log
  --on <ac|battery>               仅本次租约的供电生效条件（默认继承全局配置）
                                    ac       仅接电源时生效
                                    battery  插电和电池供电都生效（仍受全局低电量护栏保护）
  --display-sleep <0..180>        仅本次租约的合盖熄屏时长（分钟，0 = 不主动熄灭；默认继承全局配置）
  --lock-on-lid-close <on|off>    仅本次租约合盖时是否自动锁屏（默认继承全局配置）
  -h, --help                      显示帮助信息

示例:
  lid-awake run -- make -j8
  lid-awake run --on battery --display-sleep 0 -- make -j8
  lid-awake run --detach -- rsync -av ./data remote:/backup
  lid-awake run --detach --on battery --lock-on-lid-close off -- ./long-job.sh

说明:
  - run 仅申请内存临时租约，不修改 ~/.lid-awake/state.json 中的持久策略。
  - run 不能带 --for（误带返回退出码 2），定时保活请使用 enable --for。
  - 低电量护栏（min-battery）与温度护栏（trapping 及以上锁定关闭）始终全局生效，不可通过 run 租约覆盖；未传租约级 flag 时继承全局配置。
  - 活跃租约可通过 lid-awake lease list 查看、lid-awake lease stop <lease_id> 停止。
  - 温度护栏触发后不自动恢复，需待设备降温后重新运行 lid-awake enable。
```

#### `lid-awake lease --help` 规范示例

```text
lid-awake lease <list|stop> [args...]

  查看或停止当前活跃的 run 保活租约。

子命令:
  lease list [--json]      列出当前活跃的 run 租约（含 PID、日志路径与租约级策略覆盖）
  lease stop <lease_id>    按 lease_id 释放指定租约并终止对应 wrapper/子进程

示例:
  lid-awake lease list
  lid-awake lease list --json
  lid-awake lease stop lease-2

说明:
  - lease stop 仅允许停止当前用户自己的租约（或由 root 执行）。
```

#### `lid-awake config --help` 规范示例

```text
lid-awake config <get|set> [key] [value]

  查看或修改持久化配置（写入 ~/.lid-awake/state.json）。

子命令:
  config get                               查看当前持久策略与配置
  config set min-battery <5..95>           设置 --on battery 下的低电量暂停阈值（%，默认 20）
  config set display-sleep <0..180>        设置合盖后多久熄灭屏幕（分钟，默认 1；0 = 不主动熄灭）
  config set lock-on-lid-close <on|off>    设置合盖时是否自动锁屏（默认 on）
  config set thermal-guardrail <on|off>    设置温度护栏开关（默认 on：trapping 及以上关闭并锁定；off 任何等级不告警不阻断）

示例:
  lid-awake config get
  lid-awake config set min-battery 30
  lid-awake config set display-sleep 2
  lid-awake config set display-sleep 0
  lid-awake config set lock-on-lid-close off
  lid-awake config set thermal-guardrail off
```

---

### 3.3 各命令详细规格

#### 3.3.1 `lid-awake enable [--on ac|battery] [--for <duration>]`

- **作用**：开启持久合盖防睡策略并写入 daemon 持久化状态。
- **参数**：
  - `--on <ac|battery>`：可选，默认 `ac`。传入其他值返回退出码 `2`。
  - `--for <duration>`：可选，接受 Go `time.ParseDuration` 格式（如 `30m`、`2h`、`1h30m`）。
    - 必须大于 `0`；格式非法或 `<= 0` 返回退出码 `2`。
    - 不传时 `expires_at` 置为 `null`（一直生效直到 `disable`）。
    - 传入时由 daemon 按 `now.Add(duration)` 计算并持久化绝对时间戳 `expires_at`（RFC3339 UTC）。
  - **不留旧别名**：不支持 `--duration`、`--on-battery`、`--min-battery`、`--allow-battery`、`--display-sleep`、`--lock-on-lid-close`、`--thermal-guardrail` 等参数，误传返回退出码 `2`（并引导使用 `config set`）。
- **重复调用行为**：覆盖现有持久策略（包括 `on` 与 `expires_at`）；**保留** `min_battery`、`display_sleep`、`lock_on_lid_close` 与 `thermal_guardrail` 配置不变。
- **电池供电时的行为**：
  - 若当前处于电池供电且策略为 `--on ac`，`enable` **仍然成功（退出码 `0`）**，持久策略写入 `enabled=true`。
  - daemon 评估护栏不通过，`SleepDisabled` 保持 `0`（暂不生效）。
  - CLI 输出明确提示「已开启策略，但当前电池供电暂不生效；接通电源后自动生效，或运行 `lid-awake enable --on battery`」。
- **成功输出与默认规则提示**：
  - 成功开启后（退出码 `0`），stdout 除汇报生效策略与到期时间外，还须明确提示当前温度护栏规则（五语全量）：
    - `thermal-guardrail=on`（默认）：提示「默认热压力达到 `trapping` 才自动关闭防睡（`heavy` 正常降频不干预），无人值守远程场景可用 `lid-awake config set thermal-guardrail off` 关闭」。
    - `thermal-guardrail=off`：提示「当前温度护栏已关闭（`thermal-guardrail=off`），合盖保活不受热压力触发中断，请自行保证物理散热」。
- **与温度护栏锁定的交互**：
  - `enable` 是解除温度护栏锁定的显式入口：执行时清除内存中的温度锁定标志，持久化新的策略配置，并立即使用最新实时系统快照执行 `Reconcile`。
  - 若当前实时热压力已降至 `trapping` 以下（`nominal` / `moderate` / `heavy` / `unknown`），则解除锁定并按供电/电量护栏正常生效。
  - 若当前实时热压力仍处于 `trapping` 及以上（`trapping` / `sleeping`），`Reconcile` 会立即重新触发温度护栏并再次锁定（将持久 `enabled` 置回 `false`、`expires_at` 置为 `null`，保持 `disablesleep 0` 与 `displaysleep` 还原），命令仍返回退出码 `0`，stdout 输出明确提示（`! 当前热压力过高（<pressure>），温度护栏已触发并锁定关闭；请待设备降温后重新运行 lid-awake enable`），stderr 输出温度护栏告警。
- **依赖**：要求 daemon 已运行；若 daemon 未就绪返回退出码 `3`。

#### 3.3.2 `lid-awake disable`

- **作用**：关闭持久防睡策略，恢复默认合盖睡眠行为。
- **行为**：
  - 将持久状态 `enabled` 置为 `false`，清空 `expires_at`；**保留** `on`、`min_battery`、`display_sleep`、`lock_on_lid_close` 与 `thermal_guardrail` 配置。
  - daemon 立即执行 reconcile：
    - 若当前无活跃 `run` 租约，立即执行 `pmset -a disablesleep 0`，并在之前接管过 `displaysleep` 时立即还原用户原有 `displaysleep` 值。
    - 若仍有活跃 `run` 租约，`disablesleep` 与合盖熄屏/锁屏保护保持由租约驱动，CLI 明确提示「已关闭持久策略，但当前仍有 N 个 `run` 任务正在保活，任务结束后将恢复合盖睡眠」。本次 reconcile 的其他非阻塞告警（例如 `displaysleep` 恢复/读取失败）仍须输出到 `stderr`，不得因活跃租约提示提前返回而丢失；命令退出码保持 `0`。
- **幂等性**：在已关闭状态下重复执行 `disable` 仍返回退出码 `0`，且确保无活跃租约时 `SleepDisabled == 0` 且未残留 `displaysleep` 覆写。
- **与温度护栏锁定的交互**：
  - 若当前仍有活跃 `run` 租约且处于温度锁定态，`disable` **不解除**温度锁定（防止 `disable` 意外令正在运行的 `run` 租约绕过温度护栏恢复保活）。
  - 若当前无活跃 `run` 租约，`disable` 视作用户显式确认关闭并清除内存中的温度锁定态（`enabled` 保持 `false`，不开启保活）；若后续在热压力仍 `>= trapping` 时启动 `run` 或 `enable`，护栏仍会立即再次触发并锁定。

#### 3.3.3 `lid-awake config get` 与 `lid-awake config set <key> <value>`

- **定位**：直接读写 daemon 维护的 `state.json`（单一真相，不做独立配置文件）。
- **`lid-awake config get`**：
  - 向 daemon 查询并展示当前持久策略与全局配置：`enabled`、`on`、`min_battery`（及对应的恢复阈值 `min(min_battery+5, 100)`）、`display_sleep`（分钟；`0` 标注「不主动熄灭」）、`lock_on_lid_close`（`on` / `off`）、`thermal_guardrail`（`on` / `off`）、`expires_at`。
  - 退出码 `0`（daemon 未就绪返回 `3`）。
  - 输出样例：
    ```text
    enabled:            true
    on:                 ac
    min_battery:        20% (恢复阈值: 25%)
    display_sleep:      1 分钟 (0 = 不主动熄灭)
    lock_on_lid_close:  on
    thermal_guardrail:  on
    expires_at:         null (一直生效直到 disable)
    ```
- **`lid-awake config set <key> <value>`**：
  - 仅支持以下四个配置键；未知配置键或参数数量不等于 2 返回退出码 `2` 并列出合法键名。
  - 写入均**仅更新对应配置键**，不改变 `enabled`、`on`、`expires_at` 及活跃 `run` 租约；落盘后 daemon 立即执行一次 `Reconcile`。修改 `min-battery`、`display-sleep` 或 `lock-on-lid-close` **不解除**已触发的温度护栏锁定态；将 `thermal-guardrail` 从 `on` 切到 `off` 时，**清除内存中的既有 `thermal_locked` 锁定态但不自动 `enable`**（因为 `off` 模式下护栏不再阻断，用户可自行重新 `lid-awake enable`；若当时仍有活跃 `run` 租约，租约按供电/电量护栏恢复保活）。

| 配置键 | 值类型与范围 | 默认值 | 行为说明 |
|---|---|---|---|
| `min-battery` | 整数 `5..95`（闭区间，单位 `%`） | `20` | `--on battery` 下的低电量暂停阈值；恢复阈值自动为 `min(min_battery + 5, 100)`。修改后立即重新评估低电量护栏。 |
| `display-sleep` | 整数 `0..180`（闭区间，单位分钟） | `1` | 合盖保活期间（无外接屏）通过 `pmset -a displaysleep <分钟>` 设定的显示睡眠时长。`0` 表示**不主动熄灭（保留系统现状）**。若当前已合盖生效中：修改为新的正整数时立即更新 `pmset displaysleep`；修改为 `0` 时立即还原用户原有 `displaysleep`。 |
| `lock-on-lid-close` | 枚举 `on` \| `off`（严格小写，不接受 `true`/`1`/`yes`） | `on` | 合盖保活期间检测到盒盖 `open → closed` 转换（且无外接屏）时是否自动锁屏。修改后仅作用于后续合盖边沿，不因配置修改本身立即锁屏，也不解锁已锁屏幕。 |
| `thermal-guardrail` | 枚举 `on` \| `off`（严格小写，不接受 `true`/`1`/`yes`） | `on` | 控制 §4.2.5 温度护栏开关。`on`（默认）：`heavy` 及以下完全不告警、不干预（正常降频不打扰）；达到 `trapping` / `sleeping` 时打印 warn 并触发强制还原 `displaysleep`、置 `disablesleep 0`、关闭持久策略并锁定不自动恢复。`off`：热压力探测与 `status` 展示照常，任何等级都**不打印护栏 warn、不强制关闭防睡、不置 `thermal_locked`、不关闭持久策略**，合盖保活与远程连接保持不受影响。修改本键不改变 `enabled`、`on`、`expires_at` 及活跃 `run` 租约；从 `on` 切到 `off` 时清除既有内存 `thermal_locked` 锁定态但不自动 `enable`；从 `off` 切回 `on` 后立即执行一次 `Reconcile`（若此时有防睡需求且实时热压力仍 `>= trapping`，立即触发保护并锁定）。 |

- **参数校验失败**：非整数、越界、非法枚举或未知键均返回退出码 `2`，stderr 给出明确合法值与示例命令。

#### 3.3.4 `lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]`

- **作用**：在子进程运行期间向 daemon 申请临时防睡租约（lease），可选携带租约级策略覆盖，子进程结束后自动释放并回收该租约策略。
- **与 `enable` 持久策略的隔离**：
  - `run`（无论前台还是 `--detach`，无论是否携带租约级策略 flag）只向 daemon 申请一个**仅存内存、不落盘**的临时租约，**绝不修改** `enable` 写入的持久策略（`state.Enabled`、`state.On`、`state.ExpiresAt`、`state.MinBattery`、`state.DisplaySleep`、`state.LockOnLidClose`）。
  - 在状态求值 `want_awake = (policy_active || has_active_leases) && guardrails_pass` 中，持久策略与各活跃 `run` 租约作为独立需求源统一参与求值，详见 4.1 节。
  - **租约级策略覆盖与继承规则**：
    - `--on <ac|battery>`：仅覆写本租约的供电生效条件（`ac` 仅插电、`battery` 插电及电池均生效）。未指定时继承全局 `state.On`。
    - `--display-sleep <0..180>`：仅覆写本租约的合盖显示睡眠分钟数（`0` 表示本租约不主动熄灭，与 `config set display-sleep` 语义及范围一致）。未指定时继承全局 `state.DisplaySleep`。
    - `--lock-on-lid-close <on|off>`：仅覆写本租约合盖时是否自动锁屏（严格小写 `on` | `off`，与 `config set lock-on-lid-close` 语义一致）。未指定时继承全局 `state.LockOnLidClose`。
    - **动态继承**：未指定的租约级字段在内存中保持 `null`（未覆盖），每次 `Reconcile` 时动态读取全局 `state.json` 对应字段；显式指定的字段固定为租约值，不受后续全局 `config set` / `enable` 变更影响。
    - **全局护栏边界**：低电量滞回护栏（`min_battery` / `resume_battery`）与温度护栏（`trapping` 及以上锁定关闭）始终**全局生效**，不可通过 `run` 租约绕过或覆盖。`--lock-on-lid-close` 触发时仍沿用既有 root daemon → `launchctl asuser <console_uid>` → `__lock-screen`（`SACLockScreenImmediate`）+ 失败回退链路，安全边界不变。若在 `run` 运行期间触发温度护栏，daemon 立即还原 `displaysleep` 并置 `disablesleep 0`、锁定不自动恢复，但**不强杀**用户子进程；在温度锁定期间新启动的 `run` 仍可登记并运行子进程，但 `want_awake == false`、`reason == "thermal"`，CLI 向 stderr 打印非阻塞告警提示需待降温后重新 `enable`。
    - **自动回收**：子进程退出、`lease stop` 停止或 UDS EOF 断开时，该租约及其策略覆盖立即从内存移除并触发 `Reconcile`；既有持久策略原样保留（未传 `--for` 的策略继续一直生效直到显式 `disable`；传了 `--for` 的策略继续按原 `expires_at` 生效直至到期）。
  - **与合盖熄屏/锁屏的联动**：只要 `want_awake == true`，合盖熄屏与锁屏的有效条件由当前供电条件满足的持久策略（若 `policy_active`）与所有活跃租约按 4.1.2 节合并规则共同决定；当所有租约释放且持久策略未生效（`want_awake == false`）时，daemon 立即还原 `displaysleep` 并置 `disablesleep 0`。
  - `status` 与 `lease list` 均展示活跃租约详情及各租约携带的策略覆盖字段。
- **参数校验**：
  - 在 `--` 之前仅接受 `--detach`、`--on <ac|battery>`、`--display-sleep <0..180>`、`--lock-on-lid-close <on|off>`（均支持 `--flag value` 与 `--flag=value` 写法）以及 `-h` / `--help`。
  - **仍不接受 `--for`**（误带返回退出码 `2`，提示定时保活请使用 `lid-awake enable --for <duration>`）；也不接受 `--min-battery`、已废弃别名（如 `--duration`/`--on-battery`/`--allow-battery`）或其他未知 flag，误带返回退出码 `2`。
  - 租约级 flag 值非法（如 `--on foo`、`--display-sleep -1` / `181` / `abc`、`--lock-on-lid-close true` / `1`）均返回退出码 `2` 并给出合法范围与示例。
  - 必须提供 `--` 及至少一个可执行命令参数；缺少命令时返回退出码 `2`。
- **前台默认模式（未传 `--detach`）与 `SIGHUP` 语义**：
  1. CLI 与 daemon 建立 UDS 长连接，发送 `acquire_lease` 请求（附带客户端 PID、命令摘要、`detached: false` 以及可选的租约 `policy` 覆盖字段）。
  2. daemon 校验 peer 凭证后登记该 lease（记录内核验证的 `owner_uid`、PID 与 `policy`，仅存内存不落盘），触发 reconcile，返回 `lease_acquired`（含 `lease_id` 及当前是否受护栏限制的状态信息；若当前因 `on-battery`/`low-battery` 暂未生效，CLI 向 stderr 打印一行非阻塞警告，仍继续执行子进程）。
  3. CLI 以当前用户身份启动 `<cmd> [args...]`，直连当前进程的 `stdin`/`stdout`/`stderr`。
  4. 信号处理：CLI 捕获 `SIGINT`、`SIGTERM` 并转发给子进程，等待子进程退出。**前台模式不忽略 `SIGHUP`**：当终端关闭或 SSH 会话注销时，前台 CLI 收到 `SIGHUP` 终止（并结束前台会话），UDS 连接随之断开（EOF），daemon 立即回收该 lease（及其租约级策略）并执行 reconcile；此时若无持久策略或其他活跃租约，合盖将恢复睡眠并还原 `displaysleep`。需要跨 SSH 注销/断网保活的场景必须显式使用 `--detach`。
  5. 子进程退出后，CLI 主动关闭 UDS 连接释放租约，并退出：
     - 子进程正常退出：透传其退出码（`0..255`）。
     - 子进程被信号 `S` 终止：按 POSIX 约定返回 `128 + S`。
- **`--detach` 后台模式规格**：
  - **进程脱离与安全边界**：
    - CLI 层通过 **double-fork + `setsid()`** 脱离控制终端（忽略 `SIGHUP`，将 `stdin` 重定向至 `/dev/null`），生成常驻后台的非特权 CLI wrapper 进程，由该 wrapper 保持与 daemon 的 UDS 长连接与 lease，并在本地以当前用户身份拉起并等待 `<cmd> [args...]`。
    - **安全边界不变**：daemon **绝不**替客户端执行任意命令；子进程仍完全由非特权 CLI 进程以当前用户的 UID、环境变量与工作目录启动。
    - （Go 实现说明：由于 Go 运行时为多线程模型，double-fork + setsid 应通过重新 exec 自身内部入口配合 `SysProcAttr{Setsid: true}` 实现，避免多线程进程直接裸调 `fork()` 引发死锁，对外保持与标准 double-fork + setsid 等价的脱离控制终端语义；若用户传入了租约级策略 flag，stage1/wrapper 内部启动参数需完整透传这些策略参数，使后台 wrapper 在 `acquire_lease` 时提交相同策略。）
  - **日志重定向**：
    - 后台子进程的 `stdout` 与 `stderr` 统一重定向至日志文件，默认路径：`~/.lid-awake/logs/run-<lease_id>.log`（其中 `~` 为当前执行用户家目录；目录 `~/.lid-awake/logs` 权限 `0700`，日志文件权限 `0600`）。
    - 日志首行写入本次任务元数据（`lease_id`、`wrapper_pid`、`child_pid`、`command`、`started_at`，有策略覆盖时一并记录），随后记录子进程完整输出。
  - **PID / Lease 标识记录与启动返回**：
    - 后台 wrapper 建立 UDS 长连接并完成 `acquire_lease`（`detached: true` 及可选 `policy`）取得 `lease_id` 后，打开日志文件、以当前用户身份启动 `<cmd> [args...]`，随后通过同一 UDS 连接发送 `update_lease` 上报 `child_pid` 与 `log_path`。
    - 全部就绪后，原前台 CLI 向 stdout 输出启动摘要（包含 `lease_id`、wrapper PID、子进程 PID、策略覆盖摘要（若有）、日志路径及查看/停止命令），并立即以退出码 `0` 返回。
    - PID 与 lease 标识由 daemon 内存中的活跃租约表实时维护（不落盘，避免跨重启残留过期记录），伴随 UDS 连接生命周期自动清理。
  - **查看与停止方式**：
    - 查看活跃任务（含 `lease_id`、wrapper PID、子进程 PID、命令、日志路径与策略覆盖）：
      ```text
      lid-awake lease list
      lid-awake lease list --json
      lid-awake status
      lid-awake status --json
      ```
    - 实时查看任务日志：
      ```text
      tail -f ~/.lid-awake/logs/run-<lease_id>.log
      ```
    - 停止后台任务并释放租约（推荐一等命令，详见 3.3.8 节）：
      ```text
      lid-awake lease stop <lease_id>
      ```
      亦支持直接向 wrapper PID 发送信号（`kill <wrapper_pid>`，wrapper 转发信号给子进程、待其退出后关闭 UDS 释放租约）；若子进程无响应，可执行 `kill -9 <wrapper_pid> <child_pid>`，内核关闭 wrapper 的 UDS 连接后，daemon 立即通过 EOF 回收租约并 reconcile。
- **异常与防残留保证**：
  - UDS EOF 回收兜底对前台与 `--detach` 模式同样生效：若前台 CLI 或 `--detach` wrapper 被 `SIGKILL` 强杀、终端窗口异常关闭或进程崩溃，操作系统内核会立即关闭该 UDS 连接。
  - daemon 读到连接 EOF 后立即移除对应 lease（连同其租约级策略）并执行 reconcile，若无其他生效策略或租约，立即还原 `displaysleep` 并置 `pmset -a disablesleep 0`。
- **并发**：支持同时运行多个 `lid-awake run`（前台与 `--detach` 可任意混跑，且可各自携带不同租约级策略），每个进程持有独立 UDS 连接与独立 lease；多租约冲突按 4.1.2 节合并规则统一求值，所有 lease 均释放且持久策略未生效时才恢复睡眠。
- **前置错误**：若 daemon 未就绪返回退出码 `3`（不启动子进程）；若 `<cmd>` 不存在、无法启动或日志目录创建失败，先释放 lease 再返回退出码 `1`。

#### 3.3.5 `lid-awake status [--verbose] [--json]`

- **作用**：展示当前合盖后是否会睡眠、期望态与系统实际态、护栏状态、合盖熄屏与锁屏的配置值及当前生效状态、以及活跃任务。
- **参数设计**：沿用单个 `--verbose` 开关控制详略（不额外增加 `--brief` 等多档位参数，避免过度设计），配合 `--json` 满足机器可读场景。
- **文本输出模式（默认精简 vs `--verbose` 完整）**：
  - **第一行必须直接回答**：`合盖后：不会睡眠` 或 `合盖后：会睡眠`（默认与 `--verbose` 一致）。
  - **默认精简模式（`lid-awake status`）**：**去掉整段默认标准输出中所有括号里的解释性/诊断性内容**（包括 `（一直生效直到 disable）`、`（--on battery，下限 20% / 恢复 25%，...）`、异常原因里的诊断码 `（on-battery）`/`（low-battery）`/`（thermal）`/`（daemon-stopped）`/`（expired）`/`（config-drift）`、恢复阈值、原始热压力值、`（就绪，...）` 与护栏语义等），每行只保留核心结论；低频/正常就绪状态默认不占首屏篇幅：
    - **始终展示的核心行**：
      - 合盖结论（首行）：仅输出 `合盖后：不会睡眠` 或 `合盖后：会睡眠`（不带括号补充）。
      - 原因与下一步（仅在策略/租约期望保活但当前会睡眠，或 daemon 未运行、发生漂移时展示）：保留本地化原因与可直接复制的下一步命令，**去掉诊断码、恢复阈值与热压力原值等括号内信息**（这些诊断细节仅在 `--verbose` 保留）。具体区分同一原因码下的语义分支：
        - `low-battery`：电量低于下限时输出 `原因：电量 <N>%，低于下限 <M>%`；处于滞回恢复等待期（`battery_percent >= min_battery` 且 `low_battery_paused` 未解除）时输出 `原因：低电量保护暂停，等待充电恢复`，避免出现「电量 22%，低于下限 20%」的矛盾文案；
        - `on-battery`：当 `power_source == "unknown"` 时输出 `原因：无法确认供电状态，暂时停止防睡` 与 `下一步：检查电源状态或重新插拔电源后重试`，避免在未知供电或 `--on battery` 下误报「当前电池供电，策略为仅接电源」。
      - 状态文件未就绪提示（仅 FileVault 登录前尚未加载 `state.json` 即 `daemon_running && !state_loaded` 时展示，五语均无括号）。
      - 电源、电量与盒盖简况：`电源：AC 供电 · 电量 80% · 盒盖：打开`（无外接屏或未知时省略 `外接屏`，仅当检测到在线外接显示器 `external_display == true` 时追加 `· 外接屏：已连接`）。
      - 策略行（仅 daemon 运行时展示）：
        - **无活跃保活任务时**：输出 `生效条件：仅接电源` / `生效条件：插电及电池供电` / `生效条件：未开启`（有定时到期时以 `· 到期：YYYY-MM-DD HH:MM · 剩余 ...` 呈现，不带括号与命令行参数/阈值提示）。
        - **存在活跃保活任务时**：为避免持久策略与租约合并供电条件产生歧义或矛盾（例如持久策略为 `仅接电源` 或 `未开启`，而活跃 `run --on battery` 租约正在电池供电下保活），该行明确标注为 `持久策略：仅接电源` / `持久策略：插电及电池供电` / `持久策略：未开启`，与下方 `保活任务` 行各自独立呈现。
    - **按条件展示的保护/任务行（正常时默认不显示，有任务或非就绪/异常/告警/降级时显示一行简要状态，不带诊断性括号）**：
      - **合盖熄屏**（仅 daemon 运行时）：仅在**非就绪或异常**时显示一行本地化单行摘要（`合盖熄屏：不主动熄灭`、`合盖熄屏：已跳过 · 检测到外接显示器`、`合盖熄屏：异常 · 显示睡眠设置失败`、`合盖熄屏：检测到外部漂移，已自动自愈`），**不直接拼接原始 `pmset` 错误文本或跨行输出**（原始错误留给 `--verbose`、`--json` 与 `stderr` 告警）。正常 `armed`（就绪）、无漂移无错误的正常 `active`（合盖生效中）以及无错误的 `inactive`（首行已明确回答「会睡眠」）默认省略。
      - **合盖锁屏**（仅 daemon 运行时）：仅在**非就绪或异常**时显示一行本地化单行摘要（`合盖锁屏：已关闭`、`合盖锁屏：已跳过 · 检测到外接显示器`、`合盖锁屏：警告 · 系统锁屏已关闭，仅熄屏未锁屏`、`合盖锁屏：警告 · 已回退熄屏锁屏，系统锁屏存在延迟`、`合盖锁屏：警告 · 已回退熄屏，无法确认系统锁屏策略`、`合盖锁屏：失败 · 合盖锁屏触发失败`），**不直接拼接原始 `SACLockScreenImmediate` / `pmset displaysleepnow` 诊断错误文本**（原始错误留给 `--verbose`、`--json` 与 `stderr` 告警）。正常 `armed`（含无告警的最近触发/回退/冷却/无图形用户跳过细节）以及无异常的 `inactive` 默认省略。
      - **保活任务**（仅 daemon 运行时）：正常无活跃任务时默认不显示；存在活跃 `run` 租约（`len(active_leases) > 0`）时显示一行简要状态，包含任务数量、租约 ID 与按 §4.1.2 合并后的租约生效供电条件（`允许电池供电` 或 `仅接电源`，例如 `保活任务：1 个 · lease-1 · 允许电池供电` 或 `保活任务：2 个 · lease-1, lease-2 · 允许电池供电`），**不输出命令参数、PID、日志路径或停止命令**（完整明细见 `--verbose` 或 `lid-awake lease list`）。
      - **温度保护**：正常未触发状态（`nominal` / `moderate` / `heavy` 且未锁定，无论 `thermal-guardrail=on` 或 `off`、在线或离线）默认不显示；仅在**护栏告警/已触发锁定、探测降级或达到高热压力**（`active == true`、`pressure == "unknown"` 或 `pressure` 为 `trapping`/`sleeping`）时显示一行简要状态（**不输出原始热压力等级值与策略说明**，仅在 `--verbose` 保留）：
        - 已触发并锁定：`温度保护：已触发并锁定`
        - 探测降级（`unknown`）：`温度保护：热压力读取失败，已安全降级`（护栏已关闭时：`温度保护：已关闭 · 热压力读取失败`）
        - 护栏已关闭且高热压力（`trapping`/`sleeping`）：`温度保护：已关闭 · 当前热压力过高`（不向 `stderr` 输出护栏告警）
        - daemon 离线且高热压力：`温度保护：当前热压力过高`
  - **完整排障模式（`lid-awake status --verbose`）**：始终输出完整 7 项与全部括号内的解释性/诊断性细节（`--on` 参数与阈值、`一直生效直到 disable`、`外接屏` 状态、就绪/未激活的合盖熄屏与锁屏细节、系统当前 `displaysleep` / 原值 / 锁屏策略 / 最近触发时间与方式、完整活跃租约明细或 `保活任务：无`、完整温度护栏与热压力语义），供排障核对：
    - 供电保护原因与默认模式共用状态判断和核心结论。滞回恢复等待期沿用「低电量保护暂停，等待充电恢复」，未知供电沿用「无法确认供电状态，暂时停止防睡」及检查电源的下一步。详细模式仅追加诊断码，以及当前电量、下限和恢复阈值，不得沿用与核心结论矛盾的旧原因句。五语同步，JSON 与退出码保持不变。
    - **合盖熄屏**：展示 `display_sleep` 配置值、当前生效状态（就绪 / 生效中 / 不主动熄灭 / 未激活 / 已跳过（外接屏） / 异常）以及系统当前 `displaysleep` 分钟数
    - **合盖锁屏**：展示 `lock_on_lid_close` 配置值、当前生效状态（就绪 / 已关闭 / 未激活 / 已跳过（外接屏））、系统锁屏策略（来自 `sysadminctl -screenLock status`），以及最近一次触发/回退/告警信息（若有）
    - **活跃保活任务**：展示全部活跃 `run` 租约明细（`lease_id`、前/后台标记、PID、命令摘要、租约级策略覆盖、日志路径与 `lid-awake lease stop <lease_id>`），无活跃任务时显式输出 `保活任务：无`
    - **温度保护状态行**：无论护栏开启/关闭或 daemon 在线/离线均完整输出当前状态与热压力等级：
      - `thermal-guardrail=on`（默认）：
        - 正常未触发（`nominal` / `moderate` / `heavy`）：`温度保护：已启用（当前热压力：<pressure>；trapping 及以上自动关闭并锁定）`（`heavy` 属正常降频，不告警不干预）
        - 探测失败降级：`温度保护：已启用（当前热压力：unknown，读取失败已安全降级；trapping 及以上自动关闭并锁定）`
        - 已触发并锁定（由 `trapping` / `sleeping` 触发）：`温度保护：已触发并锁定（当前热压力：<pressure>；已关闭防睡且不自动恢复，降温后需运行 lid-awake enable）`（温度已回落至 `trapping` 以下时提示「仍保持关闭且不自动恢复，请运行 lid-awake enable 解除」）
      - `thermal-guardrail=off`（护栏已关闭）：
        - 任意已知热压力（`nominal` / `moderate` / `heavy` / `trapping` / `sleeping`）：`温度保护：已关闭（当前热压力：<pressure>；护栏已关闭，不告警不阻断）`（任何等级均不向 `stderr` 输出护栏告警）
        - 探测失败降级：`温度保护：已关闭（当前热压力：unknown，读取失败已安全降级；护栏已关闭）`（不向 `stderr` 输出护栏告警）
      - daemon 未运行：`温度保护：已启用（后台服务未运行；当前热压力：<pressure>）`
  - **`stderr` 运行告警不变**：无论默认模式还是 `--verbose`，`StatusWarnings`（如显示睡眠失败、锁屏回退警告、锁屏失败、漂移重施加失败、低电量暂停、温度护栏锁定或开启态 `unknown` 降级）仍照常输出到 `stderr`；`--json` 模式下 `stderr` 始终保持为空。
  - **`--json` 与 `--verbose` 组合**：`--json` 已覆盖全部 machine-readable 字段；同时传入 `--json --verbose` 时仍输出完全相同的稳定 JSON Schema（`schema_version: 1`），`stderr` 为空且退出码保持不变。

##### 文本输出样例

**样例 A1：默认精简输出（已开启且生效中、熄屏/锁屏就绪、无保活任务、热压力正常；无论护栏开启或关闭均保持 3 行且无括号）**
```text
合盖后：不会睡眠
电源：AC 供电 · 电量 80% · 盒盖：打开
生效条件：插电及电池供电
```

**样例 A2：默认精简输出（定时到期）**
```text
合盖后：不会睡眠
电源：AC 供电 · 电量 87% · 盒盖：打开
生效条件：仅接电源 · 到期：2026-12-20 22:13 · 剩余 1 小时 47 分
```

**样例 A3：`--verbose` 完整输出（展示完整 7 行与全部括号内诊断/解释细节）**
```text
合盖后：不会睡眠（到期：2026-12-20 22:13，剩余 1 小时 47 分）
电源：AC 供电 · 电量 87% · 盒盖：打开 · 外接屏：无
生效条件：仅接电源（--on ac）
合盖熄屏：1 分钟后熄屏（就绪，当前系统 displaysleep=10 分钟）
合盖锁屏：开启（就绪，系统锁屏策略：立即）
保活任务：无
温度保护：已启用（当前热压力：nominal；trapping 及以上自动关闭并锁定）
```

**样例 B：`--verbose` 已合盖保活中（熄屏已生效 + 已锁屏；默认模式无漂移/告警时仅展示核心 3 行）**
```text
合盖后：不会睡眠（一直生效直到 disable）
电源：AC 供电 · 电量 95% · 盒盖：合上 · 外接屏：无
生效条件：仅接电源（--on ac，一直生效直到 disable）
合盖熄屏：1 分钟后熄屏（生效中，当前 displaysleep=1 分钟，原值 AC 10 / 电池 10 分钟）
合盖锁屏：开启（就绪，最近触发：2026-12-20 18:02，方式：SACLockScreenImmediate）
保活任务：无
温度保护：已启用（当前热压力：nominal；trapping 及以上自动关闭并锁定）
```

**样例 C：已连接外接显示器（默认模式追加外接屏状态，并展示被跳过的熄屏与锁屏简要状态）**
```text
合盖后：不会睡眠
电源：AC 供电 · 电量 100% · 盒盖：合上 · 外接屏：已连接
生效条件：仅接电源
合盖熄屏：已跳过 · 检测到外接显示器
合盖锁屏：已跳过 · 检测到外接显示器
```

**样例 D：已关闭合盖熄屏与锁屏（`display-sleep=0`、`lock-on-lid-close=off`；非就绪：默认模式展示简要状态）**
```text
合盖后：不会睡眠
电源：AC 供电 · 电量 82% · 盒盖：打开
生效条件：仅接电源
合盖熄屏：不主动熄灭
合盖锁屏：已关闭
```

**样例 E1：锁屏触发失败回退 `pmset displaysleepnow` 且系统锁屏策略为关闭（默认模式输出本地化单行摘要，原始诊断留给 `--verbose`/`--json`/`stderr`）**
```text
合盖后：不会睡眠
电源：AC 供电 · 电量 90% · 盒盖：合上
生效条件：仅接电源
合盖锁屏：警告 · 系统锁屏已关闭，仅熄屏未锁屏
```

**样例 E2：合盖熄屏与锁屏双重失败（默认模式仅输出本地化单行摘要，不含原始错误括号或换行；原始错误留给 `--verbose`/`--json`/`stderr`）**
```text
合盖后：不会睡眠
电源：AC 供电 · 电量 90% · 盒盖：合上
生效条件：仅接电源
合盖熄屏：异常 · 显示睡眠设置失败
合盖锁屏：失败 · 合盖锁屏触发失败
```

**样例 F1：已开启但当前电池供电（默认模式无诊断码括号；`--verbose` 展示诊断码与完整行）**
```text
合盖后：会睡眠
原因：当前电池供电，策略为仅接电源
下一步：接上电源后自动生效，或运行 lid-awake enable --on battery
电源：电池供电 · 电量 68% · 盒盖：打开
生效条件：仅接电源
```

**样例 F2：无法确认供电状态（`power_source == unknown`，无论 `--on ac` 或 `--on battery` 均保守暂停防睡）**
```text
合盖后：会睡眠
原因：无法确认供电状态，暂时停止防睡
下一步：检查电源状态或重新插拔电源后重试
电源：未知 · 电量 80% · 盒盖：打开
生效条件：插电及电池供电
```

**样例 G1：`--on battery` 触发低电量保护（电量低于下限；默认模式无恢复阈值与诊断码括号）**
```text
合盖后：会睡眠
原因：电量 18%，低于下限 20%
下一步：接通电源充电后自动恢复
电源：电池供电 · 电量 18% · 盒盖：打开
生效条件：插电及电池供电
```

**样例 G2：`--on battery` 低电量保护暂停后充电中，电量已高于下限但尚未达到恢复阈值（滞回等待恢复）**
```text
合盖后：会睡眠
原因：低电量保护暂停，等待充电恢复
下一步：接通电源充电后自动恢复
电源：电池供电 · 电量 22% · 盒盖：打开
生效条件：插电及电池供电
```

**样例 H1：持久策略 `--on ac` 与带 `--on battery` 覆盖的活跃任务并存（电池供电下由租约保活，明确区分持久策略与任务供电条件）**
```text
合盖后：不会睡眠
电源：电池供电 · 电量 80% · 盒盖：打开
持久策略：仅接电源
保活任务：1 个 · lease-1 · 允许电池供电
```

**样例 H2：已执行 `disable` 关闭持久策略，但仍有活跃 `run --on battery` 租约维持保活**
```text
合盖后：不会睡眠
电源：电池供电 · 电量 80% · 盒盖：打开
持久策略：未开启
保活任务：1 个 · lease-1 · 允许电池供电
```

**样例 I：daemon 未运行（默认模式无诊断码括号，热压力正常时省略温度保护行；`--verbose` 展示诊断码与完整热压力）**
```text
合盖后：会睡眠
原因：后台服务未运行
下一步：运行 sudo lid-awake install 安装并启动服务
电源：AC 供电 · 电量 100% · 盒盖：打开
```

**样例 J：温度护栏已触发并锁定（温度已回落至 `nominal` 仍保持关闭，不自动恢复；默认模式无诊断码与热压力原值括号）**
```text
合盖后：会睡眠
原因：已触发温度保护并锁定关闭，不自动恢复
下一步：确认设备已降温后运行 lid-awake enable 重新开启
电源：AC 供电 · 电量 90% · 盒盖：打开
生效条件：未开启
温度保护：已触发并锁定
```

**样例 K：`thermal-guardrail=off` 且当前热压力达到 `trapping`（高热压力在默认模式展示简要状态，不告警不阻断，合盖仍不睡眠）**
```text
合盖后：不会睡眠
电源：AC 供电 · 电量 90% · 盒盖：合上
生效条件：仅接电源
温度保护：已关闭 · 当前热压力过高
```

> 当 daemon 不可达时，`status` 仍应直接读取本机只读系统状态（`pmset -g`、`pmset -g batt`、`ioreg`、外接屏状态、`sysadminctl -screenLock status`、`notifyutil -g com.apple.system.thermalpressurelevel`），以 `daemon-stopped` 呈现，并返回退出码 `3`（`--json` 输出有效 JSON 后返回退出码 `3`，方便脚本判断服务不可用同时拿到诊断信息）。

##### JSON 输出规范（`lid-awake status --json`）

保持 `schema_version: 1` 及全部 6 个既有顶层键（`schema_version`、`will_sleep_on_lid_close`、`effective`、`desired`、`actual`、`guardrails`）与既有字段名/语义不变，采用向后兼容的增量字段扩展，字段名统一使用 `snake_case`：

```json
{
  "schema_version": 1,
  "will_sleep_on_lid_close": false,
  "effective": {
    "awake": true,
    "reason": null,
    "drift_detected": false,
    "last_drift_at": null,
    "display_sleep": {
      "managed": false,
      "target_minutes": 1,
      "state": "armed",
      "drift_detected": false,
      "last_error": null
    },
    "lock_on_lid_close": {
      "state": "armed",
      "last_triggered_at": null,
      "last_method": null,
      "last_outcome": null,
      "last_error": null,
      "fallback_warning": null
    }
  },
  "desired": {
    "enabled": true,
    "on": "ac",
    "min_battery": 20,
    "resume_battery": 25,
    "display_sleep": 1,
    "lock_on_lid_close": true,
    "thermal_guardrail": "on",
    "expires_at": "2026-12-20T14:13:00Z",
    "active_leases": [
      {
        "id": "lease-1",
        "pid": 48210,
        "child_pid": 48211,
        "command": "make -j8",
        "detached": false,
        "log_path": null,
        "started_at": "2026-12-20T12:10:00Z",
        "policy": {
          "on": null,
          "display_sleep": null,
          "lock_on_lid_close": null
        }
      },
      {
        "id": "lease-2",
        "pid": 51020,
        "child_pid": 51024,
        "command": "rsync -av ./data remote:/backup",
        "detached": true,
        "log_path": "/Users/alice/.lid-awake/logs/run-lease-2.log",
        "started_at": "2026-12-20T12:15:00Z",
        "policy": {
          "on": "battery",
          "display_sleep": 0,
          "lock_on_lid_close": false
        }
      }
    ]
  },
  "actual": {
    "daemon_running": true,
    "state_loaded": true,
    "sleep_disabled": true,
    "display_sleep_minutes": 10,
    "original_display_sleep": {
      "ac": 10,
      "battery": 10
    },
    "power_source": "ac",
    "battery_percent": 87,
    "lid_state": "open",
    "external_display": false,
    "screen_lock_policy": {
      "mode": "immediate",
      "delay_seconds": 0
    },
    "thermal_pressure": "nominal"
  },
  "guardrails": {
    "low_battery_paused": false,
    "thermal": {
      "supported": true,
      "enabled": true,
      "active": false,
      "pressure": "nominal",
      "note": "已启用（trapping 及以上触发保护并锁定，不自动恢复）"
    }
  }
}
```

**新增字段与枚举说明**：

- **`desired.display_sleep`**：整数（`0..180`，默认 `1`），配置的合盖后显示睡眠分钟数（`0` = 不主动熄灭）。
- **`desired.lock_on_lid_close`**：布尔值（默认 `true`），配置的合盖是否自动锁屏开关。
- **`desired.thermal_guardrail`**：字符串枚举（`"on"` | `"off"`，默认 `"on"`），配置的温度护栏强制保护开关。
- **`effective.display_sleep`**：
  - `managed`：布尔值，当前系统 `pmset displaysleep` 是否正处于 `lid-awake` 接管覆写状态。
  - `target_minutes`：整数，当前合并后的有效目标显示睡眠分钟数（由生效中的持久策略与活跃租约按 4.1.2 节合并规则得出；无活跃需求源时等于全局 `desired.display_sleep`）。
  - `state`：枚举：
    - `"disabled"`：合并后的有效 `display_sleep == 0`（不主动控制，保留现状）。
    - `"inactive"`：当前不处于防睡生效态（`want_awake == false`）或 daemon 未运行。
    - `"armed"`：`want_awake == true`、合并后的有效 `display_sleep > 0`、无外接屏且盒盖打开（合盖后立即生效）。
    - `"active"`：`want_awake == true`、合并后的有效 `display_sleep > 0`、无外接屏且盒盖已合上，已施加 `pmset -a displaysleep <N>`。
    - `"skipped-external-display"`：检测到在线外接显示器，跳过覆写 `displaysleep`。
    - `"error"`：施加或还原 `pmset displaysleep` 失败（详情见 `last_error`）。
  - `drift_detected`：布尔值，在 `active` 期间是否检测到系统 `displaysleep` 被外部修改。
  - `last_error`：字符串或 `null`。
- **`effective.lock_on_lid_close`**：
  - `state`：枚举：
    - `"disabled"`：合并后的有效 `lock_on_lid_close == false`。
    - `"inactive"`：`want_awake == false` 或 daemon 未运行。
    - `"armed"`：`want_awake == true`、合并后的有效 `lock_on_lid_close == true` 且无外接屏（合盖边沿将触发锁屏）。
    - `"skipped-external-display"`：检测到在线外接显示器，合盖将跳过锁屏。
  - `last_triggered_at`：RFC3339 UTC 字符串或 `null`，最近一次合盖锁屏尝试时间。
  - `last_method`：`"sac"` | `"fallback-displaysleepnow"` | `null`。
  - `last_outcome`：枚举或 `null`：
    - `"locked"`：`SACLockScreenImmediate` 执行成功。
    - `"fallback-locked"`：`SACLockScreenImmediate` 失败后回退 `pmset displaysleepnow` 成功，且系统锁屏策略为 `immediate` 或 `delay`。
    - `"fallback-display-only"`：回退 `pmset displaysleepnow` 成功，但系统锁屏策略为 `off`（仅熄屏未锁屏）。
    - `"skipped-external-display"`：因检测到外接屏跳过锁屏。
    - `"skipped-no-console-user"`：因当前无活跃控制台图形登录用户（已在登录界面）跳过锁屏。
    - `"skipped-cooldown"`：因处于防抖冷却期内跳过重复锁屏。
    - `"failed"`：主路径与回退路径均执行失败。
  - `last_error`：字符串或 `null`。
  - `fallback_warning`：字符串或 `null`；触发回退且系统 `screen_lock_policy.mode` 为 `delay` 或 `off` 时填充安全提示。
- **`actual.display_sleep_minutes`**：整数或 `null`，当前 `pmset -g` 生效的 `displaysleep` 分钟数（探测失败为 `null`）。
- **`actual.original_display_sleep`**：对象 `{"ac": <int>, "battery": <int>}` 或 `null`，安装时记录的原始 `displaysleep` 值（离线模式或旧版未记录快照时为 `null`）。
- **`actual.external_display`**：布尔值或 `null`，当前是否存在在线外接显示器（探测失败为 `null`，状态机按 `false` 安全降级）。
- **`actual.screen_lock_policy`**：对象 `{"mode": "...", "delay_seconds": <int>}`，来自 `sysadminctl -screenLock status`：
  - `mode`：`"immediate"` | `"delay"` | `"off"` | `"unknown"`。
  - `delay_seconds`：整数（仅 `mode == "delay"` 时为正整数秒数，其余为 `0`）。

**既有字段说明（保持向后兼容，增量扩展）**：
- **`desired.active_leases[]`**：保留全部既有字段 `id`（即 `lease_id`）、`pid`（wrapper 进程 PID）、`child_pid`、`command`、`detached`、`log_path`、`started_at`，并增量新增 `policy` 对象：
  - `policy.on`：`"ac"` | `"battery"` | `null`（`null` 表示未覆盖，继承全局 `desired.on`）。
  - `policy.display_sleep`：整数 `0..180` | `null`（`null` 表示未覆盖，继承全局 `desired.display_sleep`）。
  - `policy.lock_on_lid_close`：布尔值 | `null`（`null` 表示未覆盖，继承全局 `desired.lock_on_lid_close`）。
  - `policy` 键始终为对象（不省略、不为 `null`），确保旧客户端忽略未知字段向后兼容、新客户端可直接稳定读取。
- **`effective.reason` 枚举值**：`"thermal"` | `"on-battery"` | `"low-battery"` | `"expired"` | `"daemon-stopped"` | `"config-drift"` | `null`（仅归因系统防睡状态，不因单次锁屏或 `displaysleep` 告警改变 `will_sleep_on_lid_close`）。
- **`actual.state_loaded`**：布尔值（FileVault 登录前为 `false`）。
- **`actual.power_source`**：`"ac"` | `"battery"` | `"unknown"`。
- **`actual.lid_state`**：`"open"` | `"closed"` | `"unknown"`。
- **`actual.thermal_pressure`**：`"nominal"` | `"moderate"` | `"heavy"` | `"trapping"` | `"sleeping"` | `"unknown"`（通过 `notifyutil -g com.apple.system.thermalpressurelevel` 实时读取；探测失败或超时安全降级为 `"unknown"`）。
- **`guardrails.thermal`**：
  - `supported`：固定为 `true`（无论 daemon 在线或离线，`CGO_ENABLED=0` 构建下真实可用）。
  - `enabled`：布尔值，`true` 表示温度护栏处于开启态（`thermal_guardrail == "on"`），`false` 表示已显式关闭（`thermal_guardrail == "off"`，不告警不阻断）。离线模式默认 `true`。
  - `active`：布尔值，`true` 表示温度护栏已触发并处于锁定态（即使温度回落也保持 `true`，直至显式解除）；`enabled == false`、离线模式或未触发时恒为 `false`。
  - `pressure`：与 `actual.thermal_pressure` 一致的实时探测等级（`"nominal"`..`"sleeping"` 或 `"unknown"`）。
  - `note`：人类可读状态说明（区分 `enabled=true` 下的正常未触发/探测降级/已触发锁定，`enabled=false` 下的护栏已关闭正常/探测降级，以及 daemon 离线模式）。

#### 3.3.6 `lid-awake install` 与 `lid-awake uninstall`

- **权限要求**：默认 `install` 与 `uninstall` 均需管理员权限（`sudo`）执行；`install --idempotent` 与 Formula 钩子入口 `install --from-brew` 先执行只读已加载检测（已加载时安全跳过 `bootstrap`，无需提权；未加载且非 root 时不尝试提权，详见 §13.2 与 §13.4）。
- **`lid-awake install` 流程**：
  1. 校验运行平台为 macOS Apple Silicon（`runtime.GOOS == "darwin"` 且 `runtime.GOARCH == "arm64"`），不满足时返回退出码 `3` 并说明原因。
  2. **解析并传递用户家目录与 UID**：安装时由非特权 CLI / `SUDO_UID` 解析当前执行安装的管理员用户家目录、UID/GID，得到目标状态文件绝对路径 `~/.lid-awake/state.json`（禁止解析为 root 家目录），连同 UID/GID 持久化到 root 私有引导配置 `/var/db/lid-awake/daemon.json`。若缺少提权权限，输出可执行提示（`请使用管理员权限运行：sudo lid-awake install`）并返回退出码 `3`。
  3. **快照安装前 `displaysleep` 值**：
     - 读取系统当前 `pmset -g custom`，分别提取 `AC Power` 与 `Battery Power` 的 `displaysleep` 分钟数（若某项缺失则回退至 `pmset -g` 的 `displaysleep`；若读取失败则记录日志，不阻断安装，但 `original_display_sleep` 置为 `null` 并提示用户）。
     - **重装保护**：若 `/var/db/lid-awake/daemon.json` 已存在且包含有效的 `original_display_sleep`，重复执行 `sudo lid-awake install` 时**保留既有 `original_display_sleep`**（以及未完成的 `display_sleep_override_active` 状态），避免在 `displaysleep` 处于覆写态时重装把 `1` 误存为安装前原值。
  4. 确保 `~/.lid-awake` 目录存在，归该管理员用户所有（`uid:gid`），权限 `0700`。
  5. **原子部署 root 管理的固定 daemon 二进制**：校验 `/Library/Application Support/lid-awake` 目录链不含符号链接且属 `root:wheel`、权限 `0755`（非组/全局可写），将当前经管理员显式执行的 `lid-awake` 二进制通过同目录临时文件 → `chmod 0755` → `chown root:wheel` → `fsync` → `os.Rename` 原子部署至 `/Library/Application Support/lid-awake/lid-awake`（并尽力对父目录 `fsync`）；随后写入 `/Library/LaunchDaemons/com.lid-awake.daemon.plist`（权限 `0644`，属主 `root:wheel`），其 `ProgramArguments` 固定引用 `["/Library/Application Support/lid-awake/lid-awake", "daemon"]`（绝不引用 Homebrew `opt`/Cellar 或其他非 root 可写路径，详见 §13.3）。
  6. 若服务已加载，先 `launchctl bootout system/com.lid-awake.daemon`（忽略未加载错误），随后**短暂等待卸载完成**（实现层使用可注入等待函数以便单测）再执行 `launchctl bootstrap system /Library/LaunchDaemons/com.lid-awake.daemon.plist`。若 `bootstrap` 因旧服务尚未卸载干净返回 `EIO` / `exit status 5`（如 `Bootstrap failed: 5: Input/output error`），**重试一次**（先再执行 `bootout` 忽略未加载错误、短暂等待后再执行 `bootstrap`）；非 `EIO` / `exit status 5` 错误不重试直接失败；重试仍失败则返回明确错误（保留原 `launchctl` 输出与日志路径 `/var/log/lid-awake.log`），返回退出码 `1`。
  7. 轮询等待 `/var/run/lid-awake.sock` 就绪并通过 `ping` 健康检查（超时如 5s 失败则返回退出码 `1` 并提示查看日志）。
  8. **仅首次安装**默认处于 `enabled=false`（不自动开启防睡，默认配置为 `display_sleep=1`、`lock_on_lid_close=on`、`min_battery=20`）；重复执行 `install` 会保留既有 `~/.lid-awake/state.json` 的持久策略与 `enabled` 状态。安装成功提示必须根据实际 `state.json` 的 `enabled` 状态输出（覆盖五种语言变体；文件不存在、不可读或损坏时降级为默认关闭文案），不得无条件提示「当前处于关闭状态」：
     - `enabled=false`（含首次安装或降级）：提示当前默认处于关闭状态（`display-sleep=1`、`lock-on-lid-close=on`），运行 `lid-awake enable` 开启合盖防睡。
     - `enabled=true`（重装且已有持久策略开启）：明确提示既有持久防睡策略已保留、当前处于开启状态，无需重复执行 `lid-awake enable`。
- **`lid-awake uninstall` 流程（顺序强制写死，严禁颠倒）**：
  1. **强制执行 `pmset -a disablesleep 0`**，确保无论 daemon 状态如何，系统先恢复默认合盖睡眠。若失败，立即向 stderr 报错并给出手动恢复命令 `sudo pmset -a disablesleep 0`，返回退出码 `1`（中止后续卸载步骤）。
  2. **恢复安装前 `displaysleep` 值**：读取 `/var/db/lid-awake/daemon.json` 中保存的 `original_display_sleep`（先加载到内存，避免后续清理删除）：
     - 若存在 `original_display_sleep`：当 `ac == battery` 时执行 `pmset -a displaysleep <ac>`；当 `ac != battery` 时分别执行 `pmset -c displaysleep <ac>` 与 `pmset -b displaysleep <battery>`。
     - 若恢复 `displaysleep` 的 `pmset` 调用失败：向 stderr 报错并给出可直接复制执行的手动恢复命令（如 `sudo pmset -c displaysleep <ac> && sudo pmset -b displaysleep <battery>`），返回退出码 `1`。
     - 若 `daemon.json` 不存在或缺少 `original_display_sleep`（例如从旧 MVP 升级未重装）：跳过盲目覆盖。该字段可能表示旧状态或未记录快照，不应断言当前 displaysleep 读取失败；应提示「无法自动确认原始值，卸载可能无法还原；如需调整请手动执行 `sudo pmset -a displaysleep <分钟>`」，继续执行后续卸载步骤。
  3. 执行 `launchctl bootout system/com.lid-awake.daemon` 停止并卸载后台服务（若未加载则继续）。
  4. 删除 `/Library/LaunchDaemons/com.lid-awake.daemon.plist`、`/Library/Application Support/lid-awake/lid-awake`（及空目录 `/Library/Application Support/lid-awake`）、`/var/run/lid-awake.sock`、`/var/db/lid-awake/daemon.json`（及空目录 `/var/db/lid-awake`），以及该管理员用户家目录下的 `~/.lid-awake/state.json`（及空目录 `~/.lid-awake`）。
  5. 输出卸载完成确认（明确说明已恢复默认合盖睡眠与原始 `displaysleep` 设置）。即使卸载前处于温度护栏锁定态，上述固定顺序与还原行为完全不变。

#### 3.3.7 `lid-awake version` 与 `lid-awake upgrade [tag]`

- **`lid-awake version`**：输出版本号、Git Commit、构建日期及目标平台，例如：`lid-awake v0.2.0 (commit abc1234, built 2026-12-20, darwin/arm64)`，退出码 `0`。
- **`lid-awake upgrade [tag]`**（亦接受 `update` 作为别名）：
  - **作用**：对接 GitHub 仓库 `fimreal/lid-awake` 的 Releases（对齐 QEST-249 `.github/workflows/release.yml` 产物规范），查询目标版本、下载并校验 `SHA256SUMS`、原子替换当前可执行文件，并保留旧版本副本以便回滚。
  - **参数**：
    - 不带 `tag`：查询最新稳定 Release（`GET https://api.github.com/repos/fimreal/lid-awake/releases/latest`）。
    - 带 `tag`（如 `v0.2.0`）：查询指定标签 Release（`GET https://api.github.com/repos/fimreal/lid-awake/releases/tags/<tag>`），**支持升级与降级（回退）**。
    - `tag` 必须为非空合法标签字符串（禁止包含 `/`、`\`、`..`、空白或控制字符）；传入非法 `tag`、多余位置参数或未知 flag 返回退出码 `2`。
    - 支持 `-h` / `--help` 输出帮助并返回退出码 `0`。
  - **前置环境与安装方式检查**：
    1. **平台校验**：当前 Release 仅提供 Apple Silicon macOS（`darwin/arm64`）产物；在非 `darwin/arm64` 平台运行时返回退出码 `3` 并说明原因。
    2. **Homebrew 安装检测**：解析当前二进制路径及其符号链接真实路径（`filepath.EvalSymlinks`），若位于 Homebrew 托管目录（如 `/opt/homebrew/Cellar/`、`/usr/local/Cellar/`、`/opt/homebrew/opt/lid-awake/`、`/usr/local/opt/lid-awake/` 或路径包含 `/Cellar/lid-awake/`），**拒绝自行覆写二进制**，输出提示「检测到当前 `lid-awake` 通过 Homebrew 安装，请使用 `brew upgrade lid-awake` 升级。」，返回退出码 `3`。
  - **版本对比逻辑（`internal/version`）**：
    - 解析并比较当前构建的 `Version`（及 `Commit`）与目标 Release 的 `tag_name`（及有效 16 进制 commit SHA）：
    - **不带 `tag`（升级至最新）**：
      - 当前为正式版本且与 `latest` 相等（或非 dirty 构建且 commit 匹配）：输出「当前已是最新版本（`<version>`），无需更新。」且**不下载任何产物**，返回退出码 `0`。
      - 当前为可比较语义版本且高于 `latest`：不自动降级、不下载，输出提示「当前版本（`<cur>`）已高于最新 Release（`<latest>`）；如需切换至指定版本，请运行 `lid-awake upgrade <tag>`。」，返回退出码 `0`。
      - 当前版本低于 `latest`，或为开发/脏构建（如 `v0.1.0-dev`、`-dirty`、非精确 tag 的 commit 构建）：执行下载升级。
    - **带 `tag`（指定版本升/降级）**：
      - 若当前已是完全相同的目标版本（且非 `-dirty`）：输出「当前已是目标版本 `<tag>`，无需重复下载。」且不下载，返回退出码 `0`。
      - 目标版本低于当前版本时允许降级（回退），并在输出中标明「降级」。
  - **产物匹配、下载与校验（对齐 QEST-249）**：
    - 压缩包资产名：`lid-awake_<tag>_darwin_arm64.tar.gz`（其中 `<tag>` 为 Release `tag_name`）。
    - 校验文件资产名：`SHA256SUMS`（`shasum -a 256` 标准格式：`<64位hex>  <filename>`）。
    - Release 缺少匹配 `darwin_arm64` 压缩包或缺少 `SHA256SUMS`：返回退出码 `1`，提示检查对应 Release 资产列表。
    - 网络/API 请求支持环境变量 `GITHUB_TOKEN`（可选，避免未认证 60 次/小时限流；绝不输出令牌内容）；发生网络不可达、超时、HTTP 404（目标 tag 不存在）、HTTP 403/429（API 限流）或 5xx 时，返回退出码 `1` 并给出可执行排查提示。
    - 下载压缩包与 `SHA256SUMS` 后，计算压缩包 SHA-256 并与 `SHA256SUMS` 中对应条目标记严格比对（大小写不敏感）；若条目缺失或哈希不一致，**立即中止并清理临时文件，绝不修改现有二进制**，返回退出码 `1`。
    - 从已校验通过的 `.tar.gz` 中安全提取 `lid-awake` 普通文件（拦截路径穿越 `..` / 绝对路径，并限制最大解压体积防止炸弹包）。
  - **权限校验、原子替换与旧副本备份**：
    1. **写权限检查**：在解析后的目标二进制所在目录创建临时文件探针；若无写权限（`EACCES` / `EPERM` / 只读文件系统），在下载前或替换前返回退出码 `3`，提示「权限不足：无法写入 `<dir>`。请使用管理员权限运行：`sudo lid-awake upgrade [tag]`」。
    2. **旧副本备份**：替换前在目标同目录将当前旧二进制原子备份为 `<target>.bak`（写入同目录临时备份文件 → 保留原权限 → `fsync` → `rename` 至 `<target>.bak`），确保替换失败时旧二进制完好且升级后可随时手动回滚（`mv <target>.bak <target>`）。
    3. **同目录原子替换**：将新二进制写入目标同目录临时文件（`.lid-awake-upgrade-*.tmp`）→ 继承原权限并确保可执行位（至少 `0755`）→ `fsync` → `os.Rename(tmp, target)` → 对父目录尽力 `fsync`。
    4. **用户数据保护**：整个升级流程**绝不删除或修改** `~/.lid-awake`（`state.json`、`logs/`）与 `/var/db/lid-awake/daemon.json`。
  - **Daemon 运行态提示与不自动 `install`**：
    - `upgrade` **绝不自动执行 `lid-awake install`**，也不自动重启 LaunchDaemon。
    - 升级前通过 UDS `ping` 检测 daemon 是否正在运行：若检测到 daemon 正在运行，虽采用同目录 `rename` 原子替换（避免覆写正在执行的 inode），但后台进程仍运行已部署在 `/Library/Application Support/lid-awake/lid-awake` 的旧版二进制；CLI 必须显式给出提示，建议升级完成后按需运行 `sudo lid-awake install` 将新版原子部署到 root 托管路径并重启后台服务（单靠 `launchctl kickstart` 不会替换已部署的 daemon 二进制），并说明不会影响 `~/.lid-awake` 配置与状态。
  - **macOS 签名与 Gatekeeper 提示**：
    - GitHub Release 产物当前仅做 ad-hoc 签名（未 Apple Developer ID 签名/未公证，见 QEST-249），替换后首次运行可能触发 macOS Gatekeeper 拦截。
    - 升级成功输出中必须明确包含：升级前后版本、目标二进制路径、旧版本备份路径及回滚命令，以及 Gatekeeper 解除提示（在 Finder 右键打开，或在终端执行 `xattr -d com.apple.quarantine <target>`）。

#### 3.3.8 `lid-awake lease list [--json]` 与 `lid-awake lease stop <lease_id>`

- **定位**：为活跃 `run` 租约（尤其是 `--detach` 后台租约）提供一等查询与停止入口，替代依赖手工检索 PID / 日志文件与 `kill` 的操作，且不改变既有保活与 UDS EOF 回收语义。
- **子命令路由**：
  - `lid-awake lease`（无子命令）与 `lid-awake lease --help` / `lid-awake help lease` 等价，输出 `lease` 帮助信息，退出码 `0`。
  - 传入非 `list` / `stop` 的子命令返回退出码 `2` 并列出支持的子命令。
- **`lid-awake lease list [--json]`**：
  - **作用**：通过 IPC `lease_list` 获取并列出 daemon 当前内存中的所有活跃 `run` 租约（按 `started_at` 升序、`id` 字典序稳定排序，与 `status --json` 的 `desired.active_leases` 一致）。
  - **参数**：仅支持 `--json` 及 `-h` / `--help`；传入其他参数返回退出码 `2`。
  - **默认文本输出（退出码 `0`）**：
    - 无活跃租约时输出：`当前无活跃保活租约。`
    - 有活跃租约时逐条输出 `id`、模式（`[前台]` / `[后台]`）、`pid` / `child_pid`、`started_at`、`command`、`log_path`（后台模式）、策略覆盖（未覆盖显示 `继承全局`，有覆盖时列出覆盖项如 `--on battery, --display-sleep 0`），以及停止提示 `lid-awake lease stop <lease_id>`。
    - 输出样例：
      ```text
      活跃保活租约（2 个）：
        - lease-1 [前台] PID 48211 (wrapper 48210) · make -j8
          启动时间：2026-12-21 20:10:00 · 策略：继承全局
          停止：lid-awake lease stop lease-1
        - lease-2 [后台] PID 51024 (wrapper 51020) · rsync -av ./data remote:/backup
          启动时间：2026-12-21 20:15:00 · 策略覆盖：--on battery, --display-sleep 0, --lock-on-lid-close off
          日志：/Users/alice/.lid-awake/logs/run-lease-2.log
          停止：lid-awake lease stop lease-2
      ```
  - **`--json` 输出（退出码 `0`）**：
    - 复用 `status --json` 中 `desired.active_leases` 的完全一致的租约条目结构（`id`、`pid`、`child_pid`、`command`、`detached`、`log_path`、`started_at`、`policy`），外层以 `schema_version` 与 `leases` 数组包装（无活跃租约时 `leases` 为空数组 `[]`，不为 `null`）：
      ```json
      {
        "schema_version": 1,
        "leases": [
          {
            "id": "lease-1",
            "pid": 48210,
            "child_pid": 48211,
            "command": "make -j8",
            "detached": false,
            "log_path": null,
            "started_at": "2026-12-21T12:10:00Z",
            "policy": {
              "on": null,
              "display_sleep": null,
              "lock_on_lid_close": null
            }
          },
          {
            "id": "lease-2",
            "pid": 51020,
            "child_pid": 51024,
            "command": "rsync -av ./data remote:/backup",
            "detached": true,
            "log_path": "/Users/alice/.lid-awake/logs/run-lease-2.log",
            "started_at": "2026-12-21T12:15:00Z",
            "policy": {
              "on": "battery",
              "display_sleep": 0,
              "lock_on_lid_close": false
            }
          }
        ]
      }
      ```
  - **依赖**：要求 daemon 已运行且调用方通过 `LOCAL_PEERCRED` 校验；daemon 不可达或凭证无效返回退出码 `3`。
- **`lid-awake lease stop <lease_id>`**：
  - **作用**：按 `lease_id` 经 IPC `lease_stop` 通知 daemon 释放指定活跃租约并终止对应的 CLI wrapper 与子进程，返回明确执行结果。
  - **参数**：必须恰好提供 1 个非空 `<lease_id>`（或 `-h` / `--help`）；缺少 `<lease_id>`、参数过多或携带未知 flag 返回退出码 `2`。
  - **鉴权规则（`LOCAL_PEERCRED`）**：
    1. 连接层校验调用方 `LOCAL_PEERCRED` 合法性（拒绝匿名/`nobody`/无效凭证，返回 IPC `unauthorized` → CLI 退出码 **`3`**）。
    2. 按 `lease_id` 查找活跃租约：若不存在，返回 IPC `not_found` → CLI 退出码 **`1`**，stderr 提示「未找到活跃租约 `<lease_id>`（可能已结束）。运行 `lid-awake lease list` 查看当前活跃租约。」。
    3. 归属校验：仅允许 **`cred.UID == lease.owner_uid`（租约归属用户本人）或 `cred.UID == 0`（`root`）** 停止该租约；若属于其他用户，返回 IPC `forbidden` → CLI 退出码 **`3`**，stderr 提示「权限不足：租约 `<lease_id>` 不属于当前用户。如需强制停止，请使用管理员权限运行：`sudo lid-awake lease stop <lease_id>`」。
  - **停止与进程终止行为**：
    1. 鉴权通过后，daemon 立即从内存活跃租约表注销该 `lease_id` 并执行 `Reconcile`（不修改全局 `state.json`；若无其他生效持久策略或活跃租约，立即还原 `displaysleep` 并置 `disablesleep 0`）。
    2. daemon 在发送信号前校验目标进程属主 UID 与 `lease.owner_uid` 一致（防止 PID 复用误杀），随后优先向 wrapper 进程（`lease.pid`）发送 `SIGTERM`（wrapper 捕获后转发给子进程完成清理与日志刷盘）；若 `lease.pid` 已不存在但 `lease.child_pid` 仍存活且 UID 匹配，则向 `child_pid` 发送 `SIGTERM`。
    3. daemon 等待短宽限期（默认 `2s`）：
       - 宽限期内进程退出：返回 `stopped: true, signal: "SIGTERM", process_exited: true`；
       - 进程在发送前已自行退出（`ESRCH`）：仍视为幂等停止成功，返回 `stopped: true, signal: null, process_exited: true`；
       - 宽限期满仍存活：升级发送 `SIGKILL` 给 wrapper 与记录的 `child_pid`（同样校验 UID 匹配），返回 `stopped: true, signal: "SIGKILL", process_exited: <bool>`。
    4. daemon 主动关闭该租约关联的原长连接（并避免连接关闭清理流程重复报错）。
    5. 若信号发送遇到非 `ESRCH` 的系统级异常：租约已释放，返回 IPC `internal_error` → CLI 退出码 `1` 并提示手动 `kill <pid>`。
  - **成功输出（退出码 `0`）**：
    - 清晰汇报租约已释放、信号动作及当前保活状态，例如：
      ```text
      已停止保活租约 lease-2（已向进程 51020 发送 SIGTERM，进程已退出）。
      当前无其他生效策略或租约，已恢复默认合盖睡眠。
      ```
      若仍有持久策略或其他活跃租约在保活中，则提示「当前仍有生效的持久策略或其他活跃租约，合盖仍保持不睡眠。」。

#### 3.3.9 `lid-awake completion <bash|zsh|fish>`

- **作用**：向 `stdout` 输出指定 shell 的**纯静态**命令行补全脚本，支持 `bash`、`zsh`（必选核心目标）与 `fish`（同步静态支持），完整规格见 §12。
- **参数与行为**：
  - `lid-awake completion`（无参数）或 `lid-awake completion -h` / `--help` / `lid-awake help completion`：输出 `completion` 帮助与安装/卸载说明（按 §11 五语本地化），退出码 `0`。
  - `lid-awake completion <bash|zsh|fish>`：将确定性、Locale 无关的纯静态补全脚本写入 `stdout`（`stderr` 为空），退出码 `0`；**不查询系统状态、不连接 daemon、不要求 `root`、不修改用户 dotfiles**。
  - 传入未知 shell 名称、大小写不匹配、多余参数或未知 flag：向 `stderr` 输出五语本地化错误提示（列出支持的 shell：`bash`、`zsh`、`fish`），返回退出码 `2`。

### 3.4 终端输出与告警约定

- 人类可读文本输出先用结论首行回答命令/状态结果，状态标记使用 `✓`（成功）或 `!`（需留意），并保持字段和值对齐的样式。
- 不使用 ANSI 转义序列；在非 TTY/管道以及设置 `NO_COLOR` 时不得产生颜色污染。
- 所有非阻塞告警，包括系统设置改动/读取失败、锁屏回退/失败、SleepDisabled 漂移重施加失败、低电量暂停、温度护栏触发锁定或热压力探测失败降级、仍有活跃租约及 Homebrew/Gatekeeper 提示，均写入 `stderr`。
- `--json` 模式必须为纯 JSON：`stdout` 仅包含 JSON，`stderr` 不输出告警文本；退出码语义保持不变。
- 状态/告警提示仅为「状态提醒」，不取代命令结果，不得改变各命令退出码。

---

## 4. 状态机、安全护栏与对账机制

### 4.1 核心状态求值公式与多租约策略合并规则

Daemon 在每次 `Reconcile` 时，按纯函数逻辑先构造「活跃需求源集合」、合并策略，再分别求值「系统防睡状态」与「合盖显示睡眠覆写 / 锁屏状态」，两套状态解耦且协同：

#### 4.1.1 活跃需求源与租约策略解析

- **活跃需求源集合 `active_sources`**：
  - 持久策略：仅当 `policy_active = state.Enabled && (state.ExpiresAt == nil || now.Before(*state.ExpiresAt))` 为 `true` 时作为一个来源加入 `active_sources`，其解析策略为 `(state.On, state.DisplaySleep, state.LockOnLidClose)`；当 `policy_active == false` 时，持久策略**不参与**需求或策略合并，仅作为未覆写租约字段的默认继承值。
  - 每个活跃 `run` 租约 `L ∈ activeLeases` 作为一个独立来源加入 `active_sources`，其解析策略按**未指定继承全局**规则展开：
    - `L.effective_on = coalesce(L.Policy.On, state.On)`
    - `L.effective_display_sleep = coalesce(L.Policy.DisplaySleep, state.DisplaySleep)`
    - `L.effective_lock_on_lid_close = coalesce(L.Policy.LockOnLidClose, state.LockOnLidClose)`

#### 4.1.2 多租约与全局策略冲突合并规则（取“更激进”一方）

当 `active_sources` 存在多个来源（多租约并存，或持久策略与租约并存）且策略存在冲突时，按以下**确定性“更激进”规则**合并：

| 策略维度 | 参与合并的来源范围 | 合并规则（“更激进”定义） | 示例 |
|---|---|---|---|
| **供电条件（`on`）** | 全部 `active_sources` | **更激进保活（`battery` 优先于 `ac`）**：只要至少一个活跃来源的 `effective_on == "battery"`，则 `effective_on = "battery"`；仅当所有活跃来源均为 `"ac"` 时，`effective_on = "ac"`。 | 持久策略 `--on ac` + 租约 `--on battery` → 合并为 `battery`（拔电不中断该租约，仍受全局低电量滞回护栏约束） |
| **合盖显示睡眠（`display_sleep`）** | 当前供电条件满足的活跃来源 `qualifying_sources` | **更激进熄屏（最短非零时长）**：取所有 `qualifying_sources` 中**最小的正整数** `min{ d > 0 }`；仅当所有 `qualifying_sources` 均为 `0` 时，合并结果为 `0`（不主动熄灭）。 | `1` 与 `5` → `1`；`2` 与 `0` → `2`；`0` 与 `0` → `0` |
| **合盖自动锁屏（`lock_on_lid_close`）** | 当前供电条件满足的活跃来源 `qualifying_sources` | **更激进安全（逻辑或 `OR`）**：只要任意一个 `qualifying_sources` 为 `true`（`on`），合并结果即为 `true`；仅当所有 `qualifying_sources` 均为 `false`（`off`）时才为 `false`。 | `on` 与 `off` → `on`；`off` 与 `off` → `off` |

> **`qualifying_sources` 定义**：
> - `probe.PowerSource == "ac"`：全部 `active_sources` 均满足供电条件；
> - `probe.PowerSource == "battery"`：仅 `effective_on == "battery"` 的活跃来源满足供电条件（因此电池供电下，处于未满足状态的 `--on ac` 持久策略不会把其 `display_sleep`/`lock_on_lid_close` 强加给正在电池运行的 `--on battery` 租约）；
> - `probe.PowerSource == "unknown"`：`qualifying_sources` 为空（保守阻断）。
> - 当 `want_awake == false` 时（仅用于 `status --json` 的 `effective.display_sleep.target_minutes` 与 `state` 展示）：若有 `active_sources`，按全部 `active_sources` 合并得出展示用有效策略；若无 `active_sources`，回退展示全局 `state.DisplaySleep` / `state.LockOnLidClose`。

#### 4.1.3 核心状态求值公式

```text
# 1. 系统防睡（disablesleep）
policy_active      = state.Enabled && (state.ExpiresAt == nil || now.Before(*state.ExpiresAt))
has_active_leases  = len(activeLeases) > 0
demand_awake       = policy_active || has_active_leases
effective_on       = mergeOnPolicy(active_sources)        # any("battery") ? "battery" : "ac"
guardrails_pass    = evalPowerAndBatteryGuardrail(effective_on, state.MinBattery, probe, runtimeFlags)
                     && evalThermalGuardrail(probe)
want_awake         = demand_awake && guardrails_pass

# 2. 外接屏归一化（探测失败按安全默认 false 处理）
has_external_display = (probe.ExternalDisplay == true)

# 3. 合盖有效策略（仅在 want_awake == true 时取 qualifying_sources 合并结果）
effective_display_sleep     = mergeDisplaySleep(qualifying_sources)     # min{d > 0}, or 0 if all 0
effective_lock_on_lid_close = mergeLockOnLidClose(qualifying_sources)   # any(lock == true)

# 4. 合盖显示睡眠覆写（displaysleep）—— 声明式状态
want_display_sleep_override = want_awake
                              && (probe.LidState == "closed")
                              && !has_external_display
                              && (effective_display_sleep > 0)
                              && lidCloseSettled   # 通过合盖防抖稳定窗口，或启动时已处于 closed 态

# 5. 合盖锁屏 —— 边沿触发动作（非声明式）
trigger_lock_on_lid_close   = want_awake
                              && effective_lock_on_lid_close
                              && !has_external_display
                              && edgeEventQualified  # 见 4.5.2 边沿 + 防抖 + 冷却规则
```

**正交隔离原则**：
- `policy_active` 与 `has_active_leases` 保持正交隔离：`run` 租约及其策略覆盖仅存内存，绝不修改 `state.json` 任何字段；租约退出、被 `lease stop` 停止或 UDS EOF 断开时随租约立即回收并触发 `Reconcile`（若合并后的 `effective_display_sleep` 发生变化：变为新的正整数时立即调用 `pmset -a displaysleep <新值>`，变为 `0` 时立即还原 `pre_override_display_sleep`）。
- 低电量滞回护栏（`state.MinBattery`）与温度护栏（`trapping` 及以上锁定关闭）始终**全局生效**，不可由单个租约覆盖。
- 系统防睡（`disablesleep`）与显示睡眠（`displaysleep`）、锁屏（`SACLockScreenImmediate`）**互不阻塞**：即使 `displaysleep` 设置失败或锁屏失败，也不应撤销 `disablesleep 1`（防止意外睡眠中断正在进行的后台任务）；反之，一旦 `want_awake` 变为 `false`，必须同时撤销 `disablesleep` 与 `displaysleep` 覆写。

### 4.2 安全护栏细则

#### 1. 供电护栏（`effective_on == "ac"`）
- 当合并后的有效供电策略 `effective_on == "ac"`（即所有活跃需求源均为 `ac`）：
  - `power_source == "ac"` → 通过，清除 `low_battery_paused`。
  - `power_source == "battery"` → 阻断，清除 `low_battery_paused`，`reason = "on-battery"`。
  - `power_source == "unknown"` → 保守策略，视为不通过（阻断，`reason = "on-battery"`）。

#### 2. 低电量滞回护栏（`effective_on == "battery"`，全局生效）
- 当合并后的有效供电策略 `effective_on == "battery"`（持久策略或任意活跃租约允许电池运行）且 `power_source == "battery"` 时参与判断；接通 AC 电源或 `demand_awake == false` 时总是通过并清除 `low_battery_paused` 标志；`power_source == "unknown"` 时保守阻断（`reason = "on-battery"`）。
- 设暂停阈值为全局 `T_stop = state.MinBattery`（默认 `20`，范围 `5..95`），恢复阈值为 `T_resume = min(T_stop + 5, 100)`（默认 `25`）：
  - **正常态（`low_battery_paused == false`）**：
    - 若 `battery_percent < T_stop` → 切换为 `low_battery_paused = true`，护栏不通过，`reason = "low-battery"`。
    - 否则 → 护栏通过。
  - **暂停态（`low_battery_paused == true`）**：
    - 若 `power_source == "ac"` 或 `battery_percent >= T_resume` → 切换为 `low_battery_paused = false`，护栏通过（自动恢复）。
    - 否则 → 保持 `low_battery_paused = true`，护栏不通过，`reason = "low-battery"`。
- **与合盖熄屏/锁屏的电量联动**：
  - 电池供电且电量 `>= T_stop` 时，`want_awake == true`，合盖正常触发熄屏与锁屏（及时熄屏有助于延长电池续航）。
  - 电量跌破 `T_stop` 触发 `low-battery` 暂停时，`want_awake` 变为 `false` → daemon 立即还原 `displaysleep` 并置 `disablesleep 0`，交由 macOS 进入原生睡眠保护电池。
  - 接通电源或充回 `T_resume` 后 `want_awake` 恢复为 `true`：若盒盖仍合着（未经历新的 `open → closed`），按声明式规则重新施加 `displaysleep`（若 `> 0` 且无外接屏），不重复触发锁屏。

#### 3. 定时过期（`--for`）
- 持久化绝对时间 `expires_at`。
- 当 `now >= expires_at` 时：
  - `policy_active` 变为 `false`；
  - daemon 将持久状态 `enabled` 置为 `false`、`expires_at` 置为 `null` 并落盘，同时在内存中记录 `last_expired_at`（供 `status` 在无新操作前展示 `reason = "expired"`，一旦用户重新 `enable` 或 `disable` 即清除）。
  - 若此时无活跃 `run` 租约（`want_awake == false`），同步还原 `displaysleep` 并置 `disablesleep 0`。
- 设备重启后，若 `expires_at` 已过期，daemon 启动首次 `Reconcile` 即自动失效并置 `disablesleep 0`（并清理可能残留的 `displaysleep` 覆写）。

#### 4. 盒盖开合行为
- 盒盖打开或合上**不改变** `want_awake` 判定（开盖时保持当前 `disablesleep` 与持久策略）。
- 盒盖状态用于驱动合盖自动熄屏（`displaysleep` 覆写/还原）与合盖自动锁屏（`open → closed` 边沿触发），详见 4.5 节。

#### 5. 温度护栏（v1.1，全局生效，纯命令 `CGO_ENABLED=0` 探测）

- **探测来源与构建约束**：
  - 官方 Release 支持 macOS 原生构建（`CGO_ENABLED=1`）与 Ubuntu 交叉编译 fallback（`CGO_ENABLED=0`，见 §8 与 `.github/workflows/release.yml`）。温度探测与事件监听**不得依赖 `darwin && cgo`**，确保 macOS 原生构建、Ubuntu fallback 交叉编译、Homebrew 包与本地纯 Go 构建走同一条真实主路径。
  - **主探测命令**：`MacSystemProbe.Snapshot` 以独立短超时（默认 `2s`）执行 macOS 原生系统工具 `notifyutil -g com.apple.system.thermalpressurelevel`，读取 `notifyd(8)` 维护的 `kOSThermalNotificationPressureLevelName` 状态值（**不采用摄氏度阈值或 `pmset -g therm`**）。
  - **实时事件监听**：Daemon 通过纯 Go `ThermalEventWatcher`（`//go:build darwin`，无 `cgo` 依赖）运行 `notifyutil -w com.apple.system.thermalpressurelevel`，在热压力等级切换时立即触发 `Reconcile`；若子进程异常退出则按退避重试，并由 30 秒周期巡检与 1.5 秒盒盖轻轮询兜底。
  - **macOS 原生 `OSThermalPressureLevel` 数值映射**（对齐 `<libkern/OSThermalNotification.h>`）：

| `notifyutil` 状态值 | macOS 常量 | 规格枚举 (`ThermalPressure`) | 是否触发护栏 |
|---|---|---|---|
| `0` | `kOSThermalPressureLevelNominal` | `nominal` | 否 |
| `1` | `kOSThermalPressureLevelModerate` | `moderate` | 否 |
| `2` | `kOSThermalPressureLevelHeavy` | `heavy` | 否（正常主动降频，不告警不干预） |
| `3` | `kOSThermalPressureLevelTrapping` | `trapping` | **是（触发并锁定）** |
| `4` | `kOSThermalPressureLevelSleeping` | `sleeping` | **是（触发并锁定）** |
| 其他整数 / 格式非法 / 缺失键 / 命令失败 / 超时 | — | `unknown` | fail-safe：未锁定时不误触发；已锁定时不解除锁定 |

- **开关语义（`thermal-guardrail`：`on` | `off`，默认 `on`）**：
  - **默认安全策略（`on`）**：默认开启温度护栏，**`heavy` 及以下完全不告警、不干预**（Apple Silicon 尤其是无风扇 MBA 在持续高负载下主动降频维持温控上限属设计常态，不应误中断远程合盖任务）；仅在热压力达到 **`trapping` 及以上**（`trapping` / `sleeping`，极端限频/可能强制休眠）时才打印 warn 日志、在 `status` 显示告警并触发强制关闭防睡 + 锁定不自动恢复。
  - **无人值守远程模式（`off`）**：面向需要远程让 Apple Silicon MacBook 合盖持续运行任务（如无人值守 agent / 后台构建）、无法物理开盖恢复且希望完全不中断的场景。当 `thermal_guardrail == "off"` 时：
    - `notifyutil -g` / `notifyutil -w` 热压力探测照常运行，`status`（文本与 `--json`）照常展示实时 `thermal_pressure` 并附「护栏已关闭」提示；
    - **任何热压力等级都不打印护栏 warn 日志、不在 `status` 输出护栏 stderr 告警、不触发强制还原 `displaysleep` 或 `pmset -a disablesleep 0`、不置 `thermal_locked`、不关闭持久策略 `enabled`**；合盖保活与 SSH/daemon 远程连接保持不受影响（供电与低电量护栏仍按原规则生效）。
    - **切换语义**：通过 `lid-awake config set thermal-guardrail off` 从 `on` 切到 `off` 时，**清除内存中既有的 `thermal_locked` 锁定态**，但**不自动 `enable`**（不改变 `enabled`、`on`、`expires_at` 及活跃 `run` 租约；用户可随后显式执行 `lid-awake enable` 重新开启持久策略；若当时仍有活跃 `run` 租约，租约在随后 `Reconcile` 中按供电/电量护栏恢复保活）。从 `off` 切回 `on` 后立即执行一次 `Reconcile`，若当前有防睡需求且实时热压力仍 `>= trapping`，立即触发保护并锁定。
  - **明确安全警示**：无人值守远程场景如需避免 `trapping` / `sleeping` 触发强制睡眠导致远程失联，须在**运行前**显式执行 `lid-awake config set thermal-guardrail off`。**软件护栏不能替代物理散热**——关闭强制护栏后，设备在高负载下仍可能持续高热并依赖硬件级降频/关机保护，请务必将机身置于通风良好的硬质表面，切勿在背包、被褥等密闭保温环境中运行高负载任务。
- **触发、锁定与不自动恢复语义（`thermal-guardrail=on`）**：
  - 仅在 `thermal_guardrail == "on"` 且存在防睡需求（`demand_awake == true`，含持久策略或任意活跃 `run` 租约）或已处于锁定态（`thermal_locked == true`）时参与阻断判定；若系统处于未开启且无活跃租约的空闲态，热压力瞬时升高后回落不会提前锁死未来操作。
  - 一旦 `thermal_guardrail == "on"`、`demand_awake == true` 且实时热压力达到 `trapping` 及以上（`trapping` / `sleeping`）：
    1. 置 `thermal_locked = true`，并记录触发时的热压力等级 `thermal_tripped_pressure`，打印 warn 日志。
    2. 立即关闭并持久化持久策略：`state.Enabled = false`、`state.ExpiresAt = null`、`state.UpdatedAt = now`（保留 `on`、`min_battery`、`display_sleep`、`lock_on_lid_close`、`thermal_guardrail` 配置），写入 `state.json`（与 4.2.3 定时过期一致，确保即使 daemon 重启或整机重启也绝不自动恢复）；清除 `last_expired_at` 与 `drift_detected`。
    3. `evalThermalGuardrail` 返回不通过（`reason = "thermal"`），`want_awake` 变为 `false` → daemon 立即还原 `displaysleep` 并执行 `pmset -a disablesleep 0`。
  - **不自动恢复**：只要 `thermal_locked == true`，即使后续热压力降至 `heavy` / `moderate` / `nominal`（或探测降级 `unknown`），`evalThermalGuardrail` 仍恒返回不通过，`want_awake` 保持 `false`，`guardrails.thermal.active` 保持 `true`，`effective.reason` 保持 `"thermal"`。
  - **全局生效不可被 `run` 覆盖**：`thermal-guardrail=on` 期间，已有活跃 `run` 租约与新发起的 `run` 租约（无论是否携带 `--on battery` / `--display-sleep` / `--lock-on-lid-close`）均无法使 `want_awake` 变为 `true`，与低电量护栏同级。
  - **解锁路径**：
    - 用户待设备降温后显式执行 `lid-awake enable`（详见 3.3.1）：清除 `thermal_locked` 并重新评估实时热压力（若此时仍 `>= trapping` 则立即再次触发并锁定）。
    - 若当前无活跃 `run` 租约，用户显式执行 `lid-awake disable`（详见 3.3.2）可确认关闭并清除内存锁定态（保持 `enabled = false`）；若有活跃 `run` 租约，`disable` 不解除锁定。
    - 显式执行 `lid-awake config set thermal-guardrail off`：清除内存锁定态但不自动 `enable`；修改其他配置键（`min-battery` / `display-sleep` / `lock-on-lid-close`）绝不解除锁定。
- **失败降级（Fail-Safe）**：
  - `notifyutil` 执行失败、超时或输出无法解析时，`actual.thermal_pressure` 与 `guardrails.thermal.pressure` 均为 `"unknown"`，且不阻断 `pmset -g batt` / `ioreg` 等其他快照字段读取。
  - 未锁定时 `unknown` 不误触发锁定（避免单次探针抖动永久阻断保活）；已锁定时 `unknown` 绝不解除锁定。

### 4.3 对账（Reconcile）与漂移自愈（`config-drift`）

**触发时机**：
1. daemon 启动完成并加载 `state.json` 后立即执行一次（若 FileVault 登录前用户家目录尚不可用，则先按安全默认运行，待目录可读后立即加载并再次 reconcile）。
2. 收到 CLI 变更请求（`enable`、`disable`、`config set`）后。
3. `run` 租约申请、释放（含 UDS EOF 断连）或 `lease stop` 执行时。
4. `expires_at` 定时器触发时。
5. 系统电源/电量变化通知（macOS IOKit 电源事件回调）触发时。
6. 盒盖状态变化通知（`LidEventWatcher`）及合盖防抖定时器到期时。
7. 系统热压力等级变化通知（`ThermalEventWatcher`，纯 Go `notifyutil -w com.apple.system.thermalpressurelevel`）触发时。
8. 周期性巡检定时器（建议每 30 秒），用于兜底捕获外部手动执行 `pmset` 或系统更新造成的 `disablesleep` / `displaysleep` 漂移、热压力变化以及外接显示器热插拔状态变化。

**漂移检测与自愈**：
- **系统睡眠（`disablesleep`）漂移**：
  - 每次 `Reconcile` 读取系统实际 `actualSleepDisabled = powerController.GetSleepDisabled()`：
  - 若 `want_awake == true && !actualSleepDisabled`：
    - 若此前 daemon 已处于生效态（非首次施加），标记 `drift_detected = true` 并记录 `last_drift_at = now`（归因 `config-drift`）。
    - 自动调用 `powerController.SetSleepDisabled(true)` 重新施加。
    - 若重施加成功，`actual.sleep_disabled` 恢复为 `true`，`effective.drift_detected` 保留提示（直到下次状态切换或显式 `disable`）；若重施加失败，`effective.awake = false` 且 `effective.reason = "config-drift"`。
  - 若 `want_awake == false && actualSleepDisabled`（含温度护栏锁定态下被外部手动置回 `disablesleep 1` 的场景）：
    - 调用 `powerController.SetSleepDisabled(false)` 恢复默认睡眠，并确保不残留 `displaysleep` 覆写。
- **显示睡眠（`displaysleep`）漂移与目标切换**：
  - 仅在 `want_display_sleep_override == true` 且已处于覆写态（`effective.display_sleep.managed == true`）时：检查当前 `pmset -g` 的 `displaysleep` 是否等于当前合并后的 `effective_display_sleep`。若因租约增减或全局 `config set` 导致目标值变化，立即调用 `pmset -a displaysleep <effective_display_sleep>` 切换（不误标为外部漂移）；若目标值未变而被外部修改（如用户或系统更新改写），标记 `effective.display_sleep.drift_detected = true` 并自动重新执行 `pmset -a displaysleep <effective_display_sleep>`。
  - 在 `want_display_sleep_override == false` 时，若检测到 `display_sleep_override_active == true`（含上次 daemon 异常崩溃遗留），自动还原至保存的 `pre_override_display_sleep` 并清除覆写标记。
- **不变量**：在 `want_awake == false`（含温度护栏锁定态）时，系统绝不应残留 `SleepDisabled == 1`，也不应残留由 `lid-awake` 施加的 `displaysleep` 覆写。

### 4.4 `effective.reason` 判定优先级

当无法满足防睡需求或存在异常时，按以下优先级返回唯一主因：

1. `daemon-stopped`（客户端无法连接 daemon）
2. `thermal`（温度护栏已触发并锁定关闭，优先于其他运行期护栏与过期状态）
3. `expired`（持久策略刚因定时到期且无活跃租约）
4. `on-battery`（存在防睡需求，合并后有效供电策略 `effective_on == "ac"` 且当前电池供电，或 `power_source == "unknown"`）
5. `low-battery`（存在防睡需求，合并后有效供电策略 `effective_on == "battery"` 且触发全局低电量滞回暂停）
6. `config-drift`（存在防睡需求、护栏通过，但重施加 `disablesleep 1` 失败或检测到外部漂移）

---

### 4.5 合盖事件检测、熄屏与锁屏状态机与边界规则

#### 4.5.1 合盖事件检测（复用 `AppleClamshellState`）

- 复用现有 `SystemProbe` 对 `ioreg -r -k AppleClamshellState` 的解析（`Yes`/`True` → `closed`，`No`/`False` → `open`）。
- **低延迟事件监听**：
  - 仅靠 30 秒周期巡检会导致合盖后最长 30 秒才触发锁屏，安全与体验均不可接受。
  - Daemon 通过 `LidEventWatcher` 监听合盖事件：
    1. **主机制（macOS，`darwin && cgo`）**：使用 IOKit `IOServiceAddInterestNotification` 监听 `IOPMrootDomain` 状态变化（类似现有 `IOKitPowerWatcher` 的 cgo `CFRunLoop` 架构），合盖/开盖时实时发出信号触发 `Reconcile`。该机制仅在 `CGO_ENABLED=1` 的 macOS 原生构建中编入；若使用 `CGO_ENABLED=0` 交叉编译 fallback 产物，合盖与电源 IOKit 监听退化为 Noop，由下方兜底轻轮询及周期状态巡检接管（见 §8）。
    2. **兜底轻轮询**：仅在 `want_awake == true && (effective_display_sleep > 0 || effective_lock_on_lid_close)`（或处于合盖防抖窗口内）时，启用 `1.5s` 短周期轻轮询检测 `AppleClamshellState` 变化（不激活保活或两项均关闭时不增加额外轮询开销；当全局关闭但某个活跃租约开启了熄屏或锁屏覆盖时，自动启用该轻轮询），防止某些 macOS 版本上 IOKit 属性通知遗漏。

#### 4.5.2 合盖/开盖状态机与防抖规则

```text
                    +------------------------------------------+
                    |                 OPEN                     |
                    |  (displaysleep 未覆写 / 原值保持)          |
                    +------------------------------------------+
                         |                               ^
     lid: open -> closed |                               | lid: closed -> open
     (启动防抖定时器 1.5s) |                               | (取消未触发的防抖定时器;
                         v                               |  若已覆写 displaysleep 则还原原值)
                    +------------------------------------------+
                    |           CLOSING_DEBOUNCE               |
                    |  (等待 1.5s 稳定确认，尚未锁屏/改写 pmset) |
                    +------------------------------------------+
                         |
     1.5s 到期且仍 closed  |
                         v
                    +------------------------------------------+
                    |             CLOSED_SETTLED               |
                    |  1. 若 want_awake && !external_display:  |
                    |     - effective_display_sleep > 0:       |
                    |       施加 displaysleep                  |
                    |     - effective_lock_on_lid_close &&     |
                    |       !in_cooldown:                      |
                    |       触发锁屏 (记录冷却起点 5s)          |
                    |  2. 持续 closed 期间不重复锁屏；           |
                    |     仅声明式维护 displaysleep 漂移自愈     |
                    +------------------------------------------+
```

**防抖与边沿约束（必选）**：
1. **合盖稳定窗口（Debounce，默认 `1.5s`）**：
   - 检测到 `lid_state` 由 `open` 变为 `closed` 时，进入 `CLOSING_DEBOUNCE` 并启动 `1.5s` 定时器（使用注入 `Clock`，便于单元测试确定性推进）。
   - 若 `1.5s` 内盒盖重新变为 `open`（例如误碰、轻合随即掀开、传感器瞬间抖动），立即取消定时器回到 `OPEN`，**不触发锁屏、不改写 `displaysleep`**。
   - 若 `1.5s` 到期时再次探测 `lid_state` 仍为 `closed`，进入 `CLOSED_SETTLED` 并执行合盖动作。
2. **锁屏冷却期（Cooldown，默认 `5s`）**：
   - 每次真正执行锁屏尝试（无论主路径或回退）后，记录 `last_lock_attempt_at = now`。
   - 若 `now.Sub(last_lock_attempt_at) < 5s` 期间再次经历 `closed → open → closed` 快速开合抖动，**跳过重复锁屏**（`last_outcome = "skipped-cooldown"`），但 `displaysleep` 仍按声明式状态正常对齐。
3. **启动态与 `unknown` 态不误触发锁屏**：
   - Daemon 启动时初始记录 `prevLidState = unknown`：若首次探测即为 `closed`（`unknown → closed`，例如 daemon 崩溃重启或开机时盒盖本就合着），直接进入 `CLOSED_SETTLED`（允许声明式施加/维持 `displaysleep`），**绝不触发锁屏**。
   - 若某次探测 `ioreg` 失败返回 `lid_state == unknown`，保持上一次已知的逻辑盒盖状态（不把 `open → unknown → closed` 当作有效合盖边沿，也不误把已合盖状态重置为 `open` 导致还原 `displaysleep`）。

#### 4.5.3 显示睡眠（`pmset displaysleep`）控制与防污染还原

1. **与 `disablesleep` 完全分离**：
   - 施加：`pmset -a displaysleep <effective_display_sleep>`（仅当 `want_display_sleep_override == true`）。
   - 还原：根据保存的 `pre_override_display_sleep`（`ac` / `battery`），相等时执行 `pmset -a displaysleep <v>`，不等时分别执行 `pmset -c displaysleep <ac>` 与 `pmset -b displaysleep <battery>`。
   - 整个过程**绝不修改 `disablesleep`**，两者各自独立检测与自愈。
2. **`display-sleep = 0` 边界**：
   - 当合并后的 `effective_display_sleep == 0` 时，`want_display_sleep_override` 恒为 `false`。
   - `lid-awake` **完全不调用** `pmset ... displaysleep ...`，完整保留用户系统原有设置。
   - 若在已合盖覆写态下，因用户运行 `lid-awake config set display-sleep 0` 或唯一要求熄屏的租约释放导致 `effective_display_sleep` 变为 `0`，daemon 立即还原用户覆写前的 `displaysleep`，并将 `effective.display_sleep.state` 更新为 `"disabled"`。
   - 注意：`effective_display_sleep == 0` 不影响 `effective_lock_on_lid_close == true`（两者独立配置与合并）；若此时需要锁屏且主锁屏 `SACLockScreenImmediate` 失败，安全回退仍会调用 `pmset displaysleepnow` 以尽量满足锁屏诉求。
3. **崩溃防污染协议（`display_sleep_override_active`）**：
   - 为避免「daemon 施加 `displaysleep 1` 后崩溃重启，重启时误把当前的 `1` 当成用户原始值保存」这一经典缺陷，在 `/var/db/lid-awake/daemon.json` 中持久化 `display_sleep_override_active`（布尔）与 `pre_override_display_sleep`（`{"ac": int, "battery": int}`）：
     - 从未覆写态进入覆写态前：仅当 `display_sleep_override_active == false` 时，先抓取当前 `pmset -g custom` 写入 `pre_override_display_sleep` 并将 `display_sleep_override_active = true` 原子落盘，再执行 `pmset -a displaysleep <N>`。
     - 退出覆写态（开盖 / `want_awake == false` / `display-sleep=0` / 外接屏接入）：使用 `pre_override_display_sleep` 还原（若缺失则回退使用 `original_display_sleep`），成功后将 `display_sleep_override_active = false` 原子落盘。
     - Daemon 重启时若发现 `display_sleep_override_active == true`：不再重新采样当前 `pmset` 作为原值；若此时 `want_display_sleep_override == false`，立即执行还原。

#### 4.5.4 锁屏执行与失败回退

当满足 `trigger_lock_on_lid_close == true` 时，按以下步骤执行（在独立带超时的 goroutine 或短超时上下文中执行，单次锁屏总超时 **`5s`**，不阻塞 UDS 控制请求）：

1. **解析当前活跃控制台用户（Console User）**：
   - 通过 `ConsoleUserResolver` 获取当前图形控制台登录用户 UID（macOS 实现通过 `stat -f %u /dev/console` 或 `SCDynamicStoreCopyConsoleUser`）。
   - 若控制台无活跃登录用户（如返回 UID `0` / `root` / `loginwindow`，表示当前已处于登录界面或无图形登录会话）：**跳过锁屏**，记录 `last_outcome = "skipped-no-console-user"`，不报错、不触发回退。
2. **主路径：`SACLockScreenImmediate`（经 `launchctl asuser`，需 `darwin && cgo`）**：
   - root daemon 执行：`launchctl asuser <console_uid> <installed-binary-path> __lock-screen`（超时 `3s`）。
   - `__lock-screen` 在目标用户 Aqua 会话中运行，使用 `dlopen("/System/Library/PrivateFrameworks/login.framework/Versions/Current/login", RTLD_LAZY)` 与 `dlsym(handle, "SACLockScreenImmediate")` 解析函数指针并调用 `void (*fn)(void)`。
   - 调用成功（进程退出码 `0`）：记录 `last_method = "sac"`、`last_outcome = "locked"`、`last_error = null`、`fallback_warning = null`。
   - **构建路径差异**：该主路径由 `internal/sys/lock_darwin.go`（`//go:build darwin && cgo`）提供，仅在 macOS 原生 `CGO_ENABLED=1` 构建中生效；若产物来自 Ubuntu `CGO_ENABLED=0` 交叉编译 fallback，则链接 `lock_other.go` 占位实现，调用必定失败并自动进入下方第 3 步 `pmset displaysleepnow` 回退路径，同时保证 `disablesleep 1` 保活不受影响（见 §8）。
3. **失败回退路径：`pmset displaysleepnow` + `sysadminctl -screenLock status` 策略校验**：
   - 若主路径失败（`dlopen`/`dlsym` 找不到符号、`launchctl asuser` 返回非零、超时或无 cgo 支持）：
     1. 记录主路径失败原因到 daemon 日志。
     2. 立即执行回退命令 `pmset displaysleepnow`（超时 `2s`），强制熄灭屏幕以触发系统级屏保/锁屏机制。
     3. 通过 `ScreenLockPolicyProbe` 读取当前控制台用户的系统锁屏策略：`launchctl asuser <console_uid> /usr/sbin/sysadminctl -screenLock status`（解析 **stderr** 输出，见 9.2 节 fixture 规则）：
        - `mode == "immediate"`（如 `screenLock delay is immediate`）：回退立即锁屏生效 → `last_method = "fallback-displaysleepnow"`、`last_outcome = "fallback-locked"`、`fallback_warning = null`。
        - `mode == "delay"`（如 `screenLock delay is 60 seconds`）：回退需等待 N 秒才锁屏 → `last_method = "fallback-displaysleepnow"`、`last_outcome = "fallback-locked"`、`fallback_warning = "主锁屏失败已回退 pmset displaysleepnow；系统锁屏存在 N 秒延迟，建议在「系统设置 → 锁定屏幕」改为立即"`。
        - `mode == "off"`（如 `screenLock is off`）：回退仅熄屏、**不会锁屏** → `last_method = "fallback-displaysleepnow"`、`last_outcome = "fallback-display-only"`、`fallback_warning = "主锁屏失败已回退 pmset displaysleepnow，但系统锁屏策略为关闭，当前仅熄屏未锁屏；请在「系统设置 → 锁定屏幕」开启密码锁定"`。
        - `mode == "unknown"`（命令失败或输出无法识别）：`last_outcome = "fallback-display-only"`、`fallback_warning = "主锁屏失败已回退 pmset displaysleepnow，但无法读取系统锁屏策略，请确认已开启屏幕锁定密码"`。
   - 若回退 `pmset displaysleepnow` 同样失败：记录 `last_method = "fallback-displaysleepnow"`、`last_outcome = "failed"`、`last_error = "<错误摘要>"`；**不中断 `disablesleep 1` 保活**，也不崩溃 daemon。

#### 4.5.5 外接显示器场景

- **检测方式**：`SystemProbe` 探测是否存在在线的外接显示器（macOS 实现通过 `system_profiler SPDisplaysDataType -json` 解析所有 `spdisplays_ndrvs` 中 `spdisplays_online == "spdisplays_yes"` 且 `spdisplays_connection_type != "spdisplays_internal"` 的设备；为降低开销，可在事件触发及巡检时缓存短 TTL 或按需调用）。
- **连接外接显示器时（`external_display == true`）**：
  - 视为标准桌面 Clamshell 外接办公场景：
    - 合盖（`open → closed`）**跳过自动锁屏**（`last_outcome = "skipped-external-display"`），避免打断外接屏使用。
    - **不覆写 `pmset displaysleep`**；若此前已处于 `lid-awake` 覆写态，立即还原用户原值。
    - `effective.display_sleep.state` 与 `effective.lock_on_lid_close.state` 均显示 `"skipped-external-display"`。
- **合盖状态下拔掉外接显示器（`external_display: true → false` 且 `lid_state == closed` 且 `want_awake == true`）**：
  - 典型场景：用户合盖外接办公结束后直接拔掉外接显示器带走电脑。
  - 状态机检测到外接显示器全部断开且当前盒盖已合上时：
    - 若 `effective_display_sleep > 0`：立即施加 `pmset -a displaysleep <effective_display_sleep>`。
    - 若 `effective_lock_on_lid_close == true` 且未在冷却期：触发一次合盖锁屏（保护离线带走时的桌面安全）。
- **外接屏探测失败（`external_display == null`）**：
  - 采用**安全优先（fail-safe）**策略，按「无外接显示器」处理，正常执行熄屏与锁屏。

#### 4.5.6 错误场景汇总表

| 错误场景 | 触发位置 | 预期行为 | 对 `disablesleep` 的影响 | 退出码 / 可观测性 |
|---|---|---|---|---|
| `display-sleep` 非整数或超出 `0..180` | CLI / IPC | 拒绝修改，保持原配置 | 无影响 | CLI 退出码 `2`，stderr 提示合法范围 `0..180` |
| `lock-on-lid-close` 非 `on`/`off` | CLI / IPC | 拒绝修改，保持原配置 | 无影响 | CLI 退出码 `2`，stderr 提示合法值 `on \| off` |
| `thermal-guardrail` 非 `on`/`off` | CLI / IPC | 拒绝修改，保持原配置 | 无影响 | CLI 退出码 `2`，stderr 提示合法值 `on \| off` |
| `config set` 未知键或参数个数不对 | CLI / IPC | 拒绝修改 | 无影响 | CLI 退出码 `2`，stderr 列出支持的配置键 |
| `pmset -a displaysleep <N>` 执行失败 | Daemon Reconcile | 记录错误并保留日志；下次巡检重试 | **保持 `disablesleep 1` 不受影响** | `effective.display_sleep.state="error"` + `last_error` |
| 还原 `displaysleep` 执行失败 | Daemon Reconcile | 保留 `display_sleep_override_active=true` 并在下次巡检重试 | 不阻塞 `disablesleep 0` | `effective.display_sleep.state="error"` + `last_error` |
| `SACLockScreenImmediate` 符号缺失 / `dlopen` 失败 / `launchctl asuser` 失败或超时 | Daemon 锁屏 | 自动回退 `pmset displaysleepnow` 并检查 `sysadminctl -screenLock status` | **保持 `disablesleep 1` 不受影响** | `last_method="fallback-displaysleepnow"`，按策略记录 `last_outcome` 与 `fallback_warning` |
| 主锁屏与 `pmset displaysleepnow` 均失败 | Daemon 锁屏 | 记录错误日志，不崩溃 | **保持 `disablesleep 1` 不受影响** | `last_outcome="failed"` + `last_error` |
| 当前无活跃控制台 GUI 用户（登录界面） | Daemon 锁屏 | 正常跳过锁屏，不触发回退 | 无影响 | `last_outcome="skipped-no-console-user"`，`last_error=null` |
| `ioreg` 读取 `AppleClamshellState` 失败 | Daemon Probe | `lid_state="unknown"`，保持上次已知逻辑状态，不误触边沿或还原 | 无影响 | 日志警告，`actual.lid_state="unknown"` |
| `system_profiler` 探测外接屏失败 | Daemon Probe | `actual.external_display=null`，fail-safe 按无外接屏处理 | 无影响 | 日志警告，`actual.external_display=null` |
| `sysadminctl -screenLock status` 失败 | Daemon / CLI | `screen_lock_policy.mode="unknown"`；若发生在回退路径则给出需确认锁屏密码提示 | 无影响 | `actual.screen_lock_policy.mode="unknown"` |
| `install` 时读取原始 `displaysleep` 失败 | CLI `install` | 警告日志，继续安装，`original_display_sleep=null` | 无影响 | 退出码 `0`（stderr 提示） |
| `uninstall` 时还原 `displaysleep` 失败 | CLI `uninstall` | `disablesleep 0` 已先执行；报错并输出手动 `pmset` 恢复命令 | 已恢复 `disablesleep 0` | 退出码 `1`，stderr 给手动命令 |
| `uninstall` 时缺少 `original_display_sleep` 快照 | CLI `uninstall` | 跳过盲目覆写，提示用户按需手动调整，继续完成 `bootout` 与清理 | 已恢复 `disablesleep 0` | 退出码 `0`（stderr 提示） |

---

## 5. 状态持久化

### 5.1 存储路径与权限

- **用户状态文件路径**：`~/.lid-awake/state.json`（其中 `~` 为执行 `install` 的管理员用户的家目录，例如 `/Users/<admin>/.lid-awake/state.json`）。
  - **不是** root 家目录（`/var/root/`），也**不是** `/Library/Application Support/`。
- **属主与权限**：
  - 目录 `~/.lid-awake`：归该管理员用户所有（`uid:gid`），权限 `0700`。
  - 文件 `~/.lid-awake/state.json`：归该管理员用户所有（`uid:gid`），权限 `0600`。
- **Root 私有引导与显示基线配置（`/var/db/lid-awake/daemon.json`）**：
  - 属主 `root:wheel`，权限 `0600`。
  - 除保存管理员 `state_path`、`owner_uid`、`owner_gid`、`owner_home`、`owner_user` 外，新增记录：
    - `original_display_sleep`：`{"ac": 10, "battery": 10, "captured_at": "..."}`（`install` 时快照，用于 `uninstall` 还原；重装时保留不覆写）。
    - `display_sleep_override_active`：布尔值（运行期标记当前系统 `displaysleep` 是否正处于 `lid-awake` 覆写状态，防止 daemon 崩溃重启污染原值）。
    - `pre_override_display_sleep`：`{"ac": 10, "battery": 10}`（进入覆写态前实时捕获的 AC/Battery 原值，用于开盖/停用时还原）。
  - 示例：
    ```json
    {
      "schema_version": 1,
      "state_path": "/Users/alice/.lid-awake/state.json",
      "owner_uid": 501,
      "owner_gid": 20,
      "owner_home": "/Users/alice",
      "owner_user": "alice",
      "original_display_sleep": {
        "ac": 10,
        "battery": 10,
        "captured_at": "2026-12-20T09:00:00Z"
      },
      "display_sleep_override_active": false,
      "pre_override_display_sleep": null
    }
    ```
- **FileVault 登录前降级与恢复**：在开启 FileVault 的 Mac 上，开机后用户登录前该用户的家目录可能尚未解锁/不可读。此时 daemon 不应崩溃，而应：
  1. 按**安全默认**（`enabled: false`，`on: "ac"`，`display_sleep: 1`，`lock_on_lid_close: true`，`thermal_guardrail: "on"`，即默认不阻止睡眠且安全护栏开启）运行，并标记 `state_loaded = false`；
  2. 在用户登录后（通过登录/目录可读性检测或周期性巡检发现家目录就绪）立即读取 `~/.lid-awake/state.json`、置 `state_loaded = true`，并触发一次 `Reconcile` 对齐 `pmset`；
  3. `status`（文本与 `--json` 的 `actual.state_loaded`）必须能清晰说明「用户目录尚未就绪，暂按安全默认运行，登录后自动加载对齐」这一状态。

### 5.2 原子写入协议

每次更新 `state.json`（及 `daemon.json`）必须遵循以下顺序，防止断电或崩溃导致半写损坏，并确保属主与权限始终正确：
1. 在同目录下创建临时文件（如 `state.json.tmp.<rand>`）。
2. 写入格式化后的 JSON 内容。
3. 显式设置临时文件属主与权限（`state.json` 为管理员用户 `uid:gid` + `0600`；`daemon.json` 为 `root:wheel` + `0600`）。
4. 对临时文件执行 `fsync()`。
5. 关闭文件描述符后，执行 `os.Rename(tmpPath, targetPath)` 原子替换。
6. 对父目录执行 `fsync()`（尽力而为）。

### 5.3 `state.json` 文件 Schema 与向后兼容

```json
{
  "schema_version": 1,
  "enabled": false,
  "on": "ac",
  "min_battery": 20,
  "display_sleep": 1,
  "lock_on_lid_close": true,
  "thermal_guardrail": "on",
  "expires_at": null,
  "updated_at": "2026-12-20T12:00:00Z"
}
```

- **不落盘内容**：
  - `run` 活跃租约及其租约级策略覆盖（`policy`、`owner_uid` 等，随进程与连接消亡，不跨重启、不修改 `state.json`）。
  - `low_battery_paused` 运行态（重启后根据实时电量重新评估）。
  - `thermal_locked` 内存锁定运行态与实时 `thermal_pressure` 读数（触发温度护栏时持久 `state.Enabled` 已同步置 `false` 落盘，因此重启后不会自动恢复；`state.json` 仅持久化用户配置键 `thermal_guardrail`）。
  - 合盖防抖定时器与锁屏冷却运行态（重启后重新初始化）。
- **旧版 `state.json` 向后兼容（关键实现约束）**：
  - 既有旧版生成的 `state.json`（`schema_version: 1`）不含 `display_sleep`、`lock_on_lid_close` 或 `thermal_guardrail` 字段。
  - 加载时必须区分「**JSON 键缺失**」与「**显式设置为 `0` / `false` / `"off"`**」（例如解码结构体中使用 `*int` / `*bool` / `*ThermalGuardrailMode`）：
    - `display_sleep` 键缺失 → 自动回填默认值 **`1`**（不触发损坏备份）；显式为 `0` → 保持 `0`；超出 `0..180` → 视为字段非法。
    - `lock_on_lid_close` 键缺失 → 自动回填默认值 **`true`**（不触发损坏备份）；显式为 `false` → 保持 `false`。
    - `thermal_guardrail` 键缺失 → 自动回填默认值 **`"on"`**（不触发损坏备份）；显式为 `"off"` → 保持 `"off"`；显式为空串或非 `"on"`/`"off"` 的非法值 → 视为字段非法并触发损坏备份降级。
- **缺失与损坏处理**：
  - 文件不存在：按默认值初始化内存态（`enabled: false`, `on: "ac"`, `min_battery: 20`, `display_sleep: 1`, `lock_on_lid_close: true`, `thermal_guardrail: "on"`, `expires_at: null`）。
  - 文件 JSON 解析失败或字段非法：将损坏文件重命名备份（如 `state.json.corrupt.<timestamp>`），记录错误日志，安全降级为默认关闭态（`enabled: false`, `display_sleep: 1`, `lock_on_lid_close: true`, `thermal_guardrail: "on"`），并置 `disablesleep 0` 及还原 `displaysleep`。

---

## 6. IPC 协议设计（JSON-over-UDS）

- **传输层**：Unix Domain Socket，路径 `/var/run/lid-awake.sock`。
- **消息帧格式**：单行 JSON（以 `\n` 结尾，NDJSON）。
- **单次请求-响应模式**：用于 `ping`、`enable`、`disable`、`status`、`config_get`、`config_set`、`lease_list`、`lease_stop`（及内部卸载准备 `prepare_uninstall`）：
  - 请求：`{"op": "<op>", "payload": {...}}`
  - 响应：`{"ok": true, "data": {...}}` 或 `{"ok": false, "code": "<error_code>", "message": "..."}`
  - **统一错误码集合**：
    - `invalid_argument`：参数缺失、JSON 非法或值越界（CLI 映射为退出码 `2`）。
    - `unauthorized`：`LOCAL_PEERCRED` 凭证提取/校验失败或调用方身份无效（CLI 映射为退出码 `3`）。
    - `forbidden`：调用方身份有效，但无权操作目标资源，例如普通用户尝试停止他人租约（CLI 映射为退出码 `3`）。
    - `not_found`：目标资源不存在，例如 `lease_stop` 指定的 `lease_id` 不存在或已结束（CLI 映射为退出码 `1`）。
    - `unknown_op`：未知 IPC 操作名（CLI 映射为退出码 `1`）。
    - `internal_error`：daemon 内部或系统调用异常（CLI 映射为退出码 `1`）。
  - **`config_set` 请求格式**：
    - 支持 `key` 为 `"min-battery"` | `"display-sleep"` | `"lock-on-lid-close"` | `"thermal-guardrail"`。
    - `value` 统一支持字符串传输（如 `"20"`、`"1"`、`"0"`、`"on"`、`"off"`）；服务端对 `"min-battery"` / `"display-sleep"` 同时兼容 JSON 整数（向后兼容旧客户端），对 `"lock-on-lid-close"` 与 `"thermal-guardrail"` 仅接受严格小写 JSON 字符串 `"on"`/`"off"`。校验失败返回 `code: "invalid_argument"`。
    - 示例：
      ```json
      {"op": "config_set", "payload": {"key": "display-sleep", "value": "1"}}
      {"op": "config_set", "payload": {"key": "lock-on-lid-close", "value": "off"}}
      {"op": "config_set", "payload": {"key": "thermal-guardrail", "value": "off"}}
      ```
  - **`config_get` / `config_set` 响应 `data`**：包含 `enabled`、`on`、`min_battery`、`resume_battery`、`display_sleep`、`lock_on_lid_close`、`thermal_guardrail`、`expires_at`、`state_loaded`。
  - **`lease_list` 请求与响应格式（新增）**：
    - 请求：
      ```json
      {"op": "lease_list"}
      ```
    - 响应 `data`：包含 `schema_version`（`1`）与按 `started_at` 升序、`id` 字典序排序的 `leases` 数组（无活跃租约时为 `[]`），每条租约结构与 `status --json` 的 `desired.active_leases[]` 完全一致：
      ```json
      {"ok": true, "data": {"schema_version": 1, "leases": [{"id": "lease-2", "pid": 51020, "child_pid": 51024, "command": "rsync -av ./data remote:/backup", "detached": true, "log_path": "/Users/alice/.lid-awake/logs/run-lease-2.log", "started_at": "2026-12-21T12:15:00Z", "policy": {"on": "battery", "display_sleep": 0, "lock_on_lid_close": false}}]}}
      ```
  - **`lease_stop` 请求与响应格式（新增）**：
    - 请求：
      ```json
      {"op": "lease_stop", "payload": {"lease_id": "lease-2"}}
      ```
    - 鉴权：服务端通过 `LOCAL_PEERCRED` 获取调用方 `cred.UID`。`lease_id` 为空返回 `invalid_argument`；租约不存在返回 `not_found`；`cred.UID != lease.owner_uid && cred.UID != 0` 返回 `forbidden`。
    - 行为：鉴权通过后立即释放租约、触发 reconcile（不改 `state.json`）、校验目标进程 UID 匹配后终止 wrapper/子进程（先 `SIGTERM`，宽限 `2s` 后按需升级 `SIGKILL`），并关闭原租约 UDS 长连接。
    - 成功响应：
      ```json
      {"ok": true, "data": {"lease_id": "lease-2", "pid": 51020, "child_pid": 51024, "stopped": true, "signal": "SIGTERM", "process_exited": true, "awake": false, "reason": null}}
      ```
- **长连接租约模式**：用于 `run`（前台与 `--detach` 共用）：
  1. 客户端发送 `acquire_lease` 请求，可选携带租约级 `policy` 覆盖字段（`policy` 整体可省略或为 `null`，`policy` 内各字段独立可选，省略或 `null` 表示继承全局配置；向后兼容不含 `policy` 字段的旧版客户端）：
     ```json
     {"op": "acquire_lease", "payload": {"pid": 51020, "command": "rsync -av ./data remote:/backup", "detached": true, "policy": {"on": "battery", "display_sleep": 0, "lock_on_lid_close": false}}}
     ```
     - `policy.on`：`"ac"` | `"battery"` | `null`；非法值返回 `invalid_argument`。
     - `policy.display_sleep`：整数 `0..180` | `null`；越界或类型非法返回 `invalid_argument`。
     - `policy.lock_on_lid_close`：布尔值 `true` | `false` | `null`；类型非法返回 `invalid_argument`。
  2. 服务端校验 `LOCAL_PEERCRED` 与 `LOCAL_PEERPID` 后，以内核验证的 `cred.UID` 记录 `owner_uid`（忽略任何非内核来源的身份信息）、以 `cred.PID` 记录 `pid`，创建内存租约并 reconcile，返回 `{"ok": true, "data": {"lease_id": "lease-2", "awake": true, "reason": null}}`。
  3. 子进程启动后（`--detach` 模式必发，前台模式可选），客户端在同一 UDS 连接上发送 `{"op": "update_lease", "payload": {"lease_id": "lease-2", "child_pid": 51024, "log_path": "/Users/alice/.lid-awake/logs/run-lease-2.log"}}`，更新内存租约元数据供 `status` 与 `lease list` 展示；服务端返回 `{"ok": true}`。
  4. 连接保持打开状态；客户端进程（或 `--detach` wrapper）在子进程退出后主动关闭连接，或异常崩溃/被 `SIGKILL` 时由内核关闭连接，或被 `lease_stop` 从服务端主动终止并关闭连接。
  5. 服务端阻塞读该连接，一旦收到 EOF 或读错误：若该 `lease_id` 尚未被 `lease_stop` 释放，则立即注销该 `lease_id`（连同其租约级策略覆盖）并触发 reconcile（不修改持久策略状态）；若已由 `lease_stop` 提前释放，则幂等忽略，不重复报错。
- **扩展客户端 IPC 访问边界（向后兼容，无协议破坏）**：
  - 现有 IPC 操作集合、消息帧格式、字段 schema 与错误码集合保持 **100% 向后兼容**，QEST-326 新增的三项功能不引入任何破坏性 IPC 变更：
    - `completion`（§12）：**零 IPC 通信**，离线完整可用。
    - Homebrew `post_install` 钩子（`install --from-brew`，§13）：仅允许发起只读 `ping` 用于探测运行中 daemon 版本并提示是否需手动重载，绝不调用任何变更类或提权类 IPC 操作。
    - 菜单栏 GUI 客户端（§14）：严格限定调用白名单操作（只读 `ping`、`status`、`lease_list`、`config_get`；受控写操作 `enable`、`disable`、`lease_stop`），全量经 `LOCAL_PEERCRED` 校验；**严禁**调用 `acquire_lease`、`update_lease`、`prepare_uninstall`。

---

## 7. 退出码与错误处理

### 7.1 退出码约定

| 退出码 | 含义 | 典型场景 |
|---|---|---|
| `0` | 成功 | 命令正常完成（含电池供电下 `enable` 成功记录策略但暂不生效、`run --detach` 后台拉起成功立即返回、`config set` 生效、`lease list` 含空列表、`lease stop` 停止成功或进程已退出时的幂等释放、`upgrade` 升级/降级成功或已是最新无需下载、`completion <bash\|zsh\|fish>` 输出静态脚本、`install --idempotent` 检测到服务已运行/已加载时幂等跳过、`install --from-brew` 完成非阻断检查、告警或引导） |
| `1` | 运行时错误或目标不存在 | `pmset` 执行失败（含 `uninstall` 还原 `disablesleep` 或 `displaysleep` 失败）、文件 I/O 异常（含 `completion` 写入 `stdout` 失败）、daemon 内部错误、`install --idempotent` 只读探测出现超时或非权限类未知错误（未写入任何状态）、`run` 子进程启动或脱离失败、`lease stop` 指定的 `<lease_id>` 不存在（`not_found`）或终止进程遇系统错误、`upgrade` 网络不可达/GitHub API 失败（含 404/403/5xx）/无匹配产物/SHA256 校验失败/解包或替换 I/O 失败、`reset` 暂未开放 |
| `2` | 参数或冲突错误 | 非法 `--on` 值、非法或 `<=0` 的 `--for`、`min-battery` 超出 `5..95`、`display-sleep` 非整数或超出 `0..180`、`lock-on-lid-close` 非 `on\|off`、`thermal-guardrail` 非 `on\|off`、`config set` 未知键、`run` 误带 `--for`/`--min-battery`/`--thermal-guardrail`、`run` 租约级 flag 值非法、`run` 缺少命令、`lease` 未知子命令、`lease list` 多余参数、`lease stop` 缺少或多余 `<lease_id>`、`upgrade` 非法 `tag`/多余参数/未知 flag、`completion` 未知 shell/多余参数/未知 flag、`install` 未知 flag、传入已废弃别名（如 `--duration`/`--on-battery`） |
| `3` | 权限不足、daemon 未就绪或环境不支持 | 非 root 执行 `install`/`uninstall`（或 `install --idempotent` 确认未加载时非 root 执行、或只读探测因拒绝访问 `EACCES`/`EPERM`/`unauthorized` 处于未知态）、daemon 未安装或未运行（UDS 不可达）、`LOCAL_PEERCRED` 凭证无效/无权限（`unauthorized`）、`lease stop` 尝试停止非本用户租约且非 `root`（`forbidden`）、`upgrade` 目标二进制目录无写权限或检测到 Homebrew 安装、菜单栏 GUI 运行在无图形会话（SSH/无头）环境、非 macOS/Apple Silicon 平台 |
| 子进程退出码 / `128+sig` | 前台 `run` 透传 | 前台 `lid-awake run -- <cmd>` 成功启动子进程后，严格透传子进程退出码；子进程被信号终止返回 `128 + signal`（`--detach` 模式不等待子进程，启动成功后直接返回 `0`） |

### 7.2 可执行错误信息规范

所有错误输出至 `stderr`，必须指出原因并尽可能给出可直接复制执行的修复命令：
- 非 root 执行安装：`权限不足：安装后台服务需要管理员权限。请运行：sudo lid-awake install`
- daemon 未运行：`后台服务未运行（无法连接 /var/run/lid-awake.sock）。请先运行：sudo lid-awake install`
- `run` 误带 `--for`：`参数错误：run 不支持 --for 参数。定时保活请使用：lid-awake enable --for <duration>`
- `run` 误带 `--min-battery`：`参数错误：run 不支持 --min-battery（低电量护栏全局生效）。请使用：lid-awake config set min-battery <pct>`
- `lease stop` 租约不存在（退出码 `1`）：`未找到活跃租约 <lease_id>（可能已结束）。运行 lid-awake lease list 查看当前活跃租约。`
- `lease stop` 停止非本用户租约（退出码 `3`）：`权限不足：租约 <lease_id> 不属于当前用户。如需强制停止，请使用管理员权限运行：sudo lid-awake lease stop <lease_id>`
- `LOCAL_PEERCRED` 无权限/凭证无效（退出码 `3`）：`权限不足：无法验证当前本地用户身份（LOCAL_PEERCRED 校验失败）。`
- `display-sleep` 越界：`参数错误：display-sleep 必须为 0..180 之间的整数（单位分钟，0 表示不主动熄灭）。例：lid-awake config set display-sleep 1`
- `lock-on-lid-close` 非法值：`参数错误：lock-on-lid-close 仅支持 on 或 off。例：lid-awake config set lock-on-lid-close on`
- `thermal-guardrail` 非法值：`参数错误：thermal-guardrail 仅支持 on 或 off。例：lid-awake config set thermal-guardrail off`
- `uninstall` 还原 `displaysleep` 失败：`恢复安装前显示睡眠设置失败：<err>。请手动执行：sudo pmset -c displaysleep <ac> && sudo pmset -b displaysleep <battery>`
- `upgrade` Homebrew 安装检测（退出码 `3`）：`检测到当前 lid-awake 通过 Homebrew 安装（<path>），请使用 brew upgrade lid-awake 升级。`
- `upgrade` 目标目录权限不足（退出码 `3`）：`权限不足：无法写入 <dir>。请使用管理员权限运行：sudo lid-awake upgrade [tag]`
- `upgrade` 网络或 GitHub API 失败（退出码 `1`）：`查询 GitHub Release 失败（<原因>）。请检查网络连接或稍后重试（如触发 API 限流，可设置 GITHUB_TOKEN 环境变量后重试）。`
- `upgrade` 找不到匹配产物（退出码 `1`）：`Release <tag> 缺少适配产物 <asset> 或 SHA256SUMS，请检查 https://github.com/fimreal/lid-awake/releases 确认发布资产。`
- `upgrade` SHA256 校验失败（退出码 `1`）：`校验失败：<asset> 的 SHA256 与 SHA256SUMS 不一致（已中止替换，当前二进制未修改）。请重新尝试或手动核验 Release 页面。`
- `completion` 未知 shell（退出码 `2`）：`参数错误：不支持的 shell "<shell>"（支持：bash、zsh、fish）。例：lid-awake completion zsh`
- `install --from-brew` 首次未安装（非阻断引导）：`提示：尚未注册后台服务；请在终端运行 sudo lid-awake install 完成一次性安装（不会阻断 brew 安装/升级）。`
- 菜单栏 GUI 无图形会话降级（退出码 `3`）：`环境不支持：当前会话无可用 macOS 图形桌面（WindowServer 不可达），请改用 CLI 命令（如 lid-awake status）。`

---

## 8. 分发与版本管理

1. **Homebrew Tap**：
   - 一等安装方式为自定义 tap：`brew tap fimreal/tap && brew install lid-awake`。CLI 分发继续采用 Formula 而非 cask，因为主发布物是单二进制 CLI tarball，无头环境与纯 CLI 用户不强制安装 GUI 应用包（未来若通过 Homebrew 分发菜单栏 GUI，将另设独立 Cask 解耦，见 §14.6）。
   - 平台约束与本规格保持一致：Formula 声明 `depends_on :macos` 与 `depends_on arch: :arm64`（仅限 Apple Silicon macOS），并提供 `test do` 块校验 `lid-awake version` 输出包含当前版本号。
   - **静态命令行补全安装（§12）**：在 `Formula/lid-awake.rb` 的 `def install` 中，在安装 `bin.install "lid-awake"` 后，使用非特权纯静态生成将 `bash`、`zsh`、`fish` 补全脚本安装至 Homebrew 标准补全目录（如 `generate_completions_from_executable(bin/"lid-awake", "completion")`），随 `brew uninstall` 自动清理，不改写用户 dotfiles。
   - **升级/安装后非特权幂等 `post_install` 钩子（§13）**：
     - Formula 的 `def install` 与 `def post_install` **严禁调用 `sudo`（包括 `sudo -n`）、`pmset` 或直接调用 `launchctl bootstrap/bootout`**，符合最小化 `sudo` 暴露原则。
     - `def post_install` 在 `brew install` / `brew upgrade` / `brew reinstall` 后以非特权方式调用 `#{opt_bin}/lid-awake install --from-brew`（支持环境变量 `HOMEBREW_LID_AWAKE_SKIP_INSTALL=1` 禁用，带 `HOMEBREW_` 前缀以穿透 Homebrew 默认环境过滤），且必须用非抛异常执行与异常捕获包装为非阻断警告，**任何失败均不得阻断 Homebrew 安装或升级**。
     - 幂等与权限语义详见 §13：只要 `launchctl` 或 UDS `ping` 任一确认服务已运行即安全跳过 `bootstrap`（不写入任何文件；若运行中 daemon 版本落后、plist 缺失或 plist 仍指向旧 Cellar/非 root 路径则输出非阻塞提醒）；探测未知态（超时、拒绝访问等）安全跳过不写入；仅确认未加载且当前非 `root` 时不尝试提权、仅引导用户运行 `sudo lid-awake install`。
   - Formula 的 `caveats` 明确提示服务安装、升级与卸载边界：
     - 首次安装服务：`sudo lid-awake install`（将 daemon 原子部署至 `/Library/Application Support/lid-awake/lid-awake` 并注册 root LaunchDaemon，同时快照 `original_display_sleep`）；
     - 升级与自动钩子：通过 `brew upgrade lid-awake` 更新 CLI 二进制并自动触发非阻断幂等检查（可用 `HOMEBREW_LID_AWAKE_SKIP_INSTALL=1` 禁用）；`brew` 不会替换已批准的 root daemon 二进制，若需让后台服务升级到新版本或迁移旧 plist，请显式运行 `sudo lid-awake install`（重装保护会保留既有 `original_display_sleep` 与 `state.json`；单靠 `launchctl kickstart` 不会替换 daemon 二进制或迁移旧 plist）；
     - 卸载：卸载前必须先运行 `sudo lid-awake uninstall`（按固定顺序恢复 `disablesleep 0`、还原 `original_display_sleep` 并清理 LaunchDaemon、root 托管 daemon 二进制与状态文件），再运行 `brew uninstall lid-awake`。
   - 本仓库维护 `Formula/lid-awake.rb` 作为与 `fimreal/homebrew-tap` 同步的 Formula 定义：每次 GitHub Release 发布后，维护者将 `version` 更新为对应已发布 release tag 去掉 `v` 的版本，将 `url` 指向该 release 的 `lid-awake_<tag>_darwin_arm64.tar.gz` 资产，并将 `sha256` 更新为该 release `SHA256SUMS` 中对应的 64 位十六进制校验和（不得保留 `0.0.0` 或占位 checksum 作为可安装状态，也不得凭本地构建计算或猜测 checksum）。当前 tap 仓库未纳入本仓库，首次发布需先创建/配置 `fimreal/homebrew-tap` 并同步提交 `Formula/lid-awake.rb`。
2. **GitHub Release 与 `upgrade` 自更新**：
   - GitHub 同步仓 `fimreal/lid-awake` 通过 `.github/workflows/release.yml` 在推送 `v*` tag 时自动构建并发布 `lid-awake_<tag>_darwin_arm64.tar.gz` 与 `SHA256SUMS`（当前为 ad-hoc 签名）。菜单栏 GUI 实现后（§14.6），`build-macos` 路径另行产出独立可选资产 `LidAwake_<tag>_darwin_arm64.zip` 并记入同一 `SHA256SUMS`，绝不改动 CLI 压缩包命名、结构与 `lid-awake upgrade` 契约；`build-ubuntu` fallback 路径自动跳过 GUI bundle 构建且不阻断 CLI Release 发布。
   - **单资产精确校验约定（双资产共用 `SHA256SUMS` 时必守）**：当 `SHA256SUMS` 同时包含 CLI 与 GUI 两条校验记录时，仅下载单个资产的用户若直接执行全量 `shasum -a 256 -c SHA256SUMS` 会因缺少另一文件返回退出码 `1`。因此 `README.md` 与自动生成的 Release Notes 必须给出**按所选文件名精确匹配唯一条目**的校验命令（条目缺失、重复或哈希不匹配均必须失败并返回非零退出码）：
     ```bash
     ASSET="lid-awake_${TAG}_darwin_arm64.tar.gz"   # 下载 GUI 时改为 LidAwake_${TAG}_darwin_arm64.zip
     ENTRY="$(awk -v f="${ASSET}" '$2 == f || $2 == "*" f { print }' SHA256SUMS)" && \
       test "$(printf '%s\n' "${ENTRY}" | grep -c .)" -eq 1 && \
       printf '%s\n' "${ENTRY}" | shasum -a 256 -c -
     ```
   - **双路径构建策略（macOS 优先 + Ubuntu 自动 fallback，QEST-303）**：
     - **优先路径（`build-macos`）**：在 `macos-14`（Apple Silicon `arm64` 原生 runner，预装 Xcode CLT）上以 `GOOS=darwin GOARCH=arm64 CGO_ENABLED=1` 原生构建，完整编入 `//go:build darwin && cgo` 实现（`internal/sys/lock_darwin.go`、`lid_watch_darwin.go`、`power_watch_darwin.go`）。该 job 设置超时上限（如 `timeout-minutes: 15`），避免因 GitHub hosted macOS runner 资源紧张、排队过久或无法分配导致 Release 卡死。
     - **降级路径（`build-ubuntu`）**：当且仅当 `build-macos` 未成功（包含 runner 不可用、构建失败 `failure` 或超时取消 `cancelled`）时自动触发，在 `ubuntu-24.04` 上以 `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0` 交叉编译；当 `build-macos` 成功时跳过 `build-ubuntu`。
     - **统一发布（`release`）**：依赖 `[build-macos, build-ubuntu]`，仅在至少一条构建路径成功时下载对应产物并创建 GitHub Release；两条构建路径均失败时跳过发布，不得发布空 Release。两条路径产出相同的资产命名（`lid-awake_<tag>_darwin_arm64.tar.gz` 与 `SHA256SUMS`），并通过工作流 artifact 传递构建路径标记。
   - **双路径功能差异与降级契约**：
     - **macOS 原生构建（`CGO_ENABLED=1`）**：启用 `SACLockScreenImmediate` 锁屏主路径（失败时仍按 §4.5.4 自动回退 `pmset displaysleepnow`）以及 IOKit 合盖/电源实时事件监听（保留 §4.5.1 轻轮询兜底）。
     - **Ubuntu 交叉编译（`CGO_ENABLED=0`，fallback）**：仅链接 `lock_other.go` / `lid_watch_other.go` / `power_watch_other.go` 占位实现；`SACLockScreenImmediate` 不可用，合盖锁屏按 §4.5.4 自动回退至 `pmset displaysleepnow` 并依赖系统锁屏密码策略；合盖与电源 IOKit 事件监听退化为 Noop，由 §4.5.1 的定时轻轮询与周期状态巡检兜底。**降级契约底线：无论采用哪条构建路径，核心 `pmset -a disablesleep 1/0` 防睡保活、租约管理、低电量护栏、温度护栏（纯命令 `notifyutil` 探测与监听）与 `displaysleep` 控屏能力均必须保持完整可用、不受影响**。
     - **Release Notes 构建来源标明**：每次发布自动生成的 Release Notes 必须明确标明本次产物由哪条路径构建（`macOS 原生` 或 `Ubuntu 交叉编译（fallback）`），并在 fallback 构建时提示用户在「系统设置 → 锁定屏幕」核对密码锁定策略。
   - **macOS Deployment Target 与签名约定**：
     - macOS 原生构建显式指定 `MACOSX_DEPLOYMENT_TARGET=12.0`：结合 `go.mod` 中 `go 1.24`（最低支持 macOS 11）与 `internal/sys/lid_watch_darwin.go` 使用的 macOS 12.0 常量 `kIOMainPortDefault`，将最低系统兼容目标锁定在 macOS 12（Monterey），避免 runner 上高版本 Xcode SDK 导致旧版 macOS 无法加载二进制。
     - **ad-hoc 签名说明不变**：无论是 macOS 原生构建还是 Ubuntu 交叉编译，当前均不做 Apple Developer ID 正式签名与 Notarization 公证（`darwin/arm64` 二进制仅含 ad-hoc 签名），首次运行触发 Gatekeeper 拦截时仍沿用上述按所选文件名精确匹配唯一条目的 `SHA256SUMS` 校验与 `xattr -d com.apple.quarantine` / 右键打开说明。
   - 非 Homebrew 安装的二进制可通过 `lid-awake upgrade [tag]` 查询 Release、校验 SHA256 并原子替换升级/回退，保留 `.bak` 副本，替换后提示 Gatekeeper 解除方式与按需重启 daemon（不自动执行 `install`）。Homebrew 托管路径仍由 CLI 检测并以退出码 `3` 拒绝自更新，提示 `brew upgrade lid-awake`；`update` 别名保持相同语义，不得覆写 Formula 管理的文件。

3. **开发者构建**：支持 `go install` 与 `make build`，供开发与本地源码验证。
4. **版本信息注入**：构建时通过 Go `-ldflags` 注入 `version`、`commit`、`buildDate`，由 `lid-awake version` 输出并参与 `upgrade` 版本对比。
5. **正式代码签名与公证（远期）**：待具备 Apple Developer ID 后，为 GitHub Release 二进制补齐正式签名与 Notarization 公证，消除首次运行 Gatekeeper 拦截。

---

## 9. 测试策略与接口抽象

### 9.1 依赖注入接口

为保证核心状态机与 macOS 系统调用完全解耦（可在 Linux CI 全量运行纯 Go 单测），所有系统交互抽象为接口：

```go
// DisplaySleepProfile holds separate AC and Battery displaysleep values (minutes).
type DisplaySleepProfile struct {
    AC      int `json:"ac"`
    Battery int `json:"battery"`
}

// ScreenLockPolicy represents the parsed output of `sysadminctl -screenLock status`.
type ScreenLockPolicy struct {
    Mode         ScreenLockMode `json:"mode"`          // "immediate" | "delay" | "off" | "unknown"
    DelaySeconds int            `json:"delay_seconds"` // >0 only when Mode == "delay"
}

type PowerController interface {
    GetSleepDisabled(ctx context.Context) (bool, error)
    SetSleepDisabled(ctx context.Context, disabled bool) error
}

// DisplayController abstracts `pmset -g` / `pmset -g custom` / `pmset -a/-c/-b displaysleep`
// and `pmset displaysleepnow`.
type DisplayController interface {
    GetDisplaySleep(ctx context.Context) (int, error)
    GetDisplaySleepProfile(ctx context.Context) (DisplaySleepProfile, error)
    SetDisplaySleepAll(ctx context.Context, minutes int) error
    RestoreDisplaySleepProfile(ctx context.Context, profile DisplaySleepProfile) error
    DisplaySleepNow(ctx context.Context) error
}

// ConsoleUserResolver resolves the currently active macOS GUI console login user UID.
type ConsoleUserResolver interface {
    ActiveConsoleUID(ctx context.Context) (uid int, loggedIn bool, err error)
}

// ScreenLocker abstracts locking the active user's GUI session via SACLockScreenImmediate
// (`launchctl asuser <uid> <bin> __lock-screen`).
type ScreenLocker interface {
    LockImmediate(ctx context.Context, uid int) error
}

// ScreenLockPolicyProbe abstracts `sysadminctl -screenLock status`.
type ScreenLockPolicyProbe interface {
    GetScreenLockPolicy(ctx context.Context, uid *int) (ScreenLockPolicy, error)
}

type SystemProbe interface {
    Snapshot(ctx context.Context) (SystemSnapshot, error)
}

type Clock interface {
    Now() time.Time
    After(d time.Duration) <-chan time.Time
}

type StateStore interface {
    Load() (PersistedState, error)
    Save(state PersistedState) error
}

// DisplayOverrideStore persists display_sleep_override_active and pre_override_display_sleep
// (backed by /var/db/lid-awake/daemon.json) to prevent baseline corruption across daemon crashes.
type DisplayOverrideStore interface {
    LoadDisplayOverride() (active bool, original *DisplaySleepProfile, preOverride *DisplaySleepProfile, err error)
    SaveDisplayOverride(active bool, preOverride *DisplaySleepProfile) error
}

type ProcessRunner interface {
    Run(ctx context.Context, name string, args []string) (exitCode int, err error)
}

type PowerEventWatcher interface {
    Watch(ctx context.Context) <-chan struct{}
}

// LeasePolicy holds optional per-lease policy overrides (nil means inherit global state.json).
type LeasePolicy struct {
    On             *OnPolicy `json:"on"`
    DisplaySleep   *int      `json:"display_sleep"`
    LockOnLidClose *bool     `json:"lock_on_lid_close"`
}

// LeaseTerminator abstracts verifying process owner UID (anti-PID-reuse) and stopping
// a lease's wrapper/child process (SIGTERM with grace timeout -> SIGKILL escalation).
type LeaseTerminator interface {
    TerminateLeaseProcess(ctx context.Context, pid int, childPID *int, ownerUID uint32, grace time.Duration) (signal string, exited bool, err error)
}

// LidEventWatcher emits notifications when AppleClamshellState changes.
type LidEventWatcher interface {
    Watch(ctx context.Context) <-chan struct{}
}

// ThermalEventWatcher emits notifications when macOS Thermal Pressure level changes
// (pure Go via `notifyutil -w com.apple.system.thermalpressurelevel`, CGO_ENABLED=0 compatible).
type ThermalEventWatcher interface {
    Watch(ctx context.Context) <-chan struct{}
}

// ReleaseSource queries release metadata (latest or by tag) from GitHub Releases.
type ReleaseSource interface {
    LatestRelease(ctx context.Context) (Release, error)
    ReleaseByTag(ctx context.Context, tag string) (Release, error)
}

// AssetDownloader downloads release archives and SHA256SUMS files.
type AssetDownloader interface {
    Download(ctx context.Context, url string, maxBytes int64) ([]byte, error)
}

// BinaryReplacer resolves target binary path, checks Homebrew/permissions,
// backs up the old binary, and atomically replaces it with the new binary.
type BinaryReplacer interface {
    Resolve(exePath string) (resolvedPath string, err error)
    CheckWritable(resolvedPath string) error
    Replace(resolvedPath string, newBinary []byte) (ReplaceResult, error)
}

// DaemonChecker detects whether the local LaunchDaemon is currently running.
type DaemonChecker interface {
    IsDaemonRunning(ctx context.Context) bool
}

// Launchctl abstracts launchd read-only probe (`launchctl print`) and lifecycle operations
// (`bootout` / `bootstrap`) for unit testing install, uninstall, and §13 brew post_install idempotency.
type Launchctl interface {
    IsLoaded(ctx context.Context, serviceTarget string) (bool, error)
    Bootout(ctx context.Context, serviceTarget string) error
    Bootstrap(ctx context.Context, domainTarget, plistPath string) error
}

// MenuStatusClient abstracts UDS IPC calls used by the §14 menu bar GUI so all state-mapping,
// menu action enablement, and reconnect-backoff logic is unit-testable in pure Go on Linux CI.
type MenuStatusClient interface {
    Ping(ctx context.Context) (PingResponse, error)
    Status(ctx context.Context) (StatusReport, error)
    Enable(ctx context.Context, on OnPolicy, forDuration string) (StatusReport, error)
    Disable(ctx context.Context) (StatusReport, error)
    ListLeases(ctx context.Context) ([]Lease, error)
    StopLease(ctx context.Context, leaseID string) (LeaseStopResult, error)
}
```

### 9.2 分层测试要求

1. **纯 Go 单元测试（Linux CI 必须全量通过）**：
   - **`Reconcile` 核心防睡状态机全矩阵测试**：
     - `enabled` × `on (ac/battery)` × `power_source (ac/battery)` × `active_leases (0/1/N)` × `expires_at (nil/未过期/已过期)`。
     - 低电量滞回边界：默认 20%/25% 下测试 `21% → 20% → 19%（停）→ 20%（仍停）→ 24%（仍停）→ 25%（恢复）`；自定义阈值 `min_battery = 95` 时验证恢复阈值封顶 `100%`；插电后立即解除低电量暂停。
     - 漂移检测与自愈：`want_awake=true` 且 mock `GetSleepDisabled()` 返回 `false` 时，验证自动重新调用 `SetSleepDisabled(true)` 并标记 `config-drift`。
     - **温度护栏全矩阵测试（v1.1 新增必测）**：
       - 等级映射边界：`nominal` / `moderate` / `heavy` 不告警不干预放行；`trapping` / `sleeping` 立即打印 warn 并触发锁定（还原 `displaysleep`、置 `disablesleep 0`、持久 `enabled=false` 且清空 `expires_at`）；`unknown` 在未锁定时安全放行、在已锁定时保持锁定不解除。
       - 锁定与不自动恢复：`trapping` / `sleeping` 触发后，热压力回落至 `heavy` / `moderate` / `nominal` 仍保持 `want_awake=false`、`guardrails.thermal.active=true`、`effective.reason="thermal"`；外部在锁定期间将 `SleepDisabled` 改为 `1` 时对账压回 `0`；`config set`（除 `thermal-guardrail off` 外）不解除锁定。
       - 解锁边界：降温至 `trapping` 以下后显式 `enable` 解除锁定并恢复保活；仍处于 `trapping` 及以上时 `enable` 立即重新触发锁定；无活跃租约时 `disable` 清除内存锁定态，有活跃租约时 `disable` 不解除锁定。
       - 全局不可绕过：已有活跃 `run` 租约与锁定期间新发起的 `run` 租约（含 `--on battery`、`--display-sleep`、`--lock-on-lid-close` 覆盖）均被温度护栏阻断。
       - 开关语义（`thermal-guardrail=off`）：`on` 下 `heavy` 不告警不触发、`trapping`/`sleeping` 触发强制关闭；`off` 下任何等级（含 `trapping` / `sleeping`）均不打印护栏 warn、不向 `stderr` 输出护栏告警、`want_awake` 保持 `true`、`thermal_locked`（`guardrails.thermal.active`）保持 `false`、`disablesleep` 不被置 `0`、持久 `enabled` 不被修改；从 `on` 切到 `off` 清除既有 `thermal_locked` 但不自动 `enable`；从 `off` 切回 `on` 立即对账（若仍 `>= trapping` 则立即触发锁定）。
       - `enable` 默认规则提示：`lid-awake enable` 成功输出在五语下均提示默认 `trapping` 才关闭并可 `config set thermal-guardrail off` 关闭。
       - `status --json` 契约与纯净性：`guardrails.thermal.supported=true`、`guardrails.thermal.enabled` 与 `desired.thermal_guardrail` 准确反映开关状态、6 个顶层键及退出码不变、`--json` 模式下 `stderr == ""`。
     - `run` 不干扰持久策略测试：在已 `enable`（无 `--for` 与带 `--for` 两种场景）状态下申请并释放一个或多个 `run` 租约，断言 `state.json` 全部持久字段均未被修改，且租约释放后持久策略仍按原状态生效。
   - **合盖自动熄屏与锁屏状态机测试（新增必测矩阵）**：
     - **默认行为**：`display_sleep=1`、`lock_on_lid_close=true`、`want_awake=true`、无外接屏：`open → closed` 经过 `1.5s` 防抖窗口后，断言调用 `SetDisplaySleepAll(1)` 与 `LockImmediate(uid)`；`closed → open` 后断言调用 `RestoreDisplaySleepProfile(preOverride)`，且不改写 `disablesleep`。
     - **防抖与冷却**：
       - `open → closed` 后 `0.8s`（`< 1.5s`）内重开为 `open`，断言既不锁屏也不修改 `displaysleep`。
       - 锁屏触发后 `2s`（`< 5s` 冷却期）内再次 `closed → open → closed`（并过 `1.5s` 稳定窗口），断言跳过重复锁屏（`last_outcome == "skipped-cooldown"`），但 `displaysleep` 正常重新施加。
       - 持续 `closed` 多次 `Reconcile`（含电源事件与周期巡检）不重复触发锁屏。
       - 启动态 `unknown → closed` 不触发锁屏，但声明式施加 `displaysleep`。
       - 探测失败 `lid_state == unknown` 不误触发边沿、不误还原 `displaysleep`。
     - **`display-sleep = 0` 边界**：
       - `display_sleep=0` + `lock_on_lid_close=true`：合盖不调用 `SetDisplaySleepAll`，正常调用 `LockImmediate`。
       - `display_sleep=0` + `lock_on_lid_close=false`：合盖既不改 `displaysleep` 也不锁屏。
       - 合盖覆写生效中动态执行 `config set display-sleep 0`：立即调用 `RestoreDisplaySleepProfile` 还原原值。
     - **外接显示器边界**：
       - `external_display=true` 时合盖：跳过锁屏（`skipped-external-display`），不覆写 `displaysleep`。
       - 已合盖且 `external_display: true → false`（拔掉外接屏）：立即施加 `displaysleep` 并触发一次锁屏。
       - `external_display=nil`（探测失败）：fail-safe 按无外接屏正常执行熄屏与锁屏。
     - **锁屏失败回退与策略分级**：
       - `LockImmediate` 失败 → 验证调用 `DisplaySleepNow()`，且 `disablesleep` 保持 `1` 不受影响。
       - 分别搭配 `sysadminctl` 返回 `immediate` / `delay 60s` / `off` / `unknown`，断言 `last_method`、`last_outcome`、`fallback_warning` 完全符合规格。
       - `LockImmediate` 与 `DisplaySleepNow` 均失败 → 断言 `last_outcome == "failed"`、`last_error != nil`，且 `disablesleep` 仍保持 `1`。
       - `ActiveConsoleUID` 返回 `loggedIn == false`（登录界面）→ 断言跳过锁屏（`skipped-no-console-user`），不触发回退。
     - **电量与 `want_awake` 联动**：
       - `want_awake == false`（关闭 / `on-battery` / `low-battery` / 过期）时合盖：不触发锁屏、不覆写 `displaysleep`。
       - 合盖保活中电量跌破 `min_battery`：`want_awake` 变 `false`，断言同时还原 `displaysleep` 并置 `disablesleep 0`。
       - 活跃 `run` 租约期间（即使 `enabled == false`）合盖：触发熄屏与锁屏；租约释放后还原 `displaysleep` 与 `disablesleep 0`。
     - **崩溃防污染与 `displaysleep` 漂移自愈**：
       - 模拟 `display_sleep_override_active == true`、`pre_override_display_sleep = {ac: 10, battery: 5}` 且系统当前 `displaysleep == 1` 下重启 daemon：盒盖打开时断言还原为 `{ac: 10, battery: 5}`（而非错误采样 `1`）。
       - 合盖覆写期间 mock `GetDisplaySleep()` 返回 `30`：断言标记 `effective.display_sleep.drift_detected = true` 并自动重施加 `SetDisplaySleepAll(1)`。
   - **租约级策略覆盖与多租约冲突合并测试（新增必测矩阵）**：
     - **默认继承与无状态污染**：未传租约级 flag 的 `run` 租约动态继承全局 `state.json`（含租约运行期间修改 `config set` / `enable` 时未覆盖字段随之生效）；任意租约级覆盖增删改均不修改 `state.json`（断言 `StateStore.Save` 调用次数为 `0`）。
     - **单租约覆盖**：
       - `enabled=false` 或 `enabled=true (--on ac)` 时，单租约传 `--on battery`：电池供电下 `want_awake=true`；电量跌破全局 `min_battery` 仍触发低电量滞回暂停（`reason="low-battery"`），充回 `resume_battery` 自动恢复（验证低电量护栏全局生效、不可绕过）。
       - 单租约传 `--display-sleep 0` / `--display-sleep 5` 与 `--lock-on-lid-close off` / `on`：分别验证合盖覆写时长、跳过覆写与锁屏触发/跳过（且触发锁屏仍走既有 root daemon `ScreenLocker` + 回退链路）。
     - **多租约与持久策略冲突合并矩阵（取“更激进”规则）**：
       - 供电 `on`：`ac` + `battery` → 电池供电下 `want_awake=true`，且仅满足供电条件的 `qualifying_sources` 参与合盖熄屏/锁屏合并（例如电池供电下，未满足的持久 `--on ac` 的 `display_sleep=1`/`lock=on` 不影响电池运行的 `--on battery --display-sleep 0 --lock-on-lid-close off` 租约）。
       - 显示睡眠 `display_sleep`：`1` vs `5` → `1`；`2` vs `0` → `2`；`0` vs `0` → `0`；全局 `display_sleep=0` + 租约 `--display-sleep 2` → 合盖生效 `2` 且 `NeedsLidPoll() == true`。
       - 锁屏 `lock_on_lid_close`：`on` vs `off` → `on`；`off` vs `off` → `off`。
     - **租约回收与动态重算**：合盖态下持有更激进策略（如 `display_sleep=1` 或 `on=battery`）的租约正常退出、被 `lease stop` 停止或 UDS EOF 断开后，立即按剩余来源重新求值（`displaysleep` 从 `1` 切至 `5` 或从 `2` 还原原值，电池供电下仅剩 `--on ac` 时立即退回 `on-battery` 并置 `disablesleep 0`）。
   - **UDS 租约、`lease list` / `lease stop` 与 `LOCAL_PEERCRED` 鉴权测试（新增）**：
     - 多客户端并发（含前台与 `--detach` 混跑、带不同租约级 `policy`）申请/释放；`acquire_lease`（含旧客户端无 `policy` 字段向后兼容、非法 `policy` 返回 `invalid_argument`）+ `update_lease` 上报与 `status` / `lease list` 展示；UDS EOF 断连立即回收与状态重算（并还原 `displaysleep`）。
     - `lease_list`：空列表返回 `[]`（非 `null`）、多租约按 `started_at` + `id` 稳定排序、`policy` 三态字段（覆盖值 / `null`）序列化正确。
     - `lease_stop` 鉴权矩阵：
       - 本用户（`cred.UID == lease.owner_uid`）允许停止；
       - `root`（`cred.UID == 0`）允许停止任意用户租约；
       - 其他普通用户（`cred.UID != lease.owner_uid && cred.UID != 0`）返回 `forbidden`（CLI 退出码 `3`），且租约与目标进程均不被影响；
       - 无效/匿名 `LOCAL_PEERCRED` 返回 `unauthorized`（CLI 退出码 `3`）；
       - 不存在的 `lease_id` 返回 `not_found`（CLI 退出码 `1`）；
       - 空 `lease_id` 返回 `invalid_argument`（CLI 退出码 `2`）。
     - `lease_stop` 进程终止与连接回收（注入 mock `LeaseTerminator`）：验证先释放租约并 reconcile、向匹配 UID 的 wrapper 发送 `SIGTERM`、宽限超时升级 `SIGKILL`、进程已退出（`ESRCH`）幂等成功、PID 属主 UID 不匹配时拒绝误杀（防 PID 复用）、关闭原长连接时不触发重复释放错误。
   - **`StateStore` 测试**：
     - 原子写入、属主（目标用户 `uid:gid`）与权限校验（目录 `0700` / 文件 `0600`）、缺失初始化、损坏 JSON 备份与安全降级、FileVault 登录前降级与恢复。
     - **旧版 `state.json` 向后兼容测试**：加载不含 `display_sleep`、`lock_on_lid_close`、`thermal_guardrail` 的旧版 JSON，断言回填 `display_sleep=1`、`lock_on_lid_close=true`、`thermal_guardrail="on"`；加载显式包含 `"display_sleep": 0, "lock_on_lid_close": false, "thermal_guardrail": "off"` 的 JSON，断言保持 `0`、`false` 与 `"off"`；加载非法 `thermal_guardrail`（如 `""` / `"true"` / `"invalid"`）触发损坏备份并降级默认 `"on"`。
   - **CLI 参数解析与输出测试**：
     - 退出码 `0/1/2/3`；`config set display-sleep`（`0` / `1` / `180` / `-1` / `181` / `abc`）、`config set lock-on-lid-close`（`on` / `off` / `true` / `1`）与 `config set thermal-guardrail`（`on` / `off` / `true` / `1` / `yes` / `ON`）；拒绝废弃别名；
     - `run` 参数校验：接受 `--detach`、`--on ac|battery`、`--display-sleep 0..180`、`--lock-on-lid-close on|off`（含 `--flag=val`），仍拒绝 `--for` 与 `--min-battery` 返回 `2`，非法值返回 `2`；
     - `lease` 子命令测试：`lease` / `lease --help` / `help lease`、`lease list`（空与非空）、`lease list --json` schema、`lease stop <id>`（成功 `0` / 不存在 `1` / 缺参 `2` / 非本用户 `3` / daemon 未运行 `3`）及错误提示文案；
     - `status --json` 向后兼容校验（既有 6 个顶层键与字段名不变，`desired.active_leases[]` 含既有字段 + 新增 `policy`）；端到端断言 `stderr == ""` 且 `stdout` 可解析为 JSON。
     - 活跃 lease 且 displaysleep 恢复失败时，命令级验证 `disable` 告警出现在 stderr 且退出码为 `0`；验证 install/uninstall/upgrade 的 stderr 告警通道。
   - **`install` / `uninstall` 顺序与还原测试**：
     - `install` 快照 `pmset -g custom` 写入 `daemon.json.original_display_sleep`；重复 `install` 保留已有 `original_display_sleep` 不覆写。
     - `install` 时序竞争与成功文案测试：`bootout` 后短暂等待再 `bootstrap`；覆盖首次 `bootstrap` 报 `EIO` / `exit status 5` 重试一次成功、首次即成功不重复等待、非 `EIO` 错误不重试直接失败；覆盖 CLI `install` 成功后依据 `state.json` 实际 `enabled` 输出对应五语文案（`enabled=true`、`enabled=false` 及缺失/损坏降级）。
     - `uninstall` 通过 mock 记录调用序列，断言顺序严格为：`SetSleepDisabled(false)` → `RestoreDisplaySleepProfile(original)` → `bootout` → 文件删除；测试 `SetSleepDisabled(false)` 失败时快速中止、测试 `RestoreDisplaySleepProfile` 失败返回退出码 `1` 并输出手动命令、测试缺少 `original_display_sleep` 时降级提示并完成卸载。
   - **Homebrew 分发约束与自动 `install` 钩子测试（§8、§13）**：
     - 验证 `Formula/lid-awake.rb` 的发布 URL 与 `version` 严格匹配（非 `0.0.0` 占位）、`sha256` 为合法 64 位十六进制真实校验和（非占位符）、声明 `depends_on :macos` 与 `depends_on arch: :arm64`、`def install` 仅安装二进制与静态补全脚本且不包含 `sudo` / `launchctl` / `pmset`、`def post_install` 仅以非特权与非阻断捕获方式调用 `lid-awake install --from-brew`（支持 `HOMEBREW_LID_AWAKE_SKIP_INSTALL` 禁用、严禁 `sudo` / `sudo -n` / `pmset` / 直接 `launchctl` 写入）、`caveats` 明确给出 `sudo lid-awake install`、`brew upgrade lid-awake` 与 `sudo lid-awake uninstall` 边界且包含 `test do` 校验块；可用环境执行 `ruby -c Formula/lid-awake.rb` 语法检查。
     - 验证 `install --idempotent` / `install --from-brew` 全优先级与异常状态矩阵（注入 mock `Launchctl`、`PingDaemon`、`EUID` 与临时文件系统）：
       - **任一确认运行即跳过（最高优先级）**：`launchd == active` 或 `ping == active`（包括 **plist 文件缺失但 daemon 仍在线**、以及 **`launchd` 与 `ping` 探测结果冲突** 的两种组合），无论 `EUID == 0` 还是 `EUID != 0`，断言 `Bootout` 与 `Bootstrap` 调用次数均为 `0`、不写入任何文件（plist / daemon 二进制 / `daemon.json` / `state.json` 零写入）、返回退出码 `0`；当版本落后、plist 缺失或 plist 指向非 `/Library/Application Support/lid-awake/lid-awake` 旧路径时输出非阻塞提醒（引导显式执行 `sudo lid-awake install`，不引导 `kickstart`）。
       - **未知态 fail-safe（次高优先级）**：任一探针为 `unknown`（如超时、`EACCES`/`EPERM`、`unauthorized` 或异常错误）且另一探针不为 `active` 时，断言 `Bootout` / `Bootstrap` 与全部文件写入次数均为 `0`；`--from-brew` 输出警告并返回 `0`；`--idempotent` 按原因返回明确错误码（权限类拒绝返回 `3`，超时/其他运行时探测失败返回 `1`）。
       - **双确认未加载（`launchd == inactive && ping == inactive`）**：非 `root`（`EUID != 0`）不尝试提权、不写任何文件，`--from-brew` 提示 `sudo lid-awake install` 并返回 `0`，`--idempotent` 返回退出码 `3`；`root`（`EUID == 0`）执行标准 `install` 流程（含原子部署至 root 托管固定路径、`original_display_sleep` 重装保护与 `EIO` 一次重试）。
       - **root 托管固定路径与旧版本清理 / 旧 plist 迁移测试**：
         - 验证 `sudo lid-awake install` 将 daemon 二进制原子部署至 `/Library/Application Support/lid-awake/lid-awake`（`0755`、`root:wheel`、拒绝符号链接与非 root 可写父目录），且 plist `ProgramArguments[0]` 严格只引用该固定路径；
         - 模拟 `brew upgrade` 更新 Cellar / `opt` 指向并执行 `brew cleanup` 删除旧 Cellar 版本后重启 daemon：断言 daemon 仍使用此前已批准的 root 托管二进制正常运行，直到管理员显式运行 `sudo lid-awake install` 才原子更新为新版本；
         - 模拟旧版 plist 指向 `/opt/homebrew/Cellar/...` 或 `/usr/local/bin/lid-awake`：`--from-brew` 检出旧路径并提示 `sudo lid-awake install`（验证迁移不能仅靠 `kickstart`），显式 `sudo lid-awake install` 后 plist 更新为固定 root 路径；
         - 验证 `sudo lid-awake uninstall` 清理 `/Library/Application Support/lid-awake/lid-awake`（及空父目录）。
       - 已通过 `uninstall` 卸载后模拟 `brew upgrade` 触发 `--from-brew`：断言绝不误重装 LaunchDaemon；已 `disable`（`enabled=false`）且服务加载时触发 `--from-brew`：断言绝不修改 `enabled` 为 `true`。
       - 隐私与禁用开关：`HOMEBREW_LID_AWAKE_SKIP_INSTALL=1`（及 CLI 直调时的 `LID_AWAKE_SKIP_BREW_INSTALL=1`）均立即跳过；断言不向 `state.json`、`daemon.json` 或日志写入任何环境变量或敏感信息。
     - 验证 Homebrew 管理路径下 `upgrade` 与 `update` 均拒绝覆写（`Replace` 调用次数为 `0`）、返回退出码 `3` 并提示 `brew upgrade lid-awake`。发布后应对 Formula checksum 与 Release 资产实际 SHA256 做一致性检查；首次 tap 尚未创建时记录为未完成的发布前置项，不伪称端到端验证通过。
   - **命令行补全测试（§12，Linux / macOS CI 必测）**：
     - Go 单元测试：`completion bash` / `completion zsh` / `completion fish` 返回退出码 `0`、`stdout` 非空、`stderr == ""`；离线/无 daemon/非 root 可正常执行；跨 5 种 `LID_AWAKE_LANG` 输出脚本字节级一致（Locale 无关）；断言覆盖全部公开子命令、子子命令、flag 与枚举值，且不包含隐藏内部命令（`daemon`、`__lock-screen`、`__detach-stage1`、`__detach-wrapper`、`--from-brew`、`reset`）及任何系统探测/UDS 命令关键字（`pmset`、`ioreg`、`notifyutil`、`sysadminctl`、`lid-awake status`、`lid-awake lease list`）；QEST-329 阶段 `install` 补全不推荐尚未开放的 `--idempotent`，待 QEST-330 开放后同步纳入并验证。
     - 错误与 help 契约：`completion` 无参数、`completion --help`、`help completion` 在五语下均返回 `0`；未知 shell（如 `csh`、`powershell`、`BASH`、`""`）、多余参数、未知 flag 返回退出码 `2` 且 `stderr` 列出 `bash`、`zsh`、`fish`；写入 `stdout` 失败返回退出码 `1`。
     - 真实 shell 加载与候选生成验收（CI 必跑）：
       - `bash`：`bash -n` 语法通过，并在子进程 `source` 生成脚本后构造 `COMP_WORDS` / `COMP_CWORD` 实际触发并断言候选结果：顶层子命令、`lid-awake enable --on=` 与 `--on `（含 `ac`、`battery`）、`lid-awake config set `（4 个配置键及枚举 `on`/`off`），以及 `lid-awake run -- ` 后不误补全 `lid-awake` flag；
       - `zsh`：`zsh -n` 语法通过，在隔离 `fpath` 下加载 `_lid-awake` 并**实际触发补全函数断言候选输出**（如经 `zpty` 或可控补全测试桩捕获 `_lid-awake` 产出的候选），必测：`lid-awake enable --on=`（产出 `ac`/`battery`）、`lid-awake config set `（产出 4 个配置键及枚举值）与 `lid-awake run -- `（不产出 `lid-awake` 自身 flag，交回默认补全）；
       - `fish`：环境有 `fish` 时执行 `fish -n` 语法校验，无 `fish` 时由 Go 单测校验 `complete -c lid-awake` 静态规则。
   - **菜单栏 GUI 状态映射、IPC 边界、会话隔离与降级测试（§14）**：
     - 纯 Go 单元测试（Linux / macOS CI 必过）：
       - **5 态视觉映射与合盖结论分离矩阵**：
         - `thermal-locked`（优先级 1）压过 `warning` / `enabled`；当 `thermal-locked` 且 `will_sleep_on_lid_close == false`（`pmset -a disablesleep 0` 恢复系统睡眠失败，`actual.sleep_disabled == true`）时，断言顶部实际结论如实显示 `合盖后：不会睡眠` 并附恢复失败警告与手动命令 `sudo pmset -a disablesleep 0`，绝不误报 `合盖后：会睡眠`；
         - `degraded`（`daemon_running=false` / `state_loaded=false` / `unauthorized`）压过 `warning` / `enabled`；`daemon_running == false` 时断言合盖结论显示 `未知`（绝不误判为会/不会睡眠）；
         - `warning`（`on-battery` / `low-battery` / `config-drift` / `display_sleep.state=error` / `display_sleep.drift_detected` / `lock.fallback_warning != nil` / `lock.last_outcome=failed` / 策略要求睡眠但 `will_sleep_on_lid_close == false`）压过 `enabled` / `disabled`；
         - 关闭持久策略后仍有活跃租约但受护栏暂停（`desired.enabled == false`、`len(active_leases) > 0`、`effective.awake == false`、`will_sleep_on_lid_close == true`、`effective.reason ∈ {"on-battery","low-battery","thermal"}`）：断言顶部结论显示 `合盖后：会睡眠`，说明行指出租约因对应护栏暂停，绝不误报「正在保活」；
         - 正常 `enabled`（`!will_sleep_on_lid_close && effective.awake`）与 `disabled`（`will_sleep_on_lid_close && !effective.awake`，含 `expired`）准确映射。
       - **租约隐私与双用户会话隔离测试**：
         - 租约数据注入含敏感凭据/私密路径的 `command`（如 `curl -H "Authorization: Bearer secret-tok" https://internal`）与 `log_path`（如 `/Users/alice/.lid-awake/logs/run-lease-2.log`）：断言渲染后的全部菜单文本、子菜单、tooltip、VoiceOver `accessibilityDescription` 及诊断日志**仅包含租约数量、`lease_id` 与 `[前台]`/`[后台]` 标记，严禁出现任何命令、参数或路径片段**；
         - 双用户切换（Fast User Switching）模拟：用户 A 会话变为非活动（`sessionDidResignActive`）→ 断言轮询立即停止、内存状态与租约缓存立即清空、非活动期间发起 `0` 次 IPC；切换至用户 B 活跃会话 → 仅展示数量/`lease_id`/前后台标记，且对用户 A 租约调用 `lease_stop` 返回 `forbidden` 时温和提示不崩溃；用户 A 恢复活跃（`sessionDidBecomeActive`）→ 立即恢复刷新。
       - **刷新时限、慢响应与乱序响应防覆盖测试**：
         - 模拟慢响应（如 `1.5s` 延迟及 `2s` 超时）验证不阻塞主线程且超时后切换降级/告警；
         - 验证菜单展开、控制动作完成与系统唤醒在 `≤ 100ms` 内发起即时刷新（不等下一个 `3s` 轮询点）；
         - 模拟乱序返回：旧定时轮询（`seq=1`）先发起后返回、新即时刷新（`seq=2`）后发起先返回 → 断言 `seq=1` 过期响应被丢弃，UI 保持 `seq=2` 最新状态。
       - **IPC 访问边界与无图形会话降级**：验证仅调用白名单接口（不触碰 `acquire_lease` / `update_lease` / `prepare_uninstall`）；断线时按退避间隔重试并在 daemon 恢复后自动退出 `degraded`；注入无 WindowServer 检测结果时返回退出码 `3` 并输出 CLI 引导文案，不修改 daemon 状态。
     - macOS 原生构建与验证边界：AppKit `NSStatusBar` / `NSMenu` 渲染、会话切换通知与 `.app` bundle 打包依赖 macOS SDK，在 Linux CI 环境无法执行 GUI 渲染验证；对应 PR 须明确说明 Linux 环境已验证项（纯 Go 状态机/隐私/会话隔离/乱序/IPC 单测与 CLI `CGO_ENABLED=0` 交叉编译）与 macOS 真机/runner 验证项（`NSStatusItem` 5 态图标浅/深色模式、VoiceOver 无障碍标签、展开菜单刷新、双用户切换、点击 `enable`/`disable`/`lease stop` 与 CLI 双向同步、退出图标不影响 daemon）。
   - **`upgrade` 自更新与 `internal/version` 版本对比测试（新增）**：
     - **`internal/version` 版本对比**：语义版本解析与比较（`v0.1.0 < v0.2.0`、`v0.2.0-dev < v0.2.0`、`v0.2.0 == 0.2.0`）、`-dirty` / 开发版始终触发升级、commit SHA 匹配判定、不带 `tag` 时高于 latest 不自动降级、带 `tag` 时允许降级回退。
     - **网络交互与端到端 mock / `httptest` 单测**：
       - 不带 `tag` 查询 `/repos/fimreal/lid-awake/releases/latest` 成功下载、校验 `SHA256SUMS`、解压并原子替换、生成 `.bak` 备份、不触碰 `~/.lid-awake/state.json`；
       - 带 `tag` 查询 `/repos/fimreal/lid-awake/releases/tags/<tag>` 支持升级与降级（回退）；
       - 已是最新版本 / 已是目标版本时返回退出码 `0` 且断言 `AssetDownloader` 零调用；
       - 异常边界全覆盖：无网络/连接拒绝（退出码 `1`）、API 404（tag 不存在，退出码 `1`）、API 403/429 限流（退出码 `1`）、缺少 `darwin_arm64.tar.gz` 或 `SHA256SUMS`（退出码 `1`）、SHA256 校验失败（退出码 `1`，断言不替换旧二进制）、tar.gz 路径穿越或缺失 `lid-awake` 二进制（退出码 `1`）；
       - 环境与边界保护：目标目录无写权限（退出码 `3`，提示 `sudo lid-awake upgrade`）、Homebrew 路径检测（`/opt/homebrew/Cellar/...`、`/usr/local/Cellar/...` 返回退出码 `3` 并提示 `brew upgrade lid-awake`）、非 `darwin/arm64` 平台（退出码 `3`）、非法 tag / 多余参数（退出码 `2`）；
       - daemon 运行态提示：当 `DaemonChecker.IsDaemonRunning()` 返回 `true` 时，输出明确的 daemon 重启提示且不自动调用 `install`；输出包含 Gatekeeper `xattr -d com.apple.quarantine` 与备份回滚提示。

2. **解析器 Fixture 测试（Linux CI 可运行）**：
   - 在 `internal/sys/testdata/` 中保存真实 Apple Silicon macOS 输出样本并对解析函数做全覆盖单测：
     - `pmset -g`（`SleepDisabled 0/1`、缺失 `SleepDisabled`、含 `displaysleep 10` / `displaysleep 0` / 缺失 `displaysleep`）
     - `pmset -g custom`（`AC Power` 与 `Battery Power` 拥有不同 `displaysleep` 值、缺段、异常格式）
     - `pmset -g batt`（AC 充电中、AC 满电、电池放电中、异常格式）
     - `ioreg -r -k AppleClamshellState`（合盖 `Yes`、开盖 `No`、异常格式）
     - `sysadminctl -screenLock status`（真实 stderr 样本：`screenLock delay is immediate`、`screenLock delay is 5 seconds`、`screenLock delay is 60 seconds`、`screenLock is off`、空输出/未知格式）
     - `system_profiler SPDisplaysDataType -json`（仅内置 Liquid Retina 屏、内置屏 + 外接 4K 显示器、空/畸形 JSON）
     - `notifyutil -g com.apple.system.thermalpressurelevel`（`0=nominal`、`1=moderate`、`2=heavy`、`3=trapping`、`4=sleeping`、越界整数、错误键名、空输出、命令失败/超时降级 `unknown`）

3. **macOS 集成测试（`//go:build darwin && integration`）**：
   - 使用 build tag 隔离，在真实 Apple Silicon macOS 环境手动或专用 runner 执行：
     - `pmset -a disablesleep 1/0` 与 `pmset -a/-c/-b displaysleep` 实际读写与还原。
     - `dlopen("/System/Library/PrivateFrameworks/login.framework/Versions/Current/login")` + `dlsym("SACLockScreenImmediate")` 符号解析链路验证（验证框架可加载且符号非空；实际触发锁屏动作通过显式环境变量门控如 `LID_AWAKE_TEST_REAL_LOCK=1` 在人工验证时开启，避免无人值守 runner 意外锁死会话）。
     - `sysadminctl -screenLock status`、`system_profiler SPDisplaysDataType -json` 与 `notifyutil -g com.apple.system.thermalpressurelevel` 真实系统输出解析。
     - UDS `LOCAL_PEERCRED` 真实鉴权校验。
     - `run` 前台 `SIGHUP` 与 `--detach` 脱离控制终端集成测试，以及带租约级策略覆盖的 `run --detach --on battery --display-sleep 0 -- <cmd>` → `lease list --json` → `lease stop <lease_id>` 端到端闭环（验证真实 `LOCAL_PEERCRED`、wrapper/子进程终止、租约与策略回收且 `state.json` 未被修改）。
     - LaunchDaemon `install` → `config set` / `enable` / `status` → `uninstall` 端到端闭环，验证卸载后 `SleepDisabled == 0`、`displaysleep` 恢复为安装前原值且无残留 plist / `daemon.json` / `state.json` / socket。
     - `upgrade` macOS 本地原子文件替换集成测试（隔离于临时目录，通过 `httptest` 模拟 GitHub Releases 服务）：验证真实二进制符号链接解析、同目录临时文件 + `os.Rename` 原子替换、原可执行权限保留、旧二进制 `.bak` 备份生成与回滚可用性，以及 `~/.lid-awake/state.json` 完好未受影响。

---

## 10. 演进路线（Post-MVP）

| 版本 | 计划项 | 状态 | 说明 |
|---|---|---|---|
| **v1.1** | `run` 租约管理（`lease list` / `lease stop`） | 已实现（规格已纳入本基线） | 提供活跃租约一等查询与按 `lease_id` 停止入口（含 `LOCAL_PEERCRED` 归属校验与 wrapper/子进程终止），见 3.3.8 节与 6 节 |
| **v1.1** | `run` 租约级策略覆盖 | 已实现（规格已纳入本基线） | 允许单次 `run` 在 `--` 前通过 `--on` / `--display-sleep` / `--lock-on-lid-close` 临时覆盖全局策略，按“更激进”规则与全局/多租约统一求值并在结束/EOF 时回收，见 3.3.4 节与 4.1 节 |
| **v1.1** | `upgrade` 自更新（对接 GitHub Release） | 已规划（规格已纳入本基线） | 对接 `fimreal/lid-awake` GitHub Release（`darwin_arm64.tar.gz` + `SHA256SUMS`），支持 latest / 指定 tag 升降级、SHA256 校验、原子替换与 `.bak` 备份，见 3.3.7 节 |
| **v1.1** | 温度护栏 | 已实现（规格已纳入本基线） | 通过纯命令 `notifyutil -g/-w com.apple.system.thermalpressurelevel`（`CGO_ENABLED=0` 完整可用）接入 macOS 原生 Thermal Pressure；默认 `thermal-guardrail=on` 下 `heavy` 及以下正常降频不干预，`trapping` 及以上打印 warn、还原 `displaysleep` 并置 `disablesleep 0`、关闭持久策略并锁定不自动恢复；支持 `config set thermal-guardrail off` 用于无人值守远程场景，见 3.3.3、3.3.5 与 4.2.5 节 |
| **v1.2** | 命令行补全（`completion bash\|zsh\|fish`） | 规格已纳入本基线（优先级中，待实现） | 纯静态生成常用 shell 补全脚本，支持 Homebrew 自动安装与手动安装/卸载，零系统查询、零 root，详见 §12 |
| **v1.2** | Homebrew 升级自动执行 `install` | 规格已纳入本基线（优先级中，待实现） | `Formula/lid-awake.rb` `post_install` 非特权、幂等、非阻断触发 `lid-awake install --from-brew`，已加载安全跳过，支持 `HOMEBREW_LID_AWAKE_SKIP_INSTALL=1` 禁用，详见 §13 |
| **v1.3 / v2** | macOS 菜单栏（Menu Bar）GUI（MVP） | 规格已纳入本基线（优先级低，待实现） | 独立非特权 `LSUIElement` 菜单栏客户端，5 态图标与受控快捷菜单，复用同一 root LaunchDaemon 与 JSON-over-UDS 协议，详见 §14 |
| **v2** | `reset` 命令 | 远期规划 | 恢复全部默认配置并清理持久策略 |
| **v2** | Apple Developer ID 签名与 Notarization | 远期规划 | 为 GitHub Release 产物（CLI 与菜单栏 GUI）补齐 Apple Developer ID 正式签名与 Notarization 公证，消除首次运行 Gatekeeper 拦截 |
| **远期探索** | Agent 活动感知（hook-only 试点） | 仅作方向记录（不入 MVP / v1.1） | 未来如需支持，仅按单工具、hook-only、用户态 helper 试点，复用现有 `run` 租约与状态机，失败回退显式 `run` |


---

## 11. CLI 国际化与系统语言自动切换（QEST-297）

### 11.1 支持语言与显示变体

CLI 支持中、英、日、韩四种语言，共五个显示变体：

| 语言标识 | 说明 | 典型输入值 |
|---|---|---|
| `zh-Hans` | 简体中文 | `zh`、`zh_CN`、`zh-CN`、`zh-Hans`、`zh-Hans-CN`、`zh_SG` |
| `zh-Hant` | 繁體中文 | `zh-Hant`、`zh_TW`、`zh-TW`、`zh_HK`、`zh-HK`、`zh_MO`、`zh-Hant-TW` |
| `en` | English（默认回退语言） | `en`、`en_US`、`en-GB`、`C`、`C.UTF-8`、`POSIX`、空值或未知语言 |
| `ja` | 日本語 | `ja`、`ja_JP`、`ja-JP` |
| `ko` | 한국어 | `ko`、`ko_KR`、`ko-KR` |

### 11.2 检测顺序与覆盖机制

每次 CLI 调用按以下优先级检测语言（环境变量为空或仅空白字符时跳过并继续检查下一项；首个非空值生效并结束回退链）：

1. `LID_AWAKE_LANG`（用户显式覆盖变量，仅作用于当前进程）
2. `LC_ALL`
3. `LC_MESSAGES`
4. `LANG`
5. 均未设置或为空时，回退至 `en`（English）

### 11.3 地区与脚本变体归一化规则

1. 去除首尾空白；剥离 POSIX 字符集后缀（首个 `.` 及其后内容，如 `.UTF-8`、`.utf8`）与修饰符后缀（首个 `@` 及其后内容，如 `@euro`）。
2. 将 `_` 统一替换为 `-`，按 `-` 切分并转小写匹配：
   - `C`、`POSIX` 或空字符串 → `en`。
   - 主语言为 `zh`：扫描子标签，命中 `hant` / `tw` / `hk` / `mo` → `zh-Hant`；命中 `hans` / `cn` / `sg` 或无脚本/地区子标签 → `zh-Hans`。
   - 主语言为 `ja` → `ja`；`ko` → `ko`；`en` → `en`。
   - 其他任意未知语言（如 `fr_FR`、`de_DE`）→ 安全回退至 `en`，不得输出空白或乱码。

### 11.4 国际化输出范围与不变契约

**纳入多语言切换的范围（五变体完整覆盖）**：
- 根命令与全部子命令 help 文案（`help` / `--help` / `-h` / `enable` / `disable` / `run` / `lease` / `status` / `config` / `install` / `uninstall` / `completion` / `version` / `upgrade` / `update` / `reset` / `daemon`），各语言均保留三条强制语义提示（`--for` 不传一直生效直到 `disable`、`run` 不能带 `--for`、温度护栏在 `trapping` 及以上自动关闭并锁定且不自动恢复）以及 `--on battery`（插电与电池供电都生效）的明确说明。
- 面向人类的文本输出：`status` 默认精简文本输出与 `status --verbose` 完整文本输出（合盖结论、到期与剩余时长、原因与下一步、FileVault 提示、电源/电量/盒盖/外接屏、生效条件与租约电池覆盖提示、合盖熄屏/锁屏状态与漂移/回退细节、活跃租约明细、温度护栏实时热压力与锁定状态及 `stderr` 运行告警）、`enable` / `disable` / `run`（含 `--detach` 摘要与护栏警告）/ `lease list` / `lease stop` / `config get` / `config set` / `install`（含 `--idempotent` / `--from-brew` 幂等与非阻断引导文案）/ `uninstall` / `upgrade`（含 `update` 别名）/ `reset`。
- 全部 CLI 参数校验错误（含 `completion` 未知 shell 报错）、daemon 不可达提示、IPC 鉴权/归属/不存在错误与运行时错误提示。
- 菜单栏 GUI 客户端（§14）的菜单文案与无障碍描述遵循与本节一致的五语检测与隐私边界。

**保持不变的机器契约与安全边界**：
- `lid-awake status --json` 保持 `schema_version: 1`、严格 6 个顶层键与既有字段名/枚举值不变，`stderr` 保持为空。
- `lid-awake lease list --json` 保持既有 JSON schema 与纯 JSON 输出不变。
- `lid-awake completion <bash|zsh|fish>` 输出到 `stdout` 的补全脚本内容为确定性机器文本，**不受** `LID_AWAKE_LANG` / `LANG` 等 locale 环境变量影响（避免缓存脚本因语言切换产生漂移）。
- CLI 命令名、flag 名、配置键名、退出码（`0/1/2/3` 及 `run` 子进程退出码透传）、`--detach` 日志首行机器元数据头（`lease_id=...`）、`version` 输出以及 daemon 日志与核心状态机行为保持不变。
- 安全护栏（默认 `--on ac`、低电量滞回保护、温度护栏、`LOCAL_PEERCRED` 租约归属校验、禁止提权执行任意命令）不受语言切换影响。

### 11.5 安全与隐私边界

- `LID_AWAKE_LANG`、`LC_ALL`、`LC_MESSAGES`、`LANG` 仅在当前 CLI 进程内按次读取。
- **绝不**将语言偏好或环境变量写入 `~/.lid-awake/state.json`、`/var/db/lid-awake/daemon.json`、`/var/log/lid-awake.log`、`~/.lid-awake/logs/run-*.log`、IPC 协议载荷或任何共享存储。
- 不新增跨用户共享状态，不改变 daemon/UDS 权限边界。

---

## 12. 命令行补全规格（优先级：中，QEST-326）

### 12.1 目标与支持范围

为 `lid-awake` 提供开箱即用、零副作用的纯静态 shell 命令行补全脚本生成能力，减少手输长配置键（如 `lock-on-lid-close`、`thermal-guardrail`）与租约级 flag 时的拼写错误。

| Shell | 支持等级 | 验收级别 |
|---|---|---|
| `bash` | **一等必选** | 单测 + 真实 `bash -n` 语法校验 + 子进程 `source` 加载与 `COMP_WORDS`/`COMP_CWORD` 补全行为验证 |
| `zsh` | **一等必选** | 单测 + 真实 `zsh -n` 语法校验 + 隔离 `fpath` 加载 `_lid-awake` 并实际触发 `--on=`、`config set`、`run --` 候选验证 |
| `fish` | **同步静态支持** | 单测校验静态 `complete -c lid-awake` 规则覆盖；可用环境执行 `fish -n` 语法检查 |

- 仅接受严格小写的 `bash`、`zsh`、`fish`；任何其他值（如 `csh`、`tcsh`、`powershell`、`sh`、`BASH`、空字符串）均按未知 shell 报错并退出码 `2`。

### 12.2 命令入口、生成、安装与卸载方式

- **命令入口**：
  ```text
  lid-awake completion <bash|zsh|fish>
  lid-awake completion              # 等价于 lid-awake completion --help，退出码 0
  lid-awake completion -h / --help  # 等价于 lid-awake help completion，退出码 0
  ```
- **纯标准输出生成（不自动改写用户 dotfiles）**：
  - `lid-awake completion <shell>` 仅将完整静态补全脚本写入 `stdout`（`stderr` 保持为空），**不提供**自动修改 `~/.bashrc`、`~/.zshrc` 或 `~/.config/fish/config.fish` 的 `--install` / `--write` 写入参数，避免破坏用户自定义 shell 配置或引入路径权限问题。
- **安装方式**：
  1. **Homebrew 自动安装（推荐，无需额外步骤）**：`Formula/lid-awake.rb` 在 `def install` 中通过 Homebrew 内置补全安装机制（如 `generate_completions_from_executable(bin/"lid-awake", "completion")`）将 `bash`、`zsh`、`fish` 补全文件安装至 Homebrew 标准补全目录；用户按 Homebrew 常规配置启用 shell completion 即可生效。
  2. **手动安装**：
     - **zsh**：
       ```bash
       # 方式 A：写入 fpath 目录（推荐，持久化）
       mkdir -p ~/.zsh/completions
       lid-awake completion zsh > ~/.zsh/completions/_lid-awake
       # 确保 ~/.zshrc 中包含 fpath=(~/.zsh/completions $fpath) 与 autoload -Uz compinit && compinit
       # 方式 B：当前会话临时生效（或追加至 ~/.zshrc）
       eval "$(lid-awake completion zsh)"
       ```
     - **bash**：
       ```bash
       # 方式 A：写入 bash-completion 目录（如 Homebrew bash-completion@2）
       lid-awake completion bash > "$(brew --prefix)/etc/bash_completion.d/lid-awake"
       # 方式 B：当前会话临时生效（或追加至 ~/.bashrc / ~/.bash_profile）
       source <(lid-awake completion bash)
       ```
     - **fish**：
       ```bash
       mkdir -p ~/.config/fish/completions
       lid-awake completion fish > ~/.config/fish/completions/lid-awake.fish
       ```
- **卸载方式**：
  - Homebrew 安装：执行 `brew uninstall lid-awake` 时由 Homebrew 自动移除其托管的补全文件。
  - 手动安装：删除对应的补全文件（`~/.zsh/completions/_lid-awake`、`$(brew --prefix)/etc/bash_completion.d/lid-awake`、`~/.config/fish/completions/lid-awake.fish`）或移除 `~/.zshrc` / `~/.bashrc` 中的加载行，重新打开 shell 即可；`sudo lid-awake uninstall` 不触碰用户手动写入的 shell dotfiles。

### 12.3 覆盖命令、子命令、Flag 与枚举清单

补全树必须与 §3.1 公开 CLI 契约保持严格同步：

| 命令路径 | 补全候选（子命令 / Flag） | 值补全 / 边界规则 |
|---|---|---|
| `lid-awake`（顶层） | `enable`、`disable`、`run`、`lease`、`status`、`config`、`install`、`uninstall`、`completion`、`version`、`upgrade`、`help`；`-h`、`--help` | 不列出内部隐藏命令（`daemon`、`__lock-screen`、`__detach-stage1`、`__detach-wrapper`）与暂未开放的 `reset` |
| `lid-awake enable` | `--on`、`--for`、`-h`、`--help` | `--on` → `ac` `battery`；`--for` → 静态常用时长提示（如 `30m` `1h` `2h` `4h`，可自由输入任意 Go duration） |
| `lid-awake disable` | `-h`、`--help` | 无位置参数 |
| `lid-awake run` | `--detach`、`--on`、`--display-sleep`、`--lock-on-lid-close`、`-h`、`--help` | `--on` → `ac` `battery`；`--display-sleep` → 静态常用值提示（`0` `1` `2` `5` `10`）；`--lock-on-lid-close` → `on` `off`；**遇到 `--` 之后必须立即停止补全 `lid-awake` flag，交回 shell 默认外部命令与文件路径补全**；不得补全 `--for` / `--min-battery` / `--thermal-guardrail` |
| `lid-awake lease` | `list`、`stop`、`-h`、`--help` | — |
| `lid-awake lease list` | `--json`、`-h`、`--help` | 无位置参数 |
| `lid-awake lease stop` | `-h`、`--help` | **不动态查询 daemon 租约列表**（遵守静态补全与隐私原则） |
| `lid-awake status` | `--verbose`、`--json`、`-h`、`--help` | 无位置参数 |
| `lid-awake config` | `get`、`set`、`-h`、`--help` | — |
| `lid-awake config get` | `-h`、`--help` | 无位置参数 |
| `lid-awake config set` | `min-battery`、`display-sleep`、`lock-on-lid-close`、`thermal-guardrail`、`-h`、`--help` | `lock-on-lid-close` → `on` `off`；`thermal-guardrail` → `on` `off`；`min-battery` / `display-sleep` 仅静态提示（不查询当前 `state.json`） |
| `lid-awake install` | `-h`、`--help`（`--idempotent` 随 §13 / QEST-330 开放后再同步加入补全） | 避免 QEST-329 阶段推荐尚不可用的参数；始终不补全 Formula 内部钩子参数 `--from-brew` |
| `lid-awake uninstall` | `-h`、`--help` | 无位置参数 |
| `lid-awake completion` | `bash`、`zsh`、`fish`、`-h`、`--help` | 仅接受单个 shell 名称 |
| `lid-awake version` | `-h`、`--help` | 无位置参数 |
| `lid-awake upgrade`（及别名 `update`） | `-h`、`--help` | `[tag]` **不访问 GitHub API**，仅静态提示 |
| `lid-awake help` | 全部公开顶层子命令（同顶层列表）；`-h`、`--help` | 仅接受 1 个子命令名 |

> 同步约束：对于同时支持 `--flag value` 与 `--flag=value` 写法的选项（如 `--on=battery`），bash/zsh 补全脚本应妥善处理 `=` 形式或标准空格分隔形式，不产生错误候选。

### 12.4 静态补全原则与兼容性契约

1. **严格纯静态（零运行时探测）**：
   - 生成补全脚本与用户在终端按 `<Tab>` 补全时，**绝不**连接 `/var/run/lid-awake.sock`、**绝不**执行 `pmset` / `ioreg` / `notifyutil` / `sysadminctl` / `system_profiler` / `launchctl`、**绝不**读取 `~/.lid-awake/state.json` 或 `/var/db/lid-awake/daemon.json`、**绝不**发起网络请求。
   - **不要求 `root` / `sudo`**，不依赖 LaunchDaemon 已安装或运行；即使在 Linux CI 交叉环境或离线无 daemon 环境下也必须能无错生成脚本。
2. **与 CLI help / i18n（§3.2、§11）兼容**：
   - `lid-awake help completion`、`lid-awake completion --help`、无参数帮助及全部错误提示完整支持 §11 五种显示变体（`zh-Hans`、`zh-Hant`、`en`、`ja`、`ko`），且遵守 §3.2「一行说明 + 典型示例」结构。
   - `lid-awake completion <bash|zsh|fish>` 输出的脚本内容本身为**确定性、Locale 无关**的纯文本（不随 `LID_AWAKE_LANG` / `LANG` 变动），保证 Homebrew 安装产物与用户缓存脚本一致可复现。
3. **与退出码契约（§7）兼容**：
   - `0`：正常输出补全脚本或帮助；
   - `2`：未知 shell、非法大小写、多余位置参数或未知 flag（stderr 必须列出 `bash`、`zsh`、`fish` 及可执行示例）；
   - `1`：写入 `stdout` 时发生底层 I/O 失败。
4. **不影响 `--json` 契约**：`completion` 不支持 `--json`（传入返回退出码 `2`），不修改 `status --json` 与 `lease list --json` 任何字段。

### 12.5 安全与隐私边界

- 补全脚本内容完全由编译期静态字面量组成，**严禁**嵌入环境变量、用户家目录路径、当前用户名、主机名、PID、活跃 `run` 命令或任何 `state.json` / `daemon.json` 内容。
- 补全脚本中**严禁**包含对外部不可信输入的 `eval`、反引号或调用系统探测/联网命令的 `$(...)` 子命令替换，杜绝 shell 注入与按 `<Tab>` 触发的信息泄露。
- 不向任何磁盘文件或日志写入数据。

### 12.6 验收标准与测试要求

- 详细单元测试与真实 shell 加载/补全验证用例见 §9.2「命令行补全测试（§12）」。
- 必过验收项：
  1. `go vet ./...`、`go test -count=1 -race ./...` 与 `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o /dev/null ./cmd/lid-awake` 全部通过；
  2. 真实 `bash` 加载与补全行为测试通过（顶层子命令、`enable --on=` 与 `--on `、`config set` 键/值、`run --` 透传边界）；
  3. 真实 `zsh` 语法、加载与实际候选触发校验通过（CI 必测 `enable --on=`、`config set` 键/值与 `run --` 不误补全 `lid-awake` flag）；
  4. 未知 shell（如 `lid-awake completion csh`）返回退出码 `2` 且 `stderr` 输出清晰可执行提示；
  5. `Formula/lid-awake.rb` 接入静态补全安装后通过公式语法与合约测试（可在 §12 或 §13 实现中同步接入并保持测试绿）。

---

## 13. Homebrew 升级自动执行 `install` 规格（优先级：中，QEST-326）

### 13.1 目标与触发时机

减少用户通过 Homebrew 安装或升级 `lid-awake` 后遗漏服务检查的情况，同时严格守住 macOS LaunchDaemon 权限边界与 Homebrew 非交互、非阻断、幂等安装契约。

- **触发时机**：在 `Formula/lid-awake.rb` 中定义 `def post_install`，在以下 Homebrew 生命周期事件完成二进制链接后自动触发：
  - `brew install lid-awake`
  - `brew upgrade lid-awake`
  - `brew reinstall lid-awake`
  - `brew postinstall lid-awake`
- **不触发时机**：`brew uninstall`、`brew cleanup`、`brew info`、`brew audit` 不触发 `post_install`。

### 13.2 CLI 幂等入口与状态判定矩阵

为使 `post_install` 与自动化脚本可复用且易于单测，扩展 `lid-awake install` 支持两个明确选项（原有无参 `sudo lid-awake install` 语义与 §3.3.6 完全不变）：

- **`lid-awake install --idempotent`**（公开运维 flag，随 QEST-330 开放并同步加入 §12 补全）：幂等安装模式。
- **`lid-awake install --from-brew`**（Formula `post_install` 专用内部入口，隐含 `--idempotent` 幂等语义 + 非阻断降级语义）。

**三态只读探测与严格优先级判定规则（消除探测冲突与未知态歧义）**：

执行 `--idempotent` 或 `--from-brew` 时，先以短超时（默认 `2s`）执行两项只读探测，各自归一化为三态（`active` / `inactive` / `unknown`）：
- **`launchd` 探针**（`Launchctl.IsLoaded("system/com.lid-awake.daemon")`）：确认已加载 → `active`；确认未加载（`ErrServiceNotLoaded`）→ `inactive`；超时、拒绝访问（`EACCES`/`EPERM`）或其他执行/解析错误 → `unknown`。
- **UDS `ping` 探针**（`/var/run/lid-awake.sock`）：返回 `ok`（含运行中版本）→ `active`；确认不可达（`ENOENT`/`ECONNREFUSED`）→ `inactive`；超时、`unauthorized` 或其他 I/O/协议异常 → `unknown`。

按以下**自上而下唯一优先级**执行判定（与 plist 文件是否存在解耦，彻底避免「缺 plist 误重载正在运行服务」的矛盾）：

| 优先级 | 判定条件 | 写入/重载动作 | 提示与处理行为 | `--from-brew` 退出码 | `--idempotent` 退出码 |
|---|---|---|---|---|---|
| **P0（最高）** | `--from-brew` 且禁用开关开启（`HOMEBREW_LID_AWAKE_SKIP_INSTALL=1` 或直调时 `LID_AWAKE_SKIP_BREW_INSTALL=1`） | **零写入、零重载** | 立即跳过，输出简短跳过提示 | `0` | — |
| **P1（确认运行）** | **`launchd == active \|\| ping == active`**（无论 plist 文件是否存在、另一探针是否为 `inactive`/`unknown`，以及无论 `euid == 0` 还是 `euid != 0`） | **零写入、严禁 `bootout`/`bootstrap`** | 安全跳过重载，不触碰 `state.json`、`daemon.json`、plist 或 daemon 二进制；若发现运行中版本落后于新 CLI、plist 缺失、plist 指向非 `/Library/Application Support/lid-awake/lid-awake` 旧路径或两探针冲突，输出非阻塞提醒引导显式运行 `sudo lid-awake install` 修复/升级/迁移；已 `disable`（`enabled=false`）时绝不改为 `true` | `0` | `0` |
| **P2（未知态 fail-safe）** | 未命中 P1，且 **`launchd == unknown \|\| ping == unknown`**（如探测超时、拒绝访问、异常错误） | **零写入、严禁 `bootout`/`bootstrap`** | 无法确认服务状态，安全中止以避免误覆写；向 `stderr` 输出警告并提示必要时手动运行 `sudo lid-awake install` | `0`（不阻断 brew） | `3`（权限/拒绝访问 `EACCES`/`EPERM`/`unauthorized`）或 `1`（超时/其他运行时探测错误） |
| **P3（确认未加载）** | **`launchd == inactive && ping == inactive`** | 仅当 `darwin/arm64` 且 `euid == 0` 时执行 §3.3.6 标准安装；否则**零写入、零重载** | • 非 `darwin/arm64`：提示平台不支持；<br>• `euid != 0`（含常规 `brew install`/`upgrade` 或已 `uninstall` 后升级）：**严禁调用 `sudo`/`sudo -n`**，输出一次性引导 `sudo lid-awake install`；<br>• `euid == 0` 且 `darwin/arm64`：执行标准安装（原子部署至 root 固定路径、写 plist、`original_display_sleep` 重装保护、`bootstrap` + `EIO` 一次重试、`ping` 校验） | `0`（失败亦降级提示不阻断 brew） | `0`（安装成功）/ `3`（非 root 或非 `darwin/arm64`）/ `1`（安装执行失败） |

> **关键幂等不变量**：
> 1. 只要 `launchd` 或 UDS `ping` 任一确认服务运行（P1），即便 plist 文件被手动删除或当前以 `root` 运行，`--idempotent` 与 `--from-brew` **绝不**执行 `bootout`/`bootstrap` 或写入任何文件；需要强制修复/升级/迁移时由管理员显式运行无参 `sudo lid-awake install`。
> 2. 任何未知探测态（P2）必须 fail-safe 零写入。
> 3. 任何路径均严格沿用 §3.3.6 的 `original_display_sleep` 重装保护与 `state.json` 保留语义，绝不把覆写中的 `displaysleep` 误存为原值，也绝不把关闭状态的 `enabled=false` 改为 `true`。

### 13.3 root 托管固定 daemon 执行路径与 LaunchDaemon 契约对齐

- **安全根因**：LaunchDaemon 以 `root` 身份在系统域运行。即便安装瞬间校验了 Homebrew `opt` 软链或 Cellar 二进制非全局可写，Homebrew 前缀（如 `/opt/homebrew`）默认仍归非特权本地用户所有，`brew upgrade` 或同用户任意非特权进程均可替换该路径指向的文件；而若 plist 直接引用带版本号的 Cellar 路径，`brew cleanup` 删除旧版本后又会导致路径失效。因此 root LaunchDaemon **不得**直接指向任何 Homebrew 或非 root 可写路径。
- **固定受控部署路径（与 §2.2、§3.3.6 对齐）**：
  - 管理员显式执行 `sudo lid-awake install` 时，将当前经管理员批准执行的 `lid-awake` 二进制原子部署到 root 管理的固定路径：**`/Library/Application Support/lid-awake/lid-awake`**。
  - **目录与文件安全约束**：
    1. 部署前校验目标目录链（`/Library/Application Support/lid-awake`）不含符号链接，属主为 `root:wheel`，目录权限 `0755`（`mode & 0o022 == 0`，普通用户及非 root 组均不可写）；
    2. 在同目录写入临时文件 → `chmod 0755` → `chown root:wheel` → `fsync` → `os.Rename` 原子替换目标二进制 → 尽力对父目录 `fsync`；
    3. `/Library/LaunchDaemons/com.lid-awake.daemon.plist` 的 `ProgramArguments` 始终固定写入 `["/Library/Application Support/lid-awake/lid-awake", "daemon"]`。
  - **与 Homebrew 升级/清理的协同语义**：
    - `brew upgrade`、`brew reinstall` 与 `brew cleanup` 仅管理 Homebrew 自身的 CLI 二进制（Cellar 与 `opt`），**不触碰** `/Library/Application Support/lid-awake/lid-awake`；
    - 即使 `brew cleanup` 删除了旧版 Cellar 目录且系统随后重启，LaunchDaemon 仍稳定运行此前经管理员批准部署的固定路径二进制；
    - `brew` `post_install`（`lid-awake install --from-brew`）仅做只读检查与提示：当检测到运行中 daemon 版本落后于新装 CLI，或现有 plist 的 `ProgramArguments[0]` 仍指向旧路径（如 Cellar 或 `/usr/local/bin/lid-awake`）时，提示用户显式运行 **`sudo lid-awake install`** 完成新版原子部署与旧 plist 迁移（**不可仅靠 `launchctl kickstart`**，`kickstart` 既不会更新 root 托管二进制也不会改写旧 plist）。
  - **卸载清理**：`sudo lid-awake uninstall` 在完成 `disablesleep 0`、`displaysleep` 还原与 `launchctl bootout` 后，一并删除 `/Library/Application Support/lid-awake/lid-awake`（及空父目录 `/Library/Application Support/lid-awake`）。
- LaunchDaemon 的 plist 路径（`/Library/LaunchDaemons/com.lid-awake.daemon.plist`）、Label（`com.lid-awake.daemon`）、属主与权限（`root:wheel`、`0644`）、日志路径（`/var/log/lid-awake.log`）及 `/var/db/lid-awake/daemon.json` schema 保持 **100% 不变**。

### 13.4 失败非阻断保证与权限（`sudo`）边界

1. **是否需要 `sudo`（明确权限限制）**：
   - Homebrew 禁止以 `root` 运行，`def install` 与 `def post_install` 均运行在非特权用户上下文下。
   - **`Formula/lid-awake.rb` 严禁以任何形式调用 `sudo`（包括禁止 `sudo -n` 探测复用缓存凭据）**：
     - 禁止在公式中请求交互式密码（会导致 `brew upgrade` 卡死或失败）；
     - 禁止以 `sudo -n` 静默消费用户终端中残余的 sudo 时间戳完成未经显式确认的系统域提权（防止隐式提权与审计风险）；
     - 禁止在公式 Ruby 代码中直接调用 `pmset`、`launchctl bootstrap`、`launchctl bootout` 或写入 `/Library/LaunchDaemons/`、`/Library/Application Support/lid-awake/`、`/var/db/lid-awake/`。
   - **明确分工**：
     - 非特权只读检查、版本/旧 plist 迁移提醒、已运行安全跳过 → 由 `brew` 的 `post_install` 自动完成（免 `sudo`）；
     - 首次注册 LaunchDaemon、首次快照 `original_display_sleep`、升级后部署新版 daemon 二进制、迁移旧 plist、以及卸载服务 → 均由用户在终端显式执行 `sudo lid-awake install` 或 `sudo lid-awake uninstall` 完成（最小化 `sudo` 暴露，符合 §2.3）。
2. **失败绝不阻断 `brew install` / `brew upgrade`**：
   - `Formula/lid-awake.rb` 的 `def post_install` 必须将调用包裹在非致命错误处理块中（先检查 `HOMEBREW_LID_AWAKE_SKIP_INSTALL`，再以不抛异常且保留终端提示输出的 `Kernel.system` 调用 `opt_bin/"lid-awake", "install", "--from-brew"`；若返回非零退出码、可执行文件异常或发生 Ruby 异常，仅通过 Homebrew `opoo` 输出一行简短警告与手动恢复提示，**绝不** `raise` 或以非零状态中止 `brew`）：
     ```ruby
     def post_install
       return if %w[1 true yes].include?(ENV["HOMEBREW_LID_AWAKE_SKIP_INSTALL"].to_s.downcase)

       ok = Kernel.system((opt_bin/"lid-awake").to_s, "install", "--from-brew")
       unless ok
         opoo "lid-awake post-install check skipped; run `sudo lid-awake install` manually if needed."
       end
     rescue StandardError => e
       opoo "lid-awake post-install check skipped (#{e.class}); run `sudo lid-awake install` manually if needed."
     end
     ```
   - `lid-awake install --from-brew` 本身在遇到只读探针超时（超时上限 `2s`）、权限拒绝或未知错误时，按 §13.2 P2 规则降级输出警告、零写入并返回 `0`（双重兜底）。

### 13.5 禁用开关与卸载行为

- **禁用自动触发**：
  - 用户可在执行 Homebrew 命令时设置环境变量 `HOMEBREW_LID_AWAKE_SKIP_INSTALL=1`（同时兼容 `true` / `yes`，大小写不敏感；`HOMEBREW_` 前缀可穿透 Homebrew 默认环境过滤 `HOMEBREW_ENV_FILTERING`）完全跳过 `post_install` 中的自动检查与提示，例如：`HOMEBREW_LID_AWAKE_SKIP_INSTALL=1 brew upgrade lid-awake`。直接调用 `lid-awake install --from-brew` 时亦兼容 `LID_AWAKE_SKIP_BREW_INSTALL=1`。
  - 以上环境变量仅在当前进程内存读取，**绝不**持久化到任何文件或写入日志。
- **卸载行为（与 §3.3.6、§8 完全一致）**：
  - 完整卸载仍须先执行 `sudo lid-awake uninstall`（强制顺序：`pmset -a disablesleep 0` → 还原 `original_display_sleep` → `launchctl bootout` → 清理 plist / socket / `daemon.json` / `state.json`），再执行 `brew uninstall lid-awake`。
  - 若用户先执行了 `sudo lid-awake uninstall` 卸载后台服务（但仍保留 `lid-awake` 二进制供后续使用），后续运行 `brew upgrade lid-awake` 触发 `post_install` 时，因 plist 不存在且非 `root`，**绝不会擅自重新安装或启动 LaunchDaemon**。
  - 若用户误直接运行 `brew uninstall lid-awake` 而未先运行 `sudo lid-awake uninstall`，`caveats` 已给出明确卸载顺序提醒，且运行中的 LaunchDaemon 不会在 `brew uninstall` 中被错误覆盖或遗留半改写状态。

### 13.6 日志与隐私边界

- `post_install` 与 `lid-awake install --from-brew` **不创建新的持久化日志文件**，仅向当前终端输出精简的状态或引导文案。
- **严禁记录或打印任何敏感信息**：不得输出或持久化 `SUDO_*`、`GITHUB_TOKEN`、`HOMEBREW_LID_AWAKE_SKIP_INSTALL`、`LID_AWAKE_SKIP_BREW_INSTALL`、`LID_AWAKE_LANG`、`HOME` 外的无关环境变量、完整进程列表、SSH 会话信息、活跃 `run` 任务命令详情或用户隐私路径。
- 仅在真正以 `root` 执行首次安装或重装时写入 `/var/db/lid-awake/daemon.json`（`root:wheel`, `0600`）与 `/Library/LaunchDaemons/com.lid-awake.daemon.plist`（`root:wheel`, `0644`），不改变 `~/.lid-awake`（`0700`）与 `state.json`（`0600`）的属主和权限隔离模型。

### 13.7 与 §8 / `Formula/lid-awake.rb` 的一致性与测试要求

- 本节作为 §8.1「Homebrew Tap」的详细契约延伸；实现时需同步更新 `Formula/lid-awake.rb`、`caveats` 文案及 `internal/upgrade/formula_test.go`（放行非特权、非阻断的 `def post_install` 钩子，同时**继续严格禁止** `def install` 与 `def post_install` 中出现 `sudo`、`pmset` 或直接 `launchctl` 变更调用）。
- 完整测试要求见 §9.2「Homebrew 分发约束与自动 `install` 钩子测试（§8、§13）」。

---

## 14. macOS 菜单栏（Menu Bar）GUI 规格（优先级：低，QEST-326）

### 14.1 架构定位与单二进制契约保护

菜单栏 GUI 为 macOS 桌面用户提供低干扰、一眼可见的合盖保活状态指示与高频快捷开关，同时严格守住现有核心架构契约：

1. **独立非特权客户端（零侵入单二进制 CLI 与 LaunchDaemon）**：
   - 菜单栏 GUI 作为**独立的 macOS 非特权客户端应用**（`Lid Awake.app`，`LSUIElement = true`，仅驻留系统右上角菜单栏，不在 Dock 与 `Cmd+Tab` 出现），以当前登录控制台用户的普通权限运行在 Aqua/WindowServer 图形会话中。
   - **严禁破坏既有单二进制 CLI 与 LaunchDaemon 契约**：
     - `cmd/lid-awake` 保持纯 Go 单二进制双角色架构（CLI + root LaunchDaemon），绝不引入 AppKit/GUI 框架依赖，确保 `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build ./cmd/lid-awake` 与 Linux CI 全量单测的构建和测试持续通过；
     - root LaunchDaemon（`com.lid-awake.daemon`）、`/var/run/lid-awake.sock` UDS 协议（§6）、`state.json` schema（§5.3）与 `status --json` / `lease list --json` 契约（§3.3.5、§3.3.8）**零破坏、完全向后兼容**。
2. **可测试分层边界**：
   - 状态优先级映射、图标态推导、合盖结论生成、菜单项启用/禁用逻辑、租约隐私脱敏展示、会话非活动缓存清理、UDS 客户端、请求序号防乱序与断线退避策略应置于纯 Go（或与 AppKit 渲染层解耦的可单测模块，如 `internal/menubar`），确保核心逻辑在 Linux CI 上通过 `go test -race ./...` 全量覆盖；
   - macOS AppKit `NSStatusBar` / `NSStatusItem` / `NSMenu` 渲染壳（独立 macOS 入口如 Swift 原生菜单栏壳或独立 `//go:build darwin && cgo` 菜单栏目标）仅负责原生菜单栏渲染、事件派发、会话活跃态通知与系统唤醒监听。

### 14.2 菜单栏图标形态与状态映射

- **图标设计规范**：
  - 采用 macOS 原生菜单栏单色 Template Image（`isTemplate = true`，18×18pt `@2x` 矢量或 SF Symbols），自动适配浅色/深色菜单栏与壁纸透明度；
  - 图形语义以「笔记本盒盖」为主轮廓并叠加清晰形态差异（实心/空心/徽章），**不单靠颜色传递状态**（兼顾色觉障碍用户与单色菜单栏）；
  - 每个视觉状态必须同步更新 `accessibilityDescription`（VoiceOver 无障碍文本）与 `toolTip`（悬停简述），遵循 §11 五语本地化且**绝不包含**任何租约命令、路径或参数。
- **合盖结论与策略解释的严格分离规则（避免误报）**：
  - **在线时（`actual.daemon_running == true`）**：
    - 菜单首行的实际合盖结论**必须严格依据 `will_sleep_on_lid_close`**（即系统实际 `SleepDisabled` 状态，与 §3.3.5 一致）：`will_sleep_on_lid_close == false` 显示「合盖后：不会睡眠」，`will_sleep_on_lid_close == true` 显示「合盖后：会睡眠」；
    - **`effective.awake` 与 `effective.reason`** 仅用于解释策略与护栏状态，不得覆盖 `will_sleep_on_lid_close` 的实际系统结论。例如：当 `thermal-locked` 但 `pmset -a disablesleep 0` 失败导致 `will_sleep_on_lid_close == false` 时，首行必须如实显示「合盖后：不会睡眠」，并在紧随的告警行明确提示「温度护栏已锁定，但恢复系统睡眠失败，请手动执行 `sudo pmset -a disablesleep 0`」；
  - **离线时（`actual.daemon_running == false`）**：因 GUI 不在本地调用 `pmset`，首行**必须显示「合盖后：未知（后台服务未运行，无法确认当前睡眠状态）」**，不得猜测会或不会睡眠。
- **5 类状态映射与严格优先级（由 `StatusReport` 纯函数确定性推导，自上而下命中首个即止）**：

| 优先级 | 视觉状态 (`MenuBarVisualState`) | 判定条件（映射自 §3.3.5 `StatusReport`） | 图标形态 | 菜单首行结论与策略摘要语义 |
|---|---|---|---|---|
| **1（最高）** | `thermal-locked`（温度护栏锁定） | `actual.daemon_running == true` 且（`guardrails.thermal.active == true` 或 `effective.reason == "thermal"`） | 笔记本轮廓 + 温度/锁止警示徽章 | 首行按 `will_sleep_on_lid_close` 显示（通常为「合盖后：会睡眠」，若系统恢复失败则为「合盖后：不会睡眠」）；说明行提示「温度护栏已触发并锁定（需降温后重新开启）」，若 `will_sleep_on_lid_close == false` 额外高亮恢复失败告警与手动 `sudo pmset -a disablesleep 0` 命令 |
| **2** | `degraded`（服务不可用 / 降级） | `actual.daemon_running == false`（UDS 不可达 / `daemon-stopped`），或 `actual.state_loaded == false`（FileVault 登录前），或 `LOCAL_PEERCRED` 鉴权失败 | 断开/虚线笔记本轮廓 + 离线斜杠徽章（低对比度） | `daemon_running == false` 时首行显示「合盖后：未知（后台服务未运行）」；`state_loaded == false` 时首行按 `will_sleep_on_lid_close` 显示并说明「用户配置未就绪（按安全默认运行）」 |
| **3** | `warning`（告警 / 护栏暂挂 / 漂移或回退异常） | `actual.daemon_running == true` 且满足以下任一条件：<br>① 存在防睡需求（`desired.enabled \|\| len(desired.active_leases) > 0`）但被供电或电量护栏暂挂（`effective.reason ∈ {"on-battery", "low-battery"}`）；<br>② 系统睡眠漂移或状态不一致（`effective.drift_detected == true`、`effective.reason == "config-drift"`，或策略期望睡眠 `effective.awake == false` 但 `will_sleep_on_lid_close == false`）；<br>③ 显示睡眠异常/漂移（`effective.display_sleep.state == "error"` 或 `effective.display_sleep.drift_detected == true`）；<br>④ 合盖锁屏失败或安全降级告警（`effective.lock_on_lid_close.fallback_warning != null` 或 `last_outcome == "failed"`） | 笔记本轮廓（`!will_sleep_on_lid_close` 保持实心，`will_sleep_on_lid_close` 为空心）+ 感叹号警示徽章 | 首行按 `will_sleep_on_lid_close` 显示实际结论；说明行明确列出最高优先级原因（如「电池低于下限已暂停」「仅插电生效，当前电池供电」「锁屏回退未设立即密码」「检测到配置漂移 / 系统睡眠未恢复」） |
| **4** | `enabled`（保活生效中） | `actual.daemon_running == true` 且 `!will_sleep_on_lid_close` 且 `effective.awake == true`（且未命中优先级 1–3） | 实心点亮笔记本轮廓（常亮唤醒态）；有活跃 `run` 租约时不拉宽菜单栏文字，仅在悬停 tooltip 与展开菜单展示数量 | 首行「合盖后：不会睡眠」；摘要展示持久策略/到期剩余时长或活跃租约数量 |
| **5（默认）** | `disabled`（已关闭 / 默认合盖睡眠） | `actual.daemon_running == true` 且 `will_sleep_on_lid_close` 且 `effective.awake == false`（且未命中优先级 1–3，含正常关闭或定时已过期 `expired`） | 空心休眠笔记本轮廓 | 首行「合盖后：会睡眠」；摘要展示「持久策略未开启」或「定时已过期」 |

- **辅助状态呈现（不新增额外顶层图标态）**：
  - 外接显示器已连接（`actual.external_display == true`）：菜单详情区展示「外接屏：已连接（已跳过合盖熄屏与锁屏）」；
  - 温度护栏已关闭（`desired.thermal_guardrail == "off"`）：菜单详情区明确标示「温度护栏：已关闭（不告警不阻断，请注意物理散热）」，不误标为 `thermal-locked` 或 `warning`。

### 14.3 点击菜单交互设计（MVP）

点击菜单栏图标展开原生 `NSMenu`（展开时在 `≤ 100ms` 内发起一次即时 `status` 刷新）：

```text
┌─────────────────────────────────────────────────────────┐
│ ● 合盖后：不会睡眠（剩余 1 小时 47 分）                     │  [只读实际结论，来自 will_sleep_on_lid_close]
│   电源：AC 87% · 盒盖：打开 · 外接屏：无 · 热压力：nominal  │  [只读环境摘要]
│   熄屏：1 分钟（就绪） · 锁屏：开启（就绪）                  │  [只读策略摘要]
│   (! 告警/锁定/护栏原因行 —— 按 effective/reason 显示)     │
├─────────────────────────────────────────────────────────┤
│ ✓ 开启持久防睡（仅接电源）                                 │  [IPC: enable --on ac]
│   开启持久防睡（插电及电池）                               │  [IPC: enable --on battery]
│   定时开启                                            ▸ │  [子菜单: 30m / 1h / 2h / 4h]
│   关闭持久防睡                                           │  [IPC: disable]
├─────────────────────────────────────────────────────────┤
│ 活跃保活任务（1）                                         │  [只读分组标题]
│   lease-2 [后台]                                      ▸ │  [子菜单: 停止该租约 (lease_stop)]
├─────────────────────────────────────────────────────────┤
│ 立即刷新状态                                             │  [IPC: status]
│ 退出菜单栏图标（不影响后台保活）                            │  [仅退出 GUI 进程]
└─────────────────────────────────────────────────────────┘
```

**交互规则**：
1. **`degraded` 态（daemon 未运行）**：首行显示「合盖后：未知（后台服务未运行）」，禁用全部写操作菜单项（开启/定时/关闭/停止租约），在状态头下方展示可点击项「复制安装命令：`sudo lid-awake install`」（点击仅写入剪贴板，绝不自动提权执行）。
2. **`thermal-locked` 态**：开启项文案明确提示「解除温度锁定并重新开启」；点击后调用 IPC `enable`，若实时热压力仍 `>= trapping` 导致立即重新锁定，菜单状态头按最新 `will_sleep_on_lid_close` 与 `guardrails.thermal.active` 如实展示。
3. **`disable` 与活跃租约并存**：点击「关闭持久防睡」后，若响应中仍有活跃 `run` 租约，首行继续按 `will_sleep_on_lid_close` 展示实际结论，说明行区分两种情况：
   - 若 `effective.awake == true && !will_sleep_on_lid_close`：提示「持久策略已关闭，仍有 N 个 `run` 租约正在保活」；
   - 若 `effective.awake == false`（如租约正被 `on-battery`、`low-battery` 或 `thermal` 护栏暂停）：提示「持久策略已关闭；当前有 N 个 `run` 租约，但因 `<reason>` 已暂停保活」（绝不误报「正在保活」）。
4. **活跃租约隐私展示与停止**：
   - 因现有 `status` / `lease_list` 协议为保持向后兼容返回全部活跃租约且不序列化 `owner_uid`，菜单、悬停 tooltip、VoiceOver 无障碍文本与诊断日志中**严禁展示任何租约的 `command`、命令行参数、文件路径或 `log_path`**（不做截断展示，直接不展示）；
   - 无活跃租约时显示禁用只读项「活跃保活任务：无」；有活跃租约时**仅展示租约总数、各租约 `lease_id` 及前/后台标记**（如 `lease-2 [后台]`、`lease-1 [前台]`）；
   - 点击子项「停止该租约」调用 IPC `lease_stop`，服务端继续严格执行 `LOCAL_PEERCRED` 归属授权（`cred.UID == lease.owner_uid || cred.UID == 0`）；若因非本用户租约返回 `forbidden`，不崩溃、在状态提示区显示「权限不足：该租约不属于当前用户」并提示必要时在终端使用 `sudo lid-awake lease stop <id>`。
5. **退出菜单栏图标**：仅退出 GUI 客户端进程本身，**绝不**停止 root LaunchDaemon、**绝不**调用 `disable`、**绝不**终止任何活跃 `run` 租约。

### 14.4 与 CLI / Daemon 的状态同步与 IPC 访问边界

1. **单一真相源（SSOT）**：
   - 菜单栏 GUI 与 CLI 共享同一个 root LaunchDaemon（`/var/run/lid-awake.sock`）；任何一方的变更均通过 daemon 状态机实时收敛，GUI **绝不**直接读写 `~/.lid-awake/state.json`、`/var/db/lid-awake/daemon.json`，也**绝不**直接调用 `pmset` 或 `launchctl`。
2. **IPC 白名单（最小权限原则）**：
   - **允许只读操作**：`ping`、`status`、`lease_list`、`config_get`；
   - **允许受控写操作**：`enable`、`disable`、`lease_stop`；
   - **严禁调用操作**：`acquire_lease`、`update_lease`、`prepare_uninstall`（GUI 不作为 `run` 租约发起方，也绝不干预卸载流程）。
3. **同步时限、非阻塞与乱序防护**：
   - **定时刷新发起周期与完成时限**：在当前图形会话处于活动态时，后台默认每 `3s` 发起一次短连接 IPC `status`（单次 I/O 超时上限 `2s`）；正常低延迟响应下端到端收敛约 `≤ 3s`，最坏含超时场景的端到端完成显示时限为 **`5s`**（发起周期 `3s` + I/O 超时 `2s`）；
   - **即时刷新发起与完成时限**：点击展开菜单、GUI 控制动作完成后、系统唤醒（`NSWorkspace.didWakeNotification`）或会话切回活动态（`NSWorkspace.sessionDidBecomeActiveNotification`）时，须在 **`≤ 100ms`** 内立即发起一次新的 `status` 刷新（不等待下一个 `3s` 周期），并在单次 I/O 超时（`2s`）内完成状态更新；
   - **单调请求序号防乱序覆盖**：每次发起刷新递增单调序号 `reqSeq`（并可取消在途旧请求上下文）；响应返回时若 `resp.reqSeq < lastAppliedSeq`，直接丢弃过期响应，杜绝慢轮询返回后覆盖更新的即时刷新或控制操作结果；
   - **断线退避与自动恢复**：UDS 连接失败时立即切换至 `degraded` 态（首行显示「合盖后：未知」），按阶梯退避（`3s → 5s → 10s` 封顶）静默探测 `ping`/`status`，daemon 恢复后立即切回正常轮询，全程不弹窗打扰、不阻塞 AppKit 主线程。

### 14.5 权限、安全与隐私模型

1. **严格非特权运行**：
   - 仅以当前控制台登录用户身份运行；**绝不**请求 `sudo`、**绝不**弹出管理员授权对话框（如 `AuthorizationExecuteWithPrivileges`）、**绝不**申请辅助功能（Accessibility）或屏幕录制权限。
2. **`LOCAL_PEERCRED` 鉴权、租约隐私脱敏与会话隔离**：
   - 每次 UDS 连接均由 daemon 通过内核级 `LOCAL_PEERCRED` 校验真实 `UID`/`GID`/`PID`；
   - `lease_stop` 严格受服务端 `cred.UID == lease.owner_uid || cred.UID == 0` 约束，多用户 Fast User Switching 环境下普通用户的 GUI 客户端无法越权停止其他用户的 `run` 租约；
   - **无敏感字段展示原则**：在不修改现有 `status --json` / `lease list --json` 协议（`OwnerUID` 不序列化）的前提下，菜单、tooltip、VoiceOver 无障碍文本与诊断日志一律**仅展示租约数量、`lease_id` 与前/后台标记**，彻底不展示 `command`、参数或 `log_path`，避免多用户共享主机或截屏/旁窥场景泄露命令行中的令牌与路径；
   - **非活动会话隔离（Fast User Switching）**：监听 `NSWorkspace.sessionDidResignActiveNotification` / `sessionDidBecomeActiveNotification`（及启动时的活跃控制台会话检查）；当当前用户 GUI 会话切为非活动态时，**立即停止定时轮询并清空内存中缓存的 `StatusReport`、租约列表与菜单展示状态**，直至该用户会话重新变为活动态才恢复刷新；
   - **严禁跨用户文件访问**：GUI 进程绝不打开或读取任何用户的 `~/.lid-awake/logs/run-*.log`、~/.lid-awake/state.json 或 `/var/db/lid-awake/daemon.json`。
3. **无敏感数据持久化与日志约束**：
   - GUI 进程不持久化凭据、令牌、命令历史或环境变量；可选的本地诊断输出仅记录 IPC 错误码与视觉状态切换摘要，严禁记录任何租约 `command`、`log_path` 或环境变量。
4. **多语言与隐私对齐（§11）**：
   - 菜单文案、状态头与无障碍描述按 §11 五语规则（`zh-Hans`、`zh-Hant`、`en`、`ja`、`ko`，回退 `en`）本地化，语言偏好仅按进程检测、不落盘。

### 14.6 分发方式与不可用时的降级行为

- **分发方式**：
  1. **GitHub Release 独立资产（MVP 主分发）**：在 `.github/workflows/release.yml` 的 macOS 原生构建路径（`build-macos`，`macos-14` arm64）中，构建并打包独立可选资产 `LidAwake_<tag>_darwin_arm64.zip`（内含 `Lid Awake.app`，`Info.plist` 声明 `LSUIElement=true`、`CFBundleIdentifier=com.lid-awake.menubar`、`LSMinimumSystemVersion=12.0`），将其校验和追加至同一 Release 的 `SHA256SUMS`。**既有纯 CLI 产物 `lid-awake_<tag>_darwin_arm64.tar.gz` 命名与内容保持 100% 不变**，确保 `lid-awake upgrade` 与 Homebrew CLI Formula 零受影响。
  2. **签名、校验与 Gatekeeper 说明**：在获得 Apple Developer ID 前，`Lid Awake.app` 与 CLI 一致采用 ad-hoc 签名；Release Notes 与 `README.md` 必须提供**按所选文件名精确匹配唯一条目**的 SHA-256 校验命令（避免仅下载 CLI 或仅下载 GUI 时执行全量 `shasum -a 256 -c SHA256SUMS` 因缺另一文件失败；所选条目缺失、重复或哈希不匹配均必须返回非零退出码，详见 §8.2），并说明首次打开方式（Finder 右键打开或 `xattr -dr com.apple.quarantine "Lid Awake.app"`）。
  3. **Homebrew 解耦原则**：现有 `Formula/lid-awake.rb` 保持纯 CLI Formula；后续如需支持 Homebrew 安装菜单栏应用，应在 `fimreal/homebrew-tap` 单独提供 `Casks/lid-awake-menubar.rb`，不与 CLI Formula 耦合。
- **不可用时的降级行为**：
  1. **Release 回退至 Ubuntu 交叉编译（`build-ubuntu`，`CGO_ENABLED=0`）**：因缺少 macOS AppKit SDK，**自动跳过构建菜单栏 GUI app bundle**，继续正常发布纯 CLI 资产与 `SHA256SUMS`，并在 Release Notes 中如实标注「本次为 Ubuntu fallback 构建，不含菜单栏 GUI 产物」，同时完整保留 §8.2 既有的无 cgo 降级说明（`SACLockScreenImmediate` 回退至 `pmset displaysleepnow` 并依赖系统锁屏密码策略，IOKit 合盖与电源实时事件监听退化为定时轮询兜底；核心 `pmset -a disablesleep 1/0` 防睡保活、租约管理、低电量护栏、纯命令 `notifyutil` 温度护栏与 `displaysleep` 控屏能力保持可用）。
  2. **无头 / SSH / 无 WindowServer 会话**：若菜单栏可执行文件在纯 SSH 会话或无图形桌面环境中被启动，检测到图形会话不可用后立即向 `stderr` 输出清晰提示（引导使用 `lid-awake status` 等 CLI 命令）并以退出码 `3` 优雅退出，不崩溃、不影响后台 daemon。
  3. **LaunchDaemon 未安装或停止**：GUI 正常驻留显示 `degraded` 图标（首行「合盖后：未知」）并退避重连，禁用控制操作并提示 `sudo lid-awake install`，daemon 恢复后自动恢复同步。
  4. **CLI 与 Daemon 零强依赖**：未安装、未启动、崩溃或退出菜单栏 GUI 时，所有 CLI 命令与 LaunchDaemon 保活/护栏/合盖熄屏锁屏功能完全不受影响。

### 14.7 MVP 范围与明确不做项

- **MVP 包含**：
  - 5 态单色 Template 菜单栏图标与无私密泄露的 VoiceOver 无障碍描述（`thermal-locked` / `degraded` / `warning` / `enabled` / `disabled`）；
  - 展开菜单核心只读摘要（在线按 `will_sleep_on_lid_close` 展示实际合盖结论、离线显示未知；策略/告警/锁定原因、电源电量、盒盖/外接屏、热压力、定时剩余、熄屏/锁屏状态、仅含数量/`lease_id`/前后台标记的活跃租约列表）；
  - 快捷控制：`enable`（默认仅插电 / 插电及电池 / 常用定时 `30m`、`1h`、`2h`、`4h`）、`disable`、本人租约 `lease stop`、手动刷新、复制 `sudo lid-awake install`（仅离线态）、退出菜单栏图标；
  - 活动会话下 `3s` 后台轮询发起周期（单次 I/O 超时 `2s`，最坏完成显示 `5s`）+ 展开/操作/唤醒 `≤ 100ms` 即时刷新 + 单调请求序号防乱序 + 非活动会话停刷清缓存 + 断线退避自恢复；
  - macOS 原生 Release 独立 `LidAwake_<tag>_darwin_arm64.zip` 打包与单资产精确 `SHA256SUMS` 校验指引，Ubuntu fallback 优雅跳过。
- **明确不做（Out of Scope）**：
  - 不在菜单、tooltip、VoiceOver 或日志中展示租约 `command`、命令行参数或文件路径；
  - 不提供独立设置/偏好窗口（`min-battery`、`display-sleep`、`lock-on-lid-close`、`thermal-guardrail` 等配置项保留在 CLI `config set`）；
  - 不在 GUI 中拉起任意 `run -- <cmd>` 子进程或提供命令启动器；
  - 不在 GUI 中执行 `sudo` 提权安装/卸载/自更新；
  - 不在菜单栏登录自启时自动开启防睡（若后续提供开机登录启动菜单栏开关，仅启动图标进程本身）；
  - 不新增独立 daemon、不修改既有 `/var/run/lid-awake.sock` IPC 协议与 `--json` schema；
  - 不提供历史图表/能耗统计窗口、高频系统通知推送或远程多机控制；
  - 不在 MVP 阶段强绑定 Apple Developer ID 正式签名与 Notarization 公证。

### 14.8 测试与构建验证边界

- 核心状态映射、合盖结论与策略分离、租约隐私脱敏、双用户会话隔离与停刷清缓存、慢响应与乱序响应防覆盖、IPC 白名单与断线退避逻辑必须在纯 Go 单元测试中覆盖（Linux CI `go test -count=1 -race ./...` 全量通过），详见 §9.2「菜单栏 GUI 状态映射、IPC 边界、会话隔离与降级测试（§14）」。
- 每次改动仍须验证 `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go build -o /dev/null ./cmd/lid-awake` 通过，证明未破坏现有单二进制 CLI 构建契约。
- macOS AppKit 渲染、会话切换通知与 `.app` bundle 交互在 Linux 环境下无法运行，实现 PR 须在交付说明中显式区分「Linux CI 已验证范围」与「macOS 原生环境待/已验证清单」。
