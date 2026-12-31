package panel

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestLoginEndpoints realm→端点映射：官方 2026-12-31 抓包（CN 5.14.2 / Global 5.13.4）：
// CN → www.workbuddy.cn + platform=workbuddy；global → www.workbuddy.ai + platform=workbuddy-ai；
// cn/空/非法值 → CN 兜底。token/account 与 state 同 base；accountFallback 为 /v2/plugin/account。
func TestLoginEndpoints(t *testing.T) {
	cases := []struct {
		realm        string
		wantState    string
		wantBase     string
		wantPlatform string
	}{
		{"global", "https://www.workbuddy.ai/v2/plugin/auth/state?platform=workbuddy-ai", "https://www.workbuddy.ai", "workbuddy-ai"},
		{"cn", "https://www.workbuddy.cn/v2/plugin/auth/state?platform=workbuddy", "https://www.workbuddy.cn", "workbuddy"},
		{"", "https://www.workbuddy.cn/v2/plugin/auth/state?platform=workbuddy", "https://www.workbuddy.cn", "workbuddy"},
		{"weird", "https://www.workbuddy.cn/v2/plugin/auth/state?platform=workbuddy", "https://www.workbuddy.cn", "workbuddy"},
	}
	for _, c := range cases {
		t.Run(c.realm, func(t *testing.T) {
			st, tok, acct, fallback := loginEndpoints(c.realm)
			if st != c.wantState {
				t.Errorf("realm=%q state=%q want %q", c.realm, st, c.wantState)
			}
			if tok != c.wantBase+"/v2/plugin/auth/token?state=" {
				t.Errorf("realm=%q token=%q", c.realm, tok)
			}
			if acct != c.wantBase+"/v2/plugin/login/account?state=" {
				t.Errorf("realm=%q account=%q", c.realm, acct)
			}
			if fallback != c.wantBase+"/v2/plugin/account" {
				t.Errorf("realm=%q fallback=%q", c.realm, fallback)
			}
			if got := loginPlatform(c.realm); got != c.wantPlatform {
				t.Errorf("realm=%q platform=%q want %q", c.realm, got, c.wantPlatform)
			}
		})
	}
}

// TestLoginHeaders 登录请求头族与官方 2026-12-31 抓包对齐：
//   - CN 5.14.2：UA WorkBuddy/5.14.2 WorkBuddy/5.14.2 CLI/2.191.1，带 X-IDE-Version +
//     X-Product-Version、X-No-Tenant-Id、X-Domain=www.workbuddy.cn；
//   - Global 5.13.4：UA workbuddy-ai/5.13.4 workbuddy-ai/5.13.4 CLI/2.185.0，
//     不带 X-IDE-Version/X-Product-Version/X-No-Tenant-Id，X-Domain=www.workbuddy.ai；
//   - 官方不发 Origin/Referer/X-Requested-With；无 bearer 发 X-No-Authorization: true，
//     带 bearer 时发 Authorization 且不再发 X-No-Authorization；withDomain=false 不带 X-Domain。
func TestLoginHeaders(t *testing.T) {
	check := func(t *testing.T, realm, bearer string, withDomain bool) http.Header {
		t.Helper()
		method := http.MethodGet
		if bearer == "" {
			method = http.MethodPost
		}
		req, err := http.NewRequest(method, "https://example.com/v2/plugin/auth/state", nil)
		if err != nil {
			t.Fatal(err)
		}
		loginHeaders(req, realm, bearer, "dev-tok", withDomain)
		return req.Header
	}

	cn := check(t, "cn", "", true)
	for _, h := range []string{"Accept", "Content-Type", "User-Agent", "X-Request-ID", "X-Product",
		"X-Device-Token", "X-Client-Version", "X-Client-Platform", "X-Client-Product",
		"X-IDE-Version", "X-Product-Version", "X-Domain",
		"X-No-Authorization", "X-No-User-Id", "X-No-Enterprise-Id", "X-No-Department-Info", "X-No-Tenant-Id"} {
		if cn.Get(h) == "" {
			t.Errorf("CN 登录请求缺头 %s", h)
		}
	}
	for _, h := range []string{"Origin", "Referer", "X-Requested-With"} {
		if cn.Get(h) != "" {
			t.Errorf("CN 登录请求不应带 %s=%q", h, cn.Get(h))
		}
	}
	if got := cn.Get("User-Agent"); got != "WorkBuddy/5.14.2 WorkBuddy/5.14.2 CLI/2.191.1" {
		t.Errorf("CN UA = %q", got)
	}
	if got := cn.Get("X-Client-Product"); got != "WorkBuddy" {
		t.Errorf("CN X-Client-Product = %q", got)
	}
	if got := cn.Get("X-Domain"); got != "www.workbuddy.cn" {
		t.Errorf("CN X-Domain = %q", got)
	}
	if got := cn.Get("X-No-Authorization"); got != "true" {
		t.Errorf("CN X-No-Authorization = %q want true", got)
	}

	gl := check(t, "global", "", true)
	if got := gl.Get("User-Agent"); got != "workbuddy-ai/5.13.4 workbuddy-ai/5.13.4 CLI/2.185.0" {
		t.Errorf("global UA = %q", got)
	}
	if got := gl.Get("X-Client-Product"); got != "workbuddy-ai" {
		t.Errorf("global X-Client-Product = %q", got)
	}
	if got := gl.Get("X-Domain"); got != "www.workbuddy.ai" {
		t.Errorf("global X-Domain = %q", got)
	}
	for _, h := range []string{"X-IDE-Version", "X-Product-Version", "X-No-Tenant-Id"} {
		if v := gl.Get(h); v != "" {
			t.Errorf("global 5.13.4 登录请求不应带 %s=%q", h, v)
		}
	}

	// 带 bearer（login/account）：Authorization + 仍带 X-No-User-Id 等，无 X-No-Authorization。
	acct := check(t, "cn", "at-1", true)
	if acct.Get("Authorization") != "Bearer at-1" {
		t.Errorf("Authorization = %q", acct.Get("Authorization"))
	}
	if acct.Get("X-No-Authorization") != "" {
		t.Errorf("带 bearer 时不应带 X-No-Authorization=%q", acct.Get("X-No-Authorization"))
	}
	if acct.Get("X-No-User-Id") != "true" || acct.Get("X-No-Tenant-Id") != "true" {
		t.Errorf("account 请求应带 X-No-User-Id/X-No-Tenant-Id: true")
	}

	// auth/token 官方不带 X-Domain，GET 请求不带 Content-Type。
	tokReq, err := http.NewRequest(http.MethodGet, "https://example.com/v2/plugin/auth/token?state=s", nil)
	if err != nil {
		t.Fatal(err)
	}
	loginHeaders(tokReq, "cn", "", "dev-tok", false)
	if tokReq.Header.Get("X-Domain") != "" {
		t.Errorf("token 请求不应带 X-Domain=%q", tokReq.Header.Get("X-Domain"))
	}
	if tokReq.Header.Get("Content-Type") != "" {
		t.Errorf("GET token 请求不应带 Content-Type=%q", tokReq.Header.Get("Content-Type"))
	}
	if tokReq.Header.Get("X-IDE-Version") != "5.14.2" || tokReq.Header.Get("X-Product-Version") != "5.14.2" {
		t.Errorf("CN token 请求应带 X-IDE-Version/X-Product-Version")
	}
}

// TestDecorateLoginURL 登录链接装饰：个人/企业都带 force_login=1（强制重新登录，
// 不复用浏览器现有会话）；个人 CN 走手机号（phone）、Global 走邮箱（email），
// 企业用户走 SSO（sso）。
func TestDecorateLoginURL(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		realm     string
		loginType string
		wantType  string
	}{
		{"personal cn", "https://www.workbuddy.cn/login?platform=workbuddy&state=s1", "cn", "personal", "phone"},
		{"enterprise cn", "https://www.workbuddy.cn/login?platform=workbuddy&state=s1", "cn", "enterprise", "sso"},
		{"personal global", "https://www.workbuddy.ai/login?platform=workbuddy-ai&state=s2", "global", "personal", "email"},
		{"enterprise global", "https://www.workbuddy.ai/login?platform=workbuddy-ai&state=s2", "global", "enterprise", "sso"},
		{"empty type defaults personal", "https://www.workbuddy.ai/login?platform=workbuddy-ai&state=s3", "global", "", "email"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := decorateLoginURL(c.raw, c.realm, c.loginType)
			u, err := url.Parse(got)
			if err != nil {
				t.Fatalf("parse %q: %v", got, err)
			}
			q := u.Query()
			if q.Get("force_login") != "1" {
				t.Errorf("force_login=%q want 1", q.Get("force_login"))
			}
			if q.Get("force_login_type") != c.wantType {
				t.Errorf("force_login_type=%q want %q", q.Get("force_login_type"), c.wantType)
			}
			if q.Get("state") == "" || !strings.HasPrefix(q.Get("platform"), "workbuddy") {
				t.Errorf("original params lost: %q", got)
			}
		})
	}
	if got := decorateLoginURL("://bad", "cn", "enterprise"); got != "://bad" {
		t.Errorf("invalid url should be returned as-is, got %q", got)
	}
}
