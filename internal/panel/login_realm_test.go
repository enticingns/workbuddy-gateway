package panel

import (
	"net/url"
	"testing"
)

// TestLoginEndpoints realm→端点映射：global 三端点全在 workbuddy.ai 域，
// cn/空/非法值 → copilot.tencent.com（零回归兜底）。
func TestLoginEndpoints(t *testing.T) {
	cases := []struct {
		realm      string
		wantState  string
		wantOrigin string
	}{
		{"global", "https://www.workbuddy.ai/v2/plugin/auth/state?platform=CLI", "https://www.workbuddy.ai"},
		{"cn", "https://copilot.tencent.com/v2/plugin/auth/state?platform=CLI", "https://www.codebuddy.cn"},
		{"", "https://copilot.tencent.com/v2/plugin/auth/state?platform=CLI", "https://www.codebuddy.cn"},
		{"weird", "https://copilot.tencent.com/v2/plugin/auth/state?platform=CLI", "https://www.codebuddy.cn"},
	}
	for _, c := range cases {
		t.Run(c.realm, func(t *testing.T) {
			st, tok, acct, origin := loginEndpoints(c.realm)
			if st != c.wantState {
				t.Errorf("realm=%q state=%q want %q", c.realm, st, c.wantState)
			}
			if origin != c.wantOrigin {
				t.Errorf("realm=%q origin=%q want %q", c.realm, origin, c.wantOrigin)
			}
			// token/account 端点必与 state 同 base。
			if c.realm == "global" {
				if tok[:len("https://www.workbuddy.ai")] != "https://www.workbuddy.ai" ||
					acct[:len("https://www.workbuddy.ai")] != "https://www.workbuddy.ai" {
					t.Errorf("global token/account endpoints should be workbuddy.ai: %q %q", tok, acct)
				}
			} else {
				if tok[:len("https://copilot.tencent.com")] != "https://copilot.tencent.com" ||
					acct[:len("https://copilot.tencent.com")] != "https://copilot.tencent.com" {
					t.Errorf("cn token/account endpoints should be copilot.tencent.com: %q %q", tok, acct)
				}
			}
		})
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
		{"personal cn", "https://copilot.tencent.com/login?platform=CLI&state=s1", "cn", "personal", "phone"},
		{"enterprise cn", "https://copilot.tencent.com/login?platform=CLI&state=s1", "cn", "enterprise", "sso"},
		{"personal global", "https://www.workbuddy.ai/login?platform=CLI&state=s2", "global", "personal", "email"},
		{"enterprise global", "https://www.workbuddy.ai/login?platform=CLI&state=s2", "global", "enterprise", "sso"},
		{"empty type defaults personal", "https://www.workbuddy.ai/login?platform=CLI&state=s3", "global", "", "email"},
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
			if q.Get("state") == "" || q.Get("platform") != "CLI" {
				t.Errorf("original params lost: %q", got)
			}
		})
	}
	if got := decorateLoginURL("://bad", "cn", "enterprise"); got != "://bad" {
		t.Errorf("invalid url should be returned as-is, got %q", got)
	}
}
