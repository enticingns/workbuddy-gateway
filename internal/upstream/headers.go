// Package headers 构造三类上游请求头（common / chat / billing / refresh）。
// 规则来自 docs/api-reference.md §0/§4/§6，出站头族以真机抓包（2026-10-28，
// CN 5.9.3 / intl 5.8.4 双域全量请求）为基准；2026-11-02 按客户端 5.9.4 跟进版本号；
// 2026-11-16 按 CN 5.11.3 / intl 5.9.4 真机抓包复核（新增 X-Client-* 三头）；
// 2026-11-21 按 intl 5.11.4 真机抓包复核（UA 首段改为 applicationName）；
// 2026-12-09 跟进两域 5.12.3 / CLI 2.181.0（安装包解包核对，头族无变化）；
// 2026-12-19 跟进 CN 5.13.2 / CLI 2.185.0（国际线仍 5.12.3，头族与 SDK 7.39.0 均无变化）；
// 2026-12-31 跟进 CN 5.14.2 / CLI 2.191.1、国际 5.13.4 / CLI 2.185.0（安装包解包核对，
// 头族、Electron 37.10.3-47、Node v22.21.1 与 SDK 7.39.0 均无变化）。
// 2026-12-31 按 CN 5.14.2 / 国际 5.13.4 真机抓包复核出站头族：
//   - 移除 X-CodeBuddy-Request（新客户端全量请求零命中）、acp-connection-id、chat 的 X-Requested-With；
//   - CN >= 5.14 全量请求新增 X-IDE-Version + X-Product-Version（chat 仅 X-IDE-Version）；
//   - chat 新增 X-Agent-Core=agent-cli、X-Feature-Module=task_local（main）、X-Auth-Method=bearer、
//     X-Userinfo=base64({uin,owner_uin?,token_source:"bearer"})，baggage 扩为 7 段官方格式。
package upstream

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/enticingns/workbuddy-gateway/internal/auth"
	"github.com/enticingns/workbuddy-gateway/internal/session"
)

const (
	// 官方分发包实测版本（2026-12-31：安装包解包 + 官方更新接口）
	// ——两域各自一轨，同一时刻可以不同版本：
	//   CN     桌面 5.14.2（commit 37286fc）/ 内嵌 CLI 2.191.1
	//   global 桌面 5.13.4（commit 82cc282）/ 内嵌 CLI 2.185.0
	// 变更史：2026-10-28 global 5.8.4 / CLI 2.161.0；11-02 两域 5.9.3 + 5.9.4 / CLI 2.165.0；
	// 11-16 CN 追到 5.11.3 / CLI 2.176.0（清单 win32-x64-user = 5.11.3.43806934-ecace0f7）；
	// 11-21 国际线从 5.9.4 跳到 5.11.4 / CLI 2.176.0（清单 = 5.11.4.44121853-0026dff0）；
	// 12-09 两域同时到 5.12.3 / CLI 2.181.0（CN 清单 = 5.12.3.45538627-ecf7b820，
	// 国际 = 5.12.3.45607466-0c00400a）；
	// 12-19 CN 到 5.13.2 / CLI 2.185.0（清单 = 5.13.2.46730741-396a5079，安装包 SHA256
	// b0d42262… 与清单 stable.hashes.exe 逐位一致），国际线仍是 5.12.3；
	// 12-31 CN 到 5.14.2 / CLI 2.191.1（更新接口返回 5.14.2.47758149-37286fcc，安装包
	// SHA256 1e852277… 与更新接口 sha256hash 一致），国际到 5.13.4 / CLI 2.185.0
	// （更新接口返回 5.13.4.47406245-82cc282b，安装包 SHA256 b4deae9d… 与 sha256hash 一致）。
	// applicationName 两域不变（WorkBuddy / workbuddy-ai）；5.11 起**非 chat 的桌面 RPC**
	// 首段换成 applicationName（见 desktopRPCUAFor），chat 首段仍恒为 `WorkBuddy`。
	// config upstream.client_version / cli_version 非空时**同时覆盖两域**（兼容旧配置）。
	defaultClientVersionCN     = "5.14.2"
	defaultCliVersionCN        = "2.191.1"
	defaultClientVersionGlobal = "5.13.4"
	defaultCliVersionGlobal    = "2.185.0"

	// 旧名保留：默认账号形态即 CN，零回归兼容既有调用点/测试。
	defaultClientVersion = defaultClientVersionCN
	defaultCliVersion    = defaultCliVersionCN

	// X-Domain 声明头取值（两域真机抓包实测：所有出站请求都带且等于该域主机名）。
	domainCN     = "www.workbuddy.cn"
	domainGlobal = "www.workbuddy.ai"

	// 官方内置 CLI 的 openai-node 运行时指纹（x-stainless-* 头族，真机抓包实测，
	// 两域同值、逐请求恒定）：node v22.21.1 + openai SDK 7.39.0 + Windows x64。
	// 官方客户端不做任何随机化，故这里也取确定值。
	// 5.12.3 起内嵌 openai SDK 从 6.25.0 升到 7.39.0（安装包 cli/dist chunk 内
	// `X-Stainless-Package-Version: "7.39.0"` 实证；5.13.2 / 5.14.2 / 5.13.4 复核仍为 7.39.0）；
	// Electron 5.13.2 起为 37.10.3-47（5.12.3 为 37.10.3-43；5.14.2 / 5.13.4 复核仍为
	// 37.10.3-47），实测 Node 仍是 v22.21.1。
	stainlessArch           = "x64"
	stainlessLang           = "js"
	stainlessOS             = "Windows"
	stainlessPackageVersion = "7.39.0"
	stainlessRuntime        = "node"
	stainlessRuntimeVersion = "v22.21.1"
)

// hostOfBase 从 base URL 取 Host（保留端口）；不可解析时返回空串。
func hostOfBase(base string) string {
	if u, err := url.Parse(strings.TrimSpace(base)); err == nil && u.Host != "" {
		return u.Host
	}
	return ""
}

// realmDomainFor 返回本次请求的 X-Domain 声明值。
//
// 官方真机的不变式是 **X-Domain == Host**（2026-11-08 两域 chat 抓包：Host 与
// X-Domain 同为 www.workbuddy.cn / www.workbuddy.ai）。历史实现优先取登录时落盘的
// domain，而 CN 账号落盘的是 `www.codebuddy.cn`、`cn.chat_base` 却指向
// `www.workbuddy.cn` → 出站变成「Host=workbuddy.cn + X-Domain=codebuddy.cn」，
// 与官方形态不符，会被上游通道校验抽样命中 400 / code 11-128
// 「Illegal API invocation from an unapproved channel」（2026-11-08 国内机实测命中 1 次，
// 经降级 prompt 重试后成功）。
//
// 故优先级改为：**本次 base 的 host** > 账号落盘 domain > 按 realm 常量兜底。
// 这样 X-Domain 恒等于实际 Host，与官方客户端一致；base 未配置（如单测里的空 Client）
// 时行为与旧实现完全一致（零回归）。
func (c *Client) realmDomainFor(a *auth.Auth, base string) string {
	if h := hostOfBase(base); h != "" {
		return h
	}
	if a != nil {
		if d := strings.TrimSpace(a.DomainValue()); d != "" {
			d = strings.TrimPrefix(d, "https://")
			d = strings.TrimPrefix(d, "http://")
			return strings.TrimSuffix(d, "/")
		}
		if a.IsGlobal() {
			return domainGlobal
		}
	}
	return domainCN
}

// clientVersion 生效的 WorkBuddy 客户端版本：Client.ClientVersion 非空则取之，
// 否则内置默认 defaultClientVersion。
func (c *Client) clientVersion() string {
	return c.clientVersionFor(nil)
}

// clientVersionFor 按账号 realm 取桌面端版本：显式 ClientVersion 优先（同时作用于两域），
// 否则 CN 5.14.2 / global 5.13.4（官方两个分发包各自一轨，实测值）。
func (c *Client) clientVersionFor(a *auth.Auth) string {
	if c != nil && c.ClientVersion != "" {
		return c.ClientVersion
	}
	if a != nil && a.IsGlobal() {
		return defaultClientVersionGlobal
	}
	return defaultClientVersionCN
}

// cliVersion 生效的 CLI 版本：Client.CliVersion 非空则取之，否则内置默认 defaultCliVersion。
func (c *Client) cliVersion() string {
	return c.cliVersionFor(nil)
}

// cliVersionFor 按账号 realm 取内嵌 CLI 版本：显式 CliVersion 优先，
// 否则 CN 2.191.1 / global 2.185.0（取自各自安装包 package.json；12-31 起
// CN 升到 2.191.1、国际升到 2.185.0）。
func (c *Client) cliVersionFor(a *auth.Auth) string {
	if c != nil && c.CliVersion != "" {
		return c.CliVersion
	}
	if a != nil && a.IsGlobal() {
		return defaultCliVersionGlobal
	}
	return defaultCliVersionCN
}

// DefaultClientVersionForRealm 返回 realm 对应的官方桌面端默认版本
// （CN 5.14.2 / global 5.13.4），供面板/登录工具等复用同一版本源。
func DefaultClientVersionForRealm(realm string) string {
	if realm == "global" {
		return defaultClientVersionGlobal
	}
	return defaultClientVersionCN
}

// DefaultCliVersionForRealm 返回 realm 对应的官方内嵌 CLI 默认版本
// （CN 2.191.1 / global 2.185.0）。
func DefaultCliVersionForRealm(realm string) string {
	if realm == "global" {
		return defaultCliVersionGlobal
	}
	return defaultCliVersionCN
}

// DefaultApplicationNameForRealm 返回 realm 对应的 applicationName
// （CN `WorkBuddy` / global `workbuddy-ai`，即 product.json 的 applicationName）。
func DefaultApplicationNameForRealm(realm string) string {
	if realm == "global" {
		return "workbuddy-ai"
	}
	return "WorkBuddy"
}

// DefaultClientUserAgentForRealm 返回 realm 的官方 CLI 形态 UA：
// `<app>/<ver> <app>/<ver> CLI/<cli>`（登录/设备授权等 CLI 层请求实测形态；
// 与 chat 路径 `WorkBuddy/<ver> <app>/<ver> CLI/<cli>` 的首段不同）。
func DefaultClientUserAgentForRealm(realm string) string {
	app := DefaultApplicationNameForRealm(realm)
	ver := DefaultClientVersionForRealm(realm)
	return app + "/" + ver + " " + app + "/" + ver + " CLI/" + DefaultCliVersionForRealm(realm)
}

// ClientVersionAtLeast 是 clientVersionAtLeast 的导出包装：面板登录流程按版本
// 判断是否下发 X-IDE-Version / X-Product-Version（CN 5.14+ 才带）。
func ClientVersionAtLeast(ver string, wantMajor, wantMinor int) bool {
	return clientVersionAtLeast(ver, wantMajor, wantMinor)
}

// defaultWorkBuddyUAFor 组装默认客户端出站 UA（官方桌面端 RestOperations 层形状）：
// `WorkBuddy/<clientVersion> <platform>/<clientVersion> CLI/<cliVersion>`。
// 平台段（第二段）品牌按 realm 切换，取 product.json 的 applicationName
// （CN=`WorkBuddy`、global=`workbuddy-ai`），**不是** productName
// （`WorkBuddy AI` 只是 productName，实测不出现在 UA 里）。
// 首段在 chat 路径上**恒为** `WorkBuddy`——5.13.2 桌面壳的 buildVlmGatewayHeaders 仍是
// `[WorkBuddy/${ver}, WorkBuddy/${ver}, CLI/${cli}]`；只有非 chat 的桌面 RPC
// （/v2/report、/portal/*）才把首段也换成 applicationName，见 desktopRPCUAFor。
// 官方无任何 UA 随机化，故默认确定性。
func (c *Client) defaultWorkBuddyUAFor(a *auth.Auth) string {
	// 真机抓包实测：
	//   intl 5.9.4（2026-11-02/11-16）`WorkBuddy/5.9.4 workbuddy-ai/5.9.4 CLI/2.165.0`
	//   intl 5.11.4（2026-11-21）chat `WorkBuddy/5.11.4 workbuddy-ai/5.11.4 CLI/2.176.0`
	//   CN   5.11.3（2026-11-16）    `WorkBuddy/5.11.3 WorkBuddy/5.11.3 CLI/2.176.0`
	//   两域 5.12.3（2026-12-09）     `WorkBuddy/5.12.3 <appName>/5.12.3 CLI/2.181.0`
	//   CN   5.13.2（2026-12-19）     `WorkBuddy/5.13.2 WorkBuddy/5.13.2 CLI/2.185.0`
	//   CN   5.14.2（2026-12-31）     `WorkBuddy/5.14.2 WorkBuddy/5.14.2 CLI/2.191.1`
	//   global 5.13.4（2026-12-31）  `WorkBuddy/5.13.4 workbuddy-ai/5.13.4 CLI/2.185.0`
	platform := "WorkBuddy"
	if a != nil && a.IsGlobal() {
		platform = "workbuddy-ai"
	}
	ver, cli := c.clientVersionFor(a), c.cliVersionFor(a)
	return "WorkBuddy/" + ver + " " + platform + "/" + ver + " CLI/" + cli
}

// desktopRPCUAFor 非 chat 桌面 RPC（/v2/report、/portal/*）的出站 UA。
// 与 chat 的唯一差别是**首段**：5.11 起官方把首段也换成 applicationName
// （intl 5.11.4 实测 `workbuddy-ai/5.11.4 workbuddy-ai/5.11.4 CLI/2.176.0`），
// 5.9.x 及更早仍是 `WorkBuddy/…`。CN 的 applicationName 本就是 `WorkBuddy`，
// 该规则对国内线零变化。
func (c *Client) desktopRPCUAFor(a *auth.Auth) string {
	ua := c.defaultWorkBuddyUAFor(a)
	if !clientVersionAtLeast(c.clientVersionFor(a), 5, 11) {
		return ua
	}
	if a != nil && a.IsGlobal() {
		return strings.Replace(ua, "WorkBuddy/", "workbuddy-ai/", 1)
	}
	return ua
}

// defaultWorkBuddyUA 返回 CN 形态的默认 UA（默认账号形态即 CN，零回归兼容既有调用/测试）。
func (c *Client) defaultWorkBuddyUA() string {
	return c.defaultWorkBuddyUAFor(nil)
}

// userAgent 返回当前出站 UA（客户端出站路径：chat/refresh/FetchModels）。
// 优先级：Client.UserAgent（config user_agent）显式覆盖 > 按账号 realm 的默认 WorkBuddy 三段式。
// 显式覆盖兼容既有覆盖逻辑：用户配了即以用户值为准（自定义品牌/版本），
// 未配则走官方桌面端默认形态（global 换 `WorkBuddy AI` 平台段）。
func (c *Client) userAgent(a *auth.Auth) string {
	if c != nil && c.UserAgent != "" {
		return c.UserAgent
	}
	return c.defaultWorkBuddyUAFor(a)
}

// billingUA 白名单类（billing/checkin/banner）出站 UA：单段 `WorkBuddy/<clientVersion>`
// （官方 banner 显式覆写形态，不带 CLI 段）。默认生效（伪造官方桌面端指纹）；
// 显式 client_name="SaaS" 才不设 UA（还原旧行为，Go 默认 UA）。
// global 账号用 `WorkBuddy AI/` 平台段（对齐国际版 productName，通道校验一致性）。
func (c *Client) billingUA() string {
	return c.billingUAFor(nil)
}

// billingUAFor 按账号 realm 返回 billing UA：global → "WorkBuddy AI/<ver>"，CN → "WorkBuddy/<ver>"。
// 版本按 realm 取（曾经误用 CN 默认值，两域版本不同轨时会让国际号的自述版本自相矛盾）。
func (c *Client) billingUAFor(a *auth.Auth) string {
	if c == nil || c.attributionClientNameFor(a) == "SaaS" {
		return ""
	}
	ver := c.clientVersionFor(a)
	if a != nil && a.IsGlobal() {
		return "WorkBuddy AI/" + ver
	}
	return "WorkBuddy/" + ver
}

// resolveDeviceToken 解析本次请求的 X-Device-Token 取值。
// 优先级：auth.Auth.DeviceToken（每号）> Client.DeviceToken（config 全局）> 文件兜底。
// 三者皆空/读失败则返回空串（调用方不注入该头，优雅降级）。
func (c *Client) resolveDeviceToken(a *auth.Auth) string {
	if a != nil && a.DeviceToken != "" {
		return a.DeviceToken
	}
	if c != nil && c.DeviceToken != "" {
		return c.DeviceToken
	}
	if c != nil && c.DeviceTokenFile != "" {
		return readDeviceTokenFile(c.DeviceTokenFile)
	}
	return ""
}

// DeviceTokenValue 返回全局兜底的 X-Device-Token（config upstream.device_token /
// device_token_file）；面板登录流程（internal/panel/login.go）复用同一来源。
func (c *Client) DeviceTokenValue() string {
	if c == nil {
		return ""
	}
	return c.resolveDeviceToken(nil)
}

// injectDeviceToken 在 req 注入 X-Device-Token 头（仅当取到非空 token）。
func (c *Client) injectDeviceToken(req *http.Request, a *auth.Auth) {
	if tok := c.resolveDeviceToken(a); tok != "" {
		req.Header.Set("X-Device-Token", tok)
	}
}

// injectStainless 注入官方 openai-node SDK 的运行时指纹头（x-stainless-* 七头）。
// 真机抓包（2026-10-28，两域 chat 请求逐请求恒定；5.12.3 安装包复核 SDK 版本号）：
//
//	x-stainless-arch: x64 / lang: js / os: Windows / package-version: 7.39.0
//	x-stainless-retry-count: 0 / runtime: node / runtime-version: v22.21.1
//
// 这是「请求来自官方内置 CLI 的 Node 运行时」的正面证据；缺这一族头等于自报
// 「非官方客户端」，属额外指纹面（P1 减法/补正：官方发什么就发什么）。
func injectStainless(req *http.Request) {
	req.Header.Set("x-stainless-arch", stainlessArch)
	req.Header.Set("x-stainless-lang", stainlessLang)
	req.Header.Set("x-stainless-os", stainlessOS)
	req.Header.Set("x-stainless-package-version", stainlessPackageVersion)
	req.Header.Set("x-stainless-retry-count", "0")
	req.Header.Set("x-stainless-runtime", stainlessRuntime)
	req.Header.Set("x-stainless-runtime-version", stainlessRuntimeVersion)
}

// CommonHeaders 设置所有 API 共享的请求头。
//
// **减法原则（2026-10-28 真机抓包基线）**：官方桌面端是 Electron/Node 层出站，
// 不是浏览器 fetch——Origin / Referer / Accept-Language **一个都不发**（全量抓包
// 134+166 条请求零命中）。此前网关代为补这三头，等于给上游一个「非官方客户端」
// 的额外指纹面；已按实测移除。需要 Origin/Referer 的站点域请求（领奖 Web 域、
// 个人资料页、注册链路）各自显式设置（tasks.go / profile.go / global_register.go）。
func (c *Client) CommonHeaders(req *http.Request, a *auth.Auth) {
	req.Header.Set("Content-Type", "application/json")
	// Accept 非流式默认 application/json（D6：去掉宽松的 text/plain, */*）。
	// chat 路径恒 application/json（实测：官方聊天请求也发 application/json，
	// 上游只看 body.stream 决定是否 SSE），见 ChatHeaders。
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent(a))
	// X-Product: SaaS（= deploymentType，官方全量请求 111/134 命中，恒 SaaS）。
	req.Header.Set("X-Product", "SaaS")
	// X-Domain 声明域（官方全量请求 166/166 命中），取值恒等于本次请求的 Host
	// （见 realmDomainFor：base host 优先，落盘 domain 次之）。
	req.Header.Set("X-Domain", c.realmDomainFor(a, c.chatBase(a)))
	c.injectXClientHeaders(req, a)
	c.injectIDEVersionHeaders(req, a)
}

// injectXClientHeaders 注入 X-Client-Version / X-Client-Platform / X-Client-Product。
//
// 真机抓包（2026-11-16 / 2026-11-21）：
//   - CN 5.11.3：全量请求都带，取值 `5.11.3` / `windows` / `WorkBuddy`（同批 300+ 条，
//     覆盖 chat、report、portal、mcp 等所有路径）；
//   - intl 5.9.4：一条都不带（同批 63 条 + 11-08 基线 154 条全零命中）；
//   - intl 5.11.4：全量请求都带，取值 `5.11.4` / `windows` / `workbuddy-ai`
//     （2026-11-21 启动期 57 条请求全命中，含 /v2/report 与 billing）。
//
// 故按「客户端版本是否 >= 5.11」判定，而不是按域硬编码——国际线 11-21 升到 5.11.4 后
// 未改一行判定逻辑即自动开始下发，正是这条门控按预期生效的证据。平台段恒 `windows`
// （两域都跑在 Windows 上是既定前提，与 x-stainless-os 同源），产品段与 UA 第二段
// 同源（CN `WorkBuddy` / global `workbuddy-ai`）。
func (c *Client) injectXClientHeaders(req *http.Request, a *auth.Auth) {
	ver := c.clientVersionFor(a)
	if !clientVersionAtLeast(ver, 5, 11) {
		return
	}
	product := "WorkBuddy"
	if a != nil && a.IsGlobal() {
		product = "workbuddy-ai"
	}
	req.Header.Set("X-Client-Version", ver)
	req.Header.Set("X-Client-Platform", "windows")
	req.Header.Set("X-Client-Product", product)
}

// injectIDEVersionHeaders 注入 X-IDE-Version / X-Product-Version。
// 真机抓包（2026-12-31）：CN 5.14.2 的 CLI/daemon 全量请求（report/billing/auth/account 等）
// 都带 `X-IDE-Version: 5.14.2` + `X-Product-Version: 5.14.2`；国际 5.13.4 一条都不带
// （其桌面 client-identity.js 无 buildDaemonClientVersionHeaders 逻辑）。按 >= 5.14 门控，
// 与 X-Client-* 的 >= 5.11 门控同理：后续版本升上去自动生效。
// 注意 chat 路径只带 X-IDE-Version（由 injectAttribution 设置），ChatHeaders 会删除
// 这里下发的 X-Product-Version 以对齐官方 chat 形态。
func (c *Client) injectIDEVersionHeaders(req *http.Request, a *auth.Auth) {
	ver := c.clientVersionFor(a)
	if !clientVersionAtLeast(ver, 5, 14) {
		return
	}
	req.Header.Set("X-IDE-Version", ver)
	req.Header.Set("X-Product-Version", ver)
}

// clientVersionAtLeast 解析 `major.minor[.patch]` 并比较（官方版本号恒为三段数字；
// 解析失败返回 false，即不注入——宁可少发一个头，也不发出自相矛盾的身份）。
func clientVersionAtLeast(ver string, wantMajor, wantMinor int) bool {
	parts := strings.SplitN(strings.TrimSpace(ver), ".", 3)
	if len(parts) < 2 {
		return false
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return false
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil {
		return false
	}
	if major != wantMajor {
		return major > wantMajor
	}
	return minor >= wantMinor
}

// acceptLanguageFor 按账号 realm 返回 Accept-Language：global → en-US，cn → zh-CN。
// **仅 billing 域使用**：官方 chat 路径不发该头（实测），billing/console 路径按域
// 发 en(-US) / zh(-CN)。
func acceptLanguageFor(a *auth.Auth) string {
	if a != nil && a.IsGlobal() {
		return "en-US"
	}
	return "zh-CN"
}

// ChatMeta 一次 chat 出站的会话头族元数据（issue #35：后台按 X-Conversation-Request-ID
// 聚合请求，官方客户端一次 user send 内所有 tool call/重试/换号复用同一个 ID）。
// handler 在轮转循环外生成 conversationID / conversationRequestID，循环内每次出站
// 复用同值；TraceID 透传入站值（空 = 回落 conversationRequestID）。
// messageID（消息级，每条独立）由 ChatHeaders 内部生成，无需外部可见。
type ChatMeta struct {
	ConversationID        string // X-Conversation-ID：body 提取的入站值，空则不发（透传优先，不伪造）
	ConversationRequestID string // X-Conversation-Request-ID / X-Root-Request-ID：聚合主键，必发
	TraceID               string // X-Trace-ID：入站透传值，空则回落 conversationRequestID
}

// ChatHeaders 在 common 之上加 chat 专属的账号头。
// 缺省字段用 X-No-* 约定（与 CodeBuddy 官方 CLI 一致）。
//
// clientIP **已废弃**（保留参数仅为签名兼容）：官方客户端从不发
// X-Forwarded-For / X-Real-IP / X-Client-IP，上游 IP 透传属额外指纹面，
// 见 config upstream.passthrough_ip 的废弃说明。
// meta 为会话头族元数据（纯新增，不改既有头），见 injectConversationHeaders。
func (c *Client) ChatHeaders(req *http.Request, a *auth.Auth, clientIP string, meta ChatMeta) {
	_ = clientIP // 废弃：不再透传客户端 IP（官方不发，见 config passthrough_ip）
	c.CommonHeaders(req, a)
	// 实测：官方 chat 请求 Accept 恒 application/json（上游按 body.stream 决定 SSE）。
	// 5.14.2 真机抓包：chat 不再带 X-Requested-With（仅 /v3/config 仍有），
	// 也不带 X-Product-Version（CommonHeaders 下发的在此删掉，只保留 X-IDE-Version）。
	req.Header.Set("Accept", "application/json")
	req.Header.Del("X-Product-Version")
	// AccessToken 加锁快照：keepalive 定时刷新会在 a.mu 内改写它，锁外直读构成数据竞争
	// （见 auth.AccessTokenValue 注释）。
	if at := a.AccessTokenValue(); at != "" {
		req.Header.Set("Authorization", "Bearer "+at)
		req.Header.Set("X-Auth-Method", "bearer")
	} else {
		req.Header.Set("X-No-Authorization", "1")
	}
	if a.UID != "" {
		req.Header.Set("X-User-Id", a.UID)
		// X-Userinfo：官方 runIdentityHeaders 产物，base64(JSON{uin, owner_uin?, token_source})。
		// 抓包形态：{"uin":"<uid>","token_source":"bearer"}（企业号带 owner_uin=<enterpriseId>）。
		if b, err := json.Marshal(struct {
			Uin         string `json:"uin"`
			OwnerUin    string `json:"owner_uin,omitempty"`
			TokenSource string `json:"token_source"`
		}{Uin: a.UID, OwnerUin: a.EnterpriseID, TokenSource: "bearer"}); err == nil {
			req.Header.Set("X-Userinfo", base64.StdEncoding.EncodeToString(b))
		}
	} else {
		req.Header.Set("X-No-User-Id", "1")
	}
	// 安全红线：绝不在 chat 请求里携带 X-Refresh-Token。
	// 企业头：只有账号本身带 EnterpriseID 时才原样透传 `X-Enterprise-Id`。
	// **不再伪造 `X-No-Enterprise-Id`**——2026-11-21 两域真机抓包（intl 5.11.4 / CN 5.11.3，
	// 各 3 条 chat + 启动期全量请求）里官方客户端一条企业头都不发；
	// 官方不发的头等于额外指纹面（减法原则）。
	// X-Domain 由 CommonHeaders 统一按域声明。
	if a != nil && a.EnterpriseID != "" {
		req.Header.Set("X-Enterprise-Id", a.EnterpriseID)
	}
	// 官方 openai-node 运行时指纹族（实测 chat 必带；5.14.2 起不再带 acp-connection-id）。
	injectStainless(req)
	// 用量归属头：默认伪造桌面端指纹（ClientName 空按 realm 取 "WorkBuddy"/"WorkBuddy AI"）。
	c.injectAttribution(req, a)
	// 设备风控头：auth 每号 > config 全局 > 文件兜底；空则不注入。
	c.injectDeviceToken(req, a)
	// 会话头族（对话/请求/消息/B3 链路/traceparent/baggage），见 injectConversationHeaders。
	c.injectConversationHeaders(req, a, meta)
}

// injectConversationHeaders 注入官方客户端会话头族（issue #35 后台聚合）。
// 头族分五层，各司其职：
//   - X-Conversation-ID：会话级，多轮稳定（body 的 conversationId）；缺省补 UUIDv7
//     （官方形态带横线；国际端点缺该头直接 400 / 11-128）。
//   - X-Conversation-Request-ID：**对话轮级聚合主键**，必发。一次 user send 内的
//     所有 tool call/重试/换号/降级复用同一个 → 后台按它聚合成一条（不再碎片化）。
//   - X-Conversation-Message-ID = X-Request-ID：消息级，每条独立（32 位 hex）。
//   - X-Root-Request-ID：= conversationRequestID（根请求追踪）。
//   - X-Trace-ID：入站透传或 = conversationRequestID。
//   - X-B3-TraceId / X-B3-SpanId / X-B3-Sampled：链路族。B3 规范只认 16/32 hex
//     TraceId 与 16 hex SpanId；入站 conversationRequestID 非法时 TraceId 回落
//     messageID（恒 32 hex），SpanId 取 messageID[:16]（每消息新）。
//   - traceparent / b3（单头）/ baggage：同一 TraceId/SpanId 的 W3C + Zipkin 双格式
//     与上游 baggage 语义（baggage、X-Agent-Runtime 两域都携带，见函数尾）。
func (c *Client) injectConversationHeaders(req *http.Request, a *auth.Auth, meta ChatMeta) {
	convReqID := meta.ConversationRequestID
	if convReqID == "" {
		// 零值 meta（直接调 ChatHeaders 的调用方/测试）也要保证聚合主键必发：
		// 本级补一个 32 hex，调用方（handler）已生成稳定的不走到这里。
		convReqID = session.NewMessageID()
	}
	messageID := session.NewMessageID()
	// 会话头三元组必须齐全：国际端点收紧通道校验后，缺 X-Conversation-ID 的
	// 请求会直接 400 / 11128（conversation id missing）。入站没带会话 ID 时
	// 本级补一个 32 hex（与 X-Conversation-Request-ID 的零值兜底同口径），
	// 不再因为「透传优先」而漏发该头（issue #190）。
	conversationID := meta.ConversationID
	if conversationID == "" {
		// 官方形态是带横线 UUIDv7（36 字符），与 32 hex 的消息级 ID 不同轨。
		conversationID = session.NewUUIDv7()
	}
	req.Header.Set("X-Conversation-ID", conversationID)
	req.Header.Set("X-Conversation-Request-ID", convReqID)
	req.Header.Set("X-Conversation-Message-ID", messageID)
	req.Header.Set("X-Request-ID", messageID)
	req.Header.Set("X-Root-Request-ID", convReqID)
	traceID := meta.TraceID
	if traceID == "" {
		traceID = convReqID
	}
	req.Header.Set("X-Trace-ID", traceID)
	b3Trace := convReqID
	if !validTraceID(b3Trace) {
		b3Trace = messageID // 非法 B3 TraceId → 回落恒 32 hex 的消息级 ID
	}
	span := messageID[:16]
	// 父 span 取会话级（convReqID 前 16 位）：intl 5.11.4 实测同一会话的多条 chat
	// 请求 X-B3-ParentSpanId 恒定、SpanId 逐请求变化，b3 单头带第 4 段（父 span）。
	parentSpan := span
	if validTraceID(convReqID) {
		parentSpan = convReqID[:16]
	}
	req.Header.Set("X-B3-TraceId", b3Trace)
	req.Header.Set("X-B3-SpanId", span)
	req.Header.Set("X-B3-ParentSpanId", parentSpan)
	req.Header.Set("X-B3-Sampled", "1")
	// traceparent（W3C）/ b3（Zipkin 单头）与 X-B3-* 同源：官方实测三套格式并存，
	// 只发其中一套本身就是「非官方链路」的指纹。
	req.Header.Set("traceparent", "00-"+b3Trace+"-"+span+"-01")
	req.Header.Set("b3", b3Trace+"-"+span+"-1-"+parentSpan)
	// baggage / X-Agent-Runtime 两域都发（真机抓包：intl 5.8.4 **不带**，5.9.4 起
	// 与 CN 5.11.3 一致地带上；升级后 intl chat 头族只多这两个，无减少）。
	// 5.14.2 抓包 baggage 扩为 7 段：buddyId/buddyName 置空、prompt_request_id=traceID、
	// client_send_time=毫秒时间戳、client_platform=pc、x-agent-intent=craft。
	req.Header.Set("baggage", "buddyId=,buddyName=,workbuddy.prompt_request_id="+traceID+
		",workbuddy.client_send_time="+strconv.FormatInt(time.Now().UnixMilli(), 10)+
		",codebuddy.session_id="+conversationID+
		",workbuddy.client_platform=pc,codebuddy.conversation_request_id="+convReqID+
		",x-agent-intent=craft")
	req.Header.Set("X-Agent-Runtime", "local-agent")
}

// validTraceID 判断 B3 TraceId 是否合法：16 或 32 位 hex（大小写均可）。
// 官方客户端生成的 conversationRequestId 是 32 位 hex（UUID 去横线），入站透传值
// 可能是任意形状（含横线/超长/非 hex），直接塞进 B3 头会破坏链路关联（issue #35）。
func validTraceID(s string) bool {
	if len(s) != 16 && len(s) != 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

// attributionClientName 生效的用量归属名：ClientName 非空取之；
// 空默认 "WorkBuddy"（伪造官方桌面端指纹；显式配 "SaaS" 可还原旧行为）。
func (c *Client) attributionClientName() string {
	return c.attributionClientNameFor(nil)
}

// attributionClientNameFor 按账号 realm 返回归属名：global → "WorkBuddy AI"，CN → "WorkBuddy"。
// 显式 ClientName 覆盖优先（兼容既有配置）。
func (c *Client) attributionClientNameFor(a *auth.Auth) string {
	if c != nil && c.ClientName != "" {
		return c.ClientName
	}
	if a != nil && a.IsGlobal() {
		return "WorkBuddy AI"
	}
	return "WorkBuddy"
}

// injectAttribution 注入用量归属头（X-Agent-Purpose / X-IDE-* / X-Product）。
// 仅在 chat/completions 路径生效（ChatHeaders 调用）。
//
// 默认（ClientName 空）即对齐官方桌面端指纹：X-Agent-Purpose="conversation"
// + X-IDE-Name/Type/Product="WorkBuddy"（CN）或 "WorkBuddy AI"（global）
// + X-IDE-Version=client_version，上游用量归因不再出现 client/agentPurpose 为空的
// 「网关特征」。global 账号的归属名必须与 UA 平台段（`WorkBuddy AI`）一致——
// 国际版维护后通道校验（11128）会检查此一致性。
// 显式 ClientName="SaaS" 还原旧行为（仅 X-Product="SaaS"，不设 X-IDE-*）；
// 配其他值则四头跟随该值。
func (c *Client) injectAttribution(req *http.Request, a *auth.Auth) {
	name := c.attributionClientNameFor(a)
	if name == "SaaS" {
		req.Header.Set("X-Product", "SaaS")
		return
	}
	// 真机抓包实测（global 5.8.4 chat）：X-IDE-Name/Type 恒为 `WorkBuddy`（两域一致），
	// X-Product 取 deploymentType = `SaaS`，另带 X-Private-Data/X-Agent-Intent/X-Agent-Type。
	// 此前把 global 的归属名写成 `WorkBuddy AI` 是**推断值**，官方从不这样发。
	ideName := name
	if c == nil || c.ClientName == "" {
		ideName = "WorkBuddy"
	}
	req.Header.Set("X-Agent-Purpose", "conversation")
	req.Header.Set("X-Agent-Intent", "craft")
	req.Header.Set("X-Agent-Type", "main")
	// 5.14.2 / 5.13.4 抓包与 CLI 源码（AGENT_CORE_HEADER/FEATURE_MODULE_HEADER）：
	// 主对话带 X-Agent-Core=agent-cli + X-Feature-Module=task_local（auxiliary 标题请求为空）。
	req.Header.Set("X-Agent-Core", "agent-cli")
	req.Header.Set("X-Feature-Module", "task_local")
	req.Header.Set("X-IDE-Name", ideName)
	req.Header.Set("X-IDE-Type", ideName)
	req.Header.Set("X-IDE-Version", c.clientVersionFor(a))
	req.Header.Set("X-Product", "SaaS")
	// X-Private-Data 按 realm 分档（实测差异）：intl 恒 `true`，CN 恒
	// `false`。这是两版客户端隐私开关的默认值差异，两域一致写死会与真机不符。
	if a != nil && a.IsGlobal() {
		req.Header.Set("X-Private-Data", "true")
	} else {
		req.Header.Set("X-Private-Data", "false")
	}
}

// ExtractClientIP 从入站请求提取客户端 IP 首段（X-Forwarded-For 首段，回落 X-Real-IP）。
// 仅用于**本地日志/审计**（internal/server/logging）；出站不再透传该 IP（官方客户端
// 从不发 X-Forwarded-For / X-Real-IP / X-Client-IP，见 config passthrough_ip 废弃说明）。
func ExtractClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		for i := 0; i < len(xff); i++ {
			if xff[i] == ',' {
				return strings.TrimSpace(xff[:i])
			}
		}
		return strings.TrimSpace(xff)
	}
	if real := strings.TrimSpace(r.Header.Get("X-Real-IP")); real != "" {
		return real
	}
	return ""
}

// BillingHeaders billing 接口请求头（report / travel / 任务领奖 / 余额签到等）。
// UA 语义：默认**不设置**（保持现状，Go 客户端自带默认 UA）；仅当显式配置
// c.UserAgent 非空才覆盖——避免默认路径给 billing 引入新的 UA 指纹。
func (c *Client) BillingHeaders(req *http.Request, a *auth.Auth) {
	// AccessToken 加锁快照（同 ChatHeaders：keepalive 可在 a.mu 内改写）。
	req.Header.Set("Authorization", "Bearer "+a.AccessTokenValue())
	// 官方 plugin/console 层请求实测 Accept 为宽松形态（application/json, text/plain, */*），
	// 与 chat 的严格 application/json 不同轨。
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Content-Type", "application/json")
	// Accept-Language 按 realm 切（D5，billing 域未走 CommonHeaders，单独注入）。
	// 实测 billing/console 路径带该头（CN `zh`/`zh-CN`，intl `en`/`en-US`），chat 不带。
	req.Header.Set("Accept-Language", acceptLanguageFor(a))
	if c != nil && c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	} else if ua := c.billingUAFor(a); ua != "" {
		req.Header.Set("User-Agent", ua)
	}
	// X-Product / X-Domain：官方全量请求恒带（见 CommonHeaders），billing 域单独注入。
	// X-Domain 同样跟随本次 base 的 Host（billing 走 billingBase）。
	req.Header.Set("X-Product", "SaaS")
	req.Header.Set("X-Domain", c.realmDomainFor(a, c.billingBase(a)))
	// X-Client-*：billing/portal 路径同样带（billing 域不走 CommonHeaders，单独注入）。
	c.injectXClientHeaders(req, a)
	c.injectIDEVersionHeaders(req, a)
	if a.UID != "" {
		req.Header.Set("X-User-Id", a.UID)
	}
	if a.EnterpriseID != "" {
		req.Header.Set("X-Enterprise-Id", a.EnterpriseID)
		req.Header.Set("X-Tenant-Id", a.EnterpriseID)
	}
	// 设备风控头：billing 域（report/travel/balance/checkin）同样注入。
	c.injectDeviceToken(req, a)
}

// RefreshHeaders refresh 端点专属头（X-Refresh-Token 只允许出现在这里）。
// 实测（plugin 层 refresh）：Accept 宽松形态 + X-Request-ID（32 hex）+ X-User-Id +
// X-Domain + X-Product: SaaS + X-Auth-Refresh-Source: plugin。
func (c *Client) RefreshHeaders(req *http.Request, a *auth.Auth) {
	c.CommonHeaders(req, a)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("X-Refresh-Token", a.RefreshToken)
	if a.UID != "" {
		req.Header.Set("X-User-Id", a.UID)
	}
	req.Header.Set("X-Request-ID", session.NewMessageID())
	if a.EnterpriseID != "" {
		req.Header.Set("X-Enterprise-Id", a.EnterpriseID)
	}
	// X-Auth-Refresh-Source 对齐官方客户端 refresh 渠道标识 "plugin"（D3）。
	req.Header.Set("X-Auth-Refresh-Source", "plugin")
}
