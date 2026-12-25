package markdown

import (
	"strings"
	"testing"
)

func TestRenderSanitizesXSSAndPreservesSafeMarkdown(t *testing.T) {
	eng := New()
	src := "# 标题一\n\n你好 @linus_gopher 请看 #3楼！\n\n<script>alert(1)</script>\n<img src=x onerror=alert(2)>\n<a href=\"javascript:alert(3)\">bad</a>\n<p style=\"color:red\">inline</p>\n\n```go\nfmt.Println(\"@ignored_in_code\")\n```\n\n## 子章节\n\n- [x] 支持任务列表\n"
	res := eng.Render(src)
	html := string(res.HTML)

	for _, bad := range []string{"<script", "onerror", "javascript:", "style="} {
		if strings.Contains(strings.ToLower(html), bad) {
			t.Fatalf("sanitized HTML leaked %q:\n%s", bad, html)
		}
	}
	if !strings.Contains(html, `href="/u/linus_gopher"`) {
		t.Errorf("expected @mention link, got:\n%s", html)
	}
	if !strings.Contains(html, `href="#floor-3"`) {
		t.Errorf("expected #3楼 floor anchor, got:\n%s", html)
	}
	if len(res.TOC) != 2 || res.TOC[0].Text != "标题一" || res.TOC[1].Level != 2 {
		t.Errorf("unexpected TOC: %+v", res.TOC)
	}
	if len(res.Mentions) != 1 || res.Mentions[0] != "linus_gopher" {
		t.Errorf("code block mention should be ignored; got %+v", res.Mentions)
	}
	if res.ReadMinutes < 1 {
		t.Errorf("expected read minutes >= 1, got %d", res.ReadMinutes)
	}
}

func TestRenderPostWikiLinksAndParagraphAnchors(t *testing.T) {
	eng := New()
	src := "第一段参考 [[#42|架构白皮书]] 与 [[PostgreSQL 索引]]。\n\n第二段讨论 `[[#99]]` 不应被提取。"
	res := eng.RenderPost(src)
	html := string(res.HTML)

	if !strings.Contains(html, `<p data-para="p-1">`) || !strings.Contains(html, `<p data-para="p-2">`) {
		t.Fatalf("expected deterministic paragraph anchors, got:\n%s", html)
	}
	if !strings.Contains(html, `href="/posts/42"`) || !strings.Contains(html, `href="/search?q=PostgreSQL`) {
		t.Fatalf("expected rendered wikilinks, got:\n%s", html)
	}
	if len(res.WikiLinks) != 2 || res.WikiLinks[0].PostID != 42 || res.WikiLinks[1].TitleQuery != "PostgreSQL 索引" {
		t.Fatalf("unexpected extracted wikilinks: %+v", res.WikiLinks)
	}
}
