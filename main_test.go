package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/LC-crypto-max/agora/internal/plugin"
	"github.com/LC-crypto-max/agora/internal/search"
	"github.com/LC-crypto-max/agora/internal/store"
	"github.com/LC-crypto-max/agora/internal/web"
)

func TestEndToEndPostgresForum(t *testing.T) {
	dsn := testDatabase(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	st, err := store.NewPostgresStore(ctx, dsn)
	if err != nil {
		t.Fatalf("连接 PostgreSQL 失败: %v", err)
	}
	defer st.Close()

	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	if err := st.Seed(ctx); err != nil {
		t.Fatalf("种子数据失败: %v", err)
	}

	audit := plugin.NewActivityAuditPlugin(50)
	reg := plugin.NewRegistry(plugin.NewRateLimiterPlugin(200, time.Minute), audit)
	eng := search.NewEngine(st)
	srvHandler, err := web.NewServer(st, eng, reg, audit)
	if err != nil {
		t.Fatalf("初始化 Web 服务失败: %v", err)
	}

	ts := httptest.NewServer(srvHandler)
	defer ts.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	// 1. Health check
	resp, err := client.Get(ts.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz failed: %v", err)
	}
	var health map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&health)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || health["status"] != "ok" {
		t.Fatalf("unexpected healthz response: status=%d body=%+v", resp.StatusCode, health)
	}

	// 2. Register a fresh test user
	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1000000)
	username := "e2e_" + suffix
	email := username + "@Agora.test"
	form := url.Values{
		"username":         {username},
		"email":            {email},
		"display_name":     {"测试用户 " + suffix},
		"password":         {"TestPass123!"},
		"confirm_password": {"TestPass123!"},
	}
	resp, err = client.PostForm(ts.URL+"/register", form)
	if err != nil {
		t.Fatalf("POST /register failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 redirect after register, got %d", resp.StatusCode)
	}

	// 3. Access /account (must be authenticated)
	resp, err = client.Get(ts.URL + "/account")
	if err != nil {
		t.Fatalf("GET /account failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on /account after registration, got %d", resp.StatusCode)
	}

	// 4. Create a post with unique searchable phrase
	cats, err := st.ListCategories(ctx)
	if err != nil || len(cats) == 0 {
		t.Fatalf("ListCategories failed: %v", err)
	}
	uniqueKeyword := "向量混合检索" + suffix
	postForm := url.Values{
		"category_id": {fmt.Sprintf("%d", cats[0].ID)},
		"title":       {"端到端测试：" + uniqueKeyword},
		"tags":        {"go, e2e, postgresql, test" + suffix},
		"body":        {"这是一篇端到端集成测试帖子，用于验证 PostgreSQL 写入、BM25F 搜索和评论计数一致性。"},
	}
	resp, err = client.PostForm(ts.URL+"/posts", postForm)
	if err != nil {
		t.Fatalf("POST /posts failed: %v", err)
	}
	loc := resp.Header.Get("Location")
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || !strings.HasPrefix(loc, "/posts/") {
		t.Fatalf("expected redirect to /posts/{id}, got status=%d loc=%q", resp.StatusCode, loc)
	}
	postPath := strings.Split(loc, "?")[0]
	defer func() { // Clean up even if a later assertion fails.
		resp, err := client.PostForm(ts.URL+postPath+"/delete", url.Values{})
		if err != nil {
			t.Error(err)
			return
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther {
			t.Errorf("delete post: %d", resp.StatusCode)
		}
	}()

	get := func(path string) string {
		t.Helper()
		res, err := client.Get(ts.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("GET %s: status %d, err %v", path, res.StatusCode, err)
		}
		return string(body)
	}
	filter := "?sort=hot&category=" + cats[0].Slug + "&tag=test" + suffix
	checkUnanswered := func(want int) {
		t.Helper()
		query := filter + "&unanswered=1"
		var result struct {
			Total int
			Posts []struct{ Title string }
		}
		if err := json.Unmarshal([]byte(get("/api/v1/posts"+query)), &result); err != nil {
			t.Fatal(err)
		}
		if result.Total != want || len(result.Posts) != want ||
			(want == 1 && !strings.Contains(result.Posts[0].Title, uniqueKeyword)) {
			t.Errorf("unanswered API: got %+v, want %d", result, want)
		}
		if strings.Contains(get("/"+query), uniqueKeyword) != (want == 1) {
			t.Errorf("unanswered home: expected %d matches", want)
		}
	}
	checkUnanswered(1)

	// 5. Like post & add comment
	resp, err = client.PostForm(ts.URL+postPath+"/like", url.Values{})
	if err != nil {
		t.Fatalf("POST like failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("expected 303 after like, got %d", resp.StatusCode)
	}

	reply := func() string {
		t.Helper()
		res, err := client.PostForm(ts.URL+postPath+"/comments", url.Values{"body": {"集成测试回复：验证评论与活跃度更新。"}})
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		id, ok := strings.CutPrefix(res.Header.Get("Location"), postPath+"#comment-")
		if res.StatusCode != http.StatusSeeOther || !ok {
			t.Fatal("missing comment redirect")
		}
		return id
	}
	first, last := reply(), reply()
	checkUnanswered(0)
	for _, id := range []string{last, first} {
		if !strings.Contains(get("/"+filter), `href="`+postPath+`#comment-`+id+`"`) {
			t.Errorf("missing latest reply link to comment %s", id)
		}
		res, err := client.PostForm(ts.URL+"/comments/"+id+"/delete", nil)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusSeeOther {
			t.Fatalf("delete comment: %d", res.StatusCode)
		}
	}
	checkUnanswered(1)
	var listing struct {
		Posts []struct {
			Created time.Time `json:"created_at"`
			Active  time.Time `json:"last_activity_at"`
		}
	}
	if err := json.Unmarshal([]byte(get("/api/v1/posts"+filter)), &listing); err != nil ||
		len(listing.Posts) != 1 || !listing.Posts[0].Active.Equal(listing.Posts[0].Created) {
		t.Errorf("activity should revert to creation after last deletion: %+v, %v", listing, err)
	}

	// 6. Search API must find the newly created post with BM25F score breakdown
	resp, err = client.Get(ts.URL + "/api/v1/search?algo=bm25f&q=" + url.QueryEscape(uniqueKeyword))
	if err != nil {
		t.Fatalf("GET /api/v1/search failed: %v", err)
	}
	var searchResp struct {
		Count   int `json:"count"`
		Results []struct {
			Post struct {
				Title string `json:"title"`
			} `json:"post"`
			Breakdown struct {
				FinalScore float64 `json:"final_score"`
			} `json:"breakdown"`
		} `json:"results"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&searchResp)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || searchResp.Count < 1 {
		t.Fatalf("expected search hit for %q, got status=%d count=%d", uniqueKeyword, resp.StatusCode, searchResp.Count)
	}
	if !strings.Contains(searchResp.Results[0].Post.Title, uniqueKeyword) || searchResp.Results[0].Breakdown.FinalScore <= 0 {
		t.Fatalf("unexpected top search result: %+v", searchResp.Results[0])
	}

	// The event stream is public. Keep diagnostics without the searcher's query or identity.
	get("/search?q=" + url.QueryEscape(uniqueKeyword))
	var stream struct{ Events []plugin.Event }
	if err := json.Unmarshal([]byte(get("/api/v1/plugins")), &stream); err != nil {
		t.Fatal(err)
	}
	if len(stream.Events) == 0 {
		t.Fatal("missing events")
	}
	event := stream.Events[0]
	public, _ := json.Marshal(event)
	if event.Type != "search.executed" || event.Meta["algorithm"] != "bm25f" ||
		strings.Contains(string(public), username) || strings.Contains(string(public), uniqueKeyword) {
		t.Errorf("unexpected public search event: %+v", event)
	}
}
