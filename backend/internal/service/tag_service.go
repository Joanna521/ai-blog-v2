package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// MaxTagNameLength 标签名称最大长度（按 rune 计算）
	MaxTagNameLength = 32
	// MaxTagDescriptionLength 标签描述最大长度（按 rune 计算）
	MaxTagDescriptionLength = 200
	// DefaultTagPageSize 默认分页大小
	DefaultTagPageSize = 50
	// DefaultTagColor 默认标签颜色
	DefaultTagColor = "#409eff"
)

// ---------------------------------------------------------------------------
// 业务错误
// ---------------------------------------------------------------------------

var (
	ErrTagNotFound      = errors.New("tag not found")
	ErrTagInvalidID     = errors.New("invalid tag id")
	ErrTagNameRequired  = errors.New("tag name is required")
	ErrTagNameTooLong   = errors.New("tag name is too long")
	ErrTagDescTooLong   = errors.New("tag description is too long")
	ErrTagInvalidName   = errors.New("tag name must contain letters, digits or chinese characters")
	ErrTagInvalidColor  = errors.New("tag color must be a hex color such as #ff8800")
	ErrTagAlreadyExists = errors.New("tag already exists")
	ErrTagInUse         = errors.New("tag is still referenced by articles")
	ErrTagRepoNil       = errors.New("tag repository is not initialized")
)

// ---------------------------------------------------------------------------
// 实体与入参
// ---------------------------------------------------------------------------

// Tag 标签实体
type Tag struct {
	ID          uint64    `json:"id"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	Description string    `json:"description"`
	Color       string    `json:"color"`
	PostCount   int       `json:"post_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Clone 返回标签副本，避免外部直接修改内部数据
func (t *Tag) Clone() *Tag {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

// TagCreateInput 创建标签入参
type TagCreateInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Color       string `json:"color"`
}

// TagUpdateInput 更新标签入参（nil 表示不修改该字段）
type TagUpdateInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Color       *string `json:"color"`
}

// TagQuery 标签列表查询条件
type TagQuery struct {
	Keyword string // 名称 / slug / 描述 模糊匹配
	SortBy  string // name(默认) | created_at | post_count
	Desc    bool   // 是否倒序
	Limit   int
	Offset  int
}

// ---------------------------------------------------------------------------
// 工具函数
// ---------------------------------------------------------------------------

var (
	hexColorPattern    = regexp.MustCompile(`^#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})$`)
	slugInvalidPattern = regexp.MustCompile(`[^a-z0-9\p{Han}-]+`)
	slugDashPattern    = regexp.MustCompile(`-{2,}`)
)

// NormalizeTagName 规范化标签名：去掉首尾空白并压缩内部连续空白
func NormalizeTagName(raw string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
}

// Slugify 将标签名转换为 URL 友好的 slug，支持中文
func Slugify(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "-")
	s = slugInvalidPattern.ReplaceAllString(s, "-")
	s = slugDashPattern.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = fmt.Sprintf("tag-%d", time.Now().UnixNano()%1000000)
	}
	return s
}

// ValidateTagName 校验标签名
func ValidateTagName(name string) error {
	name = NormalizeTagName(name)
	if name == "" {
		return ErrTagNameRequired
	}
	if utf8.RuneCountInString(name) > MaxTagNameLength {
		return ErrTagNameTooLong
	}
	hasValidChar := false
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			hasValidChar = true
			break
		}
	}
	if !hasValidChar {
		return ErrTagInvalidName
	}
	return nil
}

// ValidateDescription 校验标签描述长度
func ValidateDescription(desc string) error {
	if utf8.RuneCountInString(strings.TrimSpace(desc)) > MaxTagDescriptionLength {
		return ErrTagDescTooLong
	}
	return nil
}

// ValidateColor 校验十六进制颜色，空字符串视为合法（使用默认值）
func ValidateColor(color string) error {
	if strings.TrimSpace(color) == "" {
		return nil
	}
	if !hexColorPattern.MatchString(strings.TrimSpace(color)) {
		return ErrTagInvalidColor
	}
	return nil
}

// sortTags 按指定字段排序
func sortTags(tags []*Tag, sortBy string, desc bool) {
	less := func(a, b *Tag) bool {
		switch strings.ToLower(sortBy) {
		case "post_count":
			if a.PostCount != b.PostCount {
				return a.PostCount < b.PostCount
			}
			return a.ID < b.ID
		case "created_at":
			if !a.CreatedAt.Equal(b.CreatedAt) {
				return a.CreatedAt.Before(b.CreatedAt)
			}
			return a.ID < b.ID
		default:
			if a.Name != b.Name {
				return a.Name < b.Name
			}
			return a.ID < b.ID
		}
	}
	sort.SliceStable(tags, func(i, j int) bool {
		if desc {
			return less(tags[j], tags[i])
		}
		return less(tags[i], tags[j])
	})
}

// ---------------------------------------------------------------------------
// 仓储接口 + 内存实现（后续可替换为 dao 层 GORM 实现）
// ---------------------------------------------------------------------------

// TagRepository 标签数据访问接口
type TagRepository interface {
	List(ctx context.Context, q TagQuery) ([]*Tag, int, error)
	FindByID(ctx context.Context, id uint64) (*Tag, error)
	FindBySlug(ctx context.Context, slug string) (*Tag, error)
	FindByName(ctx context.Context, name string) (*Tag, error)
	Insert(ctx context.Context, tag *Tag) error
	Update(ctx context.Context, tag *Tag) error
	Delete(ctx context.Context, id uint64) error
	AdjustPostCount(ctx context.Context, id uint64, delta int) error
}

// MemoryTagRepository 基于内存的标签仓储实现，用于开发调试与单元测试
type MemoryTagRepository struct {
	mu     sync.RWMutex
	items  map[uint64]*Tag
	nextID uint64
}

// NewMemoryTagRepository 创建内存标签仓储
func NewMemoryTagRepository() *MemoryTagRepository {
	return &MemoryTagRepository{
		items:  make(map[uint64]*Tag),
		nextID: 1,
	}
}

// List 查询标签列表，返回当前页数据与总数
func (r *MemoryTagRepository) List(ctx context.Context, q TagQuery) ([]*Tag, int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	keyword := strings.ToLower(strings.TrimSpace(q.Keyword))
	matched := make([]*Tag, 0, len(r.items))
	for _, t := range r.items {
		if keyword != "" {
			nameHit := strings.Contains(strings.ToLower(t.Name), keyword)
			slugHit := strings.Contains(strings.ToLower(t.Slug), keyword)
			descHit := strings.Contains(strings.ToLower(t.Description), keyword)
			if !nameHit && !slugHit && !descHit {
				continue
			}
		}
		matched = append(matched, t.Clone())
	}

	total := len(matched)
	sortTags(matched, q.SortBy, q.Desc)

	limit := q.Limit
	if limit <= 0 {
		limit = DefaultTagPageSize
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return matched[offset:end], total, nil
}

// FindByID 按 ID 查询
func (r *MemoryTagRepository) FindByID(ctx context.Context, id uint64) (*Tag, error) {
	if id == 0 {
		return nil, ErrTagInvalidID
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	t, ok := r.items[id]
	if !ok {
		return nil, ErrTagNotFound
	}
	return t.Clone(), nil
}

// FindBySlug 按 slug 查询
func (r *MemoryTagRepository) FindBySlug(ctx context.Context, slug string) (*Tag, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return nil, ErrTagNotFound
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, t := range r.items {
		if strings.EqualFold(t.Slug, slug) {
			return t.Clone(), nil
		}
	}
	return nil, ErrTagNotFound
}

// FindByName 按名称查询（忽略大小写）
func (r *MemoryTagRepository) FindByName(ctx context.Context, name string) (*Tag, error) {
	name = NormalizeTagName(name)
	if name == "" {
		return nil, ErrTagNotFound
	}
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, t := range r.items {
		if strings.EqualFold(t.Name, name) {
			return t.Clone(), nil
		}
	}
	return nil, ErrTagNotFound
}

// Insert 新增标签
func (r *MemoryTagRepository) Insert(ctx context.Context, tag *Tag) error {
	if tag == nil {
		return ErrTagNameRequired
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, exist := range r.items {
		if strings.EqualFold(exist.Slug, tag.Slug) {
			return ErrTagAlreadyExists
		}
	}

	if tag.ID == 0 {
		tag.ID = r.nextID
		r.nextID++
	} else if tag.ID >= r.nextID {
		r.nextID = tag.ID + 1
	}

	now := time.Now()
	if tag.CreatedAt.IsZero() {
		tag.CreatedAt = now
	}
	tag.UpdatedAt = now
	r.items[tag.ID] = tag.Clone()
	return nil
}

// Update 更新标签
func (r *MemoryTagRepository) Update(ctx context.Context, tag *Tag) error {
	if tag == nil || tag.ID == 0 {
		return ErrTagInvalidID
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	exist, ok := r.items[tag.ID]
	if !ok {
		return ErrTagNotFound
	}
	for _, other := range r.items {
		if other.ID != tag.ID && strings.EqualFold(other.Slug, tag.Slug) {
			return ErrTagAlreadyExists
		}
	}

	tag.CreatedAt = exist.CreatedAt
	tag.PostCount = exist.PostCount
	tag.UpdatedAt = time.Now()
	r.items[tag.ID] = tag.Clone()
	return nil
}

// Delete 删除标签
func (r *MemoryTagRepository) Delete(ctx context.Context, id uint64) error {
	if id == 0 {
		return ErrTagInvalidID
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.items[id]; !ok {
		return ErrTagNotFound
	}
	delete(r.items, id)
	return nil
}

// AdjustPostCount 调整标签下的文章计数（不允许小于 0）
func (r *MemoryTagRepository) AdjustPostCount(ctx context.Context, id uint64, delta int) error {
	if id == 0 {
		return ErrTagInvalidID
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	t, ok := r.items[id]
	if !ok {
		return ErrTagNotFound
	}
	next := t.PostCount + delta
	if next < 0 {
		next = 0
	}
	t.PostCount = next
	t.UpdatedAt = time.Now()
	return nil
}

// ---------------------------------------------------------------------------
// 服务层
// ---------------------------------------------------------------------------

// TagService 标签业务服务
type TagService struct {
	repo TagRepository
	mu   sync.Mutex
}

// NewTagService 使用内存仓储创建标签服务
func NewTagService() *TagService {
	return NewTagServiceWithRepository(NewMemoryTagRepository())
}

// NewTagServiceWithRepository 使用指定仓储创建标签服务（便于注入 dao 层实现）
func NewTagServiceWithRepository(repo TagRepository) *TagService {
	if repo == nil {
		repo = NewMemoryTagRepository()
	}
	return &TagService{repo: repo}
}

// Repository 返回底层仓储，供其它 service 复用
func (s *TagService) Repository() TagRepository {
	if s == nil {
		return nil
	}
	return s.repo
}

// ListTags 查询标签列表，返回数据与总数
func (s *TagService) ListTags(ctx context.Context, q TagQuery) ([]*Tag, int, error) {
	if s == nil || s.repo == nil {
		return nil, 0, ErrTagRepoNil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if q.Limit <= 0 {
		q.Limit = DefaultTagPageSize
	}
	if q.Limit > 200 {
		q.Limit = 200
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	return s.repo.List(ctx, q)
}

// GetTag 按 ID 获取标签
func (s *TagService) GetTag(ctx context.Context, id uint64) (*Tag, error) {
	if s == nil || s.repo == nil {
		return nil, ErrTagRepoNil
	}
	if id == 0 {
		return nil, ErrTagInvalidID
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.repo.FindByID(ctx, id)
}

// GetTagBySlug 按 slug 获取标签
func (s *TagService) GetTagBySlug(ctx context.Context, slug string) (*Tag, error) {
	if s == nil || s.repo == nil {
		return nil, ErrTagRepoNil
	}
	if strings.TrimSpace(slug) == "" {
		return nil, ErrTagNotFound
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.repo.FindBySlug(ctx, slug)
}

// CreateTag 创建标签
func (s *TagService) CreateTag(ctx context.Context, input TagCreateInput) (*Tag, error) {
	if s == nil || s.repo == nil {
		return nil, ErrTagRepoNil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	name := NormalizeTagName(input.Name)
	if err := ValidateTagName(name); err != nil {
		return nil, err
	}
	if err := ValidateDescription(input.Description); err != nil {
		return nil, err
	}

	color := strings.ToLower(strings.TrimSpace(input.Color))
	if color == "" {
		color = DefaultTagColor
	}
	if err := ValidateColor(color); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	existing, err := s.repo.FindByName(ctx, name)
	if err != nil && !errors.Is(err, ErrTagNotFound) {
		return nil, err
	}
	if existing != nil {
		return nil, ErrTagAlreadyExists
	}

	now := time.Now()
	tag := &Tag{
		Name:        name,
		Slug:        s.uniqueSlug(ctx, Slugify(name)),
		Description: strings.TrimSpace(input.Description),
		Color:       color,
		PostCount:   0,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.repo.Insert(ctx, tag); err != nil {
		return nil, err
	}
	return tag.Clone(), nil
}

// UpdateTag 更新标签
func (s *TagService) UpdateTag(ctx context.Context, id uint64, input TagUpdateInput) (*Tag, error) {
	if s == nil || s.repo == nil {
		return nil, ErrTagRepoNil
	}
	if id == 0 {
		return nil, ErrTagInvalidID
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, ErrTagNotFound
	}

	if input.Name != nil {
		newName := NormalizeTagName(*input.Name)
		if err := ValidateTagName(newName); err != nil {
			return nil, err
		}
		if !strings.EqualFold(newName, current.Name) {
			other, err := s.repo.FindByName(ctx, newName)
			if err != nil && !errors.Is(err, ErrTagNotFound) {
				return nil, err
			}
			if other != nil {
				return nil, ErrTagAlreadyExists
			}
			current.Name = newName
			current.Slug = s.uniqueSlug(ctx, Slugify(newName))
		}
	}

	if input.Description != nil {
		if err := ValidateDescription(*input.Description); err != nil {
			return nil, err
		}
		current.Description = strings.TrimSpace(*input.Description)
	}

	if input.Color != nil {
		color := strings.ToLower(strings.TrimSpace(*input.Color))
		if color == "" {
			color = DefaultTagColor
		}
		if err := ValidateColor(color); err != nil {
			return nil, err
		}
		current.Color = color
	}

	if err := s.repo.Update(ctx, current); err != nil {
		return nil, err
	}
	return current.Clone(), nil
}

// DeleteTag 删除标签，标签下仍有文章时拒绝删除
func (s *TagService) DeleteTag(ctx context.Context, id uint64) error {
	return s.deleteTag(ctx, id, false)
}

// DeleteTagForce 强制删除标签（忽略文章引用计数）
func (s *TagService) DeleteTagForce(ctx context.Context, id uint64) error {
	return s.deleteTag(ctx, id, true)
}

func (s *TagService) deleteTag(ctx context.Context, id uint64, force bool) error {
	if s == nil || s.repo == nil {
		return ErrTagRepoNil
	}
	if id == 0 {
		return ErrTagInvalidID
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	current, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if current == nil {
		return ErrTagNotFound
	}
	if !force && current.PostCount > 0 {
		return ErrTagInUse
	}
	return s.repo.Delete(ctx, id)
}

// EnsureTag 按名称获取标签，不存在则创建；用于文章保存时绑定标签
func (s *TagService) EnsureTag(ctx context.Context, name string) (*Tag, error) {
	if s == nil || s.repo == nil {
		return nil, ErrTagRepoNil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	normalized := NormalizeTagName(name)
	if err := ValidateTagName(normalized); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	existing, err := s.repo.FindByName(ctx, normalized)
	if err != nil && !errors.Is(err, ErrTagNotFound) {
		return nil, err
	}
	if existing != nil {
		return existing.Clone(), nil
	}

	now := time.Now()
	tag := &Tag{
		Name:      normalized,
		Slug:      s.uniqueSlug(ctx, Slugify(normalized)),
		Color:     DefaultTagColor,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.repo.Insert(ctx, tag); err != nil {
		return nil, err
	}
	return tag.Clone(), nil
}

// IncreasePostCount 文章数 +1
func (s *TagService) IncreasePostCount(ctx context.Context, id uint64) error {
	return s.adjustPostCount(ctx, id, 1)
}

// DecreasePostCount 文章数 -1
func (s *TagService) DecreasePostCount(ctx context.Context, id uint64) error {
	return s.adjustPostCount(ctx, id, -1)
}

func (s *TagService) adjustPostCount(ctx context.Context, id uint64, delta int) error {
	if s == nil || s.repo == nil {
		return ErrTagRepoNil
	}
	if id == 0 {
		return ErrTagInvalidID
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.repo.AdjustPostCount(ctx, id, delta)
}

// CountTags 统计标签总数
func (s *TagService) CountTags(ctx context.Context) (int, error) {
	if s == nil || s.repo == nil {
		return 0, ErrTagRepoNil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	_, total, err := s.repo.List(ctx, TagQuery{Limit: 1, Offset: 0})
	if err != nil {
		return 0, err
	}
	return total, nil
}

// SeedDefaultTags 初始化默认标签（幂等）
func (s *TagService) SeedDefaultTags(ctx context.Context) error {
	if s == nil || s.repo == nil {
		return ErrTagRepoNil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	defaults := []TagCreateInput{
		{Name: "技术", Description: "后端与前端技术分享", Color: "#409eff"},
		{Name: "随笔", Description: "日常记录与思考", Color: "#67c23a"},
		{Name: "教程", Description: "手把手教学文章", Color: "#e6a23c"},
	}

	for _, item := range defaults {
		if _, err := s.EnsureTag(ctx, item.Name); err != nil {
			return err
		}
	}
	return nil
}

// uniqueSlug 保证 slug 唯一，冲突时追加数字后缀
func (s *TagService) uniqueSlug(ctx context.Context, base string) string {
	if base == "" {
		base = Slugify("tag")
	}
	for i := 2; i < 500; i++ {
		candidate := fmt.Sprintf("%s-%d", base, i)
		exist, err := s.repo.FindBySlug(ctx, candidate)
		if err != nil {
			if errors.Is(err, ErrTagNotFound) {
				return candidate
			}
			return base
		}
		if exist == nil {
			return candidate
		}
	}
	return fmt.Sprintf("%s-%d", base, time.Now().UnixNano()%10000)
}
