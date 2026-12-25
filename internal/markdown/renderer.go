package markdown

import (
	"bytes"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
)

// Heading represents an entry in a blog/article Table of Contents.
type Heading struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
	ID    string `json:"id"`
}

// WikiRef represents a parsed [[#id]] or [[title]] bidirectional link reference.
type WikiRef struct {
	PostID     int64  `json:"post_id,omitempty"`
	TitleQuery string `json:"title_query,omitempty"`
	Label      string `json:"label,omitempty"`
}

// Rendered holds sanitized HTML plus extracted metadata for posts and comments.
type Rendered struct {
	HTML        template.HTML
	TOC         []Heading
	ReadMinutes int
	Mentions    []string
	WikiLinks   []WikiRef
}

var (
	mentionRe  = regexp.MustCompile(`(^|[\s(（\[【,，。！？:：;；])@([a-zA-Z][a-zA-Z0-9_-]{2,29})\b`)
	floorRefRe = regexp.MustCompile(`(^|[\s(（\[【,，。！？:：;；])#([1-9][0-9]{0,4})楼`)
	wikiLinkRe = regexp.MustCompile(`\[\[([^\[\]\r\n]{1,100})\]\]`)
	mdStripRe  = regexp.MustCompile("(?m)(```[\\s\\S]*?```|`[^`]+`|!\\[[^\\]]*\\]\\([^)]*\\)|\\[([^\\]]+)\\]\\([^)]*\\)|\\[\\[([^\\]]+)\\]\\]|^#{1,6}\\s+|^>\\s?|[\\*_~]{1,3})")
	codeSegRe  = regexp.MustCompile("(?s)(```.*?```|`[^`\n]+`)")
	openPRe    = regexp.MustCompile(`<p>`)
)

type Engine struct {
	md     goldmark.Markdown
	policy *bluemonday.Policy
}

func New() *Engine {
	md := goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(
			parser.WithAutoHeadingID(),
		),
		goldmark.WithRendererOptions(
			html.WithHardWraps(),
		),
	)

	p := bluemonday.UGCPolicy()
	p.AllowRelativeURLs(true)
	p.AllowAttrs("id").Matching(regexp.MustCompile(`^[a-zA-Z0-9\p{Han}_-]+$`)).OnElements("h1", "h2", "h3", "h4", "h5", "h6")
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^(language-[a-zA-Z0-9_+-]+|mention-link|floor-link|wikilink|task-list-item)$`)).OnElements("code", "a", "li")
	p.AllowElements("input")
	p.AllowAttrs("type").Matching(regexp.MustCompile(`^checkbox$`)).OnElements("input")
	p.AllowAttrs("disabled", "checked").OnElements("input")
	p.AllowStandardURLs()
	p.AddTargetBlankToFullyQualifiedLinks(true)

	return &Engine{md: md, policy: p}
}

// Render converts Markdown source into CSP-safe sanitized HTML, TOC, reading time, @mentions, and [[wikilinks]].
func (e *Engine) Render(src string) Rendered {
	return e.render(src, false)
}

// RenderPost renders a post/article body with deterministic paragraph anchors (data-para="p-1"...) for marginalia annotations.
func (e *Engine) RenderPost(src string) Rendered {
	return e.render(src, true)
}

func (e *Engine) render(src string, anchorParagraphs bool) Rendered {
	mentions := ExtractMentions(src)
	wikiLinks := ExtractWikiLinks(src)
	preprocessed := linkifyOutsideCode(src)
	srcBytes := []byte(preprocessed)

	doc := e.md.Parser().Parse(text.NewReader(srcBytes))
	toc := extractTOC(doc, srcBytes)

	var buf bytes.Buffer
	_ = e.md.Renderer().Render(&buf, srcBytes, doc)

	safe := string(e.policy.SanitizeBytes(buf.Bytes()))
	if anchorParagraphs {
		idx := 0
		safe = openPRe.ReplaceAllStringFunc(safe, func(_ string) string {
			idx++
			return fmt.Sprintf(`<p data-para="p-%d">`, idx)
		})
	}
	return Rendered{
		HTML:        template.HTML(safe),
		TOC:         toc,
		ReadMinutes: EstimateReadMinutes(src),
		Mentions:    mentions,
		WikiLinks:   wikiLinks,
	}
}

// ExtractWikiLinks finds unique [[#123]], [[#123|Label]], or [[Title]] bidirectional references outside code.
func ExtractWikiLinks(src string) []WikiRef {
	cleaned := codeSegRe.ReplaceAllString(src, " ")
	matches := wikiLinkRe.FindAllStringSubmatch(cleaned, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	var out []WikiRef
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		ref := parseWikiInner(m[1])
		key := fmt.Sprintf("%d:%s", ref.PostID, strings.ToLower(ref.TitleQuery))
		if ref.PostID == 0 && ref.TitleQuery == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, ref)
		if len(out) >= 12 {
			break
		}
	}
	return out
}

func parseWikiInner(inner string) WikiRef {
	inner = strings.TrimSpace(inner)
	target, label, hasPipe := strings.Cut(inner, "|")
	target = strings.TrimSpace(target)
	label = strings.TrimSpace(label)
	if strings.HasPrefix(target, "#") {
		if id, err := strconv.ParseInt(strings.TrimPrefix(target, "#"), 10, 64); err == nil && id > 0 {
			if !hasPipe || label == "" {
				label = fmt.Sprintf("#%d", id)
			}
			return WikiRef{PostID: id, Label: label}
		}
	}
	if !hasPipe || label == "" {
		label = target
	}
	return WikiRef{TitleQuery: target, Label: label}
}

// ExtractMentions finds unique lowercase @usernames outside fenced/inline code.
func ExtractMentions(src string) []string {
	cleaned := codeSegRe.ReplaceAllString(src, " ")
	matches := mentionRe.FindAllStringSubmatch(cleaned, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 3 {
			continue
		}
		name := strings.ToLower(m[2])
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
		if len(out) >= 10 {
			break
		}
	}
	return out
}

func linkifyOutsideCode(src string) string {
	idxs := codeSegRe.FindAllStringIndex(src, -1)
	if len(idxs) == 0 {
		return linkifyText(src)
	}
	var b strings.Builder
	b.Grow(len(src) + 64)
	last := 0
	for _, span := range idxs {
		if span[0] > last {
			b.WriteString(linkifyText(src[last:span[0]]))
		}
		b.WriteString(src[span[0]:span[1]])
		last = span[1]
	}
	if last < len(src) {
		b.WriteString(linkifyText(src[last:]))
	}
	return b.String()
}

func linkifyText(seg string) string {
	seg = wikiLinkRe.ReplaceAllStringFunc(seg, func(full string) string {
		m := wikiLinkRe.FindStringSubmatch(full)
		if len(m) < 2 {
			return full
		}
		ref := parseWikiInner(m[1])
		if ref.PostID > 0 {
			return fmt.Sprintf("[🔗 %s](/posts/%d)", ref.Label, ref.PostID)
		}
		if ref.TitleQuery != "" {
			return fmt.Sprintf("[🔗 %s](/search?q=%s)", ref.Label, url.QueryEscape(ref.TitleQuery))
		}
		return full
	})
	seg = mentionRe.ReplaceAllString(seg, `${1}[@${2}](/u/${2})`)
	seg = floorRefRe.ReplaceAllString(seg, `${1}[#${2}楼](#floor-${2})`)
	return seg
}

func extractTOC(doc ast.Node, src []byte) []Heading {
	var toc []Heading
	usedIDs := make(map[string]int)
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		h, ok := n.(*ast.Heading)
		if !ok || h.Level > 4 {
			return ast.WalkContinue, nil
		}
		title := strings.TrimSpace(collectNodeText(h, src))
		if title == "" {
			return ast.WalkContinue, nil
		}
		id := ""
		if rawID, ok := h.AttributeString("id"); ok {
			switch v := rawID.(type) {
			case []byte:
				id = string(v)
			case string:
				id = v
			}
		}
		if id == "" {
			id = fmt.Sprintf("section-%d", len(toc)+1)
		}
		if cnt := usedIDs[id]; cnt > 0 {
			id = fmt.Sprintf("%s-%d", id, cnt+1)
			h.SetAttributeString("id", []byte(id))
		}
		usedIDs[id]++
		toc = append(toc, Heading{
			Level: h.Level,
			Text:  title,
			ID:    id,
		})
		return ast.WalkContinue, nil
	})
	return toc
}

func collectNodeText(n ast.Node, src []byte) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch node := c.(type) {
		case *ast.Text:
			b.Write(node.Segment.Value(src))
		case *ast.CodeSpan:
			b.WriteString(collectNodeText(node, src))
		default:
			b.WriteString(collectNodeText(node, src))
		}
	}
	return b.String()
}

// EstimateReadMinutes estimates reading time assuming ~350 CJK chars or ~220 English words/min.
func EstimateReadMinutes(src string) int {
	var cjk, words int
	inWord := false
	for _, r := range src {
		if unicode.Is(unicode.Han, r) {
			cjk++
			inWord = false
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				words++
				inWord = true
			}
		} else {
			inWord = false
		}
	}
	mins := float64(cjk)/350.0 + float64(words)/220.0
	if mins < 1 {
		return 1
	}
	return int(mins + 0.5)
}

// Excerpt produces a clean plain-text preview without raw Markdown syntax tokens.
func Excerpt(src string, maxRunes int) string {
	cleaned := mdStripRe.ReplaceAllString(src, "$2$3")
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	if utf8.RuneCountInString(cleaned) <= maxRunes {
		return cleaned
	}
	runes := []rune(cleaned)
	return string(runes[:maxRunes]) + "…"
}
