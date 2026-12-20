# lid-awake 功能与架构规格说明书（SDD 基线）

- **状态**：实现前基线（MVP）
- **关联议题**：QEST-205 / QEST-209 / QEST-210
- **目标平台**：Apple Silicon MacBook（macOS）
- **实现语言**：Go（单二进制，先 CLI 后 GUI）

---

## 1. 概述与范围

### 1.1 项目目标

`lid-awake` 是一个纯软件工具，用于让 Apple Silicon MacBook 在**不连接外接显示器或假显示器转接头**的情况下，合上盒盖后不进入睡眠、保持系统持续运行（clamshell mode）。

项目面向个人日常使用，同时按可分发给外部用户的工程标准设计（安全默认值、清晰错误提示、免密日常操作、干净卸载）。

### 1.2 核心技术前提

1. **底层机制统一使用 `pmset -a disablesleep 1/0`**：
   - 在 Apple Silicon 上，合盖会触发硬件级 `AppleClamshellState` 强制睡眠。`caffeinate`（含 `-i` / `-s`）及公开 `IOPMAssertion` 仅能阻止空闲睡眠，**无法**阻止无外接显示器时的合盖睡眠。
   - 因此，`enable` 与 `run` 底层**均由 `pmset -a disablesleep` 驱动**，规格不承诺任何基于 `caffeinate` 的合盖防睡方案。
   - `enable` 与 `run` 拆分为两个命令的依据是**生命周期模型不同**（持久/定时策略 vs. 绑定子进程的临时租约），而非底层机制不同。
2. **热保护机制（预留至 v1.1）**：
   - 不采用摄氏度阈值或 `pmset -g therm`；v1.1 接入 macOS 原生热压力等级（Thermal Pressure），在 `Heavy` 及以上等级触发保护并置 `disablesleep 0`，且**不自动恢复**。

### 1.3 MVP 范围与不做项

**MVP 包含**：
- 核心命令：`enable`、`disable`、`run`、`status`、`config get`、`config set min-battery`、`install`、`uninstall`、`help`、`version`。
- 架构：单二进制双角色（root LaunchDaemon + 非特权 CLI，经 UDS 通信），运行期免密。
- 安全护栏：默认仅接电源生效；`--on battery` 下内置低电量滞回保护（默认 20% 停 / 25% 恢复，阈值可配）；`enable --for` 绝对到期时间；`run` 租约仅存内存不干扰持久策略、基于 UDS EOF 防崩溃残留，并支持 `--detach` 脱离终端后台运行（SSH 断开不丢失租约）。
- 分发：Homebrew tap 为主，`go install` 作为开发者构建方式。

**MVP 明确不做（Out of Scope）**：
- `reset` 命令（推迟至 v2）。
- `upgrade` 自更新实现（MVP 保留命令名，调用时明确提示「暂未开放」）。
- 登录时自动开启防睡（仅在用户曾显式 `enable` 且未过期时由 daemon 开机恢复）。
- 温度护栏实现（推迟至 v1.1；MVP 在状态机与 `status --json` 中预留扩展点，并在 `help` / `status` 中明确声明「不含温度保护」）。
- `run` 的租约级电源覆盖参数（推迟至 v1.1）。
- 菜单栏 GUI（后续复用同一 daemon 与 UDS 协议）。
- 独立签名的 release 二进制安装包（需 Apple Developer ID 签名与 Notarization，留待后续）。

---

## 2. 系统架构与安全模型

### 2.1 单二进制双角色

编译产出单个 Go 二进制 `lid-awake`，承担两个角色：

| 角色 | 运行身份 | 入口 | 职责 |
|---|---|---|---|
| **Daemon** | `root`（LaunchDaemon） | `lid-awake daemon` | 维护持久状态、管理活跃 `run` 租约、监听电源/电量变化与定时到期、执行状态机对账并调用 `pmset -a disablesleep 0/1` |
| **CLI 客户端** | 当前非特权用户 | `lid-awake <cmd>` | 解析参数、通过 UDS 与 daemon 通信、展示状态；执行 `run` 时在本地以当前用户身份拉起并管理子进程 |

```
+---------------------------+        JSON-over-UDS         +-------------------------------+
|  非特权 CLI (当前用户)      | <=========================>  |  lid-awake daemon (root)      |
|  - enable/disable/status  |   /var/run/lid-awake.sock    |  - LOCAL_PEERCRED UID 校验     |
|  - config get/set         |   (run 使用长连接维持租约)     |  - StateStore (state.json)    |
|  - run: 本地拉起子进程      |                              |  - Reconcile 状态机            |
+---------------------------+                              |  - PowerController (pmset)    |
            |                                              |  - SystemProbe (ioreg/pmset)  |
            v                                              +-------------------------------+
   子进程 (以当前用户身份运行)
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
2. **禁止提权执行任意命令**：daemon **绝不**接受或执行客户端发来的任意命令字符串。无论是前台 `lid-awake run -- <cmd>` 还是后台 `lid-awake run --detach -- <cmd>`，子进程均必须由非特权 CLI 进程（`--detach` 时为 CLI 经 double-fork + setsid 脱离终端后的后台 wrapper 进程）直接启动，完全继承当前用户的 UID、环境变量与工作目录。
3. **最小化 `sudo` 暴露**：仅 `install` 与 `uninstall` 需要一次 `sudo`。日常 `enable` / `disable` / `run` / `status` / `config` 全部免密执行，无需配置 `sudoers`。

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
lid-awake install
lid-awake uninstall
lid-awake help [cmd] / --help / -h
lid-awake version
lid-awake upgrade                  # 保留命令名，MVP 报「暂未开放」
```

> 内部命令：`lid-awake daemon`（仅供 LaunchDaemon 调用，不在面向用户的根 help 常用命令列表中突出推荐，或标注为内部服务入口）。

### 3.2 Help 约定

1. **发现入口**：`lid-awake`（无参数）与 `lid-awake help` 行为一致，输出工具简介与所有可用子命令列表（退出码 `0`）。
2. **子命令帮助等价**：`lid-awake help <cmd>` 与 `lid-awake <cmd> --help` 完全等价；`-h` 是 `--help` 的别名，适用于根命令及所有子命令。
3. **内容结构要求**：每个命令的 help 必须包含「**一行作用说明 + 至少一个典型使用示例**」。
4. **必须写死的三句提示**：以下三项核心语义必须在对应 help 文案中显式出现，不得省略：
   - `--for` 不传 = 一直生效直到 `disable`
   - `run` 不能带 `--for`（也不接受 `--on`）
   - 不含温度保护（MVP 不提供温度护栏）
5. **`--on battery` 语义防误读**：`enable --help` 必须明确写明 `battery` 表示「**插电和电池供电都生效**」（即「电池供电也生效」），避免用户误读为「仅电池生效、插电反而关闭」。

#### `lid-awake enable --help` 规范示例

```text
lid-awake enable [flags]

  合上盖子后不进入睡眠。默认只在接电源时生效，拔掉电源后暂时失效，
  接回电源后自动恢复。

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
  - run 不能带 --for 或 --on（误带返回退出码 2）；受当前全局供电/电量护栏约束。
  - 当前版本不含温度保护。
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
  - **不留旧别名**：MVP 不支持 `--duration`、`--on-battery`、`--min-battery`、`--allow-battery` 等别名，误传返回退出码 `2`。
- **重复调用行为**：覆盖现有持久策略（包括 `on` 与 `expires_at`）；保留 `min_battery` 配置不变。
- **电池供电时的行为**：
  - 若当前处于电池供电且策略为 `--on ac`，`enable` **仍然成功（退出码 `0`）**，持久策略写入 `enabled=true`。
  - daemon 评估护栏不通过，`SleepDisabled` 保持 `0`（暂不生效）。
  - CLI 输出明确提示「已开启策略，但当前电池供电暂不生效；接通电源后自动生效，或运行 `lid-awake enable --on battery`」。
- **依赖**：要求 daemon 已运行；若 daemon 未就绪返回退出码 `3`。

#### 3.3.2 `lid-awake disable`

- **作用**：关闭持久防睡策略，恢复默认合盖睡眠行为。
- **行为**：
  - 将持久状态 `enabled` 置为 `false`，清空 `expires_at`；**保留** `on` 与 `min_battery` 配置。
  - daemon 立即执行 reconcile：
    - 若当前无活跃 `run` 租约，立即执行 `pmset -a disablesleep 0`。
    - 若仍有活跃 `run` 租约，`disablesleep` 保持由租约驱动，CLI 明确提示「已关闭持久策略，但当前仍有 N 个 `run` 任务正在保活，任务结束后将恢复合盖睡眠」。
- **幂等性**：在已关闭状态下重复执行 `disable` 仍返回退出码 `0`，且确保无活跃租约时 `SleepDisabled == 0`。

#### 3.3.3 `lid-awake config get` 与 `lid-awake config set min-battery <pct>`

- **定位**：仅提供这两个子动作，直接读写 daemon 维护的 `state.json`（单一真相，不做独立配置文件，不做全量配置管理）。
- **`lid-awake config get`**：
  - 向 daemon 查询并展示当前持久策略配置：`enabled`、`on`、`min_battery`（及对应的恢复阈值 `min(min_battery+5, 100)`）、`expires_at`。
  - 退出码 `0`（daemon 未就绪返回 `3`）。
- **`lid-awake config set min-battery <pct>`**：
  - 仅支持 `min-battery` 键；未知配置键或参数数量不对返回退出码 `2`。
  - `<pct>` 必须为整数，允许范围 **`5..95`**（闭区间），默认值 `20`。非整数或越界返回退出码 `2`。
  - 仅更新持久化配置中的 `min_battery`，不改变 `enabled`、`on`、`expires_at` 及活跃 `run` 租约；写入后 daemon 执行 reconcile，按新阈值重新评估低电量护栏。

#### 3.3.4 `lid-awake run [--detach] -- <cmd> [args...]`

- **作用**：在子进程运行期间向 daemon 申请临时防睡租约（lease），子进程结束后自动释放。
- **与 `enable` 持久策略的隔离**：
  - `run`（无论前台还是 `--detach`）只向 daemon 申请一个**仅存内存、不落盘**的临时租约，**绝不修改** `enable` 写入的持久策略（`state.Enabled`、`state.On`、`state.ExpiresAt`、`state.MinBattery`）。
  - 在状态求值 `want_awake = (policy_active || has_active_leases) && guardrails_pass` 中，持久策略与 `run` 租约是独立的逻辑或关系。
  - 租约释放后，既有持久策略原样保留：未传 `--for` 的策略继续一直生效直到显式 `disable`；传了 `--for` 的策略继续按原 `expires_at` 生效直至到期。
  - `status` 同时展示持久策略状态与活跃租约数/详情。
- **参数校验**：
  - 在 `--` 之前仅接受 `--detach`（及 `-h` / `--help`）；**不接受** `--on`、`--for` 或任何其他业务 flag，误带返回退出码 `2` 并给出明确提示。
  - 必须提供 `--` 及至少一个可执行命令参数；缺少命令时返回退出码 `2`。
- **前台默认模式（未传 `--detach`）与 `SIGHUP` 语义**：
  1. CLI 与 daemon 建立 UDS 长连接，发送 `acquire_lease` 请求（附带客户端 PID、命令摘要、`detached: false`）。
  2. daemon 校验 peer 凭证后登记该 lease（仅存内存，不落盘），触发 reconcile，返回 `lease_acquired`（含 `lease_id` 及当前是否受护栏限制的状态信息；若当前因 `on-battery`/`low-battery` 暂未生效，CLI 向 stderr 打印一行非阻塞警告，仍继续执行子进程）。
  3. CLI 以当前用户身份启动 `<cmd> [args...]`，直连当前进程的 `stdin`/`stdout`/`stderr`。
  4. 信号处理：CLI 捕获 `SIGINT`、`SIGTERM` 并转发给子进程，等待子进程退出。**前台模式不忽略 `SIGHUP`**：当终端关闭或 SSH 会话注销时，前台 CLI 收到 `SIGHUP` 终止（并结束前台会话），UDS 连接随之断开（EOF），daemon 立即回收该 lease 并执行 reconcile；此时若无持久策略或其他活跃租约，合盖将恢复睡眠。需要跨 SSH 注销/断网保活的场景必须显式使用 `--detach`。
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
  - daemon 读到连接 EOF 后立即移除对应 lease 并执行 reconcile，若无其他生效策略或租约，立即置 `pmset -a disablesleep 0`。
- **并发**：支持同时运行多个 `lid-awake run`（前台与 `--detach` 可任意混跑），每个进程持有独立 UDS 连接与独立 lease；所有 lease 均释放且持久策略未生效时才恢复睡眠。
- **前置错误**：若 daemon 未就绪返回退出码 `3`（不启动子进程）；若 `<cmd>` 不存在、无法启动或日志目录创建失败，先释放 lease 再返回退出码 `1`。

#### 3.3.5 `lid-awake status [--json]`

- **作用**：展示当前合盖后是否会睡眠、期望态与系统实际态、护栏状态及活跃任务。
- **文本输出规范（默认）**：
  - **第一行必须直接回答**：`合盖后：不会睡眠` 或 `合盖后：会睡眠`。
  - 随后依次展示：
    - 原因与下一步（仅在策略/租约期望保活但当前会睡眠，或 daemon 未运行、发生漂移时展示；给出可直接复制的下一步命令）
    - 电源与电量（`AC 供电` / `电池供电`、电量百分比、盒盖开合状态）
    - 持久策略与生效条件（已开启/未开启、`--on ac` / `--on battery`、电量下限及滞回恢复值、剩余时长与到期时刻）
    - 活跃保活任务（`run` 租约数量及逐条明细：`lease_id`、前台/后台模式标记、PID、命令摘要；`--detach` 租约额外展示日志路径与 `kill <wrapper_pid>` 停止命令，无则显示 `无`）
    - 温度保护声明（固定行：`温度保护：不含（MVP 不提供）`）

##### 文本输出样例

**样例 A：已开启且生效中（带定时）**
```text
合盖后：不会睡眠（到期：2026-12-19 22:13，剩余 1 小时 47 分）
电源：AC 供电 · 电量 87% · 盒盖：打开
生效条件：仅接电源（--on ac）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 B：已开启但当前电池供电（暂不生效）**
```text
合盖后：会睡眠
原因：当前电池供电，策略为「仅接电源」（on-battery）
下一步：接上电源后自动生效，或运行 lid-awake enable --on battery
电源：电池供电 · 电量 68% · 盒盖：打开
生效条件：仅接电源（--on ac）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 C：`--on battery` 触发低电量保护**
```text
合盖后：会睡眠
原因：电量 18%，低于下限 20%（充回 25% 自动恢复）（low-battery）
下一步：接通电源充电后自动恢复
电源：电池供电 · 电量 18% · 盒盖：打开
生效条件：插电及电池供电（--on battery，下限 20% / 恢复 25%）
保活任务：无
温度保护：不含（MVP 不提供）
```

**样例 D：daemon 未运行**
```text
合盖后：会睡眠
原因：后台服务未运行（daemon-stopped）
下一步：运行 sudo lid-awake install 安装并启动服务
电源：AC 供电 · 电量 100% · 盒盖：打开
温度保护：不含（MVP 不提供）
```

**样例 E：持久策略与 `--detach` 后台任务并存**
```text
合盖后：不会睡眠（持久策略：已开启；活跃保活任务：1 个）
电源：AC 供电 · 电量 92% · 盒盖：打开
生效条件：仅接电源（--on ac，一直生效直到 disable）
保活任务（1 个）：
  - lease-2 [后台] PID 51024 (wrapper 51020) · rsync -av ./data remote:/backup
    日志：~/.lid-awake/logs/run-lease-2.log · 停止：kill 51020
温度保护：不含（MVP 不提供）
```

> 当 daemon 不可达时，`status` 仍应直接读取本机只读系统状态（`pmset -g`、`pmset -g batt`、`ioreg`），以 `daemon-stopped` 呈现，并返回退出码 `3`（或 `--json` 输出有效 JSON 后返回退出码 `3`，方便脚本判断服务不可用同时拿到诊断信息）。

##### JSON 输出规范（`lid-awake status --json`）

固定 schema，字段名使用 `snake_case`，禁止随意增删顶层键：

```json
{
  "schema_version": 1,
  "will_sleep_on_lid_close": false,
  "effective": {
    "awake": true,
    "reason": null,
    "drift_detected": false,
    "last_drift_at": null
  },
  "desired": {
    "enabled": true,
    "on": "ac",
    "min_battery": 20,
    "resume_battery": 25,
    "expires_at": "2026-12-19T14:13:00Z",
    "active_leases": [
      {
        "id": "lease-1",
        "pid": 48210,
        "child_pid": 48211,
        "command": "make -j8",
        "detached": false,
        "log_path": null,
        "started_at": "2026-12-19T12:10:00Z"
      },
      {
        "id": "lease-2",
        "pid": 51020,
        "child_pid": 51024,
        "command": "rsync -av ./data remote:/backup",
        "detached": true,
        "log_path": "/Users/alice/.lid-awake/logs/run-lease-2.log",
        "started_at": "2026-12-19T12:15:00Z"
      }
    ]
  },
  "actual": {
    "daemon_running": true,
    "state_loaded": true,
    "sleep_disabled": true,
    "power_source": "ac",
    "battery_percent": 87,
    "lid_state": "open",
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

- **`desired.active_leases[]` 字段说明**：
  - `id`：daemon 分配的唯一租约标识（如 `lease-1`）。
  - `pid`：持有 UDS 连接的 CLI 进程 PID（`--detach` 模式下为后台 wrapper PID，用于 `kill <pid>` 停止任务）。
  - `child_pid`：实际执行 `<cmd>` 的子进程 PID（子进程启动并上报前可为 `null`）。
  - `command`：命令摘要。
  - `detached`：布尔值，`true` 表示 `--detach` 后台模式，`false` 表示前台模式。
  - `log_path`：字符串或 `null`；`--detach` 模式下为日志绝对路径（默认 `~/.lid-awake/logs/run-<lease_id>.log`），前台模式为 `null`。
  - `started_at`：租约建立时间（RFC3339 UTC）。
- **`effective.reason` 枚举值**（生效且无异常时为 `null`；策略关闭且无租约且 daemon 正常时为 `null`）：
  - `"on-battery"`：策略为 `--on ac`，当前为电池供电，暂不生效。
  - `"low-battery"`：策略为 `--on battery`，当前触发低电量暂停（未达恢复阈值）。
  - `"expired"`：最近一次持久策略因 `--for` 到期已自动失效。
  - `"daemon-stopped"`：daemon 未运行或无法连接 UDS。
  - `"config-drift"`：系统 `SleepDisabled` 与期望态发生外部漂移（检测到时自动重施加；若重施加失败则持续标注）。
- **`actual.state_loaded`**：布尔值；当 FileVault 登录前用户家目录尚未可读、daemon 暂按安全默认运行时为 `false`（文本输出同时明确提示该状态），用户登录后加载 `~/.lid-awake/state.json` 并对齐 `pmset` 后变为 `true`。
- **`actual.power_source` 枚举**：`"ac"` | `"battery"` | `"unknown"`。
- **`actual.lid_state` 枚举**：`"open"` | `"closed"` | `"unknown"`。
- **`actual.thermal_pressure` 枚举（预留）**：`"nominal"` | `"moderate"` | `"heavy"` | `"trapping"` | `"sleeping"` | `"unknown"`。

#### 3.3.6 `lid-awake install` 与 `lid-awake uninstall`

- **权限要求**：均需管理员权限（`sudo`）执行。
- **`lid-awake install` 流程**：
  1. 校验运行平台为 macOS Apple Silicon（`runtime.GOOS == "darwin"` 且 `runtime.GOARCH == "arm64"`），不满足时返回退出码 `3` 并说明原因。
  2. **解析并传递用户家目录与 UID**：安装时由非特权 CLI 解析当前执行安装的管理员用户家目录、UID/GID，得到目标状态文件绝对路径 `~/.lid-awake/state.json`（若直接通过 `sudo lid-awake install` 调用，则由 `SUDO_UID` 经 passwd 解析原管理员用户，禁止解析为 root 家目录），并将该绝对路径与 UID/GID 交给 daemon，由 daemon 持久化到 root 私有引导配置中（供开机启动后定位状态文件）。若缺少提权权限，输出可执行提示（`请使用管理员权限运行：sudo lid-awake install`）并返回退出码 `3`。
  3. 确保 `~/.lid-awake` 目录存在，归该管理员用户所有（`uid:gid`），权限 `0700`。
  4. 确定当前可执行文件绝对路径，写入 `/Library/LaunchDaemons/com.lid-awake.daemon.plist`（权限 `0644`，属主 `root:wheel`）。
  5. 若服务已加载，先 `launchctl bootout system/com.lid-awake.daemon`（忽略未加载错误），再执行 `launchctl bootstrap system /Library/LaunchDaemons/com.lid-awake.daemon.plist`。
  6. 轮询等待 `/var/run/lid-awake.sock` 就绪并通过 `ping` 健康检查（超时如 5s 失败则返回退出码 `1` 并提示查看日志）。
  7. 安装默认处于 `enabled=false`（不自动开启防睡）。
- **`lid-awake uninstall` 流程（顺序强制写死，严禁颠倒）**：
  1. **强制执行 `pmset -a disablesleep 0`**，确保无论 daemon 状态如何，系统先恢复默认合盖睡眠。
  2. 执行 `launchctl bootout system/com.lid-awake.daemon` 停止并卸载后台服务（若未加载则继续）。
  3. 删除 `/Library/LaunchDaemons/com.lid-awake.daemon.plist`、`/var/run/lid-awake.sock`、daemon 的 root 私有引导配置，以及该管理员用户家目录下的 `~/.lid-awake/state.json`（及空目录 `~/.lid-awake`）。
  4. 输出卸载完成确认；若第 1 步 `pmset` 失败，必须向 stderr 报错并给出手动恢复命令 `sudo pmset -a disablesleep 0`，返回退出码 `1`。

#### 3.3.7 `lid-awake version` 与 `lid-awake upgrade`

- **`lid-awake version`**：输出版本号、Git Commit、构建日期及目标平台，例如：`lid-awake v0.1.0 (commit abc1234, built 2026-12-19, darwin/arm64)`，退出码 `0`。
- **`lid-awake upgrade`**：MVP 保留命令名，不执行任何网络请求或文件替换，输出「`upgrade` 暂未开放；如通过 Homebrew 安装，请使用 `brew upgrade lid-awake` 升级。」，返回退出码 `1`。

---

## 4. 状态机、安全护栏与对账机制

### 4.1 状态求值公式

Daemon 在每次 `Reconcile` 时，按纯函数逻辑计算期望的 `SleepDisabled` 状态：

```text
policy_active     = state.Enabled && (state.ExpiresAt == nil || now.Before(*state.ExpiresAt))
has_active_leases = len(activeLeases) > 0
demand_awake      = policy_active || has_active_leases
guardrails_pass   = evalPowerAndBatteryGuardrail(state, probe, runtimeFlags) && evalThermalGuardrail(probe)
want_awake        = demand_awake && guardrails_pass
```

**持久策略与临时租约的正交隔离**：
- `policy_active` 由 `enable` / `disable` 维护并持久化至 `~/.lid-awake/state.json`；`has_active_leases` 由 `run`（前台或 `--detach`）申请、**仅存 daemon 内存、不落盘**。
- 两者在 `want_awake = (policy_active || has_active_leases) && guardrails_pass` 中是独立的或关系：`run` 的申请与释放**绝不修改**持久策略字段（`state.Enabled`、`state.On`、`state.ExpiresAt`、`state.MinBattery`）。
- 当 `run` 租约释放后，持久策略原样保留：未传 `--for` 时继续一直生效到显式 `disable`；传了 `--for` 时继续按原 `expires_at` 生效直至到期。`status` 同时展示持久策略状态与活跃租约数。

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
- 该滞回区间避免电量在阈值边缘（如 19%↔20%）抖动导致频繁调用 `pmset`。

#### 3. 定时过期（`--for`）
- 持久化绝对时间 `expires_at`。
- 当 `now >= expires_at` 时：
  - `policy_active` 变为 `false`；
  - daemon 将持久状态 `enabled` 置为 `false`、`expires_at` 置为 `null` 并落盘，同时在内存中记录 `last_expired_at`（供 `status` 在无新操作前展示 `reason = "expired"`，一旦用户重新 `enable` 或 `disable` 即清除）。
- 设备重启后，若 `expires_at` 已过期，daemon 启动首次 `Reconcile` 即自动失效并置 `disablesleep 0`。

#### 4. 开盖行为
- 盒盖打开或合上**不改变** `want_awake` 判定。
- 开盖时保持当前策略与 `disablesleep` 状态，仅在 `status` 中如实展示 `lid_state`（`open` / `closed` / `unknown`）。

#### 5. 温度护栏（预留扩展点）
- MVP：`evalThermalGuardrail` 恒返回通过；`status --json` 中 `guardrails.thermal.supported = false`。
- v1.1 约定：读取 macOS 原生 Thermal Pressure 等级；达到 `heavy` 及以上时立即置 `disablesleep 0` 并锁定，**不自动恢复**（即使温度下降也保持关闭，需用户再次显式 `enable`）。

### 4.3 对账（Reconcile）与漂移自愈（`config-drift`）

**触发时机**：
1. daemon 启动完成并加载 `state.json` 后立即执行一次（若 FileVault 登录前用户家目录尚不可用，则先按安全默认运行，待目录可读后立即加载并再次 reconcile）。
2. 收到 CLI 变更请求（`enable`、`disable`、`config set`）后。
3. `run` 租约申请或释放（含 UDS EOF 断连）时。
4. `expires_at` 定时器触发时。
5. 系统电源/电量变化通知（macOS IOKit 电源事件回调）触发时。
6. 周期性巡检定时器（建议每 30 秒），用于兜底捕获外部手动执行 `pmset` 或系统更新造成的漂移。

**漂移检测与自愈**：
- 每次 `Reconcile` 读取系统实际 `actualSleepDisabled = powerController.GetSleepDisabled()`：
  - 若 `want_awake == true && !actualSleepDisabled`：
    - 若此前 daemon 已处于生效态（非首次施加），标记 `drift_detected = true` 并记录 `last_drift_at = now`（归因 `config-drift`）。
    - 自动调用 `powerController.SetSleepDisabled(true)` 重新施加。
    - 若重施加成功，`actual.sleep_disabled` 恢复为 `true`，`effective.drift_detected` 保留提示（直到下次状态切换或显式 `disable`）；若重施加失败，`effective.awake = false` 且 `effective.reason = "config-drift"`。
  - 若 `want_awake == false && actualSleepDisabled`：
    - 调用 `powerController.SetSleepDisabled(false)` 恢复默认睡眠。
- **不变量**：在 `want_awake == false` 时，系统绝不应残留 `SleepDisabled == 1`。

### 4.4 `effective.reason` 判定优先级

当无法满足防睡需求或存在异常时，按以下优先级返回唯一主因：

1. `daemon-stopped`（客户端无法连接 daemon）
2. `expired`（持久策略刚因定时到期且无活跃租约）
3. `on-battery`（存在防睡需求，`on == "ac"` 且当前电池供电）
4. `low-battery`（存在防睡需求，`on == "battery"` 且触发低电量暂停）
5. `config-drift`（存在防睡需求、护栏通过，但重施加 `disablesleep 1` 失败或检测到外部漂移）

---

## 5. 状态持久化

### 5.1 存储路径与权限

- **路径**：`~/.lid-awake/state.json`（其中 `~` 为执行 `install` 的管理员用户的家目录，例如 `/Users/<admin>/.lid-awake/state.json`）。
  - **不是** root 家目录（`/var/root/`），也**不是** `/Library/Application Support/`。
- **属主与权限**：
  - 目录 `~/.lid-awake`：归该管理员用户所有（`uid:gid`），权限 `0700`。
  - 文件 `~/.lid-awake/state.json`：归该管理员用户所有（`uid:gid`），权限 `0600`。
- **设计理由与实现约束**：
  - 文件归该管理员用户所有，用户可直接编辑和备份；root daemon 具备系统级读写权限。
  - **路径发现机制**：`install` 时由非特权 CLI 解析当前管理员用户的 home，将 `state.json` 绝对路径与该用户 UID/GID 交给 daemon；daemon 将其记录在 root 私有引导配置中（如 `/var/db/lid-awake/daemon.json`，属主 `root:wheel`，权限 `0600`），供开机启动后读取，不依赖 `$HOME`。
  - **FileVault 登录前降级与恢复**：在开启 FileVault 的 Mac 上，开机后用户登录前该用户的家目录可能尚未解锁/不可读。此时 daemon 不应崩溃，而应：
    1. 按**安全默认**（`enabled: false`，`on: "ac"`，即仅接电源、默认不阻止睡眠）运行，并标记 `state_loaded = false`；
    2. 在用户登录后（通过登录/目录可读性检测或周期性巡检发现家目录就绪）立即读取 `~/.lid-awake/state.json`、置 `state_loaded = true`，并触发一次 `Reconcile` 对齐 `pmset`；
    3. `status`（文本与 `--json` 的 `actual.state_loaded`）必须能清晰说明「用户目录尚未就绪，暂按安全默认运行，登录后自动加载对齐」这一状态。

### 5.2 原子写入协议

每次更新 `state.json` 必须遵循以下顺序，防止断电或崩溃导致半写损坏，并确保属主与权限始终归属于该管理员用户：
1. 在同目录 `~/.lid-awake/` 下创建临时文件（如 `state.json.tmp.<rand>`）。
2. 写入格式化后的 JSON 内容。
3. 显式设置临时文件属主为记录的管理员用户 `uid:gid`、权限为 `0600`（避免 root daemon 写入后将文件属主变成 `root` 导致用户无法编辑）。
4. 对临时文件执行 `fsync()`。
5. 关闭文件描述符后，执行 `os.Rename(tmpPath, statePath)` 原子替换。
6. 对父目录执行 `fsync()`（尽力而为）。

### 5.3 文件 Schema

```json
{
  "schema_version": 1,
  "enabled": false,
  "on": "ac",
  "min_battery": 20,
  "expires_at": null,
  "updated_at": "2026-12-19T12:00:00Z"
}
```

- **不落盘内容**：
  - `run` 活跃租约（随进程与连接消亡，不跨重启）。
  - `low_battery_paused` 运行态（重启后根据实时电量重新评估）。
- **缺失与损坏处理**：
  - 文件不存在：按默认值初始化内存态（`enabled: false`, `on: "ac"`, `min_battery: 20`, `expires_at: null`）。
  - 文件 JSON 解析失败或字段非法：将损坏文件重命名备份（如 `state.json.corrupt.<timestamp>`），记录错误日志，安全降级为默认关闭态（`enabled: false`），并置 `disablesleep 0`。

---

## 6. IPC 协议设计（JSON-over-UDS）

- **传输层**：Unix Domain Socket，路径 `/var/run/lid-awake.sock`。
- **消息帧格式**：单行 JSON（以 `\n` 结尾，NDJSON）。
- **单次请求-响应模式**：用于 `ping`、`enable`、`disable`、`status`、`config_get`、`config_set`：
  - 请求：`{"op": "<op>", "payload": {...}}`
  - 响应：`{"ok": true, "data": {...}}` 或 `{"ok": false, "code": "<error_code>", "message": "..."}`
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
| `0` | 成功 | 命令正常完成（含电池供电下 `enable` 成功记录策略但暂不生效，以及 `run --detach` 后台拉起成功立即返回） |
| `1` | 运行时错误 | `pmset` 执行失败、文件 I/O 异常、daemon 内部错误、`run` 子进程启动或脱离失败、`upgrade` 暂未开放 |
| `2` | 参数或冲突错误 | 非法 `--on` 值、非法或 `<=0` 的 `--for`、`min-battery` 超出 `5..95`、`run` 误带 `--on`/`--for`、`run` 缺少命令、传入已废弃别名（如 `--duration`/`--on-battery`） |
| `3` | 权限不足、daemon 未就绪或环境不支持 | 非 root 执行 `install`/`uninstall`、daemon 未安装或未运行（UDS 不可达）、非 macOS/Apple Silicon 平台 |
| 子进程退出码 / `128+sig` | 前台 `run` 透传 | 前台 `lid-awake run -- <cmd>` 成功启动子进程后，严格透传子进程退出码；子进程被信号终止返回 `128 + signal`（`--detach` 模式不等待子进程，启动成功后直接返回 `0`） |

### 7.2 可执行错误信息规范

所有错误输出至 `stderr`，必须指出原因并尽可能给出可直接复制执行的修复命令：
- 非 root 执行安装：`权限不足：安装后台服务需要管理员权限。请运行：sudo lid-awake install`
- daemon 未运行：`后台服务未运行（无法连接 /var/run/lid-awake.sock）。请先运行：sudo lid-awake install`
- `run` 误带 `--for`：`参数错误：run 不支持 --for 参数。定时保活请使用：lid-awake enable --for <duration>`

---

## 8. 分发与版本管理

1. **MVP 主渠道（Homebrew Tap）**：
   - 提供自定义 Homebrew tap（如 `brew tap <owner>/tap && brew install lid-awake`）。
   - Formula 的 `caveats` 中明确提示用户执行 `sudo lid-awake install` 注册 LaunchDaemon，以及卸载前执行 `sudo lid-awake uninstall`。
2. **开发者构建**：支持 `go install`，供开发与本地源码验证。
3. **版本信息注入**：构建时通过 Go `-ldflags` 注入 `version`、`commit`、`buildDate`，由 `lid-awake version` 输出。
4. **自更新与独立包（远期）**：MVP 砍掉自更新（`upgrade` 提示暂未开放）；未来提供独立 GitHub/Gitea Release 二进制包时，需配套 Apple Developer ID 签名与 Notarization。

---

## 9. 测试策略与接口抽象

### 9.1 依赖注入接口

为保证核心逻辑与 macOS 系统调用解耦，所有系统交互抽象为接口：

```go
type PowerController interface {
    GetSleepDisabled(ctx context.Context) (bool, error)
    SetSleepDisabled(ctx context.Context, disabled bool) error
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

type ProcessRunner interface {
    Run(ctx context.Context, name string, args []string) (exitCode int, err error)
}
```

### 9.2 分层测试要求

1. **纯 Go 单元测试（Linux CI 必须全量通过）**：
   - `Reconcile` 状态机全矩阵测试：
     - `enabled` × `on (ac/battery)` × `power_source (ac/battery)` × `active_leases (0/1/N)` × `expires_at (nil/未过期/已过期)`。
     - 低电量滞回边界：默认 20%/25% 下测试 `21% → 20% → 19%（停）→ 20%（仍停）→ 24%（仍停）→ 25%（恢复）`；自定义阈值 `min_battery = 95` 时验证恢复阈值封顶 `100%`；插电后立即解除低电量暂停。
     - 漂移检测与自愈：`want_awake=true` 且 mock `GetSleepDisabled()` 返回 `false` 时，验证自动重新调用 `SetSleepDisabled(true)` 并标记 `config-drift`。
     - `run` 不干扰持久策略测试：在已 `enable`（无 `--for` 与带 `--for` 两种场景）状态下申请并释放一个或多个 `run` 租约，断言 `state.json` 的 `enabled` / `on` / `expires_at` / `min_battery` 均未被修改，且租约释放后持久策略仍按原状态生效。
   - UDS 租约与 `--detach` 生命周期测试：
     - 多客户端并发（含前台与 `--detach` 混跑）申请/释放，验证各自持有独立 lease；
     - `acquire_lease` + `update_lease` 上报 `detached`、`child_pid`、`log_path`，验证 `status` 文本与 `--json` 正确展示 detached lease；
     - 模拟客户端或 `--detach` wrapper 强行断连（UDS EOF），验证租约立即回收与状态重算。
   - `StateStore` 测试：原子写入、属主（目标用户 `uid:gid`）与权限校验（目录 `0700` / 文件 `0600`）、缺失初始化、损坏 JSON 备份与安全降级，以及 FileVault 场景模拟（用户目录暂不可读时按安全默认运行且 `state_loaded=false`，目录恢复可读后加载 `state.json` 并对齐 `pmset`）。
   - CLI 参数解析与输出测试：退出码 `0/1/2/3`、拒绝 `--duration`/`--on-battery`、`run`（含 `run --detach`）误带 `--for`/`--on` 返回 `2`、help 三句必含文案检查、`status --json` schema（含 `active_leases[].detached` / `child_pid` / `log_path`）校验。
   - `uninstall` 顺序断言测试：通过 mock 记录调用序列，断言 `SetSleepDisabled(false)` 严格先于 `bootout` 与文件删除。
2. **解析器 Fixture 测试（Linux CI 可运行）**：
   - 在 `testdata/` 中保存真实 Apple Silicon macOS 的 `pmset -g`、`pmset -g batt`、`ioreg -r -k AppleClamshellState` 输出样本（覆盖 AC、电池、充电中、合盖、开盖、异常格式等场景），对解析函数做全覆盖单测。
3. **macOS 集成测试（`//go:build darwin && integration`）**：
   - 使用 build tag 隔离，在真实 Apple Silicon macOS 环境手动或专用 runner 执行：
     - `pmset -a disablesleep 1/0` 实际读写与还原。
     - UDS `LOCAL_PEERCRED` 真实鉴权校验。
     - `run` 前台 `SIGHUP` 与 `--detach` 脱离控制终端集成测试：验证前台模式收到 `SIGHUP` 终止后 UDS EOF 触发租约回收；验证 `run --detach` 经 double-fork + setsid 脱离控制终端后，发送 `SIGHUP`/关闭控制终端不中断子进程与租约、输出正常写入 `~/.lid-awake/logs/run-<lease_id>.log`、`status` 可见该 detached 租约，且 `kill <wrapper_pid>` 后子进程退出、租约立即回收。
     - LaunchDaemon `install` → `enable` / `run` / `status` → `uninstall` 端到端闭环，验证卸载后 `SleepDisabled == 0` 且无残留 plist / state.json / socket。

---

## 10. 演进路线（Post-MVP）

| 版本 | 计划项 | 说明 |
|---|---|---|
| **v1.1** | 温度护栏 | 接入 macOS 原生 Thermal Pressure（`Heavy` 及以上置 `disablesleep 0` 且不自动恢复），复用 MVP 预留的状态机扩展点与 `status --json` 字段 |
| **v1.1** | `run` 租约级电源覆盖 | 允许单次任务显式覆盖全局供电条件，与持久策略独立求值 |
| **v2** | `reset` 命令 | 恢复全部默认配置并清理持久策略 |
| **v2** | 菜单栏 GUI | 作为同一 root LaunchDaemon 的非特权客户端，复用 JSON-over-UDS 协议 |
| **v2** | 独立 Release 与 `upgrade` | Apple Developer ID 签名 + Notarization，开放 `upgrade` 自更新 |
