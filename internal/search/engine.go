package search

import (
	"context"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/store"
)

const (
	AlgoBM25F    = "bm25f"
	AlgoBM25Pure = "bm25_pure"
	AlgoRecent   = "recent"
)

type AlgorithmInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Ranker is the extension point for search experiments.
// Contributors can implement and register custom ranking formulas in Engine.
type Ranker interface {
	Info() AlgorithmInfo
	Rank(query string, terms []string, docs []model.SearchDocument, stats model.CorpusStats, now time.Time) []model.SearchResult
}

type Engine struct {
	store   store.Store
	rankers map[string]Ranker
	order   []string
}

func NewEngine(st store.Store) *Engine {
	e := &Engine{
		store:   st,
		rankers: make(map[string]Ranker),
	}
	e.Register(NewBM25FRanker(true))
	e.Register(NewBM25FRanker(false))
	e.Register(NewRecentRanker())
	return e
}

func (e *Engine) Register(r Ranker) {
	info := r.Info()
	if _, exists := e.rankers[info.ID]; !exists {
		e.order = append(e.order, info.ID)
	}
	e.rankers[info.ID] = r
}

func (e *Engine) Algorithms() []AlgorithmInfo {
	infos := make([]AlgorithmInfo, 0, len(e.order))
	for _, id := range e.order {
		infos = append(infos, e.rankers[id].Info())
	}
	return infos
}

func (e *Engine) Search(ctx context.Context, rawQuery, categorySlug, algorithm string, limit int) ([]model.SearchResult, model.CorpusStats, string, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	ranker, ok := e.rankers[algorithm]
	if !ok {
		algorithm = AlgoBM25F
		ranker = e.rankers[AlgoBM25F]
	}

	trimmed := strings.TrimSpace(rawQuery)
	if trimmed == "" {
		return nil, model.CorpusStats{}, algorithm, nil
	}

	terms := ExtractQueryTerms(trimmed)
	docs, stats, err := e.store.SearchCandidates(ctx, trimmed, terms, categorySlug, 250)
	if err != nil {
		return nil, stats, algorithm, err
	}

	results := ranker.Rank(trimmed, terms, docs, stats, time.Now())
	if len(results) > limit {
		results = results[:limit]
	}
	return results, stats, algorithm, nil
}

// BM25FRanker implements multi-field BM25F scoring with optional engagement & time-decay boosts.
type BM25FRanker struct {
	hybrid bool
}

func NewBM25FRanker(hybrid bool) *BM25FRanker {
	return &BM25FRanker{hybrid: hybrid}
}

func (r *BM25FRanker) Info() AlgorithmInfo {
	if r.hybrid {
		return AlgorithmInfo{
			ID:          AlgoBM25F,
			Name:        "BM25F 混合精排（推荐）",
			Description: "多字段 BM25（标题 3.2x / 标签 2.4x / 正文 1.0x / 评论 0.65x）+ 精确短语加分 + 热度与时间衰减",
		}
	}
	return AlgorithmInfo{
		ID:          AlgoBM25Pure,
		Name:        "纯 BM25F 文本相关性",
		Description: "仅依据多字段词频、逆文档频率和短语匹配打分，不叠加互动热度与时效衰减（适合相关性 A/B 对比）",
	}
}

type tokenizedDoc struct {
	doc          model.SearchDocument
	titleFreq    map[string]int
	tagsFreq     map[string]int
	bodyFreq     map[string]int
	commentsFreq map[string]int
	titleLen     int
	tagsLen      int
	bodyLen      int
	commentsLen  int
}

func (r *BM25FRanker) Rank(query string, terms []string, docs []model.SearchDocument, stats model.CorpusStats, now time.Time) []model.SearchResult {
	if len(docs) == 0 {
		return nil
	}

	tdocs := make([]tokenizedDoc, len(docs))
	docFreq := make(map[string]int, len(terms))

	var sumTitleLen, sumTagsLen, sumBodyLen, sumCommentsLen float64
	for i, d := range docs {
		titleToks := Tokenize(d.Post.Title)
		tagsText := strings.Join(d.Post.Tags, " ") + " " + d.Post.CategoryName + " " + d.Post.CategorySlug
		tagsToks := Tokenize(tagsText)
		bodyToks := Tokenize(d.Post.Body)
		commentToks := Tokenize(d.CommentsText)

		td := tokenizedDoc{
			doc:          d,
			titleFreq:    termFreq(titleToks),
			tagsFreq:     termFreq(tagsToks),
			bodyFreq:     termFreq(bodyToks),
			commentsFreq: termFreq(commentToks),
			titleLen:     maxInt(len(titleToks), 1),
			tagsLen:      maxInt(len(tagsToks), 1),
			bodyLen:      maxInt(len(bodyToks), 1),
			commentsLen:  maxInt(len(commentToks), 1),
		}
		tdocs[i] = td

		sumTitleLen += float64(td.titleLen)
		sumTagsLen += float64(td.tagsLen)
		sumBodyLen += float64(td.bodyLen)
		sumCommentsLen += float64(td.commentsLen)

		for _, t := range terms {
			if td.titleFreq[t] > 0 || td.tagsFreq[t] > 0 || td.bodyFreq[t] > 0 || td.commentsFreq[t] > 0 {
				docFreq[t]++
			}
		}
	}

	nDocs := float64(maxInt(stats.TotalDocs, len(docs)))
	avgTitle := math.Max(sumTitleLen/float64(len(docs)), 4)
	avgTags := math.Max(sumTagsLen/float64(len(docs)), 2)
	avgBody := math.Max(sumBodyLen/float64(len(docs)), 20)
	avgComments := math.Max(sumCommentsLen/float64(len(docs)), 10)

	const (
		k1            = 1.2
		bTitle        = 0.6
		bTags         = 0.5
		bBody         = 0.75
		bComments     = 0.75
		wTitle        = 3.2
		wTags         = 2.4
		wBody         = 1.0
		wComments     = 0.65
		freshHalfLife = 14.0 * 24.0 // 14 days in hours
	)

	queryLower := strings.ToLower(strings.TrimSpace(query))
	results := make([]model.SearchResult, 0, len(tdocs))

	for _, td := range tdocs {
		var titleScore, tagsScore, bodyScore, commentScore float64
		matched := make([]string, 0, len(terms))

		for _, t := range terms {
			df := float64(docFreq[t])
			idf := math.Log(1.0 + (nDocs-df+0.5)/(df+0.5))

			tfTitle := float64(td.titleFreq[t])
			tfTags := float64(td.tagsFreq[t])
			tfBody := float64(td.bodyFreq[t])
			tfComments := float64(td.commentsFreq[t])

			if tfTitle+tfTags+tfBody+tfComments == 0 {
				continue
			}
			matched = append(matched, t)

			if tfTitle > 0 {
				titleScore += wTitle * idf * bm25TF(tfTitle, float64(td.titleLen), avgTitle, k1, bTitle)
			}
			if tfTags > 0 {
				tagsScore += wTags * idf * bm25TF(tfTags, float64(td.tagsLen), avgTags, k1, bTags)
			}
			if tfBody > 0 {
				bodyScore += wBody * idf * bm25TF(tfBody, float64(td.bodyLen), avgBody, k1, bBody)
			}
			if tfComments > 0 {
				commentScore += wComments * idf * bm25TF(tfComments, float64(td.commentsLen), avgComments, k1, bComments)
			}
		}

		bm25Total := titleScore + tagsScore + bodyScore + commentScore

		var phraseBoost float64
		if len(queryLower) >= 2 {
			if strings.Contains(strings.ToLower(td.doc.Post.Title), queryLower) {
				phraseBoost += 2.2
			} else if strings.Contains(strings.ToLower(td.doc.Post.Body), queryLower) {
				phraseBoost += 0.9
			} else if strings.Contains(strings.ToLower(td.doc.CommentsText), queryLower) {
				phraseBoost += 0.45
			}
		}

		if bm25Total == 0 && phraseBoost == 0 {
			continue
		}

		var engagementBoost, freshnessBoost float64
		if r.hybrid {
			engagement := float64(td.doc.Post.LikeCount*2 + td.doc.Post.CommentCount)
			engagementBoost = 0.45 * math.Log1p(engagement)

			ageHours := math.Max(now.Sub(td.doc.Post.LastActivityAt).Hours(), 0)
			freshnessBoost = 0.85 * math.Exp(-math.Ln2*ageHours/freshHalfLife)
		}

		finalScore := bm25Total + phraseBoost + engagementBoost + freshnessBoost
		snippetHTML, plain := BuildSnippet(td.doc.Post.Body, td.doc.CommentsText, terms, query, 190)

		results = append(results, model.SearchResult{
			Post:      td.doc.Post,
			Snippet:   snippetHTML,
			PlainText: plain,
			Breakdown: model.ScoreBreakdown{
				Algorithm:       r.Info().ID,
				BM25Score:       round2(bm25Total),
				TitleScore:      round2(titleScore),
				TagsScore:       round2(tagsScore),
				BodyScore:       round2(bodyScore),
				CommentScore:    round2(commentScore),
				PhraseBoost:     round2(phraseBoost),
				EngagementBoost: round2(engagementBoost),
				FreshnessBoost:  round2(freshnessBoost),
				FinalScore:      round2(finalScore),
				MatchedTerms:    matched,
			},
		})
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].Breakdown.FinalScore != results[j].Breakdown.FinalScore {
			return results[i].Breakdown.FinalScore > results[j].Breakdown.FinalScore
		}
		return results[i].Post.LastActivityAt.After(results[j].Post.LastActivityAt)
	})
	return results
}

// RecentRanker prioritizes recently active matched posts while still surfacing matched terms.
type RecentRanker struct{}

func NewRecentRanker() *RecentRanker { return &RecentRanker{} }

func (r *RecentRanker) Info() AlgorithmInfo {
	return AlgorithmInfo{
		ID:          AlgoRecent,
		Name:        "最新活跃优先",
		Description: "过滤命中候选后按最近活跃时间倒序排列，适合追踪最新讨论",
	}
}

func (r *RecentRanker) Rank(query string, terms []string, docs []model.SearchDocument, _ model.CorpusStats, now time.Time) []model.SearchResult {
	results := make([]model.SearchResult, 0, len(docs))
	for _, d := range docs {
		allToks := termFreq(Tokenize(d.Post.Title + " " + strings.Join(d.Post.Tags, " ") + " " + d.Post.Body + " " + d.CommentsText))
		matched := make([]string, 0, len(terms))
		for _, t := range terms {
			if allToks[t] > 0 {
				matched = append(matched, t)
			}
		}
		ageHours := math.Max(now.Sub(d.Post.LastActivityAt).Hours(), 0)
		freshness := round2(10.0 * math.Exp(-math.Ln2*ageHours/(7.0*24.0)))
		snippetHTML, plain := BuildSnippet(d.Post.Body, d.CommentsText, terms, query, 190)

		results = append(results, model.SearchResult{
			Post:      d.Post,
			Snippet:   snippetHTML,
			PlainText: plain,
			Breakdown: model.ScoreBreakdown{
				Algorithm:      AlgoRecent,
				FreshnessBoost: freshness,
				FinalScore:     freshness,
				MatchedTerms:   matched,
			},
		})
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].Post.LastActivityAt.After(results[j].Post.LastActivityAt)
	})
	return results
}

func bm25TF(tf, docLen, avgDocLen, k1, b float64) float64 {
	return (tf * (k1 + 1.0)) / (tf + k1*(1.0-b+b*(docLen/avgDocLen)))
}

func termFreq(tokens []string) map[string]int {
	m := make(map[string]int, len(tokens))
	for _, t := range tokens {
		m[t]++
	}
	return m
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
