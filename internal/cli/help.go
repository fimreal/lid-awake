package cli

import "fmt"

// Help texts strictly follow spec section 3.2, including the 3 mandatory phrases,
// --on battery clarity, and default lid-close display-sleep / lock-screen behavior.

const rootHelp = `lid-awake - 让 Apple Silicon MacBook 合上盖子后保持运行、不进入睡眠

用法:
  lid-awake <command> [flags]

可用命令:
  enable     开启持久合盖防睡策略（默认仅接电源生效，合盖默认熄屏并锁屏）
  disable    关闭持久合盖防睡策略，恢复默认合盖睡眠
  run        在指定命令运行期间临时保活（支持 --detach 与租约级策略覆盖）
  lease      查看或停止当前活跃的 run 保活租约（lease list / lease stop）
  status     查看当前合盖是否会睡眠、供电/电量、熄屏/锁屏状态与活跃保活任务
  config     查看或修改持久配置（min-battery / display-sleep / lock-on-lid-close）
  install    安装并启动后台服务（需要 sudo）
  uninstall  恢复默认合盖睡眠与原始 displaysleep 并卸载后台服务（需要 sudo）
  version    显示版本与构建信息
  upgrade    从 GitHub Release 自更新或回退至指定版本（别名：update）
  help       显示命令帮助

示例:
  sudo lid-awake install
  lid-awake enable
  lid-awake enable --on battery --for 2h
  lid-awake config set display-sleep 2
  lid-awake config set lock-on-lid-close off
  lid-awake run -- make -j8
  lid-awake run --on battery --display-sleep 0 -- make -j8
  lid-awake run --detach -- rsync -av ./data remote:/backup
  lid-awake lease list
  lid-awake lease stop lease-1
  lid-awake status

说明:
  - --for 不传 = 一直生效直到 disable。
  - run 不能带 --for，定时保活请使用 enable --for；单次任务如需临时覆盖供电/熄屏/锁屏策略，可在 run -- 前传 --on / --display-sleep / --lock-on-lid-close。
  - 合盖保活期间默认自动熄屏（1 分钟）并锁屏，可通过 config set display-sleep / lock-on-lid-close 调整或关闭。
  - 温度护栏：热压力达到 heavy 及以上自动关闭防睡、还原 displaysleep 并锁定（不自动恢复，需降温后重新 enable）。
  - 使用 "lid-awake help <command>" 或 "lid-awake <command> --help" 查看子命令详情。
`

const enableHelp = `lid-awake enable [flags]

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
  - 温度护栏：热压力达到 heavy 及以上自动关闭防睡、还原 displaysleep 并锁定（不自动恢复，需降温后重新 enable）；仍请保持设备通风良好。
`

const disableHelp = `lid-awake disable

  关闭持久合盖防睡策略，恢复默认合盖睡眠并还原显示睡眠设置
  （保留 on、min-battery、display-sleep 与 lock-on-lid-close 配置）。

Flags:
  -h, --help    显示帮助信息

示例:
  lid-awake disable

说明:
  - 若当前仍有活跃的 run 保活任务，任务结束前仍由租约维持防睡，结束后恢复睡眠。
  - 若当前无活跃 run 租约且处于温度护栏锁定态，disable 会清除内存锁定态（保持关闭）。
`

const runHelp = `lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]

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
  - run 仅申请内存临时租约，不修改 ~/.lid-awake/state.json 中的持久策略（--for 不传 = 一直生效直到 disable）。
  - run 不能带 --for（误带返回退出码 2），定时保活请使用 enable --for。
  - 低电量护栏（min-battery）与温度护栏（heavy 及以上锁定关闭）始终全局生效，不可通过 run 租约覆盖；未传租约级 flag 时继承全局配置。
  - 活跃租约可通过 lid-awake lease list 查看、lid-awake lease stop <lease_id> 停止。
  - 温度护栏触发后不自动恢复，需待设备降温后重新运行 lid-awake enable。
`

const leaseHelp = `lid-awake lease <list|stop> [args...]

  查看或停止当前活跃的 run 保活租约。

子命令:
  lease list [--json]      列出当前活跃的 run 租约（含 PID、日志路径与租约级策略覆盖）
  lease stop <lease_id>    按 lease_id 释放指定租约并终止对应 wrapper/子进程

Flags:
  -h, --help               显示帮助信息

示例:
  lid-awake lease list
  lid-awake lease list --json
  lid-awake lease stop lease-2

说明:
  - lease stop 仅允许停止当前用户自己的租约（或由 root 执行）。
`

const statusHelp = `lid-awake status [--json]

  查看当前合盖后是否会睡眠、电源与电量、合盖熄屏与锁屏配置及生效状态、持久策略与活跃 run 保活任务。

Flags:
  --json        以稳定 JSON Schema（schema_version=1）输出状态
  -h, --help    显示帮助信息

示例:
  lid-awake status
  lid-awake status --json

说明:
  - 展示实时系统热压力等级与温度护栏状态（heavy 及以上触发锁定保护，不自动恢复）。
`

const configHelp = `lid-awake config <get|set> [key] [value]

  查看或修改持久化配置（写入 ~/.lid-awake/state.json）。
  合盖保活期间默认自动熄屏（1 分钟）并锁屏，可通过以下配置项调整或关闭。

子命令:
  config get                               查看当前持久策略与配置
  config set min-battery <5..95>           设置 --on battery 下的低电量暂停阈值（%，默认 20）
  config set display-sleep <0..180>        设置合盖后多久熄灭屏幕（分钟，默认 1；0 = 不主动熄灭）
  config set lock-on-lid-close <on|off>    设置合盖时是否自动锁屏（默认 on）

Flags:
  -h, --help    显示帮助信息

示例:
  lid-awake config get
  lid-awake config set min-battery 30
  lid-awake config set display-sleep 2
  lid-awake config set display-sleep 0
  lid-awake config set lock-on-lid-close off

说明:
  - 修改配置不会解除已触发的温度护栏锁定态（需待设备降温后运行 lid-awake enable）。
`

const installHelp = `sudo lid-awake install

  安装并启动 root LaunchDaemon（com.lid-awake.daemon），快照安装前 displaysleep 并使日常命令免密运行。

Flags:
  -h, --help    显示帮助信息

示例:
  sudo lid-awake install

说明:
  - 仅支持 Apple Silicon macOS，需管理员权限（sudo），默认处于关闭状态（enabled=false；display-sleep=1、lock-on-lid-close=on）。
  - 内置温度护栏（热压力达到 heavy 及以上自动关闭防睡、还原 displaysleep 并锁定，不自动恢复）。
`

const uninstallHelp = `sudo lid-awake uninstall

  强制恢复默认合盖睡眠（pmset -a disablesleep 0）与安装前 displaysleep，并卸载后台服务与状态文件。

Flags:
  -h, --help    显示帮助信息

示例:
  sudo lid-awake uninstall
`

const versionHelp = `lid-awake version

  输出版本号、Git Commit、构建日期及目标平台。

示例:
  lid-awake version
`

const upgradeHelp = `lid-awake upgrade [tag]

  从 GitHub Release（fimreal/lid-awake）查询目标版本、校验 SHA256SUMS 并原子替换当前二进制，
  同时在同目录保留 .bak 旧版本副本以便回滚（支持别名 update）。

参数:
  [tag]         可选，指定目标版本标签（如 v0.2.0），支持升级与降级回退；
                不传时默认查询最新稳定 Release

Flags:
  -h, --help    显示帮助信息

示例:
  lid-awake upgrade
  lid-awake upgrade v0.2.0

说明:
  - 如通过 Homebrew 安装，请使用 brew upgrade lid-awake 升级。
  - 升级不修改 ~/.lid-awake 配置与状态，也不会自动执行 sudo lid-awake install。
  - 若升级期间后台服务正在运行，升级后会提示手动重启 daemon 以切换至新版本。
  - Release 产物当前仅做 ad-hoc 签名（未公证），首次运行如遇 Gatekeeper 拦截，
    请右键打开或执行：xattr -d com.apple.quarantine <二进制路径>
`

const daemonHelp = `lid-awake daemon [flags]

  内部服务入口：由 macOS LaunchDaemon 以 root 身份运行，维护状态机与 UDS 服务。

示例:
  lid-awake daemon
`

// CommandHelp returns the help text for a command (or root when empty).
func CommandHelp(cmd string) (string, error) {
	switch cmd {
	case "", "help":
		return rootHelp, nil
	case "enable":
		return enableHelp, nil
	case "disable":
		return disableHelp, nil
	case "run":
		return runHelp, nil
	case "lease":
		return leaseHelp, nil
	case "status":
		return statusHelp, nil
	case "config":
		return configHelp, nil
	case "install":
		return installHelp, nil
	case "uninstall":
		return uninstallHelp, nil
	case "version":
		return versionHelp, nil
	case "upgrade", "update":
		return upgradeHelp, nil
	case "daemon":
		return daemonHelp, nil
	default:
		return "", fmt.Errorf("未知命令 %q。运行 lid-awake help 查看可用命令。", cmd)
	}
}
