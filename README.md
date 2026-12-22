# lid-awake

让 Apple Silicon MacBook 盒盖合上时保持运行、不进入睡眠（clamshell mode）的 Go CLI 工具。

功能与架构规格见 [docs/spec.md](docs/spec.md)。

## 构建

```bash
make build
# 或
go install ./cmd/lid-awake
```

## 安装与日常使用

```bash
# 一次性安装并启动 root LaunchDaemon（默认处于关闭状态 enabled=false）
sudo ./bin/lid-awake install

# 开启持久合盖防睡（默认仅接电源生效，一直生效直到 disable）
lid-awake enable
lid-awake enable --on battery
lid-awake enable --for 2h

# 关闭持久策略
lid-awake disable

# 配置低电量保护阈值（5..95，默认 20%，恢复阈值自动 +5%）
lid-awake config get
lid-awake config set min-battery 25

# 临时保活执行命令（不影响已 enable 的持久策略）
lid-awake run -- make -j8
lid-awake run --detach -- rsync -av ./data remote:/backup

# 查看状态
lid-awake status
lid-awake status --json

# 从 GitHub Release 自更新（或升/降到指定版本）
lid-awake upgrade
lid-awake upgrade v0.2.0

# 卸载（强制先恢复 pmset -a disablesleep 0）
sudo lid-awake uninstall
```

## 测试

```bash
# 纯 Go 单元测试（Linux CI / macOS 均可运行）
go test -race ./...

# macOS 集成测试（LOCAL_PEERCRED、前台 SIGHUP、--detach 生命周期）
go test -v -tags=integration ./...
```

## License

本项目采用 [MITNC-1.0](LICENSE)（`MIT + NO CLAUDE`）协议发布；非 OSI 开源协议，除 Anthropic 及其关联方外可自由使用、修改、分发、商用。
