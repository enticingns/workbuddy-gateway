package pool

import (
	"encoding/base64"
	"testing"

	"github.com/enticingns/workbuddy-gateway/internal/auth"
)

// TestStatusEnterpriseSessionFlag 面板状态透出企业切换会话标记：
// token_source=enterprise_switch 的个人号标 enterprise_session=true；
// 普通会话不标；真企业版由 enterprise 字段表达，不重复标 enterprise_session。
func TestStatusEnterpriseSessionFlag(t *testing.T) {
	jwt := func(payload string) string {
		return "hdr." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".sig"
	}
	p := New("")
	p.Add(&auth.Auth{UID: "u1", AccessToken: jwt(`{"token_source":"enterprise_switch"}`)})
	p.Add(&auth.Auth{UID: "u2", AccessToken: jwt(`{"token_source":"oneid_login"}`)})
	p.Add(&auth.Auth{UID: "u3", EnterpriseID: "e1", AccessToken: jwt(`{"token_source":"enterprise_switch"}`)})
	byUID := map[string]Status{}
	for _, st := range p.List() {
		byUID[st.UID] = st
	}
	if !byUID["u1"].EnterpriseSession {
		t.Error("u1 企业切换会话应标记 enterprise_session=true")
	}
	if byUID["u2"].EnterpriseSession {
		t.Error("u2 普通会话不应标记 enterprise_session")
	}
	if byUID["u3"].EnterpriseSession {
		t.Error("u3 真企业版不应标记 enterprise_session（由 enterprise 字段表达）")
	}
}
