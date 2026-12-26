package cli

import "fmt"

// Help texts follow spec section 3.2 and section 11 across all 5 display variants
// (zh-Hans, zh-Hant, en, ja, ko), preserving the 3 mandatory phrases, --on battery
// clarity, and default lid-close display-sleep / lock-screen behavior.

type helpBundle struct {
	root      string
	enable    string
	disable   string
	run       string
	lease     string
	status    string
	config    string
	install    string
	uninstall  string
	completion string
	version    string
	upgrade   string
	daemon    string
	reset     string
}

var helpBundles = map[Language]helpBundle{
	LanguageSimplifiedChinese: {
		root: `lid-awake - 让 Apple Silicon MacBook 合上盖子后保持运行、不进入睡眠

用法:
  lid-awake <command> [flags]

可用命令:
  enable     开启持久合盖防睡策略（默认仅接电源生效，合盖默认熄屏并锁屏）
  disable    关闭持久合盖防睡策略，恢复默认合盖睡眠
  run        在指定命令运行期间临时保活（支持 --detach 与租约级策略覆盖）
  lease      查看或停止当前活跃的 run 保活租约（lease list / lease stop）
  status     查看当前合盖是否会睡眠、供电/电量、熄屏/锁屏状态与活跃保活任务
  config     查看或修改持久配置（min-battery / display-sleep / lock-on-lid-close / thermal-guardrail）
  install    安装并启动后台服务（需要 sudo）
  uninstall  恢复默认合盖睡眠与原始 displaysleep 并卸载后台服务（需要 sudo）
  completion 生成 bash / zsh / fish 静态命令行补全脚本（不修改用户配置文件）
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
  - 温度护栏：热压力达到 trapping 及以上自动关闭防睡、还原 displaysleep 并锁定（不自动恢复，需降温后重新 enable）。
  - 使用 "lid-awake help <command>" 或 "lid-awake <command> --help" 查看子命令详情。
`,
		enable: `lid-awake enable [flags]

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
`,
		disable: `lid-awake disable

  关闭持久合盖防睡策略，恢复默认合盖睡眠并还原显示睡眠设置
  （保留 on、min-battery、display-sleep、lock-on-lid-close 与 thermal-guardrail 配置）。

Flags:
  -h, --help    显示帮助信息

示例:
  lid-awake disable

说明:
  - 若当前仍有活跃的 run 保活任务，任务结束前仍由租约维持防睡，结束后恢复睡眠。
  - 若当前无活跃 run 租约且处于温度护栏锁定态，disable 会清除内存锁定态（保持关闭）。
`,
		run: `lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]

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
  - 低电量护栏（min-battery）与温度护栏（trapping 及以上锁定关闭）始终全局生效，不可通过 run 租约覆盖；未传租约级 flag 时继承全局配置。
  - 活跃租约可通过 lid-awake lease list 查看、lid-awake lease stop <lease_id> 停止。
  - 温度护栏触发后不自动恢复，需待设备降温后重新运行 lid-awake enable。
`,
		lease: `lid-awake lease <list|stop> [args...]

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
`,
		status: `lid-awake status [--verbose] [--json]

  查看当前合盖后是否会睡眠、电源与盒盖简况及生效条件；异常、非就绪或活跃任务会自动展示，
  传 --verbose 可查看完整 7 项细节。

Flags:
  --verbose     输出完整状态（含就绪的合盖熄屏/锁屏细节、空保活任务行与已关闭的温度护栏详情）
  --json        以稳定 JSON Schema（schema_version=1）输出完整状态
  -h, --help    显示帮助信息

示例:
  lid-awake status
  lid-awake status --verbose
  lid-awake status --json

说明:
  - 默认仅输出核心结论（去掉括号内解释与排障细节）；存在活跃保活任务，或熄屏/锁屏非就绪异常、温度护栏告警/降级时自动展示简要状态。
  - 温度护栏默认在热压力达到 trapping 及以上触发锁定保护（不自动恢复）。
`,
		config: `lid-awake config <get|set> [key] [value]

  查看或修改持久化配置（写入 ~/.lid-awake/state.json）。
  合盖保活期间默认自动熄屏（1 分钟）并锁屏，可通过以下配置项调整或关闭。

子命令:
  config get                               查看当前持久策略与配置
  config set min-battery <5..95>           设置 --on battery 下的低电量暂停阈值（%，默认 20）
  config set display-sleep <0..180>        设置合盖后多久熄灭屏幕（分钟，默认 1；0 = 不主动熄灭）
  config set lock-on-lid-close <on|off>    设置合盖时是否自动锁屏（默认 on）
  config set thermal-guardrail <on|off>    设置温度护栏开关（默认 on：trapping 及以上关闭并锁定；off 不告警不阻断，适合无人值守远程场景）

Flags:
  -h, --help    显示帮助信息

示例:
  lid-awake config get
  lid-awake config set min-battery 30
  lid-awake config set display-sleep 2
  lid-awake config set display-sleep 0
  lid-awake config set lock-on-lid-close off
  lid-awake config set thermal-guardrail off

说明:
  - 修改 min-battery / display-sleep / lock-on-lid-close 不会解除已触发的温度护栏锁定态（需待设备降温后运行 lid-awake enable）。
  - 将 thermal-guardrail 设为 off 会清除既有内存锁定态但不自动 enable；关闭强制护栏后需自行保证物理散热。
`,
		install: `sudo lid-awake install [--idempotent]

  安装并启动 root LaunchDaemon（com.lid-awake.daemon），将后台服务二进制原子部署至
  /Library/Application Support/lid-awake/lid-awake，快照安装前 displaysleep 并使日常命令免密运行。

Flags:
  --idempotent  幂等安装模式：若后台服务已在运行则安全跳过重载（零写入）；仅确认未加载时才执行安装
  -h, --help    显示帮助信息

示例:
  sudo lid-awake install
  sudo lid-awake install --idempotent

说明:
  - 仅支持 Apple Silicon macOS，需管理员权限（sudo），默认处于关闭状态（enabled=false；display-sleep=1、lock-on-lid-close=on）。
  - 重复执行 sudo lid-awake install 会保留既有 original_display_sleep 与 ~/.lid-awake/state.json。
  - 内置温度护栏（热压力达到 trapping 及以上自动关闭防睡、还原 displaysleep 并锁定，不自动恢复）。
`,
		uninstall: `sudo lid-awake uninstall

  强制恢复默认合盖睡眠（pmset -a disablesleep 0）与安装前 displaysleep，并卸载后台服务与状态文件。

Flags:
  -h, --help    显示帮助信息

示例:
  sudo lid-awake uninstall
`,
		completion: `lid-awake completion <bash|zsh|fish>

  生成静态 shell 命令行补全脚本并输出到标准输出（不查询系统状态、不需要 root、不自动修改用户配置文件）。

参数:
  <bash|zsh|fish>  目标 shell（严格小写：bash、zsh 或 fish）

Flags:
  -h, --help       显示帮助信息

示例:
  # zsh（写入 fpath 持久化）
  mkdir -p ~/.zsh/completions && lid-awake completion zsh > ~/.zsh/completions/_lid-awake
  # zsh（当前会话临时生效，需先执行 autoload -Uz compinit && compinit）
  autoload -Uz compinit && compinit && eval "$(lid-awake completion zsh)"

  # bash（当前会话临时生效）
  source <(lid-awake completion bash)

  # fish（写入 completions 目录持久化）
  mkdir -p ~/.config/fish/completions && lid-awake completion fish > ~/.config/fish/completions/lid-awake.fish

说明:
  - 脚本内容为纯静态生成、与语言环境变量无关；按 Tab 补全不会连接 daemon 或执行系统探测。
  - 手动卸载时直接删除对应补全文件或移除 shell 配置文件中的加载行即可。
`,
		version: `lid-awake version

  输出版本号、Git Commit、构建日期及目标平台。

示例:
  lid-awake version
`,
		upgrade: `lid-awake upgrade [tag]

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
`,
		daemon: `lid-awake daemon [flags]

  内部服务入口：由 macOS LaunchDaemon 以 root 身份运行，维护状态机与 UDS 服务。

示例:
  lid-awake daemon
`,
		reset: `lid-awake reset

  重置配置（MVP 暂未开放，计划于 v2 提供）。

示例:
  lid-awake disable
`,
	},

	LanguageTraditionalChinese: {
		root: `lid-awake - 讓 Apple Silicon MacBook 合上螢幕蓋後保持運作、不進入睡眠

用法:
  lid-awake <command> [flags]

可用命令:
  enable     開啟持久合蓋防睡策略（預設僅接電源生效，合蓋預設熄屏並鎖屏）
  disable    關閉持久合蓋防睡策略，恢復預設合蓋睡眠
  run        在指定命令執行期間暫時保活（支援 --detach 與租約級策略覆寫）
  lease      查看或停止目前活躍的 run 保活租約（lease list / lease stop）
  status     查看目前合蓋是否會睡眠、供電/電量、熄屏/鎖屏狀態與活躍保活任務
  config     查看或修改持久設定（min-battery / display-sleep / lock-on-lid-close / thermal-guardrail）
  install    安裝並啟動背景服務（需要 sudo）
  uninstall  恢復預設合蓋睡眠與原始 displaysleep 並解除安裝背景服務（需要 sudo）
  completion 產生 bash / zsh / fish 靜態命令列補全腳本（不修改使用者設定檔）
  version    顯示版本與建置資訊
  upgrade    從 GitHub Release 自行更新或回退至指定版本（別名：update）
  help       顯示命令說明

範例:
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

說明:
  - --for 不傳 = 一直生效直到 disable。
  - run 不能帶 --for，定時保活請使用 enable --for；單次任務如需暫時覆寫供電/熄屏/鎖屏策略，可在 run -- 前傳 --on / --display-sleep / --lock-on-lid-close。
  - 合蓋保活期間預設自動熄屏（1 分鐘）並鎖屏，可透過 config set display-sleep / lock-on-lid-close 調整或關閉。
  - 溫度護欄：熱壓力達到 trapping 及以上自動關閉防睡、還原 displaysleep 並鎖定（不自動恢復，需降溫後重新 enable）。
  - 使用 "lid-awake help <command>" 或 "lid-awake <command> --help" 查看子命令詳情。
`,
		enable: `lid-awake enable [flags]

  合上蓋子後不進入睡眠。預設僅在接電源時生效，拔掉電源後暫時失效，
  接回電源後自動恢復。合蓋保活期間預設自動熄屏（1 分鐘）並鎖屏。

Flags:
  --on <ac|battery>   在哪種供電下生效（預設 ac）
                        ac       僅接電源時生效
                        battery  插電和電池供電都生效；電池電量低於下限（預設 20%）
                                 自動暫停，充回 +5%（預設 25%）自動恢復
  --for <duration>    生效多久，到期自動失效（不傳 = 一直生效直到 disable）
                        例：30m / 2h / 1h30m
  -h, --help          顯示說明資訊

範例:
  lid-awake enable                     僅接電源生效，一直生效直到 disable
  lid-awake enable --on battery        插電和電池供電都生效
  lid-awake enable --for 2h            2 小時後自動失效

說明:
  - --for 不傳 = 一直生效直到 disable。
  - run 不能帶 --for，定時保活請使用 enable --for；單次任務如需暫時覆寫供電/熄屏/鎖屏策略，可在 run -- 前傳 --on / --display-sleep / --lock-on-lid-close。
  - 合蓋熄屏與鎖屏預設開啟，可透過 lid-awake config set display-sleep / lock-on-lid-close 調整或關閉。
  - 溫度護欄：熱壓力達到 trapping 及以上自動關閉防睡、還原 displaysleep 並鎖定（不自動恢復，需降溫後重新 enable）；仍請保持裝置通風良好。
`,
		disable: `lid-awake disable

  關閉持久合蓋防睡策略，恢復預設合蓋睡眠並還原顯示器睡眠設定
  （保留 on、min-battery、display-sleep、lock-on-lid-close 與 thermal-guardrail 設定）。

Flags:
  -h, --help    顯示說明資訊

範例:
  lid-awake disable

說明:
  - 若目前仍有活躍的 run 保活任務，任務結束前仍由租約維持防睡，結束後恢復睡眠。
  - 若目前無活躍 run 租約且處於溫度護欄鎖定態，disable 會清除記憶體鎖定態（保持關閉）。
`,
		run: `lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]

  在指定命令執行期間保持合蓋不睡眠，命令結束或異常終止後自動釋放保活。
  子程序以目前使用者身分執行；預設前景執行，傳 --detach 可脫離終端背景執行。
  可透過租約級 flag 為本次任務暫時覆寫供電、合蓋熄屏或鎖屏策略，任務結束後自動回收，不修改全域設定。

Flags:
  --detach                        背景模式：脫離控制終端（SSH 登出/終端關閉不中斷任務與保活），
                                  stdout/stderr 寫入 ~/.lid-awake/logs/run-<lease_id>.log
  --on <ac|battery>               僅本次租約的供電生效條件（預設繼承全域設定）
                                    ac       僅接電源時生效
                                    battery  插電和電池供電都生效（仍受全域低電量護欄保護）
  --display-sleep <0..180>        僅本次租約的合蓋熄屏時長（分鐘，0 = 不主動熄滅；預設繼承全域設定）
  --lock-on-lid-close <on|off>    僅本次租約合蓋時是否自動鎖屏（預設繼承全域設定）
  -h, --help                      顯示說明資訊

範例:
  lid-awake run -- make -j8
  lid-awake run --on battery --display-sleep 0 -- make -j8
  lid-awake run --detach -- rsync -av ./data remote:/backup
  lid-awake run --detach --on battery --lock-on-lid-close off -- ./long-job.sh

說明:
  - run 僅申請記憶體暫時租約，不修改 ~/.lid-awake/state.json 中的持久策略（--for 不傳 = 一直生效直到 disable）。
  - run 不能帶 --for（誤帶傳回退出碼 2），定時保活請使用 enable --for。
  - 低電量護欄（min-battery）與溫度護欄（trapping 及以上鎖定關閉）始終全域生效，不可透過 run 租約覆寫；未傳租約級 flag 時繼承全域設定。
  - 活躍租約可透過 lid-awake lease list 查看、lid-awake lease stop <lease_id> 停止。
  - 溫度護欄觸發後不自動恢復，需待裝置降溫後重新執行 lid-awake enable。
`,
		lease: `lid-awake lease <list|stop> [args...]

  查看或停止目前活躍的 run 保活租約。

子命令:
  lease list [--json]      列出目前活躍的 run 租約（含 PID、日誌路徑與租約級策略覆寫）
  lease stop <lease_id>    依 lease_id 釋放指定租約並終止對應 wrapper/子程序

Flags:
  -h, --help               顯示說明資訊

範例:
  lid-awake lease list
  lid-awake lease list --json
  lid-awake lease stop lease-2

說明:
  - lease stop 僅允許停止目前使用者自己的租約（或由 root 執行）。
`,
		status: `lid-awake status [--verbose] [--json]

  查看目前合蓋後是否會睡眠、電源與盒蓋簡況及生效條件；異常、非就緒或活躍任務會自動顯示，
  傳入 --verbose 可查看完整 7 項細節。

Flags:
  --verbose     輸出完整狀態（含就緒的合蓋熄屏/鎖屏細節、空保活任務列與已關閉的溫度護欄詳情）
  --json        以穩定 JSON Schema（schema_version=1）輸出完整狀態
  -h, --help    顯示說明資訊

範例:
  lid-awake status
  lid-awake status --verbose
  lid-awake status --json

說明:
  - 預設僅輸出核心結論（去除括號內解釋與排障細節）；存在活躍保活任務，或熄屏/鎖屏非就緒異常、溫度護欄告警/降級時自動顯示簡要狀態。
  - 溫度護欄預設在熱壓力達到 trapping 及以上觸發鎖定保護（不自動恢復）。
`,
		config: `lid-awake config <get|set> [key] [value]

  查看或修改持久化設定（寫入 ~/.lid-awake/state.json）。
  合蓋保活期間預設自動熄屏（1 分鐘）並鎖屏，可透過以下設定項調整或關閉。

子命令:
  config get                               查看目前持久策略與設定
  config set min-battery <5..95>           設定 --on battery 下的低電量暫停閾值（%，預設 20）
  config set display-sleep <0..180>        設定合蓋後多久熄滅螢幕（分鐘，預設 1；0 = 不主動熄滅）
  config set lock-on-lid-close <on|off>    設定合蓋時是否自動鎖屏（預設 on）
  config set thermal-guardrail <on|off>    設定溫度護欄開關（預設 on：trapping 及以上關閉並鎖定；off 不告警不阻斷，適合無人值守遠端場景）

Flags:
  -h, --help    顯示說明資訊

範例:
  lid-awake config get
  lid-awake config set min-battery 30
  lid-awake config set display-sleep 2
  lid-awake config set display-sleep 0
  lid-awake config set lock-on-lid-close off
  lid-awake config set thermal-guardrail off

說明:
  - 修改 min-battery / display-sleep / lock-on-lid-close 不會解除已觸發的溫度護欄鎖定態（需待裝置降溫後執行 lid-awake enable）。
  - 將 thermal-guardrail 設為 off 會清除既有記憶體鎖定態但不自動 enable；關閉強制護欄後需自行保證物理散熱。
`,
		install: `sudo lid-awake install [--idempotent]

  安裝並啟動 root LaunchDaemon（com.lid-awake.daemon），將背景服務二進位檔原子部署至
  /Library/Application Support/lid-awake/lid-awake，快照安裝前 displaysleep 並使日常命令免密碼執行。

Flags:
  --idempotent  冪等安裝模式：若背景服務已在執行則安全略過重載（零寫入）；僅確認未載入時才執行安裝
  -h, --help    顯示說明資訊

範例:
  sudo lid-awake install
  sudo lid-awake install --idempotent

說明:
  - 僅支援 Apple Silicon macOS，需管理員權限（sudo），預設處於關閉狀態（enabled=false；display-sleep=1、lock-on-lid-close=on）。
  - 重複執行 sudo lid-awake install 會保留既有 original_display_sleep 與 ~/.lid-awake/state.json。
  - 內建溫度護欄（熱壓力達到 trapping 及以上自動關閉防睡、還原 displaysleep 並鎖定，不自動恢復）。
`,
		uninstall: `sudo lid-awake uninstall

  強制恢復預設合蓋睡眠（pmset -a disablesleep 0）與安裝前 displaysleep，並解除安裝背景服務與狀態檔。

Flags:
  -h, --help    顯示說明資訊

範例:
  sudo lid-awake uninstall
`,
		completion: `lid-awake completion <bash|zsh|fish>

  產生靜態 shell 命令列補全腳本並輸出至標準輸出（不查詢系統狀態、不需要 root、不自動修改使用者設定檔）。

參數:
  <bash|zsh|fish>  目標 shell（嚴格小寫：bash、zsh 或 fish）

Flags:
  -h, --help       顯示說明資訊

範例:
  # zsh（寫入 fpath 持久化）
  mkdir -p ~/.zsh/completions && lid-awake completion zsh > ~/.zsh/completions/_lid-awake
  # zsh（目前工作階段暫時生效，需先執行 autoload -Uz compinit && compinit）
  autoload -Uz compinit && compinit && eval "$(lid-awake completion zsh)"

  # bash（目前工作階段暫時生效）
  source <(lid-awake completion bash)

  # fish（寫入 completions 目錄持久化）
  mkdir -p ~/.config/fish/completions && lid-awake completion fish > ~/.config/fish/completions/lid-awake.fish

說明:
  - 腳本內容為純靜態產生且與語系環境變數無關；按 Tab 補全不會連線 daemon 或執行系統探測。
  - 手動移除時直接刪除對應補全檔或移除 shell 設定檔中的載入行即可。
`,
		version: `lid-awake version

  輸出版本號、Git Commit、建置日期及目標平台。

範例:
  lid-awake version
`,
		upgrade: `lid-awake upgrade [tag]

  從 GitHub Release（fimreal/lid-awake）查詢目標版本、驗證 SHA256SUMS 並原子替換目前二進位檔，
  同時在同目錄保留 .bak 舊版本副本以便回退（支援別名 update）。

參數:
  [tag]         選填，指定目標版本標籤（如 v0.2.0），支援升級與降級回退；
                不傳時預設查詢最新穩定 Release

Flags:
  -h, --help    顯示說明資訊

範例:
  lid-awake upgrade
  lid-awake upgrade v0.2.0

說明:
  - 若透過 Homebrew 安裝，請使用 brew upgrade lid-awake 升級。
  - 升級不會修改 ~/.lid-awake 設定與狀態，也不會自動執行 sudo lid-awake install。
  - 若升級期間背景服務正在執行，升級後會提示手動重啟 daemon 以切換至新版本。
  - Release 產物目前僅做 ad-hoc 簽章（未公證），首次執行若遇 Gatekeeper 攔截，
    請按右鍵開啟或執行：xattr -d com.apple.quarantine <二進位檔路徑>
`,
		daemon: `lid-awake daemon [flags]

  內部服務入口：由 macOS LaunchDaemon 以 root 身分執行，維護狀態機與 UDS 服務。

範例:
  lid-awake daemon
`,
		reset: `lid-awake reset

  重設設定（MVP 暫未開放，計畫於 v2 提供）。

範例:
  lid-awake disable
`,
	},

	LanguageEnglish: {
		root: `lid-awake - keep your Apple Silicon MacBook awake with the lid closed

Usage:
  lid-awake <command> [flags]

Commands:
  enable     Enable persistent lid-closed keep-awake policy (AC power only by default; dims and locks screen on lid close)
  disable    Disable persistent keep-awake policy and restore default lid-close sleep
  run        Keep awake temporarily while a command runs (supports --detach and per-lease policy overrides)
  lease      List or stop active run keep-awake leases (lease list / lease stop)
  status     Show whether closing the lid will sleep, power/battery, display-sleep/lock status, and active leases
  config     View or update persistent settings (min-battery / display-sleep / lock-on-lid-close / thermal-guardrail)
  install    Install and start the background LaunchDaemon (requires sudo)
  uninstall  Restore default lid-close sleep and original displaysleep, then uninstall the service (requires sudo)
  completion Generate static shell completion script for bash, zsh, or fish (stdout only)
  version    Show version and build information
  upgrade    Self-update or roll back to a specified GitHub Release version (alias: update)
  help       Show command help

Examples:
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

Notes:
  - Omitting --for stays active indefinitely until disable.
  - run cannot take --for; use enable --for for timed keep-awake. To override power/display-sleep/lock policy for a single run, pass --on / --display-sleep / --lock-on-lid-close before --.
  - Display sleep (1 minute) and screen lock on lid close are enabled by default; adjust or disable via config set display-sleep / lock-on-lid-close.
  - Thermal guardrail: when thermal pressure reaches trapping or above, keep-awake is automatically disabled, displaysleep is restored, and keep-awake stays locked off (no auto-recovery; run enable after cooling down).
  - Run "lid-awake help <command>" or "lid-awake <command> --help" for subcommand details.
`,
		enable: `lid-awake enable [flags]

  Prevent sleep when the lid is closed. By default this applies only on AC power,
  pauses when unplugged, and resumes automatically when reconnected. Display sleep
  (1 minute) and screen lock on lid close are enabled by default.

Flags:
  --on <ac|battery>   Power source condition (default: ac)
                        ac       Active only on AC power
                        battery  Active on both AC and battery power; pauses automatically below
                                 min-battery (default 20%) and resumes at +5% (default 25%)
  --for <duration>    Auto-expire after duration (omitting --for stays active until disable)
                        Examples: 30m / 2h / 1h30m
  -h, --help          Show help information

Examples:
  lid-awake enable                     Active on AC power only, stays active until disable
  lid-awake enable --on battery        Active on both AC and battery power
  lid-awake enable --for 2h            Automatically expires after 2 hours

Notes:
  - Omitting --for stays active indefinitely until disable.
  - run cannot take --for; use enable --for for timed keep-awake. To temporarily override power/display-sleep/lock policy for a single command, pass --on / --display-sleep / --lock-on-lid-close before run --.
  - Display sleep and screen lock on lid close are enabled by default; adjust or disable with lid-awake config set display-sleep / lock-on-lid-close.
  - Thermal guardrail: when thermal pressure reaches trapping or above, keep-awake is automatically disabled, displaysleep is restored, and keep-awake stays locked off (no auto-recovery; run enable after cooling down). Keep the Mac well ventilated.
`,
		disable: `lid-awake disable

  Disable the persistent lid-closed keep-awake policy, restore default lid-close sleep,
  and restore display sleep settings (preserving on, min-battery, display-sleep, lock-on-lid-close, and thermal-guardrail).

Flags:
  -h, --help    Show help information

Examples:
  lid-awake disable

Notes:
  - If any run keep-awake leases are still active, keep-awake remains active until those tasks finish.
  - If no run leases are active and the thermal guardrail is locked, disable clears the in-memory thermal lock (keeping keep-awake off).
`,
		run: `lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]

  Keep the Mac awake while the specified command runs, releasing keep-awake automatically when it exits.
  The child process runs as the current user; runs in foreground by default, or pass --detach to run in the background.
  Per-lease flags temporarily override power, display-sleep, or screen-lock policy for this run without modifying global config.

Flags:
  --detach                        Background mode: detach from controlling terminal (survives SSH logout/terminal close),
                                  writing stdout/stderr to ~/.lid-awake/logs/run-<lease_id>.log
  --on <ac|battery>               Power source condition for this lease only (default: inherit global config)
                                    ac       Active only on AC power
                                    battery  Active on both AC and battery power (global low-battery guardrail still applies)
  --display-sleep <0..180>        Lid-closed display sleep timeout for this lease in minutes (0 = do not dim; default: inherit global)
  --lock-on-lid-close <on|off>    Whether to lock screen on lid close for this lease (default: inherit global)
  -h, --help                      Show help information

Examples:
  lid-awake run -- make -j8
  lid-awake run --on battery --display-sleep 0 -- make -j8
  lid-awake run --detach -- rsync -av ./data remote:/backup
  lid-awake run --detach --on battery --lock-on-lid-close off -- ./long-job.sh

Notes:
  - run acquires an in-memory lease only and never modifies persistent policy in ~/.lid-awake/state.json (omitting --for stays active until disable).
  - run cannot take --for (exits with code 2); use enable --for for timed keep-awake.
  - The low-battery guardrail (min-battery) and thermal guardrail (locked off at trapping or above) always apply globally and cannot be overridden by run leases; omitted per-lease flags inherit global settings.
  - Inspect active leases with lid-awake lease list and stop them with lid-awake lease stop <lease_id>.
  - Once triggered, the thermal guardrail does not auto-recover; wait for the device to cool down and run lid-awake enable.
`,
		lease: `lid-awake lease <list|stop> [args...]

  List or stop active run keep-awake leases.

Subcommands:
  lease list [--json]      List active run leases (including PID, log path, and per-lease policy overrides)
  lease stop <lease_id>    Release the specified lease and terminate its wrapper/child process

Flags:
  -h, --help               Show help information

Examples:
  lid-awake lease list
  lid-awake lease list --json
  lid-awake lease stop lease-2

Notes:
  - lease stop only allows stopping leases owned by the current user (or when run as root).
`,
		status: `lid-awake status [--verbose] [--json]

  Show whether closing the lid will sleep, power/lid summary, and active policy.
  Non-ready/error states and active leases appear automatically; pass --verbose for all details.

Flags:
  --verbose     Show full status details (including ready display-sleep/lock details, empty leases, and off guardrail state)
  --json        Output full status in stable JSON Schema (schema_version=1)
  -h, --help    Show help information

Examples:
  lid-awake status
  lid-awake status --verbose
  lid-awake status --json

Notes:
  - Default output shows core conclusions without parenthetical diagnostic details; active leases, non-ready/abnormal display-sleep or lock states, and thermal alerts/degradation appear as concise lines automatically.
  - Thermal guardrail triggers and locks at trapping or above with no auto-recovery.
`,
		config: `lid-awake config <get|set> [key] [value]

  View or modify persistent settings (stored in ~/.lid-awake/state.json).
  Display sleep (1 minute) and screen lock on lid close are enabled by default and can be configured below.

Subcommands:
  config get                               Show current persistent policy and settings
  config set min-battery <5..95>           Set low-battery pause threshold for --on battery (%, default 20)
  config set display-sleep <0..180>        Set display sleep timeout after lid close (minutes, default 1; 0 = do not dim)
  config set lock-on-lid-close <on|off>    Set whether to lock screen automatically on lid close (default on)
  config set thermal-guardrail <on|off>    Toggle thermal guardrail (default on: locks off at trapping or above; off disables warnings and forced sleep)

Flags:
  -h, --help    Show help information

Examples:
  lid-awake config get
  lid-awake config set min-battery 30
  lid-awake config set display-sleep 2
  lid-awake config set display-sleep 0
  lid-awake config set lock-on-lid-close off
  lid-awake config set thermal-guardrail off

Notes:
  - Updating min-battery / display-sleep / lock-on-lid-close does not clear a triggered thermal guardrail lock (wait for the device to cool down and run lid-awake enable).
  - Setting thermal-guardrail to off clears any existing in-memory thermal lock without auto-enabling; ensure adequate physical cooling when disabled.
`,
		install: `sudo lid-awake install [--idempotent]

  Install and start the root LaunchDaemon (com.lid-awake.daemon), atomically deploy the daemon binary
  to /Library/Application Support/lid-awake/lid-awake, snapshot pre-install displaysleep,
  and allow daily commands to run without sudo.

Flags:
  --idempotent  Idempotent mode: skip reload with zero writes if the daemon is already running; install only when confirmed not loaded
  -h, --help    Show help information

Examples:
  sudo lid-awake install
  sudo lid-awake install --idempotent

Notes:
  - Supports Apple Silicon macOS only, requires administrator privileges (sudo), and starts disabled by default (enabled=false; display-sleep=1, lock-on-lid-close=on).
  - Re-running sudo lid-awake install preserves existing original_display_sleep and ~/.lid-awake/state.json.
  - Built-in thermal guardrail (automatically disables keep-awake, restores displaysleep, and locks off at trapping or above with no auto-recovery).
`,
		uninstall: `sudo lid-awake uninstall

  Force-restore default lid-close sleep (pmset -a disablesleep 0) and pre-install displaysleep,
  then uninstall the background daemon and state files.

Flags:
  -h, --help    Show help information

Examples:
  sudo lid-awake uninstall
`,
		completion: `lid-awake completion <bash|zsh|fish>

  Generate a static shell completion script to stdout (no system probes, no root required, never modifies dotfiles).

Arguments:
  <bash|zsh|fish>  Target shell (lowercase only: bash, zsh, or fish)

Flags:
  -h, --help       Show help information

Examples:
  # zsh (persist in fpath)
  mkdir -p ~/.zsh/completions && lid-awake completion zsh > ~/.zsh/completions/_lid-awake
  # zsh (current session; requires compinit first)
  autoload -Uz compinit && compinit && eval "$(lid-awake completion zsh)"

  # bash (current session)
  source <(lid-awake completion bash)

  # fish (persist in completions directory)
  mkdir -p ~/.config/fish/completions && lid-awake completion fish > ~/.config/fish/completions/lid-awake.fish

Notes:
  - Output is deterministic and locale-independent; pressing Tab never connects to the daemon or probes system state.
  - To uninstall manually, remove the generated completion file or the line added to your shell config.
`,
		version: `lid-awake version

  Print version, Git commit, build date, and target platform.

Examples:
  lid-awake version
`,
		upgrade: `lid-awake upgrade [tag]

  Fetch the target release from GitHub Releases (fimreal/lid-awake), verify SHA256SUMS, and atomically
  replace the current binary while keeping a .bak backup alongside it for rollback (alias: update).

Arguments:
  [tag]         Optional target release tag (e.g. v0.2.0) for upgrading or rolling back;
                defaults to the latest stable release when omitted

Flags:
  -h, --help    Show help information

Examples:
  lid-awake upgrade
  lid-awake upgrade v0.2.0

Notes:
  - If installed via Homebrew, upgrade using: brew upgrade lid-awake
  - Upgrading never modifies ~/.lid-awake config/state and does not run sudo lid-awake install automatically.
  - If the background daemon is running during upgrade, you will be prompted to restart it manually.
  - Release artifacts are currently ad-hoc signed (not notarized); if blocked by Gatekeeper on first run,
    right-click to open or run: xattr -d com.apple.quarantine <binary-path>
`,
		daemon: `lid-awake daemon [flags]

  Internal service entry point: run as root by macOS LaunchDaemon to manage state reconciliation and the UDS server.

Examples:
  lid-awake daemon
`,
		reset: `lid-awake reset

  Reset configuration (not yet available in MVP; planned for v2).

Examples:
  lid-awake disable
`,
	},

	LanguageJapanese: {
		root: `lid-awake - Apple Silicon MacBook の蓋を閉じてもスリープせず動作を継続

使い方:
  lid-awake <command> [flags]

利用可能なコマンド:
  enable     永続的な蓋閉じスリープ防止ポリシーを有効化（既定は AC 電源時のみ有効、蓋を閉じると画面消灯・ロック）
  disable    永続的なスリープ防止ポリシーを無効化し、既定の蓋閉じスリープへ戻す
  run        指定コマンドの実行中のみ一時的にスリープ防止（--detach とリース単位ポリシー上書きに対応）
  lease      実行中の run スリープ防止リースを確認・停止（lease list / lease stop）
  status     現在の蓋閉じスリープ有無、電源/バッテリー、画面消灯/ロック状態、実行中リースを表示
  config     永続設定の確認・変更（min-battery / display-sleep / lock-on-lid-close / thermal-guardrail）
  install    バックグラウンドサービスをインストールして起動（sudo が必要）
  uninstall  既定の蓋閉じスリープと元の displaysleep を復元し、サービスをアンインストール（sudo が必要）
  completion bash / zsh / fish 用の静的シェル補完スクリプトを標準出力へ生成
  version    バージョンとビルド情報を表示
  upgrade    GitHub Release から自動更新または指定バージョンへロールバック（別名: update）
  help       コマンドのヘルプを表示

例:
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

説明:
  - --for を省略すると disable するまで継続して有効になります。
  - run には --for を指定できません。期限付きで有効にする場合は enable --for を使用してください。単発タスクの電源/画面消灯/ロック設定を上書きするには run -- の前に --on / --display-sleep / --lock-on-lid-close を指定します。
  - 蓋閉じスリープ防止中は既定で自動画面消灯（1 分）と画面ロックが有効です。config set display-sleep / lock-on-lid-close で変更・無効化できます。
  - 温度ガードレール: 熱負荷が trapping 以上に達するとスリープ防止を自動無効化し、displaysleep を復元してロックします（自動再開なし、冷却後に再度 enable が必要）。
  - サブコマンドの詳細は "lid-awake help <command>" または "lid-awake <command> --help" を参照してください。
`,
		enable: `lid-awake enable [flags]

  蓋を閉じてもスリープしないようにします。既定では AC 電源接続時のみ有効で、
  電源を外すと一時停止し、再接続すると自動で再開します。蓋閉じ中は既定で画面消灯（1 分）と画面ロックを行います。

フラグ:
  --on <ac|battery>   有効にする電源条件（既定: ac）
                        ac       AC 電源接続時のみ有効
                        battery  AC 電源・バッテリー駆動の両方で有効。バッテリー残量が下限（既定 20%）を下回ると
                                 自動一時停止し、+5%（既定 25%）まで充電されると自動再開
  --for <duration>    有効期間（期限到達で自動無効化。--for 省略時は disable まで継続有効）
                        例: 30m / 2h / 1h30m
  -h, --help          ヘルプを表示

例:
  lid-awake enable                     AC 電源接続時のみ有効（disable まで継続）
  lid-awake enable --on battery        AC 電源・バッテリー駆動の両方で有効
  lid-awake enable --for 2h            2 時間後に自動無効化

説明:
  - --for を省略すると disable するまで継続して有効になります。
  - run には --for を指定できません。期限付きで有効にする場合は enable --for を使用してください。単発タスクの電源/画面消灯/ロック設定を一時上書きするには run -- の前に --on / --display-sleep / --lock-on-lid-close を指定します。
  - 蓋閉じ時の画面消灯・ロックは既定で有効です。lid-awake config set display-sleep / lock-on-lid-close で変更・無効化できます。
  - 温度ガードレール: 熱負荷が trapping 以上に達するとスリープ防止を自動無効化し、displaysleep を復元してロックします（自動再開なし、冷却後に再度 enable が必要）。通気の良い環境で使用してください。
`,
		disable: `lid-awake disable

  永続的な蓋閉じスリープ防止ポリシーを無効化し、既定の蓋閉じスリープと画面スリープ設定を復元します
  （on、min-battery、display-sleep、lock-on-lid-close、thermal-guardrail の設定値は保持されます）。

フラグ:
  -h, --help    ヘルプを表示

例:
  lid-awake disable

説明:
  - 実行中の run スリープ防止タスクが残っている場合、タスク終了まではリースによりスリープ防止が継続し、終了後にスリープへ戻ります。
  - 実行中 run リースがなく温度ガードレールでロック中の場合、disable はメモリ上のロック状態を解除します（無効のまま維持）。
`,
		run: `lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]

  指定コマンドの実行中のみ蓋閉じスリープを防止し、コマンド終了または異常終了時に自動で解除します。
  子プロセスは現在のユーザー権限で実行されます。既定はフォアグラウンド実行、--detach で端末から切り離してバックグラウンド実行できます。
  リース単位フラグで今回のタスクのみ電源・画面消灯・ロック設定を一時上書きでき、終了後に自動回収されグローバル設定は変更しません。

フラグ:
  --detach                        バックグラウンドモード: 制御端末から切り離し（SSH 切断・端末終了でもタスクとスリープ防止を継続）、
                                  stdout/stderr を ~/.lid-awake/logs/run-<lease_id>.log へ記録
  --on <ac|battery>               このリースのみの電源条件（既定: グローバル設定を継承）
                                    ac       AC 電源接続時のみ有効
                                    battery  AC 電源・バッテリー駆動の両方で有効（グローバル低バッテリー保護は継続適用）
  --display-sleep <0..180>        このリースのみの蓋閉じ画面消灯時間（分、0 = 消灯制御しない。既定: グローバル設定を継承）
  --lock-on-lid-close <on|off>    このリースのみの蓋閉じ時自動ロック有無（既定: グローバル設定を継承）
  -h, --help                      ヘルプを表示

例:
  lid-awake run -- make -j8
  lid-awake run --on battery --display-sleep 0 -- make -j8
  lid-awake run --detach -- rsync -av ./data remote:/backup
  lid-awake run --detach --on battery --lock-on-lid-close off -- ./long-job.sh

説明:
  - run はメモリ上の一時リースのみ取得し、~/.lid-awake/state.json の永続ポリシーは変更しません（--for 省略時は disable まで継続有効）。
  - run には --for を指定できません（誤指定時は終了コード 2）。期限付き有効化には enable --for を使用してください。
  - 低バッテリー保護（min-battery）と温度ガードレール（trapping 以上でロック無効化）は常にグローバル適用され、run リースでは上書きできません。未指定のリースフラグはグローバル設定を継承します。
  - 実行中リースは lid-awake lease list で確認、lid-awake lease stop <lease_id> で停止できます。
  - 温度ガードレールが作動すると自動再開しません。デバイスの冷却後に lid-awake enable を再実行してください。
`,
		lease: `lid-awake lease <list|stop> [args...]

  実行中の run スリープ防止リースを確認または停止します。

サブコマンド:
  lease list [--json]      実行中の run リース一覧を表示（PID、ログパス、リース単位ポリシー上書きを含む）
  lease stop <lease_id>    指定 lease_id のリースを解放し、対応する wrapper/子プロセスを終了

フラグ:
  -h, --help               ヘルプを表示

例:
  lid-awake lease list
  lid-awake lease list --json
  lid-awake lease stop lease-2

説明:
  - lease stop は現在のユーザー自身のリース（または root 実行時）のみ停止できます。
`,
		status: `lid-awake status [--verbose] [--json]

  現在蓋を閉じるとスリープするか、電源・蓋の概要と適用条件を表示します。
  非待機・異常状態や実行中リースは自動で表示され、--verbose で全 7 項目の詳細を表示できます。

フラグ:
  --verbose     詳細表示（待機中の画面消灯・ロック詳細、空のリース行、無効時の温度ガードレール詳細を含む）
  --json        安定した JSON Schema（schema_version=1）で完全な状態を出力
  -h, --help    ヘルプを表示

例:
  lid-awake status
  lid-awake status --verbose
  lid-awake status --json

説明:
  - 既定は括弧内の補足や診断詳細を省いた簡潔表示です。実行中リース、画面消灯・ロックの非待機/異常、または温度ガードレールの警告・フォールバック・高熱負荷がある場合のみ簡潔な 1 行を自動表示します。
  - 温度ガードレールは trapping 以上でロック保護が作動し自動再開しません。
`,
		config: `lid-awake config <get|set> [key] [value]

  永続設定（~/.lid-awake/state.json）の確認または変更を行います。
  蓋閉じスリープ防止中は既定で自動画面消灯（1 分）と画面ロックが有効で、以下の設定で調整・無効化できます。

サブコマンド:
  config get                               現在の永続ポリシーと設定を表示
  config set min-battery <5..95>           --on battery 時の低バッテリー一時停止しきい値を設定（%、既定 20）
  config set display-sleep <0..180>        蓋を閉じてから画面を消灯するまでの時間を設定（分、既定 1、0 = 消灯制御しない）
  config set lock-on-lid-close <on|off>    蓋を閉じた際に自動で画面ロックするかを設定（既定 on）
  config set thermal-guardrail <on|off>    温度ガードレールを設定（既定 on: trapping 以上で無効化・ロック、off は警告・強制停止なし）

フラグ:
  -h, --help    ヘルプを表示

例:
  lid-awake config get
  lid-awake config set min-battery 30
  lid-awake config set display-sleep 2
  lid-awake config set display-sleep 0
  lid-awake config set lock-on-lid-close off
  lid-awake config set thermal-guardrail off

説明:
  - min-battery / display-sleep / lock-on-lid-close の変更では作動済みの温度ガードレールロックは解除されません（冷却後に lid-awake enable を実行してください）。
  - thermal-guardrail を off にすると既存のメモリ上ロックは解除されますが自動で enable にはなりません。無効時は物理的な放熱環境を確保してください。
`,
		install: `sudo lid-awake install [--idempotent]

  root LaunchDaemon（com.lid-awake.daemon）をインストールして起動し、バックグラウンドバイナリを
  /Library/Application Support/lid-awake/lid-awake へアトミック配備して、インストール前の displaysleep を記録します。

フラグ:
  --idempotent  冪等モード: サービス稼働中は書き込み・再読み込みを行わず安全にスキップし、未ロード確認時のみインストール
  -h, --help    ヘルプを表示

例:
  sudo lid-awake install
  sudo lid-awake install --idempotent

説明:
  - Apple Silicon macOS のみ対応し、管理者権限（sudo）が必要です。初期状態は無効（enabled=false、display-sleep=1、lock-on-lid-close=on）です。
  - sudo lid-awake install を再実行しても既存の original_display_sleep と ~/.lid-awake/state.json は保持されます。
  - 温度ガードレール内蔵（熱負荷が trapping 以上でスリープ防止を自動無効化・displaysleep 復元・ロックし、自動再開しません）。
`,
		uninstall: `sudo lid-awake uninstall

  既定の蓋閉じスリープ（pmset -a disablesleep 0）とインストール前の displaysleep を強制復元し、バックグラウンドサービスと状態ファイルを削除します。

フラグ:
  -h, --help    ヘルプを表示

例:
  sudo lid-awake uninstall
`,
		completion: `lid-awake completion <bash|zsh|fish>

  静的シェル補完スクリプトを標準出力へ生成します（システム状態照会なし、root 不要、dotfiles 未変更）。

引数:
  <bash|zsh|fish>  対象シェル（小文字のみ: bash、zsh、fish）

フラグ:
  -h, --help       ヘルプを表示

例:
  # zsh（fpath に保存して永続化）
  mkdir -p ~/.zsh/completions && lid-awake completion zsh > ~/.zsh/completions/_lid-awake
  # zsh（現在のセッションのみ有効化、事前に compinit が必要）
  autoload -Uz compinit && compinit && eval "$(lid-awake completion zsh)"

  # bash（現在のセッションのみ有効化）
  source <(lid-awake completion bash)

  # fish（completions ディレクトリへ保存）
  mkdir -p ~/.config/fish/completions && lid-awake completion fish > ~/.config/fish/completions/lid-awake.fish

説明:
  - 出力スクリプトはロケールに依存しない決定論的な静的テキストです。Tab 補完時に daemon 接続やシステム探査は行いません。
  - 手動アンインストール時は補完ファイルまたはシェル設定ファイルの読み込み行を削除してください。
`,
		version: `lid-awake version

  バージョン、Git コミット、ビルド日時、ターゲットプラットフォームを表示します。

例:
  lid-awake version
`,
		upgrade: `lid-awake upgrade [tag]

  GitHub Release（fimreal/lid-awake）から対象バージョンを取得し、SHA256SUMS を検証して現在のバイナリをアトミック置換します。
  ロールバック用に同ディレクトリへ .bak バックアップを残します（別名: update）。

引数:
  [tag]         任意。対象バージョンタグ（例: v0.2.0）を指定して更新またはダウングレード可能。
                省略時は最新の安定 Release を取得

フラグ:
  -h, --help    ヘルプを表示

例:
  lid-awake upgrade
  lid-awake upgrade v0.2.0

説明:
  - Homebrew 経由でインストールした場合は brew upgrade lid-awake を使用してください。
  - 更新時に ~/.lid-awake の設定・状態は変更せず、sudo lid-awake install も自動実行しません。
  - バックグラウンドサービス稼働中に更新した場合、新バージョン反映のため手動再起動の案内が表示されます。
  - Release バイナリは現在 ad-hoc 署名（未公証）です。初回実行時に Gatekeeper でブロックされた場合は、
    右クリックで開くか次を実行してください: xattr -d com.apple.quarantine <バイナリパス>
`,
		daemon: `lid-awake daemon [flags]

  内部サービスエントリポイント: macOS LaunchDaemon から root 権限で起動され、状態調整と UDS サーバーを管理します。

例:
  lid-awake daemon
`,
		reset: `lid-awake reset

  設定を初期化します（MVP では未提供、v2 で提供予定）。

例:
  lid-awake disable
`,
	},

	LanguageKorean: {
		root: `lid-awake - Apple Silicon MacBook 덮개를 닫아도 잠들지 않고 계속 실행

사용법:
  lid-awake <command> [flags]

사용 가능한 명령:
  enable     지속적인 덮개 닫힘 잠자기 방지 정책 활성화 (기본은 AC 전원 연결 시에만 적용, 덮개를 닫으면 화면 끄기 및 잠금)
  disable    지속적인 잠자기 방지 정책을 비활성화하고 기본 덮개 잠자기로 복원
  run        지정 명령 실행 중에만 일시적으로 깨어 있음 유지 (--detach 및 리스별 정책 재정의 지원)
  lease      현재 활성 run 유지 리스 조회 또는 중지 (lease list / lease stop)
  status     덮개를 닫을 때 잠자기 여부, 전원/배터리, 화면 끄기/잠금 상태 및 활성 리스 확인
  config     영구 설정 조회 또는 변경 (min-battery / display-sleep / lock-on-lid-close / thermal-guardrail)
  install    백그라운드 서비스 설치 및 시작 (sudo 필요)
  uninstall  기본 덮개 잠자기 및 원래 displaysleep 복원 후 백그라운드 서비스 제거 (sudo 필요)
  completion bash / zsh / fish 용 정적 셸 자동 완성 스크립트를 표준 출력으로 생성
  version    버전 및 빌드 정보 출력
  upgrade    GitHub Release에서 자체 업데이트 또는 지정 버전으로 롤백 (별칭: update)
  help       명령 도움말 표시

예시:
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

설명:
  - --for 를 생략하면 disable 할 때까지 계속 유지됩니다.
  - run 에는 --for 를 사용할 수 없습니다. 시간 제한 유지는 enable --for 를 사용하세요. 단일 작업의 전원/화면 끄기/잠금 정책을 임시로 덮어쓰려면 run -- 앞에 --on / --display-sleep / --lock-on-lid-close 를 전달하세요.
  - 덮개 유지 중에는 기본적으로 자동 화면 끄기(1분)와 화면 잠금이 활성화되며, config set display-sleep / lock-on-lid-close 로 조정하거나 끌 수 있습니다.
  - 온도 가드레일: 발열 압력이 trapping 이상에 도달하면 잠자기 방지를 자동 해제하고 displaysleep 을 복원한 뒤 잠금 유지합니다(자동 복구 안 함, 냉각 후 enable 재실행 필요).
  - 하위 명령 세부 정보는 "lid-awake help <command>" 또는 "lid-awake <command> --help" 로 확인하세요.
`,
		enable: `lid-awake enable [flags]

  덮개를 닫아도 잠자기에 들지 않도록 합니다. 기본값은 AC 전원 연결 시에만 적용되며,
  전원을 분리하면 일시 중지되고 다시 연결하면 자동으로 재개됩니다. 덮개 유지 중 기본으로 화면 끄기(1분) 및 잠금이 적용됩니다.

플래그:
  --on <ac|battery>   적용할 전원 조건 (기본값: ac)
                        ac       AC 전원 연결 시에만 적용
                        battery  AC 전원과 배터리 구동 모두에서 적용; 배터리 잔량이 하한(기본 20%) 미만이면
                                 자동 일시 중지되고 +5%(기본 25%)까지 충전되면 자동 재개
  --for <duration>    유지 기간 (만료 시 자동 해제; --for 생략 시 disable 까지 계속 유지)
                        예: 30m / 2h / 1h30m
  -h, --help          도움말 표시

예시:
  lid-awake enable                     AC 전원 연결 시에만 적용, disable 까지 계속 유지
  lid-awake enable --on battery        AC 전원과 배터리 구동 모두에서 적용
  lid-awake enable --for 2h            2시간 후 자동 만료

설명:
  - --for 를 생략하면 disable 할 때까지 계속 유지됩니다.
  - run 에는 --for 를 사용할 수 없습니다. 시간 제한 유지는 enable --for 를 사용하세요. 단일 작업의 전원/화면 끄기/잠금 정책을 임시 덮어쓰려면 run -- 앞에 --on / --display-sleep / --lock-on-lid-close 를 전달하세요.
  - 덮개 화면 끄기와 잠금은 기본 활성화되어 있으며 lid-awake config set display-sleep / lock-on-lid-close 로 조정하거나 끌 수 있습니다.
  - 온도 가드레일: 발열 압력이 trapping 이상에 도달하면 잠자기 방지를 자동 해제하고 displaysleep 을 복원한 뒤 잠금 유지합니다(자동 복구 안 함, 냉각 후 enable 재실행 필요). 통풍이 잘되는 환경에서 사용하세요.
`,
		disable: `lid-awake disable

  지속적인 덮개 잠자기 방지 정책을 비활성화하고 기본 덮개 잠자기 및 디스플레이 잠자기 설정을 복원합니다
  (on, min-battery, display-sleep, lock-on-lid-close, thermal-guardrail 설정은 유지됩니다).

플래그:
  -h, --help    도움말 표시

예시:
  lid-awake disable

설명:
  - 활성 run 유지 작업이 남아 있으면 해당 작업이 끝날 때까지 리스에 의해 잠자기 방지가 유지되고, 종료 후 잠자기로 복원됩니다.
  - 활성 run 리스가 없고 온도 가드레일 잠금 상태인 경우, disable 은 메모리 내 잠금 상태를 해제합니다(비활성 유지).
`,
		run: `lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]

  지정 명령이 실행되는 동안 덮개를 닫아도 잠들지 않도록 유지하고, 명령이 종료되거나 비정상 종료되면 자동으로 해제합니다.
  자식 프로세스는 현재 사용자 권한으로 실행됩니다. 기본은 포그라운드 실행이며, --detach 로 터미널에서 분리해 백그라운드 실행할 수 있습니다.
  리스별 플래그로 이번 작업에만 전원·화면 끄기·잠금 정책을 임시 덮어쓸 수 있으며, 종료 시 자동 회수되어 전역 설정을 바꾸지 않습니다.

플래그:
  --detach                        백그라운드 모드: 제어 터미널에서 분리 (SSH 로그아웃/터미널 종료에도 작업과 유지 계속),
                                  stdout/stderr 를 ~/.lid-awake/logs/run-<lease_id>.log 에 기록
  --on <ac|battery>               이번 리스에만 적용할 전원 조건 (기본값: 전역 설정 상속)
                                    ac       AC 전원 연결 시에만 적용
                                    battery  AC 전원과 배터리 구동 모두에서 적용 (전역 저배터리 보호는 계속 적용)
  --display-sleep <0..180>        이번 리스에만 적용할 덮개 화면 끄기 시간 (분, 0 = 끄기 제어 안 함; 기본값: 전역 설정 상속)
  --lock-on-lid-close <on|off>    이번 리스에만 적용할 덮개 닫힘 시 자동 잠금 여부 (기본값: 전역 설정 상속)
  -h, --help                      도움말 표시

예시:
  lid-awake run -- make -j8
  lid-awake run --on battery --display-sleep 0 -- make -j8
  lid-awake run --detach -- rsync -av ./data remote:/backup
  lid-awake run --detach --on battery --lock-on-lid-close off -- ./long-job.sh

설명:
  - run 은 메모리 내 임시 리스만 획득하며 ~/.lid-awake/state.json 의 영구 정책을 수정하지 않습니다 (--for 생략 시 disable 까지 계속 유지).
  - run 에는 --for 를 사용할 수 없습니다 (오입력 시 종료 코드 2). 시간 제한 유지는 enable --for 를 사용하세요.
  - 저배터리 보호(min-battery)와 온도 가드레일(trapping 이상에서 잠금 해제)은 항상 전역 적용되며 run 리스로 재정의할 수 없습니다. 생략된 리스 플래그는 전역 설정을 상속합니다.
  - 활성 리스는 lid-awake lease list 로 확인하고 lid-awake lease stop <lease_id> 로 중지할 수 있습니다.
  - 온도 가드레일이 작동하면 자동 복구되지 않으므로 기기가 식은 뒤 lid-awake enable 을 다시 실행하세요.
`,
		lease: `lid-awake lease <list|stop> [args...]

  현재 활성 run 유지 리스를 조회하거나 중지합니다.

하위 명령:
  lease list [--json]      활성 run 리스 목록 출력 (PID, 로그 경로, 리스별 정책 재정의 포함)
  lease stop <lease_id>    지정 lease_id 의 리스를 해제하고 해당 wrapper/자식 프로세스를 종료

플래그:
  -h, --help               도움말 표시

예시:
  lid-awake lease list
  lid-awake lease list --json
  lid-awake lease stop lease-2

설명:
  - lease stop 은 현재 사용자 본인의 리스(또는 root 실행 시)만 중지할 수 있습니다.
`,
		status: `lid-awake status [--verbose] [--json]

  현재 덮개를 닫으면 잠자기에 드는지 여부, 전원/덮개 요약과 적용 조건을 확인합니다.
  비대기·이상 상태나 활성 리스는 자동으로 표시되며, --verbose 로 전체 7개 항목을 볼 수 있습니다.

플래그:
  --verbose     전체 상세 출력 (대기 중인 화면 끄기/잠금 세부 정보, 빈 리스 항목, 꺼진 온도 가드레일 정보 포함)
  --json        안정적인 JSON Schema (schema_version=1)로 전체 상태 출력
  -h, --help    도움말 표시

예시:
  lid-awake status
  lid-awake status --verbose
  lid-awake status --json

설명:
  - 기본 출력은 괄호 안의 설명·진단 정보를 제외한 핵심 결론만 표시하며, 활성 리스, 화면 끄기/잠금 비대기·이상, 또는 온도 가드레일 경고·폴백·고발열 상태일 때만 간략한 한 줄을 자동 표시합니다.
  - 온도 가드레일은 trapping 이상에서 잠금 보호가 작동하며 자동 복구하지 않습니다.
`,
		config: `lid-awake config <get|set> [key] [value]

  영구 설정(~/.lid-awake/state.json)을 조회하거나 변경합니다.
  덮개 유지 중 기본으로 자동 화면 끄기(1분)와 화면 잠금이 활성화되며 아래 항목으로 조정하거나 끌 수 있습니다.

하위 명령:
  config get                               현재 영구 정책 및 설정 조회
  config set min-battery <5..95>           --on battery 시 저배터리 일시 중지 임계값 설정 (%, 기본 20)
  config set display-sleep <0..180>        덮개를 닫은 뒤 화면 끄기 시간 설정 (분, 기본 1; 0 = 끄기 제어 안 함)
  config set lock-on-lid-close <on|off>    덮개를 닫을 때 자동 화면 잠금 여부 설정 (기본 on)
  config set thermal-guardrail <on|off>    온도 가드레일 설정 (기본 on: trapping 이상에서 해제·잠금; off 는 경고·강제 잠자기 없음)

플래그:
  -h, --help    도움말 표시

예시:
  lid-awake config get
  lid-awake config set min-battery 30
  lid-awake config set display-sleep 2
  lid-awake config set display-sleep 0
  lid-awake config set lock-on-lid-close off
  lid-awake config set thermal-guardrail off

설명:
  - min-battery / display-sleep / lock-on-lid-close 변경으로는 작동된 온도 가드레일 잠금 상태가 해제되지 않습니다(냉각 후 lid-awake enable 실행 필요).
  - thermal-guardrail 을 off 로 설정하면 기존 메모리 잠금이 해제되지만 자동 enable 되지는 않으며, 물리적 방열을 직접 확보해야 합니다.
`,
		install: `sudo lid-awake install [--idempotent]

  root LaunchDaemon(com.lid-awake.daemon)을 설치하고 시작하며, 백그라운드 바이너리를
  /Library/Application Support/lid-awake/lid-awake 에 원자적으로 배포하고 설치 전 displaysleep 을 스냅샷합니다.

플래그:
  --idempotent  멱등 모드: 서비스가 이미 실행 중이면 쓰기/재로드 없이 안전하게 건너뛰고 미로드 확인 시에만 설치
  -h, --help    도움말 표시

예시:
  sudo lid-awake install
  sudo lid-awake install --idempotent

설명:
  - Apple Silicon macOS만 지원하며 관리자 권한(sudo)이 필요합니다. 초기 상태는 비활성화(enabled=false, display-sleep=1, lock-on-lid-close=on)입니다.
  - sudo lid-awake install 을 다시 실행해도 기존 original_display_sleep 과 ~/.lid-awake/state.json 이 유지됩니다.
  - 내장 온도 가드레일 포함(발열 압력이 trapping 이상이면 잠자기 방지를 자동 해제하고 displaysleep 복원 후 잠금, 자동 복구 안 함).
`,
		uninstall: `sudo lid-awake uninstall

  기본 덮개 잠자기(pmset -a disablesleep 0)와 설치 전 displaysleep 을 강제 복원하고 백그라운드 서비스 및 상태 파일을 제거합니다.

플래그:
  -h, --help    도움말 표시

예시:
  sudo lid-awake uninstall
`,
		completion: `lid-awake completion <bash|zsh|fish>

  정적 셸 자동 완성 스크립트를 표준 출력으로 생성합니다 (시스템 상태 조회 없음, root 불필요, 사용자 설정 파일 미수정).

인수:
  <bash|zsh|fish>  대상 셸 (소문자만 허용: bash, zsh, fish)

플래그:
  -h, --help       도움말 표시

예시:
  # zsh (fpath 에 저장하여 영구 적용)
  mkdir -p ~/.zsh/completions && lid-awake completion zsh > ~/.zsh/completions/_lid-awake
  # zsh (현재 세션에만 적용; 먼저 compinit 실행 필요)
  autoload -Uz compinit && compinit && eval "$(lid-awake completion zsh)"

  # bash (현재 세션에만 적용)
  source <(lid-awake completion bash)

  # fish (completions 디렉터리에 저장)
  mkdir -p ~/.config/fish/completions && lid-awake completion fish > ~/.config/fish/completions/lid-awake.fish

설명:
  - 출력 스크립트는 로케일에 무관한 결정적 정적 텍스트이며, Tab 완성 시 daemon 연결이나 시스템 조회를 수행하지 않습니다.
  - 수동 제거 시 생성한 완성 파일 또는 셸 설정 파일의 로드 구문을 삭제하세요.
`,
		version: `lid-awake version

  버전, Git 커밋, 빌드 날짜 및 대상 플랫폼을 출력합니다.

예시:
  lid-awake version
`,
		upgrade: `lid-awake upgrade [tag]

  GitHub Release(fimreal/lid-awake)에서 대상 버전을 조회하고 SHA256SUMS 를 검증한 뒤 현재 바이너리를 원자적으로 교체합니다.
  롤백을 위해 같은 디렉터리에 .bak 백업을 보존합니다 (별칭: update).

인수:
  [tag]         선택 사항. 대상 버전 태그(예: v0.2.0)를 지정해 업그레이드하거나 롤백할 수 있습니다.
                생략 시 최신 안정 Release 를 조회합니다.

플래그:
  -h, --help    도움말 표시

예시:
  lid-awake upgrade
  lid-awake upgrade v0.2.0

설명:
  - Homebrew로 설치한 경우 brew upgrade lid-awake 를 사용하세요.
  - 업그레이드는 ~/.lid-awake 설정과 상태를 수정하지 않으며 sudo lid-awake install 을 자동 실행하지 않습니다.
  - 백그라운드 서비스 실행 중 업그레이드하면 새 버전 적용을 위해 수동 재시작 안내가 표시됩니다.
  - Release 아티팩트는 현재 ad-hoc 서명(미공증) 상태입니다. 최초 실행 시 Gatekeeper에 차단되면
    우클릭하여 열거나 다음을 실행하세요: xattr -d com.apple.quarantine <바이너리 경로>
`,
		daemon: `lid-awake daemon [flags]

  내부 서비스 진입점: macOS LaunchDaemon이 root 권한으로 실행하며 상태 조정과 UDS 서버를 관리합니다.

예시:
  lid-awake daemon
`,
		reset: `lid-awake reset

  설정을 초기화합니다 (MVP에서는 아직 미지원, v2 제공 예정).

예시:
  lid-awake disable
`,
	},
}

func helpBundleFor(lang Language) helpBundle {
	if b, ok := helpBundles[lang]; ok {
		return b
	}
	return helpBundles[LanguageEnglish]
}

// CommandHelp returns the localized help text for a command (or root when empty)
// using the current process locale.
func CommandHelp(cmd string) (string, error) {
	return CommandHelpFor(CurrentLanguage(), cmd)
}

// CommandHelpFor returns the help text for a command in the given language.
func CommandHelpFor(lang Language, cmd string) (string, error) {
	b := helpBundleFor(lang)
	switch cmd {
	case "", "help":
		return b.root, nil
	case "enable":
		return b.enable, nil
	case "disable":
		return b.disable, nil
	case "run":
		return b.run, nil
	case "lease":
		return b.lease, nil
	case "status":
		return b.status, nil
	case "config":
		return b.config, nil
	case "install":
		return b.install, nil
	case "uninstall":
		return b.uninstall, nil
	case "completion":
		return b.completion, nil
	case "version":
		return b.version, nil
	case "upgrade", "update":
		return b.upgrade, nil
	case "daemon":
		return b.daemon, nil
	case "reset":
		return b.reset, nil
	default:
		return "", fmt.Errorf(catalogFor(lang).ErrUnknownCommandHelp, cmd)
	}
}
