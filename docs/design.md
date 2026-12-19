# Bray 设计说明

本文记录 Bray 的内部结构、关键取舍和已知限制，方便二次开发或排查问题。

---

## 1. 目标与非目标

**目标**

1. 在无图形界面的 Linux（服务器、容器、SSH 会话）上，用几条命令管理代理节点；
2. 与 3x-ui / x-ui / xray 面板、机场订阅的分享链接直接互通；
3. 提供「按需代理 / 系统代理 / 全局代理」三档，覆盖从临时下载到整机接管的需求；
4. 单二进制、静态编译、零运行时依赖（内核单独下载）。

**非目标**

- 不实现任何代理协议（不碰 TLS、REALITY、AEAD、混淆）；
- 不做图形界面、不做托盘、不做系统级守护进程之外的服务；
- 不做规则分流编排（域名/IP 规则、策略组嵌套），v1 只做「全部走一个出口 + 内网直连」。

---

## 2. 进程模型

```
bray (CLI, 短生命周期)
  │
  ├─ 读/写 ~/.config/bray/profiles.yaml
  ├─ 渲染 ~/.local/state/bray/mihomo/config.yaml
  ├─ fork+exec mihomo （setsid，脱离终端）
  │     └─ 监听 mixed-port + external-controller
  └─ 写 state.json 后退出
```

- **内核是独立进程**：Bray 命令执行完就退出，内核继续在后台跑。用 `setsid` 创建新会话，关掉 SSH 也不会被 SIGHUP 带走。
- **状态在文件里**：`state.json` 记录 pid、端口、API 密钥。CLI 每次执行都从文件读状态，因此不依赖任何常驻的 Bray 进程。
- **前台模式**：`bray on -f` 直接 `exec` 内核并继承 stdio，给 systemd 的 `Type=simple` 用。
- **停止**：`SIGTERM` → 最多等 5 秒 → `SIGKILL`。判断存活用 `kill(pid, 0)`，`EPERM` 也算存活（非 root 停止 root 进程时能给出正确提示）。

---

## 3. 数据模型

`internal/model.Profile` 是所有协议的超集，字段按协议取子集使用：

| 字段 | 用于 |
| --- | --- |
| `Type` | vless / vmess / ss / ssr / trojan / socks / http |
| `Server` `Port` | 全部 |
| `UUID` `Flow` | vless / vmess |
| `Password` | ss / ssr / trojan / socks / http |
| `Username` | socks / http |
| `Cipher` `AlterID` | ss / ssr / vmess |
| `SSRObfs` `SSRProtocol` `SSRObfsParam` `SSRProtocolParam` | ssr |
| `Plugin` | shadowsocks SIP003 插件 |
| `Transport{Network,Path,Host,ServiceName,HeaderType}` | vless / vmess / trojan |
| `TLS{Enabled,ServerName,Insecure,ALPN,Fingerprint,Reality}` | vless / vmess / trojan / http |
| `Source` | 来源（订阅名 / 文件名 / 手动） |
| `Delay` `DelayAt` | 测速缓存 |

### 节点 ID

```
ID = sha256(type|server|port|uuid|password|username|cipher|network)[:8]
```

- **不含名称**：重命名不会改变 ID；
- **不含来源**：同一节点从两个订阅导入会被识别为同一个；
- **包含凭据**：面板重置密码后会生成新节点，旧节点留在列表里可以手动删。

副作用是 ID 会随密码变化，因此 ID 只适合做「同一性判断」，不适合做外部引用。

---

## 4. 链接解析

入口：`internal/link.Parse`，按 scheme 分发。

设计原则是**宽进严出**：

- 宽进：同一协议的不同方言都接受。例如 ss 支持 `ss://base64(method:pass)@host:port`、`ss://base64(method:pass@host:port)`、以及明文 userinfo；base64 同时兼容 std / raw / url-safe / 缺 padding。
- 严出：解析后统一 `finalize`，校验 host/port、补默认值（network=tcp、fingerprint=chrome、UDP=true），再生成 ID。

各协议的坑：

| 协议 | 处理 |
| --- | --- |
| ss | 密码可能含 `:`，按第一个 `:` 切分 method；`plugin` 参数需要 URL 解码 |
| ssr | 密码、备注、obfsparam、protoparam 都是 base64url；IPv6 地址会被 `:` 切碎，需要从右侧回并 5 段 |
| vmess | JSON 里的 port/aid 可能是字符串也可能是数字；`ps` 才是节点名 |
| trojan | `type=ws` 时 path/host 决定握手；trojan 默认就是 TLS |
| vless | `security=reality` 需要 `pbk`，`sid` 可为空；`flow` 只在 tcp 下有效 |

不支持的传输会**明确报错**而不是静默降级：`xhttp`/`splithttp`/`kcp` 在 mihomo 里没有对应实现，导入时直接提示「请改用 tcp/ws/grpc/h2」。

---

## 5. 配置渲染

`internal/engine.Build` 把 `profiles.yaml` 渲染成 mihomo 配置：

```yaml
mixed-port: 7890
bind-address: 127.0.0.1
allow-lan: false
external-controller: 127.0.0.1:9097
secret: <每次启动随机生成>
proxies: [全部节点]
proxy-groups:
  - name: BRAY
    type: select
    proxies: [当前节点, 其余节点...]
rules:
  - IP-CIDR,127.0.0.0/8,DIRECT,no-resolve
  - IP-CIDR,10.0.0.0/8,DIRECT,no-resolve
  - IP-CIDR,172.16.0.0/12,DIRECT,no-resolve
  - IP-CIDR,192.168.0.0/16,DIRECT,no-resolve
  - IP-CIDR,169.254.0.0/16,DIRECT,no-resolve
  - MATCH,BRAY
```

关键决定：

1. **全量节点写进配置**。好处是 `bray use` 只需调 API 切换 select 组，不用重启内核；`bray ping` 也能直接对任意节点发起测速。代价是配置文件里包含所有节点信息（本来就是本地文件，0600）。
2. **当前节点排第一位**。策略组默认选中第一项，所以内核重启/崩溃恢复后出口仍然是上次的节点，不依赖持久化缓存文件（`store-selected: false`）。
3. **内网直连规则**写在 `MATCH` 之前，避免全局模式下把 SSH、内网服务、容器网络绕出去。
4. **不使用 `mode: global`**（Clash 的全局模式），而是 `mode: rule` + `MATCH,BRAY`。语义等价，且以后加分流规则不需要改结构。

全局模式额外加：

```yaml
dns:
  enable: true
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  default-nameserver: [223.5.5.5, 1.1.1.1]
  nameserver: [https://223.5.5.5/dns-query, https://1.1.1.1/dns-query, tls://8.8.8.8:853]
tun:
  enable: true
  stack: gvisor
  device: bray0
  auto-route: true
  auto-detect-interface: true
  strict-route: true
  dns-hijack: [any:53, tcp://any:53]
```

`stack: gvisor` 是兼容性最好的选择（不依赖内核 TUN 实现细节）；`auto-detect-interface` 让内核自己找默认路由网卡，VPS 上多网卡也不容易配错。

---

## 6. 三种模式

### 6.1 proxy（普通代理）

- 内核只开 `mixed-port`（HTTP + SOCKS5 同端口）；
- 不写任何系统设置；
- `bray run cmd` 通过 `syscall.Exec` 替换当前进程，注入：

```
http_proxy=http://127.0.0.1:7890
https_proxy=http://127.0.0.1:7890
all_proxy=socks5h://127.0.0.1:7890     # 注意是 socks5h，DNS 也走代理
no_proxy=localhost,127.0.0.1,::1,10/8,172.16/12,192.168/16
```

用 `exec` 而不是 `fork` 的原因：信号、退出码、stdin/stdout 全部原样传递，`bray vim`、`bray ssh` 这类交互式程序行为和直接运行一致。

### 6.2 system（系统代理）

在 proxy 的基础上：

1. **GNOME 系**（含 Unity/Cinnamon/Budgie/Pop）：`gsettings set org.gnome.system.proxy ...`，写入 http/https/socks 的 host 和 port；
2. **KDE**：`kwriteconfig6/5 --file kioslaverc --group "Proxy Settings"`，写 `ProxyType=1` 和三个代理地址；
3. **会话环境**：写 `~/.config/environment.d/95-bray.conf`，systemd 用户会话和新登录的 shell 会读到。

写入前会把旧值备份到 `sysproxy.json`，`bray off` 时逐项还原并删除文件。没有识别到桌面环境时只写 environment.d，并在 `bray doctor` 里提示。

局限：已经打开的终端不会重新读环境变量，需要新开终端或 `eval "$(bray env)"`。

### 6.3 global（全局代理）

- 需要 root（TUN 需要 `CAP_NET_ADMIN`）；
- `sudo` 执行时通过 `SUDO_USER` 解析出原用户的家目录，读写同一份 `profiles.yaml`、`state.json`，新建文件后 `chown` 回原用户；
- 内核以 root 身份启动，TUN 设备 `bray0`，`auto-route` 修改默认路由，`strict-route` 防止流量绕回物理网卡；
- DNS 用 fake-ip + `dns-hijack any:53`，避免 UDP 53 直接漏出去。

停止全局模式必须用 `sudo bray off`（否则 `kill` 会 `EPERM`），CLI 会给出提示。

---

## 7. 运行时状态与恢复

`state.json`：

```json
{
  "mode": "system",
  "pid": 12345,
  "port": 7890,
  "controller_port": 9097,
  "secret": "…",
  "current_id": "ab12cd34",
  "core_version": "mihomo v1.19.x",
  "started_at": "2026-12-19T10:00:00+03:00"
}
```

恢复逻辑：

- `bray on` 先检查 state 里的 pid 是否存活；存活则拒绝重复启动；
- 启动后轮询 `external-controller` 端口，最多 20 秒；失败时读取内核日志尾部附在错误信息里，并杀掉半启动的进程；
- pid 已死但 state 还在（异常断电、`kill -9`）→ 视为未运行，下次 `bray on` 覆盖写；
- `bray off` 不管 pid 是否存活都会清理 state 和系统代理备份，保证「一定能回到干净状态」。

---

## 8. 测速

调用 mihomo 的 `GET /proxies/{name}/delay?url=…&timeout=…`：

- 内核会真实地通过该节点发起一次 HTTP 请求，测的是端到端可用性，不是 TCP 握手；
- 并发 6 个，避免把低配 VPS 打满；
- 结果写回 `profile.Delay/DelayAt`，`bray ls` 直接显示。

没有自己实现测速的原因：内核已经维护了连接池、TLS 会话和 DNS 缓存，自己再dial 一遍既慢又不准。

---

## 9. 内核下载

`bray core install`：

1. `GET https://api.github.com/repos/MetaCubeX/mihomo/releases/latest`（或指定 tag）；
2. 在 assets 里筛 `linux-<arch>` + `.gz`/`.zip`，优先选择不带 `compatible`/`-v2`/`-v3`/`go1xx` 的构建；
3. 支持 `github-mirror` 前缀（例如 `https://ghfast.top`）拼在下载地址前；
4. 下载到临时文件 → 解压 → 校验大于 1MB → `chmod 0755` → 原子 rename 到 `~/.local/share/bray/bin/mihomo`；
5. 执行 `mihomo -v` 验证能跑（架构不匹配会在这里暴露）。

GitHub API 限流时给出明确提示，并支持 `bray config set core-path` 指向系统已有的内核。

---

## 10. 安全

- `profiles.yaml`、`state.json`、`config.yaml`、日志全部 `0600`，目录 `0700`；
- `external-controller` 只绑定 `127.0.0.1`，每次启动生成 32 位随机 secret，通过 `Authorization: Bearer` 访问；
- 不做任何遥测、不联网上报；唯一的外部请求是订阅 URL 和内核下载；
- 明文存储密码是刻意的取舍：这是本机代理管理工具，和 v2rayN 的 `guiNConfig.json` 一样。介意的话请依赖磁盘加密。

---

## 11. 已知限制

1. **不支持 xhttp/splithttp/kcp**：mihomo 没有对应传输，属上游限制；
2. **不支持 hysteria2/tuic**：链接解析未实现（mihomo 内核本身支持，补解析即可）；
3. **系统代理只覆盖 GNOME/KDE**：XFCE、i3、sway 等依赖 environment.d 或手动 `bray env`；
4. **全局模式依赖 TUN**：OpenVZ/LXC 未开 `/dev/net/tun` 的机器用不了，只能 proxy/system；
5. **不做规则分流**：所有流量走同一个出口；
6. **不支持多跳代理链**。

---

## 12. 扩展点

**新增协议**（以 hysteria2 为例）：

1. `internal/link` 增加 `parseHysteria2`、`Encode` 分支；
2. `internal/model` 增加所需字段；
3. `internal/engine/outbound` 增加 mihomo `type: hysteria2` 的结构体；
4. 补一条解析测试和一条渲染测试。

**换内核**（sing-box / Xray）：实现 `engine.Build` 的另一个渲染器即可，其余命令（节点管理、模式、状态）与内核无关。

**新增模式**（例如 tproxy）：在 `config.Mode*` 增加常量，`engine.Build` 里根据模式决定是否启用 `tproxy-port`，并在 `start` 里处理权限与防火墙规则。
