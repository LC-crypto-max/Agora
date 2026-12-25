package web

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/store"
)

var (
	unsafeFilenameRe = regexp.MustCompile(`[\\/:*?"<>|\r\n\t]+`)
	wikiIDLinkRe     = regexp.MustCompile(`\[\[#(\d+)\]\]`)
)

func (s *Server) handleExportPostMarkdown(w http.ResponseWriter, r *http.Request) {
	postID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || postID <= 0 {
		http.NotFound(w, r)
		return
	}
	post, err := s.store.GetPostByID(r.Context(), postID, 0, false)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "导出失败", http.StatusInternalServerError)
		return
	}
	comments, _ := s.store.ListCommentsByPost(r.Context(), postID)
	md := renderPostAsObsidianMarkdown(post, comments, nil)

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="agora-post-%d.md"`, post.ID))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(md))
}

func (s *Server) handleExportObsidianVault(w http.ResponseWriter, r *http.Request) {
	posts, _, err := s.store.ListPosts(r.Context(), model.PostFilter{
		Sort:   "latest",
		Limit:  200,
		Offset: 0,
	})
	if err != nil {
		http.Error(w, "导出知识库失败", http.StatusInternalServerError)
		return
	}

	idToNote := make(map[int64]string, len(posts))
	for _, p := range posts {
		idToNote[p.ID] = noteBasename(p.ID, p.Title)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)

	// 1. Vault index README.md
	var idx strings.Builder
	idx.WriteString("# Agora 社区知识库（Obsidian Vault）\n\n")
	idx.WriteString(fmt.Sprintf("> 导出时间：%s · 共 %d 篇内容\n\n", time.Now().Format("2006-01-02 15:04"), len(posts)))
	idx.WriteString("直接在 **Obsidian** 中选择「打开本地仓库 (Open folder as vault)」指向解压后的目录，即可立即浏览全部双链与关系图谱。\n\n")
	idx.WriteString("## 全部内容索引\n\n")

	for _, p := range posts {
		folder := sanitizeFilePart(p.CategoryName, "general")
		base := idToNote[p.ID]
		idx.WriteString(fmt.Sprintf("- [[%s|%s]] · `%s` · @%s\n", base, p.Title, p.CategoryName, p.AuthorUsername))

		comments, _ := s.store.ListCommentsByPost(r.Context(), p.ID)
		content := renderPostAsObsidianMarkdown(&p, comments, idToNote)
		entry, err := zw.Create(folder + "/" + base + ".md")
		if err != nil {
			continue
		}
		_, _ = entry.Write([]byte(content))
	}

	if f, err := zw.Create("README.md"); err == nil {
		_, _ = f.Write([]byte(idx.String()))
	}

	// 2. Pre-configured Obsidian graph settings for instant visual delight.
	if f, err := zw.Create(".obsidian/graph.json"); err == nil {
		_, _ = f.Write([]byte(`{"collapse-filter":false,"search":"","showTags":true,"showAttachments":false,"hideUnresolved":false,"showOrphans":true,"showArrow":true,"nodeSizeMultiplier":1.15,"lineSizeMultiplier":1.0,"linkDistance":240}`))
	}

	if err := zw.Close(); err != nil {
		http.Error(w, "打包知识库失败", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="agora-obsidian-vault.zip"`)
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func renderPostAsObsidianMarkdown(p *model.Post, comments []model.Comment, idToNote map[int64]string) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString(fmt.Sprintf("id: %d\n", p.ID))
	b.WriteString(fmt.Sprintf("title: %q\n", p.Title))
	b.WriteString(fmt.Sprintf("type: %s\n", p.PostType))
	b.WriteString(fmt.Sprintf("category: %q\n", p.CategoryName))
	if p.SeriesName != "" {
		b.WriteString(fmt.Sprintf("series: %q\n", p.SeriesName))
	}
	b.WriteString(fmt.Sprintf("author: %q\n", "@"+p.AuthorUsername))
	if len(p.Tags) > 0 {
		b.WriteString("tags:\n")
		for _, tag := range p.Tags {
			b.WriteString(fmt.Sprintf("  - %s\n", tag))
		}
	}
	b.WriteString(fmt.Sprintf("created: %s\n", p.CreatedAt.Format(time.RFC3339)))
	b.WriteString("source: Agora\n")
	b.WriteString("---\n\n")

	b.WriteString("# " + p.Title + "\n\n")
	body := p.Body
	if len(idToNote) > 0 {
		body = wikiIDLinkRe.ReplaceAllStringFunc(body, func(match string) string {
			sub := wikiIDLinkRe.FindStringSubmatch(match)
			if len(sub) < 2 {
				return match
			}
			tid, err := strconv.ParseInt(sub[1], 10, 64)
			if err != nil {
				return match
			}
			if note, ok := idToNote[tid]; ok {
				return fmt.Sprintf("[[%s|#%d]]", note, tid)
			}
			return match
		})
	}
	b.WriteString(body)
	b.WriteString("\n")

	if len(comments) > 0 {
		b.WriteString("\n---\n\n")
		b.WriteString(fmt.Sprintf("## 社区讨论（%d 条回复）\n\n", len(comments)))
		for _, c := range comments {
			stance := ""
			switch c.Stance {
			case "pro":
				stance = " `[正方]`"
			case "con":
				stance = " `[反方]`"
			}
			b.WriteString(fmt.Sprintf("### #%d楼 · %s (@%s)%s\n", c.FloorNo, c.AuthorDisplayName, c.AuthorUsername, stance))
			b.WriteString(c.Body + "\n\n")
		}
	}
	return b.String()
}

func noteBasename(id int64, title string) string {
	clean := sanitizeFilePart(title, "post")
	runes := []rune(clean)
	if len(runes) > 36 {
		clean = string(runes[:36])
	}
	return fmt.Sprintf("%d-%s", id, clean)
}

func sanitizeFilePart(raw, fallback string) string {
	s := strings.TrimSpace(unsafeFilenameRe.ReplaceAllString(raw, "-"))
	s = strings.Trim(s, "-. ")
	if s == "" {
		return fallback
	}
	return s
}
