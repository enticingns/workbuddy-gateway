package upstream

import (
	"encoding/base64"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/enticingns/workbuddy-gateway/internal/auth"
)

// TestChatHeadersAlwaysSendConversationTrio 回归 issue #190：国际端点收紧通道
// 校验后，缺 X-Conversation-ID 的聊天请求会 400 / 11128（conversation id
// missing）。即使调用方没给会话 ID（零值 ChatMeta），三元组也必须齐全：
// X-Conversation-ID 为官方形态的带横线 UUIDv7（36 字符），
// request/message ID 为 32 位 hex（UUIDv7 去横线）。
func TestChatHeadersAlwaysSendConversationTrio(t *testing.T) {
	c := &Client{}
	req, err := http.NewRequest(http.MethodPost, "https://example.com/v2/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.ChatHeaders(req, testAuth(), "", ChatMeta{})

	uuidv7 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	if v := req.Header.Get("X-Conversation-ID"); !uuidv7.MatchString(v) {
		t.Errorf("X-Conversation-ID = %q, want 带横线 UUIDv7", v)
	}
	hex32 := regexp.MustCompile(`^[0-9a-f]{32}$`)
	for _, h := range []string{
		"X-Conversation-Request-ID",
		"X-Conversation-Message-ID",
	} {
		v := req.Header.Get(h)
		if v == "" {
			t.Fatalf("%s missing (通道校验会拒绝缺少会话三元组的请求)", h)
		}
		if !hex32.MatchString(v) {
			t.Errorf("%s = %q, want 32 hex", h, v)
		}
	}

	// 兜底会话 ID 每次请求新生成（不是常量），且与 request/message ID 不冲突。
	req2, _ := http.NewRequest(http.MethodPost, "https://example.com/v2/chat/completions", nil)
	c.ChatHeaders(req2, testAuth(), "", ChatMeta{})
	if req.Header.Get("X-Conversation-ID") == req2.Header.Get("X-Conversation-ID") {
		t.Error("fallback X-Conversation-ID should be fresh per request")
	}
}

// TestChatHeadersPreservesConversationID 入站带来的会话 ID 优先透传，不被兜底覆盖。
func TestChatHeadersPreservesConversationID(t *testing.T) {
	c := &Client{}
	req, _ := http.NewRequest(http.MethodPost, "https://example.com/v2/chat/completions", nil)
	const conv = "0123456789abcdef0123456789abcdef"
	c.ChatHeaders(req, testAuth(), "", ChatMeta{ConversationID: conv})
	if got := req.Header.Get("X-Conversation-ID"); got != conv {
		t.Errorf("X-Conversation-ID = %q, want supplied %q", got, conv)
	}
}

// testAuth 返回最小的 CN 账号（ChatHeaders 会读 UID/凭证，nil 会解引用）。
func testAuth() *auth.Auth {
	return &auth.Auth{UID: "u1", AccessToken: "at"}
}

// chatHeaderNames 返回 ChatHeaders 产出的全部头（凭证值不参与断言）。
func chatHeaderNames(t *testing.T, a *auth.Auth) http.Header {
	t.Helper()
	c := &Client{}
	req, err := http.NewRequest(http.MethodPost, "https://example.com/v2/chat/completions", nil)
	if err != nil {
		t.Fatal(err)
	}
	c.ChatHeaders(req, a, "203.0.113.7", ChatMeta{})
	return req.Header
}

// TestChatHeadersMatchCapturedBaseline chat 出站头族与真机抓包基线逐项对齐。
//
// 基线（2026-12-31 CN 5.14.2 / Global 5.13.4 真机抓包，/v2/chat/completions）：
//   - 必带：Accept=application/json、x-stainless-*（7）、X-Conversation-*、
//     X-Root-Request-ID、X-Agent-Intent/Purpose/Type、X-Agent-Core=agent-cli、
//     X-Feature-Module=task_local、X-IDE-Name/Type/Version、X-Product=SaaS、
//     X-Private-Data、X-Auth-Method=bearer、X-Userinfo=base64({uin,token_source})、
//     traceparent / b3 / X-B3-*（三套链路格式）、X-Domain、baggage（7 段新格式）。
//   - 绝不带：Origin、Referer、Accept-Language、X-Machine-ID、X-Session-ID、
//     X-Forwarded-For、X-Real-IP、X-Client-IP（官方 Electron/Node 层一个都不发）；
//     5.14.2 起还不再带 X-CodeBuddy-Request、X-Requested-With、acp-connection-id、
//     X-Product-Version（chat 只带 X-IDE-Version）。
//   - 分档：X-Private-Data 值 intl=true / CN=false；baggage / X-Agent-Runtime
//     两域都带（intl 5.8.4 起先是例外，5.9.4 起已与 CN 一致）。
func TestChatHeadersMatchCapturedBaseline(t *testing.T) {
	mustHave := []string{
		"Accept", "Content-Type", "User-Agent",
		"X-Product", "X-Domain", "X-User-Id",
		"X-Auth-Method", "X-Userinfo",
		"x-stainless-arch", "x-stainless-lang", "x-stainless-os",
		"x-stainless-package-version", "x-stainless-retry-count",
		"x-stainless-runtime", "x-stainless-runtime-version",
		"X-Conversation-ID", "X-Conversation-Request-ID", "X-Conversation-Message-ID",
		"X-Request-ID", "X-Root-Request-ID", "X-Trace-ID",
		"traceparent", "b3", "X-B3-TraceId", "X-B3-SpanId", "X-B3-Sampled",
		"X-Agent-Intent", "X-Agent-Purpose", "X-Agent-Type",
		"X-Agent-Core", "X-Feature-Module",
		"X-IDE-Name", "X-IDE-Type", "X-IDE-Version", "X-Private-Data",
		"baggage", "X-Agent-Runtime",
		"X-Client-Version", "X-Client-Platform", "X-Client-Product",
	}
	mustNotHave := []string{
		"Origin", "Referer", "Accept-Language",
		"X-Machine-ID", "X-Session-ID",
		"X-Forwarded-For", "X-Real-IP", "X-Client-IP",
		"X-CodeBuddy-Request", "X-Requested-With", "acp-connection-id",
		"X-Product-Version",
	}
	cn := chatHeaderNames(t, testAuth())
	for _, h := range mustHave {
		if cn.Get(h) == "" {
			t.Errorf("CN chat 缺头 %s（真机基线必带）", h)
		}
	}
	for _, h := range mustNotHave {
		if v := cn.Get(h); v != "" {
			t.Errorf("CN chat 不应带 %s=%q（官方实测不发）", h, v)
		}
	}
	if got := cn.Get("Accept"); got != "application/json" {
		t.Errorf("Accept = %q, want application/json（官方 chat 实测值）", got)
	}
	if got := cn.Get("X-Private-Data"); got != "false" {
		t.Errorf("CN X-Private-Data = %q, want false（5.11.3 起实测）", got)
	}
	if got := cn.Get("X-Agent-Core"); got != "agent-cli" {
		t.Errorf("X-Agent-Core = %q, want agent-cli", got)
	}
	if got := cn.Get("X-Feature-Module"); got != "task_local" {
		t.Errorf("X-Feature-Module = %q, want task_local", got)
	}
	if got := cn.Get("X-Auth-Method"); got != "bearer" {
		t.Errorf("X-Auth-Method = %q, want bearer", got)
	}
	if got := cn.Get("X-IDE-Version"); got != "5.14.2" {
		t.Errorf("CN X-IDE-Version = %q, want 5.14.2", got)
	}
	// X-Userinfo = base64({"uin":"<uid>","token_source":"bearer"})，企业号追加 owner_uin。
	if raw, err := base64.StdEncoding.DecodeString(cn.Get("X-Userinfo")); err != nil {
		t.Errorf("X-Userinfo not base64: %v", err)
	} else if string(raw) != `{"uin":"u1","token_source":"bearer"}` {
		t.Errorf("X-Userinfo = %s, want {\"uin\":\"u1\",\"token_source\":\"bearer\"}", raw)
	}
	ent := chatHeaderNames(t, &auth.Auth{UID: "u1", AccessToken: "at", EnterpriseID: "ent-1"})
	if raw, err := base64.StdEncoding.DecodeString(ent.Get("X-Userinfo")); err != nil {
		t.Errorf("enterprise X-Userinfo not base64: %v", err)
	} else if string(raw) != `{"uin":"u1","owner_uin":"ent-1","token_source":"bearer"}` {
		t.Errorf("enterprise X-Userinfo = %s, want owner_uin included", raw)
	}
	// baggage 7 段新格式：prompt_request_id / client_send_time / client_platform / x-agent-intent。
	bag := cn.Get("baggage")
	for _, want := range []string{
		"buddyId=,buddyName=,workbuddy.prompt_request_id=",
		",workbuddy.client_send_time=",
		",codebuddy.session_id=",
		",workbuddy.client_platform=pc,codebuddy.conversation_request_id=",
		",x-agent-intent=craft",
	} {
		if !strings.Contains(bag, want) {
			t.Errorf("baggage = %q, missing %q", bag, want)
		}
	}
	if cn.Get("X-Agent-Runtime") != "local-agent" {
		t.Errorf("CN 应带 X-Agent-Runtime: local-agent（5.11.3 起实测），got %q", cn.Get("X-Agent-Runtime"))
	}
	// 链路三套格式同源：traceparent/b3 必须复用 X-B3-TraceId/SpanId/ParentSpanId。
	// b3 单头带第 4 段父 span（intl 5.11.4 真机实测形态：trace-span-1-parent）。
	traceID, spanID := cn.Get("X-B3-TraceId"), cn.Get("X-B3-SpanId")
	parentID := cn.Get("X-B3-ParentSpanId")
	if want := "00-" + traceID + "-" + spanID + "-01"; cn.Get("traceparent") != want {
		t.Errorf("traceparent = %q, want %q", cn.Get("traceparent"), want)
	}
	if parentID == "" {
		t.Errorf("缺 X-B3-ParentSpanId（真机 chat 必带）")
	}
	if want := traceID + "-" + spanID + "-1-" + parentID; cn.Get("b3") != want {
		t.Errorf("b3 = %q, want %q", cn.Get("b3"), want)
	}

	gl := chatHeaderNames(t, &auth.Auth{UID: "u2", AccessToken: "at", Domain: "www.workbuddy.ai"})
	if got := gl.Get("X-Private-Data"); got != "true" {
		t.Errorf("intl X-Private-Data = %q, want true（5.9.4 实测）", got)
	}
	// intl 5.8.4 不带 baggage/X-Agent-Runtime，5.9.4 起与 CN 一致地带上
	// （2026-11-02 真机抓包：intl chat 头族相对 5.8.4 只多这两个）。
	if gl.Get("baggage") == "" || gl.Get("X-Agent-Runtime") != "local-agent" {
		t.Errorf("intl 应带 baggage + X-Agent-Runtime: local-agent（5.9.4 实测），got baggage=%q runtime=%q",
			gl.Get("baggage"), gl.Get("X-Agent-Runtime"))
	}
	if got := gl.Get("X-Domain"); got != domainGlobal {
		t.Errorf("intl X-Domain = %q, want %q", got, domainGlobal)
	}
	if got := cn.Get("X-Domain"); got != domainCN {
		t.Errorf("CN X-Domain = %q, want %q", got, domainCN)
	}
	// 国际 5.13.4 < 5.14：chat 仍带 X-IDE-Version（injectAttribution 设置），但不带 X-Product-Version。
	if got := gl.Get("X-Product-Version"); got != "" {
		t.Errorf("global 5.13.4 chat 不应带 X-Product-Version, got %q", got)
	}
	if got := gl.Get("X-Agent-Core"); got != "agent-cli" {
		t.Errorf("global X-Agent-Core = %q, want agent-cli", got)
	}
	if got := gl.Get("X-Auth-Method"); got != "bearer" {
		t.Errorf("global X-Auth-Method = %q, want bearer", got)
	}
}

// TestXDomainFollowsHost 断言 X-Domain 恒等于本次请求的 Host（官方真机不变式）。
// 回归点：CN 账号登录时落盘 domain 是 www.codebuddy.cn，而 cn.chat_base 指向
// www.workbuddy.cn，旧实现会让出站变成「Host=workbuddy.cn + X-Domain=codebuddy.cn」，
// 与官方形态不符，会被上游通道校验抽样命中 400 / code 11-128
// 「Illegal API invocation from an unapproved channel」（2026-11-08 国内机实测）。
func TestXDomainFollowsHost(t *testing.T) {
	cases := []struct {
		name    string
		client  *Client
		auth    *auth.Auth
		wantDom string
	}{
		{
			name:    "CN 落盘 codebuddy.cn + chat_base workbuddy.cn → 跟随 Host",
			client:  &Client{ChatBaseCN: "https://www.workbuddy.cn"},
			auth:    &auth.Auth{UID: "u1", AccessToken: "at", Domain: "www.codebuddy.cn"},
			wantDom: "www.workbuddy.cn",
		},
		{
			name:    "global 落盘 workbuddy.ai → 跟随 Host",
			client:  &Client{ChatBaseGlobal: "https://www.workbuddy.ai"},
			auth:    &auth.Auth{UID: "u2", AccessToken: "at", Domain: "www.workbuddy.ai"},
			wantDom: "www.workbuddy.ai",
		},
		{
			name:    "CN 未配 base → 回落落盘 domain（零回归）",
			client:  &Client{},
			auth:    &auth.Auth{UID: "u3", AccessToken: "at", Domain: "www.codebuddy.cn"},
			wantDom: "www.codebuddy.cn",
		},
		{
			name:    "无 domain 无 base → 常量兜底",
			client:  &Client{},
			auth:    &auth.Auth{UID: "u4", AccessToken: "at"},
			wantDom: domainCN,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, "https://example.com/v2/chat/completions", nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			tc.client.CommonHeaders(req, tc.auth)
			if got := req.Header.Get("X-Domain"); got != tc.wantDom {
				t.Errorf("X-Domain = %q, want %q", got, tc.wantDom)
			}
		})
	}
}

// TestXClientHeadersGatedByVersion 断言 X-Client-* 三头族按客户端版本判定下发。
//
// 真机抓包（2026-11-16 / 2026-11-21）：
//   - CN 5.11.3：全部请求都带 `5.11.3` / `windows` / `WorkBuddy`（chat、report、
//     portal、mcp 等路径 300+ 条全命中）；
//   - intl 5.9.4：chat + 全量路径一条都不带（11-08 基线 154 条同样零命中）；
//   - intl 5.11.4：全部请求都带 `5.11.4` / `windows` / `workbuddy-ai`
//     （11-21 启动期 57 条全命中，含 /v2/report、billing）；
//   - 两域 5.12.3：门控不变（>= 5.11 即下发），版本段自动取 5.12.3；
//   - CN 5.13.2 / intl 5.12.3（12-19）：门控不变，版本段各自取实际版本；
//   - CN 5.14.2 / intl 5.13.4（12-31）：门控不变，版本段各自取实际版本。
func TestXClientHeadersGatedByVersion(t *testing.T) {
	cases := []struct {
		name     string
		client   *Client
		auth     *auth.Auth
		wantVer  string
		wantProd string
	}{
		{
			name:     "CN 默认 5.14.2 → 带三头",
			client:   &Client{},
			auth:     &auth.Auth{UID: "u1", AccessToken: "at"},
			wantVer:  "5.14.2",
			wantProd: "WorkBuddy",
		},
		{
			name:     "intl 默认 5.13.4 → 带三头，产品段 workbuddy-ai",
			client:   &Client{},
			auth:     &auth.Auth{UID: "u2", AccessToken: "at", Domain: "www.workbuddy.ai"},
			wantVer:  "5.13.4",
			wantProd: "workbuddy-ai",
		},
		{
			name:     "intl 显式降到 5.9.4 → 不带（官方 5.9.4 实测不发）",
			client:   &Client{ClientVersion: "5.9.4"},
			auth:     &auth.Auth{UID: "u2b", AccessToken: "at", Domain: "www.workbuddy.ai"},
			wantVer:  "",
			wantProd: "",
		},
		{
			name:     "intl 显式抬到 6.0.0 → 带，且产品段跟随 applicationName",
			client:   &Client{ClientVersion: "6.0.0"},
			auth:     &auth.Auth{UID: "u3", AccessToken: "at", Domain: "www.workbuddy.ai"},
			wantVer:  "6.0.0",
			wantProd: "workbuddy-ai",
		},
		{
			name:     "低版本显式配置 → 不带",
			client:   &Client{ClientVersion: "5.10.9"},
			auth:     &auth.Auth{UID: "u4", AccessToken: "at"},
			wantVer:  "",
			wantProd: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodPost, "https://example.com/v2/chat/completions", nil)
			if err != nil {
				t.Fatalf("new request: %v", err)
			}
			tc.client.CommonHeaders(req, tc.auth)
			if got := req.Header.Get("X-Client-Version"); got != tc.wantVer {
				t.Errorf("X-Client-Version = %q, want %q", got, tc.wantVer)
			}
			if got := req.Header.Get("X-Client-Product"); got != tc.wantProd {
				t.Errorf("X-Client-Product = %q, want %q", got, tc.wantProd)
			}
			wantPlatform := ""
			if tc.wantVer != "" {
				wantPlatform = "windows"
			}
			if got := req.Header.Get("X-Client-Platform"); got != wantPlatform {
				t.Errorf("X-Client-Platform = %q, want %q", got, wantPlatform)
			}
		})
	}

	// billing 域不走 CommonHeaders，必须单独注入同一套。
	breq, err := http.NewRequest(http.MethodPost, "https://example.com/billing/meter/get-user-resource-summary", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	(&Client{}).BillingHeaders(breq, &auth.Auth{UID: "u5", AccessToken: "at"})
	if got := breq.Header.Get("X-Client-Version"); got != "5.14.2" {
		t.Errorf("billing X-Client-Version = %q, want 5.14.2", got)
	}
	if got := breq.Header.Get("X-IDE-Version"); got != "5.14.2" {
		t.Errorf("billing X-IDE-Version = %q, want 5.14.2", got)
	}
	if got := breq.Header.Get("X-Product-Version"); got != "5.14.2" {
		t.Errorf("billing X-Product-Version = %q, want 5.14.2", got)
	}
	if got := breq.Header.Get("X-CodeBuddy-Request"); got != "" {
		t.Errorf("billing 不应再带 X-CodeBuddy-Request, got %q", got)
	}
}

// TestIDEVersionHeadersGatedByVersion 断言 X-IDE-Version / X-Product-Version 按版本门控
// （2026-12-31 抓包：CN 5.14.2 全量请求带两个；Global 5.13.4 一条都不带）。
func TestIDEVersionHeadersGatedByVersion(t *testing.T) {
	cases := []struct {
		name     string
		client   *Client
		auth     *auth.Auth
		wantIDE  string
		wantProd string
	}{
		{"CN 默认 5.14.2 → 两头都带", &Client{}, &auth.Auth{UID: "u1", AccessToken: "at"}, "5.14.2", "5.14.2"},
		{"global 默认 5.13.4 → 都不带", &Client{}, &auth.Auth{UID: "u2", AccessToken: "at", Domain: "www.workbuddy.ai"}, "", ""},
		{"CN 显式 5.13.9 → 都不带", &Client{ClientVersion: "5.13.9"}, &auth.Auth{UID: "u3", AccessToken: "at"}, "", ""},
		{"CN 显式 5.15.0 → 两头都带", &Client{ClientVersion: "5.15.0"}, &auth.Auth{UID: "u4", AccessToken: "at"}, "5.15.0", "5.15.0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodGet, "https://example.com/v2/plugin/account", nil)
			tc.client.CommonHeaders(req, tc.auth)
			if got := req.Header.Get("X-IDE-Version"); got != tc.wantIDE {
				t.Errorf("X-IDE-Version = %q, want %q", got, tc.wantIDE)
			}
			if got := req.Header.Get("X-Product-Version"); got != tc.wantProd {
				t.Errorf("X-Product-Version = %q, want %q", got, tc.wantProd)
			}
			if got := req.Header.Get("X-CodeBuddy-Request"); got != "" {
				t.Errorf("CommonHeaders 不应带 X-CodeBuddy-Request, got %q", got)
			}
		})
	}
}

// TestClientVersionAtLeast 覆盖版本比较的边界（解析失败宁可不下发）。
func TestClientVersionAtLeast(t *testing.T) {
	cases := []struct {
		ver  string
		want bool
	}{
		{"5.11.3", true},
		{"5.11.0", true},
		{"5.12.0", true},
		{"6.0.0", true},
		{"5.10.9", false},
		{"4.11.0", false},
		{"5", false},
		{"", false},
		{"x.y.z", false},
	}
	for _, tc := range cases {
		if got := clientVersionAtLeast(tc.ver, 5, 11); got != tc.want {
			t.Errorf("clientVersionAtLeast(%q) = %v, want %v", tc.ver, got, tc.want)
		}
	}
}
