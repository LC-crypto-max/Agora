package web

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LC-crypto-max/agora/internal/model"
)

type exportMockStore struct{ categoryStore }

func (exportMockStore) GetPostByID(_ context.Context, id int64, _ int64, _ bool) (*model.Post, error) {
	return &model.Post{
		ID:                id,
		Title:             "Go 架构实践与双链笔记",
		PostType:          model.PostTypeArticle,
		CategoryName:      "Go 与后端工程",
		AuthorUsername:    "admin",
		AuthorDisplayName: "社区管理员",
		Tags:              []string{"go", "obsidian"},
		Body:              "正文引用 [[#2]] 以及 Markdown 导出测试。",
		CreatedAt:         time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC),
	}, nil
}

func (exportMockStore) ListPosts(_ context.Context, _ model.PostFilter) ([]model.Post, int, error) {
	return []model.Post{
		{
			ID:                1,
			Title:             "Go 架构实践",
			PostType:          model.PostTypeArticle,
			CategoryName:      "Go 与后端工程",
			AuthorUsername:    "admin",
			AuthorDisplayName: "社区管理员",
			Tags:              []string{"go"},
			Body:              "这里链接到 [[#2]]。",
			CreatedAt:         time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC),
		},
		{
			ID:                2,
			Title:             "Redis 缓存实战",
			PostType:          model.PostTypeDiscussion,
			CategoryName:      "性能调优",
			AuthorUsername:    "gopher",
			AuthorDisplayName: "小林",
			Body:              "单机上万并发实战。",
			CreatedAt:         time.Date(2026, 12, 25, 11, 0, 0, 0, time.UTC),
		},
	}, 2, nil
}

func (exportMockStore) ListCommentsByPost(_ context.Context, _ int64) ([]model.Comment, error) {
	return []model.Comment{
		{FloorNo: 2, AuthorUsername: "gopher", AuthorDisplayName: "小林", Stance: "pro", Body: "很清晰的实践总结！"},
	}, nil
}

func TestExportPostMarkdownAndObsidianVault(t *testing.T) {
	s, err := NewServer(exportMockStore{}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Single post Markdown export
	req := httptest.NewRequest(http.MethodGet, "/posts/1/export.md", nil)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on export.md, got %d", rec.Code)
	}
	md := rec.Body.String()
	for _, want := range []string{"source: Agora", "# Go 架构实践与双链笔记", "[[#2]]", "[正方]", "很清晰的实践总结！"} {
		if !strings.Contains(md, want) {
			t.Errorf("export.md missing %q", want)
		}
	}

	// 2. Full Obsidian Vault ZIP export
	req2 := httptest.NewRequest(http.MethodGet, "/api/v1/export/vault.zip", nil)
	rec2 := httptest.NewRecorder()
	s.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on vault.zip, got %d", rec2.Code)
	}
	zr, err := zip.NewReader(bytes.NewReader(rec2.Body.Bytes()), int64(rec2.Body.Len()))
	if err != nil {
		t.Fatalf("invalid zip returned: %v", err)
	}
	files := make(map[string]string, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(data)
	}
	if _, ok := files["README.md"]; !ok {
		t.Error("vault.zip missing README.md")
	}
	if _, ok := files[".obsidian/graph.json"]; !ok {
		t.Error("vault.zip missing .obsidian/graph.json")
	}
	note1, ok := files["Go 与后端工程/1-Go 架构实践.md"]
	if !ok {
		t.Fatalf("vault.zip missing expected post note, got files: %v", files)
	}
	if !strings.Contains(note1, "[[2-Redis 缓存实战|#2]]") {
		t.Errorf("expected wikilink resolved to Obsidian note name, got:\n%s", note1)
	}
}
