# lid-awake

让 **Apple Silicon MacBook** 在不接外接显示器或假显示器转接头的情况下，合上盒盖后不进入睡眠、保持系统持续运行（clamshell mode）的 Go CLI 工具；合盖保活期间默认自动熄屏并锁屏，兼顾后台任务运行与桌面隐私安全。

- **仅支持平台**：Apple Silicon macOS（`darwin/arm64`）
- **单二进制双角色**：一次 `sudo lid-awake install` 注册后台服务，日常操作全部免 `sudo`
- **完整规格文档**：[docs/spec.md](docs/spec.md)

> [!WARNING]
> **安装前请务必先阅读「[系统设置改动与无法自动恢复警示](#系统设置改动与无法自动恢复警示)」**：本工具会通过 `pmset` 修改**整机级**睡眠与显示睡眠设置，建议安装前先运行 `pmset -g custom` 记录原始配置，并了解异常情况下的手动恢复命令。

---

## 目录

- [下载与安装](#下载与安装)
  - [前置条件](#前置条件)
  - [方式一：从 GitHub Release 下载（推荐）](#方式一从-github-release-下载推荐)
  - [签名与 Gatekeeper 说明](#签名与-gatekeeper-说明)
  - [安装后台服务](#安装后台服务)
  - [自更新与版本回退](#自更新与版本回退)
  - [方式二：开发者源码构建](#方式二开发者源码构建)
- [系统设置改动与无法自动恢复警示](#系统设置改动与无法自动恢复警示)
  - [会修改的系统设置](#会修改的系统设置)
  - [自动备份与卸载还原机制](#自动备份与卸载还原机制)
  - [可能备份失败或无法自动还原的情形](#可能备份失败或无法自动还原的情形)
  - [手动恢复命令](#手动恢复命令)
  - [合盖锁屏行为说明](#合盖锁屏行为说明)
  - [卸载与清理范围](#卸载与清理范围)
- [日常用法](#日常用法)
  - [开启与关闭持久防睡](#开启与关闭持久防睡)
  - [临时任务保活](#临时任务保活)
  - [租约管理](#租约管理)
  - [查看状态与修改配置](#查看状态与修改配置)
  - [退出码说明](#退出码说明)
- [安全护栏与当前限制](#安全护栏与当前限制)
- [测试](#测试)
- [License](#license)

---

## 下载与安装

### 前置条件

本工具**仅支持 Apple Silicon MacBook（`darwin/arm64`）**，不支持 Intel 芯片 Mac、Linux 或 Windows。

安装前可用以下命令确认芯片架构：

```bash
uname -m
# 输出 arm64 表示 Apple Silicon（支持）
# 输出 x86_64 表示 Intel（不支持）
```

也可以点击屏幕左上角 **苹果图标 → 关于本机**，确认「芯片」为 Apple M 系列。

> [!TIP]
> **安装前建议先备份你当前的电源配置**，方便日后核对或手动回退：
> ```bash
> pmset -g custom
> ```
> 请记下 `AC Power` 和 `Battery Power` 下的 `displaysleep` 数值。

### 方式一：从 GitHub Release 下载（推荐）

前往 [GitHub Releases](https://github.com/fimreal/lid-awake/releases)（选择目标 Release，示例使用 `v0.1.2`），下载同一版本的两个资产文件到同一个目录：

- 压缩包：`lid-awake_<tag>_darwin_arm64.tar.gz`（例如 `lid-awake_v0.1.2_darwin_arm64.tar.gz`）
- 校验文件：`SHA256SUMS`

然后执行校验、解压、赋权并安装到 `PATH`（以 `v0.1.2` 为例）：

```bash
# 1. 下载压缩包与 SHA256SUMS（也可直接在浏览器下载到当前目录）
TAG="v0.1.2"
curl -fLO "https://github.com/fimreal/lid-awake/releases/download/${TAG}/lid-awake_${TAG}_darwin_arm64.tar.gz"
curl -fLO "https://github.com/fimreal/lid-awake/releases/download/${TAG}/SHA256SUMS"

# 2. 校验 SHA-256（务必确认输出 OK 再继续）
shasum -a 256 -c SHA256SUMS

# 3. 解压到独立目录（压缩包内直接包含 lid-awake、README.md、LICENSE）
mkdir -p lid-awake-release
tar -xzf "lid-awake_${TAG}_darwin_arm64.tar.gz" -C lid-awake-release
cd lid-awake-release

# 4. 赋予可执行权限
chmod +x ./lid-awake

# 5. 若通过浏览器下载被附加了隔离属性，先解除 Gatekeeper 拦截（见下方签名说明）
xattr -d com.apple.quarantine ./lid-awake 2>/dev/null || true

# 6. 安装到 PATH（以 /usr/local/bin 为例）
sudo mkdir -p /usr/local/bin
sudo mv ./lid-awake /usr/local/bin/lid-awake

# 7. 验证安装
lid-awake version
```

### 签名与 Gatekeeper 说明

> [!IMPORTANT]
> **未做 Apple Developer ID 签名与公证（Notarization）**：
> 当前 GitHub Release 产物采用交叉编译构建，仅由 Go 链接器写入 **ad-hoc 签名**。通过浏览器下载后首次运行会被 macOS Gatekeeper 拦截（提示「无法验证开发者」或「来自身份不明的开发者」）。

解除拦截的两种方法：

1. **终端命令（推荐）**：
   ```bash
   xattr -d com.apple.quarantine ./lid-awake
   # 若已移动到 /usr/local/bin，请执行：
   # sudo xattr -d com.apple.quarantine /usr/local/bin/lid-awake
   ```
2. **图形界面**：在 Finder 中找到 `lid-awake` 二进制文件，**右键（或按住 Control 点击）→ 打开**，在弹窗中再次确认「打开」（或在「系统设置 → 隐私与安全性」中点击「仍要打开」）。

**风险提示**：移除 `com.apple.quarantine` 会跳过 Gatekeeper 的首次来源校验。请务必仅从官方发布页 `https://github.com/fimreal/lid-awake/releases` 下载，并在解除隔离前完成 `shasum -a 256 -c SHA256SUMS` 校验。

### 安装后台服务

将二进制放到 `PATH` 后，执行一次安装以注册后台服务：

```bash
sudo lid-awake install
```

执行说明：
- 会安装并启动 root LaunchDaemon：`/Library/LaunchDaemons/com.lid-awake.daemon.plist`（服务标签 `com.lid-awake.daemon`，通信 socket `/var/run/lid-awake.sock`，服务日志 `/var/log/lid-awake.log`）。
- 会将安装前系统 `displaysleep` 快照与管理员用户路径写入 `/var/db/lid-awake/daemon.json`，并在当前管理员家目录创建 `~/.lid-awake/`（权限 `0700`）用于存放 `state.json`（权限 `0600`）。请**在普通管理员账户下使用 `sudo`** 执行，不要切换到 root 会话直接运行（禁止使用 root 家目录）。
- 安装后默认处于**关闭状态（`enabled=false`）**，不会自动阻止合盖睡眠；默认配置为 `min-battery=20`、`display-sleep=1` 分钟、`lock-on-lid-close=on`。
- 安装完成后，日常所有命令（`enable`、`disable`、`run`、`lease`、`status`、`config`）均**免 `sudo`** 运行，无需修改 `sudoers`。

### 自更新与版本回退

`lid-awake` 内置对接 GitHub Release 的自更新命令（`update` 为 `upgrade` 的别名）：

```bash
# 升级到最新稳定 Release
lid-awake upgrade
# 或使用别名
lid-awake update

# 升级或降级回退到指定版本
lid-awake upgrade v0.1.2
```

说明：
- 若二进制安装在 `/usr/local/bin` 等需要管理员权限的目录，请使用 `sudo lid-awake upgrade [tag]`。
- 自更新会自动校验 `SHA256SUMS`，并在目标同目录保留同名 `.bak` 旧版本备份。例如安装在 `/usr/local/bin/lid-awake` 时，回滚命令为 `sudo mv /usr/local/bin/lid-awake.bak /usr/local/bin/lid-awake`（若安装路径不同，请替换为实际路径），**不会修改** `~/.lid-awake` 下的配置与状态。
- 遇到 GitHub API 匿名限流（60 次/小时）时，可设置 `GITHUB_TOKEN` 环境变量后重试。
- 自更新**不会自动执行 `sudo lid-awake install` 或重启后台服务**。若升级时 daemon 正在运行，请在升级后手动重启服务以加载新版本：
  ```bash
  sudo launchctl kickstart -k system/com.lid-awake.daemon
  # 或重新执行：
  sudo lid-awake install
  ```
- 如通过 Homebrew 安装，`lid-awake upgrade` 会主动拒绝覆写，请使用 `brew upgrade lid-awake`。

### 方式二：开发者源码构建

需安装 Go 1.24 及以上版本（详见 `go.mod`）：

```bash
# 在仓库根目录编译（产出 ./bin/lid-awake，并注入版本与 commit 信息）
make build

# 或直接安装到 $GOPATH/bin
go install ./cmd/lid-awake
```

---

## 系统设置改动与无法自动恢复警示

> [!CAUTION]
> **请务必知晓**：`lid-awake` 修改的是 **macOS 系统级 `pmset` 电源配置**，生效期间影响整台电脑的合盖睡眠与息屏计时，而不仅限于本工具自身。部分异常场景下设置可能无法自动还原，请先保存原始配置并熟知下方手动恢复命令。

### 会修改的系统设置

| 系统设置 | 执行命令 | 修改时机 | 影响范围 |
|---|---|---|---|
| **禁用/恢复系统睡眠** | `pmset -a disablesleep 1` / `0` | 持久策略生效或存在活跃 `run` 租约且通过安全护栏时置 `1`；停用、到期、租约结束或触发护栏时置 `0` | **整机**（所有供电模式） |
| **显示睡眠计时器** | `pmset -a displaysleep <分钟>` | 处于防睡生效态、**合盖且无外接显示器**、且有效 `display-sleep > 0`（默认 `1` 分钟）时覆写；开盖、停用、接入外接屏或设为 `0` 时还原 | **整机**（AC 与电池） |

> 为什么不用 `caffeinate`？在 Apple Silicon MacBook 上，合盖会触发硬件级强制睡眠，`caffeinate` 与公开 `IOPMAssertion` 仅能阻止空闲睡眠，无法阻止无外接显示器时的合盖睡眠，因此底层必须使用 `pmset -a disablesleep`。

### 自动备份与卸载还原机制

1. **安装时快照**：`sudo lid-awake install` 会调用 `pmset -g custom`，分别读取 `AC Power` 与 `Battery Power` 下的 `displaysleep`（若某一项缺失则回退取 `pmset -g`），保存到 `/var/db/lid-awake/daemon.json` 的 `original_display_sleep` 字段。重复执行 `install` 时会保留已有快照，不会在覆写生效期间把覆写值误存为原值。
2. **运行期防污染快照**：daemon 每次在合盖后覆写 `displaysleep` 前，会先将覆写前的实时 AC/Battery 值记录到 `daemon.json`（`display_sleep_override_active` 与 `pre_override_display_sleep`），避免 daemon 崩溃重启后误采样被覆写的值。
3. **卸载时严格顺序还原**：`sudo lid-awake uninstall` 按以下固定顺序执行：
   1. 通知运行中的 daemon 暂停系统写入；
   2. **强制执行 `pmset -a disablesleep 0`**（若失败立即中止卸载并报错）；
   3. **按 `original_display_sleep` 还原安装前 `displaysleep`**（若失败中止并打印手动恢复命令）；
   4. `launchctl bootout system/com.lid-awake.daemon` 停止服务，并在服务退出后再次核验 `disablesleep` 与 `displaysleep`；
   5. 清理后台服务文件与状态文件。

### 可能备份失败或无法自动还原的情形

以下情形可能导致原始 `displaysleep` 未能备份，或系统设置残留为被修改后的值：

1. **安装时读取原 `displaysleep` 失败**：
   - 若 `sudo lid-awake install` 时读取系统 `displaysleep` 失败，安装会输出警告并继续，但 `daemon.json` 中的 `original_display_sleep` 为 `null`。
   - 卸载时检测到快照为 `null` 时，程序**不会盲目覆盖**你的 `displaysleep`（仅跳过并提示），你需要按需手动设置回自己想要的分钟数。
2. **后台服务异常退出、被强制结束或系统异常断电**：
   - 若 daemon 在防睡生效或合盖覆写期间被强制终止（如 `kill -9`）、异常崩溃未重启，或运行中 `pmset` 调用失败，系统可能残留 `SleepDisabled = 1`（合盖永不睡眠）或 `displaysleep` 停留在被覆写的较短分钟数（例如 `1` 分钟）。
3. **卸载过程中 `pmset` 或 `launchctl` 失败**：
   - 卸载会在失败处中止并给出具体错误及手动恢复命令；在手动恢复前系统可能仍保持修改后的值。
4. **安装后用户自行调整过 `displaysleep`**：
   - 若安装后你手动修改过系统显示睡眠时长，`uninstall` 会还原为**安装前快照**的值（若快照存在），卸载后请按需重新核对。

**安装前强烈建议运行一次并记录输出：**

```bash
pmset -g custom
```

### 手动恢复命令

无论何时怀疑设置残留或需要立即恢复默认行为，均可按以下步骤执行。

**可直接复制执行（数值 `10` 仅为示例，可按需修改）：**

```bash
# 1. 恢复默认合盖睡眠（清除 SleepDisabled=1）
sudo pmset -a disablesleep 0

# 2. 恢复显示睡眠计时器（AC 与电池统一设为 10 分钟）
sudo pmset -a displaysleep 10
```

**需要先替换数值再执行**（如果你原本为「接电源」和「使用电池」设置了不同的显示睡眠时长）：

```bash
# 将下面两个数值分别替换为安装前 `pmset -g custom` 记录的 AC Power 与 Battery Power 下的原始 displaysleep 分钟数
AC_MINUTES=10      # 替换为 AC 原始分钟数
BATTERY_MINUTES=5  # 替换为电池原始分钟数

# 校验为纯数字后再执行，避免粘贴占位符导致命令失败
if [[ "$AC_MINUTES" =~ ^[0-9]+$ && "$BATTERY_MINUTES" =~ ^[0-9]+$ ]]; then
  sudo pmset -c displaysleep "$AC_MINUTES"
  sudo pmset -b displaysleep "$BATTERY_MINUTES"
else
  echo "请先将 AC_MINUTES 和 BATTERY_MINUTES 替换为纯数字分钟数"
fi
```

**恢复后核对（可直接复制执行）：**

```bash
# pmset -g：确认 System-wide power settings 下 SleepDisabled 为 0
# pmset -g custom：分别核对 AC Power 与 Battery Power 下的 displaysleep
pmset -g
pmset -g custom
```

### 合盖锁屏行为说明

- **触发方式与权限**：当合盖保活生效、无外接显示器且 `lock-on-lid-close=on`（默认）时，盒盖合上并经过 `1.5s` 防抖稳定窗口后，daemon 会通过 `launchctl asuser <console_uid>` 在当前活跃控制台用户的图形会话中调用内置受控入口 `__lock-screen`，动态调用 `login.framework` 的 `SACLockScreenImmediate` 立即锁屏（带 `5s` 冷却防抖）。整个过程**不需要辅助功能（Accessibility）或屏幕录制权限**。
- **失败回退与构建差异**：若 `SACLockScreenImmediate` 调用失败，会自动回退执行 `pmset displaysleepnow` 立即熄屏，并通过 `sysadminctl -screenLock status` 检查系统当前锁屏密码策略。
  - **注意**：当前 GitHub Release 预编译包在 Linux 上以 `CGO_ENABLED=0` 交叉编译，合盖锁屏会自动走 `pmset displaysleepnow` 回退路径；若希望启用 `SACLockScreenImmediate` 主路径，可在 macOS 本机通过 `make build`（默认启用 cgo）源码编译。无论哪种方式，如依赖回退路径，建议在「系统设置 → 锁定屏幕」中将「屏幕保护程序启动或显示器关闭后需要密码」设为**立即**；若系统设为延迟或关闭，`lid-awake status` 会给出明确警告。
- **不修改系统锁屏策略**：`lid-awake` 仅只读查询 `sysadminctl -screenLock status`，**绝不会修改**你的 macOS 锁屏密码策略设置。
- **外接显示器场景**：检测到已连接外接显示器时，合盖会自动跳过熄屏覆写与锁屏；若在合盖状态下拔掉外接显示器，会自动补施加熄屏与锁屏保护。

### 卸载与清理范围

```bash
sudo lid-awake uninstall
```

- **会自动恢复与删除**：
  - 恢复 `pmset -a disablesleep 0` 与安装前 `displaysleep`（若存在快照）
  - `/Library/LaunchDaemons/com.lid-awake.daemon.plist`
  - `/var/run/lid-awake.sock`
  - `/var/db/lid-awake/daemon.json`（空目录 `/var/db/lid-awake` 一并清理）
  - `~/.lid-awake/state.json`（仅当 `~/.lid-awake` 目录为空时删除该目录）
- **不会自动删除（会保留，可按需手动清理）**：
  - `~/.lid-awake/logs/`：`run --detach` 后台任务产生的运行日志（若存在日志，`~/.lid-awake/` 目录也会保留）。如需清理：`rm -rf ~/.lid-awake/logs`
  - `/var/log/lid-awake.log`：LaunchDaemon 服务日志。如需清理：`sudo rm -f /var/log/lid-awake.log`
  - 二进制文件及自更新 `.bak` 备份（例如 `sudo rm -f /usr/local/bin/lid-awake /usr/local/bin/lid-awake.bak`）

---

## 日常用法

所有命令均支持 `lid-awake help <cmd>` 或 `lid-awake <cmd> --help`（`-h`）查看详细帮助。

### 开启与关闭持久防睡

持久策略会写入 `~/.lid-awake/state.json`，重启后若未过期会自动恢复（启用 FileVault 时，开机登录前先按安全默认关闭运行，登录后自动加载对齐）。

```bash
# 默认：仅接电源时生效，一直生效直到 disable（不传 --for = 不过期）
lid-awake enable

# 插电和电池供电都生效（注意：battery 表示「插电 + 电池都生效」，不是「仅电池生效」）
# 电池电量低于下限（默认 20%）自动暂停，充回 +5%（默认 25%）或接通电源后自动恢复
lid-awake enable --on battery

# 定时保活：2 小时后自动失效（支持 Go 时长格式，如 30m、2h、1h30m）
lid-awake enable --for 2h

# 组合使用：电池和插电都生效，1 小时 30 分后自动失效
lid-awake enable --on battery --for 1h30m

# 关闭持久防睡，恢复默认合盖睡眠（保留 on、min-battery、display-sleep、lock-on-lid-close 配置）
lid-awake disable
```

> 说明：
> - 当前使用电池时运行 `lid-awake enable`（默认 `--on ac`）仍会成功记录策略（退出码 `0`）并提示暂不生效，接通电源后会自动生效。
> - 若执行 `disable` 时仍有活跃的 `run` 任务，持久策略会被关闭，但系统会继续由 `run` 租约保活直到任务全部结束。

### 临时任务保活

在指定命令运行期间向 daemon 申请一条**仅存内存、不落盘**的临时租约，命令退出或异常中断后自动释放，**不修改** `~/.lid-awake/state.json` 中的持久策略。子进程始终以当前非特权用户身份运行。

```bash
# 前台保活：透传子进程标准输入输出与退出码（终端关闭 / SSH 断开会收到 SIGHUP 并自动释放租约）
lid-awake run -- make -j8

# 后台脱离终端保活：SSH 断开或关闭终端窗口不中断任务与保活
# 输出自动写入 ~/.lid-awake/logs/run-<lease_id>.log，启动后立即返回
lid-awake run --detach -- rsync -av ./data remote:/backup

# 租约级策略覆盖（仅本次任务生效，任务结束后自动回收，不改全局配置）：
#   --on <ac|battery>             仅本次任务的供电生效条件（默认继承全局）
#   --display-sleep <0..180>      仅本次任务的合盖熄屏时长，0 = 不主动熄灭（默认继承全局）
#   --lock-on-lid-close <on|off>  仅本次任务合盖时是否自动锁屏（默认继承全局）
lid-awake run --on battery --display-sleep 0 -- make -j8
lid-awake run --detach --on battery --lock-on-lid-close off -- ./long-job.sh
```

> 说明：
> - `run` **不能带 `--for`**（误带返回退出码 `2`，定时保活请使用 `lid-awake enable --for <duration>`），也不接受 `--min-battery`（低电量护栏始终全局生效）。
> - 支持同时运行多个前台/后台 `run` 任务。当多个租约或持久策略并存且设置不同时，按**更激进**规则合并：供电条件有任一为 `battery` 则允许电池保活；显示睡眠取满足供电条件的来源中的**最短非零分钟数**（全为 `0` 才不熄灭）；锁屏只要任一为 `on` 即锁屏。

### 租约管理

查看或停止当前活跃的 `run` 保活租约（尤其适用于 `--detach` 后台任务）：

```bash
# 查看所有活跃租约（含 lease_id、前台/后台、PID、日志路径与策略覆盖）
lid-awake lease list

# 以稳定 JSON 格式输出活跃租约（schema_version=1）
lid-awake lease list --json

# 停止指定租约并终止对应的 wrapper 与子进程（先发 SIGTERM，2s 宽限后按需升级 SIGKILL）
lid-awake lease stop lease-1

# 实时查看后台任务日志
tail -f ~/.lid-awake/logs/run-lease-1.log
```

> 权限说明：`lease stop` 基于内核 `LOCAL_PEERCRED` 校验归属，仅允许停止当前用户自己的租约，或使用 `sudo lid-awake lease stop <lease_id>` 由 `root` 强制停止。

### 查看状态与修改配置

```bash
# 查看当前合盖是否会睡眠、供电/电量、盒盖/外接屏、熄屏/锁屏状态与活跃租约
lid-awake status

# 以稳定 JSON Schema（schema_version=1）输出，便于脚本集成
lid-awake status --json

# 查看当前持久策略与全局配置
lid-awake config get

# 修改全局持久化配置（立即生效并重新对账）
lid-awake config set min-battery 25          # 电池保护暂停阈值（5..95，默认 20%，恢复阈值自动 +5%）
lid-awake config set display-sleep 2         # 合盖后几分钟熄屏（0..180，默认 1；0 = 不主动熄灭）
lid-awake config set lock-on-lid-close off   # 合盖时是否自动锁屏（on | off，默认 on）
```

**可配置项一览：**

| 配置键 | 合法值 / 范围 | 默认值 | 说明 |
|---|---|---|---|
| `min-battery` | 整数 `5..95`（`%`） | `20` | `--on battery` 下的低电量暂停阈值；恢复阈值自动为 `min(min-battery + 5, 100)`（默认 `25%`） |
| `display-sleep` | 整数 `0..180`（分钟） | `1` | 合盖保活（无外接屏）时的显示睡眠计时；`0` 表示不主动覆写，保留系统现状 |
| `lock-on-lid-close` | `on` \| `off`（严格小写） | `on` | 合盖保活（无外接屏）时检测到合盖是否自动锁屏 |

### 退出码说明

| 退出码 | 含义 | 常见场景 |
|---|---|---|
| `0` | 成功 | 命令正常执行完成（含电池下 `enable` 成功记录但暂未生效、`run --detach` 拉起成功、`upgrade` 已是最新） |
| `1` | 运行时错误或目标不存在 | `pmset` 调用失败、文件 I/O 异常、`lease stop` 找不到指定租约、`upgrade` 网络失败或 SHA-256 校验失败 |
| `2` | 参数错误或冲突 | 非法参数值、越界配置、`run` 误带 `--for`/`--min-battery`、未知子命令 |
| `3` | 权限不足、服务未就绪或环境不支持 | 非 `root` 执行 `install`/`uninstall`、daemon 未运行（`status` 会输出本机只读状态后返回 `3`）、尝试停止他人租约、目标目录无写权限、非 `darwin/arm64` 平台 |
| 子进程码 / `128+sig` | 前台 `run` 透传 | 前台 `lid-awake run -- <cmd>` 透传子进程退出码；子进程被信号终止返回 `128 + signal` |

---

## 安全护栏与当前限制

- **默认仅接电源生效**：`lid-awake enable` 默认 `--on ac`，拔掉电源即自动恢复合盖睡眠，接回电源自动恢复防睡。
- **低电量滞回保护**：`--on battery` 模式下电量低于 `min-battery`（默认 `20%`）自动暂停保活、还原 `displaysleep` 并允许系统进入睡眠；充回 `min-battery + 5%`（默认 `25%`，上限 `100%`）或接通电源后自动恢复，避免在阈值边界反复震荡。该护栏全局生效，不可被单个 `run` 租约绕过。
- **定时到期自动失效**：`enable --for <duration>` 持久化绝对到期时间 `expires_at`，到期（含重启后发现已过期）自动关闭持久策略并恢复合盖睡眠。
- **租约自动回收（防崩溃残留）**：`run` 租约与 UDS 长连接绑定且仅存内存；无论任务正常结束、异常崩溃还是被 `kill -9` 强杀，内核关闭连接后 daemon 会立即收到 EOF 回收租约并恢复睡眠。
- **配置漂移自愈**：daemon 周期性（30 秒）及事件驱动对账，若外部修改了生效期间的 `pmset` 状态会自动检测并重新对齐。
- **当前不含温度保护**：

> [!WARNING]
> **当前版本不含温度保护**（基于 macOS 原生 Thermal Pressure 的热保护规划在 v1.1 实现）。合盖运行时请确保机身处于通风良好的硬质表面，**切勿在合盖防睡状态下将笔记本放入背包、被褥等密闭保温环境运行高负载任务**。

---

## 测试

```bash
# 纯 Go 单元测试（Linux CI / macOS 均可运行）
go test -race ./...

# macOS 集成测试（LOCAL_PEERCRED、前台 SIGHUP、--detach 生命周期、原子升级替换等）
go test -v -tags=integration ./...
```

---

## License

本项目采用 [MITNC-1.0](LICENSE)（`MIT + NO CLAUDE`）协议发布；非 OSI 开源协议，除 Anthropic 及其关联方外可自由使用、修改、分发、商用。
