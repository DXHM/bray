# Changelog

所有值得注意的改动都记录在这里。格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [SemVer](https://semver.org/lang/zh-CN/)。

## [Unreleased]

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
