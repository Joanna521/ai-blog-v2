package handler

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Markdown 相关路由路径，供路由注册处（newRouter）直接引用，避免手写字符串。
const (
	MarkdownRenderPath  = "/api/markdown/render"
	MarkdownAnalyzePath = "/api/markdown/analyze"
)

const (
	// markdownMaxBodyBytes 限制单次请求体大小（2MB），防止超大文本拖垮服务。
	markdownMaxBodyBytes = 2 << 20
	// markdownExcerptRunes 摘要最大字符数。
	markdownExcerptRunes = 160
	// markdownTitleRunes 标题最大字符数。
	markdownTitleRunes = 120
	// markdownWordsPerMinute 阅读速度（字/分钟），用于估算阅读时长。
	markdownWordsPerMinute = 300
)

// ---------------------------------------------------------------------------
// 数据结构
// ---------------------------------------------------------------------------

// markdownTOCNode 标题节点，既用于目录树，也用于标题扁平统计。
type markdownTOCNode struct {
	Level    int                `json:"level"`
	Text     string             `json:"text"`
	Anchor   string             `json:"anchor"`
	Children []*markdownTOCNode `json:"children,omitempty"`
}

// markdownRenderRequest Markdown 渲染请求体。
type markdownRenderRequest struct {
	Content   string `json:"content"`
	Toc       bool   `json:"toc"`
	NoAnchors bool   `json:"no_anchors"`
	HardBreak bool   `json:"hard_break"`
}

// markdownRenderResponse Markdown 渲染响应体。
type markdownRenderResponse struct {
	HTML      string             `json:"html"`
	Toc       []*markdownTOCNode `json:"toc,omitempty"`
	Title     string             `json:"title,omitempty"`
	Excerpt   string             `json:"excerpt,omitempty"`
	WordCount int                `json:"word_count"`
	ReadTime  int                `json:"read_time"`
}

// markdownAnalyzeResponse Markdown 分析响应体。
type markdownAnalyzeResponse struct {
	Title       string             `json:"title"`
	Excerpt     string             `json:"excerpt"`
	WordCount   int                `json:"word_count"`
	CharCount   int                `json:"char_count"`
	ReadMinutes int                `json:"read_minutes"`
	CodeBlocks  int                `json:"code_blocks"`
	Links       int                `json:"links"`
	Images      int                `json:"images"`
	Headings    []*markdownTOCNode `json:"headings"`
	Toc         []*markdownTOCNode `json:"toc"`
}

// markdownRenderResult 引擎内部渲染结果。
type markdownRenderResult struct {
	html      string
	title     string
	excerpt   string
	wordCount int
}

// markdownListItem 列表项（支持嵌套）。
type markdownListItem struct {
	ordered  bool
	start    int
	lines    []string
	children []*markdownListItem
}

// markdownEngine 轻量级 Markdown 渲染引擎（无第三方依赖）。
type markdownEngine struct {
	anchorsEnabled bool
	hardBreak      bool
	anchorUsed     map[string]int
	headings       []*markdownTOCNode
}

// ---------------------------------------------------------------------------
// 正则（Go 的 regexp 为 RE2，不支持环视与反向引用，故未使用）
// ---------------------------------------------------------------------------

var (
	markdownHeadingRe       = regexp.MustCompile(`^ {0,3}(#{1,6})\s+(.*)$`)
	markdownSetextRe        = regexp.MustCompile(`^ {0,3}(=+|-+)\s*$`)
	markdownListMarkerRe    = regexp.MustCompile(`^(\s*)(?:([-*+])|(\d{1,9})[.)])(?:\s+|$)(.*)$`)
	markdownDelimiterCellRe = regexp.MustCompile(`^:?-+:?$`)

	markdownCodeSpanRe = regexp.MustCompile("`([^`]+)`")
	markdownEscapeRe   = regexp.MustCompile("\\\\([\\\\`*_{}\\[\\]()#+\\-.!~>|])")
	markdownImageRe    = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:\s+&quot;(.*?)&quot;)?\)`)
	markdownLinkRe     = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)(?:\s+&quot;(.*?)&quot;)?\)`)
	markdownAutoLinkRe = regexp.MustCompile(`\b(?:https?://|www\.)[^\s<>"]+`)
	markdownHardBrRe   = regexp.MustCompile("(?: {2,}|\\\\)\n")
	markdownTokenRe    = regexp.MustCompile("\x00(\\d+)\x00")

	markdownBoldItalicRe = regexp.MustCompile(`\*\*\*(\S(?:.*?\S)?)\*\*\*`)
	markdownBoldRe       = regexp.MustCompile(`\*\*(\S(?:.*?\S)?)\*\*`)
	markdownItalicRe     = regexp.MustCompile(`\*(\S(?:.*?\S)?)\*`)
	markdownBoldUnderRe  = regexp.MustCompile(`__(\S(?:.*?\S)?)__`)
	markdownItalicUnder  = regexp.MustCompile(`_(\S(?:.*?\S)?)_`)
	markdownStrikeRe     = regexp.MustCompile(`~~(\S(?:.*?\S)?)~~`)
)

// ---------------------------------------------------------------------------
// HTTP Handler
// ---------------------------------------------------------------------------

// MarkdownRenderHandler 将 Markdown 文本渲染为安全的 HTML。
//
// POST /api/markdown/render
// 请求: {"content":"# 标题","toc":true,"no_anchors":false,"hard_break":false}
// 响应: {"html":"...","toc":[...],"title":"...","excerpt":"...","word_count":1,"read_time":1}
func MarkdownRenderHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		markdownWriteError(w, http.StatusMethodNotAllowed, "only POST is supported")
		return
	}

	req, err := markdownParseRequest(w, r)
	if err != nil {
		markdownWriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Content) == "" {
		markdownWriteError(w, http.StatusBadRequest, "content is required")
		return
	}

	engine := newMarkdownEngine(!req.NoAnchors, req.HardBreak)
	result := engine.render(req.Content)

	resp := markdownRenderResponse{
		HTML:      result.html,
		Title:     result.title,
		Excerpt:   result.excerpt,
		WordCount: result.wordCount,
		ReadTime:  markdownReadMinutes(result.wordCount),
	}
	if req.Toc && len(engine.headings) > 0 {
		resp.Toc = buildTOCTree(engine.headings)
	}

	markdownWriteJSON(w, http.StatusOK, resp)
}

// MarkdownAnalyzeHandler 分析 Markdown 文本：标题、目录、字数、阅读时长、代码块/链接/图片数量。
//
// POST /api/markdown/analyze
func MarkdownAnalyzeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		markdownWriteError(w, http.StatusMethodNotAllowed, "only POST is supported")
		return
	}

	req, err := markdownParseRequest(w, r)
	if err != nil {
		markdownWriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		markdownWriteError(w, http.StatusBadRequest, "content is required")
		return
	}

	normalized := normalizeMarkdown(content)
	plain := toPlainText(normalized)
	words := countWords(plain)

	headings := collectHeadings(normalized)

	resp := markdownAnalyzeResponse{
		Title:       extractTitle(normalized),
		Excerpt:     truncateRunes(strings.Join(strings.Fields(plain), " "), markdownExcerptRunes),
		WordCount:   words,
		CharCount:   utf8.RuneCountInString(normalized),
		ReadMinutes: markdownReadMinutes(words),
		CodeBlocks:  countCodeBlocks(normalized),
		Links:       len(markdownLinkRe.FindAllString(normalized, -1)),
		Images:      len(markdownImageRe.FindAllString(normalized, -1)),
		Headings:    headings,
		Toc:         buildTOCTree(headings),
	}

	markdownWriteJSON(w, http.StatusOK, resp)
}

// ---------------------------------------------------------------------------
// 请求解析 / 响应写出
// ---------------------------------------------------------------------------

func markdownParseRequest(w http.ResponseWriter, r *http.Request) (*markdownRenderRequest, error) {
	if r.Body != nil {
		r.Body = http.MaxBytesReader(w, r.Body, markdownMaxBodyBytes)
	}

	data, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, fmt.Errorf("read body failed: %w", err)
	}

	req := &markdownRenderRequest{}
	if strings.TrimSpace(string(data)) == "" {
		return req, nil
	}

	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.Contains(contentType, "application/x-www-form-urlencoded") || strings.Contains(contentType, "multipart/form-data") {
		if err := r.ParseForm(); err != nil {
			return nil, fmt.Errorf("parse form failed: %w", err)
		}
		req.Content = r.FormValue("content")
		req.Toc = markdownParseBool(r.FormValue("toc"))
		req.NoAnchors = markdownParseBool(r.FormValue("no_anchors"))
		req.HardBreak = markdownParseBool(r.FormValue("hard_break"))
		return req, nil
	}

	if err := json.Unmarshal(data, req); err != nil {
		return nil, fmt.Errorf("invalid json body: %w", err)
	}
	return req, nil
}

func markdownParseBool(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "y", "on":
		return true
	default:
		return false
	}
}

func markdownWriteJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("[markdown] encode response failed: %v", err)
	}
}

func markdownWriteError(w http.ResponseWriter, status int, message string) {
	markdownWriteJSON(w, status, map[string]string{"error": message})
}

// ---------------------------------------------------------------------------
// 渲染引擎
// ---------------------------------------------------------------------------

func newMarkdownEngine(anchorsEnabled bool, hardBreak bool) *markdownEngine {
	return &markdownEngine{
		anchorsEnabled: anchorsEnabled,
		hardBreak:      hardBreak,
		anchorUsed:     make(map[string]int),
		headings:       make([]*markdownTOCNode, 0),
	}
}

func (e *markdownEngine) render(content string) markdownRenderResult {
	normalized := normalizeMarkdown(content)
	lines := strings.Split(normalized, "\n")

	body := e.blocks(lines)
	plain := toPlainText(normalized)
	words := countWords(plain)

	return markdownRenderResult{
		html:      body,
		title:     extractTitle(normalized),
		excerpt:   truncateRunes(strings.Join(strings.Fields(plain), " "), markdownExcerptRunes),
		wordCount: words,
	}
}

// blocks 解析块级元素。
func (e *markdownEngine) blocks(lines []string) string {
	var out strings.Builder
	i := 0

	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			i++
			continue
		}

		// 1. 围栏代码块
		if fence, lang, ok := parseFence(line); ok {
			code, next := collectFenced(lines, i, fence)
			out.WriteString(renderCodeBlock(code, lang))
			i = next
			continue
		}

		// 2. ATX 标题
		if m := markdownHeadingRe.FindStringSubmatch(line); m != nil {
			level := len(m[1])
			text := strings.TrimSpace(strings.TrimRight(m[2], "#"))
			out.WriteString(e.renderHeading(level, text))
			i++
			continue
		}

		// 3. Setext 标题（文字 + === / ---）
		if i+1 < len(lines) && !isHorizontalRule(trimmed) && !isListItemLine(line) && !strings.Contains(line, "|") {
			if m := markdownSetextRe.FindStringSubmatch(lines[i+1]); m != nil {
				level := 1
				if strings.HasPrefix(m[1], "-") {
					level = 2
				}
				out.WriteString(e.renderHeading(level, trimmed))
				i += 2
				continue
			}
		}

		// 4. 分割线
		if isHorizontalRule(trimmed) {
			out.WriteString("<hr />\n")
			i++
			continue
		}

		// 5. 表格
		if i+1 < len(lines) && strings.Contains(line, "|") && isTableDelimiter(lines[i+1]) {
			header := splitTableRow(line)
			aligns, _ := parseTableDelimiter(lines[i+1])
			rows := make([][]string, 0)
			j := i + 2
			for j < len(lines) {
				cell := strings.TrimSpace(lines[j])
				if cell == "" || !strings.Contains(cell, "|") {
					break
				}
				rows = append(rows, splitTableRow(lines[j]))
				j++
			}
			out.WriteString(e.renderTable(header, aligns, rows))
			i = j
			continue
		}

		// 6. 引用块
		if strings.HasPrefix(trimmed, ">") {
			block, next := collectBlockquote(lines, i)
			out.WriteString("<blockquote>\n" + e.blocks(block) + "</blockquote>\n")
			i = next
			continue
		}

		// 7. 列表
		if isListItemLine(line) {
			block, next := collectListBlock(lines, i)
			items := buildListItems(block)
			out.WriteString(e.renderList(items, listBlockIsLoose(block)))
			i = next
			continue
		}

		// 8. 段落
		start := i
		paragraph := make([]string, 0, 4)
		for i < len(lines) {
			current := lines[i]
			currentTrimmed := strings.TrimSpace(current)
			if currentTrimmed == "" {
				break
			}
			if i > start && (isBlockStartLine(current) || (i+1 < len(lines) && isTableDelimiter(lines[i+1]))) {
				break
			}
			paragraph = append(paragraph, current)
			i++
		}
		if len(paragraph) == 0 {
			i = start + 1
			continue
		}
		out.WriteString("<p>" + e.inline(strings.Join(paragraph, "\n")) + "</p>\n")
	}

	return out.String()
}

func (e *markdownEngine) renderHeading(level int, text string) string {
	if level < 1 {
		level = 1
	}
	if level > 6 {
		level = 6
	}

	plain := inlineToPlain(text)
	anchor := uniqueAnchor(e.anchorUsed, plain)
	e.headings = append(e.headings, &markdownTOCNode{Level: level, Text: plain, Anchor: anchor})

	tag := strconv.Itoa(level)
	var b strings.Builder
	b.WriteString("<h" + tag)
	if e.anchorsEnabled {
		b.WriteString(" id=\"" + anchor + "\"")
	}
	b.WriteString(">")
	b.WriteString(e.inline(text))
	b.WriteString("</h" + tag + ">\n")
	return b.String()
}

func (e *markdownEngine) renderTable(header []string, aligns []string, rows [][]string) string {
	cols := len(header)
	for _, row := range rows {
		if len(row) > cols {
			cols = len(row)
		}
	}
	if cols == 0 {
		return ""
	}

	alignOf := func(idx int) string {
		if idx < len(aligns) && aligns[idx] != "" {
			return aligns[idx]
		}
		return "left"
	}

	var b strings.Builder
	b.WriteString("<table>\n<thead>\n<tr>\n")
	for c := 0; c < cols; c++ {
		cell := ""
		if c < len(header) {
			cell = header[c]
		}
		b.WriteString("<th align=\"" + alignOf(c) + "\">" + e.inline(cell) + "</th>\n")
	}
	b.WriteString("</tr>\n</thead>\n<tbody>\n")
	for _, row := range rows {
		b.WriteString("<tr>\n")
		for c := 0; c < cols; c++ {
			cell := ""
			if c < len(row) {
				cell = row[c]
			}
			b.WriteString("<td align=\"" + alignOf(c) + "\">" + e.inline(cell) + "</td>\n")
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</tbody>\n</table>\n")
	return b.String()
}

func (e *markdownEngine) renderList(items []*markdownListItem, loose bool) string {
	if len(items) == 0 {
		return ""
	}

	var b strings.Builder
	if items[0].ordered {
		if items[0].start > 1 {
			b.WriteString("<ol start=\"" + strconv.Itoa(items[0].start) + "\">\n")
		} else {
			b.WriteString("<ol>\n")
		}
	} else {
		b.WriteString("<ul>\n")
	}

	for _, item := range items {
		b.WriteString("<li>")
		content := strings.Join(item.lines, "\n")
		if loose {
			b.WriteString("<p>" + e.inline(content) + "</p>")
		} else {
			b.WriteString(e.inline(content))
		}
		if len(item.children) > 0 {
			b.WriteString(e.renderList(item.children, loose))
		}
		b.WriteString("</li>\n")
	}

	if items[0].ordered {
		b.WriteString("</ol>\n")
	} else {
		b.WriteString("</ul>\n")
	}
	return b.String()
}

// inline 处理行内元素：先转义 HTML，再用占位符保护原子结构，最后应用强调标记。
func (e *markdownEngine) inline(text string) string {
	tokens := make([]string, 0, 8)
	placeholder := func(rendered string) string {
		tokens = append(tokens, rendered)
		return "\x00" + strconv.Itoa(len(tokens)-1) + "\x00"
	}

	// 1. HTML 转义（默认不放行原始 HTML，保证输出安全）
	text = html.EscapeString(text)

	// 2. 硬换行（行尾两个空格或反斜杠）
	text = markdownHardBrRe.ReplaceAllString(text, "<br />\n")

	// 3. 行内代码
	text = markdownCodeSpanRe.ReplaceAllStringFunc(text, func(match string) string {
		groups := markdownCodeSpanRe.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		return placeholder("<code>" + groups[1] + "</code>")
	})

	// 4. 反斜杠转义字符
	text = markdownEscapeRe.ReplaceAllStringFunc(text, func(match string) string {
		groups := markdownEscapeRe.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		return placeholder(groups[1])
	})

	// 5. 全量硬换行模式
	if e.hardBreak {
		text = strings.ReplaceAll(text, "\n", "<br />\n")
	}

	// 6. 图片
	text = markdownImageRe.ReplaceAllStringFunc(text, func(match string) string {
		groups := markdownImageRe.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		alt := groups[1]
		url := sanitizeLinkURL(groups[2])
		if url == "" {
			return placeholder(alt)
		}
		attrs := "src=\"" + url + "\" alt=\"" + alt + "\" loading=\"lazy\""
		if groups[3] != "" {
			attrs += " title=\"" + groups[3] + "\""
		}
		return placeholder("<img " + attrs + " />")
	})

	// 7. 链接
	text = markdownLinkRe.ReplaceAllStringFunc(text, func(match string) string {
		groups := markdownLinkRe.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		label := e.emphasize(groups[1])
		url := sanitizeLinkURL(groups[2])
		if url == "" {
			return placeholder(label)
		}
		attrs := "href=\"" + url + "\" rel=\"noopener noreferrer\""
		if groups[3] != "" {
			attrs += " title=\"" + groups[3] + "\""
		}
		return placeholder("<a " + attrs + ">" + label + "</a>")
	})

	// 8. 自动链接
	text = markdownAutoLinkRe.ReplaceAllStringFunc(text, func(match string) string {
		trimmed := strings.TrimRight(match, ".,;:!?、。，；：！？")
		if trimmed == "" {
			return match
		}
		trailing := match[len(trimmed):]
		href := trimmed
		if !strings.Contains(href, "://") {
			href = "http://" + href
		}
		return placeholder("<a href=\"" + href + "\" rel=\"noopener noreferrer\">" + trimmed + "</a>") + trailing
	})

	// 9. 强调标记
	text = e.emphasize(text)

	// 10. 还原占位符
	return restoreInlineTokens(text, tokens)
}

func (e *markdownEngine) emphasize(text string) string {
	text = applyInlineMarker(text, markdownBoldItalicRe, "<strong><em>", "</em></strong>", false)
	text = applyInlineMarker(text, markdownBoldRe, "<strong>", "</strong>", false)
	text = applyInlineMarker(text, markdownItalicRe, "<em>", "</em>", false)
	text = applyInlineMarker(text, markdownBoldUnderRe, "<strong>", "</strong>", true)
	text = applyInlineMarker(text, markdownItalicUnder, "<em>", "</em>", true)
	text = applyInlineMarker(text, markdownStrikeRe, "<del>", "</del>", false)
	return text
}

// applyInlineMarker 按捕获组精确替换，避免消费掉边界字符导致相邻标记失效。
func applyInlineMarker(src string, re *regexp.Regexp, openTag string, closeTag string, wordBoundary bool) string {
	matches := re.FindAllStringSubmatchIndex(src, -1)
	if len(matches) == 0 {
		return src
	}

	var b strings.Builder
	last := 0
	for _, m := range matches {
		start, end := m[2], m[3]
		if start < 0 || end <= start {
			continue
		}
		if wordBoundary {
			if start > 0 && isWordByte(src[start-1]) {
				continue
			}
			if end < len(src) && isWordByte(src[end]) {
				continue
			}
		}
		if strings.TrimSpace(src[start:end]) == "" {
			continue
		}
		b.WriteString(src[last:start])
		b.WriteString(openTag)
		b.WriteString(src[start:end])
		b.WriteString(closeTag)
		last = end
	}
	b.WriteString(src[last:])
	return b.String()
}

func restoreInlineTokens(src string, tokens []string) string {
	if len(tokens) == 0 {
		return src
	}
	return markdownTokenRe.ReplaceAllStringFunc(src, func(match string) string {
		index, err := strconv.Atoi(strings.Trim(match, "\x00"))
		if err != nil || index < 0 || index >= len(tokens) {
			return match
		}
		return tokens[index]
	})
}

// ---------------------------------------------------------------------------
// 块级辅助函数
// ---------------------------------------------------------------------------

func normalizeMarkdown(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	content = strings.TrimPrefix(content, "\ufeff")
	content = strings.ReplaceAll(content, "\x00", "")

	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "\t") {
			lines[i] = strings.ReplaceAll(line, "\t", "    ")
		}
	}
	return strings.Join(lines, "\n")
}

func parseFence(line string) (fence string, lang string, ok bool) {
	trimmed := strings.TrimSpace(line)

	if strings.HasPrefix(trimmed, "```") {
		n := 0
		for n < len(trimmed) && trimmed[n] == '`' {
			n++
		}
		fields := strings.Fields(strings.TrimSpace(trimmed[n:]))
		if len(fields) > 0 {
			lang = fields[0]
		}
		return strings.Repeat("`", n), lang, true
	}

	if strings.HasPrefix(trimmed, "~~~") {
		n := 0
		for n < len(trimmed) && trimmed[n] == '~' {
			n++
		}
		fields := strings.Fields(strings.TrimSpace(trimmed[n:]))
		if len(fields) > 0 {
			lang = fields[0]
		}
		return strings.Repeat("~", n), lang, true
	}

	return "", "", false
}

func isFenceClose(line string, fence string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, fence) {
		return false
	}
	return strings.Trim(trimmed, fence) == ""
}

func collectFenced(lines []string, start int, fence string) (code string, next int) {
	buf := make([]string, 0, 8)
	i := start + 1
	for i < len(lines) {
		if isFenceClose(lines[i], fence) {
			return strings.Join(buf, "\n"), i + 1
		}
		buf = append(buf, lines[i])
		i++
	}
	return strings.Join(buf, "\n"), i
}

func renderCodeBlock(code string, lang string) string {
	class := ""
	if lang != "" {
		class = " class=\"language-" + html.EscapeString(lang) + "\""
	}
	return "<pre><code" + class + ">" + html.EscapeString(code) + "</code></pre>\n"
}

func isHorizontalRule(s string) bool {
	t := strings.TrimSpace(s)
	if len(t) < 3 {
		return false
	}
	marker := t[0]
	if marker != '-' && marker != '*' && marker != '_' {
		return false
	}
	count := 0
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c == marker {
			count++
			continue
		}
		if c != ' ' && c != '\t' {
			return false
		}
	}
	return count >= 3
}

func parseListItem(line string) (indent int, ordered bool, num int, text string, ok bool) {
	m := markdownListMarkerRe.FindStringSubmatch(line)
	if m == nil {
		return 0, false, 0, "", false
	}
	indent = indentWidth(m[1])
	if m[2] != "" {
		ordered = false
	} else {
		ordered = true
		num, _ = strconv.Atoi(m[3])
	}
	return indent, ordered, num, strings.TrimSpace(m[4]), true
}

func isListItemLine(line string) bool {
	_, _, _, _, ok := parseListItem(line)
	return ok
}

func indentWidth(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' {
			n++
			continue
		}
		break
	}
	return n
}

func isBlockStartLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	if markdownHeadingRe.MatchString(line) {
		return true
	}
	if _, _, ok := parseFence(line); ok {
		return true
	}
	if isHorizontalRule(trimmed) {
		return true
	}
	if strings.HasPrefix(trimmed, ">") {
		return true
	}
	if isListItemLine(line) {
		return true
	}
	return false
}

func collectBlockquote(lines []string, start int) ([]string, int) {
	block := make([]string, 0, 4)
	i := start
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if strings.HasPrefix(trimmed, ">") {
			inner := strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			inner = strings.TrimPrefix(inner, " ")
			block = append(block, inner)
			i++
			continue
		}
		if trimmed == "" || isBlockStartLine(line) {
			break
		}
		block = append(block, trimmed)
		i++
	}
	return block, i
}

func collectListBlock(lines []string, start int) ([]string, int) {
	baseIndent := indentWidth(lines[start])
	block := make([]string, 0, 8)
	i := start

	for i < len(lines) {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			j := i
			for j < len(lines) && strings.TrimSpace(lines[j]) == "" {
				j++
			}
			if j < len(lines) && (indentWidth(lines[j]) > baseIndent || isListItemLine(lines[j])) {
				block = append(block, lines[i:j]...)
				i = j
				continue
			}
			break
		}
		if isListItemLine(line) || indentWidth(line) > baseIndent {
			block = append(block, line)
			i++
			continue
		}
		break
	}
	return block, i
}

func buildListItems(block []string) []*markdownListItem {
	type frame struct {
		indent int
		item   *markdownListItem
	}

	items := make([]*markdownListItem, 0, 4)
	stack := make([]frame, 0, 4)

	for _, line := range block {
		if strings.TrimSpace(line) == "" {
			if len(stack) > 0 {
				current := stack[len(stack)-1].item
				current.lines = append(current.lines, "")
			}
			continue
		}

		indent := indentWidth(line)
		if _, ordered, num, text, ok := parseListItem(line); ok {
			item := &markdownListItem{ordered: ordered, start: num, lines: []string{text}}
			for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
				stack = stack[:len(stack)-1]
			}
			if len(stack) == 0 {
				items = append(items, item)
			} else {
				parent := stack[len(stack)-1].item
				parent.children = append(parent.children, item)
			}
			stack = append(stack, frame{indent: indent, item: item})
			continue
		}

		if len(stack) > 0 {
			current := stack[len(stack)-1].item
			current.lines = append(current.lines, strings.TrimSpace(line))
		}
	}

	return items
}

func listBlockIsLoose(block []string) bool {
	for _, line := range block {
		if strings.TrimSpace(line) == "" {
			return true
		}
	}
	return false
}

func isTableDelimiter(line string) bool {
	_, ok := parseTableDelimiter(line)
	return ok
}

func parseTableDelimiter(line string) ([]string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.Contains(trimmed, "-") {
		return nil, false
	}
	cells := splitTableRow(trimmed)
	if len(cells) == 0 {
		return nil, false
	}

	aligns := make([]string, 0, len(cells))
	for _, cell := range cells {
		cell = strings.TrimSpace(cell)
		if cell == "" || !markdownDelimiterCellRe.MatchString(cell) {
			return nil, false
		}
		left := strings.HasPrefix(cell, ":")
		right := strings.HasSuffix(cell, ":")
		switch {
		case left && right:
			aligns = append(aligns, "center")
		case right:
			aligns = append(aligns, "right")
		default:
			aligns = append(aligns, "left")
		}
	}
	return aligns, true
}

func splitTableRow(line string) []string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "|")
	s = strings.TrimSuffix(s, "|")

	parts := strings.Split(s, "|")
	cells := make([]string, 0, len(parts))
	for _, part := range parts {
		cells = append(cells, strings.TrimSpace(strings.ReplaceAll(part, "\\|", "|")))
	}
	return cells
}

// ---------------------------------------------------------------------------
// 文本 / 统计辅助函数
// ---------------------------------------------------------------------------

func collectHeadings(content string) []*markdownTOCNode {
	headings := make([]*markdownTOCNode, 0, 8)
	used := make(map[string]int)
	inFence := false

	for _, line := range strings.Split(content, "\n") {
		if fence, _, ok := parseFence(line); ok {
			if inFence {
				if isFenceClose(line, fence) {
					inFence = false
				}
				continue
			}
			inFence = true
			continue
		}
		if inFence {
			continue
		}
		m := markdownHeadingRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		level := len(m[1])
		text := inlineToPlain(strings.TrimSpace(strings.TrimRight(m[2], "#")))
		headings = append(headings, &markdownTOCNode{
			Level:  level,
			Text:   text,
			Anchor: uniqueAnchor(used, text),
		})
	}
	return headings
}

func buildTOCTree(flat []*markdownTOCNode) []*markdownTOCNode {
	roots := make([]*markdownTOCNode, 0, 4)
	stack := make([]*markdownTOCNode, 0, len(flat))

	for _, node := range flat {
		node.Children = nil
		for len(stack) > 0 && stack[len(stack)-1].Level >= node.Level {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			roots = append(roots, node)
		} else {
			parent := stack[len(stack)-1]
			parent.Children = append(parent.Children, node)
		}
		stack = append(stack, node)
	}
	return roots
}

func uniqueAnchor(used map[string]int, text string) string {
	slug := slugify(text)
	if slug == "" {
		slug = "section"
	}
	count := used[slug]
	used[slug] = count + 1
	if count == 0 {
		return slug
	}
	return slug + "-" + strconv.Itoa(count+1)
}

func slugify(text string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(text)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func inlineToPlain(text string) string {
	s := text
	s = markdownImageRe.ReplaceAllString(s, "$1")
	s = markdownLinkRe.ReplaceAllString(s, "$1")
	s = markdownCodeSpanRe.ReplaceAllString(s, "$1")
	s = markdownEscapeRe.ReplaceAllString(s, "$1")
	s = strings.ReplaceAll(s, "~~", "")
	s = strings.ReplaceAll(s, "**", "")
	s = strings.ReplaceAll(s, "__", "")
	s = strings.ReplaceAll(s, "`", "")
	s = strings.ReplaceAll(s, "*", "")
	s = strings.ReplaceAll(s, "_", "")
	return strings.TrimSpace(s)
}

func stripBlockPrefix(line string) string {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, ">")
	s = strings.TrimSpace(s)
	if _, _, _, text, ok := parseListItem(s); ok {
		return text
	}
	return s
}

func toPlainText(content string) string {
	lines := strings.Split(content, "\n")
	plain := make([]string, 0, len(lines))
	inFence := false

	for _, line := range lines {
		if fence, _, ok := parseFence(line); ok {
			if inFence {
				if isFenceClose(line, fence) {
					inFence = false
				}
				continue
			}
			inFence = true
			continue
		}
		if inFence {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			plain = append(plain, "")
			continue
		}
		if m := markdownHeadingRe.FindStringSubmatch(line); m != nil {
			plain = append(plain, inlineToPlain(strings.TrimRight(m[2], "#")))
			continue
		}
		plain = append(plain, inlineToPlain(stripBlockPrefix(trimmed)))
	}
	return strings.Join(plain, "\n")
}

func extractTitle(content string) string {
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		if m := markdownHeadingRe.FindStringSubmatch(line); m != nil {
			return truncateRunes(inlineToPlain(strings.TrimRight(m[2], "#")), markdownTitleRunes)
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if _, _, ok := parseFence(line); ok {
			continue
		}
		return truncateRunes(inlineToPlain(stripBlockPrefix(trimmed)), markdownTitleRunes)
	}
	return ""
}

func countWords(text string) int {
	count := 0
	prevBoundary := true

	for _, r := range text {
		if unicode.IsSpace(r) {
			prevBoundary = true
			continue
		}
		if isCJKRune(r) {
			count++
			prevBoundary = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' {
			if prevBoundary {
				count++
			}
			prevBoundary = false
			continue
		}
		prevBoundary = false
	}
	return count
}

func countCodeBlocks(content string) int {
	count := 0
	inFence := false

	for _, line := range strings.Split(content, "\n") {
		fence, _, ok := parseFence(line)
		if !ok {
			continue
		}
		if inFence {
			if isFenceClose(line, fence) {
				inFence = false
			}
			continue
		}
		inFence = true
		count++
	}
	return count
}

func markdownReadMinutes(words int) int {
	if words <= 0 {
		return 1
	}
	minutes := words / markdownWordsPerMinute
	if words%markdownWordsPerMinute != 0 {
		minutes++
	}
	if minutes < 1 {
		minutes = 1
	}
	return minutes
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if max <= 0 || len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}

func sanitizeLinkURL(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(lower, "javascript:") ||
		strings.HasPrefix(lower, "vbscript:") ||
		strings.HasPrefix(lower, "data:") {
		return ""
	}
	return raw
}

func isWordByte(c byte) bool {
	return c == '_' ||
		(c >= '0' && c <= '9') ||
		(c >= 'a' && c <= 'z') ||
		(c >= 'A' && c <= 'Z')
}

func isCJKRune(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) || // CJK 统一表意文字
		(r >= 0x3400 && r <= 0x4DBF) || // 扩展 A
		(r >= 0x3040 && r <= 0x30FF) || // 平假名 / 片假名
		(r >= 0xAC00 && r <= 0xD7AF) || // 韩文音节
		(r >= 0xF900 && r <= 0xFAFF) // 兼容表意文字
}
