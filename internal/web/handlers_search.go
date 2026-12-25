package web

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/search"
)

type searchViewData struct {
	Query      string
	Category   string
	Algorithm  string
	Categories []model.Category
	Algorithms []search.AlgorithmInfo
	Results    []model.SearchResult
	Stats      model.CorpusStats
	ElapsedMS  float64
	MaxScore   float64
	Tokens     []string
}

func (s *Server) handleSearchPage(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	algo := strings.TrimSpace(r.URL.Query().Get("algo"))

	categories, _ := s.store.ListCategories(r.Context())
	start := time.Now()
	results, stats, activeAlgo, err := s.search.Search(r.Context(), q, category, algo, 30)
	if err != nil {
		http.Error(w, "搜索执行失败", http.StatusInternalServerError)
		return
	}
	elapsedMS := float64(time.Since(start).Microseconds()) / 1000.0

	var maxScore float64
	for _, res := range results {
		if res.Breakdown.FinalScore > maxScore {
			maxScore = res.Breakdown.FinalScore
		}
	}

	if q != "" {
		// Keep search terms and identities out of plugin events.
		s.emit(r.Context(), "search.executed", "匿名",
			fmt.Sprintf("搜索（算法 %s，命中 %d 条，耗时 %.2fms）", activeAlgo, len(results), elapsedMS),
			map[string]string{"algorithm": activeAlgo, "hits": strconv.Itoa(len(results))})
	}

	title := "搜索试验场 · Agora"
	if q != "" {
		title = fmt.Sprintf("搜索：%s · Agora", q)
	}

	s.render(w, r, "search.html", http.StatusOK, PageData{
		Title: title,
		Nav:   "search",
		Query: q,
		Data: searchViewData{
			Query:      q,
			Category:   category,
			Algorithm:  activeAlgo,
			Categories: categories,
			Algorithms: s.search.Algorithms(),
			Results:    results,
			Stats:      stats,
			ElapsedMS:  elapsedMS,
			MaxScore:   maxScore,
			Tokens:     search.ExtractQueryTerms(q),
		},
	})
}

func (s *Server) handleAPISearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	algo := strings.TrimSpace(r.URL.Query().Get("algo"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 50 {
		limit = 20
	}

	start := time.Now()
	results, stats, activeAlgo, err := s.search.Search(r.Context(), q, category, algo, limit)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "搜索执行失败"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"query":           q,
		"algorithm":       activeAlgo,
		"tokens":          search.ExtractQueryTerms(q),
		"pg_trgm_enabled": stats.PgTrgmEnabled,
		"total_corpus":    stats.TotalDocs,
		"elapsed_ms":      float64(time.Since(start).Microseconds()) / 1000.0,
		"count":           len(results),
		"results":         results,
	})
}
