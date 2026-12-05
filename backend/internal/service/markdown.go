// Package service 提供 Markdown 渲染能力：把博客正文（Markdown 文本）转换为
// 可直接注入页面的 HTML，并支持标题锚点、目录（TOC）、纯文本摘要、字数统计等衍生数据。
//
// 该实现不依赖任何第三方库；默认对原始 HTML 做转义，避免 XSS。
package service

import (
	"errors"
	"fmt"
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// ErrEmptyMarkdown 表示传入的 Markdown 内容为空。
var ErrEmptyMarkdown = errors.New("markdown content is empty")

// TOCItem 描述文档目录（TOC）中的一个标题项。
type TOCItem struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
	Slug  string `json:"slug"`
	HTML  string `json:"html"`
}

// MarkdownOptions 用于控制 Markdown 渲染行为。
type MarkdownOptions struct {
	// AllowRawHTML 为 true 时保留原始 HTML 标签，否则全部转义。
	AllowRawHTML bool
	// SanitizeRawHTML 在保留原始 HTML 时过滤脚本、事件属性等危险内容。
	SanitizeRawHTML bool
	// HeadingIDs 是否为标题生成锚点 id。
	HeadingIDs bool
	// TocMaxLevel 目录收集的最大标题层级，取值 1-6。
	TocMaxLevel int
	// HardLineBreak 是否把段落内的软换行渲染为 <br />。
	HardLineBreak bool
	// GFMTable 是否支持表格语法。
	GFMTable bool
	// GFMStrikethrough 是否支持 ~~删除线~~。
	GFMStrikethrough bool
	// GFMTaskList 是否支持 - [x] 任务列表。
	GFMTaskList bool
	// AutoLink 是否自动识别裸链接。
	AutoLink bool
	// CodeClassPrefix 代码块 class 前缀，例如 language-。
	CodeClassPrefix string
	// LinkTarget 链接的 target 属性，留空表示不输出。
	LinkTarget string
	// LinkRel 链接的 rel 属性，留空表示不输出。
	LinkRel string
}

// DefaultMarkdownOptions 返回推荐的默认配置（安全优先）。
func DefaultMarkdownOptions() MarkdownOptions {
	return MarkdownOptions{
		AllowRawHTML:      false,
		SanitizeRawHTML:   true,
		HeadingIDs:        true,
		TocMaxLevel:       3,
		HardLineBreak:     false,
		GFMTable:          true,
		GFMStrikethrough:  true,
		GFMTaskList:       true,
		AutoLink:          true,
		CodeClassPrefix:   "language-",
		LinkTarget:        "",
		LinkRel:           "noopener noreferrer",
	}
}

// MarkdownService 是一个零依赖的 Markdown 渲染服务，可并发复用（渲染过程无共享可变状态）。
type MarkdownService struct {
	opts MarkdownOptions
}

// NewMarkdownService 使用默认配置创建渲染服务。
func NewMarkdownService() *MarkdownService {
	return &MarkdownService{opts: DefaultMarkdownOptions()}
}

// NewMarkdownServiceWithOptions 使用自定义配置创建渲染服务，零值字段会被归一化。
func NewMarkdownServiceWithOptions(opts MarkdownOptions) *MarkdownService {
	if opts.CodeClassPrefix == "" {
		opts.CodeClassPrefix = "language-"
	}
	if opts.TocMaxLevel <= 0 || opts.TocMaxLevel > 6 {
		opts.TocMaxLevel = 3
	}
	return &MarkdownService{opts: opts}
}

// Options 返回当前生效的配置副本。
func (s *MarkdownService) Options() MarkdownOptions {
	return s.opts
}

// Render 把 Markdown 渲染为 HTML 字符串。
func (s *MarkdownService) Render(src string) (string, error) {
	out, _, err := s.RenderWithTOC(src)
	return out, err
}

// RenderWithTOC 渲染 HTML 的同时返回标题目录。
func (s *MarkdownService) RenderWithTOC(src string) (string, []TOCItem, error) {
	normalized := normalizeNewlines(src)
	if strings.TrimSpace(normalized) == "" {
		return "", nil, ErrEmptyMarkdown
	}

	lines := strings.Split(normalized, "\n")
	content, refs := extractReferenceDefinitions(lines)

	st := &renderState{
		svc:      s,
		refs:     refs,
		slugUsed: make(map[string]int),
	}

	body, err := st.renderBlocks(content)
	if err != nil {
		return "", nil, err
	}

	return strings.TrimSpace(body), st.toc, nil
}

// ExtractTitle 从 Markdown 中提取标题（优先 front-matter 的 title，其次一级标题）。
func (s *MarkdownService) ExtractTitle(src string) string {
	lines := strings.Split(normalizeNewlines(src), "\n")
	limit := len(lines)
	if limit > 40 {
		limit = 40
	}

	for i := 0; i < limit; i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if m := frontTitleRe.FindStringSubmatch(line); m != nil {
			return strings.TrimSpace(m[1])
		}
		if m := headingRe.FindStringSubmatch(line); m != nil {
			text := strings.TrimRight(strings.TrimSpace(m[2]), "#")
			return strings.TrimSpace(stripMarkdownMarks(text))
		}
		if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "===") {
			continue
		}
		return truncate(stripMarkdownMarks(line), 120)
	}
	return ""
}

// PlainText 返回去掉 Markdown 标记后的纯文本。
func (s *MarkdownService) PlainText(src string) string {
	lines := strings.Split(normalizeNewlines(src), "\n")
	kept := make([]string, 0, len(lines))
	inFence := false
	replacer := strings.NewReplacer("`", "", "**", "", "__", "", "~~", "", "*", "", "_", "", "#", "")

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			kept = append(kept, line)
			continue
		}

		text := line
		if m := quoteRe.FindStringSubmatch(text); m != nil {
			text = m[1]
		}
		if m := listRe.FindStringSubmatch(text); m != nil {
			text = m[4]
		}
		text = imageRe.ReplaceAllString(text, "$1")
		text = linkRe.ReplaceAllString(text, "$1")
		text = htmlTagRe.ReplaceAllString(text, "")
		text = replacer.Replace(text)
		kept = append(kept, text)
	}

	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// Excerpt 返回指定长度（按 rune 计）的纯文本摘要，maxRunes <= 0 时使用 160。
func (s *MarkdownService) Excerpt(src string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = 160
	}
	plain := strings.Join(strings.Fields(s.PlainText(src)), " ")
	if plain == "" {
		return ""
	}
	return truncate(plain, maxRunes)
}

// WordCount 统计正文字数：中日韩字符按字计，拉丁文本按单词计。
func (s *MarkdownService) WordCount(src string) int {
	plain := s.PlainText(src)
	count := 0
	inWord := false
	for _, r := range plain {
		if isCJKRune(r) {
			count++
			inWord = false
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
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

// ReadingMinutes 估算阅读时长（分钟），按 400 字/分钟计算，最少 1 分钟。
func (s *MarkdownService) ReadingMinutes(src string) int {
	words := s.WordCount(src)
	if words <= 0 {
		return 1
	}
	minutes := words / 400
	if words%400 != 0 {
		minutes++
	}
	if minutes < 1 {
		minutes = 1
	}
	return minutes
}

// defaultMarkdownService 是包级默认实例，供便捷函数使用。
var defaultMarkdownService = NewMarkdownService()

// MarkdownToHTML 使用默认配置渲染 Markdown，出错时返回空字符串。
func MarkdownToHTML(src string) string {
	out, _ := defaultMarkdownService.Render(src)
	return out
}

// RenderMarkdown 使用默认配置渲染 Markdown。
func RenderMarkdown(src string) (string, error) {
	return defaultMarkdownService.Render(src)
}

// MarkdownTOC 使用默认配置渲染 Markdown 并返回标题目录。
func MarkdownTOC(src string) ([]TOCItem, error) {
	_, toc, err := defaultMarkdownService.RenderWithTOC(src)
	return toc, err
}

var (
	fenceOpenRe   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})[ \t]*(.*)$")
	fenceCloseRe  = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})[ \t]*$")
	headingRe     = regexp.MustCompile("^ {0,3}(#{1,6})[ \t]+(.*)$")
	setextRe      = regexp.MustCompile("^ {0,3}(=+|-+)[ \t]*$")
	quoteRe       = regexp.MustCompile("^ {0,3}>[ \t]?(.*)$")
	listRe        = regexp.MustCompile("^( *)([-*+]|[0-9]+[.)])([ \t]+(.*))?$")
	tableSepRe    = regexp.MustCompile("^\\|?[ \t]*:?-+:?[ \t]*(\\|[ \t]*:?-+:?[ \t]*)*\\|?[ \t]*$")
	htmlBlockRe   = regexp.MustCompile("^ {0,3}</?[A-Za-z!/?]")
	refDefRe      = regexp.MustCompile("^ {0,3}\\[([^\\]]+)\\]:[ \t]*<?([^\\s>]+)>?(?:[ \t]+[\"'(](.+?)[\"')])?[ \t]*$")
	escapeCharRe  = regexp.MustCompile("\\\\([!\"#$%'()*+\\-./:;?@\\[\\]^_`{|}~-])")
	imageRe       = regexp.MustCompile("!\\[([^\\]]*)\\]\\(([^)\\s]+)(?:[ \t]+\"([^\"]*)\")?\\)")
	linkRe        = regexp.MustCompile("\\[([^\\]]+)\\]\\(([^)\\s]+)(?:[ \t]+\"([^\"]*)\")?\\)")
	autoLinkRe    = regexp.MustCompile("(^|[^\"'>=\\w])((?:https?://|www\\.)[^\\s<]+)")
	strongRe      = regexp.MustCompile("(?s)\\*\\*(.+?)\\*\\*")
	strongUnderRe = regexp.MustCompile("(^|[^A-Za-z0-9_])__(.+?)__($|[^A-Za-z0-9_])")
	strikeRe      = regexp.MustCompile("(?s)~~(.+?)~~")
	emRe          = regexp.MustCompile("(?s)\\*([^*]+?)\\*")
	emUnderRe     = regexp.MustCompile("(^|[^A-Za-z0-9_])_([^_]+?)_($|[^A-Za-z0-9_])")
	placeholderRe = regexp.MustCompile("\x00[0-9]+\x00")
	htmlTagRe     = regexp.MustCompile("<[^>]*>")
	paragraphRe   = regexp.MustCompile("(?s)<p>(.*?)</p>[ \t]*\n?")
	eventAttrRe   = regexp.MustCompile("(?is)\\son[a-zA-Z]+\\s*=\\s*(\"[^\"]*\"|'[^']*'|[^\\s>]+)")
	jsURLAttrRe   = regexp.MustCompile("(?is)(href|src)\\s*=\\s*(\"|')?\\s*(javascript:|vbscript:|data:text/html)[^\"'>]*")
	frontTitleRe  = regexp.MustCompile("(?i)^title:[ \t]*['\"]?(.+?)['\"]?[ \t]*$")
)

// dangerousTags 是在保留原始 HTML 时需要剔除的标签。
var dangerousTags = []string{"script", "style", "iframe", "object", "embed", "form", "base", "link", "meta"}

var (
	dangerBlockRes = buildDangerBlockRegexes()
	dangerTagRes   = buildDangerTagRegexes()
)

func buildDangerBlockRegexes() []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(dangerousTags))
	for _, tag := range dangerousTags {
		out = append(out, regexp.MustCompile("(?is)<\\s*"+tag+"[^>]*>.*?<\\s*/\\s*"+tag+"\\s*>"))
	}
	return out
}

func buildDangerTagRegexes() []*regexp.Regexp {
	out := make([]*regexp.Regexp, 0, len(dangerousTags))
	for _, tag := range dangerousTags {
		out = append(out, regexp.MustCompile("(?is)<\\s*/?\\s*"+tag+"[^>]*>"))
	}
	return out
}

// refLink 是引用式链接定义。
type refLink struct {
	url   string
	title string
}

// renderState 保存一次渲染过程中的上下文。
type renderState struct {
	svc      *MarkdownService
	refs     map[string]refLink
	toc      []TOCItem
	slugUsed map[string]int
}

// ---------- 块级渲染 ----------

func (st *renderState) renderBlocks(lines []string) (string, error) {
	var sb strings.Builder

	for i := 0; i < len(lines); {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			i++
			continue
		}

		if m := fenceOpenRe.FindStringSubmatch(line); m != nil {
			next, block := st.svc.renderFencedCode(lines, i, m[1], m[2])
			sb.WriteString(block)
			i = next
			continue
		}

		if isHorizontalRule(line) {
			sb.WriteString("<hr />\n")
			i++
			continue
		}

		if m := headingRe.FindStringSubmatch(line); m != nil {
			text := strings.TrimRight(strings.TrimSpace(m[2]), "#")
			sb.WriteString(st.renderHeading(len(m[1]), text))
			i++
			continue
		}

		if i+1 < len(lines) && setextRe.MatchString(lines[i+1]) && !listRe.MatchString(line) && !strings.Contains(line, "|") {
			level := 2
			if strings.HasPrefix(strings.TrimSpace(lines[i+1]), "=") {
				level = 1
			}
			sb.WriteString(st.renderHeading(level, strings.TrimSpace(line)))
			i += 2
			continue
		}

		if quoteRe.MatchString(line) {
			inner, next := collectQuote(lines, i)
			sub, err := st.renderBlocks(inner)
			if err != nil {
				return "", err
			}
			sb.WriteString("<blockquote>\n" + sub + "</blockquote>\n")
			i = next
			continue
		}

		if listRe.MatchString(line) {
			next, block := st.renderList(lines, i)
			sb.WriteString(block)
			i = next
			continue
		}

		if st.svc.opts.GFMTable && i+1 < len(lines) && strings.Contains(line, "|") && tableSepRe.MatchString(strings.TrimSpace(lines[i+1])) {
			next, block := st.renderTable(lines, i)
			sb.WriteString(block)
			i = next
			continue
		}

		if htmlBlockRe.MatchString(line) {
			next, block := st.renderRawHTML(lines, i)
			sb.WriteString(block)
			i = next
			continue
		}

		next, para := collectParagraph(lines, i)
		sb.WriteString(st.renderParagraph(para))
		i = next
	}

	return sb.String(), nil
}

func (s *MarkdownService) renderFencedCode(lines []string, start int, marker, info string) (int, string) {
	markerChar := marker[0]
	markerLen := len(marker)

	i := start + 1
	buf := make([]string, 0, 8)
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if len(trimmed) >= markerLen && trimmed[0] == markerChar && fenceCloseRe.MatchString(lines[i]) {
			i++
			break
		}
		buf = append(buf, lines[i])
		i++
	}

	return i, s.renderCodeBlock(strings.Join(buf, "\n"), info)
}

func (s *MarkdownService) renderCodeBlock(code, info string) string {
	language := ""
	if fields := strings.Fields(info); len(fields) > 0 {
		language = strings.Fields(fields[0], ":")[0]
	}
	language = strings.Trim(language, "{}")

	attrs := ""
	if language != "" {
		attrs = " class=\"" + html.EscapeString(s.opts.CodeClassPrefix+language) + "\""
	}

	return "<pre><code" + attrs + ">" + html.EscapeString(strings.TrimRight(code, "\n")) + "</code></pre>\n"
}

func (st *renderState) renderHeading(level, text string) string {
	inner := st.renderInline(strings.TrimSpace(text))

	slug := ""
	if st.svc.opts.HeadingIDs {
		slug = st.makeSlug(stripMarkdownMarks(text))
	}

	idAttr := ""
	if slug != "" {
		idAttr = " id=\"" + slug + "\""
	}

	tag := fmt.Sprintf("h%d", level)
	out := "<" + tag + idAttr + ">" + inner + "</" + tag + ">\n"

	if st.svc.opts.TocMaxLevel > 0 && level <= st.svc.opts.TocMaxLevel {
		st.toc = append(st.toc, TOCItem{
			Level: level,
			Text:  stripMarkdownMarks(text),
			Slug:  slug,
			HTML:  strings.TrimRight(out, "\n"),
		})
	}

	return out
}

func collectQuote(lines []string, start int) ([]string, int) {
	inner := make([]string, 0, 4)
	i := start
	for i < len(lines) {
		line := lines[i]
		if m := quoteRe.FindStringSubmatch(line); m != nil {
			inner = append(inner, m[1])
			i++
			continue
		}
		if strings.TrimSpace(line) != "" && !isBlockStart(lines, i) {
			inner = append(inner, strings.TrimSpace(line))
			i++
			continue
		}
		break
	}
	return inner, i
}

func (st *renderState) renderList(lines []string, start int) (int, string) {
	first := listRe.FindStringSubmatch(lines[start])
	if first == nil {
		return start + 1, ""
	}

	baseIndent := len(first[1])
	marker := first[2]
	ordered := marker[0] >= '0' && marker[0] <= '9'
	startNum := 1
	if ordered {
		if n, err := strconv.Atoi(strings.TrimRight(marker, ".)")); err == nil && n > 0 {
			startNum = n
		}
	}

	items := make([][]string, 0, 4)
	loose := false
	i := start

	for i < len(lines) {
		line := lines[i]

		if m := listRe.FindStringSubmatch(line); m != nil && len(m[1]) == baseIndent {
			itemLines := []string{stripListMarker(line, baseIndent, len(m[2]))}
			i++

			for i < len(lines) {
				cur := lines[i]
				if strings.TrimSpace(cur) == "" {
					if i+1 < len(lines) {
						next := lines[i+1]
						nm := listRe.FindStringSubmatch(next)
						if strings.TrimSpace(next) != "" && (countIndent(next) > baseIndent || (nm != nil && len(nm[1]) == baseIndent)) {
							itemLines = append(itemLines, "")
							loose = true
							i++
							continue
						}
					}
					break
				}
				if countIndent(cur) > baseIndent {
					itemLines = append(itemLines, stripIndent(cur, baseIndent))
					i++
					continue
				}
				break
			}

			items = append(items, itemLines)
			continue
		}

		if strings.TrimSpace(line) == "" {
			if i+1 < len(lines) {
				next := lines[i+1]
				nm := listRe.FindStringSubmatch(next)
				if nm != nil && len(nm[1]) == baseIndent && strings.TrimSpace(next) != "" {
					loose = true
					i++
					continue
				}
			}
			break
		}

		break
	}

	if len(items) == 0 {
		return start + 1, ""
	}

	tag := "ul"
	if ordered {
		tag = "ol"
	}
	attrs := ""
	if ordered && startNum != 1 {
		attrs = " start=\"" + strconv.Itoa(startNum) + "\""
	}

	var sb strings.Builder
	sb.WriteString("<" + tag + attrs + ">\n")

	for _, itemLines := range items {
		content, checked, hasTask := splitTaskMarker(itemLines)
		inner, err := st.renderBlocks(content)
		if err != nil {
			inner = "<p>" + html.EscapeString(strings.Join(content, "\n")) + "</p>\n"
		}
		if !loose {
			inner = stripParagraphTags(inner)
		}

		classAttr := ""
		if hasTask {
			classAttr = " class=\"task-list-item\""
		}

		sb.WriteString("<li" + classAttr + ">")
		if hasTask {
			state := "disabled"
			if checked {
				state = "checked disabled"
			}
			sb.WriteString("<input type=\"checkbox\" " + state + " />")
		}
		sb.WriteString(strings.TrimRight(inner, "\n"))
		sb.WriteString("</li>\n")
	}

	sb.WriteString("</" + tag + ">\n")
	return i, sb.String()
}

func (st *renderState) renderTable(lines []string, start int) (int, string) {
	header := splitTableRow(lines[start])
	aligns := parseTableAlignments(lines[start+1], len(header))

	i := start + 2
	rows := make([][]string, 0, 4)
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || !strings.Contains(trimmed, "|") {
			break
		}
		if isHorizontalRule(lines[i]) {
			break
		}
		rows = append(rows, splitTableRow(lines[i]))
		i++
	}

	var sb strings.Builder
	sb.WriteString("<table>\n<thead>\n<tr>\n")
	for idx, cell := range header {
		sb.WriteString("<th" + alignAttr(idx, aligns) + ">" + st.renderInline(cell) + "</th>\n")
	}
	sb.WriteString("</tr>\n</thead>\n<tbody>\n")
	for _, row := range rows {
		sb.WriteString("<tr>\n")
		for idx := range header {
			cell := ""
			if idx < len(row) {
				cell = row[idx]
			}
			sb.WriteString("<td" + alignAttr(idx, aligns) + ">" + st.renderInline(cell) + "</td>\n")
		}
		sb.WriteString("</tr>\n")
	}
	sb.WriteString("</tbody>\n</table>\n")

	return i, sb.String()
}

func (st *renderState) renderRawHTML(lines []string, start int) (int, string) {
	i := start
	buf := make([]string, 0, 4)
	for i < len(lines) && strings.TrimSpace(lines[i]) != "" {
		buf = append(buf, lines[i])
		i++
	}
	raw := strings.Join(buf, "\n")

	if !st.svc.opts.AllowRawHTML {
		return i, "<p>" + html.EscapeString(raw) + "</p>\n"
	}
	if st.svc.opts.SanitizeRawHTML {
		raw = sanitizeRawHTML(raw)
	}
	return i, raw + "\n"
}

func collectParagraph(lines []string, start int) (int, []string) {
	i := start
	buf := make([]string, 0, 4)
	for i < len(lines) {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			break
		}
		if i > start && isBlockStart(lines, i) {
			break
		}
		buf = append(buf, line)
		i++
	}
	if len(buf) == 0 {
		buf = append(buf, lines[start])
		i = start + 1
	}
	return i, buf
}

func (st *renderState) renderParagraph(lines []string) string {
	var sb strings.Builder

	for idx, line := range lines {
		content := strings.TrimLeft(line, " \t")
		hardBreak := st.svc.opts.HardLineBreak && (strings.HasSuffix(content, "  ") || strings.HasSuffix(content, "\\"))

		content = strings.TrimRight(content, " ")
		if hardBreak {
			content = strings.TrimSuffix(content, "\\")
		}

		if idx > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString(content)
		if hardBreak {
			sb.WriteString("<br />")
		}
	}

	return "<p>" + st.renderInline(sb.String()) + "</p>\n"
}

// ---------- 行内渲染 ----------

func (st *renderState) renderInline(text string) string {
	store := &placeholderStore{}

	text = st.svc.prepareInlineText(text)
	text = st.svc.extractCodeSpans(text, store)

	text = escapeCharRe.ReplaceAllStringFunc(text, func(match string) string {
		sub := escapeCharRe.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		return sub[1]
	})

	text = imageRe.ReplaceAllStringFunc(text, func(match string) string {
		sub := imageRe.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		return store.add(st.svc.renderImage(sub[1], sub[2], sub[3]))
	})

	text = linkRe.ReplaceAllStringFunc(text, func(match string) string {
		sub := linkRe.FindStringSubmatch(match)
		if len(sub) < 3 {
			return match
		}
		return store.add(st.renderLink(sub[1], sub[2], sub[3]))
	})

	if st.svc.opts.AutoLink {
		text = st.svc.autoLink(text)
	}

	text = st.svc.applyEmphasis(text)

	return store.restore(text)
}

func (st *renderState) renderLink(text, href, title string) string {
	target := strings.TrimSpace(href)
	linkTitle := strings.TrimSpace(title)

	if target == "" {
		target = text
	}

	key := strings.ToLower(strings.Trim(target, "<>"))
	if rl, ok := st.refs[key]; ok {
		target = rl.url
		if linkTitle == "" {
			linkTitle = rl.title
		}
	}

	inner := st.svc.applyEmphasis(text)

	var sb strings.Builder
	sb.WriteString("<a href=\"")
	sb.WriteString(sanitizeURL(target))
	sb.WriteString("\"")
	if linkTitle != "" {
		sb.WriteString(" title=\"")
		sb.WriteString(linkTitle)
		sb.WriteString("\"")
	}
	if st.svc.opts.LinkTarget != "" {
		sb.WriteString(" target=\"")
		sb.WriteString(html.EscapeString(st.svc.opts.LinkTarget))
		sb.WriteString("\"")
	}
	if st.svc.opts.LinkRel != "" {
		sb.WriteString(" rel=\"")
		sb.WriteString(html.EscapeString(st.svc.opts.LinkRel))
		sb.WriteString("\"")
	}
	sb.WriteString(">")
	sb.WriteString(inner)
	sb.WriteString("</a>")

	return sb.String()
}

func (s *MarkdownService) renderImage(alt, src, title string) string {
	var sb strings.Builder
	sb.WriteString("<img src=\"")
	sb.WriteString(sanitizeURL(src))
	sb.WriteString("\" alt=\"")
	sb.WriteString(alt)
	sb.WriteString("\"")
	if strings.TrimSpace(title) != "" {
		sb.WriteString(" title=\"")
		sb.WriteString(title)
		sb.WriteString("\"")
	}
	sb.WriteString(" loading=\"lazy\" />")
	return sb.String()
}

func (s *MarkdownService) prepareInlineText(text string) string {
	if s.opts.AllowRawHTML {
		if s.opts.SanitizeRawHTML {
			return sanitizeRawHTML(text)
		}
		return text
	}
	return html.EscapeString(text)
}

func (s *MarkdownService) extractCodeSpans(text string, store *placeholderStore) string {
	if !strings.Contains(text, "`") {
		return text
	}

	var sb strings.Builder
	i := 0
	for i < len(text) {
		if text[i] != '`' {
			sb.WriteByte(text[i])
			i++
			continue
		}

		start := i
		for i < len(text) && text[i] == '`' {
			i++
		}
		runLen := i - start

		end := -1
		for i < len(text) {
			if text[i] != '`' {
				i++
				continue
			}
			cstart := i
			for i < len(text) && text[i] == '`' {
				i++
			}
			if i-cstart == runLen {
				end = cstart
				break
			}
		}

		if end < 0 {
			sb.WriteString(text[start:i])
			continue
		}

		code := text[start+runLen : end]
		if len(code) >= 2 && strings.HasPrefix(code, " ") && strings.HasSuffix(code, " ") && strings.TrimSpace(code) != "" {
			code = code[1 : len(code)-1]
		}
		sb.WriteString(store.add("<code>" + html.EscapeString(code) + "</code>"))
	}

	return sb.String()
}

func (s *MarkdownService) applyEmphasis(text string) string {
	text = strongRe.ReplaceAllStringFunc(text, func(m string) string {
		inner := m[2 : len(m)-2]
		if strings.TrimSpace(inner) == "" {
			return m
		}
		return "<strong>" + inner + "</strong>"
	})

	text = strongUnderRe.ReplaceAllStringSubmatchFunc(text, func(sub []string) string {
		if strings.TrimSpace(sub[2]) == "" {
			return sub[0]
		}
		return sub[1] + "<strong>" + sub[2] + "</strong>" + sub[3]
	})

	if s.opts.GFMStrikethrough {
		text = strikeRe.ReplaceAllStringFunc(text, func(m string) string {
			inner := m[2 : len(m)-2]
			if strings.TrimSpace(inner) == "" {
				return m
			}
			return "<del>" + inner + "</del>"
		})
	}

	text = emRe.ReplaceAllStringFunc(text, func(m string) string {
		inner := m[1 : len(m)-1]
		if strings.TrimSpace(inner) == "" || strings.HasPrefix(inner, " ") || strings.HasSuffix(inner, " ") {
			return m
		}
		return "<em>" + inner + "</em>"
	})

	text = emUnderRe.ReplaceAllStringSubmatchFunc(text, func(sub []string) string {
		inner := sub[2]
		if strings.TrimSpace(inner) == "" || strings.HasPrefix(inner, " ") || strings.HasSuffix(inner, " ") {
			return sub[0]
		}
		return sub[1] + "<em>" + inner + "</em>" + sub[3]
	})

	return text
}

func (s *MarkdownService) autoLink(text string) string {
	if !strings.Contains(text, "http") && !strings.Contains(text, "www.") {
		return text
	}

	return autoLinkRe.ReplaceAllStringSubmatchFunc(text, func(sub []string) string {
		prefix, raw := sub[1], sub[2]
		url := strings.TrimRight(raw, ".,;:!?")
		if url == "" {
			return sub[0]
		}

		href := url
		if !strings.Contains(href, "://") {
			href = "http://" + href
		}

		var sb strings.Builder
		sb.WriteString(prefix)
		sb.WriteString("<a href=\"")
		sb.WriteString(sanitizeURL(href))
		sb.WriteString("\"")
		if s.opts.LinkTarget != "" {
			sb.WriteString(" target=\"")
			sb.WriteString(html.EscapeString(s.opts.LinkTarget))
			sb.WriteString("\"")
		}
		if s.opts.LinkRel != "" {
			sb.WriteString(" rel=\"")
			sb.WriteString(html.EscapeString(s.opts.LinkRel))
			sb.WriteString("\"")
		}
		sb.WriteString(">")
		sb.WriteString(url)
		sb.WriteString("</a>")
		sb.WriteString(raw[len(url):])
		return sb.String()
	})
}

func sanitizeRawHTML(input string) string {
	out := input
	for _, re := range dangerBlockRes {
		out = re.ReplaceAllString(out, "")
	}
	for _, re := range dangerTagRes {
		out = re.ReplaceAllString(out, "")
	}
	out = eventAttrRe.ReplaceAllString(out, "")
	out = jsURLAttrRe.ReplaceAllString(out, "")
	return out
}

func sanitizeURL(raw string) string {
	u := strings.TrimSpace(raw)
	u = strings.TrimPrefix(u, "<")
	u = strings.TrimSuffix(u, ">")

	lower := strings.ToLower(u)
	for _, bad := range []string{"javascript:", "vbscript:", "data:text/html"} {
		if strings.HasPrefix(lower, bad) {
			return "#"
		}
	}

	var sb strings.Builder
	for _, r := range u {
		if r > 0x20 {
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// ---------- 占位符 ----------

type placeholderStore struct {
	items []string
}

func (p *placeholderStore) add(fragment string) string {
	p.items = append(p.items, fragment)
	return "\x00" + strconv.Itoa(len(p.items)-1) + "\x00"
}

func (p *placeholderStore) restore(text string) string {
	for i := 0; i < 8 && strings.Contains(text, "\x00"); i++ {
		replaced := placeholderRe.ReplaceAllStringFunc(text, func(token string) string {
			idx, err := strconv.Atoi(strings.Trim(token, "\x00"))
			if err != nil || idx < 0 || idx >= len(p.items) {
				return token
			}
			return p.items[idx]
		})
		if replaced == text {
			break
		}
		text = replaced
	}
	return text
}

// ---------- 工具函数 ----------

func (st *renderState) makeSlug(text string) string {
	base := slugifyText(text)
	if base == "" {
		base = "section"
	}
	count := st.slugUsed[base]
	st.slugUsed[base] = count + 1
	if count == 0 {
		return base
	}
	return base + "-" + strconv.Itoa(count)
}

func normalizeNewlines(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	src = strings.ReplaceAll(src, "\u00a0", " ")
	src = strings.ReplaceAll(src, "\x00", "")
	src = strings.TrimPrefix(src, "\ufeff")
	return src
}

func extractReferenceDefinitions(lines []string) ([]string, map[string]refLink) {
	refs := make(map[string]refLink)
	out := make([]string, 0, len(lines))
	inFence := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			out = append(out, line)
			continue
		}
		if inFence {
			out = append(out, line)
			continue
		}

		if m := refDefRe.FindStringSubmatch(line); m != nil {
			key := strings.ToLower(strings.TrimSpace(m[1]))
			if key != "" {
				refs[key] = refLink{url: strings.TrimSpace(m[2]), title: strings.TrimSpace(m[3])}
				continue
			}
		}
		out = append(out, line)
	}

	return out, refs
}

func isHorizontalRule(line string) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < 3 {
		return false
	}
	var marker byte
	count := 0
	for i := 0; i < len(trimmed); i++ {
		c := trimmed[i]
		switch c {
		case '-', '*', '_':
			if marker == 0 {
				marker = c
			} else if c != marker {
				return false
			}
			count++
		case ' ':
		default:
			return false
		}
	}
	return marker != 0 && count >= 3
}

func isBlockStart(lines []string, i int) bool {
	line := lines[i]
	return isHorizontalRule(line) ||
		headingRe.MatchString(line) ||
		fenceOpenRe.MatchString(line) ||
		quoteRe.MatchString(line) ||
		listRe.MatchString(line)
}

func countIndent(line string) int {
	n := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

func stripIndent(line string, n int) string {
	removed := 0
	idx := 0
	for idx < len(line) {
		c := line[idx]
		if c == ' ' {
			if removed >= n {
				break
			}
			removed++
			idx++
			continue
		}
		if c == '\t' {
			if removed >= n {
				break
			}
			removed += 4
			idx++
			continue
		}
		break
	}
	return line[idx:]
}

func stripListMarker(line string, baseIndent, markerLen int) string {
	if baseIndent > len(line) {
		baseIndent = len(line)
	}
	rest := line[baseIndent:]
	if markerLen > len(rest) {
		markerLen = len(rest)
	}
	return strings.TrimLeft(rest[markerLen:], " \t")
}

func splitTaskMarker(itemLines []string) ([]string, bool, bool) {
	if len(itemLines) == 0 {
		return itemLines, false, false
	}
	first := strings.TrimSpace(itemLines[0])
	lower := strings.ToLower(first)
	if strings.HasPrefix(lower, "[ ] ") || strings.HasPrefix(lower, "[x] ") {
		checked := lower[1] == 'x'
		rest := first[4:]
		out := make([]string, 0, len(itemLines))
		out = append(out, rest)
		out = append(out, itemLines[1:]...)
		return out, checked, true
	}
	return itemLines, false, false
}

func stripParagraphTags(s string) string {
	return paragraphRe.ReplaceAllString(s, "$1")
}

func splitTableRow(line string) []string {
	trimmed := strings.TrimSpace(line)
	trimmed = strings.TrimPrefix(trimmed, "|")
	trimmed = strings.TrimSuffix(trimmed, "|")
	parts := strings.Split(trimmed, "|")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}

func parseTableAlignments(sepLine string, n int) []string {
	cells := splitTableRow(sepLine)
	aligns := make([]string, n)
	for i := 0; i < n; i++ {
		aligns[i] = ""
		if i >= len(cells) {
			continue
		}
		c := cells[i]
		left := strings.HasPrefix(c, ":")
		right := strings.HasSuffix(c, ":")
		switch {
		case left && right:
			aligns[i] = "center"
		case left:
			aligns[i] = "left"
		case right:
			aligns[i] = "right"
		}
	}
	return aligns
}

func alignAttr(idx int, aligns []string) string {
	if idx < len(aligns) && aligns[idx] != "" {
		return " style=\"text-align:" + aligns[idx] + "\""
	}
	return ""
}

func stripMarkdownMarks(s string) string {
	out := imageRe.ReplaceAllString(s, "$1")
	out = linkRe.ReplaceAllString(out, "$1")
	out = htmlTagRe.ReplaceAllString(out, "")
	out = strings.NewReplacer("`", "", "**", "", "__", "", "~~", "", "*", "", "_", "").Replace(out)
	return strings.TrimSpace(out)
}

func slugifyText(text string) string {
	var sb strings.Builder
	lastHyphen := true
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(r)
			lastHyphen = false
		case r == '-' || r == '_' || unicode.IsSpace(r):
			if !lastHyphen {
				sb.WriteRune('-')
				lastHyphen = true
			}
		default:
		}
	}
	return strings.Trim(sb.String(), "-")
}

func truncate(s string, maxRunes int) string {
	runes := []rune(s)
	if maxRunes <= 0 || len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "…"
}

func isCJKRune(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0xAC00 && r <= 0xD7AF)
}
