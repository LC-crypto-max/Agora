package level

import "github.com/LC-crypto-max/agora/internal/model"

// ComputeBadges derives dynamic achievement medals from a member's real community behavior.
func ComputeBadges(st model.UserAchievementsStats) []model.Badge {
	var out []model.Badge
	if st.PostCount >= 1 {
		out = append(out, model.Badge{
			Code: "pioneer", Icon: "🌱", Name: "破冰先锋", Description: "发布了首篇社区主题", Tier: "emerald",
		})
	}
	if st.CommentCount >= 3 {
		out = append(out, model.Badge{
			Code: "builder", Icon: "🏗️", Name: "盖楼达人", Description: "积极参与楼层讨论", Tier: "sky",
		})
	}
	if st.CheckInStreak >= 3 {
		out = append(out, model.Badge{
			Code: "streak", Icon: "🔥", Name: "连签火炬手", Description: "连续签到 3 天以上", Tier: "gold",
		})
	}
	if st.WikiLinkCount >= 1 {
		out = append(out, model.Badge{
			Code: "weaver", Icon: "🧠", Name: "图谱织网者", Description: "使用 [[双链]] 编织社区知识图谱", Tier: "violet",
		})
	}
	if st.DebateCount >= 1 {
		out = append(out, model.Badge{
			Code: "debater", Icon: "⚖️", Name: "思辨名嘴", Description: "在正反辩论台发表过观点", Tier: "violet",
		})
	}
	if st.AnnotationCount >= 1 {
		out = append(out, model.Badge{
			Code: "annotator", Icon: "✍️", Name: "细读批注家", Description: "留下过精准的段落边注", Tier: "sky",
		})
	}
	if st.PredictionCount >= 1 {
		out = append(out, model.Badge{
			Code: "prophet", Icon: "🔮", Name: "预言家", Description: "在社区预测市场押注趋势", Tier: "gold",
		})
	}
	if st.FeaturedCount >= 1 {
		out = append(out, model.Badge{
			Code: "hall_of_fame", Icon: "💎", Name: "精品殿堂", Description: "作品入选精品区或最佳答案", Tier: "gold",
		})
	}
	return out
}
