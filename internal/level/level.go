package level

import "time"

// XP reward constants modeled after Tieba check-in + community contribution loops.
const (
	XPCheckInBase       = 15
	XPCheckInStreakStep = 5
	XPCheckInMaxBonus   = 35 // Max 50 XP per daily check-in at 7+ day streak
	XPCreatePost        = 20
	XPCreateArticle     = 35
	XPCreateComment     = 6
	XPReceiveLike       = 4
	XPReceiveReaction   = 3
	XPAcceptedAnswer    = 40
	XPPostFeatured      = 60
)

type Info struct {
	Level       int    `json:"level"`
	Title       string `json:"title"`
	Tier        int    `json:"tier"` // 1..4 CSS color tier
	XP          int    `json:"xp"`
	CurrentMin  int    `json:"current_min"`
	NextMin     int    `json:"next_min"`
	ProgressPct int    `json:"progress_pct"`
	IsMax       bool   `json:"is_max"`
}

type TrustInfo struct {
	Level int    `json:"level"` // 0..3 (Discourse-inspired TL0..TL3)
	Code  string `json:"code"`  // TL0..TL3
	Label string `json:"label"`
}

var thresholds = []struct {
	minXP int
	title string
	tier  int
}{
	{0, "社区萌新", 1},
	{50, "初露锋芒", 1},
	{150, "活跃探索者", 1},
	{320, "讨论达人", 2},
	{600, "专栏新星", 2},
	{1000, "硬核工匠", 2},
	{1600, "社区导师", 3},
	{2400, "精品写手", 3},
	{3500, "核心架构师", 3},
	{5000, "殿堂贡献者", 4},
	{7200, "社区元老", 4},
	{10000, "传说宗师", 4},
}

// FromXP computes Tieba-style level, title, badge tier, and progress bar percentage from XP.
func FromXP(xp int) Info {
	if xp < 0 {
		xp = 0
	}
	idx := 0
	for i := len(thresholds) - 1; i >= 0; i-- {
		if xp >= thresholds[i].minXP {
			idx = i
			break
		}
	}
	cur := thresholds[idx]
	info := Info{
		Level:      idx + 1,
		Title:      cur.title,
		Tier:       cur.tier,
		XP:         xp,
		CurrentMin: cur.minXP,
	}
	if idx == len(thresholds)-1 {
		info.IsMax = true
		info.NextMin = cur.minXP
		info.ProgressPct = 100
		return info
	}
	next := thresholds[idx+1]
	info.NextMin = next.minXP
	span := next.minXP - cur.minXP
	if span > 0 {
		pct := ((xp - cur.minXP) * 100) / span
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		info.ProgressPct = pct
	}
	return info
}

// CheckInReward calculates XP gained for a daily check-in given the new consecutive streak (>=1).
func CheckInReward(streak int) int {
	if streak < 1 {
		streak = 1
	}
	bonus := (streak - 1) * XPCheckInStreakStep
	if bonus > XPCheckInMaxBonus {
		bonus = XPCheckInMaxBonus
	}
	return XPCheckInBase + bonus
}

// ComputeTrustLevel calculates a Discourse-inspired trust level (TL0..TL3).
func ComputeTrustLevel(xp, postCount, commentCount int, createdAt time.Time, isAdmin bool) TrustInfo {
	if isAdmin {
		return TrustInfo{Level: 3, Code: "TL3", Label: "核心信任"}
	}
	ageDays := int(time.Since(createdAt).Hours() / 24)
	switch {
	case xp >= 600 && postCount >= 3 && commentCount >= 10 && ageDays >= 7:
		return TrustInfo{Level: 3, Code: "TL3", Label: "核心信任"}
	case xp >= 150 && (postCount+commentCount) >= 5:
		return TrustInfo{Level: 2, Code: "TL2", Label: "活跃成员"}
	case xp >= 15 || (postCount+commentCount) >= 1:
		return TrustInfo{Level: 1, Code: "TL1", Label: "基础成员"}
	default:
		return TrustInfo{Level: 0, Code: "TL0", Label: "新成员"}
	}
}
