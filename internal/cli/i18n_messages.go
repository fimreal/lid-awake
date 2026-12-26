package cli

// cliCatalog holds all user-facing CLI strings for a single display language.
// Every field is verified non-empty across all SupportedLanguages by unit tests.
type cliCatalog struct {
	// Common / prefixes / errors
	WarnPrefix              string // "警告：%s\n"
	ErrInvalidArgFmt        string // "参数错误：%s\n"
	ErrUnknownCommand       string // "参数错误：未知命令 %q。运行 lid-awake help 查看可用命令。\n"
	ErrUnknownCommandHelp   string // "未知命令 %q。运行 lid-awake help 查看可用命令。"
	ErrHelpTooManyArgs      string // "参数错误：help 最多接受一个子命令名。用法：lid-awake help [cmd]"
	ErrDaemonUnavailable    string // "后台服务未运行（无法连接 %s）。请先运行：sudo lid-awake install\n"
	ErrUnauthorized         string // "权限不足：无法验证当前本地用户身份（LOCAL_PEERCRED 校验失败）。"
	ErrForbiddenFmt         string // "权限不足：%s\n"
	ErrOpFailedFmt          string // "%s：%v\n"

	// Enable
	ErrEnableMissingOn            string
	ErrEnableMissingFor           string
	ErrEnableNoDuration           string
	ErrEnableNoOnBatteryAlias     string
	ErrEnableNoMinBattery         string
	ErrEnableNoDisplaySleep       string
	ErrEnableNoLockOnLidClose     string
	ErrEnableNoThermalGuardrail   string
	ErrEnableUnsupportedArgFmt    string
	ErrEnableInvalidOnFmt         string
	ErrEnableInvalidForFmt        string
	ErrEnableFailedPrefix         string
	MsgEnableThermalLockedFmt     string
	MsgEnableOnBattery            string
	MsgEnableLowBatteryFmt        string
	MsgEnableWithExpiryFmt        string
	MsgEnableIndefiniteFmt        string
	MsgEnableThermalHintOn        string
	MsgEnableThermalHintOff       string

	// Disable
	ErrDisableUnsupportedArgFmt string
	ErrDisableFailedPrefix      string
	MsgDisableActiveLeasesFmt   string
	WarnDisableActiveLeasesFmt  string
	MsgDisableSuccess           string

	// Config
	ErrConfigGetExtraArgFmt       string
	ErrConfigGetFailedPrefix      string
	ErrConfigSetUsage             string
	ErrConfigMinBatteryRangeFmt   string
	ErrConfigSetFailedPrefix      string
	MsgConfigMinBatteryUpdatedFmt string
	ErrConfigDisplaySleepRangeFmt string
	MsgConfigDisplaySleepZero     string
	MsgConfigDisplaySleepMinsFmt  string
	ErrConfigLockOnLidCloseVal    string
	MsgConfigLockOnLidCloseOn     string
	MsgConfigLockOnLidCloseOff     string
	ErrConfigThermalGuardrailVal   string
	MsgConfigThermalGuardrailOn    string
	MsgConfigThermalGuardrailOff   string
	ErrConfigUnsupportedKeyFmt     string
	ErrConfigUnknownSubcmdFmt     string

	// Config text format
	CfgMinBatteryLineFmt      string // "min_battery:        %d%% (恢复阈值: %d%%)\n"
	CfgDisplaySleepZeroLine   string // "display_sleep:      0 分钟 (不主动熄灭)\n"
	CfgDisplaySleepLineFmt    string // "display_sleep:      %d 分钟 (0 = 不主动熄灭)\n"
	CfgExpiresNullLine        string // "expires_at:         null (一直生效直到 disable)\n"

	// Status command errors
	ErrStatusUnsupportedArgFmt string
	ErrStatusQueryFailedFmt    string
	ErrStatusMarshalJSONFmt    string

	// Status warnings
	WarnOriginalDisplaySleepUnknown string
	WarnDisplaySleepErrorFmt        string
	WarnLockFallbackFmt             string
	WarnLockFailedFmt               string
	WarnSleepDriftFailed            string
	WarnLowBatteryPausedFmt         string
	WarnThermalLockedFmt            string
	WarnThermalUnknown              string

	// Status text format
	StatusLidWillNotSleep            string // "合盖后：不会睡眠"
	StatusLidWillNotSleepBothFmt     string // "（持久策略：已开启；活跃保活任务：%d 个）"
	StatusLidWillNotSleepExpiryFmt   string // "（到期：%s，剩余 %s）"
	StatusLidWillNotSleepIndefinite  string // "（一直生效直到 disable）"
	StatusLidWillNotSleepLeasesFmt   string // "（活跃保活任务：%d 个）"
	StatusLidWillSleep               string // "合盖后：会睡眠\n"

	StatusReasonDaemonStopped    string
	StatusNextDaemonStopped      string
	StatusReasonThermalHighFmt   string
	StatusNextThermalHigh        string
	StatusReasonThermalLockedFmt string
	StatusNextThermalLocked      string
	StatusReasonOnBattery        string
	StatusNextOnBattery          string
	StatusReasonLowBatteryFmt    string
	StatusLowBatteryDetailFmt    string
	StatusNextLowBattery         string
	StatusReasonExpired          string
	StatusNextExpired            string
	StatusReasonDriftRecovered   string
	StatusReasonDriftFailed      string
	StatusNextDriftFailed        string

	StatusStateNotLoaded string
	StatusSummaryLineFmt string // "电源：%s · 电量 %d%% · 盒盖：%s · 外接屏：%s\n"

	PowerAC      string
	PowerBattery string
	PowerUnknown string

	LidOpen    string
	LidClosed  string
	LidUnknown string

	ExtDisplayConnected string
	ExtDisplayNone      string
	ExtDisplayUnknown   string

	ScreenLockImmediate string
	ScreenLockDelayFmt  string
	ScreenLockOff       string
	ScreenLockUnknown   string

	RemLessThanMin string
	RemHoursMinsFmt string
	RemHoursFmt    string
	RemMinsFmt     string

	PolicyCondAC      string
	PolicyCondBattFmt string
	PolicyNotEnabledFmt              string
	PolicyNotEnabledLeaseBattFmt     string
	PolicyIndefiniteAC               string
	PolicyIndefiniteACLeaseBatt      string
	PolicyIndefiniteBattFmt          string
	PolicyTimedFmt                   string
	PolicyTimedLeaseBattFmt          string

	DisplaySleepUnknownVal          string
	DisplaySleepMinutesFmt          string
	DisplaySleepDisabledFmt         string
	DisplaySleepInactiveFmt         string
	DisplaySleepSkippedExternalFmt  string
	DisplaySleepActiveDetailFmt     string
	DisplaySleepOriginalProfileFmt  string
	DisplaySleepDriftRecovered      string
	DisplaySleepActiveLineFmt       string
	DisplaySleepUnknownErr          string
	DisplaySleepErrorLineFmt        string
	DisplaySleepArmedLineFmt        string

	LockDisabled                string
	LockInactive                string
	LockSkippedExternal         string
	LockFallbackLineFmt         string
	LockFailedLineFmt           string
	LockTriggeredSACFmt         string
	LockTriggeredFallbackFmt    string
	LockSkippedNoConsoleUserFmt string
	LockSkippedCooldownFmt      string
	LockReadyLineFmt            string

	StatusLeasesNone         string
	StatusLeasesHeaderFmt    string
	LeaseModeForeground      string
	LeaseModeBackground      string
	StatusLeaseOverridesFmt  string
	StatusLeaseLogAndStopFmt string
	StatusLeaseStopFmt       string
	ThermalDaemonStoppedFmt  string
	ThermalLockedHighFmt     string
	ThermalLockedCooledFmt   string
	ThermalEnabledUnknown    string
	ThermalEnabledFmt        string
	ThermalOffUnknown        string
	ThermalOffFmt            string

	// Concise default status text (zero parenthetical explanatory/diagnostic details)
	StatusReasonConciseDaemonStopped   string
	StatusReasonConciseThermalHigh     string
	StatusReasonConciseThermalLocked   string
	StatusReasonConciseOnBattery        string
	StatusReasonConcisePowerUnknown     string
	StatusNextConcisePowerUnknown       string
	StatusReasonConciseLowBatteryFmt    string
	StatusReasonConciseLowBatteryPaused string
	StatusReasonConciseExpired         string
	StatusReasonConciseDriftRecovered  string
	StatusReasonConciseDriftFailed     string
	StatusStateNotLoadedConcise        string
	StatusSummaryConciseFmt            string
	PolicyConciseAC                    string
	PolicyConciseBatt                  string
	PolicyConciseEnabledFmt            string
	PolicyConciseDisabled              string
	PolicyConciseTimedFmt              string
	PersistentPolicyConciseEnabledFmt  string
	PersistentPolicyConciseDisabled    string
	PersistentPolicyConciseTimedFmt    string
	LeasePowerAC                       string
	LeasePowerBattery                  string
	DisplaySleepConciseDisabled        string
	DisplaySleepConciseSkippedExternal string
	DisplaySleepConciseError           string
	DisplaySleepConciseDriftRecovered  string
	LockConciseDisabled                string
	LockConciseSkippedExternal         string
	LockConciseFallbackDelay           string
	LockConciseFallbackDisplayOnly     string
	LockConciseFallbackUnknownPolicy   string
	LockConciseFailed                  string
	StatusLeasesConciseFmt             string
	ThermalConciseLocked               string
	ThermalConciseUnknown              string
	ThermalConciseOffUnknown           string
	ThermalConciseOffHigh              string
	ThermalConciseHigh                 string

	// Lease list / stop
	ErrLeaseUnknownSubcmdFmt    string
	ErrLeaseListUnsupportedArg  string
	ErrLeaseListFailedPrefix    string
	ErrLeaseListMarshalJSONFmt  string
	LeaseListEmpty              string
	LeaseListHeaderFmt          string
	LeaseListStartedOverrides   string
	LeaseListStartedInherit     string
	LeaseListLogFmt             string
	LeaseListStopFmt            string
	ErrLeaseStopUsage           string
	ErrLeaseStopUnsupportedArg  string
	ErrLeaseStopNotFoundFmt     string
	ErrLeaseStopForbiddenFmt    string
	ErrLeaseStopFailedFmt       string
	MsgLeaseStoppedExitedFmt    string
	MsgLeaseStoppedExitingFmt   string
	MsgLeaseStoppedAlreadyFmt   string
	MsgLeaseStopStillAwake      string
	MsgLeaseStopRestoredSleep   string

	// Run / detach
	ErrRunMissingOn            string
	ErrRunInvalidOnFmt         string
	ErrRunInvalidDisplaySleep  string
	ErrRunInvalidLock          string
	ErrRunNoFor                string
	ErrRunNoMinBattery         string
	ErrRunNoThermalGuardrail   string
	ErrRunNoDuration           string
	ErrRunNoOnBatteryAlias     string
	ErrRunUnsupportedArgFmt    string
	ErrRunMissingDashDash      string
	ErrRunMissingCmd           string
	ErrRunAcquireLeasePrefix   string
	ErrRunStartCmdFmt          string
	ErrRunConnectDaemonPrefix  string
	ErrRunLocateExeFmt         string
	ErrRunResolveLogDirFmt     string
	ErrRunCreatePipeFmt        string
	ErrRunOpenDevNullFmt       string
	ErrRunStartStage1Fmt       string
	ErrRunNoHandshakeFmt       string
	ErrRunParseHandshakeFmt    string
	ErrRunDetachFailedGeneric  string
	MsgDetachStartedHeader     string
	MsgDetachLeaseIDFmt        string
	MsgDetachWrapperPIDFmt     string
	MsgDetachChildPIDFmt       string
	MsgDetachOverridesFmt      string
	MsgDetachLogPathFmt        string
	MsgDetachViewLeases        string
	MsgDetachViewStatus        string
	MsgDetachViewLogFmt        string
	MsgDetachStopTaskFmt       string
	ErrDetachLocateExeFmt      string
	ErrDetachOpenDevNullFmt    string
	ErrDetachStartWrapperFmt   string
	ErrDetachAcquireLeaseFmt   string
	ErrDetachDaemonUnavailFmt  string
	ErrDetachInvalidArgFmt     string
	ErrDetachCreateLogDirFmt   string
	ErrDetachCreateLogFileFmt  string
	ErrDetachCreateLogPipeFmt  string
	WarnLeaseThermalLocked     string
	WarnLeaseOnBattery         string
	WarnLeaseLowBattery        string

	// Install / Uninstall / Version / Reset / Daemon / LockScreen
	ErrInstallUnsupportedArgFmt   string
	MsgInstallSuccessLine1Fmt     string
	MsgInstallSuccessLine2        string
	MsgInstallSuccessEnabledLine2 string
	MsgInstallSkippedEnv          string
	MsgInstallAlreadyRunning      string
	MsgInstallAdvVersionLagFmt    string
	MsgInstallAdvPlistMissing     string
	MsgInstallAdvPlistLegacyPath  string
	MsgInstallAdvProbeConflict    string
	WarnInstallUnknownDegradedFmt string
	MsgInstallFromBrewNeedsSudo      string
	MsgInstallFromBrewInstalled      string
	WarnInstallFromBrewDisplayNotice string
	WarnInstallFromBrewUnsupported   string
	WarnInstallFromBrewFailed        string
	ErrUninstallUnsupportedArgFmt string
	MsgUninstallRestored          string
	MsgUninstallSkipped           string
	WarnUninstallNoSnapshot       string
	ErrVersionUnsupportedArgFmt   string
	ErrResetUnavailable           string
	ErrLockScreenExtraArgs        string
	ErrLockScreenFailedFmt        string
	ErrDaemonMissingSocket        string
	ErrDaemonMissingBootstrap     string
	ErrDaemonMissingStatePath     string
	ErrDaemonUnsupportedArgFmt    string

	// Upgrade
	ErrUpgradeUnsupportedArgFmt   string
	ErrUpgradeTooManyArgs         string
	ErrUpgradeInvalidTagFmt       string
	MsgUpgradeAlreadyTargetFmt    string
	MsgUpgradeAlreadyLatestFmt    string
	MsgUpgradeAheadOfLatestFmt    string
	UpgradeActionUpgrade          string
	UpgradeActionDowngrade        string
	WarnUpgradeDowngrade          string
	MsgUpgradeDoneFmt             string
	MsgUpgradeBinaryPathFmt       string
	MsgUpgradeSHA256OKFmt         string
	MsgUpgradeBackupFmt           string
	MsgUpgradeConfigPreserved     string
	WarnUpgradeDaemonRunning      string
	MsgUpgradeDaemonNoticeLine1   string
	MsgUpgradeDaemonNoticeLine2   string
	MsgUpgradeDaemonAltInstall    string
	WarnUpgradeGatekeeper         string
	MsgUpgradeGatekeeperHint      string
	ErrUpgradeFailedFmt           string
	ErrUpgradeInvalidTagDetailFmt string
	ErrUpgradeUnsupportedPlatFmt  string
	ErrUpgradeHomebrewFmt         string
	ErrUpgradePermissionFmt       string
	ErrUpgradeNetworkFmt          string
	ErrUpgradeNotFoundFmt         string
	ErrUpgradeRateLimitFmt        string
	ErrUpgradeAPIFmt              string
	ErrUpgradeNoAssetFmt          string
	ErrUpgradeChecksumFmt         string
	ErrUpgradeExtractFmt          string

	// Completion
	ErrCompletionUnknownShellFmt   string
	ErrCompletionUnsupportedArgFmt string
	ErrCompletionTooManyArgs       string
	ErrCompletionWriteFailedFmt    string
}

var cliCatalogs = map[Language]*cliCatalog{
	LanguageSimplifiedChinese: {
		WarnPrefix:            "警告：%s\n",
		ErrInvalidArgFmt:      "参数错误：%s\n",
		ErrUnknownCommand:     "参数错误：未知命令 %q。运行 lid-awake help 查看可用命令。\n",
		ErrUnknownCommandHelp: "未知命令 %q。运行 lid-awake help 查看可用命令。",
		ErrHelpTooManyArgs:    "参数错误：help 最多接受一个子命令名。用法：lid-awake help [cmd]",
		ErrDaemonUnavailable:  "后台服务未运行（无法连接 %s）。请先运行：sudo lid-awake install\n",
		ErrUnauthorized:       "权限不足：无法验证当前本地用户身份（LOCAL_PEERCRED 校验失败）。",
		ErrForbiddenFmt:       "权限不足：%s\n",
		ErrOpFailedFmt:        "%s：%v\n",

		ErrEnableMissingOn:         "参数错误：--on 缺少参数值（可选值：ac | battery）。",
		ErrEnableMissingFor:        "参数错误：--for 缺少时长参数，例如：--for 2h",
		ErrEnableNoDuration:        "参数错误：不支持 --duration，请使用 --for <duration>。",
		ErrEnableNoOnBatteryAlias:  "参数错误：不支持该参数，请使用 --on battery。",
		ErrEnableNoMinBattery:      "参数错误：enable 不接受 --min-battery，请使用：lid-awake config set min-battery <pct>",
		ErrEnableNoDisplaySleep:    "参数错误：enable 不接受 --display-sleep，请使用：lid-awake config set display-sleep <分钟>",
		ErrEnableNoLockOnLidClose:   "参数错误：enable 不接受 --lock-on-lid-close，请使用：lid-awake config set lock-on-lid-close <on|off>",
		ErrEnableNoThermalGuardrail: "参数错误：enable 不接受 --thermal-guardrail，请使用：lid-awake config set thermal-guardrail <on|off>",
		ErrEnableUnsupportedArgFmt: "参数错误：enable 不支持参数 %q。运行 lid-awake enable --help 查看用法。\n",
		ErrEnableInvalidOnFmt:      "参数错误：--on 仅支持 ac 或 battery，收到 %q。\n",
		ErrEnableInvalidForFmt:     "参数错误：--for 必须为大于 0 的合法时长（如 30m、2h、1h30m），收到 %q。\n",
		ErrEnableFailedPrefix:      "开启防睡策略失败",
		MsgEnableThermalLockedFmt:  "! 当前热压力过高（%s），温度护栏已触发并锁定关闭；请待设备降温后重新运行 lid-awake enable。\n",
		MsgEnableOnBattery:         "✓ 已开启策略，但当前电池供电暂不生效；接通电源后自动生效，或运行 lid-awake enable --on battery",
		MsgEnableLowBatteryFmt:     "! 已开启策略（--on battery），但当前电量 %d%% 低于下限 %d%% 暂不生效；充回 %d%% 自动恢复。\n",
		MsgEnableWithExpiryFmt:     "✓ 已开启合盖防睡（--on %s，到期：%s）。\n",
		MsgEnableIndefiniteFmt:     "✓ 已开启合盖防睡（--on %s，一直生效直到 disable）。\n",
		MsgEnableThermalHintOn:     "提示：默认热压力达到 trapping 才自动关闭防睡（heavy 属正常降频不干预），可用 lid-awake config set thermal-guardrail off 关闭。",
		MsgEnableThermalHintOff:    "提示：当前温度护栏已关闭（thermal-guardrail=off），合盖保活不受热压力触发中断，请自行保证物理散热。",

		ErrDisableUnsupportedArgFmt: "参数错误：disable 不支持参数 %q。\n",
		ErrDisableFailedPrefix:      "关闭防睡策略失败",
		MsgDisableActiveLeasesFmt:   "! 已关闭持久策略，但当前仍有 %d 个 run 任务正在保活，任务结束后将恢复合盖睡眠。\n",
		WarnDisableActiveLeasesFmt:  "警告：仍有 %d 个活跃保活租约，合盖防睡尚未完全关闭。运行 lid-awake lease list 查看。\n",
		MsgDisableSuccess:           "✓ 已关闭合盖防睡，已恢复默认合盖睡眠。",

		ErrConfigGetExtraArgFmt:       "参数错误：config get 不接受额外参数 %q。\n",
		ErrConfigGetFailedPrefix:      "读取配置失败",
		ErrConfigSetUsage:             "参数错误：用法为 lid-awake config set <min-battery|display-sleep|lock-on-lid-close|thermal-guardrail> <value>。",
		ErrConfigMinBatteryRangeFmt:   "参数错误：min-battery 必须为 %d..%d 之间的整数，收到 %q。例：lid-awake config set min-battery 20\n",
		ErrConfigSetFailedPrefix:      "更新配置失败",
		MsgConfigMinBatteryUpdatedFmt: "已更新 min-battery = %d%%（恢复阈值自动为 %d%%）。\n",
		ErrConfigDisplaySleepRangeFmt: "参数错误：display-sleep 必须为 %d..%d 之间的整数（单位分钟，0 表示不主动熄灭）。例：lid-awake config set display-sleep 1\n",
		MsgConfigDisplaySleepZero:     "已更新 display-sleep = 0（不主动熄灭，保留系统现状）。",
		MsgConfigDisplaySleepMinsFmt:  "已更新 display-sleep = %d 分钟。\n",
		ErrConfigLockOnLidCloseVal:    "参数错误：lock-on-lid-close 仅支持 on 或 off。例：lid-awake config set lock-on-lid-close on",
		MsgConfigLockOnLidCloseOn:     "已更新 lock-on-lid-close = on（合盖保活时自动锁屏）。",
		MsgConfigLockOnLidCloseOff:    "已更新 lock-on-lid-close = off（合盖保活时不自动锁屏）。",
		ErrConfigThermalGuardrailVal:  "参数错误：thermal-guardrail 仅支持 on 或 off。例：lid-awake config set thermal-guardrail off",
		MsgConfigThermalGuardrailOn:   "已更新 thermal-guardrail = on（热压力达到 trapping 及以上时自动关闭防睡并锁定，heavy 及以下不干预）。",
		MsgConfigThermalGuardrailOff:  "已更新 thermal-guardrail = off（已关闭温度护栏，任何热压力等级均不告警不阻断，请自行保证物理散热）。",
		ErrConfigUnsupportedKeyFmt:    "参数错误：不支持的配置键 %q（支持：min-battery、display-sleep、lock-on-lid-close、thermal-guardrail）。\n",
		ErrConfigUnknownSubcmdFmt:     "参数错误：未知 config 子命令 %q（仅支持 get / set）。\n",

		CfgMinBatteryLineFmt:    "min_battery:        %d%% (恢复阈值: %d%%)\n",
		CfgDisplaySleepZeroLine: "display_sleep:      0 分钟 (不主动熄灭)\n",
		CfgDisplaySleepLineFmt:  "display_sleep:      %d 分钟 (0 = 不主动熄灭)\n",
		CfgExpiresNullLine:      "expires_at:         null (一直生效直到 disable)\n",

		ErrStatusUnsupportedArgFmt: "参数错误：status 不支持参数 %q。\n",
		ErrStatusQueryFailedFmt:    "查询状态失败：%v\n",
		ErrStatusMarshalJSONFmt:    "序列化状态 JSON 失败：%v\n",

		WarnOriginalDisplaySleepUnknown: "无法自动确认原始 displaysleep 值，卸载可能无法还原；如需调整请手动执行 sudo pmset -a displaysleep <分钟>。",
		WarnDisplaySleepErrorFmt:        "显示睡眠设置操作失败：%s；请检查 pmset 状态。",
		WarnLockFallbackFmt:             "主锁屏方式失败，已回退到 pmset displaysleepnow：%s",
		WarnLockFailedFmt:               "最近一次合盖锁屏失败：%s",
		WarnSleepDriftFailed:            "检测到系统 SleepDisabled 漂移，自动重新施加失败；请检查 /var/log/lid-awake.log。",
		WarnLowBatteryPausedFmt:         "低电量护栏已暂停保活（当前 %d%%，恢复阈值 %d%%）。",
		WarnThermalLockedFmt:            "温度护栏已触发并锁定关闭（当前热压力：%s），不自动恢复；请待设备降温后运行 lid-awake enable 解除。",
		WarnThermalUnknown:              "无法读取系统热压力等级（已安全降级为 unknown），温度护栏暂未触发。",

		StatusLidWillNotSleep:           "合盖后：不会睡眠",
		StatusLidWillNotSleepBothFmt:    "（持久策略：已开启；活跃保活任务：%d 个）",
		StatusLidWillNotSleepExpiryFmt:  "（到期：%s，剩余 %s）",
		StatusLidWillNotSleepIndefinite: "（一直生效直到 disable）",
		StatusLidWillNotSleepLeasesFmt:  "（活跃保活任务：%d 个）",
		StatusLidWillSleep:              "合盖后：会睡眠\n",

		StatusReasonDaemonStopped:    "原因：后台服务未运行（daemon-stopped）\n",
		StatusNextDaemonStopped:      "下一步：运行 sudo lid-awake install 安装并启动服务\n",
		StatusReasonThermalHighFmt:   "原因：当前热压力过高（%s），已触发温度保护并锁定关闭，不自动恢复（thermal）\n",
		StatusNextThermalHigh:        "下一步：请待设备降温后重新运行 lid-awake enable\n",
		StatusReasonThermalLockedFmt: "原因：已触发温度保护并锁定关闭（当前热压力：%s），不自动恢复（thermal）\n",
		StatusNextThermalLocked:      "下一步：确认设备已降温后运行 lid-awake enable 重新开启\n",
		StatusReasonOnBattery:        "原因：当前电池供电，策略为「仅接电源」（on-battery）\n",
		StatusNextOnBattery:        "下一步：接上电源后自动生效，或运行 lid-awake enable --on battery\n",
		StatusReasonLowBatteryFmt:  "原因：电量 %d%%，低于下限 %d%%（充回 %d%% 自动恢复）（low-battery）\n",
		StatusLowBatteryDetailFmt:    "电量 %d%%，下限 %d%%，充回 %d%% 自动恢复，low-battery",
		StatusNextLowBattery:       "下一步：接通电源充电后自动恢复\n",
		StatusReasonExpired:        "原因：定时防睡已到期并自动失效（expired）\n",
		StatusNextExpired:          "下一步：如需继续防睡，请运行 lid-awake enable\n",
		StatusReasonDriftRecovered: "原因：检测到系统 SleepDisabled 发生外部漂移，已自动重新施加（config-drift）\n",
		StatusReasonDriftFailed:    "原因：检测到系统 SleepDisabled 发生外部漂移且重施加失败（config-drift）\n",
		StatusNextDriftFailed:      "下一步：检查 /var/log/lid-awake.log 或重新运行 sudo lid-awake install\n",

		StatusStateNotLoaded: "状态文件：用户目录尚未就绪，暂按安全默认运行，登录后自动加载对齐\n",
		StatusSummaryLineFmt: "电源：%s · 电量 %d%% · 盒盖：%s · 外接屏：%s\n",

		PowerAC:      "AC 供电",
		PowerBattery: "电池供电",
		PowerUnknown: "未知",

		LidOpen:    "打开",
		LidClosed:  "合上",
		LidUnknown: "未知",

		ExtDisplayConnected: "已连接",
		ExtDisplayNone:      "无",
		ExtDisplayUnknown:   "未知",

		ScreenLockImmediate: "立即",
		ScreenLockDelayFmt:  "延迟 %d 秒",
		ScreenLockOff:       "关闭",
		ScreenLockUnknown:   "未知",

		RemLessThanMin:  "不足 1 分钟",
		RemHoursMinsFmt: "%d 小时 %d 分",
		RemHoursFmt:     "%d 小时",
		RemMinsFmt:      "%d 分",

		PolicyCondAC:                 "仅接电源（--on ac）",
		PolicyCondBattFmt:            "插电及电池供电（--on battery，下限 %d%% / 恢复 %d%%）",
		PolicyNotEnabledFmt:          "生效条件：未开启（配置：%s）",
		PolicyNotEnabledLeaseBattFmt: "生效条件：未开启（配置：%s；活跃租约覆盖含 --on battery）",
		PolicyIndefiniteAC:           "生效条件：仅接电源（--on ac，一直生效直到 disable）",
		PolicyIndefiniteACLeaseBatt:  "生效条件：仅接电源（--on ac，一直生效直到 disable；活跃租约覆盖含 --on battery）",
		PolicyIndefiniteBattFmt:      "生效条件：插电及电池供电（--on battery，下限 %d%% / 恢复 %d%%，一直生效直到 disable）",
		PolicyTimedFmt:               "生效条件：%s · 到期：%s（剩余 %s）",
		PolicyTimedLeaseBattFmt:      "生效条件：%s · 到期：%s（剩余 %s；活跃租约覆盖含 --on battery）",

		DisplaySleepUnknownVal:         "未知",
		DisplaySleepMinutesFmt:         "%d 分钟",
		DisplaySleepDisabledFmt:        "合盖熄屏：不主动熄灭（display-sleep=0，保留系统现状 %s）",
		DisplaySleepInactiveFmt:        "合盖熄屏：%d 分钟后熄屏（未激活：当前会睡眠）",
		DisplaySleepSkippedExternalFmt: "合盖熄屏：%d 分钟后熄屏（已跳过：检测到外接显示器，保留 displaysleep=%s）",
		DisplaySleepActiveDetailFmt:    "生效中，当前 displaysleep=%s",
		DisplaySleepOriginalProfileFmt: "，原值 AC %d / 电池 %d 分钟",
		DisplaySleepDriftRecovered:     "，检测到漂移已自动自愈",
		DisplaySleepActiveLineFmt:      "合盖熄屏：%d 分钟后熄屏（%s）",
		DisplaySleepUnknownErr:         "未知错误",
		DisplaySleepErrorLineFmt:       "合盖熄屏：%d 分钟后熄屏（异常：%s）",
		DisplaySleepArmedLineFmt:       "合盖熄屏：%d 分钟后熄屏（就绪，当前系统 displaysleep=%s）",

		LockDisabled:                "合盖锁屏：关闭（lock-on-lid-close=off）",
		LockInactive:                "合盖锁屏：开启（未激活：当前会睡眠）",
		LockSkippedExternal:         "合盖锁屏：开启（已跳过：检测到外接显示器）",
		LockFallbackLineFmt:         "合盖锁屏：开启（最近回退 pmset displaysleepnow；警告：%s）",
		LockFailedLineFmt:           "合盖锁屏：开启（最近触发失败：%s）",
		LockTriggeredSACFmt:         "合盖锁屏：开启（就绪，最近触发：%s，方式：SACLockScreenImmediate）",
		LockTriggeredFallbackFmt:    "合盖锁屏：开启（就绪，最近触发：%s，方式：pmset displaysleepnow）",
		LockSkippedNoConsoleUserFmt: "合盖锁屏：开启（就绪，最近合盖无活跃图形登录用户已跳过，系统锁屏策略：%s）",
		LockSkippedCooldownFmt:      "合盖锁屏：开启（就绪，最近合盖处于防抖冷却期已跳过，系统锁屏策略：%s）",
		LockReadyLineFmt:            "合盖锁屏：开启（就绪，系统锁屏策略：%s）",

		StatusLeasesNone:         "保活任务：无\n",
		StatusLeasesHeaderFmt:    "保活任务（%d 个）：\n",
		LeaseModeForeground:      "前台",
		LeaseModeBackground:      "后台",
		StatusLeaseOverridesFmt:  "    策略覆盖：%s\n",
		StatusLeaseLogAndStopFmt: "    日志：%s · 停止：lid-awake lease stop %s\n",
		StatusLeaseStopFmt:       "    停止：lid-awake lease stop %s\n",
		ThermalDaemonStoppedFmt:  "温度保护：已启用（后台服务未运行；当前热压力：%s）",
		ThermalLockedHighFmt:     "温度保护：已触发并锁定（当前热压力：%s；已关闭防睡且不自动恢复，降温后需运行 lid-awake enable）",
		ThermalLockedCooledFmt:   "温度保护：已触发并锁定（当前热压力：%s；仍保持关闭且不自动恢复，请运行 lid-awake enable 解除）",
		ThermalEnabledUnknown:    "温度保护：已启用（当前热压力：unknown，读取失败已安全降级；trapping 及以上自动关闭并锁定）",
		ThermalEnabledFmt:        "温度保护：已启用（当前热压力：%s；trapping 及以上自动关闭并锁定）",
		ThermalOffUnknown:        "温度保护：已关闭（当前热压力：unknown，读取失败已安全降级；护栏已关闭）",
		ThermalOffFmt:            "温度保护：已关闭（当前热压力：%s；护栏已关闭，不告警不阻断）",

		StatusReasonConciseDaemonStopped:   "原因：后台服务未运行\n",
		StatusReasonConciseThermalHigh:     "原因：热压力过高，已触发温度保护并锁定关闭\n",
		StatusReasonConciseThermalLocked:   "原因：已触发温度保护并锁定关闭，不自动恢复\n",
		StatusReasonConciseOnBattery:        "原因：当前电池供电，策略为仅接电源\n",
		StatusReasonConcisePowerUnknown:     "原因：无法确认供电状态，暂时停止防睡\n",
		StatusNextConcisePowerUnknown:       "下一步：检查电源状态或重新插拔电源后重试\n",
		StatusReasonConciseLowBatteryFmt:    "原因：电量 %d%%，低于下限 %d%%\n",
		StatusReasonConciseLowBatteryPaused: "原因：低电量保护暂停，等待充电恢复\n",
		StatusReasonConciseExpired:         "原因：定时防睡已到期\n",
		StatusReasonConciseDriftRecovered:  "原因：检测到系统睡眠设置发生外部漂移，已自动重新施加\n",
		StatusReasonConciseDriftFailed:     "原因：检测到系统睡眠设置发生外部漂移且重施加失败\n",
		StatusStateNotLoadedConcise:        "状态文件：用户目录尚未就绪，暂按安全默认运行，登录后自动加载对齐\n",
		StatusSummaryConciseFmt:            "电源：%s · 电量 %d%% · 盒盖：%s\n",
		PolicyConciseAC:                    "仅接电源",
		PolicyConciseBatt:                  "插电及电池供电",
		PolicyConciseEnabledFmt:            "生效条件：%s",
		PolicyConciseDisabled:              "生效条件：未开启",
		PolicyConciseTimedFmt:              "生效条件：%s · 到期：%s · 剩余 %s",
		PersistentPolicyConciseEnabledFmt:  "持久策略：%s",
		PersistentPolicyConciseDisabled:    "持久策略：未开启",
		PersistentPolicyConciseTimedFmt:    "持久策略：%s · 到期：%s · 剩余 %s",
		LeasePowerAC:                       "仅接电源",
		LeasePowerBattery:                  "允许电池供电",
		DisplaySleepConciseDisabled:        "合盖熄屏：不主动熄灭",
		DisplaySleepConciseSkippedExternal: "合盖熄屏：已跳过 · 检测到外接显示器",
		DisplaySleepConciseError:           "合盖熄屏：异常 · 显示睡眠设置失败",
		DisplaySleepConciseDriftRecovered:  "合盖熄屏：检测到外部漂移，已自动自愈",
		LockConciseDisabled:                "合盖锁屏：已关闭",
		LockConciseSkippedExternal:         "合盖锁屏：已跳过 · 检测到外接显示器",
		LockConciseFallbackDelay:           "合盖锁屏：警告 · 已回退熄屏锁屏，系统锁屏存在延迟",
		LockConciseFallbackDisplayOnly:     "合盖锁屏：警告 · 系统锁屏已关闭，仅熄屏未锁屏",
		LockConciseFallbackUnknownPolicy:   "合盖锁屏：警告 · 已回退熄屏，无法确认系统锁屏策略",
		LockConciseFailed:                  "合盖锁屏：失败 · 合盖锁屏触发失败",
		StatusLeasesConciseFmt:             "保活任务：%d 个 · %s · %s\n",
		ThermalConciseLocked:               "温度保护：已触发并锁定",
		ThermalConciseUnknown:              "温度保护：热压力读取失败，已安全降级",
		ThermalConciseOffUnknown:           "温度保护：已关闭 · 热压力读取失败",
		ThermalConciseOffHigh:              "温度保护：已关闭 · 当前热压力过高",
		ThermalConciseHigh:                 "温度保护：当前热压力过高",

		ErrLeaseUnknownSubcmdFmt:   "参数错误：未知 lease 子命令 %q（仅支持 list / stop）。运行 lid-awake lease --help 查看用法。\n",
		ErrLeaseListUnsupportedArg: "参数错误：lease list 不支持参数 %q。\n",
		ErrLeaseListFailedPrefix:   "查询活跃租约失败",
		ErrLeaseListMarshalJSONFmt: "序列化租约 JSON 失败：%v\n",
		LeaseListEmpty:             "当前无活跃保活租约。\n",
		LeaseListHeaderFmt:         "活跃保活租约（%d 个）：\n",
		LeaseListStartedOverrides:  "    启动时间：%s · 策略覆盖：%s\n",
		LeaseListStartedInherit:    "    启动时间：%s · 策略：继承全局\n",
		LeaseListLogFmt:            "    日志：%s\n",
		LeaseListStopFmt:           "    停止：lid-awake lease stop %s\n",
		ErrLeaseStopUsage:          "参数错误：用法为 lid-awake lease stop <lease_id>。",
		ErrLeaseStopUnsupportedArg: "参数错误：lease stop 不支持参数 %q。用法：lid-awake lease stop <lease_id>\n",
		ErrLeaseStopNotFoundFmt:    "未找到活跃租约 %s（可能已结束）。运行 lid-awake lease list 查看当前活跃租约。\n",
		ErrLeaseStopForbiddenFmt:   "权限不足：租约 %s 不属于当前用户。如需强制停止，请使用管理员权限运行：sudo lid-awake lease stop %s\n",
		ErrLeaseStopFailedFmt:      "停止保活租约失败：%v\n",
		MsgLeaseStoppedExitedFmt:   "已停止保活租约 %s（已向进程 %d 发送 %s，进程已退出）。\n",
		MsgLeaseStoppedExitingFmt:  "已停止保活租约 %s（已向进程 %d 发送 %s，进程仍在退出中）。\n",
		MsgLeaseStoppedAlreadyFmt:  "已停止保活租约 %s（目标进程 %d 已退出，租约已释放）。\n",
		MsgLeaseStopStillAwake:     "当前仍有生效的持久策略或其他活跃租约，合盖仍保持不睡眠。",
		MsgLeaseStopRestoredSleep:  "当前无其他生效策略或租约，已恢复默认合盖睡眠。",

		ErrRunMissingOn:           "参数错误：--on 缺少参数值（可选值：ac | battery）。",
		ErrRunInvalidOnFmt:        "参数错误：--on 仅支持 ac 或 battery，收到 %q。",
		ErrRunInvalidDisplaySleep: "参数错误：display-sleep 必须为 %d..%d 之间的整数（单位分钟，0 表示不主动熄灭）。例：lid-awake run --display-sleep 0 -- <cmd>",
		ErrRunInvalidLock:         "参数错误：lock-on-lid-close 仅支持 on 或 off。例：lid-awake run --lock-on-lid-close off -- <cmd>",
		ErrRunNoFor:               "参数错误：run 不支持 --for 参数。定时保活请使用：lid-awake enable --for <duration>",
		ErrRunNoMinBattery:        "参数错误：run 不支持 --min-battery（低电量护栏全局生效）。请使用：lid-awake config set min-battery <pct>",
		ErrRunNoThermalGuardrail:  "参数错误：run 不支持 --thermal-guardrail（温度护栏全局生效）。请使用：lid-awake config set thermal-guardrail <on|off>",
		ErrRunNoDuration:          "参数错误：不支持 --duration；定时保活请使用：lid-awake enable --for <duration>",
		ErrRunNoOnBatteryAlias:    "参数错误：不支持该参数，请使用 --on battery。",
		ErrRunUnsupportedArgFmt:   "参数错误：run 不支持参数 %q。运行 lid-awake run --help 查看用法。",
		ErrRunMissingDashDash:     "参数错误：run 必须使用 -- 分隔待执行命令，例如：lid-awake run -- <cmd> [args...]",
		ErrRunMissingCmd:          "参数错误：缺少待执行命令。用法：lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]",
		ErrRunAcquireLeasePrefix:  "申请保活租约失败",
		ErrRunStartCmdFmt:         "启动命令失败（%s）：%v\n",
		ErrRunConnectDaemonPrefix: "连接后台服务失败",
		ErrRunLocateExeFmt:        "无法定位 lid-awake 可执行文件：%v\n",
		ErrRunResolveLogDirFmt:    "无法解析日志目录：%v\n",
		ErrRunCreatePipeFmt:       "创建启动通信管道失败：%v\n",
		ErrRunOpenDevNullFmt:      "打开 %s 失败：%v\n",
		ErrRunStartStage1Fmt:      "启动后台脱离进程失败：%v\n",
		ErrRunNoHandshakeFmt:      "后台任务启动失败：未收到启动确认（%v）\n",
		ErrRunParseHandshakeFmt:   "后台任务启动确认解析失败：%v\n",
		ErrRunDetachFailedGeneric: "后台任务启动失败",
		MsgDetachStartedHeader:    "已在后台启动保活任务\n",
		MsgDetachLeaseIDFmt:       "  lease_id:    %s\n",
		MsgDetachWrapperPIDFmt:    "  wrapper PID: %d\n",
		MsgDetachChildPIDFmt:      "  子进程 PID:  %d\n",
		MsgDetachOverridesFmt:     "  策略覆盖:    %s\n",
		MsgDetachLogPathFmt:       "  日志路径:    %s\n",
		MsgDetachViewLeases:       "  查看租约:    lid-awake lease list\n",
		MsgDetachViewStatus:       "  查看状态:    lid-awake status\n",
		MsgDetachViewLogFmt:       "  查看日志:    tail -f %s\n",
		MsgDetachStopTaskFmt:      "  停止任务:    lid-awake lease stop %s\n",
		ErrDetachLocateExeFmt:     "定位可执行文件失败：%v",
		ErrDetachOpenDevNullFmt:   "打开 /dev/null 失败：%v",
		ErrDetachStartWrapperFmt:  "启动后台 wrapper 失败：%v",
		ErrDetachAcquireLeaseFmt:  "申请保活租约失败：%v",
		ErrDetachDaemonUnavailFmt: "后台服务未运行（无法连接 %s）。请先运行：sudo lid-awake install",
		ErrDetachInvalidArgFmt:    "参数错误：%s",
		ErrDetachCreateLogDirFmt:  "创建日志目录 %s 失败：%v",
		ErrDetachCreateLogFileFmt: "创建日志文件 %s 失败：%v",
		ErrDetachCreateLogPipeFmt: "创建日志管道失败：%v",
		WarnLeaseThermalLocked:    "警告：已登记保活租约，但当前已触发温度护栏并锁定关闭（thermal），暂未阻止睡眠；请待设备降温后运行 lid-awake enable 解除。",
		WarnLeaseOnBattery:        "警告：已登记保活租约，但当前电池供电且策略为「仅接电源」（on-battery），暂未阻止睡眠；接通电源后自动生效。",
		WarnLeaseLowBattery:       "警告：已登记保活租约，但当前电量低于阈值（low-battery），暂未阻止睡眠；充回恢复阈值后自动生效。",

		ErrInstallUnsupportedArgFmt:   "参数错误：install 不支持参数 %q。\n",
		MsgInstallSuccessLine1Fmt:     "✓ 后台服务安装并启动成功（用户：%s，状态文件：%s/.lid-awake/state.json）。\n",
		MsgInstallSuccessLine2:        "当前默认处于关闭状态（enabled=false；合盖默认熄屏 display-sleep=1 分钟、锁屏 lock-on-lid-close=on）。运行 lid-awake enable 开启合盖防睡。",
		MsgInstallSuccessEnabledLine2: "既有持久防睡策略已保留，当前处于开启状态（enabled=true），无需重复运行 lid-awake enable。",
		MsgInstallSkippedEnv:          "已跳过后台服务检查（已设置跳过环境变量）。",
		MsgInstallAlreadyRunning:      "后台服务已在运行，已幂等跳过重复加载。",
		MsgInstallAdvVersionLagFmt:    "提示：运行中的后台服务版本（%s）落后于当前 CLI（%s）；如需将新版部署到 /Library/Application Support/lid-awake/lid-awake 并重启服务，请运行：sudo lid-awake install\n",
		MsgInstallAdvPlistMissing:     "提示：后台服务仍在运行，但缺少 /Library/LaunchDaemons/com.lid-awake.daemon.plist；如需修复请运行：sudo lid-awake install",
		MsgInstallAdvPlistLegacyPath:  "提示：当前 LaunchDaemon plist 仍指向旧路径（非 /Library/Application Support/lid-awake/lid-awake）；如需迁移请运行：sudo lid-awake install",
		MsgInstallAdvProbeConflict:    "提示：launchd 与后台服务 socket 状态不一致；如需修复请运行：sudo lid-awake install",
		WarnInstallUnknownDegradedFmt: "警告：无法确认后台服务状态（%s），为避免误覆写已跳过（不会阻断 brew 安装/升级）；如需安装或修复请手动运行：sudo lid-awake install\n",
		MsgInstallFromBrewNeedsSudo:      "提示：尚未注册后台服务；请在终端运行 sudo lid-awake install 完成一次性安装（不会阻断 brew 安装/升级）。",
		MsgInstallFromBrewInstalled:      "✓ 后台服务已完成安装并启动。",
		WarnInstallFromBrewDisplayNotice: "警告：安装前未能完整记录 displaysleep 原值，已继续完成安装；卸载时请按需手动调整 displaysleep。",
		WarnInstallFromBrewUnsupported:   "警告：当前平台不支持后台服务（仅支持 Apple Silicon macOS darwin/arm64），已跳过（不会阻断 brew 安装/升级）。",
		WarnInstallFromBrewFailed:        "警告：自动安装后台服务未完成，已降级跳过（不会阻断 brew 安装/升级）；请手动运行：sudo lid-awake install",
		ErrUninstallUnsupportedArgFmt: "参数错误：uninstall 不支持参数 %q。\n",
		MsgUninstallRestored:          "卸载完成：已恢复默认合盖睡眠，显示睡眠（displaysleep）已还原，并清理后台服务与状态文件。",
		MsgUninstallSkipped:           "卸载完成：已恢复默认合盖睡眠，显示睡眠（displaysleep）无快照，已跳过，并清理后台服务与状态文件。",
		WarnUninstallNoSnapshot:       "警告：未找到安装前 displaysleep 快照，未自动修改显示睡眠设置；如需调整请手动执行 pmset。",
		ErrVersionUnsupportedArgFmt:   "参数错误：version 不支持参数 %q。\n",
		ErrResetUnavailable:           "reset 暂未开放（计划于 v2 提供）；关闭防睡请使用：lid-awake disable",
		ErrLockScreenExtraArgs:        "参数错误：__lock-screen 不接受任何外部参数。",
		ErrLockScreenFailedFmt:        "锁屏失败：%v\n",
		ErrDaemonMissingSocket:        "参数错误：--socket 缺少路径",
		ErrDaemonMissingBootstrap:     "参数错误：--bootstrap 缺少路径",
		ErrDaemonMissingStatePath:     "参数错误：--state-path 缺少路径",
		ErrDaemonUnsupportedArgFmt:    "参数错误：daemon 不支持参数 %q\n",

		ErrUpgradeUnsupportedArgFmt:   "参数错误：upgrade 不支持参数 %q。用法：lid-awake upgrade [tag]\n",
		ErrUpgradeTooManyArgs:         "参数错误：upgrade 最多接受一个版本标签参数。用法：lid-awake upgrade [tag]",
		ErrUpgradeInvalidTagFmt:       "参数错误：%v\n",
		MsgUpgradeAlreadyTargetFmt:    "当前已是目标版本 %s，无需重复下载。\n",
		MsgUpgradeAlreadyLatestFmt:    "当前已是最新版本（%s），无需更新。\n",
		MsgUpgradeAheadOfLatestFmt:    "当前版本（%s）已高于最新 Release（%s），未执行降级。如需切换至指定版本，请运行：lid-awake upgrade %s\n",
		UpgradeActionUpgrade:          "升级",
		UpgradeActionDowngrade:        "降级",
		WarnUpgradeDowngrade:          "正在执行降级：这会安装较旧版本，若需恢复请使用 upgrade <tag>。",
		MsgUpgradeDoneFmt:             "✓ 已完成%s：%s -> %s\n",
		MsgUpgradeBinaryPathFmt:       "二进制路径：%s\n",
		MsgUpgradeSHA256OKFmt:         "SHA256 校验：通过（%s）\n",
		MsgUpgradeBackupFmt:           "旧版本备份：%s（回滚命令：mv %s %s）\n",
		MsgUpgradeConfigPreserved:     "用户配置保留：~/.lid-awake 配置与状态未修改。",
		WarnUpgradeDaemonRunning:      "检测到后台服务正在运行，仍会继续使用已部署的旧版二进制；升级后请按需运行 sudo lid-awake install。",
		MsgUpgradeDaemonNoticeLine1:   "注意：检测到后台服务正在运行（仍执行 /Library/Application Support/lid-awake/lid-awake 中的旧版二进制）。本次升级采用原子替换且不会自动执行 install 或重启服务；",
		MsgUpgradeDaemonNoticeLine2:   "升级完成后请按需运行以下命令，将新版原子部署到 root 托管路径并重启后台服务：",
		MsgUpgradeDaemonAltInstall:    "  说明：单靠 launchctl kickstart 不会替换已部署的后台服务二进制；重装会保留既有 ~/.lid-awake 配置与状态。",
		WarnUpgradeGatekeeper:         "GitHub Release 产物目前未正式签名/未公证（仅 ad-hoc 签名）；首次运行可能被 macOS Gatekeeper 拦截。",
		MsgUpgradeGatekeeperHint:      "签名提示：首次运行如被 macOS Gatekeeper 拦截，请在 Finder 中右键打开，或在终端执行：",
		ErrUpgradeFailedFmt:           "升级失败：%v\n",
		ErrUpgradeInvalidTagDetailFmt: "参数错误：%s。用法：lid-awake upgrade [tag]\n",
		ErrUpgradeUnsupportedPlatFmt:  "环境不支持：%s\n",
		ErrUpgradeHomebrewFmt:         "检测到当前 lid-awake 通过 Homebrew 安装（%s），请使用 brew upgrade lid-awake 升级。\n",
		ErrUpgradePermissionFmt:       "权限不足：无法写入 %s。请使用管理员权限运行：sudo lid-awake upgrade%s\n",
		ErrUpgradeNetworkFmt:          "查询或下载 GitHub Release 失败（%s）。请检查网络连接或稍后重试。\n",
		ErrUpgradeNotFoundFmt:         "%s。请确认版本号或查看 https://github.com/fimreal/lid-awake/releases 。\n",
		ErrUpgradeRateLimitFmt:        "%s。请稍后重试，或设置 GITHUB_TOKEN 环境变量后重试。\n",
		ErrUpgradeAPIFmt:              "查询 GitHub Release 失败（%s）。请稍后重试或查看 https://github.com/fimreal/lid-awake/releases 。\n",
		ErrUpgradeNoAssetFmt:          "Release %s 缺少适配产物 %s 或 SHA256SUMS，请检查 https://github.com/fimreal/lid-awake/releases 确认发布资产。\n",
		ErrUpgradeChecksumFmt:         "校验失败：%s（已中止替换，当前二进制未修改）。请重新尝试或手动核验 Release 页面。\n",
		ErrUpgradeExtractFmt:          "解包产物失败：%s（已中止替换，当前二进制未修改）。\n",

		ErrCompletionUnknownShellFmt:   "参数错误：不支持的 shell %q（仅支持 bash、zsh、fish，严格小写）。例：lid-awake completion zsh\n",
		ErrCompletionUnsupportedArgFmt: "参数错误：completion 不支持参数 %q。用法：lid-awake completion <bash|zsh|fish>（例：lid-awake completion zsh）\n",
		ErrCompletionTooManyArgs:       "参数错误：completion 仅接受一个 shell 参数（bash、zsh 或 fish）。例：lid-awake completion zsh",
		ErrCompletionWriteFailedFmt:    "输出补全脚本失败：%v\n",
	},

	LanguageTraditionalChinese: {
		WarnPrefix:            "警告：%s\n",
		ErrInvalidArgFmt:      "參數錯誤：%s\n",
		ErrUnknownCommand:     "參數錯誤：未知命令 %q。執行 lid-awake help 查看可用命令。\n",
		ErrUnknownCommandHelp: "未知命令 %q。執行 lid-awake help 查看可用命令。",
		ErrHelpTooManyArgs:    "參數錯誤：help 最多接受一個子命令名稱。用法：lid-awake help [cmd]",
		ErrDaemonUnavailable:  "背景服務未執行（無法連線 %s）。請先執行：sudo lid-awake install\n",
		ErrUnauthorized:       "權限不足：無法驗證目前本機使用者身分（LOCAL_PEERCRED 驗證失敗）。",
		ErrForbiddenFmt:       "權限不足：%s\n",
		ErrOpFailedFmt:        "%s：%v\n",

		ErrEnableMissingOn:         "參數錯誤：--on 缺少參數值（可選值：ac | battery）。",
		ErrEnableMissingFor:        "參數錯誤：--for 缺少時長參數，例如：--for 2h",
		ErrEnableNoDuration:        "參數錯誤：不支援 --duration，請使用 --for <duration>。",
		ErrEnableNoOnBatteryAlias:  "參數錯誤：不支援該參數，請使用 --on battery。",
		ErrEnableNoMinBattery:      "參數錯誤：enable 不接受 --min-battery，請使用：lid-awake config set min-battery <pct>",
		ErrEnableNoDisplaySleep:    "參數錯誤：enable 不接受 --display-sleep，請使用：lid-awake config set display-sleep <分鐘>",
		ErrEnableNoLockOnLidClose:   "參數錯誤：enable 不接受 --lock-on-lid-close，請使用：lid-awake config set lock-on-lid-close <on|off>",
		ErrEnableNoThermalGuardrail: "參數錯誤：enable 不接受 --thermal-guardrail，請使用：lid-awake config set thermal-guardrail <on|off>",
		ErrEnableUnsupportedArgFmt: "參數錯誤：enable 不支援參數 %q。執行 lid-awake enable --help 查看用法。\n",
		ErrEnableInvalidOnFmt:      "參數錯誤：--on 僅支援 ac 或 battery，收到 %q。\n",
		ErrEnableInvalidForFmt:     "參數錯誤：--for 必須為大於 0 的合法時長（如 30m、2h、1h30m），收到 %q。\n",
		ErrEnableFailedPrefix:      "開啟防睡策略失敗",
		MsgEnableThermalLockedFmt:  "! 目前熱壓力過高（%s），溫度護欄已觸發並鎖定關閉；請待裝置降溫後重新執行 lid-awake enable。\n",
		MsgEnableOnBattery:         "✓ 已開啟策略，但目前電池供電暫不生效；接通電源後自動生效，或執行 lid-awake enable --on battery",
		MsgEnableLowBatteryFmt:     "! 已開啟策略（--on battery），但目前電量 %d%% 低於下限 %d%% 暫不生效；充回 %d%% 自動恢復。\n",
		MsgEnableWithExpiryFmt:     "✓ 已開啟合蓋防睡（--on %s，到期：%s）。\n",
		MsgEnableIndefiniteFmt:     "✓ 已開啟合蓋防睡（--on %s，一直生效直到 disable）。\n",
		MsgEnableThermalHintOn:     "提示：預設熱壓力達到 trapping 才自動關閉防睡（heavy 屬正常降頻不干預），可用 lid-awake config set thermal-guardrail off 關閉。",
		MsgEnableThermalHintOff:    "提示：目前溫度護欄已關閉（thermal-guardrail=off），合蓋保活不受熱壓力觸發中斷，請自行保證物理散熱。",

		ErrDisableUnsupportedArgFmt: "參數錯誤：disable 不支援參數 %q。\n",
		ErrDisableFailedPrefix:      "關閉防睡策略失敗",
		MsgDisableActiveLeasesFmt:   "! 已關閉持久策略，但目前仍有 %d 個 run 任務正在保活，任務結束後將恢復合蓋睡眠。\n",
		WarnDisableActiveLeasesFmt:  "警告：仍有 %d 個活躍保活租約，合蓋防睡尚未完全關閉。執行 lid-awake lease list 查看。\n",
		MsgDisableSuccess:           "✓ 已關閉合蓋防睡，已恢復預設合蓋睡眠。",

		ErrConfigGetExtraArgFmt:       "參數錯誤：config get 不接受額外參數 %q。\n",
		ErrConfigGetFailedPrefix:      "讀取設定失敗",
		ErrConfigSetUsage:             "參數錯誤：用法為 lid-awake config set <min-battery|display-sleep|lock-on-lid-close|thermal-guardrail> <value>。",
		ErrConfigMinBatteryRangeFmt:   "參數錯誤：min-battery 必須為 %d..%d 之間的整數，收到 %q。例：lid-awake config set min-battery 20\n",
		ErrConfigSetFailedPrefix:      "更新設定失敗",
		MsgConfigMinBatteryUpdatedFmt: "已更新 min-battery = %d%%（恢復閾值自動為 %d%%）。\n",
		ErrConfigDisplaySleepRangeFmt: "參數錯誤：display-sleep 必須為 %d..%d 之間的整數（單位分鐘，0 表示不主動熄滅）。例：lid-awake config set display-sleep 1\n",
		MsgConfigDisplaySleepZero:     "已更新 display-sleep = 0（不主動熄滅，保留系統現狀）。",
		MsgConfigDisplaySleepMinsFmt:  "已更新 display-sleep = %d 分鐘。\n",
		ErrConfigLockOnLidCloseVal:    "參數錯誤：lock-on-lid-close 僅支援 on 或 off。例：lid-awake config set lock-on-lid-close on",
		MsgConfigLockOnLidCloseOn:     "已更新 lock-on-lid-close = on（合蓋保活時自動鎖屏）。",
		MsgConfigLockOnLidCloseOff:    "已更新 lock-on-lid-close = off（合蓋保活時不自動鎖屏）。",
		ErrConfigThermalGuardrailVal:  "參數錯誤：thermal-guardrail 僅支援 on 或 off。例：lid-awake config set thermal-guardrail off",
		MsgConfigThermalGuardrailOn:   "已更新 thermal-guardrail = on（熱壓力達到 trapping 及以上時自動關閉防睡並鎖定，heavy 及以下不干預）。",
		MsgConfigThermalGuardrailOff:  "已更新 thermal-guardrail = off（已關閉溫度護欄，任何熱壓力等級均不告警不阻斷，請自行保證物理散熱）。",
		ErrConfigUnsupportedKeyFmt:    "參數錯誤：不支援的設定鍵 %q（支援：min-battery、display-sleep、lock-on-lid-close、thermal-guardrail）。\n",
		ErrConfigUnknownSubcmdFmt:     "參數錯誤：未知 config 子命令 %q（僅支援 get / set）。\n",

		CfgMinBatteryLineFmt:    "min_battery:        %d%% (恢復閾值: %d%%)\n",
		CfgDisplaySleepZeroLine: "display_sleep:      0 分鐘 (不主動熄滅)\n",
		CfgDisplaySleepLineFmt:  "display_sleep:      %d 分鐘 (0 = 不主動熄滅)\n",
		CfgExpiresNullLine:      "expires_at:         null (一直生效直到 disable)\n",

		ErrStatusUnsupportedArgFmt: "參數錯誤：status 不支援參數 %q。\n",
		ErrStatusQueryFailedFmt:    "查詢狀態失敗：%v\n",
		ErrStatusMarshalJSONFmt:    "序列化狀態 JSON 失敗：%v\n",

		WarnOriginalDisplaySleepUnknown: "無法自動確認原始 displaysleep 值，解除安裝可能無法還原；如需調整請手動執行 sudo pmset -a displaysleep <分鐘>。",
		WarnDisplaySleepErrorFmt:        "顯示器睡眠設定操作失敗：%s；請檢查 pmset 狀態。",
		WarnLockFallbackFmt:             "主鎖屏方式失敗，已回退到 pmset displaysleepnow：%s",
		WarnLockFailedFmt:               "最近一次合蓋鎖屏失敗：%s",
		WarnSleepDriftFailed:            "偵測到系統 SleepDisabled 漂移，自動重新套用失敗；請檢查 /var/log/lid-awake.log。",
		WarnLowBatteryPausedFmt:         "低電量護欄已暫停保活（目前 %d%%，恢復閾值 %d%%）。",
		WarnThermalLockedFmt:            "溫度護欄已觸發並鎖定關閉（目前熱壓力：%s），不自動恢復；請待裝置降溫後執行 lid-awake enable 解除。",
		WarnThermalUnknown:              "無法讀取系統熱壓力等級（已安全降級為 unknown），溫度護欄暫未觸發。",

		StatusLidWillNotSleep:           "合蓋後：不會睡眠",
		StatusLidWillNotSleepBothFmt:    "（持久策略：已開啟；活躍保活任務：%d 個）",
		StatusLidWillNotSleepExpiryFmt:  "（到期：%s，剩餘 %s）",
		StatusLidWillNotSleepIndefinite: "（一直生效直到 disable）",
		StatusLidWillNotSleepLeasesFmt:  "（活躍保活任務：%d 個）",
		StatusLidWillSleep:              "合蓋後：會睡眠\n",

		StatusReasonDaemonStopped:    "原因：背景服務未執行（daemon-stopped）\n",
		StatusNextDaemonStopped:      "下一步：執行 sudo lid-awake install 安裝並啟動服務\n",
		StatusReasonThermalHighFmt:   "原因：目前熱壓力過高（%s），已觸發溫度保護並鎖定關閉，不自動恢復（thermal）\n",
		StatusNextThermalHigh:        "下一步：請待裝置降溫後重新執行 lid-awake enable\n",
		StatusReasonThermalLockedFmt: "原因：已觸發溫度保護並鎖定關閉（目前熱壓力：%s），不自動恢復（thermal）\n",
		StatusNextThermalLocked:      "下一步：確認裝置已降溫後執行 lid-awake enable 重新開啟\n",
		StatusReasonOnBattery:        "原因：目前電池供電，策略為「僅接電源」（on-battery）\n",
		StatusNextOnBattery:        "下一步：接上電源後自動生效，或執行 lid-awake enable --on battery\n",
		StatusReasonLowBatteryFmt:  "原因：電量 %d%%，低於下限 %d%%（充回 %d%% 自動恢復）（low-battery）\n",
		StatusLowBatteryDetailFmt:    "電量 %d%%，下限 %d%%，充回 %d%% 自動恢復，low-battery",
		StatusNextLowBattery:       "下一步：接通電源充電後自動恢復\n",
		StatusReasonExpired:        "原因：定時防睡已到期並自動失效（expired）\n",
		StatusNextExpired:          "下一步：如需繼續防睡，請執行 lid-awake enable\n",
		StatusReasonDriftRecovered: "原因：偵測到系統 SleepDisabled 發生外部漂移，已自動重新套用（config-drift）\n",
		StatusReasonDriftFailed:    "原因：偵測到系統 SleepDisabled 發生外部漂移且重套用失敗（config-drift）\n",
		StatusNextDriftFailed:      "下一步：檢查 /var/log/lid-awake.log 或重新執行 sudo lid-awake install\n",

		StatusStateNotLoaded: "狀態檔：使用者目錄尚未就緒，暫按安全預設運作，登入後自動載入對齊\n",
		StatusSummaryLineFmt: "電源：%s · 電量 %d%% · 盒蓋：%s · 外接顯示器：%s\n",

		PowerAC:      "AC 供電",
		PowerBattery: "電池供電",
		PowerUnknown: "未知",

		LidOpen:    "打開",
		LidClosed:  "合上",
		LidUnknown: "未知",

		ExtDisplayConnected: "已連線",
		ExtDisplayNone:      "無",
		ExtDisplayUnknown:   "未知",

		ScreenLockImmediate: "立即",
		ScreenLockDelayFmt:  "延遲 %d 秒",
		ScreenLockOff:       "關閉",
		ScreenLockUnknown:   "未知",

		RemLessThanMin:  "不足 1 分鐘",
		RemHoursMinsFmt: "%d 小時 %d 分",
		RemHoursFmt:     "%d 小時",
		RemMinsFmt:      "%d 分",

		PolicyCondAC:                 "僅接電源（--on ac）",
		PolicyCondBattFmt:            "插電及電池供電（--on battery，下限 %d%% / 恢復 %d%%）",
		PolicyNotEnabledFmt:          "生效條件：未開啟（設定：%s）",
		PolicyNotEnabledLeaseBattFmt: "生效條件：未開啟（設定：%s；活躍租約覆寫含 --on battery）",
		PolicyIndefiniteAC:           "生效條件：僅接電源（--on ac，一直生效直到 disable）",
		PolicyIndefiniteACLeaseBatt:  "生效條件：僅接電源（--on ac，一直生效直到 disable；活躍租約覆寫含 --on battery）",
		PolicyIndefiniteBattFmt:      "生效條件：插電及電池供電（--on battery，下限 %d%% / 恢復 %d%%，一直生效直到 disable）",
		PolicyTimedFmt:               "生效條件：%s · 到期：%s（剩餘 %s）",
		PolicyTimedLeaseBattFmt:      "生效條件：%s · 到期：%s（剩餘 %s；活躍租約覆寫含 --on battery）",

		DisplaySleepUnknownVal:         "未知",
		DisplaySleepMinutesFmt:         "%d 分鐘",
		DisplaySleepDisabledFmt:        "合蓋熄屏：不主動熄滅（display-sleep=0，保留系統現狀 %s）",
		DisplaySleepInactiveFmt:        "合蓋熄屏：%d 分鐘後熄屏（未啟用：目前會睡眠）",
		DisplaySleepSkippedExternalFmt: "合蓋熄屏：%d 分鐘後熄屏（已略過：偵測到外接顯示器，保留 displaysleep=%s）",
		DisplaySleepActiveDetailFmt:    "生效中，目前 displaysleep=%s",
		DisplaySleepOriginalProfileFmt: "，原值 AC %d / 電池 %d 分鐘",
		DisplaySleepDriftRecovered:     "，偵測到漂移已自動自癒",
		DisplaySleepActiveLineFmt:      "合蓋熄屏：%d 分鐘後熄屏（%s）",
		DisplaySleepUnknownErr:         "未知錯誤",
		DisplaySleepErrorLineFmt:       "合蓋熄屏：%d 分鐘後熄屏（異常：%s）",
		DisplaySleepArmedLineFmt:       "合蓋熄屏：%d 分鐘後熄屏（就緒，目前系統 displaysleep=%s）",

		LockDisabled:                "合蓋鎖屏：關閉（lock-on-lid-close=off）",
		LockInactive:                "合蓋鎖屏：開啟（未啟用：目前會睡眠）",
		LockSkippedExternal:         "合蓋鎖屏：開啟（已略過：偵測到外接顯示器）",
		LockFallbackLineFmt:         "合蓋鎖屏：開啟（最近回退 pmset displaysleepnow；警告：%s）",
		LockFailedLineFmt:           "合蓋鎖屏：開啟（最近觸發失敗：%s）",
		LockTriggeredSACFmt:         "合蓋鎖屏：開啟（就緒，最近觸發：%s，方式：SACLockScreenImmediate）",
		LockTriggeredFallbackFmt:    "合蓋鎖屏：開啟（就緒，最近觸發：%s，方式：pmset displaysleepnow）",
		LockSkippedNoConsoleUserFmt: "合蓋鎖屏：開啟（就緒，最近合蓋無活躍圖形登入使用者已略過，系統鎖屏策略：%s）",
		LockSkippedCooldownFmt:      "合蓋鎖屏：開啟（就緒，最近合蓋處於防抖冷卻期已略過，系統鎖屏策略：%s）",
		LockReadyLineFmt:            "合蓋鎖屏：開啟（就緒，系統鎖屏策略：%s）",

		StatusLeasesNone:         "保活任務：無\n",
		StatusLeasesHeaderFmt:    "保活任務（%d 個）：\n",
		LeaseModeForeground:      "前景",
		LeaseModeBackground:      "背景",
		StatusLeaseOverridesFmt:  "    策略覆寫：%s\n",
		StatusLeaseLogAndStopFmt: "    日誌：%s · 停止：lid-awake lease stop %s\n",
		StatusLeaseStopFmt:       "    停止：lid-awake lease stop %s\n",
		ThermalDaemonStoppedFmt:  "溫度保護：已啟用（背景服務未執行；目前熱壓力：%s）",
		ThermalLockedHighFmt:     "溫度保護：已觸發並鎖定（目前熱壓力：%s；已關閉防睡且不自動恢復，降溫後需執行 lid-awake enable）",
		ThermalLockedCooledFmt:   "溫度保護：已觸發並鎖定（目前熱壓力：%s；仍保持關閉且不自動恢復，請執行 lid-awake enable 解除）",
		ThermalEnabledUnknown:    "溫度保護：已啟用（目前熱壓力：unknown，讀取失敗已安全降級；trapping 及以上自動關閉並鎖定）",
		ThermalEnabledFmt:        "溫度保護：已啟用（目前熱壓力：%s；trapping 及以上自動關閉並鎖定）",
		ThermalOffUnknown:        "溫度保護：已關閉（目前熱壓力：unknown，讀取失敗已安全降級；護欄已關閉）",
		ThermalOffFmt:            "溫度保護：已關閉（目前熱壓力：%s；護欄已關閉，不告警不阻斷）",

		StatusReasonConciseDaemonStopped:   "原因：背景服務未執行\n",
		StatusReasonConciseThermalHigh:     "原因：熱壓力過高，已觸發溫度保護並鎖定關閉\n",
		StatusReasonConciseThermalLocked:   "原因：已觸發溫度保護並鎖定關閉，不自動恢復\n",
		StatusReasonConciseOnBattery:        "原因：目前電池供電，策略為僅接電源\n",
		StatusReasonConcisePowerUnknown:     "原因：無法確認供電狀態，暫時停止防睡\n",
		StatusNextConcisePowerUnknown:       "下一步：檢查電源狀態或重新插拔電源後重試\n",
		StatusReasonConciseLowBatteryFmt:    "原因：電量 %d%%，低於下限 %d%%\n",
		StatusReasonConciseLowBatteryPaused: "原因：低電量保護暫停，等待充電恢復\n",
		StatusReasonConciseExpired:         "原因：定時防睡已到期\n",
		StatusReasonConciseDriftRecovered:  "原因：偵測到系統睡眠設定發生外部漂移，已自動重新套用\n",
		StatusReasonConciseDriftFailed:     "原因：偵測到系統睡眠設定發生外部漂移且重新套用失敗\n",
		StatusStateNotLoadedConcise:        "狀態檔：使用者家目錄尚未就緒，暫按安全預設執行，登入後自動載入對齊\n",
		StatusSummaryConciseFmt:            "電源：%s · 電量 %d%% · 盒蓋：%s\n",
		PolicyConciseAC:                    "僅接電源",
		PolicyConciseBatt:                  "插電及電池供電",
		PolicyConciseEnabledFmt:            "生效條件：%s",
		PolicyConciseDisabled:              "生效條件：未開啟",
		PolicyConciseTimedFmt:              "生效條件：%s · 到期：%s · 剩餘 %s",
		PersistentPolicyConciseEnabledFmt:  "持久策略：%s",
		PersistentPolicyConciseDisabled:    "持久策略：未開啟",
		PersistentPolicyConciseTimedFmt:    "持久策略：%s · 到期：%s · 剩餘 %s",
		LeasePowerAC:                       "僅接電源",
		LeasePowerBattery:                  "允許電池供電",
		DisplaySleepConciseDisabled:        "合蓋熄屏：不主動熄滅",
		DisplaySleepConciseSkippedExternal: "合蓋熄屏：已略過 · 偵測到外接顯示器",
		DisplaySleepConciseError:           "合蓋熄屏：異常 · 顯示器睡眠設定失敗",
		DisplaySleepConciseDriftRecovered:  "合蓋熄屏：偵測到外部漂移，已自動自癒",
		LockConciseDisabled:                "合蓋鎖屏：已關閉",
		LockConciseSkippedExternal:         "合蓋鎖屏：已略過 · 偵測到外接顯示器",
		LockConciseFallbackDelay:           "合蓋鎖屏：警告 · 已回退熄屏鎖屏，系統鎖屏存在延遲",
		LockConciseFallbackDisplayOnly:     "合蓋鎖屏：警告 · 系統鎖屏已關閉，僅熄屏未鎖屏",
		LockConciseFallbackUnknownPolicy:   "合蓋鎖屏：警告 · 已回退熄屏，無法確認系統鎖屏策略",
		LockConciseFailed:                  "合蓋鎖屏：失敗 · 合蓋鎖屏觸發失敗",
		StatusLeasesConciseFmt:             "保活任務：%d 個 · %s · %s\n",
		ThermalConciseLocked:               "溫度保護：已觸發並鎖定",
		ThermalConciseUnknown:              "溫度保護：熱壓力讀取失敗，已安全降級",
		ThermalConciseOffUnknown:           "溫度保護：已關閉 · 熱壓力讀取失敗",
		ThermalConciseOffHigh:              "溫度保護：已關閉 · 目前熱壓力過高",
		ThermalConciseHigh:                 "溫度保護：目前熱壓力過高",

		ErrLeaseUnknownSubcmdFmt:   "參數錯誤：未知 lease 子命令 %q（僅支援 list / stop）。執行 lid-awake lease --help 查看用法。\n",
		ErrLeaseListUnsupportedArg: "參數錯誤：lease list 不支援參數 %q。\n",
		ErrLeaseListFailedPrefix:   "查詢活躍租約失敗",
		ErrLeaseListMarshalJSONFmt: "序列化租約 JSON 失敗：%v\n",
		LeaseListEmpty:             "目前無活躍保活租約。\n",
		LeaseListHeaderFmt:         "活躍保活租約（%d 個）：\n",
		LeaseListStartedOverrides:  "    啟動時間：%s · 策略覆寫：%s\n",
		LeaseListStartedInherit:    "    啟動時間：%s · 策略：繼承全域\n",
		LeaseListLogFmt:            "    日誌：%s\n",
		LeaseListStopFmt:           "    停止：lid-awake lease stop %s\n",
		ErrLeaseStopUsage:          "參數錯誤：用法為 lid-awake lease stop <lease_id>。",
		ErrLeaseStopUnsupportedArg: "參數錯誤：lease stop 不支援參數 %q。用法：lid-awake lease stop <lease_id>\n",
		ErrLeaseStopNotFoundFmt:    "找不到活躍租約 %s（可能已結束）。執行 lid-awake lease list 查看目前活躍租約。\n",
		ErrLeaseStopForbiddenFmt:   "權限不足：租約 %s 不屬於目前使用者。如需強制停止，請使用管理員權限執行：sudo lid-awake lease stop %s\n",
		ErrLeaseStopFailedFmt:      "停止保活租約失敗：%v\n",
		MsgLeaseStoppedExitedFmt:   "已停止保活租約 %s（已向程序 %d 傳送 %s，程序已結束）。\n",
		MsgLeaseStoppedExitingFmt:  "已停止保活租約 %s（已向程序 %d 傳送 %s，程序仍在結束中）。\n",
		MsgLeaseStoppedAlreadyFmt:  "已停止保活租約 %s（目標程序 %d 已結束，租約已釋放）。\n",
		MsgLeaseStopStillAwake:     "目前仍有生效的持久策略或其他活躍租約，合蓋仍保持不睡眠。",
		MsgLeaseStopRestoredSleep:  "目前無其他生效策略或租約，已恢復預設合蓋睡眠。",

		ErrRunMissingOn:           "參數錯誤：--on 缺少參數值（可選值：ac | battery）。",
		ErrRunInvalidOnFmt:        "參數錯誤：--on 僅支援 ac 或 battery，收到 %q。",
		ErrRunInvalidDisplaySleep: "參數錯誤：display-sleep 必須為 %d..%d 之間的整數（單位分鐘，0 表示不主動熄滅）。例：lid-awake run --display-sleep 0 -- <cmd>",
		ErrRunInvalidLock:         "參數錯誤：lock-on-lid-close 僅支援 on 或 off。例：lid-awake run --lock-on-lid-close off -- <cmd>",
		ErrRunNoFor:               "參數錯誤：run 不支援 --for 參數。定時保活請使用：lid-awake enable --for <duration>",
		ErrRunNoMinBattery:        "參數錯誤：run 不支援 --min-battery（低電量護欄全域生效）。請使用：lid-awake config set min-battery <pct>",
		ErrRunNoThermalGuardrail:  "參數錯誤：run 不支援 --thermal-guardrail（溫度護欄全域生效）。請使用：lid-awake config set thermal-guardrail <on|off>",
		ErrRunNoDuration:          "參數錯誤：不支援 --duration；定時保活請使用：lid-awake enable --for <duration>",
		ErrRunNoOnBatteryAlias:    "參數錯誤：不支援該參數，請使用 --on battery。",
		ErrRunUnsupportedArgFmt:   "參數錯誤：run 不支援參數 %q。執行 lid-awake run --help 查看用法。",
		ErrRunMissingDashDash:     "參數錯誤：run 必須使用 -- 分隔待執行命令，例如：lid-awake run -- <cmd> [args...]",
		ErrRunMissingCmd:          "參數錯誤：缺少待執行命令。用法：lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]",
		ErrRunAcquireLeasePrefix:  "申請保活租約失敗",
		ErrRunStartCmdFmt:         "啟動命令失敗（%s）：%v\n",
		ErrRunConnectDaemonPrefix: "連線背景服務失敗",
		ErrRunLocateExeFmt:        "無法定位 lid-awake 可執行檔：%v\n",
		ErrRunResolveLogDirFmt:    "無法解析日誌目錄：%v\n",
		ErrRunCreatePipeFmt:       "建立啟動通訊管線失敗：%v\n",
		ErrRunOpenDevNullFmt:      "開啟 %s 失敗：%v\n",
		ErrRunStartStage1Fmt:      "啟動背景脫離程序失敗：%v\n",
		ErrRunNoHandshakeFmt:      "背景任務啟動失敗：未收到啟動確認（%v）\n",
		ErrRunParseHandshakeFmt:   "背景任務啟動確認解析失敗：%v\n",
		ErrRunDetachFailedGeneric: "背景任務啟動失敗",
		MsgDetachStartedHeader:    "已在背景啟動保活任務\n",
		MsgDetachLeaseIDFmt:       "  lease_id:    %s\n",
		MsgDetachWrapperPIDFmt:    "  wrapper PID: %d\n",
		MsgDetachChildPIDFmt:      "  子程序 PID:  %d\n",
		MsgDetachOverridesFmt:     "  策略覆寫:    %s\n",
		MsgDetachLogPathFmt:       "  日誌路徑:    %s\n",
		MsgDetachViewLeases:       "  查看租約:    lid-awake lease list\n",
		MsgDetachViewStatus:       "  查看狀態:    lid-awake status\n",
		MsgDetachViewLogFmt:       "  查看日誌:    tail -f %s\n",
		MsgDetachStopTaskFmt:      "  停止任務:    lid-awake lease stop %s\n",
		ErrDetachLocateExeFmt:     "定位可執行檔失敗：%v",
		ErrDetachOpenDevNullFmt:   "開啟 /dev/null 失敗：%v",
		ErrDetachStartWrapperFmt:  "啟動背景 wrapper 失敗：%v",
		ErrDetachAcquireLeaseFmt:  "申請保活租約失敗：%v",
		ErrDetachDaemonUnavailFmt: "背景服務未執行（無法連線 %s）。請先執行：sudo lid-awake install",
		ErrDetachInvalidArgFmt:    "參數錯誤：%s",
		ErrDetachCreateLogDirFmt:  "建立日誌目錄 %s 失敗：%v",
		ErrDetachCreateLogFileFmt: "建立日誌檔 %s 失敗：%v",
		ErrDetachCreateLogPipeFmt: "建立日誌管線失敗：%v",
		WarnLeaseThermalLocked:    "警告：已登記保活租約，但目前已觸發溫度護欄並鎖定關閉（thermal），暫未阻止睡眠；請待裝置降溫後執行 lid-awake enable 解除。",
		WarnLeaseOnBattery:        "警告：已登記保活租約，但目前電池供電且策略為「僅接電源」（on-battery），暫未阻止睡眠；接通電源後自動生效。",
		WarnLeaseLowBattery:       "警告：已登記保活租約，但目前電量低於閾值（low-battery），暫未阻止睡眠；充回恢復閾值後自動生效。",

		ErrInstallUnsupportedArgFmt:   "參數錯誤：install 不支援參數 %q。\n",
		MsgInstallSuccessLine1Fmt:     "✓ 背景服務安裝並啟動成功（使用者：%s，狀態檔：%s/.lid-awake/state.json）。\n",
		MsgInstallSuccessLine2:        "目前預設處於關閉狀態（enabled=false；合蓋預設熄屏 display-sleep=1 分鐘、鎖屏 lock-on-lid-close=on）。執行 lid-awake enable 開啟合蓋防睡。",
		MsgInstallSuccessEnabledLine2: "既有持久防睡策略已保留，目前處於開啟狀態（enabled=true），無需重複執行 lid-awake enable。",
		MsgInstallSkippedEnv:          "已略過背景服務檢查（已設定略過環境變數）。",
		MsgInstallAlreadyRunning:      "背景服務已在執行，已冪等略過重複載入。",
		MsgInstallAdvVersionLagFmt:    "提示：執行中的背景服務版本（%s）落後於目前 CLI（%s）；如需將新版部署至 /Library/Application Support/lid-awake/lid-awake 並重啟服務，請執行：sudo lid-awake install\n",
		MsgInstallAdvPlistMissing:     "提示：背景服務仍在執行，但缺少 /Library/LaunchDaemons/com.lid-awake.daemon.plist；如需修復請執行：sudo lid-awake install",
		MsgInstallAdvPlistLegacyPath:  "提示：目前 LaunchDaemon plist 仍指向舊路徑（非 /Library/Application Support/lid-awake/lid-awake）；如需遷移請執行：sudo lid-awake install",
		MsgInstallAdvProbeConflict:    "提示：launchd 與背景服務 socket 狀態不一致；如需修復請執行：sudo lid-awake install",
		WarnInstallUnknownDegradedFmt: "警告：無法確認背景服務狀態（%s），為避免誤覆寫已略過（不會阻斷 brew 安裝/升級）；如需安裝或修復請手動執行：sudo lid-awake install\n",
		MsgInstallFromBrewNeedsSudo:      "提示：尚未註冊背景服務；請在終端機執行 sudo lid-awake install 完成一次性安裝（不會阻斷 brew 安裝/升級）。",
		MsgInstallFromBrewInstalled:      "✓ 背景服務已完成安裝並啟動。",
		WarnInstallFromBrewDisplayNotice: "警告：安裝前未能完整記錄 displaysleep 原值，已繼續完成安裝；解除安裝時請依需要手動調整 displaysleep。",
		WarnInstallFromBrewUnsupported:   "警告：目前平台不支援背景服務（僅支援 Apple Silicon macOS darwin/arm64），已略過（不會阻斷 brew 安裝/升級）。",
		WarnInstallFromBrewFailed:        "警告：自動安裝背景服務未完成，已降級略過（不會阻斷 brew 安裝/升級）；請手動執行：sudo lid-awake install",
		ErrUninstallUnsupportedArgFmt: "參數錯誤：uninstall 不支援參數 %q。\n",
		MsgUninstallRestored:          "解除安裝完成：已恢復預設合蓋睡眠，顯示器睡眠（displaysleep）已還原，並清理背景服務與狀態檔。",
		MsgUninstallSkipped:           "解除安裝完成：已恢復預設合蓋睡眠，顯示器睡眠（displaysleep）無快照，已略過，並清理背景服務與狀態檔。",
		WarnUninstallNoSnapshot:       "警告：找不到安裝前 displaysleep 快照，未自動修改顯示器睡眠設定；如需調整請手動執行 pmset。",
		ErrVersionUnsupportedArgFmt:   "參數錯誤：version 不支援參數 %q。\n",
		ErrResetUnavailable:           "reset 暫未開放（計畫於 v2 提供）；關閉防睡請使用：lid-awake disable",
		ErrLockScreenExtraArgs:        "參數錯誤：__lock-screen 不接受任何外部參數。",
		ErrLockScreenFailedFmt:        "鎖屏失敗：%v\n",
		ErrDaemonMissingSocket:        "參數錯誤：--socket 缺少路徑",
		ErrDaemonMissingBootstrap:     "參數錯誤：--bootstrap 缺少路徑",
		ErrDaemonMissingStatePath:     "參數錯誤：--state-path 缺少路徑",
		ErrDaemonUnsupportedArgFmt:    "參數錯誤：daemon 不支援參數 %q\n",

		ErrUpgradeUnsupportedArgFmt:   "參數錯誤：upgrade 不支援參數 %q。用法：lid-awake upgrade [tag]\n",
		ErrUpgradeTooManyArgs:         "參數錯誤：upgrade 最多接受一個版本標籤參數。用法：lid-awake upgrade [tag]",
		ErrUpgradeInvalidTagFmt:       "參數錯誤：%v\n",
		MsgUpgradeAlreadyTargetFmt:    "目前已經是目標版本 %s，無需重複下載。\n",
		MsgUpgradeAlreadyLatestFmt:    "目前已經是最新版本（%s），無需更新。\n",
		MsgUpgradeAheadOfLatestFmt:    "目前版本（%s）已高於最新 Release（%s），未執行降級。如需切換至指定版本，請執行：lid-awake upgrade %s\n",
		UpgradeActionUpgrade:          "升級",
		UpgradeActionDowngrade:        "降級",
		WarnUpgradeDowngrade:          "正在執行降級：這會安裝較舊版本，若需恢復請使用 upgrade <tag>。",
		MsgUpgradeDoneFmt:             "✓ 已完成%s：%s -> %s\n",
		MsgUpgradeBinaryPathFmt:       "二進位檔路徑：%s\n",
		MsgUpgradeSHA256OKFmt:         "SHA256 驗證：通過（%s）\n",
		MsgUpgradeBackupFmt:           "舊版本備份：%s（回退命令：mv %s %s）\n",
		MsgUpgradeConfigPreserved:     "使用者設定保留：~/.lid-awake 設定與狀態未修改。",
		WarnUpgradeDaemonRunning:      "偵測到背景服務正在執行，仍會繼續使用已部署的舊版二進位檔；升級後請依需要執行 sudo lid-awake install。",
		MsgUpgradeDaemonNoticeLine1:   "注意：偵測到背景服務正在執行（仍執行 /Library/Application Support/lid-awake/lid-awake 中的舊版二進位檔）。本次升級採用原子替換且不會自動執行 install 或重啟服務；",
		MsgUpgradeDaemonNoticeLine2:   "升級完成後請依需要執行以下命令，將新版原子部署至 root 託管路徑並重啟背景服務：",
		MsgUpgradeDaemonAltInstall:    "  說明：單靠 launchctl kickstart 不會替換已部署的背景服務二進位檔；重裝會保留既有 ~/.lid-awake 設定與狀態。",
		WarnUpgradeGatekeeper:         "GitHub Release 產物目前未正式簽章/未公證（僅 ad-hoc 簽章）；首次執行可能被 macOS Gatekeeper 攔截。",
		MsgUpgradeGatekeeperHint:      "簽章提示：首次執行若被 macOS Gatekeeper 攔截，請在 Finder 中按右鍵開啟，或在終端機執行：",
		ErrUpgradeFailedFmt:           "升級失敗：%v\n",
		ErrUpgradeInvalidTagDetailFmt: "參數錯誤：%s。用法：lid-awake upgrade [tag]\n",
		ErrUpgradeUnsupportedPlatFmt:  "環境不支援：%s\n",
		ErrUpgradeHomebrewFmt:         "偵測到目前 lid-awake 透過 Homebrew 安裝（%s），請使用 brew upgrade lid-awake 升級。\n",
		ErrUpgradePermissionFmt:       "權限不足：無法寫入 %s。請使用管理員權限執行：sudo lid-awake upgrade%s\n",
		ErrUpgradeNetworkFmt:          "查詢或下載 GitHub Release 失敗（%s）。請檢查網路連線或稍後重試。\n",
		ErrUpgradeNotFoundFmt:         "%s。請確認版本號或查看 https://github.com/fimreal/lid-awake/releases 。\n",
		ErrUpgradeRateLimitFmt:        "%s。請稍後重試，或設定 GITHUB_TOKEN 環境變數後重試。\n",
		ErrUpgradeAPIFmt:              "查詢 GitHub Release 失敗（%s）。請稍後重試或查看 https://github.com/fimreal/lid-awake/releases 。\n",
		ErrUpgradeNoAssetFmt:          "Release %s 缺少適配產物 %s 或 SHA256SUMS，請檢查 https://github.com/fimreal/lid-awake/releases 確認發佈資產。\n",
		ErrUpgradeChecksumFmt:         "驗證失敗：%s（已中止替換，目前二進位檔未修改）。請重新嘗試或手動核對 Release 頁面。\n",
		ErrUpgradeExtractFmt:          "解包產物失敗：%s（已中止替換，目前二進位檔未修改）。\n",

		ErrCompletionUnknownShellFmt:   "參數錯誤：不支援的 shell %q（僅支援 bash、zsh、fish，嚴格小寫）。例：lid-awake completion zsh\n",
		ErrCompletionUnsupportedArgFmt: "參數錯誤：completion 不支援參數 %q。用法：lid-awake completion <bash|zsh|fish>（例：lid-awake completion zsh）\n",
		ErrCompletionTooManyArgs:       "參數錯誤：completion 僅接受一個 shell 參數（bash、zsh 或 fish）。例：lid-awake completion zsh",
		ErrCompletionWriteFailedFmt:    "輸出補全腳本失敗：%v\n",
	},

	LanguageEnglish: {
		WarnPrefix:            "Warning: %s\n",
		ErrInvalidArgFmt:      "Invalid argument: %s\n",
		ErrUnknownCommand:     "Invalid argument: unknown command %q. Run \"lid-awake help\" to see available commands.\n",
		ErrUnknownCommandHelp: "unknown command %q. Run \"lid-awake help\" to see available commands.",
		ErrHelpTooManyArgs:    "Invalid argument: help accepts at most one subcommand. Usage: lid-awake help [cmd]",
		ErrDaemonUnavailable:  "Background daemon is not running (cannot connect to %s). Run: sudo lid-awake install\n",
		ErrUnauthorized:       "Permission denied: unable to verify local user identity (LOCAL_PEERCRED check failed).",
		ErrForbiddenFmt:       "Permission denied: %s\n",
		ErrOpFailedFmt:        "%s: %v\n",

		ErrEnableMissingOn:         "Invalid argument: --on requires a value (allowed: ac | battery).",
		ErrEnableMissingFor:        "Invalid argument: --for requires a duration, e.g. --for 2h",
		ErrEnableNoDuration:        "Invalid argument: --duration is not supported; use --for <duration>.",
		ErrEnableNoOnBatteryAlias:  "Invalid argument: unsupported flag; use --on battery.",
		ErrEnableNoMinBattery:      "Invalid argument: enable does not accept --min-battery; use: lid-awake config set min-battery <pct>",
		ErrEnableNoDisplaySleep:    "Invalid argument: enable does not accept --display-sleep; use: lid-awake config set display-sleep <minutes>",
		ErrEnableNoLockOnLidClose:   "Invalid argument: enable does not accept --lock-on-lid-close; use: lid-awake config set lock-on-lid-close <on|off>",
		ErrEnableNoThermalGuardrail: "Invalid argument: enable does not accept --thermal-guardrail; use: lid-awake config set thermal-guardrail <on|off>",
		ErrEnableUnsupportedArgFmt: "Invalid argument: enable does not support %q. Run \"lid-awake enable --help\" for usage.\n",
		ErrEnableInvalidOnFmt:      "Invalid argument: --on only accepts ac or battery, got %q.\n",
		ErrEnableInvalidForFmt:     "Invalid argument: --for must be a positive duration (e.g. 30m, 2h, 1h30m), got %q.\n",
		ErrEnableFailedPrefix:      "Failed to enable keep-awake policy",
		MsgEnableThermalLockedFmt:  "! Thermal pressure is too high (%s); thermal guardrail triggered and locked keep-awake off. Wait for the device to cool down, then run: lid-awake enable\n",
		MsgEnableOnBattery:         "✓ Policy enabled, but inactive while on battery; activates automatically on AC power, or run: lid-awake enable --on battery",
		MsgEnableLowBatteryFmt:     "! Policy enabled (--on battery), but paused because battery %d%% is below %d%%; resumes automatically at %d%%.\n",
		MsgEnableWithExpiryFmt:     "✓ Lid-closed keep-awake enabled (--on %s, expires: %s).\n",
		MsgEnableIndefiniteFmt:     "✓ Lid-closed keep-awake enabled (--on %s, stays active until disable).\n",
		MsgEnableThermalHintOn:     "Note: by default, thermal guardrail disables keep-awake only at trapping or above (heavy throttling is normal); run \"lid-awake config set thermal-guardrail off\" to disable it.",
		MsgEnableThermalHintOff:    "Note: thermal guardrail is currently off (thermal-guardrail=off); keep-awake will not be interrupted by thermal pressure. Ensure adequate physical cooling.",

		ErrDisableUnsupportedArgFmt: "Invalid argument: disable does not support %q.\n",
		ErrDisableFailedPrefix:      "Failed to disable keep-awake policy",
		MsgDisableActiveLeasesFmt:   "! Persistent policy disabled, but %d active run lease(s) are still keeping the Mac awake; default sleep will resume once they exit.\n",
		WarnDisableActiveLeasesFmt:  "Warning: %d active keep-awake lease(s) remain; lid-closed sleep is not yet restored. Run \"lid-awake lease list\" to inspect.\n",
		MsgDisableSuccess:           "✓ Lid-closed keep-awake disabled; default lid-close sleep restored.",

		ErrConfigGetExtraArgFmt:       "Invalid argument: config get does not accept extra argument %q.\n",
		ErrConfigGetFailedPrefix:      "Failed to read configuration",
		ErrConfigSetUsage:             "Invalid argument: usage is lid-awake config set <min-battery|display-sleep|lock-on-lid-close|thermal-guardrail> <value>.",
		ErrConfigMinBatteryRangeFmt:   "Invalid argument: min-battery must be an integer between %d and %d, got %q. Example: lid-awake config set min-battery 20\n",
		ErrConfigSetFailedPrefix:      "Failed to update configuration",
		MsgConfigMinBatteryUpdatedFmt: "Updated min-battery = %d%% (resume threshold automatically set to %d%%).\n",
		ErrConfigDisplaySleepRangeFmt: "Invalid argument: display-sleep must be an integer between %d and %d (minutes, 0 = do not dim). Example: lid-awake config set display-sleep 1\n",
		MsgConfigDisplaySleepZero:     "Updated display-sleep = 0 (do not dim; keep system default).",
		MsgConfigDisplaySleepMinsFmt:  "Updated display-sleep = %d min.\n",
		ErrConfigLockOnLidCloseVal:    "Invalid argument: lock-on-lid-close only accepts on or off. Example: lid-awake config set lock-on-lid-close on",
		MsgConfigLockOnLidCloseOn:     "Updated lock-on-lid-close = on (automatically lock screen on lid close while awake).",
		MsgConfigLockOnLidCloseOff:    "Updated lock-on-lid-close = off (do not automatically lock screen on lid close).",
		ErrConfigThermalGuardrailVal:  "Invalid argument: thermal-guardrail only accepts on or off. Example: lid-awake config set thermal-guardrail off",
		MsgConfigThermalGuardrailOn:   "Updated thermal-guardrail = on (automatically disable keep-awake and lock at trapping thermal pressure or above; heavy and below are ignored).",
		MsgConfigThermalGuardrailOff:  "Updated thermal-guardrail = off (guardrail disabled; no thermal warnings or forced sleep at any level; ensure adequate physical cooling).",
		ErrConfigUnsupportedKeyFmt:    "Invalid argument: unsupported config key %q (supported: min-battery, display-sleep, lock-on-lid-close, thermal-guardrail).\n",
		ErrConfigUnknownSubcmdFmt:     "Invalid argument: unknown config subcommand %q (only get / set supported).\n",

		CfgMinBatteryLineFmt:    "min_battery:        %d%% (resume threshold: %d%%)\n",
		CfgDisplaySleepZeroLine: "display_sleep:      0 min (do not dim)\n",
		CfgDisplaySleepLineFmt:  "display_sleep:      %d min (0 = do not dim)\n",
		CfgExpiresNullLine:      "expires_at:         null (stays active until disable)\n",

		ErrStatusUnsupportedArgFmt: "Invalid argument: status does not support %q.\n",
		ErrStatusQueryFailedFmt:    "Failed to query status: %v\n",
		ErrStatusMarshalJSONFmt:    "Failed to serialize status JSON: %v\n",

		WarnOriginalDisplaySleepUnknown: "Unable to verify original displaysleep value; uninstall may not restore it automatically. Run \"sudo pmset -a displaysleep <minutes>\" manually if needed.",
		WarnDisplaySleepErrorFmt:        "Failed to update displaysleep: %s; check pmset status.",
		WarnLockFallbackFmt:             "Primary screen lock failed; fell back to pmset displaysleepnow: %s",
		WarnLockFailedFmt:               "Last lid-close screen lock failed: %s",
		WarnSleepDriftFailed:            "Detected system SleepDisabled drift and failed to reapply; check /var/log/lid-awake.log.",
		WarnLowBatteryPausedFmt:         "Low-battery guardrail paused keep-awake (current %d%%, resumes at %d%%).",
		WarnThermalLockedFmt:            "Thermal guardrail triggered and locked off (current thermal pressure: %s); will not auto-resume. Wait for the device to cool down and run \"lid-awake enable\" to unlock.",
		WarnThermalUnknown:              "Unable to read system thermal pressure (safely degraded to unknown); thermal guardrail not triggered.",

		StatusLidWillNotSleep:           "Lid close: will not sleep",
		StatusLidWillNotSleepBothFmt:    " (persistent policy: enabled; active leases: %d)",
		StatusLidWillNotSleepExpiryFmt:  " (expires: %s, %s remaining)",
		StatusLidWillNotSleepIndefinite: " (stays active until disable)",
		StatusLidWillNotSleepLeasesFmt:  " (active leases: %d)",
		StatusLidWillSleep:              "Lid close: will sleep\n",

		StatusReasonDaemonStopped:    "Reason: background daemon is not running (daemon-stopped)\n",
		StatusNextDaemonStopped:      "Next step: run \"sudo lid-awake install\" to install and start the service\n",
		StatusReasonThermalHighFmt:   "Reason: thermal pressure is too high (%s); thermal protection triggered and locked off with no auto-recovery (thermal)\n",
		StatusNextThermalHigh:        "Next step: wait for the device to cool down, then run \"lid-awake enable\" again\n",
		StatusReasonThermalLockedFmt: "Reason: thermal protection was triggered and remains locked off (current thermal pressure: %s) with no auto-recovery (thermal)\n",
		StatusNextThermalLocked:      "Next step: confirm the device has cooled down, then run \"lid-awake enable\" to re-enable\n",
		StatusReasonOnBattery:        "Reason: currently on battery power with AC-only policy (on-battery)\n",
		StatusNextOnBattery:        "Next step: connect AC power to activate automatically, or run \"lid-awake enable --on battery\"\n",
		StatusReasonLowBatteryFmt:  "Reason: battery at %d%%, below threshold %d%% (resumes automatically at %d%%) (low-battery)\n",
		StatusLowBatteryDetailFmt:    "battery %d%%, threshold %d%%, resumes automatically at %d%%, low-battery",
		StatusNextLowBattery:       "Next step: connect power to charge and resume automatically\n",
		StatusReasonExpired:        "Reason: timed keep-awake policy expired (expired)\n",
		StatusNextExpired:          "Next step: run \"lid-awake enable\" to keep awake again\n",
		StatusReasonDriftRecovered: "Reason: detected external SleepDisabled drift and reapplied automatically (config-drift)\n",
		StatusReasonDriftFailed:    "Reason: detected external SleepDisabled drift and failed to reapply (config-drift)\n",
		StatusNextDriftFailed:      "Next step: check /var/log/lid-awake.log or rerun \"sudo lid-awake install\"\n",

		StatusStateNotLoaded: "State file: user home directory not yet ready; running with safe defaults until login\n",
		StatusSummaryLineFmt: "Power: %s · Battery: %d%% · Lid: %s · External display: %s\n",

		PowerAC:      "AC power",
		PowerBattery: "Battery",
		PowerUnknown: "unknown",

		LidOpen:    "open",
		LidClosed:  "closed",
		LidUnknown: "unknown",

		ExtDisplayConnected: "connected",
		ExtDisplayNone:      "none",
		ExtDisplayUnknown:   "unknown",

		ScreenLockImmediate: "immediate",
		ScreenLockDelayFmt:  "delay %ds",
		ScreenLockOff:       "off",
		ScreenLockUnknown:   "unknown",

		RemLessThanMin:  "<1m",
		RemHoursMinsFmt: "%dh %dm",
		RemHoursFmt:     "%dh",
		RemMinsFmt:      "%dm",

		PolicyCondAC:                 "AC power only (--on ac)",
		PolicyCondBattFmt:            "AC and battery power (--on battery, min %d%% / resume %d%%)",
		PolicyNotEnabledFmt:          "Policy: disabled (config: %s)",
		PolicyNotEnabledLeaseBattFmt: "Policy: disabled (config: %s; active lease overrides with --on battery)",
		PolicyIndefiniteAC:           "Policy: AC power only (--on ac, stays active until disable)",
		PolicyIndefiniteACLeaseBatt:  "Policy: AC power only (--on ac, stays active until disable; active lease overrides with --on battery)",
		PolicyIndefiniteBattFmt:      "Policy: AC and battery power (--on battery, min %d%% / resume %d%%, stays active until disable)",
		PolicyTimedFmt:               "Policy: %s · Expires: %s (%s remaining)",
		PolicyTimedLeaseBattFmt:      "Policy: %s · Expires: %s (%s remaining; active lease overrides with --on battery)",

		DisplaySleepUnknownVal:         "unknown",
		DisplaySleepMinutesFmt:         "%d min",
		DisplaySleepDisabledFmt:        "Lid display sleep: disabled (display-sleep=0, preserving system setting %s)",
		DisplaySleepInactiveFmt:        "Lid display sleep: %d min (inactive: system will sleep)",
		DisplaySleepSkippedExternalFmt: "Lid display sleep: %d min (skipped: external display detected, keeping displaysleep=%s)",
		DisplaySleepActiveDetailFmt:    "active, current displaysleep=%s",
		DisplaySleepOriginalProfileFmt: ", original AC %d / battery %d min",
		DisplaySleepDriftRecovered:     ", drift detected and self-healed",
		DisplaySleepActiveLineFmt:      "Lid display sleep: %d min (%s)",
		DisplaySleepUnknownErr:         "unknown error",
		DisplaySleepErrorLineFmt:       "Lid display sleep: %d min (error: %s)",
		DisplaySleepArmedLineFmt:       "Lid display sleep: %d min (armed, system displaysleep=%s)",

		LockDisabled:                "Lid screen lock: off (lock-on-lid-close=off)",
		LockInactive:                "Lid screen lock: on (inactive: system will sleep)",
		LockSkippedExternal:         "Lid screen lock: on (skipped: external display detected)",
		LockFallbackLineFmt:         "Lid screen lock: on (last fallback pmset displaysleepnow; warning: %s)",
		LockFailedLineFmt:           "Lid screen lock: on (last trigger failed: %s)",
		LockTriggeredSACFmt:         "Lid screen lock: on (armed, last triggered: %s, method: SACLockScreenImmediate)",
		LockTriggeredFallbackFmt:    "Lid screen lock: on (armed, last triggered: %s, method: pmset displaysleepnow)",
		LockSkippedNoConsoleUserFmt: "Lid screen lock: on (armed, skipped last lid close: no active GUI login user, system lock policy: %s)",
		LockSkippedCooldownFmt:      "Lid screen lock: on (armed, skipped last lid close during debounce cooldown, system lock policy: %s)",
		LockReadyLineFmt:            "Lid screen lock: on (armed, system lock policy: %s)",

		StatusLeasesNone:         "Active leases: none\n",
		StatusLeasesHeaderFmt:    "Active leases (%d):\n",
		LeaseModeForeground:      "foreground",
		LeaseModeBackground:      "background",
		StatusLeaseOverridesFmt:  "    Policy overrides: %s\n",
		StatusLeaseLogAndStopFmt: "    Log: %s · Stop: lid-awake lease stop %s\n",
		StatusLeaseStopFmt:       "    Stop: lid-awake lease stop %s\n",
		ThermalDaemonStoppedFmt:  "Thermal protection: enabled (background daemon not running; current thermal pressure: %s)",
		ThermalLockedHighFmt:     "Thermal protection: triggered and locked (current thermal pressure: %s; keep-awake disabled with no auto-recovery; run \"lid-awake enable\" after cooling down)",
		ThermalLockedCooledFmt:   "Thermal protection: triggered and locked (current thermal pressure: %s; still disabled with no auto-recovery; run \"lid-awake enable\" to unlock)",
		ThermalEnabledUnknown:    "Thermal protection: enabled (current thermal pressure: unknown, read failed and safely degraded; auto-disables and locks at trapping or above)",
		ThermalEnabledFmt:        "Thermal protection: enabled (current thermal pressure: %s; auto-disables and locks at trapping or above)",
		ThermalOffUnknown:        "Thermal protection: off (current thermal pressure: unknown, read failed and safely degraded; guardrail disabled)",
		ThermalOffFmt:            "Thermal protection: off (current thermal pressure: %s; guardrail disabled, no warnings or blocking)",

		StatusReasonConciseDaemonStopped:   "Reason: background daemon is not running\n",
		StatusReasonConciseThermalHigh:     "Reason: thermal pressure is too high; thermal protection triggered and locked off\n",
		StatusReasonConciseThermalLocked:   "Reason: thermal protection triggered and remains locked off with no auto-recovery\n",
		StatusReasonConciseOnBattery:        "Reason: currently on battery power with AC-only policy\n",
		StatusReasonConcisePowerUnknown:     "Reason: unable to determine power source, keep-awake paused\n",
		StatusNextConcisePowerUnknown:       "Next step: check power status or reconnect power and retry\n",
		StatusReasonConciseLowBatteryFmt:    "Reason: battery at %d%%, below threshold %d%%\n",
		StatusReasonConciseLowBatteryPaused: "Reason: paused by low battery protection, waiting to recharge\n",
		StatusReasonConciseExpired:         "Reason: timed keep-awake policy expired\n",
		StatusReasonConciseDriftRecovered:  "Reason: detected external sleep setting drift and reapplied automatically\n",
		StatusReasonConciseDriftFailed:     "Reason: detected external sleep setting drift and failed to reapply\n",
		StatusStateNotLoadedConcise:        "State file: user home directory not yet ready; running with safe defaults until login\n",
		StatusSummaryConciseFmt:            "Power: %s · Battery: %d%% · Lid: %s\n",
		PolicyConciseAC:                    "AC power only",
		PolicyConciseBatt:                  "AC and battery power",
		PolicyConciseEnabledFmt:            "Policy: %s",
		PolicyConciseDisabled:              "Policy: disabled",
		PolicyConciseTimedFmt:              "Policy: %s · Expires: %s · %s remaining",
		PersistentPolicyConciseEnabledFmt:  "Persistent policy: %s",
		PersistentPolicyConciseDisabled:    "Persistent policy: disabled",
		PersistentPolicyConciseTimedFmt:    "Persistent policy: %s · Expires: %s · %s remaining",
		LeasePowerAC:                       "AC power only",
		LeasePowerBattery:                  "battery allowed",
		DisplaySleepConciseDisabled:        "Lid display sleep: disabled",
		DisplaySleepConciseSkippedExternal: "Lid display sleep: skipped · external display connected",
		DisplaySleepConciseError:           "Lid display sleep: error · failed to update display sleep",
		DisplaySleepConciseDriftRecovered:  "Lid display sleep: drift detected and self-healed",
		LockConciseDisabled:                "Lid screen lock: off",
		LockConciseSkippedExternal:         "Lid screen lock: skipped · external display connected",
		LockConciseFallbackDelay:           "Lid screen lock: warning · fell back to display sleep with lock delay",
		LockConciseFallbackDisplayOnly:     "Lid screen lock: warning · system screen lock is off, display dimmed without lock",
		LockConciseFallbackUnknownPolicy:   "Lid screen lock: warning · fell back to display sleep, screen lock policy unconfirmed",
		LockConciseFailed:                  "Lid screen lock: failed · unable to trigger screen lock",
		StatusLeasesConciseFmt:             "Active leases: %d · %s · %s\n",
		ThermalConciseLocked:               "Thermal protection: triggered and locked",
		ThermalConciseUnknown:              "Thermal protection: thermal pressure read failed, degraded",
		ThermalConciseOffUnknown:           "Thermal protection: off · thermal pressure read failed",
		ThermalConciseOffHigh:              "Thermal protection: off · high thermal pressure",
		ThermalConciseHigh:                 "Thermal protection: high thermal pressure",

		ErrLeaseUnknownSubcmdFmt:   "Invalid argument: unknown lease subcommand %q (only list / stop supported). Run \"lid-awake lease --help\" for usage.\n",
		ErrLeaseListUnsupportedArg: "Invalid argument: lease list does not support %q.\n",
		ErrLeaseListFailedPrefix:   "Failed to list active leases",
		ErrLeaseListMarshalJSONFmt: "Failed to serialize leases JSON: %v\n",
		LeaseListEmpty:             "No active keep-awake leases.\n",
		LeaseListHeaderFmt:         "Active keep-awake leases (%d):\n",
		LeaseListStartedOverrides:  "    Started: %s · Policy overrides: %s\n",
		LeaseListStartedInherit:    "    Started: %s · Policy: inherit global\n",
		LeaseListLogFmt:            "    Log: %s\n",
		LeaseListStopFmt:           "    Stop: lid-awake lease stop %s\n",
		ErrLeaseStopUsage:          "Invalid argument: usage is lid-awake lease stop <lease_id>.",
		ErrLeaseStopUnsupportedArg: "Invalid argument: lease stop does not support %q. Usage: lid-awake lease stop <lease_id>\n",
		ErrLeaseStopNotFoundFmt:    "Active lease %s not found (may have already exited). Run \"lid-awake lease list\" to see active leases.\n",
		ErrLeaseStopForbiddenFmt:   "Permission denied: lease %s does not belong to the current user. To force stop, run as root: sudo lid-awake lease stop %s\n",
		ErrLeaseStopFailedFmt:      "Failed to stop keep-awake lease: %v\n",
		MsgLeaseStoppedExitedFmt:   "Stopped keep-awake lease %[1]s (sent %[3]s to PID %[2]d; process exited).\n",
		MsgLeaseStoppedExitingFmt:  "Stopped keep-awake lease %[1]s (sent %[3]s to PID %[2]d; process is still exiting).\n",
		MsgLeaseStoppedAlreadyFmt:  "Stopped keep-awake lease %s (target PID %d already exited; lease released).\n",
		MsgLeaseStopStillAwake:     "Another active policy or lease remains; lid-closed keep-awake stays active.",
		MsgLeaseStopRestoredSleep:  "No other active policy or lease remains; default lid-close sleep restored.",

		ErrRunMissingOn:           "Invalid argument: --on requires a value (allowed: ac | battery).",
		ErrRunInvalidOnFmt:        "Invalid argument: --on only accepts ac or battery, got %q.",
		ErrRunInvalidDisplaySleep: "Invalid argument: display-sleep must be an integer between %d and %d (minutes, 0 = do not dim). Example: lid-awake run --display-sleep 0 -- <cmd>",
		ErrRunInvalidLock:         "Invalid argument: lock-on-lid-close only accepts on or off. Example: lid-awake run --lock-on-lid-close off -- <cmd>",
		ErrRunNoFor:               "Invalid argument: run does not support --for. For timed keep-awake, use: lid-awake enable --for <duration>",
		ErrRunNoMinBattery:        "Invalid argument: run does not support --min-battery (low-battery guardrail is global). Use: lid-awake config set min-battery <pct>",
		ErrRunNoThermalGuardrail:  "Invalid argument: run does not support --thermal-guardrail (thermal guardrail is global). Use: lid-awake config set thermal-guardrail <on|off>",
		ErrRunNoDuration:          "Invalid argument: --duration is not supported; for timed keep-awake, use: lid-awake enable --for <duration>",
		ErrRunNoOnBatteryAlias:    "Invalid argument: unsupported flag; use --on battery.",
		ErrRunUnsupportedArgFmt:   "Invalid argument: run does not support %q. Run \"lid-awake run --help\" for usage.",
		ErrRunMissingDashDash:     "Invalid argument: run requires -- before the command, e.g. lid-awake run -- <cmd> [args...]",
		ErrRunMissingCmd:          "Invalid argument: missing command to run. Usage: lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]",
		ErrRunAcquireLeasePrefix:  "Failed to acquire keep-awake lease",
		ErrRunStartCmdFmt:         "Failed to start command (%s): %v\n",
		ErrRunConnectDaemonPrefix: "Failed to connect to background daemon",
		ErrRunLocateExeFmt:        "Unable to locate lid-awake executable: %v\n",
		ErrRunResolveLogDirFmt:    "Unable to resolve log directory: %v\n",
		ErrRunCreatePipeFmt:       "Failed to create startup handshake pipe: %v\n",
		ErrRunOpenDevNullFmt:      "Failed to open %s: %v\n",
		ErrRunStartStage1Fmt:      "Failed to start detached helper process: %v\n",
		ErrRunNoHandshakeFmt:      "Background task failed to start: no startup confirmation received (%v)\n",
		ErrRunParseHandshakeFmt:   "Failed to parse background startup confirmation: %v\n",
		ErrRunDetachFailedGeneric: "Background task failed to start",
		MsgDetachStartedHeader:    "Started keep-awake task in background\n",
		MsgDetachLeaseIDFmt:       "  lease_id:    %s\n",
		MsgDetachWrapperPIDFmt:    "  wrapper PID: %d\n",
		MsgDetachChildPIDFmt:      "  child PID:   %d\n",
		MsgDetachOverridesFmt:     "  overrides:   %s\n",
		MsgDetachLogPathFmt:       "  log path:    %s\n",
		MsgDetachViewLeases:       "  list leases: lid-awake lease list\n",
		MsgDetachViewStatus:       "  status:      lid-awake status\n",
		MsgDetachViewLogFmt:       "  view log:    tail -f %s\n",
		MsgDetachStopTaskFmt:      "  stop task:   lid-awake lease stop %s\n",
		ErrDetachLocateExeFmt:     "Failed to locate executable: %v",
		ErrDetachOpenDevNullFmt:   "Failed to open /dev/null: %v",
		ErrDetachStartWrapperFmt:  "Failed to start background wrapper: %v",
		ErrDetachAcquireLeaseFmt:  "Failed to acquire keep-awake lease: %v",
		ErrDetachDaemonUnavailFmt: "Background daemon is not running (cannot connect to %s). Run: sudo lid-awake install",
		ErrDetachInvalidArgFmt:    "Invalid argument: %s",
		ErrDetachCreateLogDirFmt:  "Failed to create log directory %s: %v",
		ErrDetachCreateLogFileFmt: "Failed to create log file %s: %v",
		ErrDetachCreateLogPipeFmt: "Failed to create log pipe: %v",
		WarnLeaseThermalLocked:    "Warning: keep-awake lease registered, but the thermal guardrail is triggered and locked off (thermal); sleep is not prevented. Wait for the device to cool down and run \"lid-awake enable\" to unlock.",
		WarnLeaseOnBattery:        "Warning: keep-awake lease registered, but currently on battery with AC-only policy (on-battery); sleep will be prevented automatically once AC power is connected.",
		WarnLeaseLowBattery:       "Warning: keep-awake lease registered, but battery is below threshold (low-battery); sleep will be prevented automatically once charged to resume threshold.",

		ErrInstallUnsupportedArgFmt:   "Invalid argument: install does not support %q.\n",
		MsgInstallSuccessLine1Fmt:     "✓ Background daemon installed and started (user: %s, state file: %s/.lid-awake/state.json).\n",
		MsgInstallSuccessLine2:        "Disabled by default (enabled=false; display-sleep=1 min, lock-on-lid-close=on). Run \"lid-awake enable\" to enable lid-closed keep-awake.",
		MsgInstallSuccessEnabledLine2: "Existing persistent keep-awake policy preserved; currently enabled (enabled=true). No need to run \"lid-awake enable\" again.",
		MsgInstallSkippedEnv:          "Skipped background service check (skip environment variable is set).",
		MsgInstallAlreadyRunning:      "Background daemon is already running; skipped reload.",
		MsgInstallAdvVersionLagFmt:    "Hint: running daemon version (%s) is older than this CLI (%s); run `sudo lid-awake install` to deploy the new binary to /Library/Application Support/lid-awake/lid-awake and restart the daemon.\n",
		MsgInstallAdvPlistMissing:     "Hint: daemon is running, but /Library/LaunchDaemons/com.lid-awake.daemon.plist is missing; run `sudo lid-awake install` to repair.",
		MsgInstallAdvPlistLegacyPath:  "Hint: LaunchDaemon plist points to a legacy binary path (not /Library/Application Support/lid-awake/lid-awake); run `sudo lid-awake install` to migrate.",
		MsgInstallAdvProbeConflict:    "Hint: launchd and daemon socket state disagree; run `sudo lid-awake install` if repair is needed.",
		WarnInstallUnknownDegradedFmt: "Warning: could not determine background service state (%s); skipped without modifying files (non-blocking for brew). Run `sudo lid-awake install` manually if needed.\n",
		MsgInstallFromBrewNeedsSudo:      "Note: background daemon is not registered yet; run `sudo lid-awake install` in a terminal for one-time setup (non-blocking for brew).",
		MsgInstallFromBrewInstalled:      "✓ Background daemon installed and started.",
		WarnInstallFromBrewDisplayNotice: "Warning: pre-install displaysleep could not be fully recorded; installation continued. Adjust displaysleep manually after uninstall if needed.",
		WarnInstallFromBrewUnsupported:   "Warning: background daemon is only supported on Apple Silicon macOS (darwin/arm64); skipped (non-blocking for brew).",
		WarnInstallFromBrewFailed:        "Warning: automatic background daemon install did not complete; skipped without blocking brew. Run `sudo lid-awake install` manually.",
		ErrUninstallUnsupportedArgFmt: "Invalid argument: uninstall does not support %q.\n",
		MsgUninstallRestored:          "Uninstall complete: default lid-close sleep and original displaysleep restored, and daemon/state files removed.",
		MsgUninstallSkipped:           "Uninstall complete: default lid-close sleep restored, displaysleep had no snapshot (skipped), and daemon/state files removed.",
		WarnUninstallNoSnapshot:       "Warning: pre-install displaysleep snapshot not found; displaysleep was left unchanged. Adjust manually with pmset if needed.",
		ErrVersionUnsupportedArgFmt:   "Invalid argument: version does not support %q.\n",
		ErrResetUnavailable:           "reset is not yet available (planned for v2); use \"lid-awake disable\" to turn off keep-awake",
		ErrLockScreenExtraArgs:        "Invalid argument: __lock-screen does not accept any arguments.",
		ErrLockScreenFailedFmt:        "Failed to lock screen: %v\n",
		ErrDaemonMissingSocket:        "Invalid argument: --socket requires a path",
		ErrDaemonMissingBootstrap:     "Invalid argument: --bootstrap requires a path",
		ErrDaemonMissingStatePath:     "Invalid argument: --state-path requires a path",
		ErrDaemonUnsupportedArgFmt:    "Invalid argument: daemon does not support %q\n",

		ErrUpgradeUnsupportedArgFmt:   "Invalid argument: upgrade does not support %q. Usage: lid-awake upgrade [tag]\n",
		ErrUpgradeTooManyArgs:         "Invalid argument: upgrade accepts at most one version tag. Usage: lid-awake upgrade [tag]",
		ErrUpgradeInvalidTagFmt:       "Invalid argument: %v\n",
		MsgUpgradeAlreadyTargetFmt:    "Already at target version %s; no download needed.\n",
		MsgUpgradeAlreadyLatestFmt:    "Already on the latest version (%s); no update needed.\n",
		MsgUpgradeAheadOfLatestFmt:    "Current version (%s) is ahead of latest release (%s); skipping downgrade. To switch to that version explicitly, run: lid-awake upgrade %s\n",
		UpgradeActionUpgrade:          "upgrade",
		UpgradeActionDowngrade:        "downgrade",
		WarnUpgradeDowngrade:          "Performing downgrade: this installs an older release. Use \"upgrade <tag>\" to restore.",
		MsgUpgradeDoneFmt:             "✓ Completed %s: %s -> %s\n",
		MsgUpgradeBinaryPathFmt:       "Binary path: %s\n",
		MsgUpgradeSHA256OKFmt:         "SHA256 check: passed (%s)\n",
		MsgUpgradeBackupFmt:           "Previous backup: %s (rollback: mv %s %s)\n",
		MsgUpgradeConfigPreserved:     "User config preserved: ~/.lid-awake config and state were not modified.",
		WarnUpgradeDaemonRunning:      "Background daemon is still running the deployed previous binary; run `sudo lid-awake install` after upgrading when ready.",
		MsgUpgradeDaemonNoticeLine1:   "Note: the background daemon is still running the old binary deployed at /Library/Application Support/lid-awake/lid-awake. Upgrade replaces only the CLI binary without running install or restarting the daemon;",
		MsgUpgradeDaemonNoticeLine2:   "Run the following command when ready to deploy the new binary to the root-managed path and restart the daemon:",
		MsgUpgradeDaemonAltInstall:    "  Note: `launchctl kickstart` alone does not replace the deployed daemon binary; reinstalling preserves ~/.lid-awake config and state.",
		WarnUpgradeGatekeeper:         "GitHub Release binaries are currently ad-hoc signed (not notarized); macOS Gatekeeper may block the first run.",
		MsgUpgradeGatekeeperHint:      "Signing hint: if macOS Gatekeeper blocks the first run, right-click to open in Finder or run:",
		ErrUpgradeFailedFmt:           "Upgrade failed: %v\n",
		ErrUpgradeInvalidTagDetailFmt: "Invalid argument: %s. Usage: lid-awake upgrade [tag]\n",
		ErrUpgradeUnsupportedPlatFmt:  "Unsupported platform: %s\n",
		ErrUpgradeHomebrewFmt:         "Detected Homebrew installation (%s); please upgrade using: brew upgrade lid-awake\n",
		ErrUpgradePermissionFmt:       "Permission denied: cannot write to %s. Run with sudo: sudo lid-awake upgrade%s\n",
		ErrUpgradeNetworkFmt:          "Failed to query or download GitHub Release (%s). Check your network connection and retry.\n",
		ErrUpgradeNotFoundFmt:         "%s. Verify the version tag or check https://github.com/fimreal/lid-awake/releases .\n",
		ErrUpgradeRateLimitFmt:        "%s. Retry later or set the GITHUB_TOKEN environment variable.\n",
		ErrUpgradeAPIFmt:              "Failed to query GitHub Release (%s). Retry later or check https://github.com/fimreal/lid-awake/releases .\n",
		ErrUpgradeNoAssetFmt:          "Release %s is missing asset %s or SHA256SUMS; check https://github.com/fimreal/lid-awake/releases .\n",
		ErrUpgradeChecksumFmt:         "Checksum verification failed: %s (aborted; current binary untouched). Retry or verify on the Release page.\n",
		ErrUpgradeExtractFmt:          "Failed to extract archive: %s (aborted; current binary untouched).\n",

		ErrCompletionUnknownShellFmt:   "Invalid argument: unsupported shell %q (supported: bash, zsh, fish; lowercase only). Example: lid-awake completion zsh\n",
		ErrCompletionUnsupportedArgFmt: "Invalid argument: completion does not support %q. Usage: lid-awake completion <bash|zsh|fish> (example: lid-awake completion zsh)\n",
		ErrCompletionTooManyArgs:       "Invalid argument: completion accepts exactly one shell (bash, zsh, or fish). Example: lid-awake completion zsh",
		ErrCompletionWriteFailedFmt:    "Failed to write completion script: %v\n",
	},

	LanguageJapanese: {
		WarnPrefix:            "警告: %s\n",
		ErrInvalidArgFmt:      "引数エラー: %s\n",
		ErrUnknownCommand:     "引数エラー: 不明なコマンド %q。利用可能なコマンドは lid-awake help を実行して確認してください。\n",
		ErrUnknownCommandHelp: "不明なコマンド %q。lid-awake help を実行して利用可能なコマンドを確認してください。",
		ErrHelpTooManyArgs:    "引数エラー: help に指定できるサブコマンドは最大 1 つです。使い方: lid-awake help [cmd]",
		ErrDaemonUnavailable:  "バックグラウンドサービスが起動していません（%s に接続できません）。先に次を実行してください: sudo lid-awake install\n",
		ErrUnauthorized:       "権限エラー: 現在のローカルユーザー ID を検証できません（LOCAL_PEERCRED 検証失敗）。",
		ErrForbiddenFmt:       "権限エラー: %s\n",
		ErrOpFailedFmt:        "%s: %v\n",

		ErrEnableMissingOn:         "引数エラー: --on には値が必要です（指定可能: ac | battery）。",
		ErrEnableMissingFor:        "引数エラー: --for には期間を指定してください（例: --for 2h）。",
		ErrEnableNoDuration:        "引数エラー: --duration は非対応です。--for <duration> を使用してください。",
		ErrEnableNoOnBatteryAlias:  "引数エラー: 非対応のフラグです。--on battery を使用してください。",
		ErrEnableNoMinBattery:      "引数エラー: enable では --min-battery を指定できません。lid-awake config set min-battery <pct> を使用してください。",
		ErrEnableNoDisplaySleep:    "引数エラー: enable では --display-sleep を指定できません。lid-awake config set display-sleep <分> を使用してください。",
		ErrEnableNoLockOnLidClose:   "引数エラー: enable では --lock-on-lid-close を指定できません。lid-awake config set lock-on-lid-close <on|off> を使用してください。",
		ErrEnableNoThermalGuardrail: "引数エラー: enable では --thermal-guardrail を指定できません。lid-awake config set thermal-guardrail <on|off> を使用してください。",
		ErrEnableUnsupportedArgFmt: "引数エラー: enable は %q に対応していません。lid-awake enable --help を確認してください。\n",
		ErrEnableInvalidOnFmt:      "引数エラー: --on は ac または battery のみ指定可能です（入力: %q）。\n",
		ErrEnableInvalidForFmt:     "引数エラー: --for は 0 より大きい有効な期間（例: 30m、2h、1h30m）を指定してください（入力: %q）。\n",
		ErrEnableFailedPrefix:      "スリープ防止ポリシーの有効化に失敗しました",
		MsgEnableThermalLockedFmt:  "! 現在の熱負荷が高すぎるため（%s）、温度ガードレールが作動してスリープ防止をロック無効化しました。デバイスの冷却後に lid-awake enable を再実行してください。\n",
		MsgEnableOnBattery:         "✓ ポリシーを有効化しましたが、現在はバッテリー駆動のため一時停止中です。AC 電源を接続すると自動で有効になります（または lid-awake enable --on battery を実行してください）",
		MsgEnableLowBatteryFmt:     "! ポリシーを有効化しましたが（--on battery）、現在バッテリー残量 %d%% が下限 %d%% を下回っているため一時停止中です。%d%% まで充電すると自動再開します。\n",
		MsgEnableWithExpiryFmt:     "✓ 蓋閉じスリープ防止を有効化しました（--on %s、期限: %s）。\n",
		MsgEnableIndefiniteFmt:     "✓ 蓋閉じスリープ防止を有効化しました（--on %s、disable まで継続有効）。\n",
		MsgEnableThermalHintOn:     "ヒント: 既定では熱負荷が trapping 以上に達した場合のみスリープ防止を自動無効化します（heavy の通常スロットリングは介入しません）。無効にするには lid-awake config set thermal-guardrail off を実行してください。",
		MsgEnableThermalHintOff:    "ヒント: 温度ガードレールは現在オフ（thermal-guardrail=off）のため熱負荷による自動無効化は行われません。物理的な放熱環境を確保してください。",

		ErrDisableUnsupportedArgFmt: "引数エラー: disable は %q に対応していません。\n",
		ErrDisableFailedPrefix:      "スリープ防止ポリシーの無効化に失敗しました",
		MsgDisableActiveLeasesFmt:   "! 永続ポリシーを無効化しましたが、現在 %d 件の run タスクがスリープ防止中のため、終了後に蓋閉じスリープへ戻ります。\n",
		WarnDisableActiveLeasesFmt:  "警告: まだ %d 件の実行中リースが残っているため、蓋閉じスリープ防止は完全には解除されていません。lid-awake lease list で確認してください。\n",
		MsgDisableSuccess:           "✓ 蓋閉じスリープ防止を無効化し、既定の蓋閉じスリープへ戻しました。",

		ErrConfigGetExtraArgFmt:       "引数エラー: config get に余分な引数 %q は指定できません。\n",
		ErrConfigGetFailedPrefix:      "設定の読み込みに失敗しました",
		ErrConfigSetUsage:             "引数エラー: 使い方: lid-awake config set <min-battery|display-sleep|lock-on-lid-close|thermal-guardrail> <value>",
		ErrConfigMinBatteryRangeFmt:   "引数エラー: min-battery は %d..%d の整数で指定してください（入力: %q）。例: lid-awake config set min-battery 20\n",
		ErrConfigSetFailedPrefix:      "設定の更新に失敗しました",
		MsgConfigMinBatteryUpdatedFmt: "min-battery を %d%% に更新しました（再開しきい値は自動で %d%% に設定）。\n",
		ErrConfigDisplaySleepRangeFmt: "引数エラー: display-sleep は %d..%d の整数（分、0 = 消灯制御しない）で指定してください。例: lid-awake config set display-sleep 1\n",
		MsgConfigDisplaySleepZero:     "display-sleep を 0 に更新しました（消灯制御せずシステム現状を維持）。",
		MsgConfigDisplaySleepMinsFmt:  "display-sleep を %d 分に更新しました。\n",
		ErrConfigLockOnLidCloseVal:    "引数エラー: lock-on-lid-close は on または off のみ指定可能です。例: lid-awake config set lock-on-lid-close on",
		MsgConfigLockOnLidCloseOn:     "lock-on-lid-close を on に更新しました（蓋閉じスリープ防止時に自動で画面ロック）。",
		MsgConfigLockOnLidCloseOff:    "lock-on-lid-close を off に更新しました（蓋閉じ時に自動ロックしない）。",
		ErrConfigThermalGuardrailVal:  "引数エラー: thermal-guardrail は on または off のみ指定可能です。例: lid-awake config set thermal-guardrail off",
		MsgConfigThermalGuardrailOn:   "thermal-guardrail を on に更新しました（熱負荷が trapping 以上でスリープ防止を自動無効化・ロック、heavy 以下は介入しません）。",
		MsgConfigThermalGuardrailOff:  "thermal-guardrail を off に更新しました（温度ガードレール無効。すべての熱負荷レベルで警告・強制スリープを行いません。物理的な放熱環境を確保してください）。",
		ErrConfigUnsupportedKeyFmt:    "引数エラー: 非対応の設定キー %q（対応: min-battery, display-sleep, lock-on-lid-close, thermal-guardrail）。\n",
		ErrConfigUnknownSubcmdFmt:     "引数エラー: 不明な config サブコマンド %q（get / set のみ対応）。\n",

		CfgMinBatteryLineFmt:    "min_battery:        %d%% (再開しきい値: %d%%)\n",
		CfgDisplaySleepZeroLine: "display_sleep:      0 分 (消灯制御しない)\n",
		CfgDisplaySleepLineFmt:  "display_sleep:      %d 分 (0 = 消灯制御しない)\n",
		CfgExpiresNullLine:      "expires_at:         null (disable まで継続有効)\n",

		ErrStatusUnsupportedArgFmt: "引数エラー: status は %q に対応していません。\n",
		ErrStatusQueryFailedFmt:    "状態の取得に失敗しました: %v\n",
		ErrStatusMarshalJSONFmt:    "状態 JSON のシリアライズに失敗しました: %v\n",

		WarnOriginalDisplaySleepUnknown: "元の displaysleep 値を自動確認できないため、アンインストール時に自動復元できない可能性があります。必要に応じて sudo pmset -a displaysleep <分> を手動実行してください。",
		WarnDisplaySleepErrorFmt:        "画面スリープ設定の操作に失敗しました: %s。pmset の状態を確認してください。",
		WarnLockFallbackFmt:             "通常の画面ロックに失敗したため pmset displaysleepnow へフォールバックしました: %s",
		WarnLockFailedFmt:               "直近の蓋閉じ画面ロックに失敗しました: %s",
		WarnSleepDriftFailed:            "システムの SleepDisabled ドリフトを検知しましたが自動再適用に失敗しました。/var/log/lid-awake.log を確認してください。",
		WarnLowBatteryPausedFmt:         "低バッテリー保護によりスリープ防止を一時停止しています（現在 %d%%、再開しきい値 %d%%）。",
		WarnThermalLockedFmt:            "温度ガードレールが作動しロック無効化中です（現在の熱負荷: %s）。自動再開しないため、デバイスの冷却後に lid-awake enable を実行して解除してください。",
		WarnThermalUnknown:              "システムの熱負荷レベルを読み取れません（安全のため unknown へフォールバック済み）。温度ガードレールは未作動です。",

		StatusLidWillNotSleep:           "蓋を閉じた場合: スリープしません",
		StatusLidWillNotSleepBothFmt:    "（永続ポリシー: 有効 / 実行中リース: %d 件）",
		StatusLidWillNotSleepExpiryFmt:  "（期限: %s、残り %s）",
		StatusLidWillNotSleepIndefinite: "（disable まで継続有効）",
		StatusLidWillNotSleepLeasesFmt:  "（実行中リース: %d 件）",
		StatusLidWillSleep:              "蓋を閉じた場合: スリープします\n",

		StatusReasonDaemonStopped:    "理由: バックグラウンドサービスが停止中です（daemon-stopped）\n",
		StatusNextDaemonStopped:      "次の手順: sudo lid-awake install を実行してサービスをインストール・起動してください\n",
		StatusReasonThermalHighFmt:   "理由: 現在の熱負荷が高すぎるため（%s）、温度保護が作動してロック無効化されました（自動再開なし）（thermal）\n",
		StatusNextThermalHigh:        "次の手順: デバイスが冷却されてから lid-awake enable を再実行してください\n",
		StatusReasonThermalLockedFmt: "理由: 温度保護が作動しロック無効化が継続しています（現在の熱負荷: %s、自動再開なし）（thermal）\n",
		StatusNextThermalLocked:      "次の手順: デバイスが冷却されたことを確認してから lid-awake enable を実行して再度有効化してください\n",
		StatusReasonOnBattery:        "理由: 現在バッテリー駆動で、ポリシーは「AC 電源のみ」です（on-battery）\n",
		StatusNextOnBattery:        "次の手順: AC 電源を接続すると自動有効化されます。または lid-awake enable --on battery を実行してください\n",
		StatusReasonLowBatteryFmt:  "理由: バッテリー残量 %d%% が下限 %d%% を下回っています（%d%% まで充電で自動再開）（low-battery）\n",
		StatusLowBatteryDetailFmt:    "残量 %d%%、下限 %d%%、%d%% まで充電で自動再開、low-battery",
		StatusNextLowBattery:       "次の手順: 電源を接続して充電すると自動で再開します\n",
		StatusReasonExpired:        "理由: 期限付きスリープ防止の有効期限が切れました（expired）\n",
		StatusNextExpired:          "次の手順: 再び有効にするには lid-awake enable を実行してください\n",
		StatusReasonDriftRecovered: "理由: 外部からの SleepDisabled 変更を検知し自動再適用しました（config-drift）\n",
		StatusReasonDriftFailed:    "理由: 外部からの SleepDisabled 変更を検知しましたが再適用に失敗しました（config-drift）\n",
		StatusNextDriftFailed:      "次の手順: /var/log/lid-awake.log を確認するか sudo lid-awake install を再実行してください\n",

		StatusStateNotLoaded: "状態ファイル: ユーザーホームが未準備のため安全既定値で稼働中（ログイン後に自動同期）\n",
		StatusSummaryLineFmt: "電源: %s · バッテリー: %d%% · 蓋: %s · 外部ディスプレイ: %s\n",

		PowerAC:      "AC 電源",
		PowerBattery: "バッテリー",
		PowerUnknown: "不明",

		LidOpen:    "開いている",
		LidClosed:  "閉じている",
		LidUnknown: "不明",

		ExtDisplayConnected: "接続済み",
		ExtDisplayNone:      "なし",
		ExtDisplayUnknown:   "不明",

		ScreenLockImmediate: "即時",
		ScreenLockDelayFmt:  "%d 秒遅延",
		ScreenLockOff:       "オフ",
		ScreenLockUnknown:   "不明",

		RemLessThanMin:  "1 分未満",
		RemHoursMinsFmt: "%d 時間 %d 分",
		RemHoursFmt:     "%d 時間",
		RemMinsFmt:      "%d 分",

		PolicyCondAC:                 "AC 電源のみ（--on ac）",
		PolicyCondBattFmt:            "AC 電源・バッテリー駆動の両方（--on battery、下限 %d%% / 再開 %d%%）",
		PolicyNotEnabledFmt:          "適用条件: 無効（設定: %s）",
		PolicyNotEnabledLeaseBattFmt: "適用条件: 無効（設定: %s、実行中リースで --on battery 上書きあり）",
		PolicyIndefiniteAC:           "適用条件: AC 電源のみ（--on ac、disable まで継続有効）",
		PolicyIndefiniteACLeaseBatt:  "適用条件: AC 電源のみ（--on ac、disable まで継続有効、実行中リースで --on battery 上書きあり）",
		PolicyIndefiniteBattFmt:      "適用条件: AC 電源・バッテリー駆動の両方（--on battery、下限 %d%% / 再開 %d%%、disable まで継続有効）",
		PolicyTimedFmt:               "適用条件: %s · 期限: %s（残り %s）",
		PolicyTimedLeaseBattFmt:      "適用条件: %s · 期限: %s（残り %s、実行中リースで --on battery 上書きあり）",

		DisplaySleepUnknownVal:         "不明",
		DisplaySleepMinutesFmt:         "%d 分",
		DisplaySleepDisabledFmt:        "蓋閉じ画面消灯: 制御しない（display-sleep=0、システム現状 %s を維持）",
		DisplaySleepInactiveFmt:        "蓋閉じ画面消灯: %d 分後に消灯（非アクティブ: 現在スリープします）",
		DisplaySleepSkippedExternalFmt: "蓋閉じ画面消灯: %d 分後に消灯（スキップ: 外部ディスプレイ接続中のため displaysleep=%s を維持）",
		DisplaySleepActiveDetailFmt:    "適用中、現在 displaysleep=%s",
		DisplaySleepOriginalProfileFmt: "、元の値 AC %d / バッテリー %d 分",
		DisplaySleepDriftRecovered:     "、ドリフト検知後に自動修復済み",
		DisplaySleepActiveLineFmt:      "蓋閉じ画面消灯: %d 分後に消灯（%s）",
		DisplaySleepUnknownErr:         "不明なエラー",
		DisplaySleepErrorLineFmt:       "蓋閉じ画面消灯: %d 分後に消灯（異常: %s）",
		DisplaySleepArmedLineFmt:       "蓋閉じ画面消灯: %d 分後に消灯（待機中、現在システム displaysleep=%s）",

		LockDisabled:                "蓋閉じ画面ロック: オフ（lock-on-lid-close=off）",
		LockInactive:                "蓋閉じ画面ロック: オン（非アクティブ: 現在スリープします）",
		LockSkippedExternal:         "蓋閉じ画面ロック: オン（スキップ: 外部ディスプレイ接続中）",
		LockFallbackLineFmt:         "蓋閉じ画面ロック: オン（直近フォールバック pmset displaysleepnow、警告: %s）",
		LockFailedLineFmt:           "蓋閉じ画面ロック: オン（直近トリガー失敗: %s）",
		LockTriggeredSACFmt:         "蓋閉じ画面ロック: オン（待機中、直近実行: %s、方式: SACLockScreenImmediate）",
		LockTriggeredFallbackFmt:    "蓋閉じ画面ロック: オン（待機中、直近実行: %s、方式: pmset displaysleepnow）",
		LockSkippedNoConsoleUserFmt: "蓋閉じ画面ロック: オン（待機中、直近の蓋閉じはアクティブ GUI ログインユーザー不在のためスキップ、システムロック設定: %s）",
		LockSkippedCooldownFmt:      "蓋閉じ画面ロック: オン（待機中、直近の蓋閉じはクールダウン期間中のためスキップ、システムロック設定: %s）",
		LockReadyLineFmt:            "蓋閉じ画面ロック: オン（待機中、システムロック設定: %s）",

		StatusLeasesNone:         "実行中リース: なし\n",
		StatusLeasesHeaderFmt:    "実行中リース（%d 件）:\n",
		LeaseModeForeground:      "フォアグラウンド",
		LeaseModeBackground:      "バックグラウンド",
		StatusLeaseOverridesFmt:  "    ポリシー上書き: %s\n",
		StatusLeaseLogAndStopFmt: "    ログ: %s · 停止: lid-awake lease stop %s\n",
		StatusLeaseStopFmt:       "    停止: lid-awake lease stop %s\n",
		ThermalDaemonStoppedFmt:  "温度保護: 有効（バックグラウンドサービス停止中、現在の熱負荷: %s）",
		ThermalLockedHighFmt:     "温度保護: 作動・ロック中（現在の熱負荷: %s、スリープ防止を無効化し自動再開なし、冷却後に lid-awake enable が必要）",
		ThermalLockedCooledFmt:   "温度保護: 作動・ロック中（現在の熱負荷: %s、無効状態を維持し自動再開なし、解除するには lid-awake enable を実行）",
		ThermalEnabledUnknown:    "温度保護: 有効（現在の熱負荷: unknown、読み取り失敗により安全フォールバック中、trapping 以上で自動無効化・ロック）",
		ThermalEnabledFmt:        "温度保護: 有効（現在の熱負荷: %s、trapping 以上で自動無効化・ロック）",
		ThermalOffUnknown:        "温度保護: 無効（現在の熱負荷: unknown、読み取り失敗により安全フォールバック中、ガードレール無効）",
		ThermalOffFmt:            "温度保護: 無効（現在の熱負荷: %s、ガードレール無効、警告・強制停止なし）",

		StatusReasonConciseDaemonStopped:   "理由: バックグラウンドサービスが停止中です\n",
		StatusReasonConciseThermalHigh:     "理由: 熱負荷が高すぎるため温度保護が作動してロック無効化されました\n",
		StatusReasonConciseThermalLocked:   "理由: 温度保護が作動しロック無効化が継続しています、自動再開しません\n",
		StatusReasonConciseOnBattery:        "理由: 現在バッテリー駆動で、ポリシーは AC 電源のみです\n",
		StatusReasonConcisePowerUnknown:     "理由: 電源状態を確認できないためスリープ防止を一時停止しています\n",
		StatusNextConcisePowerUnknown:       "次の手順: 電源状態を確認するか電源を再接続して再試行してください\n",
		StatusReasonConciseLowBatteryFmt:    "理由: バッテリー残量 %d%% が下限 %d%% を下回っています\n",
		StatusReasonConciseLowBatteryPaused: "理由: 低バッテリー保護で一時停止中、充電回復を待機しています\n",
		StatusReasonConciseExpired:         "理由: 期限付きスリープ防止の有効期限が切れました\n",
		StatusReasonConciseDriftRecovered:  "理由: 外部からのスリープ設定変更を検知し自動再適用しました\n",
		StatusReasonConciseDriftFailed:     "理由: 外部からのスリープ設定変更を検知しましたが再適用に失敗しました\n",
		StatusStateNotLoadedConcise:        "状態ファイル: ユーザーホームが未準備のため安全既定値で稼働中、ログイン後に自動同期\n",
		StatusSummaryConciseFmt:            "電源: %s · バッテリー: %d%% · 蓋: %s\n",
		PolicyConciseAC:                    "AC 電源のみ",
		PolicyConciseBatt:                  "AC 電源・バッテリー駆動の両方",
		PolicyConciseEnabledFmt:            "適用条件: %s",
		PolicyConciseDisabled:              "適用条件: 無効",
		PolicyConciseTimedFmt:              "適用条件: %s · 期限: %s · 残り %s",
		PersistentPolicyConciseEnabledFmt:  "永続ポリシー: %s",
		PersistentPolicyConciseDisabled:    "永続ポリシー: 無効",
		PersistentPolicyConciseTimedFmt:    "永続ポリシー: %s · 期限: %s · 残り %s",
		LeasePowerAC:                       "AC 電源のみ",
		LeasePowerBattery:                  "バッテリー駆動可",
		DisplaySleepConciseDisabled:        "蓋閉じ画面消灯: 制御しない",
		DisplaySleepConciseSkippedExternal: "蓋閉じ画面消灯: スキップ · 外部ディスプレイ接続中",
		DisplaySleepConciseError:           "蓋閉じ画面消灯: 異常 · 画面スリープ設定の更新に失敗しました",
		DisplaySleepConciseDriftRecovered:  "蓋閉じ画面消灯: ドリフト検知後に自動修復済み",
		LockConciseDisabled:                "蓋閉じ画面ロック: オフ",
		LockConciseSkippedExternal:         "蓋閉じ画面ロック: スキップ · 外部ディスプレイ接続中",
		LockConciseFallbackDelay:           "蓋閉じ画面ロック: 警告 · 画面消灯へフォールバック済み、システムロックに遅延あり",
		LockConciseFallbackDisplayOnly:     "蓋閉じ画面ロック: 警告 · システムロックがオフのため画面消灯のみで未ロック",
		LockConciseFallbackUnknownPolicy:   "蓋閉じ画面ロック: 警告 · 画面消灯へフォールバック済み、システムロック設定を確認できません",
		LockConciseFailed:                  "蓋閉じ画面ロック: 失敗 · 蓋閉じ時の画面ロックに失敗しました",
		StatusLeasesConciseFmt:             "実行中リース: %d 件 · %s · %s\n",
		ThermalConciseLocked:               "温度保護: 作動・ロック中",
		ThermalConciseUnknown:              "温度保護: 熱負荷の読み取り失敗、安全フォールバック中",
		ThermalConciseOffUnknown:           "温度保護: 無効 · 熱負荷の読み取り失敗",
		ThermalConciseOffHigh:              "温度保護: 無効 · 熱負荷が高すぎます",
		ThermalConciseHigh:                 "温度保護: 熱負荷が高すぎます",

		ErrLeaseUnknownSubcmdFmt:   "引数エラー: 不明な lease サブコマンド %q（list / stop のみ対応）。lid-awake lease --help を確認してください。\n",
		ErrLeaseListUnsupportedArg: "引数エラー: lease list は %q に対応していません。\n",
		ErrLeaseListFailedPrefix:   "実行中リースの取得に失敗しました",
		ErrLeaseListMarshalJSONFmt: "リース JSON のシリアライズに失敗しました: %v\n",
		LeaseListEmpty:             "現在アクティブなスリープ防止リースはありません。\n",
		LeaseListHeaderFmt:         "アクティブなスリープ防止リース（%d 件）:\n",
		LeaseListStartedOverrides:  "    開始時刻: %s · ポリシー上書き: %s\n",
		LeaseListStartedInherit:    "    開始時刻: %s · ポリシー: グローバル設定を継承\n",
		LeaseListLogFmt:            "    ログ: %s\n",
		LeaseListStopFmt:           "    停止: lid-awake lease stop %s\n",
		ErrLeaseStopUsage:          "引数エラー: 使い方: lid-awake lease stop <lease_id>",
		ErrLeaseStopUnsupportedArg: "引数エラー: lease stop は %q に対応していません。使い方: lid-awake lease stop <lease_id>\n",
		ErrLeaseStopNotFoundFmt:    "アクティブなリース %s が見つかりません（すでに終了した可能性があります）。lid-awake lease list で確認してください。\n",
		ErrLeaseStopForbiddenFmt:   "権限エラー: リース %s は現在のユーザーの所有ではありません。強制停止するには管理者権限で実行してください: sudo lid-awake lease stop %s\n",
		ErrLeaseStopFailedFmt:      "リースの停止に失敗しました: %v\n",
		MsgLeaseStoppedExitedFmt:   "リース %s を停止しました（プロセス %d へ %s を送信し終了済み）。\n",
		MsgLeaseStoppedExitingFmt:  "リース %s を停止しました（プロセス %d へ %s を送信済み、終了処理中）。\n",
		MsgLeaseStoppedAlreadyFmt:  "リース %s を停止しました（対象プロセス %d は既に終了しておりリースを解放しました）。\n",
		MsgLeaseStopStillAwake:     "他の有効なポリシーまたはリースが残っているため、蓋閉じスリープ防止は継続します。",
		MsgLeaseStopRestoredSleep:  "他に有効なポリシーやリースがないため、既定の蓋閉じスリープへ戻しました。",

		ErrRunMissingOn:           "引数エラー: --on には値が必要です（指定可能: ac | battery）。",
		ErrRunInvalidOnFmt:        "引数エラー: --on は ac または battery のみ指定可能です（入力: %q）。",
		ErrRunInvalidDisplaySleep: "引数エラー: display-sleep は %d..%d の整数（分、0 = 消灯制御しない）で指定してください。例: lid-awake run --display-sleep 0 -- <cmd>",
		ErrRunInvalidLock:         "引数エラー: lock-on-lid-close は on または off のみ指定可能です。例: lid-awake run --lock-on-lid-close off -- <cmd>",
		ErrRunNoFor:               "引数エラー: run は --for に対応していません。期限付き有効化には次を使用してください: lid-awake enable --for <duration>",
		ErrRunNoMinBattery:        "引数エラー: run は --min-battery に対応していません（低バッテリー保護はグローバル適用）。次を使用してください: lid-awake config set min-battery <pct>",
		ErrRunNoThermalGuardrail:  "引数エラー: run は --thermal-guardrail に対応していません（温度ガードレールはグローバル適用）。次を使用してください: lid-awake config set thermal-guardrail <on|off>",
		ErrRunNoDuration:          "引数エラー: --duration は非対応です。期限付き有効化には次を使用してください: lid-awake enable --for <duration>",
		ErrRunNoOnBatteryAlias:    "引数エラー: 非対応のフラグです。--on battery を使用してください。",
		ErrRunUnsupportedArgFmt:   "引数エラー: run は %q に対応していません。lid-awake run --help を確認してください。",
		ErrRunMissingDashDash:     "引数エラー: run では実行コマンドの前に -- が必要です（例: lid-awake run -- <cmd> [args...]）。",
		ErrRunMissingCmd:          "引数エラー: 実行するコマンドが指定されていません。使い方: lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]",
		ErrRunAcquireLeasePrefix:  "スリープ防止リースの取得に失敗しました",
		ErrRunStartCmdFmt:         "コマンドの起動に失敗しました（%s）: %v\n",
		ErrRunConnectDaemonPrefix: "バックグラウンドサービスへの接続に失敗しました",
		ErrRunLocateExeFmt:        "lid-awake 実行ファイルのパス特定に失敗しました: %v\n",
		ErrRunResolveLogDirFmt:    "ログディレクトリの解決に失敗しました: %v\n",
		ErrRunCreatePipeFmt:       "起動通信パイプの作成に失敗しました: %v\n",
		ErrRunOpenDevNullFmt:      "%s を開けませんでした: %v\n",
		ErrRunStartStage1Fmt:      "バックグラウンド分離プロセスの起動に失敗しました: %v\n",
		ErrRunNoHandshakeFmt:      "バックグラウンドタスクの起動に失敗しました: 起動確認を受信できませんでした（%v）\n",
		ErrRunParseHandshakeFmt:   "バックグラウンド起動確認の解析に失敗しました: %v\n",
		ErrRunDetachFailedGeneric: "バックグラウンドタスクの起動に失敗しました",
		MsgDetachStartedHeader:    "バックグラウンドでスリープ防止タスクを開始しました\n",
		MsgDetachLeaseIDFmt:       "  lease_id:    %s\n",
		MsgDetachWrapperPIDFmt:    "  wrapper PID: %d\n",
		MsgDetachChildPIDFmt:      "  子プロセス PID: %d\n",
		MsgDetachOverridesFmt:     "  ポリシー上書き: %s\n",
		MsgDetachLogPathFmt:       "  ログパス:    %s\n",
		MsgDetachViewLeases:       "  リース確認:  lid-awake lease list\n",
		MsgDetachViewStatus:       "  状態確認:    lid-awake status\n",
		MsgDetachViewLogFmt:       "  ログ閲覧:    tail -f %s\n",
		MsgDetachStopTaskFmt:      "  タスク停止:  lid-awake lease stop %s\n",
		ErrDetachLocateExeFmt:     "実行ファイルの特定に失敗しました: %v",
		ErrDetachOpenDevNullFmt:   "/dev/null を開けませんでした: %v",
		ErrDetachStartWrapperFmt:  "バックグラウンド wrapper の起動に失敗しました: %v",
		ErrDetachAcquireLeaseFmt:  "スリープ防止リースの取得に失敗しました: %v",
		ErrDetachDaemonUnavailFmt: "バックグラウンドサービスが起動していません（%s に接続できません）。先に次を実行してください: sudo lid-awake install",
		ErrDetachInvalidArgFmt:    "引数エラー: %s",
		ErrDetachCreateLogDirFmt:  "ログディレクトリ %s の作成に失敗しました: %v",
		ErrDetachCreateLogFileFmt: "ログファイル %s の作成に失敗しました: %v",
		ErrDetachCreateLogPipeFmt: "ログパイプの作成に失敗しました: %v",
		WarnLeaseThermalLocked:    "警告: スリープ防止リースを登録しましたが、温度ガードレールが作動してロック無効化中（thermal）のためスリープは防止されていません。デバイスの冷却後に lid-awake enable を実行して解除してください。",
		WarnLeaseOnBattery:        "警告: スリープ防止リースを登録しましたが、現在バッテリー駆動かつ「AC 電源のみ」（on-battery）のため一時的にスリープ防止は無効です。AC 電源を接続すると自動で有効になります。",
		WarnLeaseLowBattery:       "警告: スリープ防止リースを登録しましたが、現在バッテリー残量がしきい値未満（low-battery）のため一時的にスリープ防止は無効です。再開しきい値まで充電されると自動で有効になります。",

		ErrInstallUnsupportedArgFmt:   "引数エラー: install は %q に対応していません。\n",
		MsgInstallSuccessLine1Fmt:     "✓ バックグラウンドサービスをインストールして起動しました（ユーザー: %s、状態ファイル: %s/.lid-awake/state.json）。\n",
		MsgInstallSuccessLine2:        "初期状態は無効です（enabled=false、display-sleep=1 分、lock-on-lid-close=on）。lid-awake enable を実行して有効にしてください。",
		MsgInstallSuccessEnabledLine2: "既存の永続スリープ防止ポリシーを保持しました。現在有効です（enabled=true）。再度 lid-awake enable を実行する必要はありません。",
		MsgInstallSkippedEnv:          "バックグラウンドサービスの確認をスキップしました（スキップ環境変数が設定されています）。",
		MsgInstallAlreadyRunning:      "バックグラウンドサービスはすでに稼働中のため、再読み込みをスキップしました。",
		MsgInstallAdvVersionLagFmt:    "ヒント: 稼働中のバックグラウンドサービス（%s）は現在の CLI（%s）より古いバージョンです。新バイナリを /Library/Application Support/lid-awake/lid-awake へ配備して再起動するには次を実行してください: sudo lid-awake install\n",
		MsgInstallAdvPlistMissing:     "ヒント: バックグラウンドサービスは稼働中ですが /Library/LaunchDaemons/com.lid-awake.daemon.plist が見つかりません。修復するには次を実行してください: sudo lid-awake install",
		MsgInstallAdvPlistLegacyPath:  "ヒント: LaunchDaemon plist が旧パス（/Library/Application Support/lid-awake/lid-awake 以外）を参照しています。移行するには次を実行してください: sudo lid-awake install",
		MsgInstallAdvProbeConflict:    "ヒント: launchd とバックグラウンドサービス socket の状態が一致しません。修復が必要な場合は次を実行してください: sudo lid-awake install",
		WarnInstallUnknownDegradedFmt: "警告: バックグラウンドサービスの状態を確認できませんでした（%s）。誤上書き防止のためスキップしました（brew を中断しません）。必要に応じて手動で実行してください: sudo lid-awake install\n",
		MsgInstallFromBrewNeedsSudo:      "ヒント: バックグラウンドサービスはまだ未登録です。初回セットアップは端末で sudo lid-awake install を実行してください（brew を中断しません）。",
		MsgInstallFromBrewInstalled:      "✓ バックグラウンドサービスをインストールして起動しました。",
		WarnInstallFromBrewDisplayNotice: "警告: インストール前の displaysleep を完全に記録できませんでしたがインストールを継続しました。アンインストール時は必要に応じて手動で調整してください。",
		WarnInstallFromBrewUnsupported:   "警告: バックグラウンドサービスは Apple Silicon macOS（darwin/arm64）のみ対応のためスキップしました（brew を中断しません）。",
		WarnInstallFromBrewFailed:        "警告: バックグラウンドサービスの自動インストールを完了できませんでした（brew を中断しません）。手動で sudo lid-awake install を実行してください。",
		ErrUninstallUnsupportedArgFmt: "引数エラー: uninstall は %q に対応していません。\n",
		MsgUninstallRestored:          "アンインストール完了: 既定の蓋閉じスリープと元の displaysleep を復元し、バックグラウンドサービスと状態ファイルを削除しました。",
		MsgUninstallSkipped:           "アンインストール完了: 既定の蓋閉じスリープを復元しました（displaysleep のスナップショットがないため復元をスキップ）。バックグラウンドサービスと状態ファイルを削除しました。",
		WarnUninstallNoSnapshot:       "警告: インストール前の displaysleep スナップショットが見つからなかったため設定を変更しませんでした。必要に応じて pmset で手動調整してください。",
		ErrVersionUnsupportedArgFmt:   "引数エラー: version は %q に対応していません。\n",
		ErrResetUnavailable:           "reset はまだ利用できません（v2 で提供予定）。スリープ防止を無効にするには lid-awake disable を使用してください。",
		ErrLockScreenExtraArgs:        "引数エラー: __lock-screen は外部引数を受け付けません。",
		ErrLockScreenFailedFmt:        "画面ロックに失敗しました: %v\n",
		ErrDaemonMissingSocket:        "引数エラー: --socket にパスが必要です",
		ErrDaemonMissingBootstrap:     "引数エラー: --bootstrap にパスが必要です",
		ErrDaemonMissingStatePath:     "引数エラー: --state-path にパスが必要です",
		ErrDaemonUnsupportedArgFmt:    "引数エラー: daemon は %q に対応していません\n",

		ErrUpgradeUnsupportedArgFmt:   "引数エラー: upgrade は %q に対応していません。使い方: lid-awake upgrade [tag]\n",
		ErrUpgradeTooManyArgs:         "引数エラー: upgrade に指定できるバージョンタグは最大 1 つです。使い方: lid-awake upgrade [tag]",
		ErrUpgradeInvalidTagFmt:       "引数エラー: %v\n",
		MsgUpgradeAlreadyTargetFmt:    "すでに目標バージョン %s です。再ダウンロードは不要です。\n",
		MsgUpgradeAlreadyLatestFmt:    "すでに最新バージョン（%s）です。更新は不要です。\n",
		MsgUpgradeAheadOfLatestFmt:    "現在のバージョン（%s）は最新 Release（%s）より新しいためダウングレードをスキップしました。明示的に切り替えるには次を実行してください: lid-awake upgrade %s\n",
		UpgradeActionUpgrade:          "アップグレード",
		UpgradeActionDowngrade:        "ダウングレード",
		WarnUpgradeDowngrade:          "ダウングレードを実行しています（旧バージョンをインストールします）。戻すには upgrade <tag> を使用してください。",
		MsgUpgradeDoneFmt:             "✓ %sが完了しました: %s -> %s\n",
		MsgUpgradeBinaryPathFmt:       "バイナリパス: %s\n",
		MsgUpgradeSHA256OKFmt:         "SHA256 検証: 合格（%s）\n",
		MsgUpgradeBackupFmt:           "旧バージョンバックアップ: %s（ロールバック: mv %s %s）\n",
		MsgUpgradeConfigPreserved:     "ユーザー設定保持: ~/.lid-awake の設定と状態は変更されていません。",
		WarnUpgradeDaemonRunning:      "バックグラウンドサービスは配備済みの旧バイナリで稼働中です。更新後に必要に応じて sudo lid-awake install を実行してください。",
		MsgUpgradeDaemonNoticeLine1:   "注意: バックグラウンドサービスは /Library/Application Support/lid-awake/lid-awake の旧バイナリで稼働中です。この更新はアトミック置換のみ行い、install や再起動は自動実行しません。",
		MsgUpgradeDaemonNoticeLine2:   "新バージョンを root 管理パスへ配備してサービスを再起動するには次を実行してください:",
		MsgUpgradeDaemonAltInstall:    "  補足: launchctl kickstart のみでは配備済みバイナリは更新されません。再実行しても ~/.lid-awake の設定と状態は保持されます。",
		WarnUpgradeGatekeeper:         "GitHub Release バイナリは現在 ad-hoc 署名（未公証）です。初回実行時に macOS Gatekeeper にブロックされる場合があります。",
		MsgUpgradeGatekeeperHint:      "署名ヒント: 初回実行時に macOS Gatekeeper にブロックされた場合は、Finder で右クリックして開くか次を実行してください:",
		ErrUpgradeFailedFmt:           "アップグレードに失敗しました: %v\n",
		ErrUpgradeInvalidTagDetailFmt: "引数エラー: %s。使い方: lid-awake upgrade [tag]\n",
		ErrUpgradeUnsupportedPlatFmt:  "非対応環境: %s\n",
		ErrUpgradeHomebrewFmt:         "Homebrew 経由でインストールされた lid-awake を検知しました（%s）。brew upgrade lid-awake で更新してください。\n",
		ErrUpgradePermissionFmt:       "権限エラー: %s へ書き込めません。管理者権限で実行してください: sudo lid-awake upgrade%s\n",
		ErrUpgradeNetworkFmt:          "GitHub Release の照会またはダウンロードに失敗しました（%s）。ネットワーク接続を確認して再試行してください。\n",
		ErrUpgradeNotFoundFmt:         "%s。バージョンタグを確認するか https://github.com/fimreal/lid-awake/releases を参照してください。\n",
		ErrUpgradeRateLimitFmt:        "%s。しばらくしてから再試行するか、環境変数 GITHUB_TOKEN を設定してください。\n",
		ErrUpgradeAPIFmt:              "GitHub Release の照会に失敗しました（%s）。しばらくしてから再試行するか https://github.com/fimreal/lid-awake/releases を確認してください。\n",
		ErrUpgradeNoAssetFmt:          "Release %s に対象アセット %s または SHA256SUMS が見つかりません。https://github.com/fimreal/lid-awake/releases を確認してください。\n",
		ErrUpgradeChecksumFmt:         "検証失敗: %s（置換を中止したため現在のバイナリは未変更です）。再試行するか Release ページで手動確認してください。\n",
		ErrUpgradeExtractFmt:          "アーカイブ展開に失敗しました: %s（置換を中止したため現在のバイナリは未変更です）。\n",

		ErrCompletionUnknownShellFmt:   "引数エラー: 未対応のシェル %q です（対応: bash、zsh、fish、小文字のみ）。例: lid-awake completion zsh\n",
		ErrCompletionUnsupportedArgFmt: "引数エラー: completion は %q に対応していません。使い方: lid-awake completion <bash|zsh|fish>（例: lid-awake completion zsh）\n",
		ErrCompletionTooManyArgs:       "引数エラー: completion にはシェルを 1 つだけ指定してください（bash、zsh、fish）。例: lid-awake completion zsh",
		ErrCompletionWriteFailedFmt:    "補完スクリプトの出力に失敗しました: %v\n",
	},

	LanguageKorean: {
		WarnPrefix:            "경고: %s\n",
		ErrInvalidArgFmt:      "인수 오류: %s\n",
		ErrUnknownCommand:     "인수 오류: 알 수 없는 명령 %q. 사용 가능한 명령은 lid-awake help 로 확인하세요.\n",
		ErrUnknownCommandHelp: "알 수 없는 명령 %q. lid-awake help 를 실행해 사용 가능한 명령을 확인하세요.",
		ErrHelpTooManyArgs:    "인수 오류: help 는 최대 하나의 하위 명령만 받습니다. 사용법: lid-awake help [cmd]",
		ErrDaemonUnavailable:  "백그라운드 서비스가 실행 중이 아닙니다 (%s 에 연결할 수 없음). 먼저 실행하세요: sudo lid-awake install\n",
		ErrUnauthorized:       "권한 부족: 현재 로컬 사용자 신원을 확인할 수 없습니다 (LOCAL_PEERCRED 검증 실패).",
		ErrForbiddenFmt:       "권한 부족: %s\n",
		ErrOpFailedFmt:        "%s: %v\n",

		ErrEnableMissingOn:         "인수 오류: --on 값이 누락되었습니다 (허용값: ac | battery).",
		ErrEnableMissingFor:        "인수 오류: --for 기간 값이 누락되었습니다 (예: --for 2h).",
		ErrEnableNoDuration:        "인수 오류: --duration 은 지원하지 않습니다. --for <duration> 을 사용하세요.",
		ErrEnableNoOnBatteryAlias:  "인수 오류: 지원하지 않는 플래그입니다. --on battery 를 사용하세요.",
		ErrEnableNoMinBattery:      "인수 오류: enable 은 --min-battery 를 받지 않습니다. lid-awake config set min-battery <pct> 를 사용하세요.",
		ErrEnableNoDisplaySleep:    "인수 오류: enable 은 --display-sleep 을 받지 않습니다. lid-awake config set display-sleep <분> 을 사용하세요.",
		ErrEnableNoLockOnLidClose:   "인수 오류: enable 은 --lock-on-lid-close 를 받지 않습니다. lid-awake config set lock-on-lid-close <on|off> 를 사용하세요.",
		ErrEnableNoThermalGuardrail: "인수 오류: enable 은 --thermal-guardrail 을 받지 않습니다. lid-awake config set thermal-guardrail <on|off> 를 사용하세요.",
		ErrEnableUnsupportedArgFmt: "인수 오류: enable 은 %q 을(를) 지원하지 않습니다. lid-awake enable --help 를 확인하세요.\n",
		ErrEnableInvalidOnFmt:      "인수 오류: --on 은 ac 또는 battery 만 허용됩니다 (입력: %q).\n",
		ErrEnableInvalidForFmt:     "인수 오류: --for 는 0보다 큰 올바른 기간(예: 30m, 2h, 1h30m)이어야 합니다 (입력: %q).\n",
		ErrEnableFailedPrefix:      "잠자기 방지 정책 활성화 실패",
		MsgEnableThermalLockedFmt:  "! 현재 발열 압력이 너무 높아(%s) 온도 가드레일이 작동해 잠자기 방지를 잠금 비활성화했습니다. 기기가 식은 뒤 lid-awake enable 을 다시 실행하세요.\n",
		MsgEnableOnBattery:         "✓ 정책을 활성화했지만 현재 배터리 구동 중이라 일시 비활성 상태입니다. AC 전원을 연결하면 자동 적용되며, 배터리에서도 유지하려면 lid-awake enable --on battery 를 실행하세요.",
		MsgEnableLowBatteryFmt:     "! 정책을 활성화했지만 (--on battery) 현재 배터리 %d%% 가 하한 %d%% 미만이라 일시 중지되었습니다. %d%% 까지 충전되면 자동 재개됩니다.\n",
		MsgEnableWithExpiryFmt:     "✓ 덮개 잠자기 방지를 활성화했습니다 (--on %s, 만료: %s).\n",
		MsgEnableIndefiniteFmt:     "✓ 덮개 잠자기 방지를 활성화했습니다 (--on %s, disable 까지 계속 유지).\n",
		MsgEnableThermalHintOn:     "안내: 기본값은 발열 압력이 trapping 이상일 때만 잠자기 방지를 자동 해제합니다(heavy 정상 쓰로틀링은 개입 안 함). 끄려면 lid-awake config set thermal-guardrail off 를 실행하세요.",
		MsgEnableThermalHintOff:    "안내: 현재 온도 가드레일이 꺼져 있어(thermal-guardrail=off) 발열 압력으로 중단되지 않습니다. 물리적 방열을 직접 확보하세요.",

		ErrDisableUnsupportedArgFmt: "인수 오류: disable 은 %q 을(를) 지원하지 않습니다.\n",
		ErrDisableFailedPrefix:      "잠자기 방지 정책 비활성화 실패",
		MsgDisableActiveLeasesFmt:   "! 영구 정책을 비활성화했지만 현재 %d개의 run 작업이 유지 중이므로 작업 종료 후 기본 덮개 잠자기로 복원됩니다.\n",
		WarnDisableActiveLeasesFmt:  "경고: 아직 %d개의 활성 유지 리스가 남아 있어 덮개 잠자기 방지가 완전히 꺼지지 않았습니다. lid-awake lease list 로 확인하세요.\n",
		MsgDisableSuccess:           "✓ 덮개 잠자기 방지를 비활성화하고 기본 덮개 잠자기로 복원했습니다.",

		ErrConfigGetExtraArgFmt:       "인수 오류: config get 은 추가 인수 %q 을(를) 받지 않습니다.\n",
		ErrConfigGetFailedPrefix:      "설정 읽기 실패",
		ErrConfigSetUsage:             "인수 오류: 사용법: lid-awake config set <min-battery|display-sleep|lock-on-lid-close|thermal-guardrail> <value>",
		ErrConfigMinBatteryRangeFmt:   "인수 오류: min-battery 는 %d..%d 범위의 정수여야 합니다 (입력: %q). 예: lid-awake config set min-battery 20\n",
		ErrConfigSetFailedPrefix:      "설정 업데이트 실패",
		MsgConfigMinBatteryUpdatedFmt: "min-battery = %d%% 로 업데이트했습니다 (재개 임계값 자동 설정: %d%%).\n",
		ErrConfigDisplaySleepRangeFmt: "인수 오류: display-sleep 은 %d..%d 범위의 정수(분, 0 = 끄기 제어 안 함)여야 합니다. 예: lid-awake config set display-sleep 1\n",
		MsgConfigDisplaySleepZero:     "display-sleep = 0 으로 업데이트했습니다 (화면 끄기 제어 안 함, 시스템 설정 유지).",
		MsgConfigDisplaySleepMinsFmt:  "display-sleep = %d분으로 업데이트했습니다.\n",
		ErrConfigLockOnLidCloseVal:    "인수 오류: lock-on-lid-close 는 on 또는 off 만 허용됩니다. 예: lid-awake config set lock-on-lid-close on",
		MsgConfigLockOnLidCloseOn:     "lock-on-lid-close = on 으로 업데이트했습니다 (덮개 유지 시 자동 화면 잠금).",
		MsgConfigLockOnLidCloseOff:    "lock-on-lid-close = off 로 업데이트했습니다 (덮개 유지 시 자동 잠금 안 함).",
		ErrConfigThermalGuardrailVal:  "인수 오류: thermal-guardrail 은 on 또는 off 만 허용됩니다. 예: lid-awake config set thermal-guardrail off",
		MsgConfigThermalGuardrailOn:   "thermal-guardrail = on 으로 업데이트했습니다 (발열 압력이 trapping 이상이면 잠자기 방지를 자동 해제 및 잠금, heavy 이하는 개입 안 함).",
		MsgConfigThermalGuardrailOff:  "thermal-guardrail = off 로 업데이트했습니다 (온도 가드레일 꺼짐; 모든 발열 수준에서 경고·강제 잠자기 없음, 물리적 방열을 직접 확보하세요).",
		ErrConfigUnsupportedKeyFmt:    "인수 오류: 지원하지 않는 설정 키 %q (지원: min-battery, display-sleep, lock-on-lid-close, thermal-guardrail).\n",
		ErrConfigUnknownSubcmdFmt:     "인수 오류: 알 수 없는 config 하위 명령 %q (get / set 만 지원).\n",

		CfgMinBatteryLineFmt:    "min_battery:        %d%% (재개 임계값: %d%%)\n",
		CfgDisplaySleepZeroLine: "display_sleep:      0분 (끄기 제어 안 함)\n",
		CfgDisplaySleepLineFmt:  "display_sleep:      %d분 (0 = 끄기 제어 안 함)\n",
		CfgExpiresNullLine:      "expires_at:         null (disable 까지 계속 유지)\n",

		ErrStatusUnsupportedArgFmt: "인수 오류: status 는 %q 을(를) 지원하지 않습니다.\n",
		ErrStatusQueryFailedFmt:    "상태 조회 실패: %v\n",
		ErrStatusMarshalJSONFmt:    "상태 JSON 직렬화 실패: %v\n",

		WarnOriginalDisplaySleepUnknown: "원래 displaysleep 값을 자동 확인할 수 없어 제거 시 자동 복원이 안 될 수 있습니다. 필요 시 sudo pmset -a displaysleep <분> 을 수동 실행하세요.",
		WarnDisplaySleepErrorFmt:        "디스플레이 잠자기 설정 실패: %s. pmset 상태를 확인하세요.",
		WarnLockFallbackFmt:             "기본 화면 잠금 실패로 pmset displaysleepnow 로 폴백했습니다: %s",
		WarnLockFailedFmt:               "최근 덮개 화면 잠금 실패: %s",
		WarnSleepDriftFailed:            "시스템 SleepDisabled 드리프트를 감지했으나 자동 재적용에 실패했습니다. /var/log/lid-awake.log 를 확인하세요.",
		WarnLowBatteryPausedFmt:         "저배터리 보호로 유지가 일시 중지되었습니다 (현재 %d%%, 재개 임계값 %d%%).",
		WarnThermalLockedFmt:            "온도 가드레일이 작동해 잠금 비활성화되었습니다(현재 발열 압력: %s). 자동 복구되지 않으므로 기기가 식은 뒤 lid-awake enable 을 실행해 해제하세요.",
		WarnThermalUnknown:              "시스템 발열 압력 수준을 읽을 수 없습니다(안전하게 unknown 으로 폴백됨). 온도 가드레일은 아직 작동하지 않았습니다.",

		StatusLidWillNotSleep:           "덮개를 닫으면: 잠들지 않음",
		StatusLidWillNotSleepBothFmt:    " (영구 정책: 활성; 활성 리스: %d개)",
		StatusLidWillNotSleepExpiryFmt:  " (만료: %s, 남은 시간 %s)",
		StatusLidWillNotSleepIndefinite: " (disable 까지 계속 유지)",
		StatusLidWillNotSleepLeasesFmt:  " (활성 리스: %d개)",
		StatusLidWillSleep:              "덮개를 닫으면: 잠듦\n",

		StatusReasonDaemonStopped:    "원인: 백그라운드 서비스가 실행 중이 아닙니다 (daemon-stopped)\n",
		StatusNextDaemonStopped:      "다음 단계: sudo lid-awake install 을 실행해 서비스를 설치 및 시작하세요\n",
		StatusReasonThermalHighFmt:   "원인: 현재 발열 압력이 너무 높아(%s) 온도 보호가 작동해 잠금 비활성화되었습니다(자동 복구 안 함) (thermal)\n",
		StatusNextThermalHigh:        "다음 단계: 기기가 식은 뒤 lid-awake enable 을 다시 실행하세요\n",
		StatusReasonThermalLockedFmt: "원인: 온도 보호가 작동해 잠금 비활성화 상태가 유지되고 있습니다(현재 발열 압력: %s, 자동 복구 안 함) (thermal)\n",
		StatusNextThermalLocked:      "다음 단계: 기기가 식었는지 확인한 뒤 lid-awake enable 을 실행해 다시 활성화하세요\n",
		StatusReasonOnBattery:        "원인: 현재 배터리 구동 중이며 정책이 'AC 전원 전용'입니다 (on-battery)\n",
		StatusNextOnBattery:        "다음 단계: AC 전원을 연결하면 자동 적용되거나 lid-awake enable --on battery 를 실행하세요\n",
		StatusReasonLowBatteryFmt:  "원인: 배터리 잔량 %d%% 가 하한 %d%% 미만입니다 (%d%% 충전 시 자동 재개) (low-battery)\n",
		StatusLowBatteryDetailFmt:    "잔량 %d%%, 하한 %d%%, %d%% 충전 시 자동 재개, low-battery",
		StatusNextLowBattery:       "다음 단계: 전원을 연결해 충전하면 자동으로 재개됩니다\n",
		StatusReasonExpired:        "원인: 시간 제한 잠자기 방지 정책이 만료되었습니다 (expired)\n",
		StatusNextExpired:          "다음 단계: 계속 유지하려면 lid-awake enable 을 실행하세요\n",
		StatusReasonDriftRecovered: "원인: 외부 SleepDisabled 변경을 감지해 자동 재적용했습니다 (config-drift)\n",
		StatusReasonDriftFailed:    "원인: 외부 SleepDisabled 변경을 감지했으나 재적용에 실패했습니다 (config-drift)\n",
		StatusNextDriftFailed:      "다음 단계: /var/log/lid-awake.log 를 확인하거나 sudo lid-awake install 을 다시 실행하세요\n",

		StatusStateNotLoaded: "상태 파일: 사용자 홈 디렉터리가 아직 준비되지 않아 안전 기본값으로 실행 중 (로그인 후 자동 동기화)\n",
		StatusSummaryLineFmt: "전원: %s · 배터리: %d%% · 덮개: %s · 외부 디스플레이: %s\n",

		PowerAC:      "AC 전원",
		PowerBattery: "배터리",
		PowerUnknown: "알 수 없음",

		LidOpen:    "열림",
		LidClosed:  "닫힘",
		LidUnknown: "알 수 없음",

		ExtDisplayConnected: "연결됨",
		ExtDisplayNone:      "없음",
		ExtDisplayUnknown:   "알 수 없음",

		ScreenLockImmediate: "즉시",
		ScreenLockDelayFmt:  "%d초 지연",
		ScreenLockOff:       "꺼짐",
		ScreenLockUnknown:   "알 수 없음",

		RemLessThanMin:  "1분 미만",
		RemHoursMinsFmt: "%d시간 %d분",
		RemHoursFmt:     "%d시간",
		RemMinsFmt:      "%d분",

		PolicyCondAC:                 "AC 전원 전용 (--on ac)",
		PolicyCondBattFmt:            "AC 전원 및 배터리 구동 모두 (--on battery, 하한 %d%% / 재개 %d%%)",
		PolicyNotEnabledFmt:          "적용 조건: 비활성 (설정: %s)",
		PolicyNotEnabledLeaseBattFmt: "적용 조건: 비활성 (설정: %s; 활성 리스에 --on battery 재정의 포함)",
		PolicyIndefiniteAC:           "적용 조건: AC 전원 전용 (--on ac, disable 까지 계속 유지)",
		PolicyIndefiniteACLeaseBatt:  "적용 조건: AC 전원 전용 (--on ac, disable 까지 계속 유지; 활성 리스에 --on battery 재정의 포함)",
		PolicyIndefiniteBattFmt:      "적용 조건: AC 전원 및 배터리 구동 모두 (--on battery, 하한 %d%% / 재개 %d%%, disable 까지 계속 유지)",
		PolicyTimedFmt:               "적용 조건: %s · 만료: %s (남은 시간 %s)",
		PolicyTimedLeaseBattFmt:      "적용 조건: %s · 만료: %s (남은 시간 %s; 활성 리스에 --on battery 재정의 포함)",

		DisplaySleepUnknownVal:         "알 수 없음",
		DisplaySleepMinutesFmt:         "%d분",
		DisplaySleepDisabledFmt:        "덮개 화면 끄기: 제어 안 함 (display-sleep=0, 시스템 설정 %s 유지)",
		DisplaySleepInactiveFmt:        "덮개 화면 끄기: %d분 후 끄기 (비활성: 현재 잠듦)",
		DisplaySleepSkippedExternalFmt: "덮개 화면 끄기: %d분 후 끄기 (건너뜀: 외부 디스플레이 감지, displaysleep=%s 유지)",
		DisplaySleepActiveDetailFmt:    "적용 중, 현재 displaysleep=%s",
		DisplaySleepOriginalProfileFmt: ", 원래 값 AC %d / 배터리 %d분",
		DisplaySleepDriftRecovered:     ", 드리프트 감지 후 자동 복구됨",
		DisplaySleepActiveLineFmt:      "덮개 화면 끄기: %d분 후 끄기 (%s)",
		DisplaySleepUnknownErr:         "알 수 없는 오류",
		DisplaySleepErrorLineFmt:       "덮개 화면 끄기: %d분 후 끄기 (오류: %s)",
		DisplaySleepArmedLineFmt:       "덮개 화면 끄기: %d분 후 끄기 (대기 중, 현재 시스템 displaysleep=%s)",

		LockDisabled:                "덮개 화면 잠금: 꺼짐 (lock-on-lid-close=off)",
		LockInactive:                "덮개 화면 잠금: 켜짐 (비활성: 현재 잠듦)",
		LockSkippedExternal:         "덮개 화면 잠금: 켜짐 (건너뜀: 외부 디스플레이 감지)",
		LockFallbackLineFmt:         "덮개 화면 잠금: 켜짐 (최근 폴백 pmset displaysleepnow; 경고: %s)",
		LockFailedLineFmt:           "덮개 화면 잠금: 켜짐 (최근 트리거 실패: %s)",
		LockTriggeredSACFmt:         "덮개 화면 잠금: 켜짐 (대기 중, 최근 실행: %s, 방식: SACLockScreenImmediate)",
		LockTriggeredFallbackFmt:    "덮개 화면 잠금: 켜짐 (대기 중, 최근 실행: %s, 방식: pmset displaysleepnow)",
		LockSkippedNoConsoleUserFmt: "덮개 화면 잠금: 켜짐 (대기 중, 최근 덮개 닫힘 시 활성 GUI 로그인 사용자 없어 건너뜀, 시스템 잠금 정책: %s)",
		LockSkippedCooldownFmt:      "덮개 화면 잠금: 켜짐 (대기 중, 최근 덮개 닫힘 시 쿨다운 기간이라 건너뜀, 시스템 잠금 정책: %s)",
		LockReadyLineFmt:            "덮개 화면 잠금: 켜짐 (대기 중, 시스템 잠금 정책: %s)",

		StatusLeasesNone:         "활성 리스: 없음\n",
		StatusLeasesHeaderFmt:    "활성 리스 (%d개):\n",
		LeaseModeForeground:      "포그라운드",
		LeaseModeBackground:      "백그라운드",
		StatusLeaseOverridesFmt:  "    정책 재정의: %s\n",
		StatusLeaseLogAndStopFmt: "    로그: %s · 중지: lid-awake lease stop %s\n",
		StatusLeaseStopFmt:       "    중지: lid-awake lease stop %s\n",
		ThermalDaemonStoppedFmt:  "온도 보호: 활성화됨 (백그라운드 서비스 미실행; 현재 발열 압력: %s)",
		ThermalLockedHighFmt:     "온도 보호: 작동 및 잠금됨 (현재 발열 압력: %s; 잠자기 방지 해제 및 자동 복구 안 함, 냉각 후 lid-awake enable 실행 필요)",
		ThermalLockedCooledFmt:   "온도 보호: 작동 및 잠금됨 (현재 발열 압력: %s; 비활성 상태 유지 및 자동 복구 안 함, 해제하려면 lid-awake enable 실행)",
		ThermalEnabledUnknown:    "온도 보호: 활성화됨 (현재 발열 압력: unknown, 읽기 실패로 안전 폴백됨; trapping 이상에서 자동 해제 및 잠금)",
		ThermalEnabledFmt:        "온도 보호: 활성화됨 (현재 발열 압력: %s; trapping 이상에서 자동 해제 및 잠금)",
		ThermalOffUnknown:        "온도 보호: 꺼짐 (현재 발열 압력: unknown, 읽기 실패로 안전 폴백됨; 가드레일 꺼짐)",
		ThermalOffFmt:            "온도 보호: 꺼짐 (현재 발열 압력: %s; 가드레일 꺼짐, 경고·차단 없음)",

		StatusReasonConciseDaemonStopped:   "원인: 백그라운드 서비스가 실행 중이 아닙니다\n",
		StatusReasonConciseThermalHigh:     "원인: 발열 압력이 너무 높아 온도 보호가 작동해 잠금 비활성화되었습니다\n",
		StatusReasonConciseThermalLocked:   "원인: 온도 보호가 작동해 잠금 비활성화 상태이며 자동 복구되지 않습니다\n",
		StatusReasonConciseOnBattery:        "원인: 현재 배터리 구동 중이며 정책이 AC 전원 전용입니다\n",
		StatusReasonConcisePowerUnknown:     "원인: 전원 상태를 확인할 수 없어 잠자기 방지를 일시 중지했습니다\n",
		StatusNextConcisePowerUnknown:       "다음 단계: 전원 상태를 확인하거나 전원을 다시 연결한 뒤 재시도하세요\n",
		StatusReasonConciseLowBatteryFmt:    "원인: 배터리 잔량 %d%% 가 하한 %d%% 미만입니다\n",
		StatusReasonConciseLowBatteryPaused: "원인: 저배터리 보호로 일시 중지됨, 충전 복구 대기 중\n",
		StatusReasonConciseExpired:         "원인: 시간 제한 잠자기 방지 정책이 만료되었습니다\n",
		StatusReasonConciseDriftRecovered:  "원인: 외부 잠자기 설정 변경을 감지해 자동 재적용했습니다\n",
		StatusReasonConciseDriftFailed:     "원인: 외부 잠자기 설정 변경을 감지했으나 재적용에 실패했습니다\n",
		StatusStateNotLoadedConcise:        "상태 파일: 사용자 홈 디렉터리가 아직 준비되지 않아 안전 기본값으로 실행 중, 로그인 후 자동 동기화\n",
		StatusSummaryConciseFmt:            "전원: %s · 배터리: %d%% · 덮개: %s\n",
		PolicyConciseAC:                    "AC 전원 전용",
		PolicyConciseBatt:                  "AC 전원 및 배터리 구동 모두",
		PolicyConciseEnabledFmt:            "적용 조건: %s",
		PolicyConciseDisabled:              "적용 조건: 비활성",
		PolicyConciseTimedFmt:              "적용 조건: %s · 만료: %s · 남은 시간 %s",
		PersistentPolicyConciseEnabledFmt:  "영구 정책: %s",
		PersistentPolicyConciseDisabled:    "영구 정책: 비활성",
		PersistentPolicyConciseTimedFmt:    "영구 정책: %s · 만료: %s · 남은 시간 %s",
		LeasePowerAC:                       "AC 전원 전용",
		LeasePowerBattery:                  "배터리 허용",
		DisplaySleepConciseDisabled:        "덮개 화면 끄기: 제어 안 함",
		DisplaySleepConciseSkippedExternal: "덮개 화면 끄기: 건너뜀 · 외부 디스플레이 연결됨",
		DisplaySleepConciseError:           "덮개 화면 끄기: 오류 · 디스플레이 잠자기 설정에 실패했습니다",
		DisplaySleepConciseDriftRecovered:  "덮개 화면 끄기: 드리프트 감지 후 자동 복구됨",
		LockConciseDisabled:                "덮개 화면 잠금: 꺼짐",
		LockConciseSkippedExternal:         "덮개 화면 잠금: 건너뜀 · 외부 디스플레이 연결됨",
		LockConciseFallbackDelay:           "덮개 화면 잠금: 경고 · 화면 끄기로 폴백됨, 시스템 잠금 지연 있음",
		LockConciseFallbackDisplayOnly:     "덮개 화면 잠금: 경고 · 시스템 잠금이 꺼져 있어 화면만 꺼지고 잠금되지 않음",
		LockConciseFallbackUnknownPolicy:   "덮개 화면 잠금: 경고 · 화면 끄기로 폴백됨, 시스템 잠금 정책을 확인할 수 없음",
		LockConciseFailed:                  "덮개 화면 잠금: 실패 · 덮개 닫힘 화면 잠금 실행에 실패했습니다",
		StatusLeasesConciseFmt:             "활성 리스: %d개 · %s · %s\n",
		ThermalConciseLocked:               "온도 보호: 작동 및 잠금됨",
		ThermalConciseUnknown:              "온도 보호: 발열 압력 읽기 실패, 안전 폴백 중",
		ThermalConciseOffUnknown:           "온도 보호: 꺼짐 · 발열 압력 읽기 실패",
		ThermalConciseOffHigh:              "온도 보호: 꺼짐 · 발열 압력 과다",
		ThermalConciseHigh:                 "온도 보호: 발열 압력 과다",

		ErrLeaseUnknownSubcmdFmt:   "인수 오류: 알 수 없는 lease 하위 명령 %q (list / stop 만 지원). lid-awake lease --help 를 확인하세요.\n",
		ErrLeaseListUnsupportedArg: "인수 오류: lease list 는 %q 을(를) 지원하지 않습니다.\n",
		ErrLeaseListFailedPrefix:   "활성 리스 조회 실패",
		ErrLeaseListMarshalJSONFmt: "리스 JSON 직렬화 실패: %v\n",
		LeaseListEmpty:             "현재 활성 유지 리스가 없습니다.\n",
		LeaseListHeaderFmt:         "활성 유지 리스 (%d개):\n",
		LeaseListStartedOverrides:  "    시작 시각: %s · 정책 재정의: %s\n",
		LeaseListStartedInherit:    "    시작 시각: %s · 정책: 전역 설정 상속\n",
		LeaseListLogFmt:            "    로그: %s\n",
		LeaseListStopFmt:           "    중지: lid-awake lease stop %s\n",
		ErrLeaseStopUsage:          "인수 오류: 사용법: lid-awake lease stop <lease_id>",
		ErrLeaseStopUnsupportedArg: "인수 오류: lease stop 은 %q 을(를) 지원하지 않습니다. 사용법: lid-awake lease stop <lease_id>\n",
		ErrLeaseStopNotFoundFmt:    "활성 리스 %s 을(를) 찾을 수 없습니다 (이미 종료되었을 수 있음). lid-awake lease list 로 확인하세요.\n",
		ErrLeaseStopForbiddenFmt:   "권한 부족: 리스 %s 은(는) 현재 사용자 소유가 아닙니다. 강제 중지하려면 관리자 권한으로 실행하세요: sudo lid-awake lease stop %s\n",
		ErrLeaseStopFailedFmt:      "유지 리스 중지 실패: %v\n",
		MsgLeaseStoppedExitedFmt:   "유지 리스 %s 을(를) 중지했습니다 (프로세스 %d 에 %s 전송 완료, 프로세스 종료됨).\n",
		MsgLeaseStoppedExitingFmt:  "유지 리스 %s 을(를) 중지했습니다 (프로세스 %d 에 %s 전송 완료, 종료 진행 중).\n",
		MsgLeaseStoppedAlreadyFmt:  "유지 리스 %s 을(를) 중지했습니다 (대상 프로세스 %d 이미 종료됨, 리스 해제됨).\n",
		MsgLeaseStopStillAwake:     "다른 활성 정책 또는 리스가 남아 있어 덮개 잠자기 방지가 계속 유지됩니다.",
		MsgLeaseStopRestoredSleep:  "남은 활성 정책이나 리스가 없어 기본 덮개 잠자기로 복원했습니다.",

		ErrRunMissingOn:           "인수 오류: --on 값이 누락되었습니다 (허용값: ac | battery).",
		ErrRunInvalidOnFmt:        "인수 오류: --on 은 ac 또는 battery 만 허용됩니다 (입력: %q).",
		ErrRunInvalidDisplaySleep: "인수 오류: display-sleep 은 %d..%d 범위의 정수(분, 0 = 끄기 제어 안 함)여야 합니다. 예: lid-awake run --display-sleep 0 -- <cmd>",
		ErrRunInvalidLock:         "인수 오류: lock-on-lid-close 는 on 또는 off 만 허용됩니다. 예: lid-awake run --lock-on-lid-close off -- <cmd>",
		ErrRunNoFor:               "인수 오류: run 은 --for 를 지원하지 않습니다. 시간 제한 유지는 다음을 사용하세요: lid-awake enable --for <duration>",
		ErrRunNoMinBattery:        "인수 오류: run 은 --min-battery 를 지원하지 않습니다 (저배터리 보호는 전역 적용). 다음을 사용하세요: lid-awake config set min-battery <pct>",
		ErrRunNoThermalGuardrail:  "인수 오류: run 은 --thermal-guardrail 을 지원하지 않습니다 (온도 가드레일은 전역 적용). 다음을 사용하세요: lid-awake config set thermal-guardrail <on|off>",
		ErrRunNoDuration:          "인수 오류: --duration 은 지원하지 않습니다. 시간 제한 유지는 다음을 사용하세요: lid-awake enable --for <duration>",
		ErrRunNoOnBatteryAlias:    "인수 오류: 지원하지 않는 플래그입니다. --on battery 를 사용하세요.",
		ErrRunUnsupportedArgFmt:   "인수 오류: run 은 %q 을(를) 지원하지 않습니다. lid-awake run --help 를 확인하세요.",
		ErrRunMissingDashDash:     "인수 오류: run 은 실행할 명령 앞에 -- 가 필요합니다 (예: lid-awake run -- <cmd> [args...]).",
		ErrRunMissingCmd:          "인수 오류: 실행할 명령이 누락되었습니다. 사용법: lid-awake run [--detach] [--on ac|battery] [--display-sleep <0..180>] [--lock-on-lid-close <on|off>] -- <cmd> [args...]",
		ErrRunAcquireLeasePrefix:  "유지 리스 획득 실패",
		ErrRunStartCmdFmt:         "명령 실행 실패 (%s): %v\n",
		ErrRunConnectDaemonPrefix: "백그라운드 서비스 연결 실패",
		ErrRunLocateExeFmt:        "lid-awake 실행 파일 경로를 확인할 수 없습니다: %v\n",
		ErrRunResolveLogDirFmt:    "로그 디렉터리를 확인할 수 없습니다: %v\n",
		ErrRunCreatePipeFmt:       "시작 통신 파이프 생성 실패: %v\n",
		ErrRunOpenDevNullFmt:      "%s 열기 실패: %v\n",
		ErrRunStartStage1Fmt:      "백그라운드 분리 프로세스 시작 실패: %v\n",
		ErrRunNoHandshakeFmt:      "백그라운드 작업 시작 실패: 시작 확인을 받지 못했습니다 (%v)\n",
		ErrRunParseHandshakeFmt:   "백그라운드 시작 확인 파싱 실패: %v\n",
		ErrRunDetachFailedGeneric: "백그라운드 작업 시작 실패",
		MsgDetachStartedHeader:    "백그라운드에서 유지 작업을 시작했습니다\n",
		MsgDetachLeaseIDFmt:       "  lease_id:    %s\n",
		MsgDetachWrapperPIDFmt:    "  wrapper PID: %d\n",
		MsgDetachChildPIDFmt:      "  자식 PID:    %d\n",
		MsgDetachOverridesFmt:     "  정책 재정의: %s\n",
		MsgDetachLogPathFmt:       "  로그 경로:   %s\n",
		MsgDetachViewLeases:       "  리스 조회:   lid-awake lease list\n",
		MsgDetachViewStatus:       "  상태 조회:   lid-awake status\n",
		MsgDetachViewLogFmt:       "  로그 보기:   tail -f %s\n",
		MsgDetachStopTaskFmt:      "  작업 중지:   lid-awake lease stop %s\n",
		ErrDetachLocateExeFmt:     "실행 파일 경로 확인 실패: %v",
		ErrDetachOpenDevNullFmt:   "/dev/null 열기 실패: %v",
		ErrDetachStartWrapperFmt:  "백그라운드 wrapper 시작 실패: %v",
		ErrDetachAcquireLeaseFmt:  "유지 리스 획득 실패: %v",
		ErrDetachDaemonUnavailFmt: "백그라운드 서비스가 실행 중이 아닙니다 (%s 에 연결할 수 없음). 먼저 실행하세요: sudo lid-awake install",
		ErrDetachInvalidArgFmt:    "인수 오류: %s",
		ErrDetachCreateLogDirFmt:  "로그 디렉터리 %s 생성 실패: %v",
		ErrDetachCreateLogFileFmt: "로그 파일 %s 생성 실패: %v",
		ErrDetachCreateLogPipeFmt: "로그 파이프 생성 실패: %v",
		WarnLeaseThermalLocked:    "경고: 유지 리스를 등록했지만 현재 온도 가드레일이 작동해 잠금 비활성화 상태(thermal)이므로 잠자기를 막지 않습니다. 기기가 식은 뒤 lid-awake enable 을 실행해 해제하세요.",
		WarnLeaseOnBattery:        "경고: 유지 리스를 등록했지만 현재 배터리 구동 중이며 'AC 전원 전용'(on-battery) 정책이라 일시적으로 잠자기를 막지 않습니다. AC 전원을 연결하면 자동 적용됩니다.",
		WarnLeaseLowBattery:       "경고: 유지 리스를 등록했지만 현재 배터리가 임계값 미만(low-battery)이라 일시적으로 잠자기를 막지 않습니다. 재개 임계값까지 충전되면 자동 적용됩니다.",

		ErrInstallUnsupportedArgFmt:   "인수 오류: install 은 %q 을(를) 지원하지 않습니다.\n",
		MsgInstallSuccessLine1Fmt:     "✓ 백그라운드 서비스를 설치하고 시작했습니다 (사용자: %s, 상태 파일: %s/.lid-awake/state.json).\n",
		MsgInstallSuccessLine2:        "기본 상태는 비활성화입니다 (enabled=false, display-sleep=1분, lock-on-lid-close=on). lid-awake enable 을 실행해 활성화하세요.",
		MsgInstallSuccessEnabledLine2: "기존 영구 잠자기 방지 정책을 유지했습니다. 현재 활성화 상태입니다 (enabled=true). lid-awake enable 을 다시 실행할 필요가 없습니다.",
		MsgInstallSkippedEnv:          "백그라운드 서비스 확인을 건너뛰었습니다 (건너뛰기 환경 변수가 설정되어 있습니다).",
		MsgInstallAlreadyRunning:      "백그라운드 서비스가 이미 실행 중이므로 재로드를 건너뛰었습니다.",
		MsgInstallAdvVersionLagFmt:    "안내: 실행 중인 백그라운드 서비스 버전(%s)이 현재 CLI(%s)보다 오래되었습니다. 새 바이너리를 /Library/Application Support/lid-awake/lid-awake 에 배포하고 재시작하려면 다음을 실행하세요: sudo lid-awake install\n",
		MsgInstallAdvPlistMissing:     "안내: 백그라운드 서비스는 실행 중이지만 /Library/LaunchDaemons/com.lid-awake.daemon.plist 가 없습니다. 복구하려면 다음을 실행하세요: sudo lid-awake install",
		MsgInstallAdvPlistLegacyPath:  "안내: LaunchDaemon plist 가 이전 경로(/Library/Application Support/lid-awake/lid-awake 외)를 가리킵니다. 마이그레이션하려면 다음을 실행하세요: sudo lid-awake install",
		MsgInstallAdvProbeConflict:    "안내: launchd 와 백그라운드 서비스 socket 상태가 일치하지 않습니다. 복구가 필요하면 다음을 실행하세요: sudo lid-awake install",
		WarnInstallUnknownDegradedFmt: "경고: 백그라운드 서비스 상태를 확인할 수 없어(%s) 오덮어쓰기를 방지하기 위해 건너뛰었습니다 (brew 를 중단하지 않음). 필요 시 수동으로 실행하세요: sudo lid-awake install\n",
		MsgInstallFromBrewNeedsSudo:      "안내: 백그라운드 서비스가 아직 등록되지 않았습니다. 터미널에서 sudo lid-awake install 을 실행해 일회성 설치를 완료하세요 (brew 를 중단하지 않음).",
		MsgInstallFromBrewInstalled:      "✓ 백그라운드 서비스를 설치하고 시작했습니다.",
		WarnInstallFromBrewDisplayNotice: "경고: 설치 전 displaysleep 원래 값을 완전히 기록하지 못했지만 설치를 계속했습니다. 제거 시 필요에 따라 수동으로 조정하세요.",
		WarnInstallFromBrewUnsupported:   "경고: 백그라운드 서비스는 Apple Silicon macOS(darwin/arm64)만 지원하므로 건너뛰었습니다 (brew 를 중단하지 않음).",
		WarnInstallFromBrewFailed:        "경고: 백그라운드 서비스 자동 설치를 완료하지 못해 건너뛰었습니다 (brew 를 중단하지 않음). 수동으로 sudo lid-awake install 을 실행하세요.",
		ErrUninstallUnsupportedArgFmt: "인수 오류: uninstall 은 %q 을(를) 지원하지 않습니다.\n",
		MsgUninstallRestored:          "제거 완료: 기본 덮개 잠자기 및 원래 displaysleep 을 복원하고 백그라운드 서비스와 상태 파일을 삭제했습니다.",
		MsgUninstallSkipped:           "제거 완료: 기본 덮개 잠자기를 복원했으며 displaysleep 스냅샷이 없어 건너뛰었습니다. 백그라운드 서비스와 상태 파일을 삭제했습니다.",
		WarnUninstallNoSnapshot:       "경고: 설치 전 displaysleep 스냅샷을 찾지 못해 디스플레이 잠자기 설정을 변경하지 않았습니다. 필요 시 pmset 으로 수동 조정하세요.",
		ErrVersionUnsupportedArgFmt:   "인수 오류: version 은 %q 을(를) 지원하지 않습니다.\n",
		ErrResetUnavailable:           "reset 은 아직 지원되지 않습니다 (v2 제공 예정). 잠자기 방지를 끄려면 lid-awake disable 을 사용하세요.",
		ErrLockScreenExtraArgs:        "인수 오류: __lock-screen 은 외부 인수를 받지 않습니다.",
		ErrLockScreenFailedFmt:        "화면 잠금 실패: %v\n",
		ErrDaemonMissingSocket:        "인수 오류: --socket 경로가 누락되었습니다",
		ErrDaemonMissingBootstrap:     "인수 오류: --bootstrap 경로가 누락되었습니다",
		ErrDaemonMissingStatePath:     "인수 오류: --state-path 경로가 누락되었습니다",
		ErrDaemonUnsupportedArgFmt:    "인수 오류: daemon 은 %q 을(를) 지원하지 않습니다\n",

		ErrUpgradeUnsupportedArgFmt:   "인수 오류: upgrade 는 %q 을(를) 지원하지 않습니다. 사용법: lid-awake upgrade [tag]\n",
		ErrUpgradeTooManyArgs:         "인수 오류: upgrade 는 최대 하나의 버전 태그만 받습니다. 사용법: lid-awake upgrade [tag]",
		ErrUpgradeInvalidTagFmt:       "인수 오류: %v\n",
		MsgUpgradeAlreadyTargetFmt:    "이미 대상 버전 %s 입니다. 다시 다운로드할 필요가 없습니다.\n",
		MsgUpgradeAlreadyLatestFmt:    "이미 최신 버전(%s)입니다. 업데이트가 필요하지 않습니다.\n",
		MsgUpgradeAheadOfLatestFmt:    "현재 버전(%s)이 최신 Release(%s)보다 높으므로 다운그레이드를 건너뜁니다. 해당 버전으로 전환하려면 다음을 실행하세요: lid-awake upgrade %s\n",
		UpgradeActionUpgrade:          "업그레이드",
		UpgradeActionDowngrade:        "다운그레이드",
		WarnUpgradeDowngrade:          "다운그레이드를 진행합니다 (이전 버전을 설치합니다). 복구하려면 upgrade <tag> 를 사용하세요.",
		MsgUpgradeDoneFmt:             "✓ %s 완료: %s -> %s\n",
		MsgUpgradeBinaryPathFmt:       "바이너리 경로: %s\n",
		MsgUpgradeSHA256OKFmt:         "SHA256 검증: 통과 (%s)\n",
		MsgUpgradeBackupFmt:           "이전 버전 백업: %s (롤백: mv %s %s)\n",
		MsgUpgradeConfigPreserved:     "사용자 설정 유지: ~/.lid-awake 설정 및 상태는 수정되지 않았습니다.",
		WarnUpgradeDaemonRunning:      "백그라운드 서비스가 배포된 이전 바이너리로 실행 중입니다. 업그레이드 후 필요 시 sudo lid-awake install 을 실행하세요.",
		MsgUpgradeDaemonNoticeLine1:   "참고: 백그라운드 서비스가 아직 /Library/Application Support/lid-awake/lid-awake 의 이전 바이너리로 실행 중입니다. 업그레이드는 원자적 교체만 수행하며 install 이나 재시작을 자동 실행하지 않습니다.",
		MsgUpgradeDaemonNoticeLine2:   "새 바이너리를 root 관리 경로에 배포하고 서비스를 재시작하려면 다음을 실행하세요:",
		MsgUpgradeDaemonAltInstall:    "  참고: launchctl kickstart 만으로는 배포된 백그라운드 서비스 바이너리가 교체되지 않습니다. 재설치해도 ~/.lid-awake 설정과 상태는 유지됩니다.",
		WarnUpgradeGatekeeper:         "GitHub Release 바이너리는 현재 ad-hoc 서명(미공증) 상태입니다. 최초 실행 시 macOS Gatekeeper에 차단될 수 있습니다.",
		MsgUpgradeGatekeeperHint:      "서명 안내: 최초 실행 시 macOS Gatekeeper에 차단되면 Finder에서 우클릭해 열거나 다음을 실행하세요:",
		ErrUpgradeFailedFmt:           "업그레이드 실패: %v\n",
		ErrUpgradeInvalidTagDetailFmt: "인수 오류: %s. 사용법: lid-awake upgrade [tag]\n",
		ErrUpgradeUnsupportedPlatFmt:  "지원하지 않는 플랫폼: %s\n",
		ErrUpgradeHomebrewFmt:         "Homebrew로 설치된 lid-awake 가 감지되었습니다 (%s). brew upgrade lid-awake 로 업그레이드하세요.\n",
		ErrUpgradePermissionFmt:       "권한 부족: %s 에 쓸 수 없습니다. 관리자 권한으로 실행하세요: sudo lid-awake upgrade%s\n",
		ErrUpgradeNetworkFmt:          "GitHub Release 조회 또는 다운로드 실패 (%s). 네트워크 연결을 확인한 뒤 다시 시도하세요.\n",
		ErrUpgradeNotFoundFmt:         "%s. 버전 태그를 확인하거나 https://github.com/fimreal/lid-awake/releases 를 확인하세요.\n",
		ErrUpgradeRateLimitFmt:        "%s. 잠시 후 다시 시도하거나 GITHUB_TOKEN 환경 변수를 설정하세요.\n",
		ErrUpgradeAPIFmt:              "GitHub Release 조회 실패 (%s). 잠시 후 다시 시도하거나 https://github.com/fimreal/lid-awake/releases 를 확인하세요.\n",
		ErrUpgradeNoAssetFmt:          "Release %s 에 아티팩트 %s 또는 SHA256SUMS 가 없습니다. https://github.com/fimreal/lid-awake/releases 를 확인하세요.\n",
		ErrUpgradeChecksumFmt:         "체크섬 검증 실패: %s (교체를 중단해 현재 바이너리는 변경되지 않았습니다). 다시 시도하거나 Release 페이지에서 수동 확인하세요.\n",
		ErrUpgradeExtractFmt:          "아카이브 압축 해제 실패: %s (교체를 중단해 현재 바이너리는 변경되지 않았습니다).\n",

		ErrCompletionUnknownShellFmt:   "인수 오류: 지원하지 않는 셸 %q 입니다 (지원: bash, zsh, fish; 소문자만 허용). 예: lid-awake completion zsh\n",
		ErrCompletionUnsupportedArgFmt: "인수 오류: completion 은 %q 를 지원하지 않습니다. 사용법: lid-awake completion <bash|zsh|fish> (예: lid-awake completion zsh)\n",
		ErrCompletionTooManyArgs:       "인수 오류: completion 은 하나의 셸 인수만 받습니다 (bash, zsh, fish). 예: lid-awake completion zsh",
		ErrCompletionWriteFailedFmt:    "자동 완성 스크립트 출력 실패: %v\n",
	},
}
