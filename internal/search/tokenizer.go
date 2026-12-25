package search

import (
	"html"
	"html/template"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Tokenize splits mixed Chinese/English text into normalized tokens for BM25 scoring.
//   - ASCII/Latin words and numbers are lowercased (keeping underscores like pg_trgm).
//   - Contiguous CJK runs produce overlapping bigrams (plus unigrams for single-character runs
//     and for query compatibility so single-character CJK searches also match).
func Tokenize(text string) []string {
	var tokens []string
	var asciiBuf strings.Builder
	var cjkRun []rune

	flushASCII := func() {
		if asciiBuf.Len() == 0 {
			return
		}
		word := strings.ToLower(asciiBuf.String())
		asciiBuf.Reset()
		word = strings.Trim(word, "_-")
		if word == "" {
			return
		}
		tokens = append(tokens, word)
		// Also index sub-parts when joined by underscore/hyphen (e.g. pg_trgm -> pg, trgm).
		if strings.ContainsAny(word, "_-") {
			parts := strings.FieldsFunc(word, func(r rune) bool { return r == '_' || r == '-' })
			for _, p := range parts {
				if len(p) >= 2 && p != word {
					tokens = append(tokens, p)
				}
			}
		}
	}

	flushCJK := func() {
		if len(cjkRun) == 0 {
			return
		}
		if len(cjkRun) == 1 {
			tokens = append(tokens, string(cjkRun[0]))
		} else {
			for i := 0; i < len(cjkRun)-1; i++ {
				tokens = append(tokens, string(cjkRun[i:i+2]))
			}
			for _, r := range cjkRun {
				tokens = append(tokens, string(r))
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			flushASCII()
			cjkRun = append(cjkRun, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			flushCJK()
			asciiBuf.WriteRune(r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return tokens
}

// ExtractQueryTerms extracts deduplicated search terms for both SQL recall and BM25 scoring.
// For CJK runs of length >= 2, it prioritizes bigrams over individual characters so multi-character
// Chinese queries stay precise rather than matching every unrelated single character.
func ExtractQueryTerms(query string) []string {
	var terms []string
	seen := make(map[string]struct{})
	add := func(t string) {
		t = strings.TrimSpace(strings.ToLower(t))
		if t == "" {
			return
		}
		if _, ok := seen[t]; ok {
			return
		}
		seen[t] = struct{}{}
		terms = append(terms, t)
	}

	var asciiBuf strings.Builder
	var cjkRun []rune

	flushASCII := func() {
		if asciiBuf.Len() == 0 {
			return
		}
		w := strings.Trim(strings.ToLower(asciiBuf.String()), "_-")
		asciiBuf.Reset()
		if w != "" {
			add(w)
		}
	}

	flushCJK := func() {
		if len(cjkRun) == 0 {
			return
		}
		if len(cjkRun) == 1 {
			add(string(cjkRun[0]))
		} else {
			for i := 0; i < len(cjkRun)-1; i++ {
				add(string(cjkRun[i : i+2]))
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range query {
		switch {
		case unicode.Is(unicode.Han, r):
			flushASCII()
			cjkRun = append(cjkRun, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			flushCJK()
			asciiBuf.WriteRune(r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return terms
}

// BuildSnippet returns both an HTML-safe highlighted snippet (<mark>...</mark>) and a plain text excerpt.
func BuildSnippet(body, comments string, terms []string, rawQuery string, maxRunes int) (template.HTML, string) {
	if maxRunes <= 0 {
		maxRunes = 180
	}
	source := strings.TrimSpace(body)
	if source == "" {
		source = strings.TrimSpace(comments)
	}
	source = collapseWhitespace(source)

	highlights := collectHighlightTerms(rawQuery, terms)
	bestPos := findBestMatchByteOffset(source, highlights)
	if bestPos < 0 && strings.TrimSpace(comments) != "" {
		alt := collapseWhitespace(strings.TrimSpace(comments))
		if pos := findBestMatchByteOffset(alt, highlights); pos >= 0 {
			source = alt
			bestPos = pos
		}
	}

	excerpt := sliceAroundMatch(source, bestPos, maxRunes)
	highlighted := highlightHTML(excerpt, highlights)
	return template.HTML(highlighted), excerpt
}

func collectHighlightTerms(rawQuery string, terms []string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		low := strings.ToLower(s)
		if _, ok := seen[low]; ok {
			return
		}
		seen[low] = struct{}{}
		out = append(out, s)
	}
	for _, part := range strings.Fields(rawQuery) {
		add(part)
	}
	for _, t := range terms {
		add(t)
	}
	// Longer terms first to avoid partial nested highlights.
	sort.Slice(out, func(i, j int) bool {
		return utf8.RuneCountInString(out[i]) > utf8.RuneCountInString(out[j])
	})
	return out
}

func findBestMatchByteOffset(text string, highlights []string) int {
	lower := strings.ToLower(text)
	best := -1
	for _, h := range highlights {
		idx := strings.Index(lower, strings.ToLower(h))
		if idx >= 0 && (best < 0 || idx < best) {
			best = idx
		}
	}
	return best
}

func sliceAroundMatch(text string, matchByteOffset int, maxRunes int) string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}

	startRune := 0
	if matchByteOffset > 0 {
		matchRune := utf8.RuneCountInString(text[:matchByteOffset])
		startRune = matchRune - maxRunes/3
		if startRune < 0 {
			startRune = 0
		}
		if startRune+maxRunes > len(runes) {
			startRune = len(runes) - maxRunes
		}
	}
	endRune := startRune + maxRunes
	if endRune > len(runes) {
		endRune = len(runes)
	}

	var b strings.Builder
	if startRune > 0 {
		b.WriteString("…")
	}
	b.WriteString(string(runes[startRune:endRune]))
	if endRune < len(runes) {
		b.WriteString("…")
	}
	return b.String()
}

type span struct {
	start, end int
}

func highlightHTML(plain string, terms []string) string {
	if plain == "" || len(terms) == 0 {
		return html.EscapeString(plain)
	}
	lower := strings.ToLower(plain)
	var spans []span

	for _, term := range terms {
		tLower := strings.ToLower(term)
		if tLower == "" {
			continue
		}
		offset := 0
		for offset < len(lower) {
			idx := strings.Index(lower[offset:], tLower)
			if idx < 0 {
				break
			}
			s := offset + idx
			e := s + len(tLower)
			// Guard against rare byte-length mismatch under Unicode case folding.
			if e <= len(plain) && utf8.ValidString(plain[s:e]) {
				spans = append(spans, span{start: s, end: e})
			}
			offset = s + len(tLower)
		}
	}
	if len(spans) == 0 {
		return html.EscapeString(plain)
	}

	sort.Slice(spans, func(i, j int) bool {
		if spans[i].start != spans[j].start {
			return spans[i].start < spans[j].start
		}
		return spans[i].end > spans[j].end
	})

	merged := make([]span, 0, len(spans))
	for _, sp := range spans {
		if len(merged) == 0 || sp.start > merged[len(merged)-1].end {
			merged = append(merged, sp)
		} else if sp.end > merged[len(merged)-1].end {
			merged[len(merged)-1].end = sp.end
		}
	}

	var out strings.Builder
	cursor := 0
	for _, sp := range merged {
		if sp.start > cursor {
			out.WriteString(html.EscapeString(plain[cursor:sp.start]))
		}
		out.WriteString("<mark>")
		out.WriteString(html.EscapeString(plain[sp.start:sp.end]))
		out.WriteString("</mark>")
		cursor = sp.end
	}
	if cursor < len(plain) {
		out.WriteString(html.EscapeString(plain[cursor:]))
	}
	return out.String()
}

func collapseWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
