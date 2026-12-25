package web

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LC-crypto-max/agora/internal/model"
	"github.com/LC-crypto-max/agora/internal/store"
)

func TestDiscussionLinks(t *testing.T) {
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	cat := model.Category{Slug: "engineering", Name: "工程"}
	d := homeViewData{
		Filter:   model.PostFilter{CategorySlug: cat.Slug, Sort: "hot", Tag: "C++", Unanswered: true},
		Category: &cat, Categories: []model.Category{cat}, Page: 2, TotalPages: 3,
		Posts: []model.Post{{ID: 12, CategorySlug: cat.Slug, Tags: []string{"a&b"}}},
	}
	var out bytes.Buffer
	err = templates["home.html"].ExecuteTemplate(&out, "layout.html", PageData{Data: d, NewPostCategory: cat.Slug, CurrentUser: &model.User{DisplayName: "开发者"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, href := range []string{
		"/posts/new?category=engineering",
		"/?category=engineering&amp;sort=hot&amp;tag=a%26b&amp;unanswered=1",
		"/?category=engineering&amp;page=3&amp;sort=hot&amp;tag=C%2B%2B&amp;unanswered=1",
		"/?category=engineering&amp;sort=latest&amp;tag=C%2B%2B&amp;unanswered=1",
		"/?category=engineering&amp;sort=hot&amp;tag=C%2B%2B",
		"/?sort=hot&amp;tag=C%2B%2B&amp;unanswered=1",
		"/?category=engineering&amp;sort=hot&amp;unanswered=1",
	} {
		if !strings.Contains(out.String(), `href="`+href+`"`) {
			t.Errorf("missing link %s", href)
		}
	}
}

func TestGuestLikeReturnsToPost(t *testing.T) {
	templates, err := parseTemplates()
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := templates["post_detail.html"].ExecuteTemplate(&out, "layout.html", PageData{Data: postDetailViewData{Post: &model.Post{ID: 12}}}); err != nil {
		t.Fatal(err)
	}
	_, actions, _ := strings.Cut(out.String(), `<div class="detail-actions">`)
	actions, _, _ = strings.Cut(actions, "</article>")
	if strings.Contains(actions, `action="/posts/12/like"`) || !strings.Contains(actions, `href="/login?next=/posts/12"`) {
		t.Error("guest like should link to login with a GET destination")
	}
}

type categoryStore struct{ store.Store }

func (categoryStore) ListCategories(context.Context) ([]model.Category, error) {
	return []model.Category{{ID: 1, Slug: "general", Name: "综合讨论"}}, nil
}

func (categoryStore) ListPosts(context.Context, model.PostFilter) ([]model.Post, int, error) {
	return nil, 0, nil
}

func (categoryStore) Stats(context.Context) (model.ForumStats, error) {
	return model.ForumStats{}, nil
}

func TestMissingCategoryCannotDefaultToGeneral(t *testing.T) {
	s, err := NewServer(categoryStore{}, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/posts/new"} {
		req := httptest.NewRequest(http.MethodGet, path+"?category=removed", nil)
		req = req.WithContext(context.WithValue(req.Context(), currentUserKey, &model.User{ID: 1}))
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "版块不存在") {
			t.Errorf("%s with removed category should show a 404, got %d", path, rec.Code)
		}
	}
}
