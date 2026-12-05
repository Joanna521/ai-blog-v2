package service

import (
	"errors"
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// MaxTagNameLength 标签名称最大长度（按字符计算）
	MaxTagNameLength = 32
	// MaxTagSlugLength 标签 slug 最大长度
	MaxTagSlugLength = 48
	// DefaultTagColor 未指定颜色时使用的默认色值
	DefaultTagColor = "#5B8DEF"
	// DefaultTagPageSize 标签分页默认每页数量
	DefaultTagPageSize = 20
	// MaxTagPageSize 标签分页允许的最大每页数量
	MaxTagPageSize = 100
	// TagSlugSeparator slug 分隔符
	TagSlugSeparator = "-"

	// 允许的排序字段
	TagSortByCreatedAt    = "created_at"
	TagSortByName         = "name"
	TagSortByArticleCount = "article_count"

	// slugUniquenessRetry slug 去重时的最大尝试次数
	slugUniquenessRetry = 50
)

// ---------------------------------------------------------------------------
// 错误定义
// ---------------------------------------------------------------------------

var (
	// ErrRecordNotFound dao 层未找到记录时返回的哨兵错误
	ErrRecordNotFound = errors.New("record not found")
	// ErrTagServiceNotReady TagService 依赖未注入
	ErrTagServiceNotReady = errors.New("tag service is not initialized")
	// ErrInvalidTagID 非法标签 ID
	ErrInvalidTagID = errors.New("invalid tag id")
	// ErrInvalidArticleID 非法文章 ID
	ErrInvalidArticleID = errors.New("invalid article id")
	// ErrTagNameRequired 标签名称为空
	ErrTagNameRequired = errors.New("tag name is required")
	// ErrTagNameTooLong 标签名称过长
	ErrTagNameTooLong = fmt.Errorf("tag name must be at most %d characters", MaxTagNameLength)
	// ErrTagAlreadyExists 标签名称或 slug 已存在
	ErrTagAlreadyExists = errors.New("tag already exists")
	// ErrTagNotFound 标签不存在
	ErrTagNotFound = errors.New("tag not found")
	// ErrTagInUse 标签仍被文章引用，不允许删除
	ErrTagInUse = errors.New("tag is still referenced by articles")
)

var (
	// slugInvalidPattern 仅保留数字、小写字母与汉字，其余字符统一替换为分隔符
	slugInvalidPattern = regexp.MustCompile(`[^0-9a-z\p{Han}]+`)
	// hexColorPattern 校验 #RRGGBB 形式的颜色
	hexColorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// ---------------------------------------------------------------------------
// 模型
// ---------------------------------------------------------------------------

// Tag 标签实体
type Tag struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Slug         string    `json:"slug"`
	Color        string    `json:"color"`
	Description  string    `json:"description"`
	ArticleCount int64     `json:"article_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// TagInput 创建 / 更新标签的输入
type TagInput struct {
	Name        string `json:"name"`
	Slug        string `json:"slug"`
	Color       string `json:"color"`
	Description string `json:"description"`
}

// TagQuery 标签列表查询条件
type TagQuery struct {
	Keyword  string `json:"keyword"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
	SortBy   string `json:"sort_by"`
}

// TagPage 标签分页结果
type TagPage struct {
	Items    []Tag `json:"items"`
	Total    int64 `json:"total"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
}

// ---------------------------------------------------------------------------
// 数据访问接口（由 internal/dao 实现，便于单元测试替换）
// ---------------------------------------------------------------------------

// TagRepository 标签表数据访问接口
type TagRepository interface {
	Create(tag *Tag) error
	Update(tag *Tag) error
	Delete(id int64) error
	FindByID(id int64) (*Tag, error)
	FindByName(name string) (*Tag, error)
	FindBySlug(slug string) (*Tag, error)
	List(q TagQuery) ([]Tag, int64, error)
	ListAll() ([]Tag, error)
	IncrementArticleCount(id int64, delta int) error
}

// ArticleTagRepository 文章-标签关联表数据访问接口
type ArticleTagRepository interface {
	ReplaceTags(articleID int64, tagIDs []int64) error
	ListTagIDs(articleID int64) ([]int64, error)
	ListTags(articleID int64) ([]Tag, error)
	DeleteByArticle(articleID int64) error
	DeleteByTag(tagID int64) error
	DeleteByArticleAndTag(articleID, tagID int64) error
	CountByTag(tagID int64) (int64, error)
}

// ---------------------------------------------------------------------------
// TagService
// ---------------------------------------------------------------------------

// TagService 标签业务逻辑
type TagService struct {
	tagRepo     TagRepository
	articleTags ArticleTagRepository
}

// NewTagService 构造标签服务；articleTags 允许为 nil（此时跳过关联表相关逻辑）
func NewTagService(tagRepo TagRepository, articleTags ArticleTagRepository) *TagService {
	return &TagService{tagRepo: tagRepo, articleTags: articleTags}
}

func (s *TagService) ensureReady() error {
	if s == nil || s.tagRepo == nil {
		return ErrTagServiceNotReady
	}
	return nil
}

// CreateTag 创建标签：自动规范化名称、生成唯一 slug、补全默认颜色
func (s *TagService) CreateTag(in TagInput) (*Tag, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}

	name, err := NormalizeTagName(in.Name)
	if err != nil {
		return nil, err
	}

	existing, err := s.tagRepo.FindByName(name)
	if err != nil && !errors.Is(err, ErrRecordNotFound) {
		return nil, err
	}
	if existing != nil {
		return nil, fmt.Errorf("%w: %s", ErrTagAlreadyExists, name)
	}

	now := time.Now()
	tag := &Tag{
		Name:         name,
		Color:        NormalizeColor(in.Color),
		Description:  strings.TrimSpace(in.Description),
		ArticleCount: 0,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	slug, err := s.uniqueSlug(Slugify(in.Slug), name, 0)
	if err != nil {
		return nil, err
	}
	tag.Slug = slug

	if err := s.tagRepo.Create(tag); err != nil {
		return nil, err
	}
	return tag, nil
}

// UpdateTag 更新标签，未传字段保持原值
func (s *TagService) UpdateTag(id int64, in TagInput) (*Tag, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, ErrInvalidTagID
	}

	tag, err := s.tagRepo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if tag == nil {
		return nil, ErrTagNotFound
	}

	name := tag.Name
	if strings.TrimSpace(in.Name) != "" {
		normalized, err := NormalizeTagName(in.Name)
		if err != nil {
			return nil, err
		}
		if normalized != tag.Name {
			other, err := s.tagRepo.FindByName(normalized)
			if err != nil && !errors.Is(err, ErrRecordNotFound) {
				return nil, err
			}
			if other != nil && other.ID != tag.ID {
				return nil, fmt.Errorf("%w: %s", ErrTagAlreadyExists, normalized)
			}
			name = normalized
		}
	}

	slug, err := s.uniqueSlug(Slugify(in.Slug), name, tag.ID)
	if err != nil {
		return nil, err
	}

	tag.Name = name
	tag.Slug = slug
	if strings.TrimSpace(in.Color) != "" {
		tag.Color = NormalizeColor(in.Color)
	}
	tag.Description = strings.TrimSpace(in.Description)
	tag.UpdatedAt = time.Now()

	if err := s.tagRepo.Update(tag); err != nil {
		return nil, err
	}
	return tag, nil
}

// DeleteTag 删除标签，仍被文章引用时拒绝删除
func (s *TagService) DeleteTag(id int64) error {
	if err := s.ensureReady(); err != nil {
		return err
	}
	if id <= 0 {
		return ErrInvalidTagID
	}

	tag, err := s.tagRepo.FindByID(id)
	if err != nil {
		return err
	}
	if tag == nil {
		return ErrTagNotFound
	}

	refs, err := s.countArticleRefs(id, tag.ArticleCount)
	if err != nil {
		return err
	}
	if refs > 0 {
		return fmt.Errorf("%w: %s", ErrTagInUse, tag.Name)
	}

	if s.articleTags != nil {
		if err := s.articleTags.DeleteByTag(id); err != nil {
			return err
		}
	}
	return s.tagRepo.Delete(id)
}

// GetTag 按 ID 获取标签
func (s *TagService) GetTag(id int64) (*Tag, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	if id <= 0 {
		return nil, ErrInvalidTagID
	}
	tag, err := s.tagRepo.FindByID(id)
	if err != nil {
		return nil, err
	}
	if tag == nil {
		return nil, ErrTagNotFound
	}
	return tag, nil
}

// GetTagBySlug 按 slug 获取标签
func (s *TagService) GetTagBySlug(slug string) (*Tag, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	normalized := strings.TrimSpace(slug)
	if normalized == "" {
		return nil, ErrTagNotFound
	}
	tag, err := s.tagRepo.FindBySlug(normalized)
	if err != nil {
		return nil, err
	}
	if tag == nil {
		return nil, ErrTagNotFound
	}
	return tag, nil
}

// ListTags 分页查询标签
func (s *TagService) ListTags(q TagQuery) (*TagPage, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}

	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = DefaultTagPageSize
	}
	if q.PageSize > MaxTagPageSize {
		q.PageSize = MaxTagPageSize
	}
	q.Keyword = strings.TrimSpace(q.Keyword)
	q.SortBy = normalizeSortBy(q.SortBy)

	items, total, err := s.tagRepo.List(q)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Tag{}
	}
	return &TagPage{Items: items, Total: total, Page: q.Page, PageSize: q.PageSize}, nil
}

// ListAllTags 查询全部标签（按引用数倒序、名称正序），用于前端标签云
func (s *TagService) ListAllTags() ([]Tag, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	items, err := s.tagRepo.ListAll()
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Tag{}
	}
	SortTags(items)
	return items, nil
}

// ResolveTags 按名称解析标签，不存在则自动创建（用于文章保存时批量打标）
func (s *TagService) ResolveTags(names []string) ([]Tag, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}

	seen := make(map[string]struct{}, len(names))
	order := make([]string, 0, len(names))
	for _, raw := range names {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		name, err := NormalizeTagName(raw)
		if err != nil {
			return nil, err
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		order = append(order, name)
	}

	tags := make([]Tag, 0, len(order))
	for _, name := range order {
		tag, err := s.findOrCreateByName(name)
		if err != nil {
			return nil, err
		}
		tags = append(tags, *tag)
	}
	return tags, nil
}

// SyncArticleTags 用名称列表覆盖文章的标签，并同步维护引用计数
func (s *TagService) SyncArticleTags(articleID int64, names []string) ([]Tag, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	if articleID <= 0 {
		return nil, ErrInvalidArticleID
	}

	tags, err := s.ResolveTags(names)
	if err != nil {
		return nil, err
	}

	tagIDs := make([]int64, 0, len(tags))
	for _, t := range tags {
		tagIDs = append(tagIDs, t.ID)
	}

	if s.articleTags != nil {
		oldIDs, err := s.articleTags.ListTagIDs(articleID)
		if err != nil {
			return nil, err
		}
		if err := s.articleTags.ReplaceTags(articleID, tagIDs); err != nil {
			return nil, err
		}
		if err := s.adjustArticleCounts(oldIDs, tagIDs); err != nil {
			return nil, err
		}
	}
	return tags, nil
}

// AttachTagsToArticle 按标签 ID 覆盖文章标签
func (s *TagService) AttachTagsToArticle(articleID int64, tagIDs []int64) ([]Tag, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	if articleID <= 0 {
		return nil, ErrInvalidArticleID
	}

	seen := make(map[int64]struct{}, len(tagIDs))
	ids := make([]int64, 0, len(tagIDs))
	tags := make([]Tag, 0, len(tagIDs))
	for _, id := range tagIDs {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		tag, err := s.tagRepo.FindByID(id)
		if err != nil {
			return nil, err
		}
		if tag == nil {
			return nil, fmt.Errorf("%w: id=%d", ErrTagNotFound, id)
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
		tags = append(tags, *tag)
	}

	if s.articleTags != nil {
		oldIDs, err := s.articleTags.ListTagIDs(articleID)
		if err != nil {
			return nil, err
		}
		if err := s.articleTags.ReplaceTags(articleID, ids); err != nil {
			return nil, err
		}
		if err := s.adjustArticleCounts(oldIDs, ids); err != nil {
			return nil, err
		}
	}
	return tags, nil
}

// ListArticleTags 查询某篇文章的标签
func (s *TagService) ListArticleTags(articleID int64) ([]Tag, error) {
	if err := s.ensureReady(); err != nil {
		return nil, err
	}
	if articleID <= 0 {
		return nil, ErrInvalidArticleID
	}
	if s.articleTags == nil {
		return []Tag{}, nil
	}
	items, err := s.articleTags.ListTags(articleID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Tag{}
	}
	SortTags(items)
	return items, nil
}

// RemoveArticleTag 移除文章的单个标签并回退引用计数
func (s *TagService) RemoveArticleTag(articleID, tagID int64) error {
	if err := s.ensureReady(); err != nil {
		return err
	}
	if articleID <= 0 {
		return ErrInvalidArticleID
	}
	if tagID <= 0 {
		return ErrInvalidTagID
	}
	if s.articleTags == nil {
		return nil
	}
	if err := s.articleTags.DeleteByArticleAndTag(articleID, tagID); err != nil {
		return err
	}
	return s.tagRepo.IncrementArticleCount(tagID, -1)
}

// RemoveArticleTags 清空文章的全部标签
func (s *TagService) RemoveArticleTags(articleID int64) error {
	if err := s.ensureReady(); err != nil {
		return err
	}
	if articleID <= 0 {
		return ErrInvalidArticleID
	}
	if s.articleTags == nil {
		return nil
	}
	oldIDs, err := s.articleTags.ListTagIDs(articleID)
	if err != nil {
		return err
	}
	if err := s.articleTags.DeleteByArticle(articleID); err != nil {
		return err
	}
	return s.adjustArticleCounts(oldIDs, nil)
}

// ---------------------------------------------------------------------------
// 内部辅助
// ---------------------------------------------------------------------------

func (s *TagService) findOrCreateByName(name string) (*Tag, error) {
	found, err := s.tagRepo.FindByName(name)
	if err != nil && !errors.Is(err, ErrRecordNotFound) {
		return nil, err
	}
	if found != nil {
		return found, nil
	}
	return s.CreateTag(TagInput{Name: name})
}

// uniqueSlug 生成唯一 slug，冲突时追加 -2 / -3 后缀
func (s *TagService) uniqueSlug(base string, name string, excludeID int64) (string, error) {
	base = TruncateRunes(base, MaxTagSlugLength)
	if base == "" {
		base = "tag-" + shortHash(name)
	}

	candidate := base
	for i := 2; i <= slugUniquenessRetry; i++ {
		found, err := s.tagRepo.FindBySlug(candidate)
		if err != nil && !errors.Is(err, ErrRecordNotFound) {
			return "", err
		}
		if found == nil {
			return candidate, nil
		}
		if excludeID > 0 && found.ID == excludeID {
			return candidate, nil
		}
		suffix := TagSlugSeparator + strconv.Itoa(i)
		candidate = TruncateRunes(base, MaxTagSlugLength-len(suffix)) + suffix
	}
	return "", fmt.Errorf("%w: 无法为 %s 生成唯一 slug", ErrTagAlreadyExists, name)
}

func (s *TagService) countArticleRefs(tagID int64, fallback int64) (int64, error) {
	if s.articleTags == nil {
		if fallback > 0 {
			return fallback, nil
		}
		return 0, nil
	}
	return s.articleTags.CountByTag(tagID)
}

// adjustArticleCounts 根据新旧标签 ID 差异增减引用计数
func (s *TagService) adjustArticleCounts(oldIDs, newIDs []int64) error {
	oldCount := countIDs(oldIDs)
	newCount := countIDs(newIDs)

	for id, old := range oldCount {
		now := newCount[id]
		delta := now - old
		if delta == 0 {
			continue
		}
		if err := s.tagRepo.IncrementArticleCount(id, delta); err != nil {
			return err
		}
	}
	return nil
}

func countIDs(ids []int64) map[int64]int {
	m := make(map[int64]int, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		m[id]++
	}
	return m
}

// ---------------------------------------------------------------------------
// 公共工具函数
// ---------------------------------------------------------------------------

// SortTags 按引用数倒序、名称正序排序
func SortTags(items []Tag) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].ArticleCount != items[j].ArticleCount {
			return items[i].ArticleCount > items[j].ArticleCount
		}
		return items[i].Name < items[j].Name
	})
}

// NormalizeTagName 规范化标签名称：压缩空白、去首尾空格、长度校验
func NormalizeTagName(raw string) (string, error) {
	name := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if name == "" {
		return "", ErrTagNameRequired
	}
	if utf8.RuneCountInString(name) > MaxTagNameLength {
		return "", ErrTagNameTooLong
	}
	return name, nil
}

// Slugify 将任意字符串转换为 slug（保留数字、小写字母与汉字）
func Slugify(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = slugInvalidPattern.ReplaceAllString(s, TagSlugSeparator)
	s = strings.Trim(s, TagSlugSeparator)
	return TruncateRunes(s, MaxTagSlugLength)
}

// NormalizeColor 规范化颜色值，非法或为空时返回默认色
func NormalizeColor(raw string) string {
	c := strings.TrimSpace(raw)
	if c == "" {
		return DefaultTagColor
	}
	if !strings.HasPrefix(c, "#") {
		c = "#" + c
	}
	if len(c) == 4 {
		expanded := "#" + string([]byte{c[1], c[1], c[2], c[2], c[3], c[3]})
		if hexColorPattern.MatchString(expanded) {
			return strings.ToLower(expanded)
		}
		return DefaultTagColor
	}
	if hexColorPattern.MatchString(c) {
		return strings.ToLower(c)
	}
	return DefaultTagColor
}

// TruncateRunes 按字符数截断字符串，并去掉尾部分隔符
func TruncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return strings.TrimRight(string(runes[:max]), TagSlugSeparator)
}

func normalizeSortBy(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case TagSortByName, TagSortByArticleCount, TagSortByCreatedAt:
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return TagSortByCreatedAt
	}
}

func shortHash(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return strconv.FormatUint(uint64(h.Sum32()), 36)
}
