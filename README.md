# Bray

> 把 v2rayN 的「导入链接 → 选节点 → 开代理」搬到 Linux 终端里，一条命令搞定。

**Bray** 是一个用 Go 写的轻量级 Linux 代理命令行管理器。它把 `vless+reality`、`vmess`、`ss`、`ssr`、`trojan`、`socks` 这些分享链接变成可管理的节点，驱动 [mihomo（Clash.Meta）](https://github.com/MetaCubeX/mihomo) 内核跑代理，并提供 **普通代理 / 系统代理 / 全局代理** 三种模式。

没有 GUI，没有 Electron，没有托盘图标 —— 只有一个可执行文件、一份 YAML 配置和一堆顺手的子命令。

```bash
bray import "vless://uuid@hk.example.com:443?security=reality&pbk=...#HK-01"
bray on
bray curl -I https://www.google.com     # 这一条就走代理
```

---

## 目录

- [为什么需要 Bray](#为什么需要-bray)
- [特性](#特性)
- [三种代理模式](#三种代理模式)
- [安装](#安装)
- [快速开始](#快速开始)
- [命令手册](#命令手册)
- [常见使用场景](#常见使用场景)
- [订阅管理](#订阅管理)
- [全局模式与开机自启](#全局模式与开机自启)
- [配置文件与目录](#配置文件与目录)
- [环境变量](#环境变量)
- [工作原理](#工作原理)
- [与其它工具对比](#与其它工具对比)
- [常见问题](#常见问题)
- [开发与构建](#开发与构建)
- [Roadmap](#roadmap)
- [License](#license)

---

## 为什么需要 Bray

在 Linux 上想用机场/自建节点，通常只有三条路：

1. **v2rayN / nekoray / Clash Verge** —— 都是 GUI，服务器、容器、SSH 环境里跑不起来；
2. **手写 Xray/sing-box 配置** —— 每次换节点都要改 JSON，`vless+reality` 参数一多就容易错；
3. **proxychains** —— 需要 `LD_PRELOAD` 注入，对静态链接程序无效，而且它自己不管理节点。

Bray 想解决的是中间那层：**节点管理 + 内核托管 + 模式切换**。协议解析、加密、TUN 这些脏活全部交给成熟内核，Bray 只做「让你少敲命令」的部分。

---

## 特性

- **一条链接导入**：直接粘贴 3x-ui / x-ui / xray 面板或机场复制的 `vless://`、`vmess://`、`ss://`、`ssr://`、`trojan://`、`socks5://` 链接
- **订阅**：`bray sub add <url>` 自动拉取并解析 base64 订阅，`bray sub update` 增量同步（下架节点自动清理）
- **三种模式**：普通代理（按需 `bray run`）、系统代理（写入 GNOME/KDE + 会话环境变量）、全局代理（TUN 接管整机）
- **`bray <命令>` 透传**：`bray curl`、`bray wget`、`bray git clone`，不用记 `run`
- **热切换节点**：`bray use 3` 通过内核 API 立刻生效，不断流重启
- **测速**：`bray ping -a` 并发测试所有节点真实延迟，结果记录到节点列表
- **零配置起步**：首次运行自动生成配置目录；`bray core install` 自动下载对应架构的 mihomo
- **单文件部署**：`CGO_ENABLED=0` 静态编译，扔到任何 Linux 上就能跑（amd64 / arm64 / 386 / armv7）
- **sudo 友好**：`sudo bray on -m global` 会自动沿用原用户的配置目录，不会出现 root 一套、用户一套
- **可脚本化**：所有命令支持 `--json`，退出码规范，方便塞进 Ansible / CI / shell 脚本

---

## 三种代理模式

| 模式 | 命令 | 生效范围 | 是否需要 root | 典型场景 |
| --- | --- | --- | --- | --- |
| **普通代理** `proxy` | `bray on` | 只有显式使用 `bray run` / `bray <cmd>` / `eval "$(bray env)"` 的程序 | 否 | 服务器上偶尔下载个东西、跑个脚本 |
| **系统代理** `system` | `bray on -m system` | 桌面环境全局代理设置（GNOME/KDE）+ 新登录会话的环境变量 | 否 | 笔记本/工作站，浏览器和大部分 GUI 程序直接走代理 |
| **全局代理** `global` | `sudo bray on -m global` | 整机所有 TCP/UDP 流量（TUN 虚拟网卡 + 自动路由） | 是 | 需要让不读环境变量的程序也走代理、Docker、游戏加速 |

三种模式共用同一个内核和同一份节点列表，随时切换：

```bash
bray mode               # 看当前模式
bray mode system        # 改默认模式（运行中会自动重启内核）
bray on -m global       # 临时用全局模式启动
```

> **普通代理为什么不是「全局」**：它只在 `127.0.0.1:7890` 开一个 HTTP + SOCKS5 端口，不碰任何系统设置。这是最安全、最不容易把服务器网络搞挂的模式，也是默认模式。

---

## 安装

### 方式一：一键脚本

```bash
curl -fsSL https://raw.githubusercontent.com/DXHM/bray/main/install.sh | bash
```

指定安装目录或版本：

```bash
BRAY_PREFIX="$HOME/.local/bin" BRAY_VERSION=v0.1.0 \
  bash -c "$(curl -fsSL https://raw.githubusercontent.com/DXHM/bray/main/install.sh)"
```

### 方式二：下载 Release

```bash
# 以 amd64 为例，换成最新的版本号
curl -LO https://github.com/DXHM/bray/releases/latest/download/bray_0.1.0_linux_amd64.tar.gz
tar -xzf bray_0.1.0_linux_amd64.tar.gz
sudo install -m755 bray /usr/local/bin/bray
```

### 方式三：从源码编译

```bash
git clone https://github.com/DXHM/bray.git
cd bray
make build            # 产物在 bin/bray
sudo make install
```

### 安装代理内核

Bray 本身不含协议实现，第一次使用需要装一次 mihomo 内核（约 15 MB）：

```bash
bray core install
```

如果访问 GitHub 慢，可以先设置加速镜像（不设置也会自动按 ghfast.top → gh-proxy.com → ghproxy.net 依次回退重试）：

```bash
bray config set github-mirror https://ghfast.top/
bray core install
```

也可以直接用系统里已有的内核：

```bash
bray config set core-path /usr/bin/mihomo
# 或者
export BRAY_CORE=/usr/bin/mihomo
```

GitHub API 被 DNS 污染或限流时，可以换一个 API 反代地址再装：

```bash
export BRAY_GITHUB_API=https://你的-api-反代   # 例如 https://api.kkgithub.com
bray core install
```

最后自检一下：

```bash
bray doctor
```

---

## 快速开始

```bash
# 1. 导入节点（链接、文件、订阅都行）
bray import "vless://11111111-2222-3333-4444-555555555555@hk.example.com:443?encryption=none&security=reality&sni=www.microsoft.com&fp=chrome&pbk=PUBLIC_KEY&sid=1a2b&type=tcp&flow=xtls-rprx-vision#HK-Reality"

# 2. 看看有哪些节点
bray ls

# 3. 选一个
bray use 1
bray ping 1          # 测一下延迟

# 4. 启用代理（普通模式）
bray on

# 5. 通过代理运行任何命令
bray curl -I https://www.google.com
bray git clone https://github.com/MetaCubeX/mihomo.git
bray python3 script.py
```

想让自己当前这个 shell 里的所有命令都走代理：

```bash
eval "$(bray env)"
curl -I https://www.google.com     # 现在自动走代理
```

`bray off` 关闭代理，`bray status` 看状态。

---

## 命令手册

### 节点

| 命令 | 说明 |
| --- | --- |
| `bray import <链接\|文件\|订阅URL>` | 导入节点，支持一次导入多条；`-n 名称` 指定名称，`-s 来源` 打标签 |
| `bray ls` | 列出节点，`*` 为当前节点，含协议、传输、地址、延迟、来源 |
| `bray use <序号\|名称\|ID>` | 切换当前节点（运行中即时生效，不重启） |
| `bray show <序号>` | 查看节点全部参数和分享链接 |
| `bray export <序号>` | 输出分享链接，方便迁移到手机/其它客户端 |
| `bray rename <序号> <新名称>` | 重命名 |
| `bray rm <序号...>` / `bray rm --all` | 删除节点 |
| `bray ping [-a] [序号...]` | 通过内核真实测速，`-t 5000` 设超时 |

### 代理控制

| 命令 | 说明 |
| --- | --- |
| `bray on [-m proxy\|system\|global] [-f]` | 启动内核并启用代理；`-f` 前台运行（systemd 用） |
| `bray off` | 停止内核，还原系统代理设置 |
| `bray restart` | 重启内核（改端口、换内核后用） |
| `bray mode [proxy\|system\|global]` | 查看/设置默认模式 |
| `bray status [--json]` | 模式、进程、端口、当前节点、内核版本、运行时长 |

### 运行命令

| 命令 | 说明 |
| --- | --- |
| `bray run <命令> [参数...]` | 带代理环境变量执行命令 |
| `bray <命令> [参数...]` | 同上，省略 `run` |
| `bray env [--shell bash\|fish\|powershell]` | 输出 `export ...`，配合 `eval` 使用 |

### 订阅

| 命令 | 说明 |
| --- | --- |
| `bray sub add <url> [-n 名称]` | 添加订阅并导入节点 |
| `bray sub update [名称...]` | 更新订阅（默认全部），下架节点自动删除 |
| `bray sub ls` | 订阅列表 |
| `bray sub rm <名称>` | 删除订阅及其节点 |

### 系统

| 命令 | 说明 |
| --- | --- |
| `bray config` | 查看全部设置 |
| `bray config set <键> <值>` | 修改设置（见下表） |
| `bray core install\|update\|path\|version` | 内核管理 |
| `bray log [-f] [-n 100]` | 内核日志，`-f` 持续跟踪 |
| `bray doctor` | 环境自检：内核、端口、TUN、桌面环境、权限 |
| `bray service install\|remove\|status` | systemd 开机自启（全局模式） |
| `bray completions bash\|zsh\|fish` | 生成补全脚本 |
| `bray version` | 版本信息 |

### 设置项

| 键 | 默认值 | 说明 |
| --- | --- | --- |
| `port` | `7890` | 本地混合端口（HTTP + SOCKS5） |
| `controller-port` | `9097` | 内核 API 端口（只监听 127.0.0.1，带随机密钥） |
| `log-level` | `warning` | `silent` / `error` / `warning` / `info` / `debug` |
| `core-path` | 空 | 自定义 mihomo 路径 |
| `github-mirror` | 空 | 内核下载加速前缀，例如 `https://ghfast.top` |
| `test-url` | `http://www.gstatic.com/generate_204` | 测速目标 |

---

## 常见使用场景

### 下载 / 包管理

```bash
bray wget https://example.com/big.iso
bray curl -L -o node.tar.gz https://nodejs.org/dist/...
```

`apt`、`pip`、`npm` 这类工具会读 `http_proxy`，可以直接：

```bash
bray sudo apt update          # 注意：需要 sudo 时把 bray 放前面
eval "$(bray env)" && pip install -r requirements.txt
```

### Git / SSH

```bash
bray git clone https://github.com/xxx/yyy.git
bray git push
```

SSH 走代理需要 `ProxyCommand`，超出环境变量能做的范围，建议用全局模式：

```bash
sudo bray on -m global
ssh user@host        # 自动走 TUN
```

### Docker / 容器

容器有自己的网络命名空间，普通/系统模式对它无效。两种办法：

```bash
# 1) 让 docker 拉镜像走代理
bray sudo systemctl restart docker    # docker 守护进程需要读 http_proxy 环境

# 2) 更通用：全局模式，容器流量一起接管
sudo bray on -m global
```

### 临时给某个脚本用

```bash
bray bash deploy.sh
```

---

## 订阅管理

```bash
bray sub add "https://sub.example.com/api/v1/client/subscribe?token=xxx" -n 机场A
bray sub ls
bray sub update            # 更新全部订阅
bray sub update 机场A
```

导入后的节点 `Source` 字段就是订阅名，`bray ls` 里能看到来源，方便区分多个机场。

订阅内容支持：

- 每行一条分享链接
- 整个文件 base64 一次（大多数面板的默认格式）
- 多条链接挤在同一行

更新时会按「协议 + 服务器 + 端口 + 凭据」计算指纹：同一节点参数变了会原地更新，订阅里消失的节点会被删除，手工重命名过的节点名字不会被覆盖。

---

## 全局模式与开机自启

全局模式基于 mihomo 的 TUN，需要 root 和 `/dev/net/tun`：

```bash
sudo bray on -m global
bray status
sudo bray off
```

VPS / 容器里没有 TUN 会启动失败，`bray doctor` 会提前告诉你。

想让全局代理开机自启：

```bash
sudo bray service install
sudo systemctl enable --now bray
systemctl status bray
```

服务单元会带上 `BRAY_HOME=<你的家目录>`，所以 root 运行的服务和普通用户的 `bray ls` 用的是同一份配置。卸载：

```bash
sudo bray service remove
```

> 全局模式启动后，本机访问 `127.0.0.1` 和局域网段（10/8、172.16/12、192.168/16）会自动直连，不会把内网流量绕出去。

---

## 配置文件与目录

遵循 XDG 规范：

```
~/.config/bray/
└── profiles.yaml          # 节点、订阅、设置（0600，含密码）
~/.local/state/bray/
├── state.json             # 运行状态：pid、端口、API 密钥
├── sysproxy.json          # 系统代理备份（bray off 时还原）
├── bray.log
└── mihomo/
    ├── config.yaml         # 每次 bray on 自动生成，勿手改
    └── mihomo.log
~/.local/share/bray/bin/
└── mihomo                 # 自动下载的内核
```

`profiles.yaml` 就是纯文本，可以直接备份、同步、手改（改完 `bray restart`）。

---

## 环境变量

| 变量 | 作用 |
| --- | --- |
| `BRAY_HOME` | 覆盖家目录（容器、systemd、多用户场景） |
| `BRAY_CORE` | 指定 mihomo 可执行文件路径 |
| `BRAY_GITHUB_API` | 覆盖 GitHub API 基地址（装内核时的反代） |
| `NO_COLOR` / `BRAY_NO_COLOR` | 关闭彩色输出 |
| `BRAY_VERSION` / `BRAY_PREFIX` | 安装脚本使用 |

`bray run` 会给子进程注入：`http_proxy`、`https_proxy`、`all_proxy`（`socks5h://`，DNS 也走代理）、`no_proxy`，以及 `BRAY=1`、`BRAY_PROXY`。

---

## 工作原理

```
                  ┌──────────────────────────────┐
  bray import ──▶ │  解析分享链接 → profiles.yaml │
                  └──────────────┬───────────────┘
                                 │ bray on
                                 ▼
                  ┌──────────────────────────────┐
                  │ 生成 mihomo config.yaml       │
                  │  · proxies: 全部节点          │
                  │  · proxy-groups: BRAY(select) │
                  │  · rules: 内网直连 + MATCH    │
                  │  · tun: 仅 global 模式        │
                  └──────────────┬───────────────┘
                                 ▼
                  ┌──────────────────────────────┐
                  │ mihomo 内核（子进程，独立会话）│
                  │  · mixed-port 127.0.0.1:7890  │
                  │  · external-controller :9097  │
                  └───────┬──────────────┬───────┘
                          │              │
        bray run / env ───┘              └─── TUN（全局模式）
```

几个关键设计：

- **Bray 不实现任何加密协议**。vless+reality、ss、ssr 全部交给 mihomo，避免自己维护密码学代码，也天然支持面板的新参数。
- **节点全量下发，策略组承载选择**。所有节点一次性写进配置，`bray use` 只是调 `PUT /proxies/BRAY` 切换 select 组，所以切换不断流、不重启。
- **当前节点排在策略组第一位**。这样即使不用 API，内核重启后默认出口也是你上次选的节点。
- **普通/系统模式不碰路由表**，出问题最多是代理不生效，不会把 SSH 连接搞断；只有显式使用 `global` 才动 TUN 和自动路由。
- **内核独立会话运行**（`setsid`），退出终端、断开 SSH 都不会把代理带走。

更细的实现说明见 [`docs/design.md`](docs/design.md)。

---

## 与其它工具对比

| | Bray | v2rayN | nekoray | proxychains |
| --- | --- | --- | --- | --- |
| 形态 | CLI | Windows GUI | Qt GUI | CLI 注入器 |
| 运行环境 | Linux / 服务器 / 容器 | Windows | Linux/Windows 桌面 | Linux |
| 管理节点 | ✅ 导入/订阅/测速/切换 | ✅ | ✅ | ❌ 不管节点 |
| 内核 | mihomo | Xray/sing-box | Xray/sing-box | 无 |
| 全局代理 | ✅ TUN | ✅ | ✅ | ❌ |
| 按需代理 | ✅ `bray <cmd>` | ❌ | ❌ | ✅ |
| 依赖 | 一个二进制 | .NET + GUI | Qt | libproxychains |

Bray 和 proxychains 并不互斥：Bray 的 `-m proxy` 开出来的 `127.0.0.1:7890` 也可以写进 `proxychains.conf`，给那些不读环境变量的程序用。

---

## 常见问题

**Q：为什么 `sudo bray on -m global` 之后 `bray ls` 看不到节点？**
A：不会。Bray 检测到 `SUDO_USER` 会自动使用原用户的家目录，并且把新建文件 chown 回去。如果仍不对，显式传 `BRAY_HOME=/home/you`。

**Q：`bray on` 报端口被占用？**
A：`bray config set port 7891` 换一个，或 `ss -lntp | grep 7890` 看是谁占着。上一次异常退出可能留下内核进程，`pkill -f mihomo` 清理。

**Q：普通模式对某些程序不生效？**
A：只认环境变量的程序（curl、wget、git、pip、npm、apt…）可以；静态链接、Go 写的但自己处理代理的、GUI 程序通常不行。这类需求用 `global`，或者把它们塞进 proxychains。

**Q：支持 hysteria2 / tuic / xhttp 吗？**
A：目前不支持。hysteria2/tuic 的链接解析还没做；`xhttp`/`splithttp` 是 Xray 私有传输，mihomo 不支持，导入时会明确报错。计划在后续版本加 hysteria2。

**Q：会泄漏 DNS 吗？**
A：普通模式下 `all_proxy` 用的是 `socks5h://`，DNS 由代理端解析，不会本地泄漏；全局模式用 fake-ip + DNS 劫持，解析也走代理。系统代理模式下浏览器可能自行解析，介意的话用全局模式。

**Q：怎么彻底卸载？**
A：`bray off`，删掉 `~/.config/bray`、`~/.local/state/bray`、`~/.local/share/bray`，再删二进制即可。

**Q：和 v2rayN 的配置能互通吗？**
A：能。`bray import` 直接吃 v2rayN/nekoray 复制的分享链接；`bray export` 也能把节点导出成链接粘回 GUI 客户端。

---

## 开发与构建

```bash
make build     # 本地构建 → bin/bray
make test      # go test ./...
make vet       # go vet ./...
make cross     # 交叉编译 linux/amd64、linux/arm64、linux/386、linux/armv7
```

目录结构：

```
cmd/bray/           入口
internal/cli/       命令解析与终端输出
internal/config/    XDG 路径、节点库、运行状态
internal/link/      分享链接解析 / 生成
internal/engine/    mihomo 配置渲染、进程、API、内核下载
internal/sysproxy/  系统代理写入与还原（GNOME/KDE/environment.d）
```

发布：

```bash
git tag v0.1.0
git push origin v0.1.0      # 触发 GitHub Actions，GoReleaser 自动出包
```

---

## Roadmap

- [ ] hysteria2 / tuic 链接支持
- [ ] `bray top`：实时连接与流量面板（读 mihomo API）
- [ ] 代理链（前置代理 / 落地代理）
- [ ] 规则模式：按域名/IP 分流，而不是全部走代理
- [ ] macOS 系统代理支持（networksetup）
- [ ] 节点分组与快速切换（`bray use hk`）

---

## License

[MIT](LICENSE)

Bray 本身不包含任何代理协议实现，运行时调用的 [mihomo](https://github.com/MetaCubeX/mihomo) 内核以独立进程方式使用，遵循其 GPL-3.0 许可证。

> 请遵守你所在国家和地区的法律法规，仅将本工具用于合法的网络访问与学习研究。
