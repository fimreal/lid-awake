package menubar

import "git.epurs.com/agentteams/lid-awake/internal/cli"

type menuCatalog struct {
	HeadlessUnsupported        string
	StartupRootNotAllowed      string
	StartupSessionUserMismatch string

	HeaderWillNotSleep             string
	HeaderWillSleep                string
	HeaderUnknownDaemonStopped     string
	HeaderUnknownUnauthorized      string
	HeaderSessionInactive          string
	HeaderSuffixIndefinite         string
	HeaderSuffixRemainingFmt       string
	HeaderSuffixLeasesOnlyFmt      string
	HeaderSuffixPolicyAndLeasesFmt    string
	HeaderSuffixRemainingAndLeasesFmt string

	EnvSummaryFmt     string
	PowerAC           string
	PowerBattery      string
	PowerUnknown      string
	LidOpen           string
	LidClosed         string
	LidUnknown        string
	ExternalConnected string
	ExternalNone      string
	ExternalUnknown   string

	PolicyDisplaySleepFmt       string
	PolicyLockFmt               string
	PolicyExternalSkipped       string
	PolicyThermalGuardrailOff   string
	DisplaySleepOff             string
	DisplaySleepMinutesStateFmt string
	LockOn                      string
	LockOff                     string
	LockOnStateFmt              string
	StateArmed                  string
	StateActive                 string
	StateInactive               string
	StateSkippedExternal        string
	StateError                  string

	NoticeThermalLocked              string
	NoticeThermalLockedRestoreFailedFmt string
	NoticeStateNotLoaded             string
	NoticeUnauthorized               string
	NoticeOnBattery                  string
	NoticeLowBatteryFmt              string
	NoticeExpired                    string
	NoticeConfigDriftRecovered       string
	NoticeConfigDriftFailed          string
	NoticeSleepNotRestoredFmt        string
	NoticeDisplaySleepError          string
	NoticeDisplaySleepDrift          string
	NoticeLockFallbackWarning        string
	NoticeLockFailed                 string
	NoticeDisabledIdle               string
	NoticeDisabledLeasesActiveFmt    string
	NoticeDisabledLeasesPausedFmt    string
	NoticeLeaseForbiddenFmt          string
	NoticeLeaseNotFoundFmt           string
	NoticeActionFailedFmt            string

	ReasonOnBattery   string
	ReasonLowBattery  string
	ReasonThermal     string
	ReasonConfigDrift string
	ReasonExpired     string
	ReasonUnknown     string

	CopyInstallTitle           string
	EnableAC                   string
	EnableBattery              string
	EnableACThermalUnlock      string
	EnableBatteryThermalUnlock string
	TimedMenuTitle             string
	TimedDurationLabels        map[string]string
	Disable                    string
	LeasesNone                 string
	LeasesHeaderFmt            string
	LeaseModeForeground        string
	LeaseModeBackground        string
	StopLease                  string
	RefreshNow                 string
	QuitMenuBar                string

	A11yThermalLocked              string
	A11yThermalLockedRestoreFailed string
	A11yDegradedOffline            string
	A11yDegradedStateNotLoaded     string
	A11yDegradedUnauthorized       string
	A11ySessionInactive            string
	A11yWarning                    string
	A11yEnabled                    string
	A11yDisabled                   string
	TooltipWithLeasesFmt           string

	DurationLessThanMin  string
	DurationHoursMinsFmt string
	DurationHoursFmt     string
	DurationMinsFmt      string
}

// HeadlessErrorMessage returns the localized spec §7.2 error message when WindowServer is unreachable.
func HeadlessErrorMessage(lang cli.Language) string {
	return menuCatalogFor(lang).HeadlessUnsupported
}

func menuCatalogFor(lang cli.Language) *menuCatalog {
	if c, ok := menuCatalogs[lang]; ok {
		return c
	}
	return menuCatalogs[cli.LanguageEnglish]
}

var menuCatalogs = map[cli.Language]*menuCatalog{
	cli.LanguageSimplifiedChinese: {
		HeadlessUnsupported:        "环境不支持：当前会话无可用 macOS 图形桌面（WindowServer 不可达），请改用 CLI 命令（如 lid-awake status）。",
		StartupRootNotAllowed:      "权限拒绝：菜单栏 GUI 仅允许以普通控制台用户运行，禁止以 root 身份启动；后台服务安装请使用 sudo lid-awake install。",
		StartupSessionUserMismatch: "权限拒绝：当前进程用户与图形桌面会话用户不一致，已拒绝启动菜单栏 GUI。",

		HeaderWillNotSleep:                "合盖后：不会睡眠",
		HeaderWillSleep:                   "合盖后：会睡眠",
		HeaderUnknownDaemonStopped:        "合盖后：未知（后台服务未运行）",
		HeaderUnknownUnauthorized:         "合盖后：未知（本地身份校验失败）",
		HeaderSessionInactive:             "当前桌面会话非活动",
		HeaderSuffixIndefinite:            "（持久开启）",
		HeaderSuffixRemainingFmt:          "（剩余 %s）",
		HeaderSuffixLeasesOnlyFmt:         "（%d 个活跃任务）",
		HeaderSuffixPolicyAndLeasesFmt:    "（持久 + %d 个任务）",
		HeaderSuffixRemainingAndLeasesFmt: "（剩余 %s + %d 个任务）",

		EnvSummaryFmt:     "电源：%s %d%% · 盒盖：%s · 外接屏：%s · 热压力：%s",
		PowerAC:           "AC",
		PowerBattery:      "电池",
		PowerUnknown:      "未知",
		LidOpen:           "打开",
		LidClosed:         "合上",
		LidUnknown:        "未知",
		ExternalConnected: "已连接",
		ExternalNone:      "无",
		ExternalUnknown:   "未知",

		PolicyDisplaySleepFmt:       "熄屏：%s",
		PolicyLockFmt:               "锁屏：%s",
		PolicyExternalSkipped:       "外接屏已连接（已跳过合盖熄屏与锁屏）",
		PolicyThermalGuardrailOff:   "温度护栏：已关闭（不告警不阻断，请注意物理散热）",
		DisplaySleepOff:             "不主动熄灭",
		DisplaySleepMinutesStateFmt: "%d 分钟（%s）",
		LockOn:                      "开启",
		LockOff:                     "已关闭",
		LockOnStateFmt:              "开启（%s）",
		StateArmed:                  "就绪",
		StateActive:                 "生效中",
		StateInactive:               "未激活",
		StateSkippedExternal:        "已跳过（外接屏）",
		StateError:                  "异常",

		NoticeThermalLocked:                 "! 温度护栏已触发并锁定（需降温后重新开启）",
		NoticeThermalLockedRestoreFailedFmt: "! 温度护栏已锁定，但恢复系统睡眠失败，请手动执行：%s",
		NoticeStateNotLoaded:                "! 用户配置未就绪（按安全默认运行，登录后自动加载）",
		NoticeUnauthorized:                  "! 无法验证当前本地用户身份（LOCAL_PEERCRED 校验失败）",
		NoticeOnBattery:                     "! 仅插电生效，当前电池供电已暂挂",
		NoticeLowBatteryFmt:                 "! 电池电量过低（%d%% < %d%%），已暂停保活（充至 %d%% 恢复）",
		NoticeExpired:                       "定时保活已到期",
		NoticeConfigDriftRecovered:          "! 检测到系统睡眠配置漂移，已自动恢复",
		NoticeConfigDriftFailed:             "! 检测到系统睡眠配置漂移且自动恢复失败",
		NoticeSleepNotRestoredFmt:           "! 策略已关闭但系统睡眠未恢复，请手动执行：%s",
		NoticeDisplaySleepError:             "! 合盖熄屏设置异常，请运行 lid-awake status 查看",
		NoticeDisplaySleepDrift:             "! 检测到显示睡眠设置漂移",
		NoticeLockFallbackWarning:           "! 合盖锁屏已回退熄屏，请检查系统锁屏密码延迟设置",
		NoticeLockFailed:                    "! 最近一次合盖锁屏失败，请检查系统锁屏设置",
		NoticeDisabledIdle:                  "持久策略未开启",
		NoticeDisabledLeasesActiveFmt:       "持久策略已关闭，仍有 %d 个 run 租约正在保活",
		NoticeDisabledLeasesPausedFmt:       "持久策略已关闭；当前有 %d 个 run 租约，但因%s已暂停保活",
		NoticeLeaseForbiddenFmt:             "! 权限不足：租约 %s 不属于当前用户（需管理员终端执行 sudo lid-awake lease stop）",
		NoticeLeaseNotFoundFmt:              "租约 %s 已结束或不存在",
		NoticeActionFailedFmt:               "! 操作失败（错误码：%s）",

		ReasonOnBattery:   "电池供电",
		ReasonLowBattery:  "低电量护栏",
		ReasonThermal:     "温度护栏锁定",
		ReasonConfigDrift: "配置漂移",
		ReasonExpired:     "定时到期",
		ReasonUnknown:     "护栏暂停",

		CopyInstallTitle:           "复制安装命令：sudo lid-awake install",
		EnableAC:                   "开启持久防睡（仅接电源）",
		EnableBattery:              "开启持久防睡（插电及电池）",
		EnableACThermalUnlock:      "解除温度锁定并重新开启（仅接电源）",
		EnableBatteryThermalUnlock: "解除温度锁定并重新开启（插电及电池）",
		TimedMenuTitle:             "定时开启",
		TimedDurationLabels: map[string]string{
			"30m": "30 分钟",
			"1h":  "1 小时",
			"2h":  "2 小时",
			"4h":  "4 小时",
		},
		Disable:             "关闭持久防睡",
		LeasesNone:          "活跃保活任务：无",
		LeasesHeaderFmt:     "活跃保活任务（%d）",
		LeaseModeForeground: "前台",
		LeaseModeBackground: "后台",
		StopLease:           "停止该租约",
		RefreshNow:          "立即刷新状态",
		QuitMenuBar:         "退出菜单栏图标（不影响后台保活）",

		A11yThermalLocked:              "Lid Awake：温度护栏已锁定，合盖将会睡眠",
		A11yThermalLockedRestoreFailed: "Lid Awake：温度护栏已锁定，但系统睡眠恢复失败，合盖仍不会睡眠",
		A11yDegradedOffline:            "Lid Awake：后台服务未运行，合盖睡眠状态未知",
		A11yDegradedStateNotLoaded:     "Lid Awake：用户配置未就绪，按安全默认运行",
		A11yDegradedUnauthorized:       "Lid Awake：本地身份校验失败，状态未知",
		A11ySessionInactive:            "Lid Awake：当前会话非活动",
		A11yWarning:                    "Lid Awake：保活状态存在告警或护栏暂挂",
		A11yEnabled:                    "Lid Awake：合盖防睡已生效",
		A11yDisabled:                   "Lid Awake：已关闭，合盖将会睡眠",
		TooltipWithLeasesFmt:           "%s（%d 个活跃任务）",

		DurationLessThanMin:  "<1 分钟",
		DurationHoursMinsFmt: "%d 小时 %d 分",
		DurationHoursFmt:     "%d 小时",
		DurationMinsFmt:      "%d 分钟",
	},

	cli.LanguageTraditionalChinese: {
		HeadlessUnsupported:        "環境不支援：目前工作階段無可用 macOS 圖形桌面（無法連線 WindowServer），請改用 CLI 指令（例如 lid-awake status）。",
		StartupRootNotAllowed:      "權限拒絕：選單列 GUI 僅允許以一般控制台使用者執行，禁止以 root 身分啟動；背景服務安裝請使用 sudo lid-awake install。",
		StartupSessionUserMismatch: "權限拒絕：目前程序使用者與圖形桌面工作階段使用者不一致，已拒絕啟動選單列 GUI。",

		HeaderWillNotSleep:                "闔蓋後：不會睡眠",
		HeaderWillSleep:                   "闔蓋後：會睡眠",
		HeaderUnknownDaemonStopped:        "闔蓋後：未知（背景服務未執行）",
		HeaderUnknownUnauthorized:         "闔蓋後：未知（本機身分驗證失敗）",
		HeaderSessionInactive:             "目前桌面工作階段非作用中",
		HeaderSuffixIndefinite:            "（持久開啟）",
		HeaderSuffixRemainingFmt:          "（剩餘 %s）",
		HeaderSuffixLeasesOnlyFmt:         "（%d 個作用中任務）",
		HeaderSuffixPolicyAndLeasesFmt:    "（持久 + %d 個任務）",
		HeaderSuffixRemainingAndLeasesFmt: "（剩餘 %s + %d 個任務）",

		EnvSummaryFmt:     "電源：%s %d%% · 螢幕上蓋：%s · 外接螢幕：%s · 熱壓力：%s",
		PowerAC:           "AC",
		PowerBattery:      "電池",
		PowerUnknown:      "未知",
		LidOpen:           "開啟",
		LidClosed:         "闔上",
		LidUnknown:        "未知",
		ExternalConnected: "已連接",
		ExternalNone:      "無",
		ExternalUnknown:   "未知",

		PolicyDisplaySleepFmt:       "熄屏：%s",
		PolicyLockFmt:               "鎖定：%s",
		PolicyExternalSkipped:       "已連接外接螢幕（已略過闔蓋熄屏與鎖定）",
		PolicyThermalGuardrailOff:   "溫度護欄：已關閉（不告警不阻斷，請注意實體散熱）",
		DisplaySleepOff:             "不主動熄滅",
		DisplaySleepMinutesStateFmt: "%d 分鐘（%s）",
		LockOn:                      "開啟",
		LockOff:                     "已關閉",
		LockOnStateFmt:              "開啟（%s）",
		StateArmed:                  "就緒",
		StateActive:                 "生效中",
		StateInactive:               "未啟用",
		StateSkippedExternal:        "已略過（外接螢幕）",
		StateError:                  "異常",

		NoticeThermalLocked:                 "! 溫度護欄已觸發並鎖定（請降溫後重新開啟）",
		NoticeThermalLockedRestoreFailedFmt: "! 溫度護欄已鎖定，但恢復系統睡眠失敗，請手動執行：%s",
		NoticeStateNotLoaded:                "! 使用者設定尚未就緒（暫以安全預設執行）",
		NoticeUnauthorized:                  "! 無法驗證目前本機使用者身分（LOCAL_PEERCRED 驗證失敗）",
		NoticeOnBattery:                     "! 僅插電生效，目前電池供電已暫停",
		NoticeLowBatteryFmt:                 "! 電池電量過低（%d%% < %d%%），已暫停保活（充至 %d%% 恢復）",
		NoticeExpired:                       "定時保活已到期",
		NoticeConfigDriftRecovered:          "! 偵測到系統睡眠設定漂移，已自動恢復",
		NoticeConfigDriftFailed:             "! 偵測到系統睡眠設定漂移且自動恢復失敗",
		NoticeSleepNotRestoredFmt:           "! 策略已關閉但系統睡眠未恢復，請手動執行：%s",
		NoticeDisplaySleepError:             "! 闔蓋熄屏設定異常，請執行 lid-awake status 查看",
		NoticeDisplaySleepDrift:             "! 偵測到顯示睡眠設定漂移",
		NoticeLockFallbackWarning:           "! 闔蓋鎖定已回退熄屏，請檢查系統鎖定密碼延遲設定",
		NoticeLockFailed:                    "! 最近一次闔蓋鎖定失敗，請檢查系統鎖定設定",
		NoticeDisabledIdle:                  "持久策略未開啟",
		NoticeDisabledLeasesActiveFmt:       "持久策略已關閉，仍有 %d 個 run 租約正在保活",
		NoticeDisabledLeasesPausedFmt:       "持久策略已關閉；目前有 %d 個 run 租約，但因%s已暫停保活",
		NoticeLeaseForbiddenFmt:             "! 權限不足：租約 %s 不屬於目前使用者（需管理員於終端執行 sudo lid-awake lease stop）",
		NoticeLeaseNotFoundFmt:              "租約 %s 已結束或不存在",
		NoticeActionFailedFmt:               "! 操作失敗（錯誤碼：%s）",

		ReasonOnBattery:   "電池供電",
		ReasonLowBattery:  "低電量護欄",
		ReasonThermal:     "溫度護欄鎖定",
		ReasonConfigDrift: "設定漂移",
		ReasonExpired:     "定時到期",
		ReasonUnknown:     "護欄暫停",

		CopyInstallTitle:           "複製安裝指令：sudo lid-awake install",
		EnableAC:                   "開啟持久防睡（僅插電）",
		EnableBattery:              "開啟持久防睡（插電與電池）",
		EnableACThermalUnlock:      "解除溫度鎖定並重新開啟（僅插電）",
		EnableBatteryThermalUnlock: "解除溫度鎖定並重新開啟（插電與電池）",
		TimedMenuTitle:             "定時開啟",
		TimedDurationLabels: map[string]string{
			"30m": "30 分鐘",
			"1h":  "1 小時",
			"2h":  "2 小時",
			"4h":  "4 小時",
		},
		Disable:             "關閉持久防睡",
		LeasesNone:          "作用中保活任務：無",
		LeasesHeaderFmt:     "作用中保活任務（%d）",
		LeaseModeForeground: "前景",
		LeaseModeBackground: "背景",
		StopLease:           "停止此租約",
		RefreshNow:          "立即重新整理狀態",
		QuitMenuBar:         "結束選單列圖示（不影響背景保活）",

		A11yThermalLocked:              "Lid Awake：溫度護欄已鎖定，闔蓋將會睡眠",
		A11yThermalLockedRestoreFailed: "Lid Awake：溫度護欄已鎖定，但恢復系統睡眠失敗，闔蓋仍不會睡眠",
		A11yDegradedOffline:            "Lid Awake：背景服務未執行，闔蓋睡眠狀態未知",
		A11yDegradedStateNotLoaded:     "Lid Awake：使用者設定尚未就緒，暫以安全預設執行",
		A11yDegradedUnauthorized:       "Lid Awake：本機身分驗證失敗，狀態未知",
		A11ySessionInactive:            "Lid Awake：目前工作階段非作用中",
		A11yWarning:                    "Lid Awake：保活狀態有警告或護欄暫停",
		A11yEnabled:                    "Lid Awake：闔蓋防睡已生效",
		A11yDisabled:                   "Lid Awake：已關閉，闔蓋將會睡眠",
		TooltipWithLeasesFmt:           "%s（%d 個作用中任務）",

		DurationLessThanMin:  "<1 分鐘",
		DurationHoursMinsFmt: "%d 小時 %d 分",
		DurationHoursFmt:     "%d 小時",
		DurationMinsFmt:      "%d 分鐘",
	},

	cli.LanguageEnglish: {
		HeadlessUnsupported:        "Environment unsupported: no macOS graphical desktop session (WindowServer unavailable). Use CLI commands instead (e.g., lid-awake status).",
		StartupRootNotAllowed:      "Permission denied: the menu bar GUI must run as a non-privileged console user, never as root. Use sudo lid-awake install to manage the daemon.",
		StartupSessionUserMismatch: "Permission denied: process user does not match the graphical desktop session user; refusing to start menu bar GUI.",

		HeaderWillNotSleep:                "On lid close: stays awake",
		HeaderWillSleep:                   "On lid close: sleeps normally",
		HeaderUnknownDaemonStopped:        "On lid close: unknown (background service not running)",
		HeaderUnknownUnauthorized:         "On lid close: unknown (local peer auth failed)",
		HeaderSessionInactive:             "Desktop session inactive",
		HeaderSuffixIndefinite:            " (until disabled)",
		HeaderSuffixRemainingFmt:          " (%s left)",
		HeaderSuffixLeasesOnlyFmt:         " (%d active task(s))",
		HeaderSuffixPolicyAndLeasesFmt:    " (policy + %d task(s))",
		HeaderSuffixRemainingAndLeasesFmt: " (%s left + %d task(s))",

		EnvSummaryFmt:     "Power: %s %d%% · Lid: %s · External display: %s · Thermal: %s",
		PowerAC:           "AC",
		PowerBattery:      "Battery",
		PowerUnknown:      "unknown",
		LidOpen:           "open",
		LidClosed:         "closed",
		LidUnknown:        "unknown",
		ExternalConnected: "connected",
		ExternalNone:      "none",
		ExternalUnknown:   "unknown",

		PolicyDisplaySleepFmt:       "Display sleep: %s",
		PolicyLockFmt:               "Lock on close: %s",
		PolicyExternalSkipped:       "External display connected (lid display-sleep & lock skipped)",
		PolicyThermalGuardrailOff:   "Thermal guardrail: off (no warning/blocking; ensure ventilation)",
		DisplaySleepOff:             "off (system default)",
		DisplaySleepMinutesStateFmt: "%d min (%s)",
		LockOn:                      "on",
		LockOff:                     "off",
		LockOnStateFmt:              "on (%s)",
		StateArmed:                  "armed",
		StateActive:                 "active",
		StateInactive:               "inactive",
		StateSkippedExternal:        "skipped (external display)",
		StateError:                  "error",

		NoticeThermalLocked:                 "! Thermal guardrail triggered and locked (re-enable after cooling)",
		NoticeThermalLockedRestoreFailedFmt: "! Thermal guardrail locked, but restoring system sleep failed; run: %s",
		NoticeStateNotLoaded:                "! User config not ready yet (running with safe defaults)",
		NoticeUnauthorized:                  "! Local peer authentication failed (LOCAL_PEERCRED)",
		NoticeOnBattery:                     "! Policy requires AC power; paused while on battery",
		NoticeLowBatteryFmt:                 "! Battery low (%d%% < %d%%); paused until %d%%",
		NoticeExpired:                       "Timed keep-awake policy expired",
		NoticeConfigDriftRecovered:          "! System sleep drift detected and automatically restored",
		NoticeConfigDriftFailed:             "! System sleep drift detected and recovery failed",
		NoticeSleepNotRestoredFmt:           "! Policy is off but system sleep is not restored; run: %s",
		NoticeDisplaySleepError:             "! Display sleep management error; run lid-awake status",
		NoticeDisplaySleepDrift:             "! Display sleep setting drift detected",
		NoticeLockFallbackWarning:           "! Screen lock fell back to display sleep; verify immediate password lock",
		NoticeLockFailed:                    "! Last lid-close screen lock failed; check Lock Screen settings",
		NoticeDisabledIdle:                  "Persistent policy is off",
		NoticeDisabledLeasesActiveFmt:       "Persistent policy is off; %d run lease(s) still keeping awake",
		NoticeDisabledLeasesPausedFmt:       "Persistent policy is off; %d run lease(s) paused due to %s",
		NoticeLeaseForbiddenFmt:             "! Permission denied: lease %s belongs to another user (use sudo lid-awake lease stop in Terminal)",
		NoticeLeaseNotFoundFmt:              "Lease %s has already ended or was not found",
		NoticeActionFailedFmt:               "! Action failed (code: %s)",

		ReasonOnBattery:   "battery power",
		ReasonLowBattery:  "low battery guardrail",
		ReasonThermal:     "thermal guardrail lock",
		ReasonConfigDrift: "config drift",
		ReasonExpired:     "expiration",
		ReasonUnknown:     "guardrail pause",

		CopyInstallTitle:           "Copy install command: sudo lid-awake install",
		EnableAC:                   "Enable Persistent Keep-Awake (AC Only)",
		EnableBattery:              "Enable Persistent Keep-Awake (AC & Battery)",
		EnableACThermalUnlock:      "Unlock Thermal Guardrail & Re-enable (AC Only)",
		EnableBatteryThermalUnlock: "Unlock Thermal Guardrail & Re-enable (AC & Battery)",
		TimedMenuTitle:             "Enable For...",
		TimedDurationLabels: map[string]string{
			"30m": "30 minutes",
			"1h":  "1 hour",
			"2h":  "2 hours",
			"4h":  "4 hours",
		},
		Disable:             "Disable Persistent Keep-Awake",
		LeasesNone:          "Active Keep-Awake Tasks: None",
		LeasesHeaderFmt:     "Active Keep-Awake Tasks (%d)",
		LeaseModeForeground: "fg",
		LeaseModeBackground: "bg",
		StopLease:           "Stop This Lease",
		RefreshNow:          "Refresh Status Now",
		QuitMenuBar:         "Quit Menu Bar Icon (Keep Daemon Running)",

		A11yThermalLocked:              "Lid Awake: thermal guardrail locked, lid close will sleep",
		A11yThermalLockedRestoreFailed: "Lid Awake: thermal guardrail locked, but sleep restore failed, stays awake",
		A11yDegradedOffline:            "Lid Awake: background service not running, status unknown",
		A11yDegradedStateNotLoaded:     "Lid Awake: user config not loaded, running safe defaults",
		A11yDegradedUnauthorized:       "Lid Awake: local authentication failed, status unknown",
		A11ySessionInactive:            "Lid Awake: desktop session inactive",
		A11yWarning:                    "Lid Awake: warning or guardrail pause active",
		A11yEnabled:                    "Lid Awake: lid-close keep-awake active",
		A11yDisabled:                   "Lid Awake: off, lid close sleeps normally",
		TooltipWithLeasesFmt:           "%s (%d active task(s))",

		DurationLessThanMin:  "<1m",
		DurationHoursMinsFmt: "%dh %dm",
		DurationHoursFmt:     "%dh",
		DurationMinsFmt:      "%dm",
	},

	cli.LanguageJapanese: {
		HeadlessUnsupported:        "環境非対応：現在のセッションでは macOS グラフィカルデスクトップ（WindowServer）を利用できません。CLI コマンド（例: lid-awake status）を使用してください。",
		StartupRootNotAllowed:      "権限エラー：メニューバー GUI は一般のコンソールユーザーでのみ実行でき、root での起動は禁止されています。サービスのインストールは sudo lid-awake install を使用してください。",
		StartupSessionUserMismatch: "権限エラー：プロセス実行ユーザーとグラフィカルセッションのユーザーが一致しないため、メニューバー GUI の起動を拒否しました。",

		HeaderWillNotSleep:                "フタを閉じた時：スリープしません",
		HeaderWillSleep:                   "フタを閉じた時：スリープします",
		HeaderUnknownDaemonStopped:        "フタを閉じた時：不明（バックグラウンドサービス未起動）",
		HeaderUnknownUnauthorized:         "フタを閉じた時：不明（ローカル認証に失敗）",
		HeaderSessionInactive:             "デスクトップセッション非アクティブ",
		HeaderSuffixIndefinite:            "（無効化まで継続）",
		HeaderSuffixRemainingFmt:          "（残り %s）",
		HeaderSuffixLeasesOnlyFmt:         "（実行中タスク %d 件）",
		HeaderSuffixPolicyAndLeasesFmt:    "（常時 + タスク %d 件）",
		HeaderSuffixRemainingAndLeasesFmt: "（残り %s + タスク %d 件）",

		EnvSummaryFmt:     "電源：%s %d%% · フタ：%s · 外部ディスプレイ：%s · 熱圧力：%s",
		PowerAC:           "AC",
		PowerBattery:      "バッテリー",
		PowerUnknown:      "不明",
		LidOpen:           "開",
		LidClosed:         "閉",
		LidUnknown:        "不明",
		ExternalConnected: "接続中",
		ExternalNone:      "なし",
		ExternalUnknown:   "不明",

		PolicyDisplaySleepFmt:       "画面消灯：%s",
		PolicyLockFmt:               "ロック：%s",
		PolicyExternalSkipped:       "外部ディスプレイ接続中（閉蓋消灯・ロックをスキップ）",
		PolicyThermalGuardrailOff:   "温度ガードレール：オフ（警告・遮断なし、放熱にご注意ください）",
		DisplaySleepOff:             "自動消灯なし",
		DisplaySleepMinutesStateFmt: "%d 分（%s）",
		LockOn:                      "オン",
		LockOff:                     "オフ",
		LockOnStateFmt:              "オン（%s）",
		StateArmed:                  "待機中",
		StateActive:                 "適用中",
		StateInactive:               "非アクティブ",
		StateSkippedExternal:        "スキップ（外部ディスプレイ）",
		StateError:                  "エラー",

		NoticeThermalLocked:                 "! 温度ガードレールが作動しロックされました（冷却後に再度有効化してください）",
		NoticeThermalLockedRestoreFailedFmt: "! 温度ガードレールがロック中ですがスリープ復元に失敗しました。手動実行：%s",
		NoticeStateNotLoaded:                "! ユーザー設定の読み込み待機中（安全デフォルトで動作）",
		NoticeUnauthorized:                  "! ローカルユーザー認証に失敗しました（LOCAL_PEERCRED）",
		NoticeOnBattery:                     "! AC 電源のみ有効のためバッテリー駆動中は一時停止中",
		NoticeLowBatteryFmt:                 "! バッテリー残量低下（%d%% < %d%%）のため一時停止中（%d%% で再開）",
		NoticeExpired:                       "タイマー有効期限が切れました",
		NoticeConfigDriftRecovered:          "! スリープ設定のドリフトを検出し自動復元しました",
		NoticeConfigDriftFailed:             "! スリープ設定のドリフト復元に失敗しました",
		NoticeSleepNotRestoredFmt:           "! ポリシーは無効ですがスリープ設定が未復元です。手動実行：%s",
		NoticeDisplaySleepError:             "! 画面消灯制御エラー（lid-awake status で確認）",
		NoticeDisplaySleepDrift:             "! 画面消灯設定のドリフトを検出しました",
		NoticeLockFallbackWarning:           "! ロックが画面消灯にフォールバックされました。ロック設定を確認してください",
		NoticeLockFailed:                    "! 直前の閉蓋ロックに失敗しました。ロック設定を確認してください",
		NoticeDisabledIdle:                  "常時ポリシーはオフです",
		NoticeDisabledLeasesActiveFmt:       "常時ポリシーはオフですが、%d 件の run リースが稼働中です",
		NoticeDisabledLeasesPausedFmt:       "常時ポリシーはオフです（%d 件の run リースは%sにより一時停止中）",
		NoticeLeaseForbiddenFmt:             "! 権限不足：リース %s は別ユーザーの所有です（管理者で sudo lid-awake lease stop を実行してください）",
		NoticeLeaseNotFoundFmt:              "リース %s は終了済みまたは見つかりません",
		NoticeActionFailedFmt:               "! 操作に失敗しました（コード：%s）",

		ReasonOnBattery:   "バッテリー駆動",
		ReasonLowBattery:  "低バッテリー保護",
		ReasonThermal:     "温度ガードレールロック",
		ReasonConfigDrift: "設定ドリフト",
		ReasonExpired:     "期限切れ",
		ReasonUnknown:     "ガードレール一時停止",

		CopyInstallTitle:           "インストールコマンドをコピー：sudo lid-awake install",
		EnableAC:                   "常時スリープ防止を有効化（AC 電源のみ）",
		EnableBattery:              "常時スリープ防止を有効化（AC・バッテリー両方）",
		EnableACThermalUnlock:      "温度ロック解除して再有効化（AC 電源のみ）",
		EnableBatteryThermalUnlock: "温度ロック解除して再有効化（AC・バッテリー両方）",
		TimedMenuTitle:             "時間指定で有効化",
		TimedDurationLabels: map[string]string{
			"30m": "30 分",
			"1h":  "1 時間",
			"2h":  "2 時間",
			"4h":  "4 時間",
		},
		Disable:             "常時スリープ防止を無効化",
		LeasesNone:          "稼働中タスク：なし",
		LeasesHeaderFmt:     "稼働中タスク（%d）",
		LeaseModeForeground: "前景",
		LeaseModeBackground: "背景",
		StopLease:           "このリースを停止",
		RefreshNow:          "今すぐ状態を更新",
		QuitMenuBar:         "メニューバーアイコンを終了（バックグラウンド維持）",

		A11yThermalLocked:              "Lid Awake：温度ガードレールロック中、閉蓋でスリープします",
		A11yThermalLockedRestoreFailed: "Lid Awake：温度ロック中ですがスリープ復元失敗、スリープしません",
		A11yDegradedOffline:            "Lid Awake：バックグラウンドサービス未起動、状態不明",
		A11yDegradedStateNotLoaded:     "Lid Awake：ユーザー設定未読込、安全デフォルト動作中",
		A11yDegradedUnauthorized:       "Lid Awake：ローカル認証失敗、状態不明",
		A11ySessionInactive:            "Lid Awake：セッション非アクティブ",
		A11yWarning:                    "Lid Awake：警告またはガードレール一時停止中",
		A11yEnabled:                    "Lid Awake：閉蓋スリープ防止が有効です",
		A11yDisabled:                   "Lid Awake：オフ、閉蓋でスリープします",
		TooltipWithLeasesFmt:           "%s（稼働中タスク %d 件）",

		DurationLessThanMin:  "1 分未満",
		DurationHoursMinsFmt: "%d 時間 %d 分",
		DurationHoursFmt:     "%d 時間",
		DurationMinsFmt:      "%d 分",
	},

	cli.LanguageKorean: {
		HeadlessUnsupported:        "환경 미지원: 현재 세션에서 macOS 그래픽 데스크톱(WindowServer)을 사용할 수 없습니다. CLI 명령(예: lid-awake status)을 사용하세요.",
		StartupRootNotAllowed:      "권한 거부: 메뉴 막대 GUI는 일반 콘솔 사용자로만 실행할 수 있으며 root 권한 실행은 금지됩니다. 서비스 설치는 sudo lid-awake install을 사용하세요.",
		StartupSessionUserMismatch: "권한 거부: 프로세스 사용자와 그래픽 데스크톱 세션 사용자가 일치하지 않아 메뉴 막대 GUI 실행을 거부했습니다.",

		HeaderWillNotSleep:                "덮개 닫힘 시: 잠자기 안 함",
		HeaderWillSleep:                   "덮개 닫힘 시: 정상 잠자기",
		HeaderUnknownDaemonStopped:        "덮개 닫힘 시: 알 수 없음 (백그라운드 서비스 미실행)",
		HeaderUnknownUnauthorized:         "덮개 닫힘 시: 알 수 없음 (로컬 사용자 인증 실패)",
		HeaderSessionInactive:             "데스크톱 세션 비활성",
		HeaderSuffixIndefinite:            " (해제 전까지 유지)",
		HeaderSuffixRemainingFmt:          " (%s 남음)",
		HeaderSuffixLeasesOnlyFmt:         " (활성 작업 %d개)",
		HeaderSuffixPolicyAndLeasesFmt:    " (정책 + 작업 %d개)",
		HeaderSuffixRemainingAndLeasesFmt: " (%s 남음 + 작업 %d개)",

		EnvSummaryFmt:     "전원: %s %d%% · 덮개: %s · 외장 모니터: %s · 열 압력: %s",
		PowerAC:           "AC",
		PowerBattery:      "배터리",
		PowerUnknown:      "알 수 없음",
		LidOpen:           "열림",
		LidClosed:         "닫힘",
		LidUnknown:        "알 수 없음",
		ExternalConnected: "연결됨",
		ExternalNone:      "없음",
		ExternalUnknown:   "알 수 없음",

		PolicyDisplaySleepFmt:       "화면 끄기: %s",
		PolicyLockFmt:               "잠금: %s",
		PolicyExternalSkipped:       "외장 모니터 연결됨 (덮개 화면 끄기·잠금 건너뜀)",
		PolicyThermalGuardrailOff:   "온도 가드레일: 꺼짐 (경고·차단 없음, 방열에 유의하세요)",
		DisplaySleepOff:             "자동 끄기 안 함",
		DisplaySleepMinutesStateFmt: "%d분 (%s)",
		LockOn:                      "켜짐",
		LockOff:                     "꺼짐",
		LockOnStateFmt:              "켜짐 (%s)",
		StateArmed:                  "대기 중",
		StateActive:                 "적용 중",
		StateInactive:               "비활성",
		StateSkippedExternal:        "건너뜀 (외장 모니터)",
		StateError:                  "오류",

		NoticeThermalLocked:                 "! 온도 가드레일이 작동하여 잠겼습니다 (냉각 후 다시 켜세요)",
		NoticeThermalLockedRestoreFailedFmt: "! 온도 가드레일이 잠겼으나 잠자기 복원에 실패했습니다. 수동 실행: %s",
		NoticeStateNotLoaded:                "! 사용자 설정을 아직 불러오지 못함 (안전 기본값으로 동작 중)",
		NoticeUnauthorized:                  "! 로컬 사용자 인증 실패 (LOCAL_PEERCRED)",
		NoticeOnBattery:                     "! 전원 연결 전용 정책으로 배터리 사용 중 일시 정지됨",
		NoticeLowBatteryFmt:                 "! 배터리 부족 (%d%% < %d%%)으로 일시 정지됨 (%d%% 충전 시 재개)",
		NoticeExpired:                       "예약 유지 시간이 만료되었습니다",
		NoticeConfigDriftRecovered:          "! 시스템 잠자기 설정 변경을 감지해 자동 복구했습니다",
		NoticeConfigDriftFailed:             "! 시스템 잠자기 설정 변경 자동 복구에 실패했습니다",
		NoticeSleepNotRestoredFmt:           "! 정책은 꺼졌으나 시스템 잠자기가 복원되지 않음. 수동 실행: %s",
		NoticeDisplaySleepError:             "! 화면 끄기 제어 오류 (lid-awake status로 확인)",
		NoticeDisplaySleepDrift:             "! 화면 끄기 설정 변경이 감지되었습니다",
		NoticeLockFallbackWarning:           "! 화면 잠금이 화면 끄기로 대체되었습니다. 즉시 암호 잠금 설정을 확인하세요",
		NoticeLockFailed:                    "! 최근 덮개 잠금에 실패했습니다. 잠금 화면 설정을 확인하세요",
		NoticeDisabledIdle:                  "지속 정책이 꺼져 있습니다",
		NoticeDisabledLeasesActiveFmt:       "지속 정책은 꺼졌지만 %d개의 run 임대가 유지 중입니다",
		NoticeDisabledLeasesPausedFmt:       "지속 정책은 꺼져 있습니다 (%d개의 run 임대가 %s로 인해 일시 정지됨)",
		NoticeLeaseForbiddenFmt:             "! 권한 부족: 임대 %s는 다른 사용자 소유입니다 (터미널에서 sudo lid-awake lease stop 사용)",
		NoticeLeaseNotFoundFmt:              "임대 %s가 이미 종료되었거나 찾을 수 없습니다",
		NoticeActionFailedFmt:               "! 작업 실패 (코드: %s)",

		ReasonOnBattery:   "배터리 전원",
		ReasonLowBattery:  "저배터리 가드레일",
		ReasonThermal:     "온도 가드레일 잠금",
		ReasonConfigDrift: "설정 변경",
		ReasonExpired:     "시간 만료",
		ReasonUnknown:     "가드레일 일시 정지",

		CopyInstallTitle:           "설치 명령 복사: sudo lid-awake install",
		EnableAC:                   "지속 깨어있기 켜기 (전원 연결 시)",
		EnableBattery:              "지속 깨어있기 켜기 (전원 및 배터리)",
		EnableACThermalUnlock:      "온도 잠금 해제 후 다시 켜기 (전원 연결 시)",
		EnableBatteryThermalUnlock: "온도 잠금 해제 후 다시 켜기 (전원 및 배터리)",
		TimedMenuTitle:             "시간 지정 켜기",
		TimedDurationLabels: map[string]string{
			"30m": "30분",
			"1h":  "1시간",
			"2h":  "2시간",
			"4h":  "4시간",
		},
		Disable:             "지속 깨어있기 끄기",
		LeasesNone:          "활성 유지 작업: 없음",
		LeasesHeaderFmt:     "활성 유지 작업 (%d)",
		LeaseModeForeground: "포그라운드",
		LeaseModeBackground: "백그라운드",
		StopLease:           "이 임대 중지",
		RefreshNow:          "지금 상태 새로고침",
		QuitMenuBar:         "메뉴 막대 아이콘 종료 (백그라운드 유지)",

		A11yThermalLocked:              "Lid Awake: 온도 가드레일 잠김, 덮개 닫힘 시 잠자기",
		A11yThermalLockedRestoreFailed: "Lid Awake: 온도 잠김 상태이나 잠자기 복원 실패, 잠자기 안 함",
		A11yDegradedOffline:            "Lid Awake: 백그라운드 서비스 미실행, 상태 알 수 없음",
		A11yDegradedStateNotLoaded:     "Lid Awake: 사용자 설정 미로드, 안전 기본값 동작 중",
		A11yDegradedUnauthorized:       "Lid Awake: 로컬 인증 실패, 상태 알 수 없음",
		A11ySessionInactive:            "Lid Awake: 세션 비활성",
		A11yWarning:                    "Lid Awake: 경고 또는 가드레일 일시 정지 상태",
		A11yEnabled:                    "Lid Awake: 덮개 닫힘 잠자기 방지 활성화됨",
		A11yDisabled:                   "Lid Awake: 꺼짐, 덮개 닫힘 시 정상 잠자기",
		TooltipWithLeasesFmt:           "%s (활성 작업 %d개)",

		DurationLessThanMin:  "1분 미만",
		DurationHoursMinsFmt: "%d시간 %d분",
		DurationHoursFmt:     "%d시간",
		DurationMinsFmt:      "%d분",
	},
}
