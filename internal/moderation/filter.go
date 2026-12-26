package moderation

import (
	"regexp"
	"strings"
	"sync"
	"unicode"
)

const (
	ActionBlock = "block"
	ActionMask  = "mask"

	CategoryIllegal = "illegal"
	CategorySpam    = "spam"
	CategoryAbuse   = "abuse"
	CategoryCustom  = "custom"
)

type Rule struct {
	Word     string
	Category string
	Action   string
}

type Result struct {
	Blocked   bool
	Masked    bool
	CleanText string
	Reason    string
	Category  string
	Matched   string
}

type compiledRule struct {
	raw        string
	normalized string
	compact    string
	category   string
	action     string
}

// Filter provides thread-safe sensitive-word & anti-spam filtering for public content
// (danmaku, live lounge chat, posts, comments, annotations, predictions, capsules, and profiles).
type Filter struct {
	mu      sync.RWMutex
	builtin []compiledRule
	custom  []compiledRule
}

var (
	urlPattern       = regexp.MustCompile(`(?i)(https?://|www\.[a-z0-9-]+\.[a-z]{2,}|[a-z0-9-]+\.(com|cn|net|org|top|xyz|vip|cc)/)`)
	contactAdPattern = regexp.MustCompile(`(?i)(加\s*[vV微威]\s*[0-9a-zA-Z_-]{4,}|vx[:：]?\s*[0-9a-zA-Z_-]{5,}|威信[:：]?\s*[0-9a-zA-Z_-]{5,})`)
)

func defaultRules() []Rule {
	return []Rule{
		// Illegal / grey-market / safety compliance (block everywhere)
		{Word: "赌博", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "博彩", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "网赌", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "私彩", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "六合彩", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "时时彩", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "在线发牌", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "色情", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "裸聊", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "约炮", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "办假证", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "代开发票", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "出售毒品", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "买卖枪支", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "高仿假币", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "社工库", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "ddos代打", Category: CategoryIllegal, Action: ActionBlock},
		{Word: "木马代做", Category: CategoryIllegal, Action: ActionBlock},

		// Spam / scam solicitation (block everywhere)
		{Word: "刷单兼职", Category: CategorySpam, Action: ActionBlock},
		{Word: "兼职日结", Category: CategorySpam, Action: ActionBlock},
		{Word: "加v领福利", Category: CategorySpam, Action: ActionBlock},
		{Word: "包赢稳赚", Category: CategorySpam, Action: ActionBlock},
		{Word: "代考包过", Category: CategorySpam, Action: ActionBlock},

		// Profanity / harassment (blocked in public floating danmaku/lounge, masked in long-form content)
		{Word: "傻逼", Category: CategoryAbuse, Action: ActionMask},
		{Word: "煞笔", Category: CategoryAbuse, Action: ActionMask},
		{Word: "操你妈", Category: CategoryAbuse, Action: ActionMask},
		{Word: "草泥马", Category: CategoryAbuse, Action: ActionMask},
		{Word: "你妈死了", Category: CategoryAbuse, Action: ActionBlock},
		{Word: "去死吧", Category: CategoryAbuse, Action: ActionBlock},
		{Word: "fuck you", Category: CategoryAbuse, Action: ActionMask},
		{Word: "son of a bitch", Category: CategoryAbuse, Action: ActionMask},
	}
}

func NewFilter() *Filter {
	f := &Filter{}
	f.builtin = compileRules(defaultRules())
	return f
}

func (f *Filter) SetCustomRules(rules []Rule) {
	compiled := compileRules(rules)
	f.mu.Lock()
	f.custom = compiled
	f.mu.Unlock()
}

func (f *Filter) allRules() []compiledRule {
	f.mu.RLock()
	defer f.mu.RUnlock()
	out := make([]compiledRule, 0, len(f.builtin)+len(f.custom))
	out = append(out, f.custom...)
	out = append(out, f.builtin...)
	return out
}

// CheckDanmaku enforces stricter public-stream rules for floating danmaku and live lounge chat:
// any matched blocked/masked keyword, external ad URL, contact solicitation, or character-flood spam is rejected.
func (f *Filter) CheckDanmaku(text string) Result {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return Result{Blocked: true, Reason: "发言内容不能为空"}
	}
	if hasExcessiveRepeat(clean, 10) {
		return Result{
			Blocked:  true,
			Category: CategorySpam,
			Reason:   "请勿在弹幕或实时广场发送连续重复刷屏字符",
		}
	}
	if urlPattern.MatchString(clean) || contactAdPattern.MatchString(clean) {
		return Result{
			Blocked:  true,
			Category: CategorySpam,
			Reason:   "实时广场与弹幕禁止发送外部链接或引流联系方式",
		}
	}

	norm := normalizeText(clean)
	compact := compactText(norm)
	for _, r := range f.allRules() {
		if matchRule(norm, compact, r) {
			return Result{
				Blocked:  true,
				Category: r.category,
				Matched:  r.raw,
				Reason:   "内容触发社区公开弹幕屏蔽词规范，请文明理性发言",
			}
		}
	}
	return Result{CleanText: clean}
}

// SanitizePublicText checks posts, comments, annotations, predictions, capsules, and profile text.
// Block-level words reject submission; mask-level words are replaced with "***".
func (f *Filter) SanitizePublicText(text string) Result {
	norm := normalizeText(text)
	compact := compactText(norm)

	rules := f.allRules()
	for _, r := range rules {
		if r.action == ActionBlock && matchRule(norm, compact, r) {
			return Result{
				Blocked:  true,
				Category: r.category,
				Matched:  r.raw,
				Reason:   "提交内容包含社区禁止发布的违规或敏感词，请修改后再试",
			}
		}
	}

	cleaned := text
	masked := false
	for _, r := range rules {
		if r.action != ActionMask {
			continue
		}
		if matchRule(norm, compact, r) {
			next := replaceInsensitive(cleaned, r.raw, "***")
			if next == cleaned && compact != norm {
				// Evasion form (e.g., separated by spaces/symbols): replace loose pattern too.
				next = replaceEvasionPattern(cleaned, r.normalized, "***")
			}
			if next != cleaned {
				cleaned = next
				masked = true
			}
		}
	}
	return Result{
		Masked:    masked,
		CleanText: cleaned,
	}
}

func compileRules(rules []Rule) []compiledRule {
	out := make([]compiledRule, 0, len(rules))
	seen := make(map[string]struct{}, len(rules))
	for _, r := range rules {
		raw := strings.TrimSpace(r.Word)
		if raw == "" {
			continue
		}
		norm := normalizeText(raw)
		comp := compactText(norm)
		if comp == "" {
			continue
		}
		key := comp + "|" + r.Action
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		act := r.Action
		if act != ActionMask {
			act = ActionBlock
		}
		cat := strings.TrimSpace(r.Category)
		if cat == "" {
			cat = CategoryCustom
		}
		out = append(out, compiledRule{
			raw:        raw,
			normalized: norm,
			compact:    comp,
			category:   cat,
			action:     act,
		})
	}
	return out
}

func matchRule(normText, compactTxt string, r compiledRule) bool {
	if strings.Contains(normText, r.normalized) {
		return true
	}
	// Only run separator-stripped evasion matching for multi-rune words to avoid false positives on 1-char terms.
	if len([]rune(r.compact)) >= 2 && strings.Contains(compactTxt, r.compact) {
		return true
	}
	return false
}

// normalizeText folds full-width ASCII to half-width, strips invisible zero-width runes, and lowercases.
func normalizeText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if isZeroWidth(r) {
			continue
		}
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		} else if r == 0x3000 {
			r = ' '
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// compactText strips whitespace and separator punctuation used to evade keyword filters (e.g., "赌.博", "赌 博").
func compactText(norm string) string {
	var b strings.Builder
	b.Grow(len(norm))
	for _, r := range norm {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Han, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isZeroWidth(r rune) bool {
	switch r {
	case '\u200b', '\u200c', '\u200d', '\u2060', '\ufeff', '\u00ad':
		return true
	default:
		return false
	}
}

func hasExcessiveRepeat(s string, maxRun int) bool {
	var prev rune
	runLen := 0
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		if r == prev {
			runLen++
			if runLen >= maxRun {
				return true
			}
		} else {
			prev = r
			runLen = 1
		}
	}
	return false
}

func replaceInsensitive(s, target, repl string) string {
	if target == "" {
		return s
	}
	re, err := regexp.Compile(`(?i)` + regexp.QuoteMeta(target))
	if err != nil {
		return s
	}
	return re.ReplaceAllString(s, repl)
}

func replaceEvasionPattern(s, normalizedTarget, repl string) string {
	runes := []rune(compactText(normalizedTarget))
	if len(runes) < 2 {
		return s
	}
	parts := make([]string, len(runes))
	for i, r := range runes {
		parts[i] = regexp.QuoteMeta(string(r))
	}
	re, err := regexp.Compile(`(?i)` + strings.Join(parts, `[\s\p{P}\p{S}\x{200B}-\x{200D}\x{FEFF}]{0,3}`))
	if err != nil {
		return s
	}
	return re.ReplaceAllString(s, repl)
}
