package search

import (
	"strings"
	"testing"
	"time"

	"github.com/LC-crypto-max/agora/internal/model"
)

func TestBilingualTokenizer(t *testing.T) {
	terms := ExtractQueryTerms("PostgreSQL 全文搜索 pg_trgm")
	wantContains := []string{"postgresql", "全文", "文搜", "搜索", "pg_trgm"}
	gotSet := make(map[string]bool, len(terms))
	for _, term := range terms {
		gotSet[term] = true
	}
	for _, want := range wantContains {
		if !gotSet[want] {
			t.Fatalf("expected term %q in %v", want, terms)
		}
	}
}

func TestBM25FRankingPrefersTitleAndExactPhrase(t *testing.T) {
	now := time.Now()
	docs := []model.SearchDocument{
		{
			Post: model.Post{
				ID:             1,
				Title:          "随笔：我的周末计划",
				Body:           "今天顺便看了一眼 postgresql 的文档，感觉还不错。",
				CategoryName:   "综合讨论",
				LastActivityAt: now.Add(-1 * time.Hour),
			},
		},
		{
			Post: model.Post{
				ID:             2,
				Title:          "PostgreSQL 索引调优与全文搜索实战",
				Body:           "本文系统拆解 PostgreSQL 全文搜索、GIN 索引与 BM25 精排实践。",
				Tags:           []string{"postgresql", "search"},
				CategoryName:   "搜索算法试验场",
				LikeCount:      5,
				CommentCount:   3,
				LastActivityAt: now.Add(-24 * time.Hour),
			},
		},
	}

	ranker := NewBM25FRanker(true)
	query := "PostgreSQL 全文搜索"
	terms := ExtractQueryTerms(query)
	results := ranker.Rank(query, terms, docs, model.CorpusStats{TotalDocs: 20}, now)
	if len(results) < 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0].Post.ID != 2 {
		t.Fatalf("expected post 2 (title+phrase match) to rank first, got post %d", results[0].Post.ID)
	}
	if results[0].Breakdown.TitleScore <= 0 || results[0].Breakdown.PhraseBoost <= 0 {
		t.Fatalf("expected positive title and phrase scores, got %+v", results[0].Breakdown)
	}
}

func TestBuildSnippetEscapesHTMLAndHighlights(t *testing.T) {
	body := `测试 <script>alert("xss")</script> 中的 PostgreSQL 搜索高亮功能。`
	snippetHTML, _ := BuildSnippet(body, "", []string{"postgresql", "搜索"}, "PostgreSQL 搜索", 120)
	s := string(snippetHTML)
	if strings.Contains(s, "<script>") {
		t.Fatalf("snippet must escape raw HTML, got: %s", s)
	}
	if !strings.Contains(s, "<mark>PostgreSQL</mark>") {
		t.Fatalf("expected highlighted PostgreSQL mark, got: %s", s)
	}
}
