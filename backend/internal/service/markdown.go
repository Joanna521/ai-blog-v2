package service

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	// maxMarkdownBytes 单次渲染允许的最大 Markdown 体积（字节），防止超大输入拖垮服务。
	maxMarkdownBytes = 2 * 1024 * 1024
	// defaultExcerptLen 默认摘要长度（按字符数计算）。
	defaultExcerptLen = 160
	// placeholderPrefix 占位符前缀，渲染过程中用于暂存已生成的 HTML 片段，避免被后续规则二次处理。
	placeholderPrefix = "\x00kbph"
	// placeholderSuffix 占位符后缀。
	placeholderSuffix = "\x01"
	// escapedPipe 表格分列时用于保护转义竖线的临时字符。
	escapedPipe = "\x02"
)

// ErrContentTooLarge 表示 Markdown 内容超过允许的最大体积。
var ErrContentTooLarge = errors.New("markdown content exceeds size limit")

// Heading 目录（TOC）条目。
type Heading struct {
	Level int    `json:"level"`
	ID    string `json:"id"`
	Title string `json:"title"`
}

// MarkdownResult Markdown 渲染结果。
type MarkdownResult struct {
	HTML      string    `json:"html"`
	Title     string    `json:"title"`
	Excerpt   string    `json:"excerpt"`
	Toc       []Heading `json:"toc"`
	WordCount int       `json:"word_count"`
}

// MarkdownService Markdown 渲染服务（纯标准库实现，无第三方依赖）。
type MarkdownService struct{}

// NewMarkdownService 创建 Markdown 渲染服务实例。
func NewMarkdownService() *MarkdownService {
	return &MarkdownService{}
}

// defaultMarkdownService 包级默认实例。
var defaultMarkdownService = NewMarkdownService()

// RenderMarkdown 包级便捷方法：渲染 Markdown 并返回完整结果。
func RenderMarkdown(content string) (*MarkdownResult, error) {
	return defaultMarkdownService.Render(content)
}

var (
	reFence         = regexp.MustCompile("^(`{3,}|~{3,})\\s*([A-Za-z0-9_+-]*)\\s*$")
	reHeading       = regexp.MustCompile(`^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	reHr            = regexp.MustCompile(`^\s{0,3}((?:\*\s*){3,}|(?:-\s*){3,}|(?:_\s*){3,})$`)
	reListItem      = regexp.MustCompile(`^(\s*)([-*+]|([0-9]{1,9})[.)])\s+(.*)$`)
	reTaskItem      = regexp.MustCompile(`^\[([ xX])]\s+(.*)$`)
	reInlineCode    = regexp.MustCompile("`([^`]+)`")
	reImage         = regexp.MustCompile(`!\[([^\]]*)]\(([^)\s]+)(?:\s+"([^"]*)")?\)`)
	reLink          = regexp.MustCompile(`\[([^\]]+)]\(([^)\s]+)(?:\s+"([^"]*)")?\)`)
	reAutoLink      = regexp.MustCompile(`(?:<|&lt;)((?:https?|ftp)://[^\s>&]+)(?:>|&gt;)`)
	reStrongStar    = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	reStrongUnd     = regexp.MustCompile(`__([^_]+)__`)
	reEmphasis      = regexp.MustCompile(`\*([^*]+)\*`)
	reDel           = regexp.MustCompile(`~~([^~]+)~~`)
	reTableSep      = regexp.MustCompile(`^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$`)
	reTag           = regexp.MustCompile(`<[^>]*>`)
	reSpaces        = regexp.MustCompile(`\s+`)
	reHeadingPrefix = regexp.MustCompile(`^\s{0,3}#{1,6}\s+`)
	reListPrefix    = regexp.MustCompile(`^\s*(?:[-*+]|[0-9]{1,9}[.)])\s+(?:\[[ xX]]\s+)?`)
	reQuotePrefix   = regexp.MustCompile(`^\s{0,3}>\s?`)
)

// Render 渲染 Markdown，返回 HTML、标题、摘要、目录与字数统计。
func (s *MarkdownService) Render(content string) (*MarkdownResult, error) {
	if len(content) > maxMarkdownBytes {
		return nil, ErrContentTooLarge
	}

	normalized := normalizeMarkdown(content)
	ctx := newRenderContext()
	html := s.renderBlocks(splitLines(normalized), ctx)

	result := &MarkdownResult{
		HTML:      strings.TrimSpace(html),
		Title:     ExtractTitle(normalized),
		Excerpt:   s.BuildExcerpt(normalized, defaultExcerptLen),
		Toc:       ctx.headings,
		WordCount: CountWords(normalized),
	}
	if result.Toc == nil {
		result.Toc = []Heading{}
	}
	return result, nil
}

// RenderHTML 只返回渲染后的 HTML 字符串。
func (s *MarkdownService) RenderHTML(content string) (string, error) {
	result, err := s.Render(content)
	if err != nil {
		return "", err
	}
	return result.HTML, nil
}

// BuildExcerpt 生成纯文本摘要，maxLen <= 0 时使用默认长度。
func (s *MarkdownService) BuildExcerpt(content string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = defaultExcerptLen
	}
	plain := ToPlainText(content)
	runes := []rune(plain)
	if len(runes) <= maxLen {
		return plain
	}
	return string(runes[:maxLen]) + "…"
}

// ---------------------------------------------------------------------------
// 渲染上下文
// ---------------------------------------------------------------------------

type renderContext struct {
	placeholders []string
	headings     []Heading
	usedIDs      map[string]int
}

func newRenderContext() *renderContext {
	return &renderContext{usedIDs: make(map[string]int)}
}

func (c *renderContext) addPlaceholder(html string) string {
	c.placeholders = append(c.placeholders, html)
	return placeholderPrefix + strconv.Itoa(len(c.placeholders)-1) + placeholderSuffix
}

func (c *renderContext) restorePlaceholders(text string) string {
	for {
		start := strings.Index(text, placeholderPrefix)
		if start < 0 {
			return text
		}
		offset := strings.IndexByte(text[start:], placeholderSuffix[0])
		if offset < 0 {
			return text
		}
		end := start + offset + 1
		indexText := text[start+len(placeholderPrefix) : end-1]
		idx, err := strconv.Atoi(indexText)
		if err != nil || idx < 0 || idx >= len(c.placeholders) {
			text = text[:start] + text[end:]
			continue
		}
		text = text[:start] + c.placeholders[idx] + text[end:]
	}
}

// inline 渲染行内元素（输入为已做 HTML 转义的文本）。
func (c *renderContext) inline(src string) string {
	text := escapeHTML(src)
	text = c.renderInlineCode(text)
	text = c.renderImages(text)
	text = c.renderLinks(text)
	text = c.renderAutoLinks(text)
	text = c.renderStrike(text)
	text = c.renderStrong(text)
	text = renderEmphasis(text)
	return c.restorePlaceholders(text)
}

func (c *renderContext) renderInlineCode(text string) string {
	return reInlineCode.ReplaceAllStringFunc(text, func(match string) string {
		groups := reInlineCode.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		return c.addPlaceholder("<code>" + groups[1] + "</code>")
	})
}

func (c *renderContext) renderImages(text string) string {
	return reImage.ReplaceAllStringFunc(text, func(match string) string {
		groups := reImage.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		alt := groups[1]
		url := sanitizeURL(groups[2])
		if url == "" {
			return c.addPlaceholder(alt)
		}
		title := ""
		if groups[3] != "" {
			title = " title=\"" + escapeAttrValue(groups[3]) + "\""
		}
		return c.addPlaceholder("<img src=\"" + url + "\" alt=\"" + escapeAttrValue(alt) + "\"" + title + " />")
	})
}

func (c *renderContext) renderLinks(text string) string {
	return reLink.ReplaceAllStringFunc(text, func(match string) string {
		groups := reLink.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		label := groups[1]
		url := sanitizeURL(groups[2])
		if url == "" {
			return c.addPlaceholder(label)
		}
		title := ""
		if groups[3] != "" {
			title = " title=\"" + escapeAttrValue(groups[3]) + "\""
		}
		return c.addPlaceholder("<a href=\"" + url + "\" target=\"_blank\" rel=\"noopener noreferrer\"" + title + ">" + label + "</a>")
	})
}

func (c *renderContext) renderAutoLinks(text string) string {
	return reAutoLink.ReplaceAllStringFunc(text, func(match string) string {
		groups := reAutoLink.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		url := sanitizeURL(groups[1])
		if url == "" {
			return match
		}
		return c.addPlaceholder("<a href=\"" + url + "\" target=\"_blank\" rel=\"noopener noreferrer\">" + url + "</a>")
	})
}

func (c *renderContext) renderStrike(text string) string {
	return reDel.ReplaceAllString(text, "<del>$1</del>")
}

func (c *renderContext) renderStrong(text string) string {
	text = reStrongStar.ReplaceAllString(text, "<strong>$1</strong>")
	return reStrongUnd.ReplaceAllString(text, "<strong>$1</strong>")
}

func (c *renderContext) renderHeading(level int, title string) string {
	body := c.inline(title)
	id := c.uniqueID(slugify(plainText(body)))
	c.headings = append(c.headings, Heading{Level: level, ID: id, Title: plainText(body)})
	return fmt.Sprintf("<h%d id=\"%s\">%s</h%d>\n", level, id, body, level)
}

func (c *renderContext) uniqueID(base string) string {
	if base == "" {
		base = "section"
	}
	count, ok := c.usedIDs[base]
	if !ok {
		c.usedIDs[base] = 1
		return base
	}
	c.usedIDs[base] = count + 1
	return base + "-" + strconv.Itoa(count+1)
}

// ---------------------------------------------------------------------------
// 块级渲染
// ---------------------------------------------------------------------------

func (s *MarkdownService) renderBlocks(lines []string, ctx *renderContext) string {
	var out []string
	i := 0
	for i < len(lines) {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			i++
			continue
		}

		// 围栏代码块
		if _, lang, ok := matchFence(trimmed); ok {
			var body []string
			i++
			for i < len(lines) {
				if _, _, isClose := matchFence(strings.TrimSpace(lines[i])); isClose {
					i++
					break
				}
				body = append(body, lines[i])
				i++
			}
			out = append(out, renderCodeBlock(strings.Join(body, "\n"), lang))
			continue
		}

		// 标题
		if level, title, ok := matchHeading(line); ok {
			out = append(out, ctx.renderHeading(level, title))
			continue
		}

		// 水平线
		if isHorizontalRule(trimmed) {
			out = append(out, "<hr />")
			i++
			continue
		}

		// 引用块
		if strings.HasPrefix(trimmed, ">") {
			var body []string
			for i < len(lines) {
				cur := strings.TrimSpace(lines[i])
				if strings.HasPrefix(cur, ">") {
					body = append(body, reQuotePrefix.ReplaceAllString(cur, ""))
					i++
					continue
				}
				if cur == "" {
					break
				}
				body = append(body, cur)
				i++
			}
			out = append(out, "<blockquote>\n"+s.renderBlocks(body, ctx)+"</blockquote>\n")
			continue
		}

		// 表格
		if i+1 < len(lines) && strings.Contains(line, "|") && isTableSeparator(lines[i+1]) {
			header := line
			sep := lines[i+1]
			var rows []string
			j := i + 2
			for j < len(lines) {
				cur := strings.TrimSpace(lines[j])
				if cur == "" || !strings.Contains(cur, "|") {
					break
				}
				rows = append(rows, cur)
				j++
			}
			out = append(out, renderTable(header, sep, rows, ctx))
			i = j
			continue
		}

		// 列表（支持嵌套与任务列表）
		if _, ok := matchListItem(line); ok {
			var block []string
			for i < len(lines) {
				cur := lines[i]
				if strings.TrimSpace(cur) == "" {
					if i+1 < len(lines) && isListContinuation(lines[i+1]) {
						block = append(block, "")
						i++
						continue
					}
					break
				}
				if !isListContinuation(cur) {
					break
				}
				block = append(block, cur)
				i++
			}
			nodes := buildListNodes(block)
			if len(nodes) > 0 {
				out = append(out, renderList(nodes, ctx))
			}
			continue
		}

		// 普通段落
		paragraph := []string{line}
		i++
		for i < len(lines) {
			cur := lines[i]
			if isBlockBoundary(cur, lines, i) {
				break
			}
			paragraph = append(paragraph, cur)
			i++
		}
		out = append(out, renderParagraph(paragraph, ctx))
	}
	return strings.Join(out, "")
}

func isBlockBoundary(line string, lines []string, index int) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return true
	}
	if _, _, ok := matchFence(trimmed); ok {
		return true
	}
	if _, _, ok := matchHeading(line); ok {
		return true
	}
	if isHorizontalRule(trimmed) {
		return true
	}
	if strings.HasPrefix(trimmed, ">") {
		return true
	}
	if _, ok := matchListItem(line); ok {
		return true
	}
	if index+1 < len(lines) && strings.Contains(line, "|") && isTableSeparator(lines[index+1]) {
		return true
	}
	return false
}

func renderCodeBlock(code string, lang string) string {
	attrs := ""
	if lang != "" {
		attrs = " class=\"language-" + lang + "\""
	}
	return "<pre><code" + attrs + ">" + escapeHTML(code) + "</code></pre>\n"
}

func renderParagraph(lines []string, ctx *renderContext) string {
	var b strings.Builder
	for idx, line := range lines {
		hardBreak := strings.HasSuffix(line, "  ")
		text := strings.TrimRight(line, " ")
		rendered := ctx.inline(text)
		if hardBreak {
			rendered += "<br />"
		}
		b.WriteString(rendered)
		if idx < len(lines)-1 {
			b.WriteString("\n")
		}
	}
	return b.String() + "\n"
}

// ---------------------------------------------------------------------------
// 列表
// ---------------------------------------------------------------------------

type listEntry struct {
	indent  int
	ordered bool
	start   int
	text    string
}

type listNode struct {
	ordered  bool
	start    int
	task     bool
	done     bool
	text     string
	children []*listNode
}

func buildListNodes(lines []string) []*listNode {
	var roots []*listNode
	type frame struct {
		node   *listNode
		indent int
	}
	var stack []frame

	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		entry, ok := matchListItem(line)
		if !ok {
			if len(stack) > 0 {
				last := stack[len(stack)-1].node
				last.text += " " + strings.TrimSpace(line)
			}
			continue
		}

		node := &listNode{ordered: entry.ordered, start: entry.start, text: entry.text}
		if groups := reTaskItem.FindStringSubmatch(node.text); groups != nil {
			node.task = true
			node.done = groups[1] != " "
			node.text = groups[2]
		}

		for len(stack) > 0 && stack[len(stack)-1].indent >= entry.indent {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			roots = append(roots, node)
		} else {
			parent := stack[len(stack)-1].node
			parent.children = append(parent.children, node)
		}
		stack = append(stack, frame{node: node, indent: entry.indent})
	}
	return roots
}

func renderList(nodes []*listNode, ctx *renderContext) string {
	if len(nodes) == 0 {
		return ""
	}
	var b strings.Builder
	ordered := nodes[0].ordered
	if ordered {
		if nodes[0].start > 1 {
			b.WriteString("<ol start=\"" + strconv.Itoa(nodes[0].start) + "\">")
		} else {
			b.WriteString("<ol>")
		}
	} else {
		b.WriteString("<ul>")
	}

	for _, node := range nodes {
		b.WriteString("<li")
		if node.task {
			b.WriteString(" class=\"task-list-item\"")
		}
		b.WriteString(">")
		if node.task {
			if node.done {
				b.WriteString("<input type=\"checkbox\" checked=\"checked\" disabled=\"disabled\" /> ")
			} else {
				b.WriteString("<input type=\"checkbox\" disabled=\"disabled\" /> ")
			}
		}
		b.WriteString(ctx.inline(node.text))
		if len(node.children) > 0 {
			b.WriteString(renderList(node.children, ctx))
		}
		b.WriteString("</li>")
	}

	if ordered {
		b.WriteString("</ol>")
	} else {
		b.WriteString("</ul>")
	}
	return b.String() + "\n"
}

// ---------------------------------------------------------------------------
// 表格
// ---------------------------------------------------------------------------

func renderTable(header string, sep string, rows []string, ctx *renderContext) string {
	headerCells := splitTableRow(header)
	aligns := parseAlignments(sep)
	colCount := len(headerCells)

	alignAttr := func(index int) string {
		if index < len(aligns) && aligns[index] != "" {
			return " style=\"text-align:" + aligns[index] + "\""
		}
		return ""
	}

	var b strings.Builder
	b.WriteString("<table>\n<thead>\n<tr>\n")
	for i, cell := range headerCells {
		b.WriteString("<th" + alignAttr(i) + ">" + ctx.inline(cell) + "</th>\n")
	}
	b.WriteString("</tr>\n</thead>\n<tbody>\n")
	for _, row := range rows {
		cells := splitTableRow(row)
		b.WriteString("<tr>\n")
		for i := 0; i < colCount; i++ {
			cell := ""
			if i < len(cells) {
				cell = cells[i]
			}
			b.WriteString("<td" + alignAttr(i) + ">" + ctx.inline(cell) + "</td>\n")
		}
		b.WriteString("</tr>\n")
	}
	b.WriteString("</tbody>\n</table>\n")
	return b.String()
}

func splitTableRow(line string) []string {
	text := strings.ReplaceAll(line, "\\|", escapedPipe)
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "|")
	text = strings.TrimSuffix(text, "|")
	parts := strings.Split(text, "|")
	cells := make([]string, 0, len(parts))
	for _, part := range parts {
		cells = append(cells, strings.TrimSpace(strings.ReplaceAll(part, escapedPipe, "|")))
	}
	return cells
}

func parseAlignments(sep string) []string {
	cells := splitTableRow(sep)
	aligns := make([]string, len(cells))
	for i, cell := range cells {
		cell = strings.TrimSpace(cell)
		left := strings.HasPrefix(cell, ":")
		right := strings.HasSuffix(cell, ":")
		switch {
		case left && right:
			aligns[i] = "center"
		case right:
			aligns[i] = "right"
		case left:
			aligns[i] = "left"
		default:
			aligns[i] = ""
		}
	}
	return aligns
}

// ---------------------------------------------------------------------------
// 行内强调
// ---------------------------------------------------------------------------

func renderEmphasis(text string) string {
	text = reEmphasis.ReplaceAllString(text, "<em>$1</em>")
	return renderUnderscoreEmphasis(text)
}

// renderUnderscoreEmphasis 处理 _斜体_ ，要求下划线位于单词边界，避免破坏 snake_case 单词。
func renderUnderscoreEmphasis(text string) string {
	runes := []rune(text)
	var b strings.Builder
	b.Grow(len(text) + 16)
	for i := 0; i < len(runes); i++ {
		if runes[i] != '_' || (i > 0 && isWordRune(runes[i-1])) {
			b.WriteRune(runes[i])
			continue
		}
		end := -1
		for j := i + 1; j < len(runes); j++ {
			if runes[j] == '_' {
				end = j
				break
			}
		}
		if end > i+1 && isNotSpaceRune(runes[i+1]) && isNotSpaceRune(runes[end-1]) &&
			(end+1 >= len(runes) || !isWordRune(runes[end+1])) {
			b.WriteString("<em>")
			b.WriteString(string(runes[i+1 : end]))
			b.WriteString("</em>")
			i = end
			continue
		}
		b.WriteRune(runes[i])
	}
	return b.String()
}

// ---------------------------------------------------------------------------
// 匹配辅助
// ---------------------------------------------------------------------------

func matchFence(line string) (string, string, bool) {
	groups := reFence.FindStringSubmatch(line)
	if groups == nil {
		return "", "", false
	}
	return groups[1], groups[2], true
}

func matchHeading(line string) (int, string, bool) {
	groups := reHeading.FindStringSubmatch(line)
	if groups == nil {
		return 0, "", false
	}
	return len(groups[1]), strings.TrimSpace(groups[2]), true
}

func matchListItem(line string) (listEntry, bool) {
	groups := reListItem.FindStringSubmatch(line)
	if groups == nil {
		return listEntry{}, false
	}
	entry := listEntry{indent: len(groups[1]), text: groups[4]}
	if groups[3] != "" {
		entry.ordered = true
		entry.start, _ = strconv.Atoi(groups[3])
		if entry.start <= 0 {
			entry.start = 1
		}
	}
	return entry, true
}

func isHorizontalRule(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	return reHr.MatchString(trimmed)
}

func isTableSeparator(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || !strings.Contains(trimmed, "-") {
		return false
	}
	return reTableSep.MatchString(trimmed)
}

func isListContinuation(line string) bool {
	if strings.TrimSpace(line) == "" {
		return false
	}
	if _, ok := matchListItem(line); ok {
		return true
	}
	return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
}

// ---------------------------------------------------------------------------
// 公共工具
// ---------------------------------------------------------------------------

// ExtractTitle 提取文档标题：优先取第一个标题，否则取第一行非空文本。
func ExtractTitle(content string) string {
	normalized := normalizeMarkdown(content)
	lines := splitLines(normalized)

	for _, line := range lines {
		if _, title, ok := matchHeading(line); ok {
			return strings.TrimSpace(title)
		}
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if _, _, ok := matchFence(trimmed); ok {
			continue
		}
		return trimmed
	}
	return ""
}

// ToPlainText 将 Markdown 转换为纯文本（用于摘要、SEO description 等场景）。
func ToPlainText(content string) string {
	var kept []string
	inFence := false
	for _, line := range splitLines(normalizeMarkdown(content)) {
		if _, _, ok := matchFence(strings.TrimSpace(line)); ok {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		kept = append(kept, line)
	}

	text := strings.Join(kept, "\n")
	text = reImage.ReplaceAllString(text, "")
	text = reLink.ReplaceAllString(text, "$1")
	text = reAutoLink.ReplaceAllString(text, "$1")

	lines := splitLines(text)
	for i, line := range lines {
		line = reQuotePrefix.ReplaceAllString(line, "")
		line = reHeadingPrefix.ReplaceAllString(line, "")
		line = reListPrefix.ReplaceAllString(line, "")
		lines[i] = strings.TrimSpace(line)
	}
	text = strings.Join(lines, "\n")

	text = strings.NewReplacer("**", "", "__", "", "~~", "", "`", "", "*", "").Replace(text)
	text = reSpaces.ReplaceAllString(text, " ")
	return strings.TrimSpace(text)
}

// CountWords 统计字数：中日韩字符按字计，拉丁词按词计。
func CountWords(content string) int {
	plain := ToPlainText(content)
	count := 0
	inWord := false
	for _, r := range plain {
		if isCJK(r) {
			count++
			inWord = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' {
			if !inWord {
				count++
				inWord = true
			}
			continue
		}
		inWord = false
	}
	return count
}

// ---------------------------------------------------------------------------
// 基础工具函数
// ---------------------------------------------------------------------------

func normalizeMarkdown(content string) string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")
	content = strings.ReplaceAll(content, "\t", "    ")
	return content
}

func splitLines(content string) []string {
	return strings.Split(content, "\n")
}

func escapeHTML(s string) string {
	if !strings.ContainsAny(s, "&<>") {
		return s
	}
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		switch r {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func escapeAttrValue(value string) string {
	return strings.ReplaceAll(value, "\"", "&quot;")
}

func unescapeHTML(s string) string {
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", "\"", "&#39;", "'", "&amp;", "&").Replace(s)
}

func plainText(text string) string {
	return strings.TrimSpace(unescapeHTML(reTag.ReplaceAllString(text, "")))
}

// sanitizeURL 过滤危险协议与属性注入字符，返回空串表示该链接不可用。
func sanitizeURL(raw string) string {
	url := strings.TrimSpace(raw)
	url = strings.ReplaceAll(url, "\"", "")
	url = strings.ReplaceAll(url, "'", "")
	url = strings.ReplaceAll(url, "\n", "")
	url = strings.ReplaceAll(url, "\t", "")
	url = strings.ReplaceAll(url, " ", "%20")

	lower := strings.ToLower(url)
	switch {
	case strings.HasPrefix(lower, "javascript:"),
		strings.HasPrefix(lower, "vbscript:"),
		strings.HasPrefix(lower, "file:"),
		(strings.HasPrefix(lower, "data:") && !strings.HasPrefix(lower, "data:image/")):
		return ""
	}
	return url
}

func slugify(title string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(title) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			lastDash = false
		case r == ' ' || r == '-' || r == '_' || r == '.' || r == ',':
			if !lastDash && b.Len() > 0 {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return "section"
	}
	return slug
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func isNotSpaceRune(r rune) bool {
	return !unicode.IsSpace(r) && r != '_'
}

func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0xAC00 && r <= 0xD7AF)
}
