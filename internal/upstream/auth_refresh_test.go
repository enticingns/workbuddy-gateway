package upstream

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/enticingns/workbuddy-gateway/internal/auth"
)

func TestIsTerminalSessionDead(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"invalid_grant", &Error{Kind: ErrSessionDead, Status: 401, Msg: `{"code":12153,"msg":"12153:refresh token failed:idsvc token: invalid_grant: refresh token revoked (http 401)"}`}, true},
		{"revoked", &Error{Kind: ErrSessionDead, Status: 401, Msg: `refresh token revoked`}, true},
		{"refresh token is invalid", &Error{Kind: ErrSessionDead, Status: 401, Msg: `refresh token is invalid`}, true},
		{"generic 12153", &Error{Kind: ErrSessionDead, Status: 401, Msg: `{"code":12153,"msg":"Offline user session not found"}`}, false},
		{"not session dead", &Error{Kind: ErrClient, Status: 400, Msg: `invalid_grant`}, false},
		{"plain error", errors.New("invalid_grant"), false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsTerminalSessionDead(tc.err); got != tc.want {
				t.Errorf("IsTerminalSessionDead()=%v want %v", got, tc.want)
			}
		})
	}
}

func TestDoJSONAuthRefreshesOn401AndRetries(t *testing.T) {
	var bizCalls, refreshCalls int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/v2/plugin/auth/token/refresh") {
			atomic.AddInt32(&refreshCalls, 1)
			if r.Header.Get("X-Refresh-Token") != "rt-old" {
				return nil, errors.New("refresh used wrong token: " + r.Header.Get("X-Refresh-Token"))
			}
			return jsonResp(200, `{"code":0,"data":{"accessToken":"at-new","refreshToken":"rt-new","expiresIn":3600}}`), nil
		}
		atomic.AddInt32(&bizCalls, 1)
		if r.Header.Get("Authorization") == "Bearer at-old" {
			return jsonResp(401, `<html><head><title>401 Authorization Required</title></head><body><center><h1>401 Authorization Required</h1></center></body></html>`), nil
		}
		if r.Header.Get("Authorization") != "Bearer at-new" {
			return nil, errors.New("retry used wrong token: " + r.Header.Get("Authorization"))
		}
		return jsonResp(200, `{"code":0,"data":{"ok":true}}`), nil
	})
	a := &auth.Auth{UID: "u1", AccessToken: "at-old", RefreshToken: "rt-old", ExpiresAt: 9999999999}
	req, err := http.NewRequest(http.MethodGet, "https://billing.example/v2/billing/meter/get-user-resource", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+a.AccessTokenValue())
	data, err := c.doJSONAuth(a, req)
	if err != nil {
		t.Fatalf("doJSONAuth: %v", err)
	}
	if !strings.Contains(string(data), `"ok":true`) {
		t.Errorf("data=%s", data)
	}
	if got := atomic.LoadInt32(&bizCalls); got != 2 {
		t.Errorf("business calls=%d want 2 (401 + retry)", got)
	}
	if got := atomic.LoadInt32(&refreshCalls); got != 1 {
		t.Errorf("refresh calls=%d want 1", got)
	}
	if a.AccessToken != "at-new" || a.RefreshToken != "rt-new" {
		t.Errorf("tokens not updated: at=%q rt=%q", a.AccessToken, a.RefreshToken)
	}
}

func TestDoJSONAuthReturnsSessionDeadWhenRefreshRevoked(t *testing.T) {
	var bizCalls int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/v2/plugin/auth/token/refresh") {
			return jsonResp(401, `{"code":12153,"msg":"12153:refresh token failed:idsvc token: invalid_grant: refresh token revoked (http 401)"}`), nil
		}
		atomic.AddInt32(&bizCalls, 1)
		return jsonResp(401, `<html>401 Authorization Required</html>`), nil
	})
	a := &auth.Auth{UID: "u1", AccessToken: "at-old", RefreshToken: "rt-old", ExpiresAt: 9999999999}
	req, _ := http.NewRequest(http.MethodGet, "https://billing.example/v2/billing/meter/get-user-resource", nil)
	req.Header.Set("Authorization", "Bearer "+a.AccessTokenValue())
	_, err := c.doJSONAuth(a, req)
	var ue *Error
	if !errors.As(err, &ue) || ue.Kind != ErrSessionDead {
		t.Fatalf("err=%v want ErrSessionDead", err)
	}
	if !IsTerminalSessionDead(err) {
		t.Errorf("invalid_grant refresh failure should be terminal")
	}
	if got := atomic.LoadInt32(&bizCalls); got != 1 {
		t.Errorf("business calls=%d want 1 (no retry after refresh failure)", got)
	}
}

func TestChatStreamRefreshesOn401AndRetries(t *testing.T) {
	var chatCalls, refreshCalls int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/v2/plugin/auth/token/refresh") {
			atomic.AddInt32(&refreshCalls, 1)
			return jsonResp(200, `{"code":0,"data":{"accessToken":"at-new","refreshToken":"rt-new","expiresIn":3600}}`), nil
		}
		atomic.AddInt32(&chatCalls, 1)
		if r.Header.Get("Authorization") == "Bearer at-old" {
			return jsonResp(401, `<html><head><title>401 Authorization Required</title></head><body><center><h1>401 Authorization Required</h1></center></body></html>`), nil
		}
		if r.Header.Get("Authorization") != "Bearer at-new" {
			return nil, errors.New("retry used wrong token: " + r.Header.Get("Authorization"))
		}
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(strings.NewReader("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")),
		}, nil
	})
	a := &auth.Auth{UID: "u1", AccessToken: "at-old", RefreshToken: "rt-old", ExpiresAt: 9999999999}
	body := []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"stream":true}`)
	rc, status, _, err := c.ChatStreamContext(context.Background(), a, body, "", ChatMeta{})
	if err != nil {
		t.Fatalf("ChatStreamContext: %v", err)
	}
	defer rc.Close()
	raw, _ := io.ReadAll(rc)
	if status != 200 || !strings.Contains(string(raw), `"content":"ok"`) {
		t.Errorf("status=%d body=%s", status, raw)
	}
	if got := atomic.LoadInt32(&chatCalls); got != 2 {
		t.Errorf("chat calls=%d want 2 (401 + retry)", got)
	}
	if got := atomic.LoadInt32(&refreshCalls); got != 1 {
		t.Errorf("refresh calls=%d want 1", got)
	}
	if a.AccessToken != "at-new" || a.RefreshToken != "rt-new" {
		t.Errorf("tokens not updated: at=%q rt=%q", a.AccessToken, a.RefreshToken)
	}
}

func TestChatStreamReturnsSessionDeadWhenRefreshRevoked(t *testing.T) {
	var chatCalls int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/v2/plugin/auth/token/refresh") {
			return jsonResp(401, `{"code":12153,"msg":"12153:refresh token failed:idsvc token: invalid_grant: refresh token revoked (http 401)"}`), nil
		}
		atomic.AddInt32(&chatCalls, 1)
		return jsonResp(401, `<html>401 Authorization Required</html>`), nil
	})
	a := &auth.Auth{UID: "u1", AccessToken: "at-old", RefreshToken: "rt-old", ExpiresAt: 9999999999}
	body := []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"stream":true}`)
	_, _, _, err := c.ChatStreamContext(context.Background(), a, body, "", ChatMeta{})
	var ue *Error
	if !errors.As(err, &ue) || ue.Kind != ErrSessionDead {
		t.Fatalf("err=%v want ErrSessionDead", err)
	}
	if got := atomic.LoadInt32(&chatCalls); got != 1 {
		t.Errorf("chat calls=%d want 1 (no retry after refresh failure)", got)
	}
}

func TestSearchRefreshesOn401AndRetries(t *testing.T) {
	var searchCalls, refreshCalls int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, "/v2/plugin/auth/token/refresh") {
			atomic.AddInt32(&refreshCalls, 1)
			return jsonResp(200, `{"code":0,"data":{"accessToken":"at-new","refreshToken":"rt-new","expiresIn":3600}}`), nil
		}
		atomic.AddInt32(&searchCalls, 1)
		if r.Header.Get("Authorization") == "Bearer at-old" {
			return jsonResp(401, `<html>401 Authorization Required</html>`), nil
		}
		if r.Header.Get("Authorization") != "Bearer at-new" {
			return nil, errors.New("retry used wrong token: " + r.Header.Get("Authorization"))
		}
		return jsonResp(200, `{"query":"xy","results":[],"total_results":0}`), nil
	})
	a := &auth.Auth{UID: "u1", AccessToken: "at-old", RefreshToken: "rt-old", ExpiresAt: 9999999999}
	out, err := c.Search(context.Background(), a, "xy", 5, ChatMeta{})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if out == nil {
		t.Fatal("nil outcome")
	}
	if got := atomic.LoadInt32(&searchCalls); got != 2 {
		t.Errorf("search calls=%d want 2 (401 + retry)", got)
	}
	if got := atomic.LoadInt32(&refreshCalls); got != 1 {
		t.Errorf("refresh calls=%d want 1", got)
	}
	if a.AccessToken != "at-new" || a.RefreshToken != "rt-new" {
		t.Errorf("tokens not updated: at=%q rt=%q", a.AccessToken, a.RefreshToken)
	}
}
