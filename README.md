# Mist

面向 Windows 的轻量代理客户端（Go + sing-box），用于**授权范围内的出口检测对照测试**：支持 Clash 订阅（VLESS / AnyTLS / Trojan）、Global / Rule / Direct 模式、TUN（IPv4 + IPv6、DNS 劫持、路由排除、DoH via node）、多配置方案、Stealth 指纹（默认 `chrome159` uTLS，订阅拉取同样伪装 Chrome 159 HTTP/2）、订阅分组（select / url-test / fallback / load-balance）、GEOSITE / GEOIP / 逻辑规则、节点暴露面审计、WebDAV 加密备份、深链导入、中英文界面、系统托盘与随桌面壁纸自适应的毛玻璃界面。**所有有网络副作用的功能默认关闭。**

> 仅用于自有实验网段 / 受控出口，对自有检测设备做识别能力验证。不要在未授权的网络使用。

## 快速开始（Windows 10/11 x64）

```powershell
# 1. 构建（需要 Go 1.27+，Windows）
.\build.cmd                  # 产物: .\mist.exe

# 2. 运行
.\mist.exe                   # 无控制台窗口，自动打开 Chrome/Edge app 窗口
.\mist.exe --no-open         # 后台启动，浏览器访问 UI（端口默认随机，见日志/配置）
```

- **TUN 模式**需要管理员权限，并把 [Wintun 0.14.1 amd64](https://www.wintun.net/builds/) 的 `wintun.dll` 放在 `mist.exe` 同目录（仓库不包含该 DLL）。
- UI 端口与混合代理端口在新安装时随机分配（20000–45000）；已有配置保持原端口。`--ui-port` / `--mixed-port` 可覆盖。
- 数据目录 `%APPDATA%\Mist`（可用 `--home <dir>` 或 `MIST_HOME` 指定）；`config.json` 与 `profiles/*.json` 使用 Windows DPAPI 密封，`ui.token` 为当次 UI 令牌（退出即删）。
- 退出请用 UI 的 **Quit** 或托盘 Exit（停止隧道并恢复系统代理）；进程异常退出后，下次启动会清理残留的本地代理设置。

## 测试

```powershell
.\test.cmd
# 等价于:
go vet -tags "with_utls with_clash_api" .
go test -tags "with_utls with_clash_api" -count=1 ./...
```

测试覆盖：配置/TUN 选项、指纹模板校验、订阅 URL 策略、旧版明文迁移删除、DPAPI 密封存储、WebDAV 加密备份与 HTTPS 限制、Script 沙箱、暴露面审计与本地 TLS 检查、headless 服务模式安全（UI token/CSP/Origin/Host/script 禁用）、订阅拉取（Chrome H2 首帧/头部顺序/连接复用、gzip/br/zstd/deflate、HTTP/HTTPS/SOCKS5 代理）。联网测试（`TestSubscriptionLiveNetwork`）默认跳过，设 `MIST_LIVE_TEST=1` 开启。

## 主要能力

- **默认本地静默**：无遥测、无更新检查、无后台流量；手动更新订阅、UI 路由规则/分组/策略、节点高级编辑、测速、系统代理（备份/恢复 WinINet 注册表）、托盘与退出清理。
- **TUN**：IPv4 `172.19.0.1/30` + 可选 IPv6 `fd7a:9c2b:4e11::1/126`、`auto_route` / `strict_route` / `stack` / `mtu`、默认排除私网/CGNAT/链路本地/组播、随机化并持久化的 TUN 接口名；DNS 劫持后经所选节点的 **DoH (1.1.1.1:443)** 解析。
- **Stealth**：全局/单节点 TLS 指纹（`chrome159` 默认，另有 `chrome120` / `firefox120` / `safari16` / `360` / `qq` 等）、TLS 分片、record 分片、ALPN 覆盖；忽略订阅方 `client-fingerprint`。订阅拉取与隧道节点均使用 chrome159 uTLS；订阅拉取复刻 Chrome 159 HTTP/2 帧序列与头部顺序并保持连接复用、支持 HTTP/HTTPS/SOCKS5 代理。
- **多配置 / 导入**：Profile 下拉管理、`mist://` 深链（可选注册）、剪贴板导入、节点高级参数编辑与改名、WebDAV（可选口令 AES-256-GCM 加密，非 loopback 强制 https）、多语言界面。
- **安全**：本地 API 令牌（URL fragment 交付）、Host/Origin 校验、CSP/COOP/CORP/Permissions-Policy、32 MiB 请求体上限、DPAPI 静态加密、订阅 URL 强制 https（loopback 例外）、服务模式禁止 Script 且从 `C:\ProgramData\<service>\` 保护目录（SYSTEM/Administrators ACL）运行、暴露面审计（端口/SNI 复用/证书/TLS 检查）。
- **对照文档**：`COMPARISON.md` 记录与 Clash Verge Rev 2.6.0 / clash-verge-service-ipc 2.8.2 / mihomo 1.19.35 的源码级比对结论；`SECURITY.md` 为安全设计摘要；下文为按日期累积的详细实现记录。

## 许可

GPL-3.0-or-later（因依赖并内嵌 GPL 的 sing-box），见 `LICENSE`、`NOTICE`、`THIRD_PARTY_NOTICES.md`；`third_party/sing-box` 为带本地补丁的 sing-box v1.14.11（补丁说明见 `third_party/README.md`）。`wintun.dll` 不随仓库分发，其许可见 `wintun-LICENSE.txt`。

## 隐匿设计（相对 Clash Verge / mihomo 被识别点）

## 隐匿设计（相对 Clash Verge / mihomo 被识别点）

| Clash Verge 侧特征 | Mist 的处理 |
|---|---|
| 订阅 UA `clash-verge/v2.6.0`、`clash.meta` | 都不用；默认 Chrome 风格 UA（可改） |
| 周期订阅更新、GitHub silent updater、mihomo 版本/GeoSite 下载 | 默认全无（自动更新/Clash API/WebDAV 均需手动开启） |
| 默认端口 7897/9097 | 17891/17890，仅 127.0.0.1 |
| mihomo uTLS `chrome` = Chrome 133 模板；Reality 无 X25519MLKEM768 | 自建 `chrome159`：X25519MLKEM768、ML-DSA（0x0904–0x0906）、0xca34 扩展、ALPS、ECH grease、GREASE、19 扩展、h2/http1.1 |
| 订阅 `client-fingerprint` 决定指纹 | 忽略订阅值，所有出站统一 chrome159 |

实测：真实订阅 147 节点（75 VLESS Reality + 72 AnyTLS），Global/Rule 均通 204；Rule 模式 1030 条规则、11 个 select 组，跳过 `GEOSITE=2, GEOIP=1`，gstatic 204 用时 2.26s；Clash API `/connections` 计数随流量增长（down 127 / up 91）；WebDAV/分组/系统代理/测速均已用 mock 或真实节点验证。

## 实现 / 构建

- Go 1.27.5 + `sing-box v1.14.11` 库，标签 `with_utls with_clash_api`，`-H=windowsgui`
- `third_party/sing-box` 本地补丁：`mist_chrome159.go`、`utls_client.go`、`reality_client.go`（chrome159 spec）
- 主要代码：`main.go` `server.go` `core.go` `routing.go` `profile.go` `subscription.go` `tester.go` `traffic.go` `webdav.go` `sysproxy_windows.go` `config.go` `web/index.html`
- 重新编译：`build.cmd`

## 未实现 / 已知限制

- **Script（JS 覆写）未实现**；Merge 只提供 Extra rules 追加，不做完整 YAML merge
- **Windows 服务模式**未实现（无 service/守护进程安装）
- TUN 未在本机实测，需要 wintun.dll 与管理员权限，且没有配套的 DNS 劫持/fake-ip 配置，实际使用前需自行验证
- Rule 模式不支持 `GEOSITE / GEOIP / AND-OR-NOT / PROCESS-PATH` 等；缺 GEOSITE,CN 会让国内域名落到 MATCH（可加 Extra rules 手工补）
- proxy-groups 仅按 select 语义解析（url-test/fallback/load-balance 只取第一项）
- 测速仍为每节点临时 sing-box HTTP GET（非 URLTest 组）
- 节点侧元数据改不了：74/75 个 Reality 用 `www.apple.com` SNI 指向机场主机、非标端口仍在
- 订阅拉取是 Go 标准库 TLS、默认直连；`chrome159` 绑定 Chrome 159 结构

## 2026-12-28 更新

- **UI 重做**（设计规范见 `DESIGN.md`）：Ink rail + Paper/Slate 工作区，单一朱红信号色、硬边阴影、等宽标签、无紫色渐变/毛玻璃。新增 Logs 弹窗、LAN 地址提示、last error 提示、Direct 模式、Clash API secret 显示。页脚按钮固定可见。
- **稳定性修复**：
  - 之前任何设置保存（包括换主题）都会无脑重启 sing-box —— 现在只在核心相关项变化时重启（端口 / TUN / Clash API / 规则模式 Extra rules / LAN / LAN 认证）。
  - 重启失败会回滚到上一份可用配置；对端口释放竞争做 bind 重试（最多 6 次退避）。
  - `last_error` 显示在侧栏红框；新增 Core logs 查看器（`%APPDATA%\Mist\core.log`）。
  - 状态接口 `/api/state` 改为需要 token（无 token 返回 403）。
- **Allow LAN**：Settings 可开，监听 `0.0.0.0`；侧栏显示本机可用 LAN 地址（如 `192.168.0.149:17891`）；支持可选用户名/密码（HTTP Proxy-Authorization / SOCKS5 auth；实测 无凭据=407、正确=200、错误=407）。默认关闭。
- **补齐项**：Direct 模式；Start with Windows（HKCU Run，`exe --silent`）；Connect on launch（`--silent` 下自动启动隧道）；Logs；Clash API secret 可供 metacubexd/yacd 连接。以上均默认关闭。
- 仍缺：多订阅配置管理、Merge/Script(JS)、托盘/快捷键、URL scheme 导入、proxy-group 的 url-test/fallback/load-balance 语义、TUN 实测（wintun/管理员）、Windows 服务模式。

## 2026-12-28 · 方向 A（操作台账）落地

按 `DESIGN.md` 重做 UI（亮色为默认）：

- 左侧 264px 面板（非墨色栏），冷调灰绿画布 `#F2F4F2` + 白面板 + 松绿主色 `#1D6A5A`，暗色为独立冷墨绿配色；无奶油色/朱红/硬边偏移阴影/编号 eyebrow/全大写等宽标签/中点分隔。
- 节点从双列卡片改为**台账列表**：协议 / 节点（含 Reality with Vision 等副信息）/ Endpoint / Latency / 测速按钮；列对齐、等宽数字；选中有背景 + 3px 左条；1024px 以下 Endpoint 折进节点副信息，760px 以下侧栏折叠到顶部。
- Rule/Direct 模式不再显示误导性的 `Selected` 节点，改为 `Policy`（Group policies / Direct outbound）；Rule 模式节点行不高亮，点击提示去 Global 模式或编辑 group policies。
- 订阅 URL 默认打码（`https://host/••••••••/clash`），聚焦输入框临时显示，眼睛按钮固定显示；Clash API secret 仅只读显示并带复制按钮。
- Settings 改为 5 个 tab（Core / Network & LAN / Rule mode / Backup / Appearance），带标签关联、就地错误提示、Save 进行中状态、Tab 焦点陷阱与关闭还原焦点；Esc 可关。
- 节点列表 listbox 语义：roving tabindex + ArrowUp/Down/Home/End + Enter/Space；所有交互元素统一 `:focus-visible`；高对比度 token（全部文本 ≥4.5:1，见 DESIGN.md）。
- 动效 token 化（120/180/220ms、ease / ease-out），移除 `transition: all` 与 hover 位移；加 `prefers-reduced-motion` 与 `hover: none` 门控；modal 打开无动画残留。
- Logs 抽屉样式更新；`#settings` / `#logs` hash 可直接打开对应弹窗（调试/截图用）。

## 2026-12-28 · 系统托盘与退出清理

- 新增通知区域图标（`fyne.io/systray`，图标运行时生成 16/32px ICO：松绿圆角块 + 白色雾线 + 琥珀点）。
- 关闭 UI 窗口后 Mist 继续在托盘运行；右键菜单：状态行（只读，如 `Connected on 127.0.0.1:17891` / `Start failed: …`）、`Open Mist`、`Start proxy` / `Stop proxy`（随状态切换）、`System proxy` 复选（仅运行时可用）、`Exit Mist`；左键单击托盘图标也会打开窗口。
- 再次运行 `mist.exe`（单实例）会直接唤起已有窗口，不会起第二个进程/第二个托盘图标。
- **退出清理统一走一个 quit 入口**（托盘 Exit、UI Quit、`/api/quit`、SIGTERM 信号）：`stopCore()` 关闭 sing-box（监听端口与连接全部结束）、停止 traffic 轮询、恢复 Windows 系统代理（读 `sysproxy_backup.json` 写回原值并删除备份），然后 `systray.Quit()` 退出消息循环，进程结束。
- 实测：mock 订阅启动 → `System proxy` 开启后注册表 `1/127.0.0.1:17991`、生成 backup → `/api/quit` → 进程退出、注册表恢复 `0/127.0.0.1:7897`、backup 删除；启动日志出现 `tray icon starting`、退出日志出现 `Mist exited`。

## 2026-12-28 · 设计参考与功能增补（Connections / Import / Group Fastest）

- 新增 `design-refs/`（只读文档快照）：anthropics frontend-design、no-slop-ui（含 banned-patterns / review-checklist）、emil skills（cheatsheet / design-eng / improve-animations / RULES）、impeccable、design-anti-slop、ui-ux-pro-max、no-slop-design、hallmark。**只拷贝 markdown，无脚本/hook/可执行文件**；来源与许可见 `design-refs/README.md`。上游带 hooks/脚本的仓库（taste-skill、impeccable scripts、ui-ux-pro-max tools、no-slop-design scripts、hallmark scripts、affectui npx）未安装、未运行。
- 按 no-slop-ui banned-patterns / review-checklist 继续收紧 UI：
  - 订阅 URL 默认打码；proxy 地址改为按钮，点击复制；
  - 搜索框增加清除按钮，`/` 或 `Ctrl+K` 聚焦搜索，`Esc` 清空搜索；
  - 最小字号抬到 11–12px；表格/行/按钮/弹窗遵守 6–10px 圆角、无玻璃/渐变/glow/hover 位移；
  - 节点详情去掉中点分隔符（`Reality with Vision`、`TLS with padding`）。
- 新功能：
  - **Active connections 弹窗**（需开启 Clash API）：通过本地 Clash API `GET /connections` 展示主机、网络/类型、链路、命中规则、起止时间、上下行；每 2 秒刷新；`Close all connections` 调 `DELETE /connections`。
  - **Import share links or YAML**：粘贴 `vless://` / `anytls://` / `trojan://` 链接（纯文本或 base64）或 Clash YAML，`POST /api/import` 替换当前 profile；若当前为 Rule 模式且导入内容无规则则退回 Global；导入前清空测速结果。
  - **Groups 的 Fastest 按钮**：对某 group 的所有节点成员发起一次批量测速（用户点击才触发，无后台任务），完成后自动选中最低延迟成员；按 Save policies 生效。
- 已实测：导入 base64 链接得到 2 节点；导入 YAML 得到节点/组；Clash API 下 `/api/connections` 返回结构、`/api/connections/close` 返回 ok；urltest 与截图已核对。

## 2026-12-28 · 大版本：多配置 / 高级规则 / 高级节点 / Stealth / 中文界面

- **多配置方案**：`%APPDATA%\Mist\profiles\<id>.json` + config 里的 `profiles` 索引；旧 `profile.json` / `nodes.json` 自动迁移为 default。侧栏 Profile 下拉 + 新建（远程订阅 / 粘贴链接）+ 重命名 + 删除；每个配置独立保存选择节点、分组策略、额外规则、UA/URL。`/api/profiles/{create,select,rename,delete}`。
- **URL scheme / 剪贴板 / 深链**：`mist://install-config?url=<订阅地址>`、`mist://import?text=<链接或 base64/YAML>`，以及直接 `vless://` / `anytls://` / `trojan://` 命令行参数；已有实例运行时通过本机 API 转发。Settings → 网络与局域网可注册/移除 `mist://` 协议处理程序（HKCU）。导入弹窗支持「从剪贴板粘贴」。
- **分组类型**：`select` → sing-box selector；`url-test` → 原生 sing-box urltest（自动测速）；`fallback` / `load-balance` → selector + 后台 GroupMonitor（按组 interval≥60s 用真实 HTTP 探测选首个/轮换健康成员，变更后重建隧道）；分组弹窗对自动组只读；手动 Fastest 仅 select 组可用。
- **单节点高级编辑**：顶部「编辑节点」弹窗：Server/Port/SNI、UUID/Flow/Network/Reality 公钥与 short ID、密码、Skip cert verify、ALPN、指纹覆盖（含 chrome159 / uTLS 模板）、TLS fragment / record_fragment。`GET /api/node?name=`、`POST /api/node/update`。
- **GEOSITE / GEOIP / 逻辑规则**：支持 AND / OR / NOT（含嵌套）映射为 sing-box logical rule；GEOSITE/GEOIP 映射为本地 `.srs` rule-set；Rule mode 设置页显示所需规则集状态并可按需下载（jsDelivr 优先，raw GitHub 备用）到 `%APPDATA%\Mist\geo`；缺失时规则被跳过并计入 skipped。
- **TUN + DNS 劫持配置**：TUN inbound 启用 `dns_mode: hijack`、`dns_address 172.19.0.2`；全局 DNS 为本地 + 经节点 TCP DNS（detour），路由前置 sniff + hijack-dns，`default_domain_resolver=dns-local`。配置已通过 sing-box schema 校验；**本机当前非管理员且无 wintun.dll，未做实际 TUN 启动验证**。
- **Stealth 设置页**：全局默认 TLS 指纹（默认 chrome159，可选 chrome/firefox/safari/edge/ios/android/random/randomized）、TLS 分片、TLS record 分片、ALPN 覆盖；单节点可覆盖。支持 stealth ALPN 解析。
- **中英文界面**：默认中文（zh），Settings → 外观可切 English；静态文本/占位符/title/aria-label/toast 走字典 + 动态模式翻译（applyLanguage），节点名保持原文。
- 其它：proxy 地址点击复制、搜索 `/` 或 Ctrl+K + 清除按钮、Settings 新增 Stealth / 语言 / 地理规则下载 / URL 处理程序开关。
- 实测：多配置创建/切换/重命名、空配置切换停止核心、节点编辑 GET/UPDATE、逻辑规则 + GEOSITE/GEOIP 下载 + Rule 模式启动 running、分组配置通过校验（select/urltest/fallback/loadbalance）、深链启动与第二实例转发、中文界面截图。
- 未做/限制：Windows 服务模式、Script(JS)、真正的 TUN 运行验证（需管理员 + wintun.dll）、fallback/loadbalance 的监控仅在 Rule 模式且组存在时每 10s 检查到期组（会周期性真实探测，属自动组自身行为）；多配置的 WebDAV 只备份/恢复当前活动配置内容。

## 2026-12-28 · 补齐未完成项：Script(JS) / Windows 服务 / WebDAV 全配置 / 节点改名

- **Script（JS 覆写）**：Settings → Script（`#settings/script`），`function main(config) { … return config; }`。Goja 沙箱运行（3 秒上限、无网络/文件 API、无 require），在每次启动/重启前对当前 profile 的深拷贝执行；config 与 profile 同结构（nodes / groups / rules / rule_providers / proxy_providers / provider_nodes）。保存设置时先用当前 profile 试跑校验；脚本结果不写回存储的 profile。`script` 字段保存于 config 与 profile meta，`/api/settings` 接受 `script`。
- **Windows 服务模式**：`mist.exe --install-service` / `--uninstall-service`（需管理员）注册自动启动的 `MistService`（LocalSystem），以 `--service --home <当前用户 %APPDATA%\Mist> --silent` 运行；`--service` 走 `golang.org/x/sys/windows/svc`，无托盘无浏览器，托管本机 UI 与（AutoConnect 时）核心；停止服务时关闭核心并退出。`--home <dir>` 可指定数据目录（优先级高于 `MIST_HOME`）。注意：服务以 LocalSystem 运行，系统代理 HKCU / 用户级注册表操作不会作用到当前桌面用户；托盘模式（Run 键）与服务工作模式二选一，避免争用 17890 UI 端口。
  - 管理员实测（隔离 `--home`）：`--install-service` 退出码 0 → 服务 `RUNNING / AUTO_START / LocalSystem`、会话 0，`BINARY_PATH_NAME = mist.exe --service --home <dir> --silent`；UI 18080 返回 HTTP 200；AutoConnect 自动起核心（147 节点、Global 模式），经服务核心的本地代理 18392 访问 gstatic 返回 204；`sc stop` 后日志写 `Mist service stopped`；`--uninstall-service` 退出码 0，服务键删除、端口释放、进程退出。验证后已卸载，真实 `%APPDATA%\Mist` 未改动。
- **WebDAV v2 全量备份**：备份 JSON `version: 2`，`profiles` map 包含所有配置方案内容，另含配置索引与设置；恢复时恢复配置方案列表与各方案内容，保留本机 `ui_port` / `mixed_port` / `auto_start` / `url_handler`，并强制关闭系统代理 / TUN / Clash API。
- **节点改名**：编辑节点弹窗 Name 可改；`POST /api/node/update` 接受 `new_name`，同步更新所有 proxy-groups 成员、规则/Provider 节点目标和当前选择（含 `selected` 与 `group_selections`），重名拒绝。
- **TUN + DNS 劫持实测通过**：从 wintun 官方 0.14.1 复制 `wintun.dll`（amd64，427,552 字节）与 `wintun-LICENSE.txt` 放到 `mist.exe` 同目录。以管理员运行（隔离 `--home`，复制真实订阅节点缓存）实测：TUN 启动成功（适配器 `Mist` / sing-tun Tunnel，172.19.0.1/30，默认路由切到 172.19.0.2）；绕过系统代理的 curl 走 TUN，出口 IP 从直连 `120.85.93.228`（CN/LAX）变为节点出口 `23.249.27.79`（SG/SIN）；`Resolve-DnsName example.com -Server 8.8.8.8` 与系统默认解析均成功（hijack-dns 生效）；core.log 出现 102 条 `inbound/tun[tun-in]`、无 ERROR；停止后适配器与路由完全恢复（默认路由回到 ifIndex 5 / 192.168.0.1，直连出口 IP 恢复）。非管理员下启动 TUN 返回 `configure tun interface: Access is denied` 并正确回滚（running=false、last_error 记录）。
- **其它**：`#settings/<tab>` hash（如 `#settings/script`）可直接打开设置对应 tab；Settings 外观语言切换不重启核心。
- 测试（隔离 `--home` 临时目录 + mock 订阅 / mock WebDAV）：
  - Go 单测（临时文件已删除）：script 正常/语法错/无 main/无节点/返回 null/死循环 3 秒超时/空脚本 no-op；WebDAV v2 备份含 2 方案、跨机恢复保留本地端口并关闭危险开关；非管理员 `installMistService` 返回 `connect service manager (run as administrator): Access is denied.`；headless service 启动后 UI 可访问、`/api/state` 正常、stop 后释放端口并写日志 `Mist service stopped`。
  - 端到端：`--home` 生效；远程订阅 3 节点/4 组/5 规则；非法脚本保存被拒（`script: main(config) must return the config object`）；合法脚本启动后 stored profile 仍 5 条规则而运行期 skipped 增加 `unresolved target=1`（证明脚本生效且不改存储）；清空脚本自动重启、skipped 恢复；TUN 启动失败与回滚；运行中切到空配置 → running=false 无报错，切回可启动；改名后分组成员/选择跟随、重名被拒、改名后 Rule 模式启动成功；第二配置（本地链接）创建、WebDAV 备份 3 方案、删除并改名后恢复出 3 方案且 active/内容/分组选择正确；中文/英文 `#settings/script`、`#settings/stealth`、主界面截图与 DOM 校验（JS 正常渲染 profile 下拉、编辑节点按钮、脚本面板）。
- 安全加固：`validProfileID` 把 profile id 限制为 `[A-Za-z0-9_-]{1,64}` 并在 `profileDataPath` 统一校验；`webdavRestore` 丢弃非法 id，堵住被篡改的 config.json / WebDAV 备份借 `..` 越出 `profiles\` 目录读写（服务模式以 LocalSystem 运行时尤其关键）；已加单测（临时文件已删）并重建。
- 仍未做：Script 的 TypeScript / 声明式 Merge 链；服务模式与托盘模式的互斥自动检测。

## 2026-12-28 · 安全加固：UI token、静态加密、WebDAV、服务模式脚本、订阅拉取指纹

- **UI token 不再出现在 HTML 里**：`GET /` 只返回静态页面；每次启动生成的新 token 写到 `%APPDATA%\Mist\ui.token`（进程退出/服务停止时删除，下次启动覆盖）。托盘打开窗口 / 单实例唤起 / `mist://` 深链转发都从该文件取 token；打开浏览器时用 URL fragment `#t=<token>` 传递（`openAppWindow`），页面读取后存 `sessionStorage` 并 `history.replaceState` 去掉 fragment；也可用 `#t=<token>&h=settings/script` 调试 hash。没有 token 的页面只显示“尚未连接到 Mist”的提示页（中英双语）。重载后 sessionStorage 的 token 失效会收到 403 并退回提示页。
- **Web 服务加固**：所有响应加 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer`；HTML 加 CSP `default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`；请求 `Host` 必须是 `127.0.0.1` / `localhost` / `::1`，否则 403（防 DNS rebinding）。
- **静态加密（DPAPI）**：`config.json` 与 `profiles/*.json` 写盘前用 Windows DPAPI（machine scope，前缀 `MISTSEAL1`）加密；旧明文 JSON 仍可读取，下次保存自动升级。同机托盘进程与 LocalSystem 服务都能解密（所以服务模式可用）；文件被拷到其他机器后无法解密。注意：同机且能读文件的进程仍可解密——目录 ACL 仍是主边界，这层主要防“明文落盘/被同步/被离线拷贝直接泄露”。
- **WebDAV**：设置保存与请求时均校验，非 loopback 地址必须 `https://`（`127.0.0.1`/`localhost` 允许 http 供本地/测试）；备份支持可选口令，scrypt（N=32768, r=8, p=1）+ AES-256-GCM，上传内容前缀 `MISTDAV-ENC1:`；恢复时加密备份必须提供正确口令（缺失/错误均拒绝），旧版明文备份仍可用空口令恢复。UI Backup 页新增口令输入（不持久化，仅内存）。
- **服务模式禁用 Script**：`runHeadlessService` 标记 `serviceMode`；`startCoreLocked` 在服务模式下不执行 `Script`（也不写回该字段），`applySettings` 忽略 script 修改并保留原存储值（供托盘模式使用）；`/api/state` 增加 `service_mode`，UI 在服务模式下禁用脚本输入框并显示提示。
- **订阅拉取指纹对齐**：直接 HTTPS 拉取订阅改用与隧道节点相同的 `chrome159` uTLS ClientHello（`third_party/sing-box/common/tls` 导出 `MistChrome159Spec()`；`fetch_utls.go` 包装 `ConnectionState` 使 net/http 能识别 ALPN h2 并使用 HTTP/2）。单测抓包确认 ClientHello 1931 字节含 0xca34 扩展与 `h2/http1.1` ALPN；访问 `https://www.cloudflare.com/cdn-cgi/trace` 实测 `HTTP/2.0 status=200`。限制：若设置了 `HTTP_PROXY`/`HTTPS_PROXY` 环境变量，经 CONNECT 隧道的 HTTPS 请求不走 `DialTLSContext`，仍为 Go 标准库 TLS。
- **测试（临时测试文件/目录已删除）**：Go 单测覆盖 DPAPI 密封/回退/明文旧文件、WebDAV 加密备份/错误口令/旧明文兼容/http 拒绝、ClientHello 抓包与公网 HTTPS/2、headless 服务模式下 token 文件/HTML 不含 token/坏 Host 403/CSP/无 token 403/script 忽略且能启动核心/token 停止后删除；端到端（隔离 `--home` + mock 订阅/WebDAV）验证 token 文件交付、无 token HTML、headers、Host 403、订阅创建、config/profile 密封且无明文订阅 URL/UUID/密码、WebDAV http 拒绝与加密/解密恢复、无 token 锁屏页与带 token 主界面（DOM + 截图）、退出删除 `ui.token`。

## 2026-12-29 · 订阅拉取指纹补齐 / 名称与端口随机化 / 暴露面审计 / 探测间隔调优

- **订阅拉取完整 Chrome 159 化**（`fetch_utls.go` 重写为自定义 `http.RoundTripper`）：
  - 直接用 uTLS chrome159 ClientHello；HTTPS 不再依赖 `net/http` 的 `DialTLSContext` / 内置 H2。
  - **HTTP/2 帧序列按本机 Chrome 159 实测抓包复刻**：`SETTINGS(HEADER_TABLE_SIZE=65536, ENABLE_PUSH=0, INITIAL_WINDOW_SIZE=6291456, MAX_HEADER_LIST_SIZE=262144)` → 连接级 `WINDOW_UPDATE +15663105` → `HEADERS(stream=1, END_STREAM|END_HEADERS|PRIORITY, Exclusive dep=0, weight=0xff)`；头部顺序：`:method, :authority, :scheme, :path, sec-ch-ua, sec-ch-ua-mobile, sec-ch-ua-platform, upgrade-insecure-requests, user-agent, accept, sec-fetch-site, sec-fetch-mode, sec-fetch-user, sec-fetch-dest, accept-encoding, accept-language, priority`。HPACK 由 `x/net/http2/hpack` 编码，动态表 65536；处理 SETTINGS/PING ACK、1xx、CONTINUATION、RST/GOAWAY 与流控窗口更新。
  - 服务器只协商 `http/1.1` 时发送 Chrome 顺序的 HTTP/1.1 请求（Host、Connection: keep-alive、sec-ch-ua*、Upgrade-Insecure-Requests、User-Agent、Accept、Sec-Fetch-*、Accept-Encoding、Accept-Language）。
  - `Accept-Encoding: gzip, deflate, br, zstd`，内置 gzip/deflate(含 raw)/brotli/zstd 解码（依赖 `andybalholm/brotli`、`klauspost/compress` 已在模块中）。
  - **环境代理**：`HTTP_PROXY`/`HTTPS_PROXY`（`http://` 代理，含 Basic 认证）由自己完成 `CONNECT target:443` 后在隧道内做 chrome159 uTLS 握手，再走 H2/H1 逻辑；`socks5://`、`https://` 代理回退到标准库 Transport（可用但为 Go TLS）。HTTP 订阅仍走标准库。
  - 自定义 `User-Agent` 覆盖时：非 Chrome UA 会省略 `sec-ch-ua*` 头，避免自相矛盾。
  - 限制：每次请求一条新连接、读完整响应后关闭（Chrome 会保持长连接复用）；HTTP/2 的 HPACK 字面量细节（是否索引个别头）与 Chrome 逐字节一致未验证，只对齐了帧类型/顺序/SETTINGS 值/优先级与头部顺序。
- **TUN 接口名随机化**：新增 `tun_name`（config/state/settings/Stealth 页可编辑）；空值或首次运行时从 `Ethernet 2…7 / WLAN 2-3 / Local Area Connection 2-3 / Corporate Network / Office LAN` 中选一个当前未占用的名字（校验 1–64 位字母数字空格 `. - _`）；TUN inbound 的 `interface_name` 使用该值。适配器描述 `sing-tun Tunnel` 仍由 sing-tun 决定，未改。
- **服务名随机化**：新安装生成 `NetHelper<6位hex>` 服务名并以 `service.name` 存于数据目录（明文，非密钥），显示名 `Network Connectivity Helper`、描述 `Maintains local network routing and helper services`；`--uninstall-service` 按该名卸载，兼容旧 `MistService`（无 `service.name` 时回退）。`--service` 从 `service.name` 读取 `svc.Run` 名称。二进制路径仍含 `mist.exe --service`。
- **默认端口随机化**：新配置（无 config.json 首次运行）的 `ui_port` / `mixed_port` / `clash_api_port` 从 20000–45000 中挑选三个互不冲突的空闲端口（旧配置保留原 17890/17891/19097；`--ui-port`/`--mixed-port` 仍可覆盖）。`normalizeConfig` 对缺失/冲突端口同样重新挑选。
- **自动组探测间隔调优**：`minGroupProbeInterval = 300s`；sing-box `urltest` 的 `interval` 取 `max(组 interval, 300s)` 再加 0–20% 抖动（每次构建配置重新抽）；`fallback/load-balance` 后台监控下限 300s、下次探测加 0–25% 抖动，去掉原来的 60/180s 下限。
- **节点暴露面审计**（顶部「审计」按钮 / `#audit` hash / `GET /api/audit` + `POST /api/audit/tls`）：
  - 离线报告：节点数/入口数/SNI 数、严重度计数；规则：共享入口（≥3 节点 medium，2 节点 low）、非标准端口（非 443/8443/2053/2083/2087/2096）、服务器为 IP 字面量、缺少 SNI、关闭证书校验、伪装 SNI 在 ≥3 个入口复用、非 Chrome 指纹覆盖（info）。
  - 主动 TLS 检查（显式点击，每节点直连服务器 TCP、不走代理，并发 4、超时 6+8s、按 endpoint+SNI 去重、最多 120 节点）：TLS 版本、ALPN、证书 CN/Issuer、剩余天数、自签名、主机名匹配、证书链信任；并生成自签名(high)/证书链不受信任(high)/主机名不匹配(high)/过期(high)/21 天内到期(medium)/TLS 握手失败(medium) 发现。
  - 审计弹窗中英双语，severity 徽章 high/medium/low/info；TLS 结果含 `主机名一致/不一致 · 证书链可信/不受信任` 翻译模式。
- 测试（临时测试文件已删除）：
  - Go 单测：H2 首帧序列/优先级/头部顺序与 Chrome 抓包一致（tee 原始写入帧校验）；gzip/br/zstd/deflate 解码；302 重定向；注释了 Basic 认证的 CONNECT 代理 + H2；HTTP/1.1-only 服务器回退与请求头顺序；公网 `cloudflare.com/cdn-cgi/trace` HTTP/2.0 200；默认端口冲突/随机校验；TUN 名进入配置 JSON；`probeIntervalSeconds` 下限+抖动；审计离线 7 类发现与本地自签名 TLS 实检（TLS 1.3、hostname 不匹配、self_signed→high）；`service.name` 生成/回读/旧名回退；DPAPI/WebDAV/headless 服务模式回归全过。
  - 端到端（隔离 `--home` + Chrome headless）：创建 4 节点订阅；state 含随机 `tun_name`（Ethernet 2）；保存 `Ethernet 9` 生效、`bad/name` 被拒；`/api/audit` 返回 `nonstandard_port/ip_literal/missing_sni/skip_verify/shared_endpoint`；`/api/audit/tls` 4 节点连接失败产生 `tls_error`；`#t=…&h=audit` 打开审计弹窗，DOM 与截图确认中文标题、摘要、发现列表与按钮均正确渲染。

## 2026-12-29 · 对齐 Clash Verge 2.6.0：TUN 全量选项 / 指纹模板 / 服务保护目录

比对依据与详细结论见 `COMPARISON.md`（Clash Verge Rev v2.6.0、clash-verge-service-ipc v2.8.2、mihomo v1.19.35 源码只读比对；GPL-3.0，仅提取行为结论，未拷贝代码）。

- **TUN 选项补齐**（`config.go` / `routing.go` / `server.go` / Settings 新增 **TUN** 标签页）：
  - `tun_ipv6`（默认开）：TUN address 在 `172.19.0.1/30` 之外追加 IPv6 `fd7a:9c2b:4e11::1/126`，DNS 地址追加 `fd7a:9c2b:4e11::2`，从而让 sing-tun 安装 IPv6 路由（未设置 inet6 address 时 sing-tun 不会添加 IPv6 路由——这是上一版实测后发现的 IPv6 绕过缺口）。关闭时不加 IPv6 地址（IPv6 不走隧道，与 Clash Verge `ipv6:false` 行为一致）。
  - `tun_route_exclude`：TUN `route_exclude_address` 列表，默认 10 条：`10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16, 100.64.0.0/10, 224.0.0.0/4, 255.255.255.255/32, fc00::/7, fe80::/10, ff00::/8`，UI 每行一个 CIDR 可编辑（清空则全部进隧道）；保存时逐个校验 CIDR。
  - `tun_auto_route`（默认开）、`tun_strict_route`（默认关）、`tun_stack`（system/gvisor/mixed，默认 system）、`tun_mtu`（默认 1500，校验 1280–65535）。
  - `interface_name` 仍用随机 `tun_name`；`auto_detect_interface` 在 TUN 开启时保持启用；设置变更纳入 `coreChanged`（运行中保存会重建核心）。
  - 管理员实测（隔离 `--home`，复制真实节点缓存）：TUN 适配器 `WLAN 3`（随机名，与 state.tun_name 一致）拿到 `172.19.0.1/30` 与 `fd7a:9c2b:4e11::1/126`；`Find-NetRoute 8.8.8.8` 与 `2001:4860:4860::8888` 都指向 TUN，`192.168.0.1` 仍走物理网卡；IPv6 路由以 `::/1、8000::/2…fec0::/10 → fd7a:9c2b:4e11::2` 安装；`Resolve-DnsName` 经 `8.8.8.8` 与 `2001:4860:4860::8888` 都被劫持并解析成功；core.log 出现 `inbound/tun[tun-in]` 的 IPv6 连接；`curl -4` 经 TUN 返回 204 和节点出口 IP；停止后适配器、IPv4/IPv6 路由与直连出口全部恢复。注意：本机节点出口无 IPv6 能力时，优先走 IPv6 的应用会失败（与 Clash Verge `ipv6:true` 的固有权衡一致），可关 `tun_ipv6`。
- **指纹模板补齐**：`validStealthFingerprint`、Stealth 下拉、节点编辑下拉与 sing-box uTLS 映射新增 `chrome120`、`firefox120`、`safari16`（360/qq 原本已支持，也补进 UI）；现在共 chrome159/chrome/chrome120/firefox/firefox120/safari/safari16/edge/ios/android/360/qq/random/randomized。
- **服务模式加固**（对齐 Clash Verge 的“特权二进制放保护目录”思路）：
  - `--install-service` 现在把 `mist.exe`（重命名为 `<serviceName>.exe`）以及同目录的 `wintun.dll` / `wintun-LICENSE.txt` 复制到 `C:\ProgramData\<serviceName>\`，目录 DACL 设为 protected `SYSTEM:(OI)(CI)F + Administrators:(OI)(CI)F`（`windows.SecurityDescriptorFromString` + `SetNamedSecurityInfo`，不继承父目录 ACE），服务从该保护目录运行，`--home` 仍是数据目录；用户可写安装目录里的 exe/dll 不再会被 SYSTEM 服务执行。
  - `--uninstall-service` 在未传 `--home` 时也能找到服务：依次尝试当前数据目录的 `service.name`、旧 `MistService`、以及扫描 `C:\ProgramData\NetHelper*` 中带同名 exe 的 bundle 目录；卸载后删除服务与保护目录。
  - 实测（UAC 提权）：安装 → `NetHelper64e725`，`BINARY_PATH_NAME = C:\ProgramData\NetHelper64e725\NetHelper64e725.exe --service --home <隔离目录> --silent`；bundle 含 exe/wintun.dll/license，owner Administrators，DACL 仅 SYSTEM + Administrators 且 protected；服务 RUNNING 自启，UI 200，AutoConnect 核心运行（147 节点、`service_mode=true`、`tun_ipv6=true`）、代理 204；停止后 `--uninstall-service`（重新构建后不带 `--home` 调用）发现并删除服务、ProgramData 目录和进程。
  - 仍存在的差距：未实现 Clash Verge 的 owner-token/SID 校验 IPC；服务仍从 `--home` 目录读取配置（DPAPI 密封、Script 已在服务模式禁用），`--home` 指向共享/可写目录时的跨用户边界依赖目录 ACL。
- **文档**：新增 `COMPARISON.md`（服务模型、TUN/DNS、订阅拉取、默认后台流量、主机侧指纹五部分，含 Clash Verge 无遥测但默认开更新检查与 IP 卡、默认 UA `clash-verge/v2.6.0`、端口 7897/7898/7899/9097、服务名 `clash_verge_service`、管道 `\\.\pipe\clash-verge-service`、TUN 默认名 `Meta`、默认控制器 secret `set-your-secret` 等核实结论），README 前面未核实的对比表述以该文件为准。
- 测试（临时测试文件与目录已删除）：TUN 选项单测（默认 IPv6/10 条排除、关闭 IPv6、清空排除、自定义 stack/mtu/strict/auto_route、CIDR/stack/指纹校验、legacy 配置 normalize 默认值）；API 端到端（默认值、修改保存生效、非法 MTU/stack/CIDR/指纹被拒）；`#t=…&h=settings/tun` 截图与 DOM 确认 TUN 标签页渲染及中文化；管理员 TUN 实测与服务安装/卸载实测如上。

## 2026-12-29 · 订阅拉取补齐：全部代理类型走 uTLS + 连接复用

- **代理类型全部 UI 一致化**（`fetch_utls.go`）：
  - `http://`：CONNECT（Basic 认证）。
  - `https://`：先对代理本身做 chrome159 uTLS 握手（ALPN 仅 `http/1.1`，自动去掉 ALPS 扩展保持自洽），在 TLS 内发 CONNECT；随后对目标再做 chrome159 uTLS。
  - `socks5://` / `socks5h://`：完整 SOCKS5 握手（无认证 / RFC 1929 用户名密码；域名目标按 ATYP=3 由代理解析），隧道建立后同样 chrome159 uTLS 到目标。
  - 仍不认识的代理 scheme（如 socks4）回退标准库 Transport（能连，Go TLS）。
- **连接复用**：
  - 进程级共享 transport（`defaultSubscriptionTransport()`，`httpGet` 使用）；空闲连接池按 `(proxy, host)` 分组，空闲 TTL 60s，到期由定时器清理；`CloseIdleConnections` 可主动关闭。
  - **HTTP/2 复用**：同一连接上持久化 HPACK decoder 与 encoder 状态（服务端若下调 `HEADER_TABLE_SIZE` 同步收缩）、stream ID 递增（1,3,5…）、每个响应后补 `WINDOW_UPDATE(0)` 归还连接级流控窗口、处理 SETTINGS/PING ACK 与其他流的 CONTINUATION 跳过；遇到服务端 RST/GOAWAY/EOF 或空闲连接已被关闭时，RoundTrip 自动换新连接重试一次。
  - **HTTP/1.1 复用**：按 Chrome 头顺序发送 `Connection: keep-alive` 请求，整包读完后保留连接；响应 `Connection: close`/HTTP/1.0 则丢弃。
  - 订阅请求每次只新建连接一次，后续重定向、连续更新同一主机时复用同一连接（与 Chrome 行为一致）。
- **测试（临时测试文件已删除）**：
  - H2：首帧 SETTINGS/WINDOW_UPDATE/HEADERS 优先级与头顺序断言不变；同一 transport 连续 6 次请求（含 302 重定向、gzip/br/zstd/deflate）只建立 **1 条 TCP 连接**，wire 中仅一个 HTTP/2 preface；服务端 `CloseClientConnections` 后下一次请求自动重连（accepts=2）；`idleTTL=80ms` 过期后重连。
  - H1：2 次请求复用 1 条连接，请求头顺序正确。
  - 代理：HTTP CONNECT（Basic 认证 + 复用 1 条目标连接）；HTTPS 代理（ALPN 协商为 `http/1.1`、CONNECT 认证、复用）；SOCKS5（用户名密码认证、目标 `atyp=3 localhost`、复用）；socks4 回退标准库可用。
  - 公网 `cloudflare.com/cdn-cgi/trace` 两次均 HTTP/2 200；打包后的 `mist.exe` 用本地 mock 订阅冒烟创建配置成功（1 节点 / 1 规则）。

## 2026-12-29 · 全项目复核：安全加固 / 连接顺畅 / 测试入库 / GitHub 打包

- **安全加固**：
  - UI 中间件：`/api/*` 增加同源 `Origin` 校验（必须是 `http://<Host>`），请求体 `MaxBytesReader` 上限 32 MiB；新增 `Cross-Origin-Opener-Policy: same-origin`、`Cross-Origin-Resource-Policy: same-origin`、`Permissions-Policy` 头；令牌比较改为 `subtle.ConstantTimeCompare`。
  - 订阅/远程 URL 策略：`fetchSubscription` 与 `httpGet` 对非 loopback 主机强制 `https://`（避免订阅令牌/节点列表明文传输）；loopback mock/测试仍允许 http。WebDAV 原有策略不变。
  - 旧版迁移卫生：`ensureProfiles` 迁移到密封 `profiles/*.json` 且写入 `config.json` 成功后，删除旧明文 `nodes.json` / `profile.json`（若 `saveConfig` 失败则保留旧文件，不丢数据）；`createProfile` / `switchProfile` 不再忽略 `saveProfileData` 错误。
  - 系统代理恢复：若启动时 `config.system_proxy=true` 但备份文件不存在（异常退出/被清理），`ClearStaleSystemProxy` 会把仍指向 `127.0.0.1:*` 的 WinINet 代理关闭，避免断网残留。
- **连接顺畅**：
  - 所有模式（含非 TUN）都显式配置本地 DNS resolver 与 `route.default_domain_resolver: dns-local`，保证节点服务器为域名时稳定解析（sing-box 1.14 新 DNS 语义）。
  - TUN DNS 上游从「经节点的 TCP 1.1.1.1:53」改为「经节点的 DoH `https://1.1.1.1:443/dns-query`」：对屏蔽 53 端口出站的节点更兼容，查询在节点段全程加密。管理员实测（sing-box 校验 + TUN 运行）：域名解析正常、`curl -4` 经 TUN 204。
- **测试入库**：新增可长期运行的测试文件：
  - `config_test.go`：默认随机端口/TUN 名称、normalize 旧配置默认值、TUN/DoH/默认 resolver 配置生成、CIDR/栈/名称/指纹校验、`probeIntervalSeconds` 下限与抖动、订阅 http 拒绝策略、旧版明文迁移并删除。
  - `security_test.go`：DPAPI 密封与旧明文兼容、profile id 路径校验、WebDAV 加密/口令错误/https、Script 沙箱（含 3 秒超时）、审计离线发现与本地自签名 TLS 实检、headless 服务模式全量安全断言（token/CSP/COOP/CORP/Origin/Host/错 token/script 禁用/审计接口/token 清理）。
  - `fetch_utls_test.go`（`with_utls`）：Chrome H2 首帧与头顺序、连接复用（6 请求 1 连接、重定向/编码/关闭重连/TTL）、H1 复用、HTTP/HTTPS/SOCKS5 代理与回退、可选公网测试（`MIST_LIVE_TEST=1`）。
  - 全量运行 `go vet` + `go test -tags "with_utls with_clash_api" -count=1 ./...` 通过（约 6 秒）。
- **GitHub 打包**：
  - 新增 `LICENSE`（GPL-3.0 全文）、`NOTICE`、`THIRD_PARTY_NOTICES.md`、`third_party/README.md`（sing-box 来源与本项目本地补丁）、`SECURITY.md`、`.gitignore`（排除 `mist.exe`、`*.dll`、日志/备份/临时文件）、`.github/workflows/tests.yml`（windows-latest 跑 vet+test）。
  - 重写 `build.cmd`（去掉本机绝对路径，`test.cmd` 新增测试脚本）；README 顶部改为项目说明/构建/测试/能力/许可，清理个人路径（`COMPARISON.md` 同理）。
  - `git init -b main` 并生成初始提交；已发布到 GitHub 公开仓库 `https://github.com/Szczecin/mist`（远程 `origin`，分支 `main`）。

## 2026-12-29 · UI 视觉更新：参考 DITING 的克制工作台风格

最终版本参考了 DITING 工作台（Next.js + shadcn 的 neutral / default 主题）：干净的浅灰画布、纯白圆角卡片、悬浮侧栏、pill 导航与低饱和松绿主色，去掉了之前的高饱和渐变、光斑和颗粒叠层。

- **画布与卡片**：亮色画布 `#F7F8FA`、卡片/表面 `#FFFFFF`、边框 `#E5E8EC`、正文 `#1A222D`；暗色画布 `#121417`、卡片 `#1A1D21`、边框 `#2A2F36`、正文 `#E7EBF0`。不再有径向光斑与噪声层。
- **悬浮侧栏**：`.app` 10px 内边距 + 10px 间距，侧栏成为独立圆角卡片（20px 圆角、1px 边框、极浅阴影），类似 DITING 的 floating sidebar。品牌区增加两行式标识（`Mist` + 小号大写 `EGRESS WORKBENCH`），对齐 DITING 的 `DITING 谛听 / PERSONAL WORKSPACE` 锁排。
- **pill 导航与分段控件**：顶部筛选 Tab、侧栏模式分段、设置页 Tab 全部改为浅灰药丸轨道（`--pill-track`）+ 纯白/浅灰凸起选中 pill（圆角 999px，细阴影），不再使用绿色填充块。搜索框与主题按钮为圆形/胶囊形。
- **按钮层次**：主按钮（启动/测试/保存）使用低饱和松绿 `#2F6B5C`（暗色主题为浅鼠尾草绿 `#A9D6C8` + 深墨字，和 DITING 暗色 primary 的处理一致），细微投影；次级按钮白底 1px 边框（暗色深灰底）；quiet 按钮无边框；节点行 hover 浅灰、选中为淡松绿底 + 左侧细松绿条（不再是玻璃气泡）。
- **圆角**：卡片/弹窗 20px、按钮/输入框 12px、节点行 12px、徽章 7–8px、药丸 999px。
- **弹窗**：白色卡片 20px 圆角 + 柔和投影，遮罩 `rgba(16,24,40,.32)` + `blur(4px)`；弹窗 Tab 行为浅灰条 + 白色 pill。
- **Logo**：保留简洁的「三道雾线」图样并做一点收敛——上下两条波浪略淡，中间一条在右端接上带细光环的琥珀色节点（雾的尽头是节点）；松绿底 `#3C7D6D → #245A4D`。同步更新 favicon 与托盘 ICO（`tray_icon.go` 三波浪 + 节点光环）。
- 所有功能、元素 ID、无障碍规则（焦点环、reduced-motion、hover 门控、Esc/焦点陷阱）未变；Chrome headless 1280×860 核对亮色/暗色主界面、设置 TUN 页与审计弹窗。

## 2026-12-29 · 毛玻璃质感 / 跟随桌面壁纸配色 / 浅色新 Logo

- **壁纸取色**：新增 `wallpaper_windows.go` 与 `GET /api/wallpaper`（需 UI token）。后端用 `SystemParametersInfoW(SPI_GETDESKWALLPAPER)` 定位当前壁纸（`TranscodedWallpaper`、`CachedFiles` 兜底，支持 jpg/png/gif；开发时可用 `MIST_WALLPAPER=<图片>` 覆盖），在 88×88 网格上提取「中性主色 + 最多 4 个色相簇」及权重并缓存（壁纸文件签名变化或 2 秒 TTL 后重读；单文件上限 128 MiB / 1.2 亿像素）。
- **配色融合**：前端每 6 秒及窗口聚焦/可见时刷新。壁纸中最有彩度的色相簇（权重 × 色度）生成强调色，最多 4 个不同色相生成极光色斑；亮色主题转为低饱和粉彩（HSL 亮度约 74–77%），暗色主题转为深宝石色（约 36–42%），同时重算主按钮渐变/投影、选中行、焦点环与玻璃背景色。取色失败时回退内置松绿调色板。当前桌面壁纸（白底 + 玫红头发 + 青蓝衣服 + 淡紫音符）实测得到玫红强调色与粉/青/紫/暖橙四色光斑。
- **毛玻璃与不透明度层次**：`body::before` 为 4 枚显式半径圆形光斑 + 中央柔光；`body::after` 叠加 180px SVG feTurbulence 颗粒（`soft-light`，亮 .60 / 暗 .55）。侧栏 .42、台账 .34、顶栏 .38、弹窗 .72（暗色 .44/.36/.40/.74）不同透明度玻璃层 + `backdrop-filter: blur(20–40px) saturate(180–190%)` + 斜向高光 `--sheen` + 1px 半透明高光边与内阴影；不支持 `backdrop-filter` 时回退不透明玻璃。
- **控件**：药丸轨道 + 凸起选中 pill（高光内阴影）；按钮/输入框/圆形图标按钮为半透明玻璃 + 内高光；开关带内阴影与高光旋钮；节点行 hover 半透明玻璃、选中为强调色淡染 + 左侧色条；弹窗 Tab 为药丸；圆角 22/16/12px。
- **浅色新 Logo**：圆角底板改为偏浅薄荷白渐变 `#FFFFFF → #EFF7F3 → #C4DFD4` + 细深松绿描边与白色内描边；三道雾线改为**两端收尖的渐变丝带**（`#123F35 → #2E7D6A`，中间丝带最粗并连向带光环的琥珀节点 `#E09A32`）。同步更新侧栏 SVG、favicon 与 `tray_icon.go`（4× 超采样运行时 ICO，新增 `tray_icon_test.go` 校验 ICO 结构与浅色底板）。
- **新增测试**：`wallpaper_test.go`（合成图主色/暗色/纯色提取、`MIST_WALLPAPER` 覆盖、缓存、鉴权与 405）、`tray_icon_test.go`；`go vet` 0 警告，全量测试通过。
- Chrome headless 1280×860 核对亮/暗主界面、设置 TUN/外观弹窗与审计弹窗；默认读取本机实际桌面壁纸取色。

## 2026-12-29 · UI 微调：降低饱和度 / 顶栏染色 / 自由笔触 Logo

- **配色更克制**：壁纸极光饱和度再下调约 15–20%（`clamp(0.29 + chroma × 0.32, 0.30, 0.54)`，透明度亮 .80 / 暗 .62 起），强调色饱和度 `clamp(0.24 + s × 0.20, 0.26, 0.38)`；`body::before` 的 `saturate` 降到 1.02，玻璃 `backdrop-filter` 的 `saturate` 从 180–190% 降到 150–160%。
- **顶栏跟随壁纸**：`applyWallpaperTheme()` 新增计算 `--top-glass`（亮色 `hsla(强调色相, 0.32–0.48, 80%, .46)`，暗色 `hsla(强调色相, 0.20–0.34, 22%, .34)`）；顶栏不再是固定的白/黑玻璃，而是带当前壁纸色相的染色玻璃，并保留透明度让背后的极光透出。亮/暗主题下顶栏颜色都明显随壁纸变化。
- **Logo 重绘为「一笔折线 + 收笔墨点」**：改为一条自由手绘的 **w 形连续笔触**（5 个笔点 Catmull-Rom 平滑，22 段渐变圆头描边模拟运笔轻重：下行粗、上行细），收笔处（右上）落一个实心**墨点** + 柔和墨晕 + 高光；移除之前的雾线与节点环。
- **Logo 底色与笔触跟随 UI**：`--logo-tile-1/2/3`、`--logo-ink-1/2`、`--logo-dot`、`--logo-border`、`--logo-highlight`、`--logo-halo` 由 `applyWallpaperTheme()` 统一计算——亮色主题为带强调色相的浅色玻璃底板 + 深墨笔触，暗色主题为深色染色玻璃底板 + 浅色笔触，与当前主题/壁纸同步。`updateFavicon()` 动态重绘 favicon 为同款配色；`tray_icon.go` 用相同笔触几何（等半径圆并集模拟变宽笔触）与同一套壁纸强调色规则渲染 16/32px ICO。
- **动态性说明与验证**：界面颜色不是固定的——后端按壁纸签名（路径/大小/mtime）缓存并在变化时重读，前端每 6 秒及窗口聚焦/可见时刷新。已用同一运行实例把 `MIST_WALLPAPER` 指向的测试壁纸从当前插画替换为蓝/绿/橙/紫测试图，确认强调色、顶栏、极光与 Logo 自动切换（未改动系统真实壁纸）。
- 测试：`go vet` 0 警告，全量测试通过；Chrome headless 1280×860 核对亮/暗主界面、外观弹窗、暗色 TUN 弹窗与换壁纸后的界面。

## 2026-12-30 · 回退界面实验，仅替换 Logo

- 已回退 `ec9c839`（白纸排线 UI / 自绘标题栏 / WebView2 无边框窗口），界面恢复为上一版：壁纸动态取色毛玻璃 + 染色顶栏 + Chrome/Edge `--app` 窗口；删除 `window_windows.go` / `window_test.go`，恢复 `wallpaper_windows.go` 等文件与依赖。
- **仅重做 Logo**：底板改为白色毛玻璃（与侧栏一致的 `backdrop-filter: blur(12px) saturate(160%)`、半透明白色渐变、高光描边与内阴影；亮/暗主题各自校准，不再跟随壁纸强调色）；图案换成参考手绘稿的粗笔触斜向折线（5 个笔点 Catmull-Rom 平滑，4.1 单位黑色圆头圆角描边），右上角实心墨点（r 2.85）通过 SVG mask 按 r 4.35 挖空，在墨点与折线/背景之间留出一圈间隔。favicon 与 `tray_icon.go` 同步更新为同款图形。
- 其余 UI（壁纸取色、毛玻璃、顶栏染色、弹窗、布局与控件）保持上一版不变；`go vet` 0 警告、全量测试通过，`mist.exe` 已重建。

## 2026-12-30 · Logo 笔触加粗/墨点切入折线；标题栏与 UI 同步；修复托盘退出

- **Logo**：白玻璃底板不变（与侧栏相同的 `backdrop-filter: blur(12px) saturate(160%)`）；折线笔触加粗到 5.4 单位，右上角墨点（r 3.1）移近并压进折线顶部，通过 SVG mask 以 r 5.0 挖空，使墨点切掉折线一部分并留出白色弧形间隔；favicon 与 `tray_icon.go` 同步。
- **独立窗口 + 同步标题栏**：恢复进程内 WebView2 无边框窗口（`window_windows.go`，`go-webview2`，不可用时回退 Chrome/Edge `--app`）。WebView2 中页面显示 38px 自绘 `.titlebar`（图标 + Mist + 最小化/最大化/关闭到托盘），背景与顶栏共用 `--top-glass` 染色玻璃并随壁纸与浅/暗主题实时同步；窗口操作走鉴权 `POST /api/window/action`（min / max / close / dragStart / dragMove / dragEnd），重复启动或托盘唤回走 `POST /api/window/show`。浏览器回退模式下标题栏隐藏，界面与原版一致。
- **修复托盘右键退出不生效**：退出清理 `quitFunc` 与托盘 `onExit` 调用 `closeMistWindow()`——向 WebView2 窗口发送 `WM_CLOSE` 并终止回退浏览器进程；实测 `POST /api/quit` 后约 0.3 秒内 `mist.exe` 退出、窗口销毁、`ui.token` 删除、WebView2 子进程退出。
- `go vet` 0 警告，全量测试通过（含恢复的 `window_test.go`）；真实 WebView2 窗口验证亮/暗标题栏、拖动、最大化/还原、关闭隐藏、重复启动唤回与退出清理。

## 2026-12-30 · Logo 圆点加大，仅切折角

- 墨点半径 r 3.1 → **4.2**，挖空圈半径 5.0 → **6.0**，并移到折线右上折角外侧（折角中心到圆点 6.65，仍在挖空圈外），因此只切掉折角外侧约 2 个单位，折线其余部分与连接完整保留；不再出现多根线汇集处被整块切掉的情况。笔触 5.4、白玻璃底板不变；favicon 与 `tray_icon.go` 同步更新。

## 2026-12-30 · UI 背景直接使用系统桌面壁纸 + 毛玻璃透视

- 新增需 UI token 的 `GET /api/wallpaper/image`，直接返回当前桌面壁纸文件（`MIST_WALLPAPER` / SPI / TranscodedWallpaper / CachedFiles 解析，`http.DetectContentType` 判定 MIME，`Cache-Control: no-store`）；CSP 的 `img-src` 允许 `blob:`，前端用带 token 的 fetch 取回图片后以 `URL.createObjectURL` 设为全屏 `.wallpaper` 背景层（`cover`），壁纸变化时随 `/api/wallpaper` 签名刷新自动重新加载。
- 界面不再合成极光光斑作为主背景（保留为取图失败时的兜底）：`.wallpaper` 在最底层展示**真实桌面壁纸**，上面叠加很薄的 `--wallpaper-veil` 让它柔和；侧栏/台账/顶栏/弹窗用半透明白/黑玻璃（亮色 .56/.50/.54/.80，暗色 .60/.54/.58/.82）+ 20–40px `backdrop-filter`，壁纸在卡片间隙/边距清晰可见，在玻璃面板后变成模糊透出的图案；顶栏标题栏共用 `--top-glass` 中性染色玻璃，随壁纸与主题同步。
- 强调色仍由壁纸调色板生成（按钮/选中态/焦点与壁纸协调）；移除 JS 对 `--top-glass` 的强调色覆盖。`wallpaper_test.go` 新增 `/api/wallpaper/image` 鉴权/内容/MIME/405 测试。
- 真实 WebView2 窗口截图验证亮/暗主题：面板透出模糊壁纸、间隙显示清晰壁纸、标题栏与顶栏同步；`go vet` 0 警告、全量测试通过。
- （Logo 的「折角中心线交于圆心」候选方案仅输出预览图，待确认后再应用，本次未改 Logo。）

## 2026-12-30 · 真实桌面透出：分层窗口半透明，不再直接贴壁纸图

- 撤销上一版「把壁纸图片设为页面背景」的方案：移除 `/api/wallpaper/image` 端点、对应测试、CSP `blob:` 与前端图片加载逻辑；页面不再直接贴系统壁纸。
- 窗口改为 Win32 分层半透明：`WS_EX_LAYERED` + `SetLayeredWindowAttributes`，整个窗口真实透出桌面内容（不依赖 DWM Acrylic/Mica，在远程/虚拟机等会话同样有效）。**透明度按主题切换**：亮色 `198/255`（约 78% 不透明，更通透的玻璃），暗色 `214/255`（约 84% 不透明，白字在明亮壁纸上仍有对比）。页面切换主题时通过 `POST /api/window/action` 的 `{action:"theme", theme:"light"|"dark"}` 通知原生窗口（`mistWindowApplyTheme`）更新 alpha。
- **玻璃质感强化**：亮色玻璃面板 `--glass-1..3` 为 .38/.27/.38、顶栏/标题栏 .30，暗色 .50/.36/.50、顶栏 .42；亮/暗都改为左上径向高光 + 斜向 `--sheen`，面板内圈亮边、顶部高光与向下投影更明显。按钮/输入框内部填充提高不透明度（亮色 `--btn-bg` .82→.96、`--input` .74；暗色 .18→.28、`.55`），悬停时按钮上浮并带向下投影；分段/标签胶囊、选中的节点行、协议与延迟徽标都加固了对比。模态框底色 .82/.84。
- 壁纸调色板仍用于强调色/按钮/选中态；亮色画布底色调深（`--bg` 亮度 .955→.905、`--bg-2` .920→.865），让白色玻璃面板和背景拉开层次，而不是一片泛白。
- **文字更实 + 投影**：亮色墨色 `#030B09`、次级 `#213631`，暗色 `#FFFFFF`、次级 `#C8DAD4`；标签/表头/详情字重加大。WebView 内 `.app` 使用 `-webkit-text-stroke:.18px currentColor` 让文字在 22% 透出下仍更实，并叠加向下 `text-shadow`（标题、状态、品牌名用更强的一层，像落在玻璃上并向桌面层投影）；输入框/下拉框/文本域不加描边与投影，保证编辑清晰。
- 真实 WebView2 窗口在壁纸背景上的屏幕截图验证亮/暗主题：亮色是透出粉发的薄玻璃，暗色是烟熏玻璃，文字与按钮清晰可读；`go vet` 0 警告、全量测试通过。
- （调研记录：尝试过 DWM Acrylic/SCA 真实背景模糊 + 透明 WebView2/双层窗口，但窗口化 WebView2 背景无法真正透明，且本机 Acrylic 颜色发灰，故保留单窗口分层方案并强化页面玻璃材质；未改动依赖。）
- **Logo 回退到上一版并在其上微调最后一段**：恢复平滑曲线（前 4 点 `8.2,22.8 → 23.4,10.0 → 12.8,27.2 → 23.07,22.82` 走 Catmull-Rom）、圆点回到 `(29.8,8.2)`（r 4.2、挖空 r 6.0、笔触 5.4、顶部折角切法同上一版）；最后一条线的折角 `P3` 沿 `D→P4` 连线从 `(27.6,19.2)` 下移到 `(23.07,22.82)`，底部 `P4` 保持 `(18.2,33.4)` 不变，最后一段改为直线（`P3→P4` 中心线与圆心 D 共线），长度由约 17.0 缩到 11.7；侧栏 SVG、favicon 与 `tray_icon.go` 同步。

## 2026-12-30 · Logo 定稿：方案 A 主体 + 只收短右下 V 形收尾

- 以方案 A 的直折线为主体（左上长臂、圆心 `D=(29.4,8.4)` 挖空、从圆心向左下的斜笔都不变），只重画右下 V 形收尾：`P3` 沿 `D→P4` 从原方案 A 的 `(27.0,19.2)` 下移到 `(23.296,22.288)`（`t=0.56`），底端 `P4=(18.5,33.2)` 不变，折返点 `P2=(14.0,27.8)` 不变；最后一段 `P3→P4` 与 `D` 共线，长度由约 16.4 缩到 11.9。完整 5 点折线：`8.7,21.2 → 29.4,8.4 → 14.0,27.8 → 23.296,22.288 → 18.5,33.2`。
- 圆点保持 `r 4.2`、挖空 `r 6.0`（环形留白 1.8）、笔触 `5.4`；试过把圆点放大到 `r 5.0 / gap 6.8` 的预览，视觉不如 `r 4.2` 平衡，未采用。
- 侧栏 SVG、favicon 与 `tray_icon.go`（托盘/任务栏 16/32px 图标）同步为同一几何。

## 2026-12-30 · 玻璃质感可调 + 更清晰的文字/按钮 + 小尺寸图标/状态圆点/空状态

- **解决字体和按钮发糊**：默认窗口不透明度提高——“标准”档亮色 `214/255`（约 84%）、暗色 `226/255`（约 89%）；文字阴影收短收紧（`0 3px 5px` 级别的向下投影），WebView 文字描边由 `.18px` 降到 `.1px`，噪点叠层降到 `.28/.30`，并去掉按钮/图标按钮上的 `backdrop-filter`；按钮/输入框/胶囊内部填充更实（亮色 `--btn-bg` .90、`--input` .86、`--pill-active` #FFF；暗色 .22、`.68`、`.30`）。
- **Settings → Appearance 新增“玻璃质感 / Glass intensity”三档**：`clear` 清澈（亮 `196` / 暗 `210`）、`standard` 标准（默认；亮 `214` / 暗 `226`）、`solid` 沉稳（亮 `230` / 暗 `240`）。切换时即时预览（`POST /api/window/action` 同时携带 `theme` 与 `glass`，由 `mistWindowApplyAppearance` 更新 `SetLayeredWindowAttributes`），保存写入 `config.json` 的 `glass` 字段，取消则恢复已保存档位；旧配置自动补默认 `standard`。
- **圆点状态化与启动动效**：侧栏 Logo 首次加载时折线绘出、圆点最后落定（`.logo.intro`，约 1.25s 后移除）；启动/停止过程中圆点脉冲（`is-busy`），连接成功后圆点变为绿色 `#158E66` 并轻微呼吸（`is-on`），停止恢复墨黑；`prefers-reduced-motion` 下全部关闭。
- **小尺寸专用版**：favicon（16px 标签页 / 17px 标题栏）与托盘 16px 图标采用更宽留白 `gap 7.0`、略粗笔触 `6.0`、圆点 `4.4`；托盘 32px 与侧栏 36px 继续使用主版（dot 4.2 / gap 6.0 / stroke 5.4）。
- **空状态与状态反馈**：列表为空时显示淡化的 Logo 水印、“还没有节点”标题与快捷提示键帽（`/`、`Ctrl K` 搜索节点；导入分享链接或 YAML）；过滤无结果时仍显示简洁文字提示。启动/停止时状态圆点切换为琥珀色脉冲（`.dot.busy`）。
- `go vet`、全量测试通过（新增玻璃档位映射与托盘小尺寸几何测试）；原生窗口实测三档 alpha：亮色 `196/214/230`、暗色 `210/226/240`，亮/暗标准档下文字、按钮与空状态清晰可读；Appearance 面板中英文显示正常。

## 2026-12-31 · 应用 Logo v12 + 线性玻璃质感 + 标题栏融合

- **Logo v12 应用到应用**：侧栏 36px、空状态水印与 favicon 统一为方案 A 完善版：断口保留小圆，小圆 `(27.07,8.4) r0.95` 与大圆 `(13.35,8.4) r4.2` 圆心同在 `y=8.4`；断口两端圆头 `r0.975`，白芯 1.5，弯钩与 V 形收尾保持 v8。`tray_icon.go` 的 32px 主图标按同一几何重写（遮罩断口 + 圆头 + 小圆），16px 继续使用简化加粗版；`tray_icon_test.go` 同步。
- **玻璃质感线性可调**：Settings → Appearance 的三档按钮改为 `0–100` 连续滑杆（默认 55，保存为 `config.json` 的 `glass_level`，越界自动钳制，旧配置自动补默认）。窗口分层 alpha 线性映射：亮色 `204..246/255`（约 80%–96%）、暗色 `214..250/255`（约 84%–98%）；页面 `--glass-t` 同步线性驱动面板/弹窗底色与 `--glass-blur`（16–40px），滑块轨道按比例填充。拖动即时预览，保存持久化，取消恢复已保存值。
- **文字/按钮的玻璃层次**：按钮、图标按钮、排序下拉、停止按钮与胶囊控件改为半透明玻璃填充 + 顶部高光 `--btn-sheen` + `backdrop-filter: blur(14px) saturate(165%)`（强调/主操作按钮保持不透明强调色）；文字与按钮填充不随档位大幅变化，窗口 alpha 下限提高并收紧文字阴影，保证清晰。面板/模态/顶栏的模糊半径随玻璃档位线性变化。
- **顶部边线融合**：`.titlebar` 改为透明无底色、无底边框、无阴影，与页面共用同一背景；`makeMistWindowBorderless` 追加 `DWMWA_BORDER_COLOR = DWMWA_COLOR_NONE` 去掉 Win32/DWM 1px 外框，窗口顶边不再出现分隔线。
- `go vet`、`go test -tags "with_utls with_clash_api" ./...` 通过；原生 WebView2 窗口实测亮/暗主题、滑动预览（暗色 55→81：alpha 234→243）、取消恢复（234）与保存 `glass_level` 生效；标题栏与顶边融合验证。

## 2026-12-31 · 修正顶部 7px 透明框、玻璃区间扩大、一键启动系统代理、订阅地址眼睛

- **顶部边线的真正来源**：上一版去掉标题栏底色/边框和 DWM border 后仍保留了用于原生缩放的 `WS_THICKFRAME`，导致客户区四边各缩进 7px（实测 `1226×806 @ +7,+7`），页面顶部留下 7px 未绘制的透明带。现在通过 `SetWindowLongPtr(GWLP_WNDPROC)` 子类化窗口，拦截 `WM_NCCALCSIZE` 让 WebView2 客户区铺满整个窗口（实测 `1240×820 @ +0,+0`），圆角仍由 DWM 裁切；缩放改由页面边缘 5px / 角落 11px 透明把手触发 `/api/window/action` 的 `resize:n|s|e|w|ne|nw|se|sw`、`resizeMove`、`resizeEnd`（Win32 端按光标位移 `SetWindowPos`，最小 720×540）。原生实测鼠标拖右边缘 1240→1120，顶部像素从 y=0 起就是页面色。
- **玻璃区间再扩大 + 文案直白**：窗口 alpha 亮色 `160..255`（约 63%–100%）、暗色 `176..255`（约 69%–100%）；面板/顶栏底色与 `--glass-blur`（10–46px）线性区间同步拉宽。滑块端点由“清澈/沉稳”改为“更透明 / 更不透明”，提示改为“0 最透明、100 完全不透明；文字与按钮保持清晰”。原生实测亮色 0/55/100 → alpha 160/212/255，取消后恢复 212；默认 level 55 对应约 83%（亮）/86%（暗）。
- **启动按钮一键生效**：`POST /api/start` 在内核启动成功后自动调用 `ensureSystemProxy()` 开启 Windows 系统代理；托盘 Start 与桌面 AutoConnect 同样处理，服务模式保持不触碰系统代理。系统代理开启失败只记录日志、不停止已启动的内核，UI 依据 `state.system_proxy` 给出提示；“System proxy”开关保留用于运行中关闭或重试，Stop 恢复原代理。新增 `server_start_test.go`（以包级变量替换注册表操作）覆盖启动即开启、Stop 恢复、开启失败仍运行。
- **订阅地址眼睛显隐完整实现**：按钮同时放置睁眼/闭眼 SVG，隐藏态显示睁眼、点击后切换为闭眼并高亮；`aria-pressed`、`title/aria-label` 与中文提示同步（显示订阅地址/隐藏订阅地址）。修复旧逻辑不换图标、`subDirty` 时无法隐藏、隐藏/显示丢失草稿的问题：新增 `subDraft` 保存原始输入，失焦或隐显不丢编辑，`更新订阅` 读取原始草稿。原生 WebView 实测“遮罩 → 闭眼显示完整 URL → 再点恢复遮罩”三态。
- `go vet`、`go test -tags "with_utls with_clash_api" ./...` 通过；本轮不再只依赖 Go 单测，补做了原生 WebView2 交互验证与像素检查。

## 2026-12-31 · 玻璃模型校正、单一系统代理开关、眼睛隐藏加固

- **修正“文字/按钮不随不透明度变淡”的错误说法**：Win32 分层窗口 alpha 作用于整窗（含文字、按钮、图标），上一版把滑杆接到整窗 alpha，降低玻璃值会连带让前景变淡。现改为窗口 alpha 固定：亮 `228/255`（约 89%）、暗 `234/255`（约 92%），只随主题切换；滑杆只线性驱动页面内部玻璃层（面板/弹窗底色 alpha、`--glass-blur` 10–46px）。原生实测滑杆 0/55/100 时分层 alpha 恒为 228，文字与按钮的合成不透明度不随滑杆变化。
- **按 glassmorphism 方法论强化层次**：恢复 WebView2 中的壁纸取色 `body::before` 极光渐变背景（此前 `body.webview::before{display:none}` 让面板 `backdrop-filter` 实际没有内容可模糊），面板/顶栏/弹窗对多层渐变做 10–46px 模糊与高饱和，叠加 1px 亮边、顶部高光、内圈亮环、柔和投影和半透明玻璃按钮，形成背景 → 渐变层 → 玻璃面板 → 控件 → 文字的层次。参考站点直接访问超时，按搜索到的该站方法论摘要实现；仍受窗口化 WebView2 无法把实时桌面模糊的限制（尝试 `ICoreWebView2Controller2` 透明背景 + DWM acrylic，窗口仍显示为不透明白底，已回退）。
- **单一系统代理开关**：侧栏移除 Start/Stop 按钮和独立 System proxy switch，只保留一个主按钮“开启系统代理 / 关闭系统代理”：开启调用 `/api/start`（启动内核并开启系统代理），关闭调用 `/api/stop`（停内核并恢复原代理）；若内核已运行但系统代理未生效则重试 `/api/sysproxy`。托盘移除 Start proxy 项，只保留 System proxy 复选项并同样一键启停；AutoConnect 仍启动并开启系统代理，服务模式不触碰系统代理。
- **订阅地址眼睛隐藏加固**：`syncSubInput()` 原先在输入框聚焦且检测到遮罩时会再次 `showSubFull()`；关闭眼睛后若焦点仍在输入框，refresh/render 可能把 URL 重新展开。现在聚焦时不再自动展开（只由 focus 事件展开），点击闭眼无条件 blur 输入框并写回遮罩值，render/定时刷新不会重新展开。原生 WebView 实测“聚焦输入框 → 点眼睛显示 → 再点输入框 → 点闭眼隐藏 → 等 7 秒刷新”保持遮罩。
- `go vet`、`go test -tags "with_utls with_clash_api" ./...` 通过；原生截图验证滑杆 0/55/100 整窗 alpha 恒为 228，眼睛显隐与定时刷新截图验证。
