package oauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGitHubQQWeChatProviders(t *testing.T) {
	// 1. Mock GitHub OAuth & API
	ghMux := http.NewServeMux()
	ghMux.HandleFunc("/login/oauth/access_token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"gho_secret"}`))
	})
	ghMux.HandleFunc("/user", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":4242,"login":"octocat","name":"The Octocat","email":"","avatar_url":"https://avatars.example/1"}`))
	})
	ghMux.HandleFunc("/user/emails", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"email":"octo@example.com","primary":true,"verified":true}]`))
	})
	ghSrv := httptest.NewServer(ghMux)
	defer ghSrv.Close()

	gh := NewGitHubProvider("cid", "csec")
	gh.AuthBaseURL = ghSrv.URL
	gh.APIBaseURL = ghSrv.URL
	if !strings.Contains(gh.AuthURL("st123", "http://127.0.0.1:8080/auth/oauth/github/callback"), "client_id=cid") {
		t.Fatal("unexpected github auth url")
	}
	prof, err := gh.ExchangeAndFetchProfile(context.Background(), "code1", "http://127.0.0.1:8080/cb")
	if err != nil || prof.ProviderUserID != "4242" || prof.Email != "octo@example.com" || prof.DisplayName != "The Octocat" {
		t.Fatalf("unexpected github profile: %+v err=%v", prof, err)
	}

	// 2. Mock QQ Connect
	qqMux := http.NewServeMux()
	qqMux.HandleFunc("/oauth2.0/token", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"qq_tok"}`))
	})
	qqMux.HandleFunc("/oauth2.0/me", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"openid":"qq_open_1","unionid":"qq_union_9"}`))
	})
	qqMux.HandleFunc("/user/get_user_info", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ret":0,"nickname":"企鹅侠","figureurl_qq_2":"https://q.example/a.png"}`))
	})
	qqSrv := httptest.NewServer(qqMux)
	defer qqSrv.Close()

	qq := NewQQProvider("qid", "qkey")
	qq.BaseURL = qqSrv.URL
	qProf, err := qq.ExchangeAndFetchProfile(context.Background(), "qcode", "http://127.0.0.1:8080/cb")
	if err != nil || qProf.ProviderUserID != "qq_union_9" || qProf.DisplayName != "企鹅侠" {
		t.Fatalf("unexpected qq profile: %+v err=%v", qProf, err)
	}

	// 3. Mock WeChat Open Platform
	wxMux := http.NewServeMux()
	wxMux.HandleFunc("/sns/oauth2/access_token", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"wx_tok","openid":"wx_open_1","unionid":"wx_union_7"}`))
	})
	wxMux.HandleFunc("/sns/userinfo", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"nickname":"微信极客","headimgurl":"https://wx.example/h.png","unionid":"wx_union_7"}`))
	})
	wxSrv := httptest.NewServer(wxMux)
	defer wxSrv.Close()

	wx := NewWeChatProvider("wxid", "wxsec")
	wx.OpenBaseURL = wxSrv.URL
	wx.APIBaseURL = wxSrv.URL
	if !strings.Contains(wx.AuthURL("st", "https://forum.example.org/cb"), "snsapi_login") {
		t.Fatal("unexpected wechat auth url")
	}
	wProf, err := wx.ExchangeAndFetchProfile(context.Background(), "wcode", "")
	if err != nil || wProf.ProviderUserID != "wx_union_7" || wProf.DisplayName != "微信极客" {
		t.Fatalf("unexpected wechat profile: %+v err=%v", wProf, err)
	}
}
