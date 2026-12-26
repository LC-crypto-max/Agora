package moderation

import (
	"strings"
	"testing"
)

func TestDanmakuStrictFilter(t *testing.T) {
	f := NewFilter()

	if res := f.CheckDanmaku("今天 PostgreSQL 19 索引调优很有收获！"); res.Blocked {
		t.Fatalf("clean danmaku was blocked: %+v", res)
	}
	// Evaded gambling keyword with dots/spaces/zero-width chars
	if res := f.CheckDanmaku("来玩 赌.博\u200b 稳赚"); !res.Blocked {
		t.Fatal("expected evaded illegal keyword to be blocked in danmaku")
	}
	// Profanity blocked strictly in public floating danmaku
	if res := f.CheckDanmaku("你真是个傻逼"); !res.Blocked {
		t.Fatal("expected profanity to be blocked in danmaku")
	}
	// External links blocked in danmaku
	if res := f.CheckDanmaku("点我主页 https://spam.example.com 领取"); !res.Blocked {
		t.Fatal("expected external URL to be blocked in danmaku")
	}
	// Character flood spam blocked
	if res := f.CheckDanmaku("哈哈哈哈哈哈哈哈哈哈哈哈"); !res.Blocked {
		t.Fatal("expected repeated flood spam to be blocked in danmaku")
	}
}

func TestPublicTextBlockMaskAndCustomRules(t *testing.T) {
	f := NewFilter()

	if res := f.SanitizePublicText("欢迎阅读本篇技术文章，介绍 BM25F 算法。"); res.Blocked || res.Masked {
		t.Fatalf("clean article should pass untouched: %+v", res)
	}
	if res := f.SanitizePublicText("这里提供办假证服务"); !res.Blocked {
		t.Fatal("expected illegal block-level word to reject post")
	}
	masked := f.SanitizePublicText("这代码写得像傻 逼一样")
	if masked.Blocked || !masked.Masked || !strings.Contains(masked.CleanText, "***") {
		t.Fatalf("expected mask-level word to be masked cleanly, got: %+v", masked)
	}

	// Custom admin rule reload
	f.SetCustomRules([]Rule{{Word: "内测禁止词", Category: CategoryCustom, Action: ActionBlock}})
	if res := f.CheckDanmaku("试试 内测-禁止词 能不能过"); !res.Blocked {
		t.Fatal("expected custom admin blocked word to be enforced")
	}
}
