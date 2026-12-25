package store

import (
	"context"
	"fmt"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/model"
)

var defaultCategories = []struct {
	slug, name, desc string
	order            int
}{
	{"general", "综合讨论", "开源社区日常交流、想法碰撞与新人报道", 1},
	{"engineering", "Go 与后端工程", "Go 并发、PostgreSQL 索引调优、架构演进实践", 2},
	{"search-lab", "搜索算法试验场", "BM25、中英文分词、pg_trgm 召回与排序算法对比实验", 3},
	{"showcase", "作品与插件展示", "分享你为 Agora 编写的新插件、前端皮肤或小工具", 4},
	{"feedback", "提案与 RFC", "讨论社区路线图、接口契约变更与新特性提案", 5},
}

func (s *PostgresStore) Seed(ctx context.Context) error {
	if err := s.Prepare(ctx, false); err != nil {
		return err
	}
	catIDs := make(map[string]int64, len(defaultCategories))
	for _, c := range defaultCategories {
		cat, err := s.GetCategoryBySlug(ctx, c.slug)
		if err != nil {
			return err
		}
		catIDs[c.slug] = cat.ID
	}

	// Only seed demo users & posts when the forum has no posts yet.
	var postCount int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM posts`).Scan(&postCount); err != nil {
		return err
	}
	if postCount > 0 {
		return nil
	}

	adminHash, err := auth.HashPassword("Admin1234!")
	if err != nil {
		return err
	}
	memberHash, err := auth.HashPassword("Member1234!")
	if err != nil {
		return err
	}

	seedUsers := []model.User{
		{Username: "admin", Email: "admin@Agora.local", DisplayName: "社区管理员", Bio: "维护 Agora 开源试验场与核心接口契约。", Role: model.RoleAdmin, PasswordHash: adminHash},
		{Username: "linus_gopher", Email: "gopher@Agora.local", DisplayName: "小林 Gopher", Bio: "专注 Go 标准库、PostgreSQL 查询计划与高性能后端。", Role: model.RoleMember, PasswordHash: memberHash},
		{Username: "search_hacker", Email: "search@Agora.local", DisplayName: "检索研究员", Bio: "热衷于 BM25F、中文分词和排序特征工程。", Role: model.RoleMember, PasswordHash: memberHash},
	}

	userIDs := make(map[string]int64, len(seedUsers))
	for i := range seedUsers {
		u := seedUsers[i]
		var id int64
		err := s.pool.QueryRow(ctx, `
			INSERT INTO users (username, email, display_name, bio, role, password_hash)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (username) DO UPDATE SET display_name = EXCLUDED.display_name
			RETURNING id
		`, u.Username, u.Email, u.DisplayName, u.Bio, u.Role, u.PasswordHash).Scan(&id)
		if err != nil {
			return fmt.Errorf("seed user %s: %w", u.Username, err)
		}
		userIDs[u.Username] = id
	}

	seedPosts := []struct {
		category string
		author   string
		title    string
		body     string
		tags     []string
		pinned   bool
		comments []struct {
			author string
			body   string
		}
	}{
		{
			category: "general",
			author:   "admin",
			title:    "欢迎来到 Agora：面向开发者的 Go + PostgreSQL 开源试验场",
			body:     "Agora 是一个轻量、无黑盒的 Go 开源论坛试验场。你可以直接在这里测试账号权限、PostgreSQL 索引策略、BM25 搜索算法以及自定义插件钩子。\n\n建议先试试顶部搜索框，切换不同排序算法（BM25F 混合精排 vs 纯 BM25 vs 时间优先），展开每条结果的「评分拆解」看看标题权重、短语命中和时效衰减是如何共同决定排名的。",
			tags:     []string{"welcome", "Agora", "playground", "go"},
			pinned:   true,
			comments: []struct{ author, body string }{
				{"linus_gopher", "单二进制直接跑起来的感觉太爽了，准备周末来试着接一个 Redis 缓存插件！"},
				{"search_hacker", "可以在搜索页直接看到 BM25 和短语加分拆解，做排序实验非常直观。"},
			},
		},
		{
			category: "search-lab",
			author:   "search_hacker",
			title:    "PostgreSQL + Go 混合搜索实践：为什么选择 pg_trgm 召回 + BM25F 精排？",
			body:     "在单机 PostgreSQL 场景下做中英文混合检索，纯 tsvector 的默认 simple 配置对中文不会自动切词，而直接全表扫描又会在数据量上涨后变慢。\n\n我们的试验场采用了两阶段架构：\n1. 数据库层用 tsvector + pg_trgm GIN 索引（或自动降级 ILIKE）快速召回候选帖子和评论；\n2. Go 层用中英文混合分词器（英文词元 + 中文二元 bigram）计算 BM25F 多字段得分，标题权重 3.2、标签权重 2.4、正文 1.0、评论 0.65，再叠加精确短语加分与热度/时间衰减。\n\n欢迎大家在 internal/search 里实现自己的 Ranker 接口来做 A/B 对比！",
			tags:     []string{"bm25", "search", "postgresql", "pg_trgm"},
			comments: []struct{ author, body string }{
				{"admin", "后续还可以加一个词频同义词表扩展，比如搜索 pg 自动命中 postgresql。"},
				{"linus_gopher", "测试了一下搜索「全文」和「postgresql 索引」，标题命中排在最前面，高亮片段也很准确。"},
			},
		},
		{
			category: "engineering",
			author:   "linus_gopher",
			title:    "PostgreSQL 19 本地开发调优笔记：GIN 索引、连接池与事务计数一致性",
			body:     "很多论坛在点赞数和评论数上容易出现并发更新漂移。在 Agora 里，我们把评论插入与 posts.comment_count / last_activity_at 更新放在同一个 PostgreSQL 事务中，点赞表使用 (post_id, user_id) 联合主键保证幂等防重复点赞。\n\n在连接层使用 pgxpool，配合合理的最大连接数和 GIN 索引，即便在没有 Docker 的 Windows 本机 PostgreSQL 19 环境下，也能轻松扛住高并发读写压测。",
			tags:     []string{"postgresql", "pgx", "transaction", "performance"},
			comments: []struct{ author, body string }{
				{"search_hacker", "联合主键防重赞比先查再插安全多了，彻底消除并发竞态。"},
			},
		},
		{
			category: "showcase",
			author:   "linus_gopher",
			title:    "如何给 Agora 写一个新插件？以滑动窗口限流与事件审计为例",
			body:     "试验场内置了 internal/plugin 注册表，任何插件只需实现 Name()、Description()、OnEvent() 和可选 Middleware() 即可挂入主流程。\n\n目前仓库自带两个参考插件：\n- rate-limiter：保护登录、注册、发帖、回帖接口免受刷屏；\n- activity-audit：监听注册、发帖、评论、点赞与搜索事件，在 /playground 页面实时可视化呈现。\n\n你可以尝试新增敏感词过滤、Webhook 通知或 Markdown 渲染增强插件。",
			tags:     []string{"plugin", "middleware", "architecture", "go"},
			comments: []struct{ author, body string }{
				{"admin", "欢迎提 PR，后续我们可以把 /playground 做成插件开关控制台！"},
			},
		},
		{
			category: "feedback",
			author:   "admin",
			title:    "RFC-001：下一步最想在试验场里加入什么实验模块？",
			body:     "目前已经落地了账号管理、Session 认证、版块发帖回帖点赞、混合搜索算法与插件事件流。接下来大家更想一起尝试哪个方向？\n\n候选列表：\n1. 向量检索（pgvector）与 BM25 的 RRF 融合排序；\n2. SSE / WebSocket 实时新回复推送；\n3. 站内 @ 提及通知与未读消息红点；\n4. Markdown 安全渲染与代码块语法高亮。\n\n直接在下方回帖投票或补充你的想法！",
			tags:     []string{"rfc", "roadmap", "pgvector", "websocket"},
			comments: []struct{ author, body string }{
				{"search_hacker", "投 1 一票！把 BM25F 和向量检索用 RRF 融合起来，对比打分拆解会非常有意思。"},
			},
		},
	}

	for _, sp := range seedPosts {
		p := &model.Post{
			CategoryID: catIDs[sp.category],
			AuthorID:   userIDs[sp.author],
			Title:      sp.title,
			Body:       sp.body,
			Tags:       sp.tags,
			IsPinned:   sp.pinned,
		}
		if err := s.CreatePost(ctx, p); err != nil {
			return fmt.Errorf("seed post %q: %w", sp.title, err)
		}
		for _, sc := range sp.comments {
			cm := &model.Comment{
				PostID:   p.ID,
				AuthorID: userIDs[sc.author],
				Body:     sc.body,
			}
			if err := s.CreateComment(ctx, cm); err != nil {
				return fmt.Errorf("seed comment on %q: %w", sp.title, err)
			}
		}
		// Add initial demo likes so "hot" sort and engagement boost have meaningful data.
		_, _, _ = s.TogglePostLike(ctx, p.ID, userIDs["admin"])
		if sp.pinned || sp.category == "search-lab" {
			_, _, _ = s.TogglePostLike(ctx, p.ID, userIDs["linus_gopher"])
		}
	}
	return nil
}
