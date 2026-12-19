# Changelog

所有值得注意的改动都记录在这里。格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [SemVer](https://semver.org/lang/zh-CN/)。

## [Unreleased]

## [0.1.3] - 2026-12-19

### Fixed

- `core install` 在 `/tmp` 与家目录跨分区时会退化为复制，导致内核文件丢掉可执行位（0644），安装后报"无法执行"。现在落盘后统一补 `chmod 0755`

## [0.1.2] - 2026-12-19

### Fixed

- `core install` 完全依赖 GitHub API，遇到匿名限流（403）直接失败。现在会退化为读取 `releases/latest` 的 302 跳转取版本号，再按 mihomo 的产物命名规则直接拼下载地址，不再需要 API

## [0.1.1] - 2026-12-19

### Fixed

- 版本信息注入失效：`cmd/bray/main.go` 里重复定义的 `version/commit/buildDate` 覆盖了 ldflags 注入值，`bray version` 一直显示 `commit none / built unknown`
- arm 产物命名为 `armv6`，与 `install.sh` 期望的 `armv7` 不一致；构建固定 `GOARM=7`
- `install.sh` 查询 latest 时依赖 GitHub API，匿名访问被限流（403）就整条安装失败；改为先读 `releases/latest` 的 302 跳转，再回落 API

## [0.1.0] - 2026-12-19

首个可用版本。

### Added

- 分享链接导入：vless（tcp/ws/grpc/h2，TLS/REALITY）、vmess、ss（含 SIP003 插件）、ssr、trojan、socks5
- 节点管理：`import` / `ls` / `use` / `show` / `export` / `rename` / `rm` / `ping`
- 订阅：`sub add` / `sub update` / `sub ls` / `sub rm`，支持整段 base64 订阅，更新时自动清理下架节点
- 三种模式：普通代理（`proxy`）、系统代理（`system`，GNOME/KDE/environment.d）、全局代理（`global`，TUN）
- `bray <命令>` 透传：通过 `syscall.Exec` 注入代理环境变量
- 内核管理：`core install/update/path/version`，从 GitHub Release 自动匹配架构下载，支持加速镜像
- 热切换节点（mihomo RESTful API）、并发测速并缓存延迟
- `status` / `doctor` / `log` / `config` / `service`（systemd）/ `completions`
- `sudo` 场景自动复用原用户配置目录，并修正文件属主
- CI（gofmt / vet / test / 交叉编译）与 GoReleaser 发布流水线
