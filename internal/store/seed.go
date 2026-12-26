package store

import (
	"context"
	"fmt"
	"time"

	"github.com/LC-crypto-max/agora/internal/auth"
	"github.com/LC-crypto-max/agora/internal/model"
)

var defaultCategories = []struct {
	slug, name, desc string
	order            int
}{
	{"general", "综合讨论", "开源社区日常交流、想法碰撞与新人报道", 1},
	{"engineering", "Go 与后端工程", "Go 并发、PostgreSQL 索引调优、架构演进实践", 2},
	{"search-lab", "搜索与检索技术", "BM25、中英文分词、pg_trgm 召回与排序算法对比实验", 3},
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
		return s.seedSpatialGameplay(ctx)
	}

	adminHash, err := auth.HashPassword("Admin1234!")
	if err != nil {
		return err
	}
	memberHash, err := auth.HashPassword("Member1234!")
	if err != nil {
		return err
	}

	seedUsers := []struct {
		u          model.User
		xp         int
		streak     int
		trustLevel int
	}{
		{model.User{Username: "admin", Email: "admin@Agora.local", DisplayName: "社区管理员", Bio: "维护 Agora 论坛，解答社区使用问题。", Role: model.RoleAdmin, PasswordHash: adminHash}, 1850, 12, 3},
		{model.User{Username: "linus_gopher", Email: "gopher@Agora.local", DisplayName: "小林 Gopher", Bio: "专注 Go 标准库、PostgreSQL 查询计划与高性能后端。", Role: model.RoleMember, PasswordHash: memberHash}, 720, 6, 2},
		{model.User{Username: "search_hacker", Email: "search@Agora.local", DisplayName: "检索研究员", Bio: "热衷于 BM25F、中文分词和排序特征工程。", Role: model.RoleMember, PasswordHash: memberHash}, 380, 3, 2},
	}

	userIDs := make(map[string]int64, len(seedUsers))
	for _, su := range seedUsers {
		u := su.u
		encEmail, err := s.enc(u.Email)
		if err != nil {
			return fmt.Errorf("encrypt seed user %s email: %w", u.Username, err)
		}
		encBio, err := s.enc(u.Bio)
		if err != nil {
			return fmt.Errorf("encrypt seed user %s bio: %w", u.Username, err)
		}
		emailHash := s.emailBlindIndex(u.Email)
		var id int64
		err = s.pool.QueryRow(ctx, `
			INSERT INTO users (username, email, email_hash, display_name, bio, role, password_hash, xp, checkin_streak, trust_level)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
			ON CONFLICT (username) DO UPDATE SET display_name = EXCLUDED.display_name
			RETURNING id
		`, u.Username, encEmail, emailHash, u.DisplayName, encBio, u.Role, u.PasswordHash, su.xp, su.streak, su.trustLevel).Scan(&id)
		if err != nil {
			return fmt.Errorf("seed user %s: %w", u.Username, err)
		}
		userIDs[u.Username] = id
	}

	type seedSubReply struct {
		author  string
		replyTo string
		body    string
	}
	type seedComment struct {
		author   string
		body     string
		stance   string
		accepted bool
		subs     []seedSubReply
	}
	type seedPoll struct {
		question string
		options  []string
	}

	seedPosts := []struct {
		category string
		author   string
		postType string
		series   string
		proLabel string
		conLabel string
		bountyXP int
		title    string
		body     string
		tags     []string
		pinned   bool
		featured bool
		poll     *seedPoll
		comments []seedComment
	}{
		{
			category: "general",
			author:   "admin",
			postType: model.PostTypeDiscussion,
			title:    "欢迎来到全新升级的 Agora 社区：贴吧楼中楼 × 专栏博客 × 实时互动",
			body:     "欢迎加入 **Agora 社区**！新版 Agora 融合了国内贴吧的高频互动、Discourse/Flarum 的阅读体验与现代技术博客的沉浸式排版：\n\n- **贴吧级讨论**：支持 `#2楼` 盖楼、**两层楼中楼**、**只看楼主**、划词引用与每日签到升级；\n- **专栏博客引擎**：支持 GFM Markdown、自动目录大纲（TOC）、代码块一键复制与专栏连载；\n- **零刷新高频交互**：点赞、多维 Emoji 表态（👍 🔥 💡 🎉 👀）、收藏、投票与 SSE 实时推送。\n\n按 `?` 查看键盘快捷键，按 `t` 随时切换深色模式！",
			tags:     []string{"welcome", "agora", "community", "go"},
			pinned:   true,
			featured: true,
			comments: []seedComment{
				{
					author: "linus_gopher",
					body:   "单二进制直接跑起来还能带 **楼中楼 + SSE 实时通知 + Markdown 目录**，体验太丝滑了！",
					subs: []seedSubReply{
						{author: "admin", replyTo: "linus_gopher", body: "感谢支持！后续还可以试着给帖子加一个社区投票。"},
						{author: "search_hacker", replyTo: "linus_gopher", body: "赞同，而且严格零 unsafe-inline CSP 全程没有破坏。"},
					},
				},
				{
					author: "search_hacker",
					body:   "可以在搜索页直接看到 BM25 和短语加分拆解，做排序实验非常直观，赞一个 #2楼！",
				},
			},
		},
		{
			category: "search-lab",
			author:   "search_hacker",
			postType: model.PostTypeArticle,
			series:   "Agora 核心架构实战",
			featured: true,
			title:    "PostgreSQL + Go 混合搜索实践：为什么选择 pg_trgm 召回 + BM25F 精排？",
			body:     "## 背景与挑战\n\n在单机 PostgreSQL 场景下做中英文混合检索，纯 `tsvector` 的默认 `simple` 配置对中文不会自动切词，而直接全表扫描又会在数据量上涨后变慢。\n\n## 两阶段检索架构\n\nAgora 的站内搜索分为两步：\n\n1. **数据库召回层**：使用 `tsvector` + `pg_trgm` GIN 索引（无扩展权限时自动降级 `ILIKE`）快速召回候选帖子和评论；\n2. **Go 精排层**：中英文混合分词器（英文词元 + 中文二元 bigram）计算 **BM25F** 多字段得分：\n\n| 字段 | 权重 | 说明 |\n| --- | --- | --- |\n| 标题 (Title) | `3.2x` | 最强意图信号 |\n| 标签 (Tags) | `2.4x` | 精准分类聚合 |\n| 正文 (Body) | `1.0x` | 完整语义覆盖 |\n| 评论 (Comments) | `0.65x` | 补充长尾答案 |\n\n## 热度衰减与个性化推荐\n\n除了搜索之外，首页「智能推荐」结合了 Hacker News Gravity 时间衰减公式与用户关注作者、兴趣标签信号。\n\n```go\nscore := ranking.HotGravityScore(likes, comments, reactions, views, featured, postType, createdAt, now)\n```\n\n欢迎大家在 `internal/search` 和 `internal/ranking` 里扩展自己的算法！",
			tags:     []string{"bm25", "search", "postgresql", "pg_trgm"},
			comments: []seedComment{
				{
					author: "admin",
					body:   "后续还可以加一个词频同义词表扩展，比如搜索 `pg` 自动命中 `postgresql`。",
				},
				{
					author: "linus_gopher",
					body:   "测试了一下搜索「全文」和「postgresql 索引」，标题命中排在最前面，高亮片段也很准确。",
				},
			},
		},
		{
			category: "engineering",
			author:   "linus_gopher",
			postType: model.PostTypeArticle,
			series:   "Agora 核心架构实战",
			title:    "PostgreSQL 19 本地开发调优笔记：GIN 索引、连接池与事务计数一致性",
			body:     "## 为什么计数器容易漂移？\n\n很多论坛在点赞数、评论数和楼层号上容易出现并发更新漂移。\n\n## Agora 的事务设计\n\n1. **原子楼层号分配**：插入一级楼层前使用 `SELECT ... FOR NO KEY UPDATE` 锁定主帖行并递增 `next_floor_no`；\n2. **幂等联合主键**：点赞表 `(post_id, user_id)`、收藏表与表态表全部依赖数据库唯一约束消除竞态；\n3. **软删除护楼**：带楼中楼的一级楼层删除时自动软删除占位，确保后续 `#N楼` 编号永不错乱。\n\n```sql\nCREATE INDEX idx_comments_post_op ON comments(post_id, is_op, floor_no ASC);\n```\n\n配合上述复合索引，「只看楼主」在万楼热帖里也能毫秒级响应。",
			tags:     []string{"postgresql", "pgx", "transaction", "performance"},
			comments: []seedComment{
				{
					author: "search_hacker",
					body:   "联合主键防重赞比先查再插安全多了，彻底消除并发竞态。",
				},
			},
		},
		{
			category: "showcase",
			author:   "linus_gopher",
			postType: model.PostTypeQuestion,
			bountyXP: 50,
			title:    "如何给 Agora 写一个新插件？限流与 SSE 实时推送怎么协同？",
			body:     "我在看 `internal/plugin` 的代码，想给社区加一个 **飞书/Discord Webhook 推送插件**，同时想知道如果接入了 SSE 长连接，Go 的 `http.Server.WriteTimeout` 会不会把连接断掉？\n\n- [x] 已阅读 `internal/plugin/plugin.go`\n- [ ] 确认 SSE 超时与插件事件触发顺序",
			tags:     []string{"plugin", "middleware", "architecture", "go"},
			comments: []seedComment{
				{
					author:   "admin",
					accepted: true,
					body:     "好问题！两个要点：\n\n1. **Webhook 插件**：实现 `plugin.Plugin` 接口的 `OnEvent(ctx, evt)` 并注册到 `Registry`，就能收到发帖、回复、签到、加精、举报等全部事件；\n2. **SSE 长连接**：在 `handleEventStream` 中通过 `http.NewResponseController(w).SetWriteDeadline(time.Time{})` 单独解除该连接的写超时，并每 25 秒发送 `: ping` 心跳保活，完全不影响普通接口的 30 秒超时保护。",
					subs: []seedSubReply{
						{author: "linus_gopher", replyTo: "admin", body: "非常清晰！已经采纳为最佳答案，周末就把 Webhook 插件 PR 提上来。"},
					},
				},
			},
		},
		{
			category: "engineering",
			author:   "admin",
			postType: model.PostTypeDebate,
			proLabel: "模块化单体优先（Go 单二进制 + PG）",
			conLabel: "早期拆分微服务独立演进",
			featured: true,
			title:    "辩论台：中小技术团队做社区平台，应该坚持模块化单体还是早期拆微服务？",
			body:     "这是一个 **Kialo 风格的正反结构化辩论台**！请在下方选择你的阵营发表论点。\n\n背景参考：我们在 [[PostgreSQL + Go 混合搜索实践]] 和 [[PostgreSQL 19 本地开发调优笔记]] 中验证了单机 Go + PostgreSQL 的吞吐能力，但随着移动端和桌面端接入，架构边界该怎么划？\n\n点击任意段落右侧的「批注」按钮，还可以针对某一句话直接展开边注讨论！",
			tags:     []string{"architecture", "debate", "go", "postgresql"},
			comments: []seedComment{
				{
					author: "linus_gopher",
					stance: model.StancePro,
					body:   "**正方论点**：10 人以下团队最大的敌人是分布式调试与部署复杂度。模块化单体通过 Go `internal/` 强约束包边界，配合 PostgreSQL `LISTEN/NOTIFY`，单台 Linux Docker 就能扛住日活数万，等真正遇到单模块瓶颈再抽离不迟。",
				},
				{
					author: "search_hacker",
					stance: model.StanceCon,
					body:   "**反方论点**：如果后续要接入 Python 向量重排或独立媒资转码，早期就把搜索精排和主库事务解耦成独立服务，可以避免大查询抢占 Web 线程与数据库连接池。",
				},
				{
					author: "admin",
					stance: model.StancePro,
					body:   "**正方补充**：其实可以折中——保持主服务为 Go 模块化单体，但通过 `search.Ranker` 和 `store.Store` 接口留好远程 RPC 扩展点，既不背微服务债务也不锁死扩展性。",
				},
			},
		},
		{
			category: "feedback",
			author:   "admin",
			postType: model.PostTypeDiscussion,
			title:    "RFC-002：下一阶段你最期待 Agora 上线什么新特性？",
			body:     "目前已经上线了 **Markdown 专栏与 TOC、贴吧楼中楼与只看楼主、划词引用、悬浮编辑器、多维表态、每日签到等级、智能推荐算法与 SSE 实时通知**。\n\n请在下方直接参与投票，或在评论区 `@admin` 提出你的想法！",
			tags:     []string{"rfc", "roadmap", "pgvector", "websocket"},
			poll: &seedPoll{
				question: "下一版本最想优先体验哪个功能？",
				options: []string{
					"pgvector 语义搜索 + BM25F 混合重排",
					"本地 / S3 拖拽图片上传与图床压缩",
					"实时在线聊天室 / 私信（DM）",
					"飞书 / Discord / 邮件推送插件",
				},
			},
			comments: []seedComment{
				{
					author: "search_hacker",
					body:   "投 **pgvector 语义搜索** 一票！把 BM25F 和向量检索用 RRF 融合起来，对比打分拆解会非常有意思。",
				},
			},
		},
	}

	var createdPostIDs []int64
	for _, sp := range seedPosts {
		p := &model.Post{
			CategoryID: catIDs[sp.category],
			AuthorID:   userIDs[sp.author],
			PostType:   sp.postType,
			SeriesName: sp.series,
			ProLabel:   sp.proLabel,
			ConLabel:   sp.conLabel,
			BountyXP:   sp.bountyXP,
			Title:      sp.title,
			Body:       sp.body,
			Tags:       sp.tags,
			IsPinned:   sp.pinned,
			IsFeatured: sp.featured,
		}
		if err := s.CreatePost(ctx, p); err != nil {
			return fmt.Errorf("seed post %q: %w", sp.title, err)
		}
		createdPostIDs = append(createdPostIDs, p.ID)
		if sp.poll != nil {
			poll, err := s.CreatePoll(ctx, p.ID, sp.poll.question, sp.poll.options)
			if err == nil && poll != nil && len(poll.Options) >= 2 {
				_, _ = s.VotePoll(ctx, poll.ID, poll.Options[0].ID, userIDs["search_hacker"])
				_, _ = s.VotePoll(ctx, poll.ID, poll.Options[1].ID, userIDs["linus_gopher"])
			}
		}
		for _, sc := range sp.comments {
			cm := &model.Comment{
				PostID:   p.ID,
				AuthorID: userIDs[sc.author],
				Body:     sc.body,
				Stance:   sc.stance,
			}
			if err := s.CreateComment(ctx, cm); err != nil {
				return fmt.Errorf("seed comment on %q: %w", sp.title, err)
			}
			if sc.accepted {
				cid := cm.ID
				_ = s.SetAcceptedComment(ctx, p.ID, &cid)
			}
			for _, sub := range sc.subs {
				rootID := cm.ID
				subCm := &model.Comment{
					PostID:        p.ID,
					AuthorID:      userIDs[sub.author],
					RootCommentID: &rootID,
					Body:          sub.body,
				}
				if sub.replyTo != "" {
					if ruid, ok := userIDs[sub.replyTo]; ok {
						subCm.ReplyToUserID = &ruid
					}
				}
				_ = s.CreateComment(ctx, subCm)
			}
		}
		// Add initial likes & reactions so hot/recommend sorting looks lively right away.
		_, _, _ = s.TogglePostLike(ctx, p.ID, userIDs["admin"])
		_, _, _ = s.ToggleReaction(ctx, "post", p.ID, userIDs["admin"], "thumbs_up")
		if sp.pinned || sp.featured {
			_, _, _ = s.TogglePostLike(ctx, p.ID, userIDs["linus_gopher"])
			_, _, _ = s.ToggleReaction(ctx, "post", p.ID, userIDs["linus_gopher"], "fire")
			_, _, _ = s.ToggleReaction(ctx, "post", p.ID, userIDs["search_hacker"], "bulb")
		}
	}

	// Seed bidirectional knowledge graph edges & paragraph marginalia annotations.
	if len(createdPostIDs) >= 5 {
		_ = s.SyncPostLinks(ctx, createdPostIDs[4], []int64{createdPostIDs[1], createdPostIDs[2]}, nil)
		_ = s.SyncPostLinks(ctx, createdPostIDs[2], []int64{createdPostIDs[1]}, nil)
		_ = s.CreateParagraphAnnotation(ctx, &model.ParagraphAnnotation{
			PostID:       createdPostIDs[1],
			ParagraphKey: "p-1",
			QuoteText:    "纯 tsvector 的默认 simple 配置对中文不会自动切词",
			AuthorID:     userIDs["linus_gopher"],
			Body:         "补充实测：pg_trgm 配合 Go 二元 bigram 精排在 10 万条中文帖子下 P95 仍低于 25ms。",
		})
	}
	return s.seedSpatialGameplay(ctx)
}

func (s *PostgresStore) seedSpatialGameplay(ctx context.Context) error {
	users, err := s.ListUsers(ctx, 10)
	if err != nil || len(users) == 0 {
		return nil
	}
	byName := make(map[string]int64, len(users))
	for _, u := range users {
		byName[u.Username] = u.ID
	}
	adminID := byName["admin"]
	if adminID == 0 {
		adminID = users[0].ID
	}
	gopherID := byName["linus_gopher"]
	if gopherID == 0 {
		gopherID = adminID
	}
	searchID := byName["search_hacker"]
	if searchID == 0 {
		searchID = adminID
	}

	// Seed Live Lounge & Danmaku messages if empty.
	var loungeCnt int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM lounge_messages`).Scan(&loungeCnt); err == nil && loungeCnt == 0 {
		demos := []model.LoungeMessage{
			{AuthorID: adminID, Body: "欢迎来到实时广场，点右上角「弹幕」可以按需开启飘屏。", IsDanmaku: true, ColorTone: "blue"},
			{AuthorID: gopherID, Body: "帖子列表里的「速览」挺顺手，不用来回切页面就能先看正文和热评。", IsDanmaku: true, ColorTone: "emerald"},
			{AuthorID: searchID, Body: "关于单体还是微服务的预测议题已经开了，欢迎来 /predictions 投票。", IsDanmaku: true, ColorTone: "amber"},
			{AuthorID: adminID, Body: "把鼠标移到作者头像上可以直接看个人简介和活跃徽章。", IsDanmaku: true, ColorTone: "violet"},
		}
		for i := range demos {
			_ = s.CreateLoungeMessage(ctx, &demos[i])
		}
	}

	// Seed Community XP Prediction Markets if empty.
	var predCnt int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM predictions`).Scan(&predCnt); err == nil && predCnt == 0 {
		p1 := &model.Prediction{
			AuthorID:    adminID,
			Title:       "Go + PostgreSQL 单体架构会成为 2027 年自托管开源社区的主流范式吗？",
			Description: "以 GitHub Trending 2027 年度高星自托管社区项目中单二进制 + 单库占比为参考依据。",
			YesLabel:    "看好单二进制极简浪潮",
			NoLabel:     "微服务/Serverless 仍占主导",
			ClosesAt:    time.Now().Add(30 * 24 * time.Hour),
		}
		if err := s.CreatePrediction(ctx, p1); err == nil {
			_, _ = s.PlacePredictionBet(ctx, p1.ID, gopherID, "yes", 60)
			_, _ = s.PlacePredictionBet(ctx, p1.ID, searchID, "no", 30)
			_, _ = s.PlacePredictionBet(ctx, p1.ID, adminID, "yes", 50)
		}

		p2 := &model.Prediction{
			AuthorID:    searchID,
			Title:       "本季度社区最受欢迎的新能力会是「pgvector 语义混合搜索」还是「知识图谱协作白板」？",
			Description: "以社区下期 RFC 投票最终得票率判定胜负。",
			YesLabel:    "pgvector 语义搜索胜出",
			NoLabel:     "知识图谱协作白板胜出",
			ClosesAt:    time.Now().Add(21 * 24 * time.Hour),
		}
		if err := s.CreatePrediction(ctx, p2); err == nil {
			_, _ = s.PlacePredictionBet(ctx, p2.ID, searchID, "yes", 40)
			_, _ = s.PlacePredictionBet(ctx, p2.ID, gopherID, "no", 45)
		}
	}

	// Seed Time Capsules (1 already unlocked for immediate preview + 2 sealed future capsules!).
	var capCnt int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM time_capsules`).Scan(&capCnt); err == nil && capCnt == 0 {
		unlocked := &model.TimeCapsule{
			AuthorID: adminID,
			Title:    "第一枚时光胶囊：写给打开 Agora 的朋友",
			Body:     "如果你看到这段文字，说明这枚示例时光胶囊已经到期解锁。\n\n做 Agora 的初衷很简单：希望社区不只是刷完即忘的时间流，既能像老贴吧那样顺手盖楼聊天，又能把真正有价值的讨论沉淀成可检索、可带走的知识网络。",
			UnlockAt: time.Now().Add(-2 * time.Hour),
		}
		if err := s.CreateTimeCapsule(ctx, unlocked); err == nil {
			_, _, _ = s.ToggleCapsuleWitness(ctx, unlocked.ID, gopherID)
			_, _, _ = s.ToggleCapsuleWitness(ctx, unlocked.ID, searchID)
		}

		sealed1 := &model.TimeCapsule{
			AuthorID: gopherID,
			Title:    "立个 Flag：90 天内把 Agora 的 Android 与 Windows 客户端都推上 1.0！",
			Body:     "90 天后再来看：希望不仅完成了 Android APK 打包，还加上了离线阅读与系统托盘消息提醒！",
			UnlockAt: time.Now().Add(90 * 24 * time.Hour),
		}
		if err := s.CreateTimeCapsule(ctx, sealed1); err == nil {
			_, _, _ = s.ToggleCapsuleWitness(ctx, sealed1.ID, adminID)
		}

		sealed2 := &model.TimeCapsule{
			AuthorID: searchID,
			Title:    "给 2027 年检索技术圈的 3 条硬核预言",
			Body:     "预言 1：混合检索（BM25 + Dense Vector + Rerank）将成为中小数据库的标配内置能力。",
			UnlockAt: time.Now().Add(180 * 24 * time.Hour),
		}
		_ = s.CreateTimeCapsule(ctx, sealed2)
	}
	return nil
}
