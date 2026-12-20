# lid-awake 功能与架构规格说明书（SDD 基线）

- **状态**：基线演进（MVP + 合盖自动熄屏/锁屏）
- **关联议题**：QEST-205 / QEST-209 / QEST-210 / QEST-213 / QEST-214
- **目标平台**：Apple Silicon MacBook（macOS）
- **实现语言**：Go（单二进制，先 CLI 后 GUI）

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
   - 若 `SACLockScreenImmediate` 调用失败，自动回退执行 `pmset displaysleepnow` 立即熄屏，并结合 `sysadminctl -screenLock status` 读取系统当前锁屏策略（立即 / 延迟 N 秒 / 关闭）判定回退安全性与告警文案。
4. **热保护机制（预留至 v1.1）**：
   - 不采用摄氏度阈值或 `pmset -g therm`；v1.1 接入 macOS 原生热压力等级（Thermal Pressure），在 `Heavy` 及以上等级触发保护并置 `disablesleep 0`，且**不自动恢复**。

### 1.3 范围与不做项

**当前规格包含**：
- 核心命令：`enable`、`disable`、`run`、`status`、`config get`、`config set <min-battery|display-sleep|lock-on-lid-close>`、`install`、`uninstall`、`help`、`version`。
- 架构：单二进制双角色（root LaunchDaemon + 非特权 CLI，经 UDS 通信），运行期免密。
- 安全护栏：默认仅接电源生效；`--on battery` 下内置低电量滞回保护（默认 20% 停 / 25% 恢复，阈值可配）；`enable --for` 绝对到期时间；`run` 租约仅存内存不干扰持久策略、基于 UDS EOF 防崩溃残留，并支持 `--detach` 脱离终端后台运行（SSH 断开不丢失租约）。
- 合盖自动熄屏与锁屏（默认开启，可配置、可关闭）：合盖 `open → closed` 边沿检测与防抖、独立 `displaysleep` 控屏（默认 `1` 分钟，`0` = 不主动熄灭保留现状）、`SACLockScreenImmediate` 锁屏（默认 `on`）与 `pmset displaysleepnow` 失败回退、外接显示器自动跳过保护、卸载时连同 `disablesleep` 一并还原安装前 `displaysleep`。
- 分发：Homebrew tap 为主，`go install` 作为开发者构建方式。

**明确不做（Out of Scope）**：
- `reset` 命令（推迟至 v2）。
- `upgrade` 自更新实现（保留命令名，调用时明确提示「暂未开放」）。
- 登录时自动开启防睡（仅在用户曾显式 `enable` 且未过期时由 daemon 开机恢复）。
- 温度护栏实现（推迟至 v1.1；状态机与 `status --json` 中预留扩展点，并在 `help` / `status` 中明确声明「不含温度保护」）。
- `run` 的租约级电源/熄屏/锁屏覆盖参数（推迟至 v1.1）。
- 菜单栏 GUI（后续复用同一 daemon 与 UDS 协议）。
- 独立签名的 release 二进制安装包（需 Apple Developer ID 签名与 Notarization，留待后续）。

---

## 2. 系统架构与安全模型

### 2.1 单二进制双角色

编译产出单个 Go 二进制 `lid-awake`，承担两个角色及受控内部入口：

| 角色 | 运行身份 | 入口 | 职责 |
|---|---|---|---|
| **Daemon** | `root`（LaunchDaemon） | `lid-awake daemon` | 维护持久状态、管理活跃 `run` 租约、监听电源/电量与盒盖变化、执行状态机对账、调用 `pmset -a disablesleep` / `pmset displaysleep`，并在合盖边沿通过 `launchctl asuser <uid>` 触发锁屏 |
| **CLI 客户端** | 当前非特权用户 | `lid-awake <cmd>` | 解析参数、通过 UDS 与 daemon 通信、展示状态；执行 `run` 时在本地以当前用户身份拉起并管理子进程 |
| **内部锁屏辅助入口** | 当前活跃控制台用户（由 daemon 通过 `launchctl asuser <uid>` 拉起） | `lid-awake __lock-screen` | 仅在用户图形会话内通过 `dlopen`/`dlsym` 调用 `SACLockScreenImmediate` 立即锁屏并退出，不接受任何外部命令参数 |

```
+---------------------------+        JSON-over-UDS         +---------------------------------------+
|  非特权 CLI (当前用户)      | <=========================>  |  lid-awake daemon (root)              |
|  - enable/disable/status  |   /var/run/lid-awake.sock    |  - LOCAL_PEERCRED UID 校验             |
|  - config get/set         |   (run 使用长连接维持租约)     |  - StateStore (state.json)            |
|  - run: 本地拉起子进程      |                              |  - Reconcile & Lid-Action 状态机       |
+---------------------------+                              |  - PowerController (pmset disablesleep|
            |                                              |                     & displaysleep)   |
            v                                              |  - SystemProbe (ioreg/pmset/displays/ |
   子进程 (以当前用户身份运行)                                 |                 sysadminctl)          |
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
- **关键配置项**：
  - `ProgramArguments`：`["<installed-binary-path>", "daemon"]`
  - `RunAtLoad`：`true`
  - `KeepAlive`：`true`
  - `StandardOutPath` / `StandardErrorPath`：`/var/log/lid-awake.log`（或统一日志路径，由 daemon 控制日志精简输出）

### 2.3 安全边界

1. **调用方鉴权**：daemon 监听 `/var/run/lid-awake.sock`（socket 权限 `0666` 或同组可写，由 daemon 启动时创建并清理陈旧 socket 文件），每次连接通过 `getsockopt(SOL_LOCAL, LOCAL_PEERCRED)` 获取并校验调用方有效 UID/GID，记录对端 PID（通过 `LOCAL_PEERPID`）用于租约追踪与审计。仅接受本地有效用户（UID `0` 或系统常规登录用户，拒绝匿名/无效凭证）。
2. **禁止提权执行任意命令**：
   - daemon **绝不**接受或执行客户端发来的任意命令字符串。无论是前台 `lid-awake run -- <cmd>` 还是后台 `lid-awake run --detach -- <cmd>`，子进程均必须由非特权 CLI 进程（`--detach` 时为 CLI 经 double-fork + setsid 脱离终端后的后台 wrapper 进程）直接启动，完全继承当前用户的 UID、环境变量与工作目录。
   - daemon 通过 `launchctl asuser <console_uid>` 跨会话执行锁屏或查询系统锁屏策略时，**仅允许执行硬编码的固定命令**：
     - 锁屏：`launchctl asuser <uid> <installed-binary-path> __lock-screen`（其中 `<installed-binary-path>` 来自 daemon 自身可执行文件绝对路径，不接受任何 UDS 客户端输入）；
     - 查询锁屏策略：`launchctl asuser <uid> /usr/sbin/sysadminctl -screenLock status`（只读查询）。
3. **零辅助功能权限要求**：锁屏通过 `login.framework` 的 `SACLockScreenImmediate` 实现，不依赖 AppleScript / CGEvent 模拟按键，无需向用户索取辅助功能（Accessibility）权限。
4. **最小化 `sudo` 暴露**：仅 `install` 与 `uninstall` 需要一次 `sudo`。日常 `enable` / `disable` / `run` / `status` / `config` 全部免密执行，无需配置 `sudoers`。

---

## 3. CLI 命令规格

### 3.1 命令总览

```text
lid-awake enable [--on ac|battery] [--for <duration>]
lid-awake disable
lid-awake run [--detach] -- <cmd> [args...]
lid-awake status [--json]
lid-awake config get
lid-awake config set min-battery <pct>
lid-awake config set display-sleep <minutes>
lid-awake config set lock-on-lid-close <on|off>
lid-awake install
lid-awake uninstall
lid-awake help [cmd] / --help / -h
lid-awake version
lid-awake upgrade                  # 保留命令名，MVP 报「暂未开放」
```

> 内部命令：`lid-awake daemon`（仅供 LaunchDaemon 调用）、`lid-awake __lock-screen`（仅供 daemon 经 `launchctl asuser` 在控制台用户会话内触发锁屏）、`lid-awake __detach-stage1` / `__detach-wrapper`（仅供 `run --detach` 内部脱离终端使用）。以上内部命令不在面向用户的根 help 常用命令列表中突出推荐。

### 3.2 Help 约定

1. **发现入口**：`lid-awake`（无参数）与 `lid-awake help` 行为一致，输出工具简介与所有可用子命令列表（退出码 `0`）。
2. **子命令帮助等价**：`lid-awake help <cmd>` 与 `lid-awake <cmd> --help` 完全等价；`-h` 是 `--help` 的别名，适用于根命令及所有子命令。
3. **内容结构要求**：每个命令的 help 必须包含「**一行作用说明 + 至少一个典型使用示例**」。
4. **必须写死的三句提示**：以下三项核心语义必须在对应 help 文案中显式出现，不得省略：
   - `--for` 不传 = 一直生效直到 `disable`
   - `run` 不能带 `--for`（也不接受 `--on`）
   - 不含温度保护（MVP 不提供温度护栏）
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
  - run 不能带 --for（也不能带 --on），定时保活请使用 enable --for。
  - 合盖熄屏与锁屏默认开启，可通过 lid-awake config set display-sleep / lock-on-lid-close 调整或关闭。
  - 当前版本不含温度保护。
```

#### `lid-awake run --help` 规范示例

```text
lid-awake run [--detach] -- <cmd> [args...]

  在指定命令运行期间保持合盖不睡眠，命令结束或异常终止后自动释放保活。
  子进程以当前用户身份运行；默认前台执行，传 --detach 可脱离终端后台运行。

Flags:
  --detach      后台模式：脱离控制终端（SSH 注销/终端关闭不中断任务与保活），
                stdout/stderr 写入 ~/.lid-awake/logs/run-<lease_id>.log
  -h, --help    显示帮助信息

示例:
  lid-awake run -- make -j8
  lid-awake run -- rsync -av ./data remote:/backup
  lid-awake run --detach -- rsync -av ./data remote:/backup

说明:
  - run 仅申请内存临时租约，不修改已 enable 的持久策略。
  - run 不能带 --for 或 --on（误带返回退出码 2）；受当前全局供电/电量及合盖熄屏/锁屏配置约束。
  - 当前版本不含温度保护。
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

示例:
  lid-awake config get
  lid-awake config set min-battery 30
  lid-awake config set display-sleep 2
  lid-awake config set display-sleep 0
  lid-awake config set lock-on-lid-close off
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
  - **不留旧别名**：不支持 `--duration`、`--on-battery`、`--min-battery`、`--allow-battery`、`--display-sleep`、`--lock-on-lid-close` 等参数，误传返回退出码 `2`（并引导使用 `config set`）。
- **重复调用行为**：覆盖现有持久策略（包括 `on` 与 `expires_at`）；**保留** `min_battery`、`display_sleep` 与 `lock_on_lid_close` 配置不变。
- **电池供电时的行为**：
  - 若当前处于电池供电且策略为 `--on ac`，`enable` **仍然成功（退出码 `0`）**，持久策略写入 `enabled=true`。
  - daemon 评估护栏不通过，`SleepDisabled` 保持 `0`（暂不生效）。
  - CLI 输出明确提示「已开启策略，但当前电池供电暂不生效；接通电源后自动生效，或运行 `lid-awake enable --on battery`」。
- **依赖**：要求 daemon 已运行；若 daemon 未就绪返回退出码 `3`。

#### 3.3.2 `lid-awake disable`

- **作用**：关闭持久防睡策略，恢复默认合盖睡眠行为。
- **行为**：
  - 将持久状态 `enabled` 置为 `false`，清空 `expires_at`；**保留** `on`、`min_battery`、`display_sleep` 与 `lock_on_lid_close` 配置。
  - daemon 立即执行 reconcile：
    - 若当前无活跃 `run` 租约，立即执行 `pmset -a disablesleep 0`，并在之前接管过 `displaysleep` 时立即还原用户原有 `displaysleep` 值。
    - 若仍有活跃 `run` 租约，`disablesleep` 与合盖熄屏/锁屏保护保持由租约驱动，CLI 明确提示「已关闭持久策略，但当前仍有 N 个 `run` 任务正在保活，任务结束后将恢复合盖睡眠」。
- **幂等性**：在已关闭状态下重复执行 `disable` 仍返回退出码 `0`，且确保无活跃租约时 `SleepDisabled == 0` 且未残留 `displaysleep` 覆写。

#### 3.3.3 `lid-awake config get` 与 `lid-awake config set <key> <value>`

- **定位**：直接读写 daemon 维护的 `state.json`（单一真相，不做独立配置文件）。
- **`lid-awake config get`**：
  - 向 daemon 查询并展示当前持久策略与全局配置：`enabled`、`on`、`min_battery`（及对应的恢复阈值 `min(min_battery+5, 100)`）、`display_sleep`（分钟；`0` 标注「不主动熄灭」）、`lock_on_lid_close`（`on` / `off`）、`expires_at`。
  - 退出码 `0`（daemon 未就绪返回 `3`）。
  - 输出样例：
    ```text
    enabled:            true
    on:                 ac
    min_battery:        20% (恢复阈值: 25%)
    display_sleep:      1 分钟 (0 = 不主动熄灭)
    lock_on_lid_close:  on
    expires_at:         null (一直生效直到 disable)
    ```
- **`lid-awake config set <key> <value>`**：
  - 仅支持以下三个配置键；未知配置键或参数数量不等于 2 返回退出码 `2` 并列出合法键名。
  - 写入均**仅更新对应配置键**，不改变 `enabled`、`on`、`expires_at` 及活跃 `run` 租约；落盘后 daemon 立即执行一次 `Reconcile`。

| 配置键 | 值类型与范围 | 默认值 | 行为说明 |
|---|---|---|---|
| `min-battery` | 整数 `5..95`（闭区间，单位 `%`） | `20` | `--on battery` 下的低电量暂停阈值；恢复阈值自动为 `min(min_battery + 5, 100)`。修改后立即重新评估低电量护栏。 |
| `display-sleep` | 整数 `0..180`（闭区间，单位分钟） | `1` | 合盖保活期间（无外接屏）通过 `pmset -a displaysleep <分钟>` 设定的显示睡眠时长。`0` 表示**不主动熄灭（保留系统现状）**。若当前已合盖生效中：修改为新的正整数时立即更新 `pmset displaysleep`；修改为 `0` 时立即还原用户原有 `displaysleep`。 |
| `lock-on-lid-close` | 枚举 `on` \| `off`（严格小写，不接受 `true`/`1`/`yes`） | `on` | 合盖保活期间检测到盒盖 `open → closed` 转换（且无外接屏）时是否自动锁屏。修改后仅作用于后续合盖边沿，不因配置修改本身立即锁屏，也不解锁已锁屏幕。 |

- **参数校验失败**：非整数、越界、非法枚举或未知键均返回退出码 `2`，stderr 给出明确合法值与示例命令。

#### 3.3.4 `lid-awake run [--detach] -- <cmd> [args...]`

- **作用**：在子进程运行期间向 daemon 申请临时防睡租约（lease），子进程结束后自动释放。
- **与 `enable` 持久策略的隔离**：
  - `run`（无论前台还是 `--detach`）只向 daemon 申请一个**仅存内存、不落盘**的临时租约，**绝不修改** `enable` 写入的持久策略（`state.Enabled`、`state.On`、`state.ExpiresAt`、`state.MinBattery`、`state.DisplaySleep`、`state.LockOnLidClose`）。
  - 在状态求值 `want_awake = (policy_active || has_active_leases) && guardrails_pass` 中，持久策略与 `run` 租约是独立的逻辑或关系。
  - **与合盖熄屏/锁屏的联动**：只要存在活跃 `run` 租约且护栏通过（`want_awake == true`），即便持久策略 `enabled == false`，合盖同样受全局 `display_sleep` 与 `lock_on_lid_close` 保护；当所有租约释放且持久策略未生效（`want_awake == false`）时，daemon 立即还原 `displaysleep` 并置 `disablesleep 0`。
  - 租约释放后，既有持久策略原样保留：未传 `--for` 的策略继续一直生效直到显式 `disable`；传了 `--for` 的策略继续按原 `expires_at` 生效直至到期。
  - `status` 同时展示持久策略状态与活跃租约数/详情。
- **参数校验**：
  - 在 `--` 之前仅接受 `--detach`（及 `-h` / `--help`）；**不接受** `--on`、`--for` 或任何其他业务 flag，误带返回退出码 `2` 并给出明确提示。
  - 必须提供 `--` 及至少一个可执行命令参数；缺少命令时返回退出码 `2`。
- **前台默认模式（未传 `--detach`）与 `SIGHUP` 语义**：
  1. CLI 与 daemon 建立 UDS 长连接，发送 `acquire_lease` 请求（附带客户端 PID、命令摘要、`detached: false`）。
  2. daemon 校验 peer 凭证后登记该 lease（仅存内存，不落盘），触发 reconcile，返回 `lease_acquired`（含 `lease_id` 及当前是否受护栏限制的状态信息；若当前因 `on-battery`/`low-battery` 暂未生效，CLI 向 stderr 打印一行非阻塞警告，仍继续执行子进程）。
  3. CLI 以当前用户身份启动 `<cmd> [args...]`，直连当前进程的 `stdin`/`stdout`/`stderr`。
  4. 信号处理：CLI 捕获 `SIGINT`、`SIGTERM` 并转发给子进程，等待子进程退出。**前台模式不忽略 `SIGHUP`**：当终端关闭或 SSH 会话注销时，前台 CLI 收到 `SIGHUP` 终止（并结束前台会话），UDS 连接随之断开（EOF），daemon 立即回收该 lease 并执行 reconcile；此时若无持久策略或其他活跃租约，合盖将恢复睡眠并还原 `displaysleep`。需要跨 SSH 注销/断网保活的场景必须显式使用 `--detach`。
  5. 子进程退出后，CLI 主动关闭 UDS 连接释放租约，并退出：
     - 子进程正常退出：透传其退出码（`0..255`）。
     - 子进程被信号 `S` 终止：按 POSIX 约定返回 `128 + S`。
- **`--detach` 后台模式规格**：
  - **进程脱离与安全边界**：
    - CLI 层通过 **double-fork + `setsid()`** 脱离控制终端（忽略 `SIGHUP`，将 `stdin` 重定向至 `/dev/null`），生成常驻后台的非特权 CLI wrapper 进程，由该 wrapper 保持与 daemon 的 UDS 长连接与 lease，并在本地以当前用户身份拉起并等待 `<cmd> [args...]`。
    - **安全边界不变**：daemon **绝不**替客户端执行任意命令；子进程仍完全由非特权 CLI 进程以当前用户的 UID、环境变量与工作目录启动。
    - （Go 实现说明：由于 Go 运行时为多线程模型，double-fork + setsid 应通过重新 exec 自身内部入口配合 `SysProcAttr{Setsid: true}` 实现，避免多线程进程直接裸调 `fork()` 引发死锁，对外保持与标准 double-fork + setsid 等价的脱离控制终端语义。）
  - **日志重定向**：
    - 后台子进程的 `stdout` 与 `stderr` 统一重定向至日志文件，默认路径：`~/.lid-awake/logs/run-<lease_id>.log`（其中 `~` 为当前执行用户家目录；目录 `~/.lid-awake/logs` 权限 `0700`，日志文件权限 `0600`）。
    - 日志首行写入本次任务元数据（`lease_id`、`wrapper_pid`、`child_pid`、`command`、`started_at`），随后记录子进程完整输出。
  - **PID / Lease 标识记录与启动返回**：
    - 后台 wrapper 建立 UDS 长连接并完成 `acquire_lease`（`detached: true`）取得 `lease_id` 后，打开日志文件、以当前用户身份启动 `<cmd> [args...]`，随后通过同一 UDS 连接发送 `update_lease` 上报 `child_pid` 与 `log_path`。
    - 全部就绪后，原前台 CLI 向 stdout 输出启动摘要（包含 `lease_id`、wrapper PID、子进程 PID、日志路径及查看/停止命令），并立即以退出码 `0` 返回。
    - PID 与 lease 标识由 daemon 内存中的活跃租约表实时维护（不落盘，避免跨重启残留过期记录），伴随 UDS 连接生命周期自动清理。
  - **查看与停止方式**：
    - 查看活跃任务（含 `lease_id`、wrapper PID、子进程 PID、命令与日志路径）：
      ```text
      lid-awake status
      lid-awake status --json
      ```
    - 实时查看任务日志：
      ```text
      tail -f ~/.lid-awake/logs/run-<lease_id>.log
      ```
    - 停止后台任务并释放租约（向 wrapper PID 发送 `SIGTERM`，wrapper 转发信号给子进程、待其退出后关闭 UDS 释放租约）：
      ```text
      kill <wrapper_pid>
      ```
      若子进程无响应，可执行 `kill -9 <wrapper_pid> <child_pid>`；内核关闭 wrapper 的 UDS 连接后，daemon 立即通过 EOF 回收租约并 reconcile。
- **异常与防残留保证**：
  - UDS EOF 回收兜底对前台与 `--detach` 模式同样生效：若前台 CLI 或 `--detach` wrapper 被 `SIGKILL` 强杀、终端窗口异常关闭或进程崩溃，操作系统内核会立即关闭该 UDS 连接。
  - daemon 读到连接 EOF 后立即移除对应 lease 并执行 reconcile，若无其他生效策略或租约，立即还原 `displaysleep` 并置 `pmset -a disablesleep 0`。
- **并发**：支持同时运行多个 `lid-awake run`（前台与 `--detach` 可任意混跑），每个进程持有独立 UDS 连接与独立 lease；所有 lease 均释放且持久策略未生效时才恢复睡眠。
- **前置错误**：若 daemon 未就绪返回退出码 `3`（不启动子进程）；若 `<cmd>` 不存在、无法启动或日志目录创建失败，先释放 lease 再返回退出码 `1`。

#### 3.3.5 `lid-awake status [--json]`

- **作用**：展示当前合盖后是否会睡眠、期望态与系统实际态、护栏状态、合盖熄屏与锁屏的配置值及当前生效状态、以及活跃任务。
- **文本输出规范（默认）**：
  - **第一行必须直接回答**：`合盖后：不会睡眠` 或 `合盖后：会睡眠`。
  - 随后依次展示：
    - 原因与下一步（仅在策略/租约期望保活但当前会睡眠，或 daemon 未运行、发生漂移时展示；给出可直接复制的下一步命令）
    - 电源、电量、盒盖与外接屏状态（`AC 供电` / `电池供电`、电量百分比、盒盖开合状态、外接屏连接状态）
    - 持久策略与生效条件（已开启/未开启、`--on ac` / `--on battery`、电量下限及滞回恢复值、剩余时长与到期时刻）
    - **合盖熄屏**：展示 `display_sleep` 配置值、当前生效状态（就绪 / 生效中 / 不主动熄灭 / 未激活 / 已跳过（外接屏） / 异常）以及系统当前 `displaysleep` 分钟数
    - **合盖锁屏**：展示 `lock_on_lid_close` 配置值、当前生效状态（就绪 / 已关闭 / 未激活 / 已跳过（外接屏））、系统锁屏策略（来自 `sysadminctl -screenLock status`），以及最近一次触发/回退/告警信息（若有）
    - 活跃保活任务（`run` 租约数量及逐条明细：`lease_id`、前台/后台模式标记、PID、命令摘要；`--detach` 租约额外展示日志路径与 `kill <wrapper_pid>` 停止命令，无则显示 `无`）
    - 温度保护声明（固定行：`温度保护：不含（MVP 不提供）`）

##### 文本输出样例

**样例 A：已开启且生效中（盒盖打开，熄屏与锁屏就绪）**
```text
合盖后：不会睡眠（到期：2026-12-20 22:13，剩余 1 小时 47 分）
电源：AC 供电 · 电量 87% · 盒盖：打开 · 外接屏：无
生效条件：仅接电源（--on ac）
合盖熄屏：1 分钟后熄屏（就绪，当前系统 displaysleep=10 分钟）
合盖锁屏：开启（就绪，系统锁屏策略：立即）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 B：已合盖保活中（熄屏已生效 + 已锁屏）**
```text
合盖后：不会睡眠（一直生效直到 disable）
电源：AC 供电 · 电量 95% · 盒盖：合上 · 外接屏：无
生效条件：仅接电源（--on ac，一直生效直到 disable）
合盖熄屏：1 分钟后熄屏（生效中，当前 displaysleep=1 分钟，原值 AC 10 / 电池 10 分钟）
合盖锁屏：开启（就绪，最近触发：2026-12-20 18:02，方式：SACLockScreenImmediate）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 C：已连接外接显示器（跳过熄屏覆写与锁屏）**
```text
合盖后：不会睡眠（一直生效直到 disable）
电源：AC 供电 · 电量 100% · 盒盖：合上 · 外接屏：已连接
生效条件：仅接电源（--on ac，一直生效直到 disable）
合盖熄屏：1 分钟后熄屏（已跳过：检测到外接显示器，保留 displaysleep=10 分钟）
合盖锁屏：开启（已跳过：检测到外接显示器）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 D：已关闭合盖熄屏与锁屏（`display-sleep=0`、`lock-on-lid-close=off`）**
```text
合盖后：不会睡眠（一直生效直到 disable）
电源：AC 供电 · 电量 82% · 盒盖：打开 · 外接屏：无
生效条件：仅接电源（--on ac，一直生效直到 disable）
合盖熄屏：不主动熄灭（display-sleep=0，保留系统现状 10 分钟）
合盖锁屏：关闭（lock-on-lid-close=off）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 E：锁屏触发失败回退 `pmset displaysleepnow` 且系统锁屏策略为关闭**
```text
合盖后：不会睡眠（一直生效直到 disable）
电源：AC 供电 · 电量 90% · 盒盖：合上 · 外接屏：无
生效条件：仅接电源（--on ac，一直生效直到 disable）
合盖熄屏：1 分钟后熄屏（生效中，当前 displaysleep=1 分钟，原值 AC 10 / 电池 10 分钟）
合盖锁屏：开启（最近回退 pmset displaysleepnow；警告：系统锁屏策略为「关闭」，仅熄屏未锁屏，请在「系统设置 → 锁定屏幕」开启密码）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 F：已开启但当前电池供电（暂不生效）**
```text
合盖后：会睡眠
原因：当前电池供电，策略为「仅接电源」（on-battery）
下一步：接上电源后自动生效，或运行 lid-awake enable --on battery
电源：电池供电 · 电量 68% · 盒盖：打开 · 外接屏：无
生效条件：仅接电源（--on ac）
合盖熄屏：1 分钟后熄屏（未激活：当前会睡眠）
合盖锁屏：开启（未激活：当前会睡眠）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 G：`--on battery` 触发低电量保护**
```text
合盖后：会睡眠
原因：电量 18%，低于下限 20%（充回 25% 自动恢复）（low-battery）
下一步：接通电源充电后自动恢复
电源：电池供电 · 电量 18% · 盒盖：打开 · 外接屏：无
生效条件：插电及电池供电（--on battery，下限 20% / 恢复 25%）
合盖熄屏：1 分钟后熄屏（未激活：当前会睡眠）
合盖锁屏：开启（未激活：当前会睡眠）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 H：持久策略与 `--detach` 后台任务并存**
```text
合盖后：不会睡眠（持久策略：已开启；活跃保活任务：1 个）
电源：AC 供电 · 电量 92% · 盒盖：打开 · 外接屏：无
生效条件：仅接电源（--on ac，一直生效直到 disable）
合盖熄屏：1 分钟后熄屏（就绪，当前系统 displaysleep=10 分钟）
合盖锁屏：开启（就绪，系统锁屏策略：立即）
保活任务（1 个）：
  - lease-2 [后台] PID 51024 (wrapper 51020) · rsync -av ./data remote:/backup
    日志：~/.lid-awake/logs/run-lease-2.log · 停止：kill 51020
温度保护：不含（MVP 不提供）
```

**样例 I：daemon 未运行**
```text
合盖后：会睡眠
原因：后台服务未运行（daemon-stopped）
下一步：运行 sudo lid-awake install 安装并启动服务
电源：AC 供电 · 电量 100% · 盒盖：打开 · 外接屏：无
温度保护：不含（MVP 不提供）
```

> 当 daemon 不可达时，`status` 仍应直接读取本机只读系统状态（`pmset -g`、`pmset -g batt`、`ioreg`、外接屏状态、`sysadminctl -screenLock status`），以 `daemon-stopped` 呈现，并返回退出码 `3`（`--json` 输出有效 JSON 后返回退出码 `3`，方便脚本判断服务不可用同时拿到诊断信息）。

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
    "expires_at": "2026-12-20T14:13:00Z",
    "active_leases": [
      {
        "id": "lease-1",
        "pid": 48210,
        "child_pid": 48211,
        "command": "make -j8",
        "detached": false,
        "log_path": null,
        "started_at": "2026-12-20T12:10:00Z"
      },
      {
        "id": "lease-2",
        "pid": 51020,
        "child_pid": 51024,
        "command": "rsync -av ./data remote:/backup",
        "detached": true,
        "log_path": "/Users/alice/.lid-awake/logs/run-lease-2.log",
        "started_at": "2026-12-20T12:15:00Z"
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
      "supported": false,
      "active": false,
      "pressure": "nominal",
      "note": "MVP 不含温度保护（预留 v1.1）"
    }
  }
}
```

**新增字段与枚举说明**：

- **`desired.display_sleep`**：整数（`0..180`，默认 `1`），配置的合盖后显示睡眠分钟数（`0` = 不主动熄灭）。
- **`desired.lock_on_lid_close`**：布尔值（默认 `true`），配置的合盖是否自动锁屏开关。
- **`effective.display_sleep`**：
  - `managed`：布尔值，当前系统 `pmset displaysleep` 是否正处于 `lid-awake` 接管覆写状态。
  - `target_minutes`：整数，目标显示睡眠分钟数（与 `desired.display_sleep` 一致）。
  - `state`：枚举：
    - `"disabled"`：`display_sleep == 0`（不主动控制，保留现状）。
    - `"inactive"`：当前不处于防睡生效态（`want_awake == false`）或 daemon 未运行。
    - `"armed"`：`want_awake == true`、`display_sleep > 0`、无外接屏且盒盖打开（合盖后立即生效）。
    - `"active"`：`want_awake == true`、`display_sleep > 0`、无外接屏且盒盖已合上，已施加 `pmset -a displaysleep <N>`。
    - `"skipped-external-display"`：检测到在线外接显示器，跳过覆写 `displaysleep`。
    - `"error"`：施加或还原 `pmset displaysleep` 失败（详情见 `last_error`）。
  - `drift_detected`：布尔值，在 `active` 期间是否检测到系统 `displaysleep` 被外部修改。
  - `last_error`：字符串或 `null`。
- **`effective.lock_on_lid_close`**：
  - `state`：枚举：
    - `"disabled"`：`lock_on_lid_close == false`。
    - `"inactive"`：`want_awake == false` 或 daemon 未运行。
    - `"armed"`：`want_awake == true`、`lock_on_lid_close == true` 且无外接屏（合盖边沿将触发锁屏）。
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

**既有字段说明（保持不变）**：
- **`desired.active_leases[]`**：`id`、`pid`、`child_pid`、`command`、`detached`、`log_path`、`started_at`。
- **`effective.reason` 枚举值**：`"on-battery"` | `"low-battery"` | `"expired"` | `"daemon-stopped"` | `"config-drift"` | `null`（仅归因系统防睡状态，不因单次锁屏或 `displaysleep` 告警改变 `will_sleep_on_lid_close`）。
- **`actual.state_loaded`**：布尔值（FileVault 登录前为 `false`）。
- **`actual.power_source`**：`"ac"` | `"battery"` | `"unknown"`。
- **`actual.lid_state`**：`"open"` | `"closed"` | `"unknown"`。
- **`actual.thermal_pressure`**：`"nominal"` | `"moderate"` | `"heavy"` | `"trapping"` | `"sleeping"` | `"unknown"`。

#### 3.3.6 `lid-awake install` 与 `lid-awake uninstall`

- **权限要求**：均需管理员权限（`sudo`）执行。
- **`lid-awake install` 流程**：
  1. 校验运行平台为 macOS Apple Silicon（`runtime.GOOS == "darwin"` 且 `runtime.GOARCH == "arm64"`），不满足时返回退出码 `3` 并说明原因。
  2. **解析并传递用户家目录与 UID**：安装时由非特权 CLI / `SUDO_UID` 解析当前执行安装的管理员用户家目录、UID/GID，得到目标状态文件绝对路径 `~/.lid-awake/state.json`（禁止解析为 root 家目录），连同 UID/GID 持久化到 root 私有引导配置 `/var/db/lid-awake/daemon.json`。若缺少提权权限，输出可执行提示（`请使用管理员权限运行：sudo lid-awake install`）并返回退出码 `3`。
  3. **快照安装前 `displaysleep` 值**：
     - 读取系统当前 `pmset -g custom`，分别提取 `AC Power` 与 `Battery Power` 的 `displaysleep` 分钟数（若某项缺失则回退至 `pmset -g` 的 `displaysleep`；若读取失败则记录日志，不阻断安装，但 `original_display_sleep` 置为 `null` 并提示用户）。
     - **重装保护**：若 `/var/db/lid-awake/daemon.json` 已存在且包含有效的 `original_display_sleep`，重复执行 `sudo lid-awake install` 时**保留既有 `original_display_sleep`**（以及未完成的 `display_sleep_override_active` 状态），避免在 `displaysleep` 处于覆写态时重装把 `1` 误存为安装前原值。
  4. 确保 `~/.lid-awake` 目录存在，归该管理员用户所有（`uid:gid`），权限 `0700`。
  5. 确定当前可执行文件绝对路径，写入 `/Library/LaunchDaemons/com.lid-awake.daemon.plist`（权限 `0644`，属主 `root:wheel`）。
  6. 若服务已加载，先 `launchctl bootout system/com.lid-awake.daemon`（忽略未加载错误），再执行 `launchctl bootstrap system /Library/LaunchDaemons/com.lid-awake.daemon.plist`。
  7. 轮询等待 `/var/run/lid-awake.sock` 就绪并通过 `ping` 健康检查（超时如 5s 失败则返回退出码 `1` 并提示查看日志）。
  8. 安装默认处于 `enabled=false`（不自动开启防睡），默认配置为 `display_sleep=1`、`lock_on_lid_close=on`、`min_battery=20`。
- **`lid-awake uninstall` 流程（顺序强制写死，严禁颠倒）**：
  1. **强制执行 `pmset -a disablesleep 0`**，确保无论 daemon 状态如何，系统先恢复默认合盖睡眠。若失败，立即向 stderr 报错并给出手动恢复命令 `sudo pmset -a disablesleep 0`，返回退出码 `1`（中止后续卸载步骤）。
  2. **恢复安装前 `displaysleep` 值**：读取 `/var/db/lid-awake/daemon.json` 中保存的 `original_display_sleep`（先加载到内存，避免后续清理删除）：
     - 若存在 `original_display_sleep`：当 `ac == battery` 时执行 `pmset -a displaysleep <ac>`；当 `ac != battery` 时分别执行 `pmset -c displaysleep <ac>` 与 `pmset -b displaysleep <battery>`。
     - 若恢复 `displaysleep` 的 `pmset` 调用失败：向 stderr 报错并给出可直接复制执行的手动恢复命令（如 `sudo pmset -c displaysleep <ac> && sudo pmset -b displaysleep <battery>`），返回退出码 `1`。
     - 若 `daemon.json` 不存在或缺少 `original_display_sleep`（例如从旧 MVP 升级未重装）：跳过盲目覆盖，向 stderr 输出非阻塞提示（告知未记录安装前 `displaysleep`，如需调整可手动执行 `sudo pmset -a displaysleep <分钟>`），继续执行后续卸载步骤。
  3. 执行 `launchctl bootout system/com.lid-awake.daemon` 停止并卸载后台服务（若未加载则继续）。
  4. 删除 `/Library/LaunchDaemons/com.lid-awake.daemon.plist`、`/var/run/lid-awake.sock`、`/var/db/lid-awake/daemon.json`（及空目录 `/var/db/lid-awake`），以及该管理员用户家目录下的 `~/.lid-awake/state.json`（及空目录 `~/.lid-awake`）。
  5. 输出卸载完成确认（明确说明已恢复默认合盖睡眠与原始 `displaysleep` 设置）。

#### 3.3.7 `lid-awake version` 与 `lid-awake upgrade`

- **`lid-awake version`**：输出版本号、Git Commit、构建日期及目标平台，例如：`lid-awake v0.2.0 (commit abc1234, built 2026-12-20, darwin/arm64)`，退出码 `0`。
- **`lid-awake upgrade`**：保留命令名，不执行任何网络请求或文件替换，输出「`upgrade` 暂未开放；如通过 Homebrew 安装，请使用 `brew upgrade lid-awake` 升级。」，返回退出码 `1`。

---

## 4. 状态机、安全护栏与对账机制

### 4.1 核心状态求值公式

Daemon 在每次 `Reconcile` 时，按纯函数逻辑分别求值「系统防睡状态」与「合盖显示睡眠覆写状态」，两套状态解耦且协同：

```text
# 1. 系统防睡（disablesleep）
policy_active     = state.Enabled && (state.ExpiresAt == nil || now.Before(*state.ExpiresAt))
has_active_leases = len(activeLeases) > 0
demand_awake      = policy_active || has_active_leases
guardrails_pass   = evalPowerAndBatteryGuardrail(state, probe, runtimeFlags) && evalThermalGuardrail(probe)
want_awake        = demand_awake && guardrails_pass

# 2. 外接屏归一化（探测失败按安全默认 false 处理）
has_external_display = (probe.ExternalDisplay == true)

# 3. 合盖显示睡眠覆写（displaysleep）—— 声明式状态
want_display_sleep_override = want_awake
                              && (probe.LidState == "closed")
                              && !has_external_display
                              && (state.DisplaySleep > 0)
                              && lidCloseSettled   # 通过合盖防抖稳定窗口，或启动时已处于 closed 态

# 4. 合盖锁屏 —— 边沿触发动作（非声明式）
trigger_lock_on_lid_close   = want_awake
                              && state.LockOnLidClose
                              && !has_external_display
                              && edgeEventQualified  # 见 4.5.2 边沿 + 防抖 + 冷却规则
```

**正交隔离原则**：
- `policy_active` 与 `has_active_leases` 保持正交隔离：`run` 租约仅存内存，绝不修改 `state.json` 任何字段。
- 系统防睡（`disablesleep`）与显示睡眠（`displaysleep`）、锁屏（`SACLockScreenImmediate`）**互不阻塞**：即使 `displaysleep` 设置失败或锁屏失败，也不应撤销 `disablesleep 1`（防止意外睡眠中断正在进行的后台任务）；反之，一旦 `want_awake` 变为 `false`，必须同时撤销 `disablesleep` 与 `displaysleep` 覆写。

### 4.2 安全护栏细则

#### 1. 供电护栏（`--on ac`）
- 当 `state.On == "ac"`：
  - `power_source == "ac"` → 通过。
  - `power_source == "battery"` → 阻断，`reason = "on-battery"`。
  - `power_source == "unknown"` → 保守策略，视为不通过（阻断）。

#### 2. 低电量滞回护栏（`--on battery`）
- 仅在 `state.On == "battery"` 且 `power_source == "battery"` 时参与判断；接通 AC 电源时总是通过并清除 `low_battery_paused` 标志。
- 设暂停阈值为 `T_stop = state.MinBattery`（默认 `20`，范围 `5..95`），恢复阈值为 `T_resume = min(T_stop + 5, 100)`（默认 `25`）：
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

#### 5. 温度护栏（预留扩展点）
- MVP：`evalThermalGuardrail` 恒返回通过；`status --json` 中 `guardrails.thermal.supported = false`。
- v1.1 约定：读取 macOS 原生 Thermal Pressure 等级；达到 `heavy` 及以上时立即还原 `displaysleep` 并置 `disablesleep 0` 且锁定，**不自动恢复**（即使温度下降也保持关闭，需用户再次显式 `enable`）。

### 4.3 对账（Reconcile）与漂移自愈（`config-drift`）

**触发时机**：
1. daemon 启动完成并加载 `state.json` 后立即执行一次（若 FileVault 登录前用户家目录尚不可用，则先按安全默认运行，待目录可读后立即加载并再次 reconcile）。
2. 收到 CLI 变更请求（`enable`、`disable`、`config set`）后。
3. `run` 租约申请或释放（含 UDS EOF 断连）时。
4. `expires_at` 定时器触发时。
5. 系统电源/电量变化通知（macOS IOKit 电源事件回调）触发时。
6. 盒盖状态变化通知（`LidEventWatcher`）及合盖防抖定时器到期时。
7. 周期性巡检定时器（建议每 30 秒），用于兜底捕获外部手动执行 `pmset` 或系统更新造成的 `disablesleep` / `displaysleep` 漂移、以及外接显示器热插拔状态变化。

**漂移检测与自愈**：
- **系统睡眠（`disablesleep`）漂移**：
  - 每次 `Reconcile` 读取系统实际 `actualSleepDisabled = powerController.GetSleepDisabled()`：
  - 若 `want_awake == true && !actualSleepDisabled`：
    - 若此前 daemon 已处于生效态（非首次施加），标记 `drift_detected = true` 并记录 `last_drift_at = now`（归因 `config-drift`）。
    - 自动调用 `powerController.SetSleepDisabled(true)` 重新施加。
    - 若重施加成功，`actual.sleep_disabled` 恢复为 `true`，`effective.drift_detected` 保留提示（直到下次状态切换或显式 `disable`）；若重施加失败，`effective.awake = false` 且 `effective.reason = "config-drift"`。
  - 若 `want_awake == false && actualSleepDisabled`：
    - 调用 `powerController.SetSleepDisabled(false)` 恢复默认睡眠。
- **显示睡眠（`displaysleep`）漂移**：
  - 仅在 `want_display_sleep_override == true` 且已处于覆写态（`effective.display_sleep.managed == true`）时：检查当前 `pmset -g` 的 `displaysleep` 是否等于 `state.DisplaySleep`。若被外部修改（如用户或系统更新改写），标记 `effective.display_sleep.drift_detected = true` 并自动重新执行 `pmset -a displaysleep <N>`。
  - 在 `want_display_sleep_override == false` 时，若检测到 `display_sleep_override_active == true`（含上次 daemon 异常崩溃遗留），自动还原至保存的 `pre_override_display_sleep` 并清除覆写标记。
- **不变量**：在 `want_awake == false` 时，系统绝不应残留 `SleepDisabled == 1`，也不应残留由 `lid-awake` 施加的 `displaysleep` 覆写。

### 4.4 `effective.reason` 判定优先级

当无法满足防睡需求或存在异常时，按以下优先级返回唯一主因：

1. `daemon-stopped`（客户端无法连接 daemon）
2. `expired`（持久策略刚因定时到期且无活跃租约）
3. `on-battery`（存在防睡需求，`on == "ac"` 且当前电池供电）
4. `low-battery`（存在防睡需求，`on == "battery"` 且触发低电量暂停）
5. `config-drift`（存在防睡需求、护栏通过，但重施加 `disablesleep 1` 失败或检测到外部漂移）

---

### 4.5 合盖事件检测、熄屏与锁屏状态机与边界规则

#### 4.5.1 合盖事件检测（复用 `AppleClamshellState`）

- 复用现有 `SystemProbe` 对 `ioreg -r -k AppleClamshellState` 的解析（`Yes`/`True` → `closed`，`No`/`False` → `open`）。
- **低延迟事件监听**：
  - 仅靠 30 秒周期巡检会导致合盖后最长 30 秒才触发锁屏，安全与体验均不可接受。
  - Daemon 通过 `LidEventWatcher` 监听合盖事件：
    1. **主机制（macOS）**：使用 IOKit `IOServiceAddInterestNotification` 监听 `IOPMrootDomain` 状态变化（类似现有 `IOKitPowerWatcher` 的 cgo `CFRunLoop` 架构），合盖/开盖时实时发出信号触发 `Reconcile`。
    2. **兜底轻轮询**：仅在 `want_awake == true && (state.DisplaySleep > 0 || state.LockOnLidClose)` 时，启用 `1.5s` 短周期轻轮询检测 `AppleClamshellState` 变化（不激活保活或两项均关闭时不增加额外轮询开销），防止某些 macOS 版本上 IOKit 属性通知遗漏。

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
                    |     - display_sleep > 0: 施加 displaysleep|
                    |     - lock_on_lid_close && !in_cooldown: |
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
   - 施加：`pmset -a displaysleep <state.DisplaySleep>`（仅当 `want_display_sleep_override == true`）。
   - 还原：根据保存的 `pre_override_display_sleep`（`ac` / `battery`），相等时执行 `pmset -a displaysleep <v>`，不等时分别执行 `pmset -c displaysleep <ac>` 与 `pmset -b displaysleep <battery>`。
   - 整个过程**绝不修改 `disablesleep`**，两者各自独立检测与自愈。
2. **`display-sleep = 0` 边界**：
   - 当 `state.DisplaySleep == 0` 时，`want_display_sleep_override` 恒为 `false`。
   - `lid-awake` **完全不调用** `pmset ... displaysleep ...`，完整保留用户系统原有设置。
   - 若在已合盖覆写态下用户运行 `lid-awake config set display-sleep 0`，daemon 立即还原用户覆写前的 `displaysleep`，并将 `effective.display_sleep.state` 更新为 `"disabled"`。
   - 注意：`display-sleep = 0` 不影响 `lock-on-lid-close=on`（两者独立配置）；若此时 `lock-on-lid-close=on` 且主锁屏 `SACLockScreenImmediate` 失败，安全回退仍会调用 `pmset displaysleepnow` 以尽量满足锁屏诉求。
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
2. **主路径：`SACLockScreenImmediate`（经 `launchctl asuser`）**：
   - root daemon 执行：`launchctl asuser <console_uid> <installed-binary-path> __lock-screen`（超时 `3s`）。
   - `__lock-screen` 在目标用户 Aqua 会话中运行，使用 `dlopen("/System/Library/PrivateFrameworks/login.framework/Versions/Current/login", RTLD_LAZY)` 与 `dlsym(handle, "SACLockScreenImmediate")` 解析函数指针并调用 `void (*fn)(void)`。
   - 调用成功（进程退出码 `0`）：记录 `last_method = "sac"`、`last_outcome = "locked"`、`last_error = null`、`fallback_warning = null`。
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
    - 若 `state.DisplaySleep > 0`：立即施加 `pmset -a displaysleep <N>`。
    - 若 `state.LockOnLidClose == true` 且未在冷却期：触发一次合盖锁屏（保护离线带走时的桌面安全）。
- **外接屏探测失败（`external_display == null`）**：
  - 采用**安全优先（fail-safe）**策略，按「无外接显示器」处理，正常执行熄屏与锁屏。

#### 4.5.6 错误场景汇总表

| 错误场景 | 触发位置 | 预期行为 | 对 `disablesleep` 的影响 | 退出码 / 可观测性 |
|---|---|---|---|---|
| `display-sleep` 非整数或超出 `0..180` | CLI / IPC | 拒绝修改，保持原配置 | 无影响 | CLI 退出码 `2`，stderr 提示合法范围 `0..180` |
| `lock-on-lid-close` 非 `on`/`off` | CLI / IPC | 拒绝修改，保持原配置 | 无影响 | CLI 退出码 `2`，stderr 提示合法值 `on \| off` |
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
  1. 按**安全默认**（`enabled: false`，`on: "ac"`，`display_sleep: 1`，`lock_on_lid_close: true`，即默认不阻止睡眠）运行，并标记 `state_loaded = false`；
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
  "expires_at": null,
  "updated_at": "2026-12-20T12:00:00Z"
}
```

- **不落盘内容**：
  - `run` 活跃租约（随进程与连接消亡，不跨重启）。
  - `low_battery_paused` 运行态（重启后根据实时电量重新评估）。
  - 合盖防抖定时器与锁屏冷却运行态（重启后重新初始化）。
- **旧版 `state.json` 向后兼容（关键实现约束）**：
  - 既有 MVP 生成的 `state.json`（`schema_version: 1`）不含 `display_sleep` 与 `lock_on_lid_close` 字段。
  - 加载时必须区分「**JSON 键缺失**」与「**显式设置为 `0` / `false`**」（例如解码结构体中使用 `*int` / `*bool`）：
    - `display_sleep` 键缺失 → 自动回填默认值 **`1`**（不触发损坏备份）；显式为 `0` → 保持 `0`；超出 `0..180` → 视为字段非法。
    - `lock_on_lid_close` 键缺失 → 自动回填默认值 **`true`**（不触发损坏备份）；显式为 `false` → 保持 `false`。
- **缺失与损坏处理**：
  - 文件不存在：按默认值初始化内存态（`enabled: false`, `on: "ac"`, `min_battery: 20`, `display_sleep: 1`, `lock_on_lid_close: true`, `expires_at: null`）。
  - 文件 JSON 解析失败或字段非法：将损坏文件重命名备份（如 `state.json.corrupt.<timestamp>`），记录错误日志，安全降级为默认关闭态（`enabled: false`, `display_sleep: 1`, `lock_on_lid_close: true`），并置 `disablesleep 0` 及还原 `displaysleep`。

---

## 6. IPC 协议设计（JSON-over-UDS）

- **传输层**：Unix Domain Socket，路径 `/var/run/lid-awake.sock`。
- **消息帧格式**：单行 JSON（以 `\n` 结尾，NDJSON）。
- **单次请求-响应模式**：用于 `ping`、`enable`、`disable`、`status`、`config_get`、`config_set`：
  - 请求：`{"op": "<op>", "payload": {...}}`
  - 响应：`{"ok": true, "data": {...}}` 或 `{"ok": false, "code": "<error_code>", "message": "..."}`
  - **`config_set` 请求格式**：
    - 支持 `key` 为 `"min-battery"` | `"display-sleep"` | `"lock-on-lid-close"`。
    - `value` 统一支持字符串传输（如 `"20"`、`"1"`、`"0"`、`"on"`、`"off"`）；服务端对 `"min-battery"` / `"display-sleep"` 同时兼容 JSON 整数（向后兼容旧客户端），对 `"lock-on-lid-close"` 同时兼容 JSON 字符串 `"on"`/`"off"`。校验失败返回 `code: "invalid_argument"`。
    - 示例：
      ```json
      {"op": "config_set", "payload": {"key": "display-sleep", "value": "1"}}
      {"op": "config_set", "payload": {"key": "lock-on-lid-close", "value": "off"}}
      ```
  - **`config_get` / `config_set` 响应 `data`**：包含 `enabled`、`on`、`min_battery`、`resume_battery`、`display_sleep`、`lock_on_lid_close`、`expires_at`、`state_loaded`。
- **长连接租约模式**：用于 `run`（前台与 `--detach` 共用）：
  1. 客户端发送 `{"op": "acquire_lease", "payload": {"pid": 51020, "command": "rsync -av ./data remote:/backup", "detached": true}}`（前台模式 `detached: false`）。
  2. 服务端校验 `LOCAL_PEERCRED` 与 `LOCAL_PEERPID` 后创建内存租约并 reconcile，返回 `{"ok": true, "data": {"lease_id": "lease-2", "awake": true, "reason": null}}`。
  3. 子进程启动后（`--detach` 模式必发，前台模式可选），客户端在同一 UDS 连接上发送 `{"op": "update_lease", "payload": {"lease_id": "lease-2", "child_pid": 51024, "log_path": "/Users/alice/.lid-awake/logs/run-lease-2.log"}}`，更新内存租约元数据供 `status` 展示；服务端返回 `{"ok": true}`。
  4. 连接保持打开状态；客户端进程（或 `--detach` wrapper）在子进程退出后主动关闭连接，或异常崩溃/被 `SIGKILL` 时由内核关闭连接。
  5. 服务端阻塞读该连接，一旦收到 EOF 或读错误，立即注销该 `lease_id` 并触发 reconcile（不修改持久策略状态）。

---

## 7. 退出码与错误处理

### 7.1 退出码约定

| 退出码 | 含义 | 典型场景 |
|---|---|---|
| `0` | 成功 | 命令正常完成（含电池供电下 `enable` 成功记录策略但暂不生效、`run --detach` 后台拉起成功立即返回、`config set` 生效） |
| `1` | 运行时错误 | `pmset` 执行失败（含 `uninstall` 还原 `disablesleep` 或 `displaysleep` 失败）、文件 I/O 异常、daemon 内部错误、`run` 子进程启动或脱离失败、`upgrade` 暂未开放 |
| `2` | 参数或冲突错误 | 非法 `--on` 值、非法或 `<=0` 的 `--for`、`min-battery` 超出 `5..95`、`display-sleep` 非整数或超出 `0..180`、`lock-on-lid-close` 非 `on\|off`、`config set` 未知键、`run` 误带 `--on`/`--for`、`run` 缺少命令、传入已废弃别名（如 `--duration`/`--on-battery`） |
| `3` | 权限不足、daemon 未就绪或环境不支持 | 非 root 执行 `install`/`uninstall`、daemon 未安装或未运行（UDS 不可达）、非 macOS/Apple Silicon 平台 |
| 子进程退出码 / `128+sig` | 前台 `run` 透传 | 前台 `lid-awake run -- <cmd>` 成功启动子进程后，严格透传子进程退出码；子进程被信号终止返回 `128 + signal`（`--detach` 模式不等待子进程，启动成功后直接返回 `0`） |

### 7.2 可执行错误信息规范

所有错误输出至 `stderr`，必须指出原因并尽可能给出可直接复制执行的修复命令：
- 非 root 执行安装：`权限不足：安装后台服务需要管理员权限。请运行：sudo lid-awake install`
- daemon 未运行：`后台服务未运行（无法连接 /var/run/lid-awake.sock）。请先运行：sudo lid-awake install`
- `run` 误带 `--for`：`参数错误：run 不支持 --for 参数。定时保活请使用：lid-awake enable --for <duration>`
- `display-sleep` 越界：`参数错误：display-sleep 必须为 0..180 之间的整数（单位分钟，0 表示不主动熄灭）。例：lid-awake config set display-sleep 1`
- `lock-on-lid-close` 非法值：`参数错误：lock-on-lid-close 仅支持 on 或 off。例：lid-awake config set lock-on-lid-close on`
- `uninstall` 还原 `displaysleep` 失败：`恢复安装前显示睡眠设置失败：<err>。请手动执行：sudo pmset -c displaysleep <ac> && sudo pmset -b displaysleep <battery>`

---

## 8. 分发与版本管理

1. **MVP 主渠道（Homebrew Tap）**：
   - 提供自定义 Homebrew tap（如 `brew tap <owner>/tap && brew install lid-awake`）。
   - Formula 的 `caveats` 中明确提示用户执行 `sudo lid-awake install` 注册 LaunchDaemon，以及卸载前执行 `sudo lid-awake uninstall`。
2. **开发者构建**：支持 `go install`，供开发与本地源码验证。
3. **版本信息注入**：构建时通过 Go `-ldflags` 注入 `version`、`commit`、`buildDate`，由 `lid-awake version` 输出。
4. **自更新与独立包（远期）**：砍掉自更新（`upgrade` 提示暂未开放）；未来提供独立 GitHub/Gitea Release 二进制包时，需配套 Apple Developer ID 签名与 Notarization。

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

// LidEventWatcher emits notifications when AppleClamshellState changes.
type LidEventWatcher interface {
    Watch(ctx context.Context) <-chan struct{}
}
```

### 9.2 分层测试要求

1. **纯 Go 单元测试（Linux CI 必须全量通过）**：
   - **`Reconcile` 核心防睡状态机全矩阵测试**：
     - `enabled` × `on (ac/battery)` × `power_source (ac/battery)` × `active_leases (0/1/N)` × `expires_at (nil/未过期/已过期)`。
     - 低电量滞回边界：默认 20%/25% 下测试 `21% → 20% → 19%（停）→ 20%（仍停）→ 24%（仍停）→ 25%（恢复）`；自定义阈值 `min_battery = 95` 时验证恢复阈值封顶 `100%`；插电后立即解除低电量暂停。
     - 漂移检测与自愈：`want_awake=true` 且 mock `GetSleepDisabled()` 返回 `false` 时，验证自动重新调用 `SetSleepDisabled(true)` 并标记 `config-drift`。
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
   - **UDS 租约与 `--detach` 生命周期测试**：
     - 多客户端并发（含前台与 `--detach` 混跑）申请/释放；`acquire_lease` + `update_lease` 上报与 `status` 展示；UDS EOF 断连立即回收与状态重算（并还原 `displaysleep`）。
   - **`StateStore` 测试**：
     - 原子写入、属主（目标用户 `uid:gid`）与权限校验（目录 `0700` / 文件 `0600`）、缺失初始化、损坏 JSON 备份与安全降级、FileVault 登录前降级与恢复。
     - **旧版 `state.json` 向后兼容测试**：加载不含 `display_sleep` 与 `lock_on_lid_close` 的旧版 JSON，断言回填 `display_sleep=1` 与 `lock_on_lid_close=true`；加载显式包含 `"display_sleep": 0, "lock_on_lid_close": false` 的 JSON，断言保持 `0` 与 `false`。
   - **CLI 参数解析与输出测试**：
     - 退出码 `0/1/2/3`；`config set display-sleep`（`0` / `1` / `180` / `-1` / `181` / `abc`）与 `config set lock-on-lid-close`（`on` / `off` / `true` / `1`）；拒绝废弃别名；`run` 误带 `--for`/`--on` 返回 `2`；help 三句必含文案检查；`status --json` schema（含 `desired.display_sleep` / `desired.lock_on_lid_close` / `effective.display_sleep` / `effective.lock_on_lid_close` / `actual.display_sleep_minutes` / `actual.original_display_sleep` / `actual.external_display` / `actual.screen_lock_policy`）校验。
   - **`install` / `uninstall` 顺序与还原测试**：
     - `install` 快照 `pmset -g custom` 写入 `daemon.json.original_display_sleep`；重复 `install` 保留已有 `original_display_sleep` 不覆写。
     - `uninstall` 通过 mock 记录调用序列，断言顺序严格为：`SetSleepDisabled(false)` → `RestoreDisplaySleepProfile(original)` → `bootout` → 文件删除；测试 `SetSleepDisabled(false)` 失败时快速中止、测试 `RestoreDisplaySleepProfile` 失败返回退出码 `1` 并输出手动命令、测试缺少 `original_display_sleep` 时降级提示并完成卸载。

2. **解析器 Fixture 测试（Linux CI 可运行）**：
   - 在 `internal/sys/testdata/` 中保存真实 Apple Silicon macOS 输出样本并对解析函数做全覆盖单测：
     - `pmset -g`（`SleepDisabled 0/1`、缺失 `SleepDisabled`、含 `displaysleep 10` / `displaysleep 0` / 缺失 `displaysleep`）
     - `pmset -g custom`（`AC Power` 与 `Battery Power` 拥有不同 `displaysleep` 值、缺段、异常格式）
     - `pmset -g batt`（AC 充电中、AC 满电、电池放电中、异常格式）
     - `ioreg -r -k AppleClamshellState`（合盖 `Yes`、开盖 `No`、异常格式）
     - `sysadminctl -screenLock status`（真实 stderr 样本：`screenLock delay is immediate`、`screenLock delay is 5 seconds`、`screenLock delay is 60 seconds`、`screenLock is off`、空输出/未知格式）
     - `system_profiler SPDisplaysDataType -json`（仅内置 Liquid Retina 屏、内置屏 + 外接 4K 显示器、空/畸形 JSON）

3. **macOS 集成测试（`//go:build darwin && integration`）**：
   - 使用 build tag 隔离，在真实 Apple Silicon macOS 环境手动或专用 runner 执行：
     - `pmset -a disablesleep 1/0` 与 `pmset -a/-c/-b displaysleep` 实际读写与还原。
     - `dlopen("/System/Library/PrivateFrameworks/login.framework/Versions/Current/login")` + `dlsym("SACLockScreenImmediate")` 符号解析链路验证（验证框架可加载且符号非空；实际触发锁屏动作通过显式环境变量门控如 `LID_AWAKE_TEST_REAL_LOCK=1` 在人工验证时开启，避免无人值守 runner 意外锁死会话）。
     - `sysadminctl -screenLock status` 与 `system_profiler SPDisplaysDataType -json` 真实系统输出解析。
     - UDS `LOCAL_PEERCRED` 真实鉴权校验。
     - `run` 前台 `SIGHUP` 与 `--detach` 脱离控制终端集成测试。
     - LaunchDaemon `install` → `config set` / `enable` / `status` → `uninstall` 端到端闭环，验证卸载后 `SleepDisabled == 0`、`displaysleep` 恢复为安装前原值且无残留 plist / `daemon.json` / `state.json` / socket。

---

## 10. 演进路线（Post-MVP）

| 版本 | 计划项 | 说明 |
|---|---|---|
| **v1.1** | 温度护栏 | 接入 macOS 原生 Thermal Pressure（`Heavy` 及以上还原 `displaysleep` 并置 `disablesleep 0` 且不自动恢复），复用预留的状态机扩展点与 `status --json` 字段 |
| **v1.1** | `run` 租约级策略覆盖 | 允许单次任务显式覆盖全局供电/熄屏/锁屏条件，与持久策略独立求值 |
| **v2** | `reset` 命令 | 恢复全部默认配置并清理持久策略 |
| **v2** | 菜单栏 GUI | 作为同一 root LaunchDaemon 的非特权客户端，复用 JSON-over-UDS 协议 |
| **v2** | 独立 Release 与 `upgrade` | Apple Developer ID 签名 + Notarization，开放 `upgrade` 自更新 |
