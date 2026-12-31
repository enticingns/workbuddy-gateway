# 变更记录

本分支（[enticingns/workbuddy-gateway](https://github.com/enticingns/workbuddy-gateway)）的版本变更。
按日期倒序，最新在最上面。安装与升级步骤见 [README.md](README.md)。

---

## 2026-12-31：v1.17.5-panel · 按官方 5.14.2 / 5.13.4 真机抓包修复登录端点与出站头族

### 真机抓包结论（CN 5.14.2 / Global 5.13.4，全流程）

- **登录端点**：官方 CN 客户端 `POST https://www.workbuddy.cn/v2/plugin/auth/state?platform=workbuddy`
  → `authUrl=https://www.workbuddy.cn/login?platform=workbuddy&state=…`；Global 为
  `https://www.workbuddy.ai/v2/plugin/auth/state?platform=workbuddy-ai`。旧网关使用
  `copilot.tencent.com` + `platform=CLI`，且带官方登录请求不发的 `Origin`/`Referer`/
  `X-Requested-With` 与旧 UA `CLI/2.63.2 CodeBuddy/2.63.2`。
- **官方登录请求头族**：CLI 形态 UA（CN `WorkBuddy/5.14.2 WorkBuddy/5.14.2 CLI/2.191.1`、
  Global `workbuddy-ai/5.13.4 workbuddy-ai/5.13.4 CLI/2.185.0`）、`X-Client-*`、`X-Product: SaaS`、
  `X-Request-ID`、`X-Device-Token`；CN 5.14+ 另带 `X-IDE-Version` + `X-Product-Version`；
  无 bearer 时 5 个 `X-No-*: true`（Global 无 `X-No-Tenant-Id`），带 bearer 时
  `Authorization` + `X-No-User-Id/Enterprise-Id/Department-Info`；`X-Domain` 仅 state/account 带。
- **登录后取账号**：CN 官方登录后直接 `GET /v2/plugin/account`（Bearer）；Global 走
  `GET /v2/plugin/login/account?state=`。网关 `loginPoll` 保留 login/account 为主，新增
  `/v2/plugin/account` 兜底。
- **token claims 发现**：官方 CN 手机号登录与微信扫码登录签发的 token 均带
  `token_source=enterprise_switch`（`login_method=phone` / `wechat`、`azp=console`）——
  该声明是 console 登录页的固有签发形态，与登录方式无关，也不是异常会话判据；
  官方登录后所有接口（chat / report / daily-checkin / billing / growth）均正常 200。
  据此移除面板与 `login.sh` 的 enterprise_switch 告警（不再要求用户移除账号重登）。
- **出站头族漂移修复**（CN 5.14.2 / Global 5.13.4 抓包逐项对齐）：
  - 移除：`X-CodeBuddy-Request`（新客户端全量请求零命中）、`acp-connection-id`、
    chat 的 `X-Requested-With`（仅 `/v3/config` 保留）；
  - 新增：`X-Agent-Core: agent-cli`、`X-Feature-Module: task_local`（main chat）、
    `X-Auth-Method: bearer`、`X-Userinfo: base64({"uin":"<uid>","owner_uin":"<ent>","token_source":"bearer"})`
    （`owner_uin` 仅企业号带）；
  - `baggage` 扩为官方 7 段格式：`buddyId=,buddyName=,workbuddy.prompt_request_id=<trace>`,
    `workbuddy.client_send_time=<ms>`, `codebuddy.session_id=<conv>`,
    `workbuddy.client_platform=pc`, `codebuddy.conversation_request_id=<req>`, `x-agent-intent=craft`；
  - CN ≥ 5.14 全量请求（CommonHeaders / BillingHeaders / 登录）新增 `X-IDE-Version` +
    `X-Product-Version`（值=客户端版本）；chat 仅带 `X-IDE-Version`（官方 chat 无
    `X-Product-Version`）；Global 5.13.4 两个都不带（按版本门控）；
  - `internal/upstream/headers.go` 新增导出 helper（`DefaultClientVersionForRealm` /
    `DefaultCliVersionForRealm` / `DefaultApplicationNameForRealm` /
    `DefaultClientUserAgentForRealm` / `ClientVersionAtLeast` / `DeviceTokenValue`），
    面板登录与 `cmd/login` 复用同一版本源与头族。

### 代码

- `internal/panel/login.go`：CN 登录端点改为 `www.workbuddy.cn` + `platform=workbuddy`、
  Global 改为 `platform=workbuddy-ai`；`doJSON` 改按 realm 注入官方登录头族；
  `loginPoll` 新增 `/v2/plugin/account` 兜底；移除 enterprise_switch 告警。
- `cmd/login/main.go`：同步新端点、platform 与官方登录头族；poll 账号兜底同上。
- `internal/upstream/headers.go` / `client.go`：出站头族同步（见上）。
- `login.sh`：移除 enterprise_switch 告警；`README.md`、测试同步更新；版本号升至 `1.17.5-panel`。

---

## 2026-12-31：v1.17.4-panel · 客户端版本同步到 CN 5.14.2 / CLI 2.191.1、国际 5.13.4 / CLI 2.185.0

### 版本核对（官方更新接口为准）

| | CN | 国际 |
|---|---|---|
| 桌面端 | 5.13.2 → **5.14.2**（`5.14.2.47758149-37286fcc`） | 5.12.3 → **5.13.4**（`5.13.4.47406245-82cc282b`） |
| 内嵌 CLI | 2.185.0 → **2.191.1** | 2.181.0 → **2.185.0** |
| commit | `37286fcc2f08c56efb9843e864fdaa3db7d547d6` | `82cc282b2b5e822760b39059de5cc49f834915c5` |
| 上报 `releaseDate` | `1798454610358` | `1798101950150` |

- 官方 `saas/version.json` 的 `stable` 仍分别写 5.13.2 / 5.12.3（CN `gray.latest=5.14.2`，
  ratio=50，且账号在更新接口可拿到 5.14.2）；客户端自动更新走 `/v2/update`：
  CN 带账号 `x-user-id` 返回 5.14.2，国际（`www.workbuddy.ai/v2/update`）对 5.12.3 返回 5.13.4。
- 两个安装包 SHA256 与更新接口 `sha256hash` 逐位一致，本地已完成 CN 5.14.2、国际 5.13.4 静默升级
  （`D:\workbuddy cn\versions\5.14.2`、`D:\workbuddy ai\versions\5.13.4`，注册表版本同步更新）。
- 安装包解包核对：`product.json` 的 `genieVersion` / `commit` / `date` 与上表一致；
  `cli/package.json` 的 `version` 为 2.191.1 / 2.185.0；两端 Electron 均为 `37.10.3-47`，
  Node 仍为 v22.21.1；CLI 内 openai SDK 仍为 `7.39.0`。
- 桌面壳 `buildVlmGatewayHeaders`（`WorkBuddy/<ver> WorkBuddy/<ver> CLI/<cli>`）与
  CLI 出站头族（`X-Client-*`、会话头、B3/traceparent/baggage、`x-stainless-*`）与上一版一致，
  无新增/删除头。

### 代码

- `internal/upstream/headers.go`：CN 默认改为 `5.14.2` / CLI `2.191.1`；国际改为 `5.13.4` / CLI `2.185.0`。
- `internal/upstream/desktop.go`：两域 `commit` / `releaseDate` 换成新版本值。
- 同步更新 `headers_test.go`、`desktop_test.go`、`useragent_test.go`、`shortua_test.go`、
  `README.md` 与配置注释；版本号升至 `1.17.4-panel`。

---

## 2026-12-27：v1.17.3-panel · 面板登录链接按「个人账户 / 企业用户」拆分（CN / Global 四入口）

- 添加账号弹窗改为 CN / Global 两个分区，每个分区提供「生成个人账户登录链接」与
  「生成企业用户登录链接」。
- 登录链接统一追加 `force_login=1`（强制走登录表单，不复用浏览器现有会话，避免企业切换
  上下文自动签发）；企业用户链接追加 `force_login_type=sso`（SSO 企业域名/企业邮箱登录页）。
- 个人账户链接：CN 用 `force_login_type=phone`（手机号登录）、Global 用 `force_login_type=email`
  （邮箱登录）。实测微信登录（`login_method=wechat`）签发的 token 带
  `token_source=enterprise_switch`，oneid 手机号/邮箱登录才是普通个人会话。
- `POST /panel/api/login/start` 新增 `login_type`（`personal` / `enterprise`，缺省 `personal`），
  `login/poll` 返回 `login_type`；新增 `decorateLoginURL` 测试。

---

## 2026-12-26：v1.17.1-panel · 修复新账号/会话吊销后持续 401（401 自动刷新 + 终态立即禁用）

### 版本核对：两域 stable 均无更新

| | CN | 国际 |
|---|---|---|
| 桌面端 stable | 5.13.2（`5.13.2.46730741-396a5079`，与代码一致） | 5.12.3（`5.12.3.45607466-0c00400a`，与代码一致） |
| 内嵌 CLI | 2.185.0 | 2.181.0 |
| gray.latest | 5.14.1（ratio=5，未全量，不跟进） | 5.12.3（ratio=100，与 stable 一致） |

本地已安装的 CN 5.13.2 解包核对：`product.json` 的 `genieVersion=5.13.2` /
`commit=396a5079cb16c7d9d49ab5d5883f41eebff8c92c` / `date=2026-12-16T13:08:03.995Z`，
`cli/package.json` 的 `version=2.185.0`，与 `headers.go` / `desktop.go` 常量逐位一致；
国际线 stable 仍为 5.12.3 / CLI 2.181.0。本轮无需改版本常量。

### 问题：新账号登录成功，但使用后持续 401

现场（生产网关）：

- 新账号 A 通过面板登录成功，但浏览器处于企业切换上下文，token 带
  `token_source=enterprise_switch`、`domain=www.codebuddy.cn`；登录后约 10 小时上游吊销会话，
  chat 返回 APISIX `401 Authorization Required` HTML，keepalive 刷新返回
  `12153 invalid_grant: refresh token revoked`。
- 旧账号 B 同样在 12-24 被上游吊销 refresh token，之后 chat/签到/余额/任务全部 401。
- 网关侧三个缺口：
  1. `Classify` 把 401 HTML 归为 `ErrClient`（只换号不罚），死号留在池里被反复选中；
  2. 聊天/搜索/任务路径只在 `NeedsRefresh` 时刷新，access token 的 `expiresAt` 还在 2027-01，
     401 时不会尝试 refresh；
  3. keepalive 的 12153 要连续 3 次（每天一次）才禁用，`invalid_grant/revoked` 这种终态也要等 3 天。

### 修复

- **错误分类**：新增 `ErrUnauthorized`（401 未带 sessionDead 标记）；`sessionDeadMarkers` 补
  `invalid_grant` / `refresh token revoked` / `refresh token is invalid`（大小写不敏感）。
- **401 自动刷新重试一次**：`ChatStreamContext`、`Search`、`doJSONAuth`（billing/growth/tasks/
  school/desktop/profile/global models 等全部带账号凭证的请求）在 401 时强制 `RefreshToken`
  并重建 Authorization 头重试同号；刷新成功即恢复，不浪费一次轮转。
- **终态立即禁用**：refresh 返回 `invalid_grant/revoked`（或账号无 refreshToken）时，
  handler / scheduler（签到、余额、活跃、旅行、连登、补偿、夜猫子）/ panel（签到、余额、
  导入、登录后首刷）立即 `Disable("12153 session dead")`；keepalive 对终态首次即禁用，
  普通 12153 仍保留连续 3 次阈值（防误杀）。
- **刷新成功但重试仍 401** → `ErrUnauthorized` → handler 禁用（reason `upstream 401 unauthorized`）。
- **登录提示**：面板登录响应新增 `warning` 字段，企业切换会话在「已添加」提示中显式告警；
  `login.sh` 同步打印告警。
- **企业切换会话提示增强**：登录弹窗检测到 `warning` 时不再 1.6s 自动关闭，改为常驻警示框
  （需手动关闭）；账号列表对企业切换会话账号打「企业切换」标记（`enterprise_session`）；
  handler 禁用 session dead / 401 账号与 refresh 失败时输出日志，便于面板日志直接定位。
- **测试**：新增 `auth_refresh_test.go`（401 刷新重试/终态失败/chat/search）、handler 401 三态
  测试、keepalive 终态立即禁用测试；更新 401 分类与 travel 401 期望。

---

## 2026-12-19：v1.17.0-panel · CN 客户端同步到 5.13.2 / CLI 2.185.0

本轮只有**国内线**更新；国际线清单仍是 5.12.3，不动。

| | CN | 国际 |
|---|---|---|
| 桌面端 | 5.12.3 → **5.13.2**（`5.13.2.46730741-396a5079`） | 5.12.3（`5.12.3.45607466-0c00400a`，无更新） |
| 内嵌 CLI | 2.181.0 → **2.185.0** | 2.181.0 |
| commit | `396a5079cb16c7d9d49ab5d5883f41eebff8c92c` | `0c00400aa0ad242b3dee2db21d6260361b230804` |
| date（UTC） | `2026-12-16T13:08:03.995Z` | `2026-12-04T05:19:57.057Z` |
| 上报 `releaseDate` | `1797426483995` | `1796361597057` |

核对方式（不依赖抓包）：

- CN 清单 `win32-x64-user.stable = 5.13.2.46730741-396a5079`；安装包 SHA256
  `b0d42262…` 与清单 `stable.hashes.exe` 逐位一致；
- 安装包内 `resources/app.asar.unpacked/cli/product.json` 取 `genieVersion` / `commit` / `date`，
  同级 `cli/package.json` 取 `version`（CLI `2.185.0`）；
- `releaseDate` = `date`（UTC）的毫秒 epoch，沿用既有口径。

### 头族核对：无协议层变化

- 桌面壳 `buildVlmGatewayHeaders` 与 5.12.3 一致：
  `User-Agent: [WorkBuddy/<ver>, WorkBuddy/<ver>, CLI/<cli>]`，`X-IDE-*` / `X-Private-Data` /
  `X-Agent-Intent` / `X-Agent-Purpose` / `X-Conversation-*` / `acp-connection-id` 全部保留；
- 内嵌 CLI 的 `X-Stainless-Package-Version` 仍为 `7.39.0`；
- Electron `37.10.3-43` → `37.10.3-47`，实测其 Node 仍是 **`v22.21.1`**，
  `X-Stainless-Runtime-Version` 不变。

### 代码变更

- `internal/upstream/headers.go`：CN 默认改为 `5.13.2` / CLI `2.185.0`；国际保持 `5.12.3` / `2.181.0`。
- `internal/upstream/desktop.go`：CN `commit` / `releaseDate` 换成 5.13.2 值；国际不变。
- 测试期望同步（`headers_test` / `useragent_test` / `desktop_test` / `shortua_test`）。
- 顺带修复 `TestModelsEndpoint` 依赖真实上游（假 token 被上游 401 后必挂）的问题：
  改用 fake 上游固定模型目录，测试不再依赖外网。
- README 版本表与说明更新；`appVersion` → `1.17.0-panel`。

> 说明：本轮未做真机抓包，结论来自官方清单 + 安装包解包比对。

---

## 2026-12-09：v1.16.0-panel · 两域客户端同步到 5.12.3 / CLI 2.181.0

两域本轮**同版本**：桌面端 `5.11.3`(CN) / `5.11.4`(intl) → 两域均为 **`5.12.3`**，
内嵌 CLI `2.176.0` → **`2.181.0`**。

| | CN | 国际 |
|---|---|---|
| 桌面端 | **5.12.3**（`5.12.3.45538627-ecf7b820`） | **5.12.3**（`5.12.3.45607466-0c00400a`） |
| 内嵌 CLI | **2.181.0** | **2.181.0** |
| commit | `ecf7b820832c1ea9d8139651012fe64f67514636` | `0c00400aa0ad242b3dee2db21d6260361b230804` |
| date（UTC） | `2026-12-02T17:49:27.233Z` | `2026-12-04T05:19:57.057Z` |
| 上报 `releaseDate` | `1796233767233` | `1796361597057` |

核对方式（不依赖抓包）：

- 两域 `win32-x64-user.stable` 清单版本分别为 `5.12.3.45538627-ecf7b820` /
  `5.12.3.45607466-0c00400a`；下载到的两个安装包 SHA256
  （`490454c9…` / `fd51dec3…`）与清单 `stable.hashes.exe` **逐位一致**；
- 安装包内 `resources/app.asar.unpacked/cli/product.json` 取 `genieVersion` / `commit` / `date`，
  同级 `cli/package.json` 取 `version`（CLI `2.181.0`）；
- `releaseDate` 口径 = `date`（带 Z 的 UTC）的毫秒 epoch。该口径用上一轮 5.9.4 的
  `date=2026-10-29T15:46:44.029Z` ↔ 上报值 `1793288804029` 反查验证，逐位吻合。

### 头族核对：无协议层变化，只有 SDK 指纹版本

5.12 安装包内逐个比对网关仿真的头族，**没有增删**：

- 桌面壳 `buildVlmGatewayHeaders` 仍是
  `User-Agent: [WorkBuddy/<ver>, WorkBuddy/<ver>, CLI/<cli>]`（chat 首段恒 `WorkBuddy`），
  `X-IDE-*` / `X-Product=SaaS` / `X-Private-Data` / `X-Agent-Intent` / `X-Agent-Purpose` /
  `x-requested-with` / `X-Conversation-*` / `acp-connection-id` 全部保留；
- 通用 REST 拦截器仍按 `applicationName/productVersion` + `platform/platformVersion` + 扩展段
  组装 UA，即非 chat RPC 首段跟随 `applicationName` 的规则未变；
- 内嵌 CLI 的 openai-node `X-Stainless-*` 头族仍在，**唯一实质变化**是
  `X-Stainless-Package-Version` 由 `6.25.0` 升到 **`7.39.0`**；
- Electron 版本两轮都是 `37.10.3-43`（与 5.11.4 安装包逐字相同），故
  `X-Stainless-Runtime-Version` 仍取 `v22.21.1`，未动。

### 代码变更

- `internal/upstream/headers.go`：默认版本改为 CN/global 均 `5.12.3`、CLI 均 `2.181.0`；
  `stainlessPackageVersion` `6.25.0` → `7.39.0`。
- `internal/upstream/desktop.go`：两域 `commit` / `releaseDate` 换成 5.12.3 值。
- 测试期望同步（`headers_test` / `useragent_test` / `desktop_test` / `shortua_test`）。
- README 版本表与「跟随官方版本」一节更新（含「改配置不影响 commit/releaseDate 指纹」的说明）。

> 说明：本轮未做真机抓包，结论来自官方清单 + 安装包解包比对。若后续发现上游对 5.12
> 有新的通道校验，再按既有流程补一轮抓包复核。

---

## 2026-11-21：v1.15.0-panel · 国际客户端 5.9.4 → 5.11.4 的抓包复核 + UA 首段/链路头对齐

国际线这次跳了两档：桌面端 **5.9.4 → 5.11.4**，内嵌 CLI **2.165.0 → 2.176.0**（与国内线同版本）。
国内线仍是 **5.11.3 / CLI 2.176.0**，清单无更新，只做了一轮复核。两域各重抓一轮
（intl `captures_mitm/20261121-221149`、CN `captures_mitm/20261121-223850`），
chat 头族逐项比对后协议层有五处要跟进。

### 版本身份：两域仍不同轨，各自跟各自清单

| | CN | 国际 |
|---|---|---|
| 桌面端 | 5.11.3（`5.11.3.43806934-ecace0f7`，无更新） | **5.11.4**（`5.11.4.44121853-0026dff0`） |
| 内嵌 CLI | 2.176.0 | **2.176.0** |
| commit | `ecace0f7028166695994300182295329b8b95449` | `0026dff06ce8414140e6f2fa731049855c3ecc6f` |
| releaseDate | `1794502175226` | `1794788262903`（UTC）→ 上报值 `1794817062903` |

判定依据：两域各自的官方清单 `/workbuddy/saas/version.json` 的 `win32-x64-user` 段，
加安装包内 `resources/app.asar.unpacked/cli/product.json`（`genieVersion`/`commit`/`date`）
与同级 `cli/package.json`。国际安装包 SHA256 `38841a16…496441c` 与清单
`win32-x64-user.stable.hashes.exe` 逐位一致，说明拿到的就是官方最新构建。
`headers.go` 默认值改为 CN `5.11.3` / 国际 `5.11.4`（CLI 两边都是 `2.176.0`），
`desktop.go` 的国际 `commit` / `releaseDate` 同步。

### 抓包复核：chat 头族 42 项逐条对齐

国际 chat（3 条，`POST /v2/chat/completions`）与网关改后出站**逐项一致**（不含传输层
`Host`/`Content-Length`/`Accept-Encoding`/`Connection`/`Content-Encoding` 5 项）：

| 项 | 官方 5.11.4 实测 | 处理 |
|---|---|---|
| `User-Agent`（chat） | `WorkBuddy/5.11.4 workbuddy-ai/5.11.4 CLI/2.176.0` | **不变**：首段仍是 `WorkBuddy` |
| `User-Agent`（`/v2/report`、`/portal/*`） | `workbuddy-ai/5.11.4 workbuddy-ai/5.11.4 CLI/2.176.0` | 新增 `desktopRPCUAFor`：5.11 起非 chat RPC 首段取 `applicationName` |
| `X-Client-Version/Platform/Product` | `5.11.4` / `windows` / `workbuddy-ai` | 门控未改，版本跨过 5.11 后自动下发（国际线首次带上） |
| `X-No-Enterprise-Id` | **官方一条都不带**（intl 5.8.4 / 5.9.4 / 5.11.4 三轮 + CN 5.11.3 本轮） | 两域都不再伪造该头；账号真带 `EnterpriseID` 时仍透传 `X-Enterprise-Id` |
| `X-B3-ParentSpanId` + `b3` 第 4 段 | 必发，父 span 同会话恒定 | 补上（父 span 取会话级 `convReqID[:16]`） |
| `/v2/report` 的 `X-Client-*` / `X-Device-Token` | 都带 | 补进 report 路径 |
| `/v2/report` 的 `X-Request-ID` | 32 位 hex，逐请求新值 | 由 `deriveID+纳秒` 改为消息级 32 hex |

其余取值（`baggage` / `traceparent` / `X-Conversation-*` / `X-Root-Request-ID` /
`x-stainless-*` / `acp-connection-id` / `X-Agent-*` / `X-IDE-*` / `X-Private-Data`）
与抓包一致，零改动。

### 顺带修正：billing UA 的版本按 realm 取

`billingUAFor` 之前用 `clientVersion()`（恒为 CN 默认值）拼 `WorkBuddy AI/<ver>`，
两域版本同轨时看不出来，这次 CN 5.11.3 / 国际 5.11.4 分叉就会让国际号的 billing 请求
自述 5.11.3。改为 `clientVersionFor(a)`，与 chat/report 同源。

### 国内线复核（版本不变，头族两处对齐）

CN 5.11.3 抓包（启动期 158 条，含 3 条 chat）确认 `/v2/report` 的 `ideVersion=5.11.3`、
`commit=ecace0f7…`、`releaseDate=1794502175226`、`X-Client-*` 三头与现有常量逐位一致；
UA 两段都是 `WorkBuddy`，`desktopRPCUAFor` 对国内线是恒等变换。
CN chat 头族（不含传输层 5 项共 42 项）与网关改后出站**逐项一致**，其中两处属于本轮修正：
官方 CN chat **也不发** `X-No-Enterprise-Id`（原先国内号会伪造），且同样**必发**
`X-B3-ParentSpanId`（`b3` 单头带第 4 段）。

### 实测附注（只归档，不改代码）

| 观测 | 结论 |
|---|---|
| 国际 5.11.4 启动期 57 条请求全带 `X-Client-*` | `>= 5.11` 的版本门控按预期生效，未改一行判定 |
| 同一客户端内 UA 分四种（`WorkBuddy/…`、`node`、`axios/1.16.1`、空） | 属不同子进程/子客户端，网关只仿真 chat 与桌面 RPC 两条主路径 |
| SSE `usage` 键集与 11-16 一致；`normalizeFrame` 仍丢 `logprobs`/`extra_fields` | 非身份常量，维持现状 |

---


国内客户端从 5.9.3 升到 5.11.3（内嵌 CLI 2.165.0 → 2.176.0），国际线仍停在 5.9.4 / CLI 2.165.0。
两域各重抓一轮（CN `captures_mitm/20261116-091004`：340+ 条请求、7 条 `POST /v2/chat/completions`、
610 帧；intl `captures_mitm/20261116-103424`：1 条 chat、34 帧），协议层只有下面三处需要跟进。

### 版本身份：两域不同轨，不是「都升到最新」

| | CN | 国际 |
|---|---|---|
| 桌面端 | **5.11.3**（`5.11.3.43806934-ecace0f7`） | 5.9.4（`5.9.4.42593613-fa0a0901`） |
| 内嵌 CLI | **2.176.0** | 2.165.0 |
| commit | `ecace0f7028166695994300182295329b8b95449` | `fa0a0901906addaa1a4259f6df347388a5563ded` |
| releaseDate | `1794502175226` | `1793288804029` |

判定依据是两域各自的官方清单 `/workbuddy/saas/version.json` 的 `win32-x64-user` 段，加上安装包
`resources/app.asar.unpacked/cli/product.json`（`genieVersion`/`commit`/`date`）与同级 `cli/package.json`。
同一时刻国内线下发 5.11.3、国际线下发 5.9.4；国际安装包 SHA256 `6ff4be43…` 与清单
`win32-x64-user.gray.hashes.exe` 逐位一致，说明下载到的就是官方最新构建，没有更多可升。

两域 `applicationName`（`WorkBuddy` / `workbuddy-ai`）与数据目录（`.workbuddy` / `.workbuddy-ai`）
都不同，**不能拿国内安装包去装国际版**——那会把两个身份和用户材料混成一份。

`headers.go` 默认值改为 CN `5.11.3` / CLI `2.176.0`（国际保持 `5.9.4` / `2.165.0`），
`desktop.go` 的 CN `commit` / `releaseDate` 同步——现在与 `v2/report` 实测值逐位一致，
不再出现「UA 说 5.11.3、上报体说 5.9.3」的漂移。

### 新增头族：`X-Client-Version` / `X-Client-Platform` / `X-Client-Product`

| 头 | intl 5.9.4 | CN 5.11.3 |
|---|---|---|
| `X-Client-Version` | ✗ | ✓ `5.11.3` |
| `X-Client-Platform` | ✗ | ✓ `windows` |
| `X-Client-Product` | ✗ | ✓ `WorkBuddy` |

CN 侧是**全量请求**命中（chat / report / portal / mcp / billing 300+ 条），intl 侧零命中
（本批 63 条 + 11-08 基线 154 条）。

实现分两处：`CommonHeaders`（chat 走 `ChatHeaders` → common；refresh 也走 common）与
`BillingHeaders`（billing/portal 不走 common，单独注入）。判定条件是**客户端版本 ≥ 5.11**，
不按域硬编码——国际线将来跟到 5.11+ 会自动带上，不用再改这里；版本号解析失败时选择不发
（宁可少一个头，也不发出自相矛盾的身份）。产品段与 UA 第二段同源（CN `WorkBuddy` /
global `workbuddy-ai`），平台段恒 `windows`（与 `x-stainless-os` 同源）。

单测：`TestXClientHeadersGatedByVersion`（CN 带 / intl 不带 / intl 显式抬到 6.0.0 时带且产品段跟随
applicationName / 低版本 5.10.9 不带 / billing 域同样注入）+ `TestClientVersionAtLeast` 覆盖解析边界。

### 其余实测差异（只归档，不改代码）

| 观测 | 结论 |
|---|---|
| 请求体键集 11 → 12，新增 `cache_retention`（本次值 `long`） | 客户端侧参数，网关透传，不合成 |
| `max_tokens` 64000→128000、`temperature` 0.9→1、`reasoning_effort` high→max | 随模型/会话变化，不是身份常量，不写死 |
| SSE `usage` 键集与 11-08 一致（14 键，本次无 `original_credit`） | `reqlog` 归档对未知非空键透传，零改动 |
| `X-Device-Token` 在 CN 5.11.3 上出现（11-08 的 CN 5.9.3 不发） | 网关仍「有则发」；CN 凭证通常没有该 token，本轮不伪造 |
| `x-stainless-*` 七头、`acp-connection-id`、`baggage`、`X-Agent-Runtime`、会话头族 | 与 11-08 完全一致，形状无变化 |

### 国际版补抓成功：头族与 11-08 基线**逐项一致**

首轮抓包失败后（原因见下），修好出口并补齐信任链，国际版 chat 补抓成功
（`captures_mitm/20261116-103424` 的 `0073_POST_v2_chat_completions.json`，200 / 34 帧）：

| 项 | 结果 |
|---|---|
| chat 头数 | 44（与 11-08 基线**完全相同**，added/removed 都是空集） |
| UA | `WorkBuddy/5.9.4 workbuddy-ai/5.9.4 CLI/2.165.0`（= 网关 global 默认值） |
| `X-Client-*` 三头 | **全部缺失**（证实 `>= 5.11` 的版本门控是对的，intl 5.9.4 不该发） |
| `X-Private-Data` / `X-Domain` / `X-Product` | `true` / `www.workbuddy.ai` / `SaaS` |
| `X-Device-Token` | 有（23 字符，intl 一直如此） |
| 请求体键集 | 8 个（本轮无 `reasoning_effort`/`reasoning_summary`/`verbosity`，属按模型下发的可选参数，不是身份差异） |
| SSE `usage` | 14 键，与 CN 5.11.3 同一集合（无 `original_credit`） |

结论：**国际侧不需要改代码**，现有 global 默认值（5.9.4 / 2.165.0）与真机一致。

### 抓包环境补遗（CN / intl 两侧）

1. DSH 运行时的 Python 缺 `cryptography`，`pip install cryptography` 之后 `wb_mitm_capture.py` 才能
   起 MITM（否则 `ModuleNotFoundError`，代理直接退出）。
2. CA 只需 `certutil -user -addstore -f root ca\ca.crt.pem` 导入**当前用户**根
   （`Import-Certificate` 在非交互上下文会因「此操作中不允许使用 UI」失败）；CLI 侧靠
   `NODE_EXTRA_CA_CERTS` 即可，无需管理员权限、也不必再往 `LocalMachine\Root` 装。
3. 客户端的代理取自 `~/.workbuddy{,-ai}/settings.json` 的 `http.proxy`（不是环境变量），
   抓包期间要把它指向 `127.0.0.1:8888`，抓完还原；本轮备份为
   `settings.json.bak-versioncheck-20261116-090402`。**注意**：`certutil -user -delstore` 删除根证书会弹
   UI 确认框，非交互会话里会一直挂着——收尾时得人工点一下。
4. **发 chat 的是 CLI 子进程，且它是 `envCount=0` 启动的**（`[SandboxCLIClient] cmd=RunExecutable |
   envCount=0`）：`HTTPS_PROXY` / `NODE_EXTRA_CA_CERTS` / `ACC_PRODUCT_CONFIG_PATH` 都传不进去。
   国际版能抓到的关键是三件事同时满足：客户端 `settings.json` 的 `http.proxy` 指向 MITM、
   `WORKBUDDY_CONFIG_DIR` 指到 **ASCII 路径 junction**（`D:\wbcfg-ai`）且其中预生成含抓包 CA 的
   `system-ca-bundle.pem`（BoringSSL 窄字符 fopen 打不开中文路径）、以及本机能直连上游。
   实测把磁盘 `product.json` 的 endpoint 改到明文代理**只覆盖 renderer/daemon，抓不到 chat**。

---

## 2026-11-08：v1.14.1-panel · 真机抓包复核（两域 chat 头族 + SSE 帧）+ `X-Domain` 对齐 Host

两端客户端升级后重抓一轮（intl 5.9.4 / CN 5.9.3，`captures_mitm/20261108-103322`，
两域各 1 条 `POST /v2/chat/completions`，286 / 257 帧）。装机构建与 11-02 基线同 commit
（intl `fa0a0901` / CN `d4692421`，`releaseDate` 逐位一致），官方 `/v2/update` 对两端当前
版本均返回 **204**，因此协议层只发现下面两处需要跟进。

### 头族：`baggage` / `X-Agent-Runtime` 不再是 CN 专属

| 头 | intl 5.8.4 | intl 5.9.4 | CN 5.9.3 |
|---|---|---|---|
| `baggage` | ✗ | ✓ | ✓ |
| `X-Agent-Runtime` | ✗ | ✓ | ✓ |

- `headers.go` 去掉「仅 CN」分档，两域都发；`headers_test.go` 断言同步。
- 其余头族差异只有 realm 固有项：UA 平台段/版本、`X-Domain`、`X-IDE-Version`、
  `X-Private-Data`（intl `true` / CN `false`），以及 `X-Device-Token`（**intl 有、CN 无**，
  属既有 [B] 待评估项，本次不动）。
- 请求体键集与 11-02 完全一致（11 个键），无新增。

### 桌面指纹：`desktop.go` 还是 5.9.2 的老值

`v2/report` 事件体的 `ideVersion`/`extVersion`/`commit`/`releaseDate` 与 `X-IDE-Version`
一直停在 `5.9.2 / 5f969292… / 1789036585355`，与已按 realm 对齐的 UA 自相矛盾。改为按
realm 取值：

| | CN | global |
|---|---|---|
| 桌面端 | 5.9.3 | 5.9.4 |
| commit | `d46924219e79332f49c37ccebf27292f87001b19` | `fa0a0901906addaa1a4259f6df347388a5563ded` |
| releaseDate | `1793093050922` | `1793288804029` |

UA 改走 `c.userAgent(a)`、`X-IDE-Version` 改走 `c.clientVersionFor(a)`，不再有独立常量。

### SSE 帧：usage 新增两个字段（暂未纳入统计）

帧骨架与 11-02 一致（`logprobs:null` / `extra_fields:null` / `function_call:{name:"",arguments:""}`
空占位 / `tool_calls:[]` / `finish_reason:""` 等噪声形态不变）。`usage` 从 13 键增至 15 键：

- **`original_credit`**（float，本次 `0.31`，而 `credit` 为 `0`——免费模型下原价成本仍下发）；
- **`quota`** `{model, percent, reset_at, shared_models}`（按模型的额度与重置时间）。

`normalizeFrame` / `normalizeUsageCacheAliases` 对未知非空键是透传，客户端侧无损。
处理方式选「只加观测、不动计费口径」：`reqlog` 归档新增两个字段

- `original_credit` / `original_credit_known`：原价成本（免费模型下 `credit=0` 时它仍 >0）；
- `quota_reset_at`：额度重置时间（Unix 秒，上游以字符串下发，解析失败按缺失处理）。

积分统计仍以 `credit` 为准（零回归）；`original_credit` 只进归档供成本分析。

### 文档/工具口径

README 默认值改 `5.9.3 / 5.9.4` + `2.165.0 / 2.165.0`；`cmd/server/config.go` 注释、
`wb_identity_verify.py` 的 `OFFICIAL_UA` 同步。

### 抓包方法补遗（本轮踩到的两个坑）

1. **CA 必须进 `LocalMachine\Root`**：CLI 的信任链来自 `<configDir>\system-ca-bundle.pem`，
   该文件由系统根证书导出，只装 `CurrentUser\Root` 时里面没有抓包 CA → CLI 握手直接断
   （MITM 侧 `UNEXPECTED_EOF_WHILE_READING`，客户端表现为「Network connection failed」）。
2. **bundle 要预生成**：客户端只在文件**已存在**时才把 `NODE_EXTRA_CA_CERTS` 注入 CLI
   （`system_ca_bundle.n(configDir)` 为真才注入），缺失时只是异步补生成，赶不上本次 spawn。
   另外 `<configDir>` 必须是 ASCII 路径（BoringSSL 窄字符 fopen），故 `D:\wbcfg` 之类的
   junction 仍是必需的（见 `docs/CN真机出站身份-20261028.md` §6.1）。

### 修复：CN 域 `X-Domain` 未跟随 `Host`（一致性修正）

线上出现偶发 `400 / code 11-128`「Illegal API invocation from an unapproved channel」，
排查过程中先发现一处与官方形态不符的头部差异，已修（**但不是该错误的根因**，根因见下一节）。

| | 官方真机 | 网关（修复前） |
|---|---|---|
| 请求目标 | `Host: www.workbuddy.cn` | `Host: www.workbuddy.cn`（`cn.chat_base`） |
| 身份头 | `X-Domain: www.workbuddy.cn` | **`X-Domain: www.codebuddy.cn`** |
| 一致性 | ✅ `X-Domain == Host` | ❌ 两者不同域 |

- 官方不变式是 **`X-Domain == Host`**（本次两域 chat 抓包均如此）；
- 旧实现 `realmDomain()` 优先取**登录时落盘的 domain**。国内账号落盘的是历史登录域
  `www.codebuddy.cn`，而 `cn.chat_base` 指向 `www.workbuddy.cn`；
- 国际机账号落盘域与 global chat base 同为 `www.workbuddy.ai`，不存在该差异。

**改动**：

- `headers.go`：`realmDomain()` → `realmDomainFor(a, base)`，优先级改为
  **本次 base 的 host** > 账号落盘 domain > realm 常量兜底（`base` 为空时与旧实现完全一致，
  单测零回归）；chat（`CommonHeaders`）用 `chatBase`、billing（`BillingHeaders`）用 `billingBase`。
- `client.go`：`v3ConfigDomain` 同步改为 host 优先。
- `headers_test.go`：新增 `TestXDomainFollowsHost`（4 个分档用例）。

### 待跟进：`11-128` 的真实根因在 **system prompt**，不在头部

升级到含上述修复的版本后，同一条错误在**冷启动首条请求**上依然复现（同一账号、同一组头），
因此可以确定与头部无关。关键证据：

| 观测 | 结论 |
|---|---|
| 同账号、同头部，仅把 system prompt 换成网关的中性提示词重试 → `200` | 触发条件在**请求体（system prompt）**里 |
| 每条错误都发生在容器重启后的**第一条** chat 请求 | 与「进程内状态」相关（见下） |
| 触发后当日不再复现 | 网关已切到降级提示词 |

机制：该部署 `prompt.mode = "passthrough"`，客户端自己的 system prompt 原样透传给上游；
上游通道校验判定其为非官方通道 → `11-128`。网关既有兜底 `degradeGate` 会把 system prompt
换成中性 `prompt.Degraded` 重试并成功，但**降级状态是进程级且持续到次日 00:00 CST**：

- 好处：一天只撞一次；
- 代价：**降级期内所有请求的 system prompt 都被替换成中性提示词**（客户端自定义指令当日起失效），
  且状态不落盘，重启即清零 → 每次重启都会重新撞一次。

### 处理：按账号安全优先，两台部署切 `prompt.mode = custom`

账号安全的判断标准不是「这次请求别失败」，而是「上游别把这条 token 记成非法调用」。
按这个口径对比三条路：

| 方案 | 上游看到的 `11-128` | 账号安全 | 代价 |
|---|---|---|---|
| **`custom`（网关注入 system prompt）** | **0 次**（触发条件消失） | 最好 | 客户端自定义 system 指令不再上传 |
| 缩小降级作用域（按账号/模型） | 更多次（每个账号/模型各撞一次） | 更差 | 信号分散但总量更大 |
| 维持现状（全局降级到零点） | 每次重启 1 次，落在随机账号 | 一般 | 当日 prompt 被换，重启即复现 |

`prompt.Rewrite` 在 custom 模式下会**删除全部 system/developer 消息**并头部插入网关自己的
system prompt，客户端原文不再进入请求体 —— 触发条件从源头消失。

已在国内 / 国外两台部署执行（config 备份 `config.json.bak-<时间戳>`，改完重建容器）：

| | 结果 |
|---|---|
| 国内 | `custom` 后连打 6 条 stream → 6/6 `200`，`11-128` **0**、`content_blocked` **0** |
| 国外 | `custom` 后连打 4 条 stream → 4/4 `200`，`11-128` **0**、`content_blocked` **0** |

回滚：还原 `config.json.bak-*` 后 `docker compose -f docker-compose.ghcr.yml up -d --force-recreate`。

> 代码默认仍是 `passthrough`（不改默认，避免影响其它部署）；README 已补「按账号安全选
> `prompt.mode`」的说明，并修正了此前把默认值写成 `custom` 的文档错误。

---

## 2026-11-02：跟进客户端 5.9.4（global 轨版本号）

官方国际版桌面端已从 5.8.4 升到 **5.9.4**，内嵌 CLI 从 2.161.0 升到 **2.165.0**，网关默认出站身份同步跟进。

| | CN | global |
|---|---|---|
| 桌面端 | 5.9.3（不变） | **5.8.4 → 5.9.4** |
| 内嵌 CLI | 2.165.0（不变） | **2.161.0 → 2.165.0** |
| UA 第二段 | `WorkBuddy` | `workbuddy-ai`（不变） |

核对方式（不依赖抓包）：

- 两个安装包的 `resources/app.asar.unpacked/cli/product.json`：CN `genieVersion=5.9.3`、intl `genieVersion=5.9.4`；
  `applicationName` 分别是 `WorkBuddy` / `workbuddy-ai`（**未变**，所以 UA 第二段不动）；
- 内嵌 CLI 的 `cli/package.json`：两边都是 `@genie/agent-cli 2.165.0`；
- 官方更新接口 `GET /v2/update?platform=workbuddy-win32-x64-user&version=<当前版本>`：
  对 CN 5.9.3 与 intl 5.9.4 **均返回 204**（已是最新，没有更高版本）。

行为未变（静态核对 intl asar）：`X-Private-Data` 仍恒 `true`；`baggage` / `X-Agent-Runtime`
仍只出现在 CN 档（intl asar 内搜不到该字符串）。

**升级注意**：`config.json` 里若显式写过 `upstream.client_version` / `cli_version`，会覆盖新默认值，
需要清空或改成 `5.9.4` / `2.165.0` 才生效。

---

## 2026-10-28：出站身份对齐官方实测值（真机抓包驱动）

### 背景：之前的身份是**推断**出来的

2026-10-23 的 11-128 修复把 global 归属头改成 `WorkBuddy AI`，理由是「与 UA 平台段一致」。
方向对，但取值是推断的。本轮用两种方式拿到**官方真值**：

1. **安装包静态分析**（`app.asar` 反查客户端自己的头构造代码）；
2. **真机抓包**：把国际版 `product.json` 的 `endpoint` 临时指向本机抓包代理（明文入 / TLS 出），
   完整跑通登录态下的启动序列 + 3 轮对话，抓到 **166 个请求 / 5 条 chat**（含辅助的
   `conversation_topic` 与主对话 `conversation`）。

### 实测身份（两版不同轨）

| | CN | global |
|---|---|---|
| 桌面端 | **5.9.3**（commit `d469242`） | **5.8.4**（commit `73952edb`） |
| 内嵌 CLI | **2.165.0** | **2.161.0** |
| applicationName | `WorkBuddy` | `workbuddy-ai` |
| 出站 UA | `WorkBuddy/5.9.3 WorkBuddy/5.9.3 CLI/2.165.0` | `WorkBuddy/5.8.4 workbuddy-ai/5.8.4 CLI/2.161.0` |

关键纠正：**`WorkBuddy AI` 从不出现在真实 UA 里**（它只是 productName）；UA 第二段是
`applicationName`（global 为小写连字符 `workbuddy-ai`）。`X-IDE-Name`/`X-IDE-Type` 两域都是
`WorkBuddy`，`X-Product` 两域都是 `SaaS`。

### 改动

- `headers.go`：版本常量按 realm 拆分（CN 5.9.3/2.165.0、global 5.8.4/2.161.0）；
  新增 `clientVersionFor` / `cliVersionFor`；UA 第二段改用 `applicationName`；
  归属头改为 `X-IDE-Name/Type=WorkBuddy` + `X-Product=SaaS`，并补
  `X-Private-Data: true` / `X-Agent-Intent: craft` / `X-Agent-Type: main`。
  显式 `user_agent` / `client_version` / `cli_version` / `client_name` 配置仍然优先（零回归）。
- 测试期望值同步（`useragent_test` / `shortua_test` / `global_models_routes_test`）。

### 监控机复现验证（独立探针，不经网关）

用真实账号 + 真机头族在监控机上复跑 8 个场景，**两域各 8/8 通过**：

```text
real / no_stainless / no_acp / no_trace / no_misc / gateway_now / gateway_plus / real_plus
```

结论：上游当前**不校验**这些头（连 `gateway_now` 那套错身份都是 200），所以本次对齐是
「消除被识别为非官方客户端的确定性风险」，不是修某个失败的校验。

> 国内侧第一次跑全挂 `400 / 11102 model [default-model] service info not found`——那是
> **body 里的模型别名**问题（`default-model` 是国际版别名，国内版不认），与头无关；
> 换真实 CN 模型名后 8/8 通过。

---

## 2026-10-27 ~ 10-28

### 巡检误报：单账号探针把「账号被封」报成了「国际版失败」

**现象**：10-27 06:31 / 13:03 / 19:10 三次告警 `🌐 国际版失败: HTTP=403 code=11140 request illegal`，
看起来像上游又改了协议。

**定位**（同一模型、同一天、四组对照）：

| 探针对象 | 结果 |
|---|---|
| `账号 A`（global，探针原用号，凭证为 10-25 保存的旧值） | `403 / 11140 request illegal` |
| 同一账号，改用网关 10-28 06:00 刷新后的凭证 | `403 / 11140` —— **不是凭证过期** |
| `账号 B`（global） | `200` |
| `账号 C`（global） | `200` |
| 网关 `/healthz` | `cn` / `global` 均 servable，当天 global 请求全 `200` |

**结论**：通道正常，是**那一个账号**被上游限制（11140 `request illegal` 在网关侧同样归
`ErrAccountFault` → 硬禁用）。网关近 48h 日志里一条 11140 都没有——它没再选到该号。

**处理**：

- 该号在池里人工禁用（`POST /panel/api/accounts/<uid>/disable`）：`healthy` 9 → 8，
  `global` 仍 servable。后续可在 WorkBuddy 内申诉后 `revive`。
- 探针改为**多账号轮换**：`accounts/<realm>/*.json` 逐个试，任一号成功即视为通道正常；
  全部失败才告警，并按错误码分流文案：
  - 账号级（`11140` / `14017` / `12153` / HTTP 401）→
    `🔑 …探针账号全部不可用（试了 N 个）—— 通道状态未知，换一个可用账号做探针`
  - 其它（网络 / 5xx / 协议）→ `🌐 …通道异常`
- 判定实测：只放被封号 → `kind=account codes=11140`；被封号 + 健康号 → `ok=true used=账号B tried=2`。
- 探针账号：两域各 3 个（文件名 `accounts/<realm>/*.json`，0600，从网关 `auths/` 拷贝）；
  具体账号标识不入库。

### 官方 CLI 2.177.0 → 2.177.1：只记录，不跟进

- npm `@tencent-ai/codebuddy-code` 10-26 升 2.177.0、10-27 升 2.177.1，巡检两次都报了。
- **不跟进**，两条理由：
  1. 网关的 UA 身份是「桌面端 5.9.2」（`WorkBuddy/5.9.2 WorkBuddy/5.9.2 CLI/<ver>`），而 5.9.2
     安装包里内嵌的是 `@genie/agent-cli 2.165.0`；把 CLI 段跟到 npm 最新，只会造出一个官方从未
     存在过的组合，反而不像真客户端。
  2. 这两个值当前不被上游校验（实测改值、空 UA 全部 200），跟了没有功能收益。
- 真正要跟的信号是**桌面端发新版**（巡检的 `desktop_cn_version` 变化）——那才是用户实际装的客户端。

---

## 2026-10-26

### 版本同步：桌面端 5.9.2 / CLI 2.176.0

官方桌面端升到 **5.9.2**（`WorkBuddy-win32-x64-user-5.9.2.42136757-0b5051be.exe`），
官方 CLI 升到 **2.176.0**（npm `@tencent-ai/codebuddy-code`）。

| 位置 | 5.5.4 时代 | 2026-10-24 | 当前 |
|---|---|---|---|
| `defaultClientVersion` | 5.5.4 | 5.8.4 | **5.9.2** |
| `defaultCliVersion` | 2.137.1 | 2.168.2 | **2.176.0** |
| `desktopUA`（CN 桌面端） | 5.5.6 / CLI 2.137.1 | 5.8.3 / CLI 2.168.2 | **5.9.2 / CLI 2.176.0** |

涉及提交：`b385c0e`（headers.go）、`0e51a63`（desktop.go）、`3abcba0`（client.go 注释）、
`784c84e` / `3fc39fe`（测试期望值）、`dde398d`（config.go 注释）。

官方 CN 桌面端解包实测的基线（可用于比对官方是否又改版）：

```text
productName  WorkBuddy            applicationName  WorkBuddy
genieVersion 5.9.2                commit           0b5051be70a4899bb5dc6497cd2275e912abe953
date         2026-10-24T08:44:37.992Z
endpoint     https://www.workbuddy.cn     installChannel.mode  official
```

### 部署：切换到 GHCR 预构建镜像

服务器不再本机编译（首次构建约 25–30 分钟，编译期 load 很高，SSH 反复掉线）。
新增 `docker-compose.ghcr.yml`，部署变成 `pull` + `up -d --force-recreate`（约 30 秒）。

- 新增 `.github/workflows` 的 `docker-ghcr`：推送 `latest` / `main` / `sha-<7 位>`，public 包
- 实测：`sha-bf783a4` 在 7864 临时容器验证通过（`healthy:9`、55 模型、二进制内含新代码）
- 正式切换：旧镜像打 `rollback-20261026` 标签 → `up -d --force-recreate` → 校验容器镜像 ID 一致
- 提交：`eeda19f`（compose）、`b52bec5`（README）

### 修复：`400` 无 model / 无 account 的观测盲区

读请求体失败（客户端发送途中断开 / 中间层掐断 / 体积超限）时网关只回 400，不落任何日志，
事后只剩「400 + 20ms + 无 model」三个线索。现在补一行 WARN，带来源 IP、UA 与原始错误：

```text
WARN: [server] read body failed from 203.0.113.7 ua="deepseek-harness/0.2.1-rc.2": unexpected EOF
```

`unexpected EOF` = 客户端断流；`http: request body too large` = 撞上大小上限。
同一根因的另两种表现（流式写回失败记 `interrupted`、客户端断开导致上游 context 取消记 503）
此前已有记录，这次补齐了最早的那一环。提交：`bf783a4`。

### 运维：独立探针（不经过网关）

独立机器上用真实账号直连上游，四个工具：

| 工具 | 用途 |
|---|---|
| `wb_probe.py` | 任意增删改请求头后发真实请求，观察上游接受 / 拒绝 |
| `wb_ablation.sh` | 逐个头删除，找出硬门槛 |
| `wb_valuetest.sh` | 保留头但改值，判断上游是否校验「值」 |
| `wb_extract.py` | 解包 npm / VSIX / 桌面端安装包，提取版本号与头名清单，与 `baseline.json` 比对 |

systemd timer 每 **6~7 小时随机**（`OnUnitActiveSec=6h` + `RandomizedDelaySec=1h`），异常推 Telegram。

本轮修正：

- `wb_extract.py` 的 NSIS **双层**解包：外层 exe → `$PLUGINSDIR/app-64.7z` → `resources/`。
  内层路径里的 `$` 未加引号会被 shell 展开成空串，7z 静默失败，桌面端基线长期停在
  「app.asar not found」，看起来像「官方没变化」。改为 `shlex.quote` + 优先读
  `app.asar.unpacked/cli/product.json` + 复用已解包目录。
- 桌面端（CN）版本纳入巡检比对（此前只跟 CLI）；差异按 `desktop_cn` 前缀单独告警。
- 探针失败自动重试一次：实测 22:23:29 报 `HTTP 401`，9 秒后复测即恢复，单次失败纯噪声。
- 状态文件改原子写（tmp + rename）：此前 jq 写失败会让告警去重失忆，同一问题每轮重发。

### 文档

README 重构：只保留对原仓库的致谢 + 本维护版的安装部署 + 从原版本升级；变更记录拆到本文件。
提交：`8a28e05`、`726e08d`。

### 实测发现（探针结论，非代码变更）

| 结论 | 证据 |
|---|---|
| 出站身份版本号**不被校验** | `X-IDE-Version=9.9.9`、`X-IDE-Type=Hacked`、`User-Agent=curl/8.13.0`、空 UA 全部 `200` |
| 国际版硬约束 = 三个会话头非空 | `X-Conversation-ID` / `X-Conversation-Request-ID` / `X-Conversation-Message-ID` |
| 国内版不校验会话头 | 只带 `Authorization` 也 `200` |
| `messages[0]` 必须是 `system` | 否则 `400 / 11-128 / first message is not system prompt` |
| 必须 `stream: true` | 否则 `400 / 11101 / Non-stream chat request is currently not supported` |

所以版本同步属于**一致性维护**（降低被识别为非官方客户端的确定性），不是修某个失败的校验。

---

## 2026-10-24

### 修复：DSH 身份句消毒（`5d81941`）

上游对 system prompt 里「自我介绍句式 + 品牌」做大小写不敏感的连续子串匹配，命中即
`400 / code 11-128`。新增 `sanitizeDshRe` 正则：

- 动词覆盖 `powered by` / `built on` / `built by` / `created by` / `developed by` /
  `made by` / `trained by`
- 品牌名支持多词（`DeepSeek Harness`、`deepseek-v4.1-flash` 等）
- 修饰词 0~3 个、名词可选（`agent` / `assistant` / `model` 或省略）
- 分词修饰宾语（`"You are free to use tools built by X"`）不匹配，保持原样

命中后替换为 `"You are a helpful AI assistant."`。

### 配置：CN 上游地址切换（海外服务器）

海外服务器到 `copilot.tencent.com` 的 TLS 握手会被重置，CN 账号的计费 / 上报 / 任务全部超时。
`cn.chat_base` 指向 `https://www.workbuddy.cn` 即可：

```json
{ "cn": { "chat_base": "https://www.workbuddy.cn", "billing_base": "", "enabled": true } }
```

配置项此前已存在于 `cmd/server/config.go`，只是部署文档没提。

### 版本号对齐

`defaultClientVersion` 5.5.4 → **5.8.4**，`defaultCliVersion` 2.137.1 → **2.168.2**，
`desktopUA` → 5.8.3 / CLI 2.168.2（提交 `5d81941`）。

---

## 2026-10-23

### 修复：国际版 `11-128 request illegal`（`dc172a6`）

**现象**：国际版维护后，global 账号 chat 请求返回 `400 / code 11-128 / request illegal`，
`displayTips` 为「This call failed channel verification, possibly because it was not sent from
an official client」。

**根因**：归属头（`X-IDE-Name` / `X-IDE-Type` / `X-Product`）硬编码为 `"WorkBuddy"`，而国际版
出站 UA 是 `"WorkBuddy AI/<ver>"`。上游按 UA 里的产品名与归属头做一致性校验，不匹配即拒。

**修复**：归属头按账号 realm 动态注入——global → `"WorkBuddy AI"`，CN → `"WorkBuddy"`。
涉及 `injectAttribution` / `attributionClientName` / `billingUA`，均改为 realm-aware 并保留
无参兼容包装。`Classify()` 把 11-128 归到 `ErrChannelRefused`（不是账号故障，不罚号）。

**部署教训（`78e1aa8` 写进文档）**：

- `docker restart` 只重启旧容器，**不换镜像**。改了代码必须
  `docker compose up -d --force-recreate`，并用 `docker inspect` 比对镜像 ID。
- 重新登录只覆盖 `auths/*.json`，**不清** `data/state.json` 里的 `disabled=true`；
  重登后还要 `POST /panel/api/accounts/<uid>/revive`。

---

## 2026-09-14

### 吸收上游删库前最后一次更新（`ea8b1e5`）

| 上游改动 | 吸收内容 |
|---|---|
| 净化增强 | `tool_calls.arguments` 盲区修复（`content=null` 的工具调用轮此前完全漏净化）、裸 `11-128` 反探测改写、桌面版身份句（逗号形态）漏网修复、反馈句整句改写 |
| 出站头族 | UA 对齐官方三段式 `WorkBuddy/<ver> WorkBuddy/<ver> CLI/<ver>`；`X-IDE-*` 用量归属四头 + `X-Agent-Purpose`；`X-Device-Token` 设备风控头（auth 每号 / config / 文件三源）；`X-IDE-Version` 补齐 |
| 并发修复 | 客户端 IP 改按请求参数传递（消除共享字段竞态）；billing 单段 UA 形态 |
| 签到幂等 | `IsAlreadyCheckin` 识别「今天已签到」（code 10001 / 14001），调度日志不再把重复签到当失败 |
| 粘性按模型判活 | 绑定账号被 6004 模型级限额后，换模型请求自动解绑重分配；`/healthz` 探活计入模型豁免形态 |
| report 增强 | `ReportChatActivity` 支持独立 `requestID`（同会话多轮上报可区分） |

未吸收（明确不做）：上游脚本体系（task_runner / school，本分支已有更完整的纯 API 实现）、
governance / CI workflow、成本账本选号（依赖 `usage.credit` 观测，收益待验证）。

---

## 更早：fork 基线（`53ee3a1` → `9a87758`，34 个提交）

四类任务独立排程、pool 文件拆分、12153 连续计数才禁用、429 `code=6004` 模型级限流收窄、
11101 不罚号、请求体 413、DeepSeek 思维链、`reasoning_content` 回填、Codex 指纹脱敏、
系统提示词体系、出站 UA 可配。

Web 管理面板（账号 / 配置 / 模型 / 积分 / 请求日志）为本分支在原版之上新增的运维层。
