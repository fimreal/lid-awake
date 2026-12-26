# lid-awake

让 **Apple Silicon MacBook** 合上盒盖后不进入睡眠、保持后台任务继续运行（clamshell mode）的 Go CLI 工具；合盖保活期间默认自动熄屏并锁屏。

- **仅支持**：Apple Silicon MacBook（macOS `darwin/arm64`），不支持 Intel、Linux、Windows
- **一键安装**：`sudo lid-awake install` 注册后台服务，日常命令全部免 `sudo`
- **完整说明**：见 [docs/spec.md](docs/spec.md)

安装前提醒：本工具会用 `pmset` 修改**整机级**睡眠与显示睡眠设置，安装前请先记下原值（`pmset -g custom`）；若出现异常，可按下方折叠的「安全与手动恢复说明」手动恢复。

## 快速安装

```bash
brew tap fimreal/tap
brew trust --formula fimreal/tap/lid-awake   # Homebrew 6.0+ 第三方 tap 首次需信任一次
brew install lid-awake
sudo lid-awake install
```

说明：自 **v0.1.7** 起，`brew install` / `brew upgrade` 会自动安装 shell 补全并执行非特权、非阻断的幂等服务检查（可用 `HOMEBREW_LID_AWAKE_SKIP_INSTALL=1 brew upgrade lid-awake` 跳过）；首次注册后台服务或升级后将新版二进制原子部署到 root 托管固定路径 `/Library/Application Support/lid-awake/lid-awake`（及迁移旧 plist）仍需显式运行 `sudo lid-awake install`。公式按版本与能力门控，在兼容版本发布前会自动跳过这两项调用，不影响安装与升级。

<details>
<summary>或从 GitHub Releases 手动下载安装（含 SHA-256 校验）</summary>

从 [GitHub Releases](https://github.com/fimreal/lid-awake/releases) 下载同一版本的压缩包与 `SHA256SUMS`（示例 `v0.1.7`，替换为最新 Release tag；以下已串为失败即停的命令组，校验失败会自动中止）：

```bash
TAG="v0.1.7"
ASSET="lid-awake_${TAG}_darwin_arm64.tar.gz"
curl -fsSLO "https://github.com/fimreal/lid-awake/releases/download/${TAG}/${ASSET}" && \
  curl -fsSLO "https://github.com/fimreal/lid-awake/releases/download/${TAG}/SHA256SUMS" && \
  ENTRY="$(awk -v f="${ASSET}" '$2 == f || $2 == "*" f { print }' SHA256SUMS)" && \
  test "$(printf '%s\n' "${ENTRY}" | grep -c .)" -eq 1 && \
  printf '%s\n' "${ENTRY}" | shasum -a 256 -c - && \
  mkdir -p lid-awake-release && \
  tar -xzf "${ASSET}" -C lid-awake-release && \
  chmod +x ./lid-awake-release/lid-awake && \
  (xattr -d com.apple.quarantine ./lid-awake-release/lid-awake 2>/dev/null || true) && \
  sudo mkdir -p /usr/local/bin && \
  sudo mv ./lid-awake-release/lid-awake /usr/local/bin/lid-awake && \
  sudo lid-awake install && \
  lid-awake version
```

说明：Release 产物未做 Apple Developer ID 签名与公证，仅为 ad-hoc 签名，首次运行可能被 Gatekeeper 拦截。请仅从官方 Release 页面下载，并在 `xattr` 解除隔离**之前**完成上方按所选文件名精确匹配唯一条目的 SHA-256 校验。也可在 Finder 中右键该二进制选择「打开」，或在「系统设置 → 隐私与安全性」中点击「仍要打开」。

</details>

## 常用命令速查

```bash
# 持久策略：默认仅接电源生效，直到 disable
lid-awake enable                          # 开启持久防睡（默认 --on ac）
lid-awake enable --on battery --for 2h    # 插电和电池供电都生效（仍受低电量护栏保护：低于 20% 自动暂停，25% 恢复）；2 小时后自动失效
lid-awake disable                         # 关闭持久策略，恢复默认合盖睡眠

# 临时任务保活：命令运行期间自动防止合盖睡眠，跑完即释放
lid-awake run -- make -j8                 # 前台运行，透传输出与退出码
lid-awake run --detach -- rsync -av ./data remote:/backup   # 后台脱离终端，SSH 断开也不中断

# 查看与租约管理
lid-awake status                          # 默认精简查看核心结论（无括号细节；异常/活跃任务自动显示一行简要状态）
lid-awake status --verbose                # 查看完整 7 行状态与全部诊断细节（含阈值、displaysleep、锁屏与护栏详情）
lid-awake lease list                      # 查看活跃的 run 租约（后台任务日志路径等）
lid-awake lease stop lease-1              # 停止指定租约并终止对应后台任务
lid-awake config get                      # 查看持久策略与全局配置
lid-awake config set min-battery 25       # 低电量暂停阈值（5..95，默认 20）
lid-awake config set display-sleep 2      # 合盖后几分钟熄屏（0..180，默认 1；0 = 不主动熄灭）
lid-awake config set lock-on-lid-close off # 合盖时是否自动锁屏（on/off，默认 on）

# 维护
lid-awake completion zsh                  # 生成静态 shell 补全脚本（支持 bash / zsh / fish）
sudo lid-awake install --idempotent       # 幂等安装：服务已运行时跳过重载（零写入）
sudo lid-awake upgrade                    # 升级到最新稳定版（自动校验 SHA256SUMS，保留 .bak 备份）
sudo lid-awake upgrade v0.1.7             # 升级/回退到指定版本
sudo lid-awake uninstall                  # 卸载服务，先恢复 disablesleep 0 并尽力还原 displaysleep
```

说明：`lease stop` 示例中的 `lease-1` 请替换为 `lid-awake lease list` 返回的真实租约 ID；若目标二进制目录可写，`upgrade` 可省略 `sudo`。

## 命令行补全（bash / zsh / fish）

`lid-awake completion <bash|zsh|fish>` 仅向标准输出打印纯静态补全脚本（不查询系统状态、无需 `sudo`、不自动修改 dotfiles）：

```bash
# zsh（推荐：写入 fpath 目录持久化；确保 ~/.zshrc 已配置 fpath 与 compinit）
mkdir -p ~/.zsh/completions && lid-awake completion zsh > ~/.zsh/completions/_lid-awake
# 或仅当前会话生效（需已执行 autoload -Uz compinit && compinit）：
autoload -Uz compinit && compinit
eval "$(lid-awake completion zsh)"

# bash（写入 bash-completion 目录，或当前会话临时加载）
source <(lid-awake completion bash)

# fish（写入 completions 目录持久化）
mkdir -p ~/.config/fish/completions && lid-awake completion fish > ~/.config/fish/completions/lid-awake.fish
```

卸载时直接删除对应的补全文件或移除 shell 配置文件中的加载行即可。

## macOS 菜单栏 GUI（可选）

`Lid Awake.app` 是独立的非特权 macOS 菜单栏客户端（`LSUIElement=true`，仅驻留右上角菜单栏，不在 Dock 出现），通过 `/var/run/lid-awake.sock` 复用同一个 root LaunchDaemon：

- **5 态单色模板图标**：`thermal-locked` / `degraded` / `warning` / `enabled` / `disabled`，自动适配浅色与深色菜单栏，并支持 VoiceOver 无障碍描述与五语自动切换；
- **权限与隐私边界**：零辅助功能/屏幕录制权限、不弹窗提权；活跃 `run` 租约仅展示数量、`lease_id` 与前/后台标记（不展示命令、参数或路径）；切换桌面用户时自动停刷并清空缓存；退出菜单栏图标不影响后台保活或正在运行的 `run` 租约；
- **分发与校验**：macOS 原生 GitHub Release 附带独立资产 `LidAwake_<tag>_darwin_arm64.zip`（Ubuntu fallback 构建自动跳过 GUI 产物，不影响 CLI 发布）。下载后先按单条目精确校验 `SHA256SUMS`，再解压并解除隔离：

```bash
TAG="v0.1.7"
ASSET="LidAwake_${TAG}_darwin_arm64.zip"
curl -fsSLO "https://github.com/fimreal/lid-awake/releases/download/${TAG}/${ASSET}" && \
  curl -fsSLO "https://github.com/fimreal/lid-awake/releases/download/${TAG}/SHA256SUMS" && \
  ENTRY="$(awk -v f="${ASSET}" '$2 == f || $2 == "*" f { print }' SHA256SUMS)" && \
  test "$(printf '%s\n' "${ENTRY}" | grep -c .)" -eq 1 && \
  printf '%s\n' "${ENTRY}" | shasum -a 256 -c - && \
  ditto -x -k "${ASSET}" ./lid-awake-gui && \
  (xattr -dr com.apple.quarantine "./lid-awake-gui/Lid Awake.app" 2>/dev/null || true) && \
  open "./lid-awake-gui/Lid Awake.app"
```

本地源码构建（需 Apple Silicon macOS + Xcode CLT）：`make package-menubar-app`。

<details>
<summary>安全与手动恢复说明（点击展开）</summary>

`lid-awake` 通过 `pmset -a disablesleep 1/0` 关闭/恢复系统睡眠，并在合盖保活时通过 `pmset -a displaysleep` 按分钟数临时覆盖显示睡眠计时器（默认 1 分钟）。这些设置**作用于整台电脑**（所有供电模式），而不仅限于本工具。

部分异常场景下原设置**可能无法自动备份或自动还原**，例如：安装时读取 `displaysleep` 失败；后台服务被强杀/崩溃或异常断电；`pmset` 执行失败。请务必在安装前记录原值，并熟知下方手动恢复命令。若安装后你手动改过 `displaysleep`，卸载会按安装前快照还原，覆盖你后来的修改，卸载后请按需重新设置。

**重装保护**：`sudo lid-awake install` 在已安装状态下重复执行时会保留既有安装前 `displaysleep` 原值记录与未完成的覆写状态，避免把临时覆写值误存为原值。

**温度护栏与物理散热提示**：`lid-awake` 已内置基于 macOS 原生 Thermal Pressure 的温度护栏（`CGO_ENABLED=0` 完整可用），默认热压力到 `trapping` 才自动关闭（还原 `displaysleep`、置 `disablesleep 0` 并锁定关闭，不自动恢复，需待降温后重新 `lid-awake enable`），过热降频（`heavy`）属正常、不告警不干预；无人值守远程场景可在运行前 `lid-awake config set thermal-guardrail off` 关闭强制护栏，需自行保证物理散热。软件护栏不能替代物理散热，合盖运行时仍请将机身放在通风良好的硬质表面，**切勿放入背包、被褥等密闭保温环境运行高负载任务**。

**锁屏提示**：GitHub Release 优先采用 macOS arm64 原生构建（`CGO_ENABLED=1`），包含 `SACLockScreenImmediate` 主锁屏路径与 IOKit 实时事件监听；若当次发布因 macOS runner 不可用自动回退为 Ubuntu `CGO_ENABLED=0` 交叉编译（详见对应版本的 Release Notes），合盖锁屏会走 `pmset displaysleepnow` 回退路径、事件监听走定时轮询兜底（`disablesleep 1` 保活不受影响）。无论哪种构建，仍建议在「系统设置 → 锁定屏幕」中把「屏幕保护程序启动或显示器关闭后需要密码」设为**立即**作为兜底；若回退生效且系统锁屏设为延迟或关闭，`lid-awake status` 会给出警告。

**安装前记录原始配置：**

```bash
pmset -g custom   # 记下 AC Power 与 Battery Power 下的 displaysleep 分钟数
```

**手动恢复命令（任何时候怀疑设置残留都可执行）：**

```bash
# 恢复默认合盖睡眠（清除 SleepDisabled=1）
sudo pmset -a disablesleep 0

# 恢复显示睡眠：示例值 10 请替换为安装前记录的分钟数
sudo pmset -a displaysleep 10

# 若 AC 与电池原值不同，分别恢复（数值同样替换为记录值）
sudo pmset -c displaysleep 10
sudo pmset -b displaysleep 5

# 恢复后核对：确认 SleepDisabled 为 0，且 displaysleep 正确
pmset -g && pmset -g custom
```

**卸载行为**：`sudo lid-awake uninstall` 会先强制执行 `sudo pmset -a disablesleep 0`，再尽力还原安装时备份的 `displaysleep`（若备份缺失则跳过覆盖并提示你手动设置）。卸载**不会自动删除** `~/.lid-awake/logs/`、`/var/log/lid-awake.log`、二进制及 `.bak` 备份，可按需手动清理。详见 [docs/spec.md](docs/spec.md) 中的安装/卸载与安全护栏章节。

</details>

## 开发、测试与更多

```bash
make build                    # 构建 ./bin/lid-awake（注入版本信息）
go test -race ./...           # 单元测试与 shell 补全验证（Linux / macOS 均可）
go test -v -tags=integration ./...   # macOS 集成测试
```

测试环境依赖：`go test -race ./...` 中的真实 shell 补全验收要求系统已安装 `bash` 与 `zsh`（含 `zsh/zpty` 模块）；`fish` 为可选依赖（环境存在 `fish` 时自动额外执行 `fish -n` 与 `complete -C` 补全断言）。

更多细节（状态机、安全护栏、退出码、IPC、配置项与完整恢复流程）见 [docs/spec.md](docs/spec.md)。

## 多语言支持（自动检测系统语言）

CLI 会根据进程 locale 自动切换帮助、状态输出、命令回显与错误提示语言，支持**简体中文**、**繁體中文**、**English**、**日本語**、**한국어**：

- **检测顺序**：`LID_AWAKE_LANG`（显式覆盖）→ `LC_ALL` → `LC_MESSAGES` → `LANG`
- **常见写法归一化**：支持 `zh_CN`、`zh-Hans`、`zh_TW`、`zh-Hant`、`zh_HK`、`en_US`、`ja_JP`、`ko_KR`（自动忽略 `.UTF-8` / `@modifier` 后缀；纯 `zh` 默认简体中文）
- **回退策略**：未设置、`C` / `POSIX` 或不支持的语言安全回退至 **English**
- **临时覆盖示例**：`LID_AWAKE_LANG=ja_JP lid-awake status` 或 `LID_AWAKE_LANG=en lid-awake --help`
- **契约与隐私**：`--json` 输出、退出码与后台服务行为不受语言影响；locale 仅在当前进程读取，不写入日志、状态文件或 IPC。

## License

本项目采用 [MITNC-1.0](LICENSE)（`MIT + NO CLAUDE`）协议发布；非 OSI 开源协议，除 Anthropic 及其关联方外可自由使用、修改、分发、商用。
