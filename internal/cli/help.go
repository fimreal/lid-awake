package cli

import "fmt"

// Help texts strictly follow spec section 3.2, including the 3 mandatory phrases
// and one-line summary + usage example for every command.

const rootHelp = `lid-awake - 让 Apple Silicon MacBook 合上盖子后保持运行、不进入睡眠

用法:
  lid-awake <command> [flags]

可用命令:
  enable     开启持久合盖防睡策略（默认仅接电源生效）
  disable    关闭持久合盖防睡策略，恢复默认合盖睡眠
  run        在指定命令运行期间临时保活（支持 --detach 后台运行）
  status     查看当前合盖是否会睡眠、供电/电量、策略与活跃保活任务
  config     查看或修改持久配置（min-battery 低电量阈值）
  install    安装并启动后台服务（需要 sudo）
  uninstall  恢复默认合盖睡眠并卸载后台服务（需要 sudo）
  version    显示版本与构建信息
  upgrade    升级工具（MVP 暂未开放）
  help       显示命令帮助

示例:
  sudo lid-awake install
  lid-awake enable
  lid-awake enable --on battery --for 2h
  lid-awake run -- make -j8
  lid-awake run --detach -- rsync -av ./data remote:/backup
  lid-awake status

说明:
  - --for 不传 = 一直生效直到 disable。
  - run 不能带 --for（也不接受 --on），定时保活请使用 enable --for。
  - 当前版本不含温度保护（MVP 不提供温度护栏）。
  - 使用 "lid-awake help <command>" 或 "lid-awake <command> --help" 查看子命令详情。
`

const enableHelp = `lid-awake enable [flags]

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
`

const disableHelp = `lid-awake disable

  关闭持久合盖防睡策略，恢复默认合盖睡眠（保留 on 与 min-battery 配置）。

Flags:
  -h, --help    显示帮助信息

示例:
  lid-awake disable

说明:
  - 若当前仍有活跃的 run 保活任务，任务结束前仍由租约维持防睡，结束后恢复睡眠。
  - 当前版本不含温度保护。
`

const runHelp = `lid-awake run [--detach] -- <cmd> [args...]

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
  - run 仅申请内存临时租约，不修改已 enable 的持久策略（--for 不传 = 一直生效直到 disable）。
  - run 不能带 --for 或 --on（误带返回退出码 2）；受当前全局供电/电量护栏约束。
  - 当前版本不含温度保护。
`

const statusHelp = `lid-awake status [--json]

  查看当前合盖后是否会睡眠、电源与电量、持久策略及活跃 run 保活任务。

Flags:
  --json        以稳定 JSON Schema（schema_version=1）输出状态
  -h, --help    显示帮助信息

示例:
  lid-awake status
  lid-awake status --json

说明:
  - 当前版本不含温度保护。
`

const configHelp = `lid-awake config <get | set min-battery <pct>>

  查看当前持久配置或调整电池供电下的低电量保护阈值（5..95，默认 20）。

子命令:
  config get                     显示当前持久策略与 min-battery 阈值
  config set min-battery <pct>   设置低电量暂停阈值（整数 5..95，恢复阈值自动为 min(pct+5, 100)）

Flags:
  -h, --help    显示帮助信息

示例:
  lid-awake config get
  lid-awake config set min-battery 25

说明:
  - 当前版本不含温度保护。
`

const installHelp = `sudo lid-awake install

  安装并启动 root LaunchDaemon（com.lid-awake.daemon），使日常命令免密运行。

Flags:
  -h, --help    显示帮助信息

示例:
  sudo lid-awake install

说明:
  - 仅支持 Apple Silicon macOS，需管理员权限（sudo），默认处于关闭状态（enabled=false）。
  - 当前版本不含温度保护。
`

const uninstallHelp = `sudo lid-awake uninstall

  强制恢复默认合盖睡眠（pmset -a disablesleep 0），并卸载后台服务与状态文件。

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

const upgradeHelp = `lid-awake upgrade

  升级 lid-awake（MVP 暂未开放自更新，请通过 Homebrew 升级）。

示例:
  brew upgrade lid-awake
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
	case "upgrade":
		return upgradeHelp, nil
	case "daemon":
		return daemonHelp, nil
	default:
		return "", fmt.Errorf("未知命令 %q。运行 lid-awake help 查看可用命令。", cmd)
	}
}
