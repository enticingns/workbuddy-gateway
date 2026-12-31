// login.go 面板内嵌的 WorkBuddy OAuth 设备授权流程（cmd/login 的进程内移植）。
//
//	POST /panel/api/login/start → 拿 state+authUrl，state 存进程内（不再落 /tmp，
//	  原方案在 Windows 上不可用），返回授权 URL；
//	GET  /panel/api/login/poll   → 面板前端每 3s 轮询本接口；未完成返回 done=false，
//	  完成后取 uid/nickname、凭证落盘 auths/workbuddy-<uid>.json、热加载进池
//	  （pool.Add + Revive），并顺带签到 + 余额刷新 —— 免重启加载新账号。
//
// 无 PKCE（workbuddy 设备流由服务端签发 state）。端点与请求头对齐官方客户端
// 2026-12-31 真机抓包（CN 5.14.2 / Global 5.13.4）：
//   - CN：https://www.workbuddy.cn/v2/plugin/auth/state?platform=workbuddy
//   - Global：https://www.workbuddy.ai/v2/plugin/auth/state?platform=workbuddy-ai
//
// 官方登录请求不发 Origin/Referer/X-Requested-With，UA 为 CLI 形态三段式，
// 并带 X-Client-* / X-Product / X-Request-ID / X-Device-Token / X-No-* 等头族。
package panel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/enticingns/workbuddy-gateway/internal/auth"
	"github.com/enticingns/workbuddy-gateway/internal/session"
	"github.com/enticingns/workbuddy-gateway/internal/upstream"
)

const (
	upstreamBaseCN     = "https://www.workbuddy.cn"
	upstreamBaseGlobal = "https://www.workbuddy.ai"
)

// loginPlatform 官方登录页 platform 参数：CN `workbuddy`（product.json
// authentication.attributes.platform）、Global `workbuddy-ai`。
// 旧值 `CLI` 已不被官方 5.14.2 / 5.13.4 客户端使用。
func loginPlatform(realm string) string {
	if realm == "global" {
		return "workbuddy-ai"
	}
	return "workbuddy"
}

// loginDomain 返回 realm 对应的官方域（X-Domain 取值）。
func loginDomain(realm string) string {
	if realm == "global" {
		return "www.workbuddy.ai"
	}
	return "www.workbuddy.cn"
}

// loginEndpoints 按 realm 返回设备授权端点（auth/state、auth/token、login/account）
// 与账号兜底端点（/v2/plugin/account，CN 官方登录后直接调它取账号信息）。
// realm=="global" → 国际版（www.workbuddy.ai）；cn/非法/缺省 → CN（www.workbuddy.cn）。
func loginEndpoints(realm string) (state, token, account, accountFallback string) {
	base := upstreamBaseCN
	if realm == "global" {
		base = upstreamBaseGlobal
	}
	platform := loginPlatform(realm)
	return base + "/v2/plugin/auth/state?platform=" + platform,
		base + "/v2/plugin/auth/token?state=",
		base + "/v2/plugin/login/account?state=",
		base + "/v2/plugin/account"
}

// loginHTTP 设备授权专用 client：短超时、无 cookie（每请求携带 state，无会话态）。
var loginHTTP = &http.Client{Timeout: 30 * time.Second}

// loginHeaders 注入官方登录请求头族（CN 5.14.2 / Global 5.13.4 抓包）：
//   - Accept 宽松形态 + CLI 形态 UA（<app>/<ver> <app>/<ver> CLI/<cli>）；
//   - X-Client-Version/Platform/Product、X-Product=SaaS、X-Request-ID（32 hex）、X-Device-Token；
//   - CN >= 5.14 另带 X-IDE-Version + X-Product-Version（Global 5.13.4 不带）；
//   - 无 bearer：X-No-Authorization/User-Id/Enterprise-Id/Department-Info(/Tenant-Id): true；
//     带 bearer：Authorization + X-No-User-Id/Enterprise-Id/Department-Info(/Tenant-Id): true；
//   - X-Domain 仅 auth/state 与 account 请求携带（auth/token 官方不带）；
//   - 官方不发 Origin / Referer / X-Requested-With。
func loginHeaders(req *http.Request, realm, bearer, deviceToken string, withDomain bool) {
	ver := upstream.DefaultClientVersionForRealm(realm)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	if req.Method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("User-Agent", upstream.DefaultClientUserAgentForRealm(realm))
	req.Header.Set("X-Request-ID", session.NewMessageID())
	req.Header.Set("X-Product", "SaaS")
	if deviceToken != "" {
		req.Header.Set("X-Device-Token", deviceToken)
	}
	req.Header.Set("X-Client-Version", ver)
	req.Header.Set("X-Client-Platform", "windows")
	req.Header.Set("X-Client-Product", upstream.DefaultApplicationNameForRealm(realm))
	if upstream.ClientVersionAtLeast(ver, 5, 14) {
		req.Header.Set("X-IDE-Version", ver)
		req.Header.Set("X-Product-Version", ver)
	}
	if withDomain {
		req.Header.Set("X-Domain", loginDomain(realm))
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	} else {
		req.Header.Set("X-No-Authorization", "true")
	}
	req.Header.Set("X-No-User-Id", "true")
	req.Header.Set("X-No-Enterprise-Id", "true")
	req.Header.Set("X-No-Department-Info", "true")
	if realm != "global" {
		req.Header.Set("X-No-Tenant-Id", "true")
	}
}

// validUID 校验上游返回的 uid 是否可安全用于拼文件名。
// 只放行字母、数字、下划线、连字符（腾讯侧 uid 实测为 UUID 形态），
// 长度上限 64 兜底异常超长串；拒绝 . / \ 等路径字符与空串。
func validUID(uid string) bool {
	if uid == "" || len(uid) > 64 {
		return false
	}
	for _, c := range uid {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

// apiEnvelope 与 upstream 同形：{code,msg,data}，code!=0 视为业务错误。
type apiEnvelope struct {
	Code int             `json:"code"`
	Msg  string          `json:"msg"`
	Data json.RawMessage `json:"data"`
}

// doJSON 发一次 JSON 请求并解信封。realm 决定头族与版本；withDomain 控制是否带 X-Domain。
func doJSON(method, fullURL, bearer string, body io.Reader, realm, deviceToken string, withDomain bool) (json.RawMessage, int, error) {
	req, err := http.NewRequest(method, fullURL, body)
	if err != nil {
		return nil, 0, err
	}
	loginHeaders(req, realm, bearer, deviceToken, withDomain)
	resp, err := loginHTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("http_error: upstream %d", resp.StatusCode)
	}
	var env apiEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, resp.StatusCode, fmt.Errorf("parse failed: %w", err)
	}
	if env.Code != 0 {
		return nil, resp.StatusCode, fmt.Errorf("code=%d msg=%s", env.Code, env.Msg)
	}
	return env.Data, resp.StatusCode, nil
}

// decorateLoginURL 给上游 authUrl 追加登录页提示参数：
//   - force_login=1：强制走登录表单（不复用浏览器现有会话）；
//   - 企业用户：force_login_type=sso（SSO 企业域名/企业邮箱登录页）；
//   - 个人账户：CN 用手机号登录（phone）、Global 用邮箱登录（email）。
//
// 注：2026-12-31 官方客户端抓包实测，CN 手机号与微信扫码登录签发的 token claims
// 均带 token_source=enterprise_switch（console 登录页 azp=console 的固有形态），
// 该声明不是登录方式或异常会话的判据。
func decorateLoginURL(rawURL, realm, loginType string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return rawURL
	}
	q := u.Query()
	q.Set("force_login", "1")
	switch {
	case loginType == "enterprise":
		q.Set("force_login_type", "sso")
	case realm == "global":
		q.Set("force_login_type", "email")
	default:
		q.Set("force_login_type", "phone")
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// loginStart 发起设备授权：POST auth/state 拿授权 URL。
// body 可带 {"realm":"global","login_type":"enterprise"}（缺省 cn / personal）；
// state 会话记 realm+loginType，poll 同 realm 落盘。
func (p *Panel) loginStart(w http.ResponseWriter, r *http.Request) {
	realm := "cn"
	loginType := "personal"
	if r.Body != nil {
		var reqBody struct {
			Realm          string `json:"realm"`
			LoginType      string `json:"login_type"`
			LoginTypeCamel string `json:"loginType"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&reqBody); err == nil {
			if reqBody.Realm == "global" {
				realm = "global"
			}
			lt := reqBody.LoginType
			if lt == "" {
				lt = reqBody.LoginTypeCamel
			}
			if lt == "enterprise" {
				loginType = "enterprise"
			}
		}
	}
	epState, _, _, _ := loginEndpoints(realm)
	data, status, err := doJSON(http.MethodPost, epState, "", bytes.NewReader([]byte("{}")), realm, p.deviceToken(), true)
	if err != nil {
		writeErr(w, http.StatusBadGateway, fmt.Sprintf("auth state (upstream %d): %v", status, err))
		return
	}
	var st struct {
		State   string `json:"state"`
		AuthURL string `json:"authUrl"`
	}
	if err := json.Unmarshal(data, &st); err != nil || st.State == "" || st.AuthURL == "" {
		writeErr(w, http.StatusBadGateway, "auth state: missing state or authUrl")
		return
	}
	authURL := decorateLoginURL(st.AuthURL, realm, loginType)
	p.loginMu.Lock()
	// 顺手回收过期会话，防"开弹窗走开"的 state 滞留。
	for s, sess := range p.logins {
		if time.Since(sess.created) > loginTTL {
			delete(p.logins, s)
		}
	}
	p.logins[st.State] = loginSession{created: time.Now(), realm: realm, loginType: loginType}
	p.loginMu.Unlock()
	log.Printf("panel: 发起 OAuth 添加账号 realm=%s type=%s（state=%s...）", realm, loginType, st.State[:min(8, len(st.State))])
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": authURL, "state": st.State, "realm": realm, "login_type": loginType})
}

// loginPoll 轮询登录态。未完成 → {done:false}；完成 → 建凭证、落盘、热加载、签到。
func (p *Panel) loginPoll(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	if state == "" {
		writeErr(w, http.StatusBadRequest, "missing state")
		return
	}
	p.loginMu.Lock()
	sess, known := p.logins[state]
	p.loginMu.Unlock()
	if !known {
		writeErr(w, http.StatusNotFound, "unknown or expired state（请重新发起添加账号）")
		return
	}
	_, epToken, epAcct, epAcctFallback := loginEndpoints(sess.realm)
	deviceToken := p.deviceToken()

	// auth/token 是权威登录状态端点：pending 时业务 code 非 0（"login ing"）。
	tokRaw, _, err := doJSON(http.MethodGet, epToken+state, "", nil, sess.realm, deviceToken, false)
	if err != nil {
		// pending / 未完成：面板前端继续轮询。
		writeJSON(w, http.StatusOK, map[string]any{"done": false, "message": err.Error()})
		return
	}
	var tok struct {
		AccessToken  string `json:"accessToken"`
		RefreshToken string `json:"refreshToken"`
		ExpiresIn    int64  `json:"expiresIn"`
		Domain       string `json:"domain"`
	}
	if err := json.Unmarshal(tokRaw, &tok); err != nil || tok.AccessToken == "" {
		writeJSON(w, http.StatusOK, map[string]any{"done": false, "message": "waiting for login"})
		return
	}

	// 完成：取 uid/nickname（失败不阻塞，仅缺展示名）。
	var acct struct {
		UID          string `json:"uid"`
		EnterpriseID string `json:"enterpriseId"`
		Nickname     string `json:"nickname"`
	}
	if acctRaw, _, err := doJSON(http.MethodGet, epAcct+state, tok.AccessToken, nil, sess.realm, deviceToken, true); err == nil {
		_ = json.Unmarshal(acctRaw, &acct)
	}
	// CN 官方 5.14.2 登录后直接 GET /v2/plugin/account（Bearer）取账号信息；
	// login/account 拿不到 uid 时按官方形态兜底（该端点无 enterpriseId）。
	if acct.UID == "" {
		if acctRaw, _, err := doJSON(http.MethodGet, epAcctFallback, tok.AccessToken, nil, sess.realm, deviceToken, true); err == nil {
			_ = json.Unmarshal(acctRaw, &acct)
		}
	}
	if acct.UID == "" {
		writeErr(w, http.StatusBadGateway, "login done but no uid（token 已发但账号信息获取失败，请重试）")
		return
	}
	// UID 来自上游响应，未经校验就用于拼文件名会被路径穿越利用
	// （filepath.Join("./auths", "workbuddy-../../evil.json") → auths/evil.json）。
	// UID 是腾讯侧账号标识，实测为 UUID（十六进制与连字符），故只放行 [A-Za-z0-9_-]。
	if !validUID(acct.UID) {
		writeErr(w, http.StatusBadGateway, "上游返回的 uid 含非法字符，拒绝落盘（防路径穿越）")
		return
	}

	// 凭证落盘（嵌套形，与 auths/ 目录既有格式一致）→ 热加载进池。
	if err := os.MkdirAll(p.cfg.AuthDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, "mkdir auth dir: "+err.Error())
		return
	}
	a := &auth.Auth{
		AccessToken:  tok.AccessToken,
		RefreshToken: tok.RefreshToken,
		ExpiresAt:    time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second).Unix(),
		Domain:       tok.Domain,
		UID:          acct.UID,
		EnterpriseID: acct.EnterpriseID,
		Nickname:     acct.Nickname,
		FilePath:     filepath.Join(p.cfg.AuthDir, fmt.Sprintf("workbuddy-%s.json", acct.UID)),
	}
	// global 登录：落盘 auth.realm=global（Realm() 按此判域；不写则依赖 domain 后缀回落）。
	if sess.realm == "global" {
		if _, err := auth.BackfillRealmFor(a, "global"); err != nil {
			writeErr(w, http.StatusInternalServerError, "set realm: "+err.Error())
			return
		}
	} else {
		// CN 也显式补 realm 键（幂等），让 auth 文件形态统一（与 LoadDir 存量迁移对齐）。
		_, _ = a.BackfillRealm()
	}
	if err := a.SaveAtomic(); err != nil {
		writeErr(w, http.StatusInternalServerError, "save auth: "+err.Error())
		return
	}
	p.cfg.Pool.Add(a)
	p.cfg.Pool.Revive(acct.UID) // 全新登录 = 人工恢复口径：清掉旧号遗留的禁用/冷却/熔断

	// 顺带签到 + 余额刷新（幂等；失败不影响登录结果，只体现在返回字段里）。
	// realm 分支：CN 走 DailyCheckin；global 无 CN 签到体系，改为注册激活 + trial 领取
	// （D4 门控同 scheduler：CN 任务端点对 global 不发起任何调用）。
	checkinMsg := ""
	remain := int64(-1)
	total := int64(0)
	if sess.realm == "global" {
		// 注册激活（幂等）：region required 时自动补地区（白名单首个，HK）后重新激活。
		// 失败不阻断登录结果（auth 已落盘），只在返回字段里体现。
		if activated, err := p.cfg.Upstream.GlobalCompleteRegistration(a); err != nil {
			checkinMsg = "注册激活失败: " + err.Error()
			log.Printf("panel: global 注册激活 uid=%s: %v", acct.UID, err)
		} else if activated {
			log.Printf("panel: global 注册激活 uid=%s 完成", acct.UID)
		}
		// trial 加油包（幂等 14051 = 已领过，非错误）。
		if claimed, err := p.cfg.Upstream.ClaimTrial(a); err != nil {
			checkinMsg = joinMsg(checkinMsg, "trial 领取失败: "+err.Error())
			log.Printf("panel: global trial uid=%s: %v", acct.UID, err)
		} else if claimed {
			log.Printf("panel: global trial uid=%s 已领", acct.UID)
		}
	} else if !a.IsEnterprise() {
		// 企业版跳过签到：上游 POST /v2/billing/meter/daily-checkin 对企业号
		// 400 code 10001「企业账号不支持该操作」，发了只会把该错误写进登录返回。
		// 下方 UserResource 余额查询照常（企业额度走 get-enterprise-user-usage 口径）。
		if err := p.cfg.Upstream.DailyCheckin(a); err != nil {
			checkinMsg = err.Error()
			p.disableIfSessionDead(acct.UID, err)
		}
	}
	if rm, tt, err := p.cfg.Upstream.UserResource(a); err == nil {
		remain, total = rm, tt
		p.cfg.Pool.ReenableIfCredits(acct.UID, rm, tt)
	} else {
		p.disableIfSessionDead(acct.UID, err)
	}

	p.loginMu.Lock()
	delete(p.logins, state)
	p.loginMu.Unlock()
	log.Printf("panel: 新账号已热加载 uid=%s nickname=%q realm=%s（免重启生效）", acct.UID, acct.Nickname, sess.realm)
	// 注：官方 CN 登录（手机号/微信）token claims 恒带 token_source=enterprise_switch，
	// 属 console 登录页的正常签发形态，不再据此告警或要求用户重登。
	writeJSON(w, http.StatusOK, map[string]any{
		"done":            true,
		"uid":             acct.UID,
		"nickname":        acct.Nickname,
		"realm":           sess.realm,
		"login_type":      sess.loginType,
		"credits":         remain,
		"credits_total":   total,
		"checkin_message": checkinMsg,
		"warning":         "",
	})
}

// joinMsg 拼接 login 完成后的提示消息（多段用「；」连接，空段跳过）。
func joinMsg(parts ...string) string {
	out := ""
	for _, s := range parts {
		if s == "" {
			continue
		}
		if out != "" {
			out += "；"
		}
		out += s
	}
	return out
}

// deviceToken 返回配置的全局 X-Device-Token（upstream 为 nil 时为空）。
func (p *Panel) deviceToken() string {
	if p.cfg.Upstream == nil {
		return ""
	}
	return p.cfg.Upstream.DeviceTokenValue()
}

// loginRegions 返回 global 注册可选地区（panel 前端选地区弹窗用；CN 不调用）。
// 未持账号时返回白名单静态兜底（前端只读展示，不依赖上游）。
func (p *Panel) loginRegions(w http.ResponseWriter, r *http.Request) {
	// 静态白名单（对齐国际版 web 展示集）：面板前端只读展示，无需账号态。
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true,
		"regions": []map[string]string{
			{"code": "HK", "name": "Hong Kong"},
			{"code": "MO", "name": "Macao"},
			{"code": "SG", "name": "Singapore"},
			{"code": "TH", "name": "Thailand"},
			{"code": "PH", "name": "Philippines"},
			{"code": "MY", "name": "Malaysia"},
			{"code": "ID", "name": "Indonesia"},
		},
	})
}
