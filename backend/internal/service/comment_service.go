package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"backend/internal/model"
)

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// 默认每页评论数
	defaultCommentPageSize = 20
	// 单页最大评论数
	maxCommentPageSize = 100
	// 评论内容最短长度（字符数）
	minCommentLength = 1
	// 评论内容最长长度（字符数）
	maxCommentLength = 2000
	// 昵称最长长度（字符数）
	maxNicknameLength = 32
	// 邮箱最长长度
	maxEmailLength = 128
)

// ---------------------------------------------------------------------------
// 业务错误
// ---------------------------------------------------------------------------

var (
	// ErrRepositoryUnavailable 表示评论仓储未注入
	ErrRepositoryUnavailable = errors.New("评论仓储未初始化")
	// ErrCommentNotFound 评论不存在
	ErrCommentNotFound = errors.New("评论不存在")
	// ErrCommentEmpty 评论内容为空
	ErrCommentEmpty = errors.New("评论内容不能为空")
	// ErrCommentTooLong 评论内容超长
	ErrCommentTooLong = errors.New("评论内容过长")
	// ErrCommentInvalidParent 父级评论不存在或不属于同一篇文章
	ErrCommentInvalidParent = errors.New("父级评论不存在")
	// ErrCommentForbidden 无权操作他人评论
	ErrCommentForbidden = errors.New("无权操作该评论")
	// ErrCommentInvalidEmail 邮箱格式不正确
	ErrCommentInvalidEmail = errors.New("邮箱格式不正确")
	// ErrArticleNotFound 文章不存在
	ErrArticleNotFound = errors.New("文章不存在")
)

// ---------------------------------------------------------------------------
// 仓储接口（依赖倒置：service 定义接口，dao 实现）
// ---------------------------------------------------------------------------

// CommentRepository 评论数据访问接口，由 backend/internal/dao 包实现。
type CommentRepository interface {
	// Create 新增评论，实现方需回填 comment.ID
	Create(ctx context.Context, comment *model.Comment) error
	// Update 更新评论
	Update(ctx context.Context, comment *model.Comment) error
	// Delete 删除单条评论
	Delete(ctx context.Context, id uint64) error
	// DeleteByIDs 批量删除评论
	DeleteByIDs(ctx context.Context, ids []uint64) error
	// FindByID 按主键查询，不存在时返回 (nil, nil)
	FindByID(ctx context.Context, id uint64) (*model.Comment, error)
	// ListByArticle 按文章分页查询评论（推荐按 created_at 升序返回）
	ListByArticle(ctx context.Context, articleID uint64, page, pageSize int) ([]model.Comment, int64, error)
	// ListByUser 按用户分页查询评论
	ListByUser(ctx context.Context, userID uint64, page, pageSize int) ([]model.Comment, int64, error)
	// CountByArticle 统计文章评论总数
	CountByArticle(ctx context.Context, articleID uint64) (int64, error)
}

// ArticleRepository 文章存在性校验接口（可选依赖，未注入时跳过校验）。
type ArticleRepository interface {
	Exists(ctx context.Context, id uint64) (bool, error)
}

// ---------------------------------------------------------------------------
// 输入 / 输出 DTO
// ---------------------------------------------------------------------------

// CreateCommentInput 创建评论入参
type CreateCommentInput struct {
	ArticleID uint64 `json:"article_id"`
	ParentID  uint64 `json:"parent_id"`
	Nickname  string `json:"nickname"`
	Email     string `json:"email"`
	Content   string `json:"content"`
}

// UpdateCommentInput 更新评论入参
type UpdateCommentInput struct {
	Nickname string `json:"nickname"`
	Content  string `json:"content"`
}

// CommentVO 评论视图对象
type CommentVO struct {
	ID        uint64      `json:"id"`
	ArticleID uint64      `json:"article_id"`
	UserID    uint64      `json:"user_id"`
	Author    string      `json:"author"`
	Email     string      `json:"email,omitempty"`
	Content   string      `json:"content"`
	ParentID  uint64      `json:"parent_id"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
	Replies   []CommentVO `json:"replies,omitempty"`
}

// CommentPage 评论分页结果
type CommentPage struct {
	List       []CommentVO `json:"list"`
	Total      int64       `json:"total"`
	Page       int         `json:"page"`
	PageSize   int         `json:"page_size"`
	TotalPages int         `json:"total_pages"`
}

// commentNode 内部树节点
type commentNode struct {
	CommentVO
	Children []*commentNode
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// CommentService 评论业务逻辑
type CommentService struct {
	repo    CommentRepository
	article ArticleRepository
	clock   func() time.Time
}

// NewCommentService 构造评论服务
func NewCommentService(repo CommentRepository) *CommentService {
	return &CommentService{
		repo:  repo,
		clock: time.Now,
	}
}

// WithArticleRepo 注入文章仓储（用于校验文章是否存在），支持链式调用
func (s *CommentService) WithArticleRepo(r ArticleRepository) *CommentService {
	s.article = r
	return s
}

// WithClock 注入时钟（便于单元测试），支持链式调用
func (s *CommentService) WithClock(fn func() time.Time) *CommentService {
	if fn != nil {
		s.clock = fn
	}
	return s
}

// ---------------------------------------------------------------------------
// 查询
// ---------------------------------------------------------------------------

// ListComments 查询文章评论列表
// nested 为 true 时返回两级树形结构（根评论 + 回复），否则返回扁平列表
func (s *CommentService) ListComments(ctx context.Context, articleID uint64, page, pageSize int, nested bool) (*CommentPage, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	if articleID == 0 {
		return nil, ErrArticleNotFound
	}

	page, pageSize = normalizePagination(page, pageSize)

	items, total, err := s.repo.ListByArticle(ctx, articleID, page, pageSize)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []model.Comment{}
	}

	var list []CommentVO
	if nested {
		list = buildCommentTree(items)
	} else {
		list = toCommentVOList(items)
	}

	return &CommentPage{
		List:       list,
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: calcTotalPages(total, pageSize),
	}, nil
}

// GetComment 查询单条评论（含其子回复）
func (s *CommentService) GetComment(ctx context.Context, id uint64) (*CommentVO, error) {
	entity, err := s.getCommentEntity(ctx, id)
	if err != nil {
		return nil, err
	}

	vo := toCommentVO(*entity)

	if entity.ParentID == 0 {
		children, _, err := s.repo.ListByArticle(ctx, entity.ArticleID, 1, maxCommentPageSize)
		if err == nil && len(children) > 0 {
			vo.Replies = toCommentVOList(children)
		}
	}
	return &vo, nil
}

// CountByArticle 统计文章评论数
func (s *CommentService) CountByArticle(ctx context.Context, articleID uint64) (int64, error) {
	if err := s.ensureRepo(); err != nil {
		return 0, err
	}
	if articleID == 0 {
		return 0, nil
	}
	return s.repo.CountByArticle(ctx, articleID)
}

// ListUserComments 查询某用户的评论记录
func (s *CommentService) ListUserComments(ctx context.Context, userID uint64, page, pageSize int) (*CommentPage, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	if userID == 0 {
		return nil, ErrCommentForbidden
	}

	page, pageSize = normalizePagination(page, pageSize)

	items, total, err := s.repo.ListByUser(ctx, userID, page, pageSize)
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []model.Comment{}
	}

	return &CommentPage{
		List:       toCommentVOList(items),
		Total:      total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: calcTotalPages(total, pageSize),
	}, nil
}

// ---------------------------------------------------------------------------
// 写操作
// ---------------------------------------------------------------------------

// CreateComment 发表评论
// userID 为 0 时表示游客评论（此时必须提供昵称）
func (s *CommentService) CreateComment(ctx context.Context, userID uint64, input CreateCommentInput) (*CommentVO, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	if input.ArticleID == 0 {
		return nil, ErrArticleNotFound
	}

	content, err := sanitizeContent(input.Content)
	if err != nil {
		return nil, err
	}

	nickname := sanitizeNickname(input.Nickname)
	email := sanitizeEmail(input.Email)

	if email != "" {
		if !isValidEmail(email) {
			return nil, ErrCommentInvalidEmail
		}
	}

	if userID == 0 && nickname == "" {
		// 游客评论必须留下昵称
		return nil, errors.New("请先填写昵称")
	}

	if err := s.ensureArticleExists(ctx, input.ArticleID); err != nil {
		return nil, err
	}

	now := s.now()
	comment := &model.Comment{
		ArticleID: input.ArticleID,
		UserID:    userID,
		Nickname:  nickname,
		Email:     email,
		Content:   content,
		ParentID:  0,
		CreatedAt: now,
		UpdatedAt: now,
	}

	if input.ParentID > 0 {
		parent, err := s.repo.FindByID(ctx, input.ParentID)
		if err != nil {
			return nil, err
		}
		if parent == nil || parent.ID == 0 {
			return nil, ErrCommentInvalidParent
		}
		if parent.ArticleID != input.ArticleID {
			return nil, ErrCommentInvalidParent
		}
		// 统一压平为两级结构：回复的回复仍挂在根评论下
		if parent.ParentID > 0 {
			root, err := s.repo.FindByID(ctx, parent.ParentID)
			if err == nil && root != nil && root.ID > 0 && root.ArticleID == input.ArticleID {
				comment.ParentID = root.ID
			} else {
				comment.ParentID = parent.ID
			}
		} else {
			comment.ParentID = parent.ID
		}
	}

	if err := s.repo.Create(ctx, comment); err != nil {
		return nil, err
	}

	vo := toCommentVO(*comment)
	return &vo, nil
}

// UpdateComment 编辑评论（仅作者或管理员可操作）
func (s *CommentService) UpdateComment(ctx context.Context, id, userID uint64, isAdmin bool, input UpdateCommentInput) (*CommentVO, error) {
	entity, err := s.getCommentEntity(ctx, id)
	if err != nil {
		return nil, err
	}
	if !isAdmin && entity.UserID != userID {
		return nil, ErrCommentForbidden
	}

	content, err := sanitizeContent(input.Content)
	if err != nil {
		return nil, err
	}

	entity.Content = content
	if nickname := sanitizeNickname(input.Nickname); nickname != "" {
		entity.Nickname = nickname
	}
	entity.UpdatedAt = s.now()

	if err := s.repo.Update(ctx, entity); err != nil {
		return nil, err
	}

	vo := toCommentVO(*entity)
	return &vo, nil
}

// DeleteComment 删除评论（仅作者或管理员可操作，删除根评论时级联删除其回复）
func (s *CommentService) DeleteComment(ctx context.Context, id, userID uint64, isAdmin bool) error {
	entity, err := s.getCommentEntity(ctx, id)
	if err != nil {
		return err
	}
	if !isAdmin && entity.UserID != userID {
		return ErrCommentForbidden
	}

	ids := []uint64{entity.ID}

	// 根评论：级联收集直接子回复
	if entity.ParentID == 0 {
		children, _, err := s.repo.ListByArticle(ctx, entity.ArticleID, 1, maxCommentPageSize)
		if err == nil {
			for _, child := range children {
				if child.ID > 0 && child.ID != entity.ID && child.ParentID == entity.ID {
					ids = append(ids, child.ID)
				}
			}
		}
	}

	if len(ids) > 1 {
		if err := s.repo.DeleteByIDs(ctx, ids); err != nil {
			return err
		}
		return nil
	}
	return s.repo.Delete(ctx, entity.ID)
}

// ---------------------------------------------------------------------------
// 内部辅助
// ---------------------------------------------------------------------------

func (s *CommentService) ensureRepo() error {
	if s.repo == nil {
		return ErrRepositoryUnavailable
	}
	return nil
}

func (s *CommentService) now() time.Time {
	if s.clock == nil {
		return time.Now()
	}
	return s.clock()
}

func (s *CommentService) ensureArticleExists(ctx context.Context, articleID uint64) error {
	if s.article == nil {
		return nil
	}
	ok, err := s.article.Exists(ctx, articleID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrArticleNotFound
	}
	return nil
}

func (s *CommentService) getCommentEntity(ctx context.Context, id uint64) (*model.Comment, error) {
	if err := s.ensureRepo(); err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, ErrCommentNotFound
	}
	entity, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if entity == nil || entity.ID == 0 {
		return nil, ErrCommentNotFound
	}
	return entity, nil
}

func normalizePagination(page, pageSize int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultCommentPageSize
	}
	if pageSize > maxCommentPageSize {
		pageSize = maxCommentPageSize
	}
	return page, pageSize
}

func calcTotalPages(total int64, pageSize int) int {
	if total <= 0 || pageSize <= 0 {
		return 0
	}
	pages := int((total + int64(pageSize) - 1) / int64(pageSize))
	if pages < 1 {
		pages = 1
	}
	return pages
}

func sanitizeContent(raw string) (string, error) {
	content := strings.TrimSpace(raw)
	if content == "" {
		return "", ErrCommentEmpty
	}
	if utf8.RuneCountInString(content) > maxCommentLength {
		return "", fmt.Errorf("%w：%d/%d", ErrCommentTooLong, utf8.RuneCountInString(content), maxCommentLength)
	}
	return content, nil
}

func sanitizeNickname(raw string) string {
	nickname := strings.TrimSpace(raw)
	if utf8.RuneCountInString(nickname) > maxNicknameLength {
		nickname = string([]rune(nickname)[:maxNicknameLength])
	}
	return nickname
}

func sanitizeEmail(raw string) string {
	email := strings.TrimSpace(raw)
	if len(email) > maxEmailLength {
		email = email[:maxEmailLength]
	}
	return email
}

func isValidEmail(email string) bool {
	if email == "" {
		return false
	}
	at := strings.Index(email, "@")
	if at <= 0 || at != strings.LastIndex(email, "@") {
		return false
	}
	domain := email[at+1:]
	if domain == "" || !strings.Contains(domain, ".") {
		return false
	}
	if strings.HasPrefix(email, "@") || strings.HasSuffix(email, "@") {
		return false
	}
	return true
}

func toCommentVO(c model.Comment) CommentVO {
	return CommentVO{
		ID:        c.ID,
		ArticleID: c.ArticleID,
		UserID:    c.UserID,
		Author:    resolveAuthor(c),
		Email:     c.Email,
		Content:   c.Content,
		ParentID:  c.ParentID,
		CreatedAt: c.CreatedAt,
		UpdatedAt: c.UpdatedAt,
	}
}

func resolveAuthor(c model.Comment) string {
	if nickname := strings.TrimSpace(c.Nickname); nickname != "" {
		return nickname
	}
	if c.UserID > 0 {
		return fmt.Sprintf("用户 #%d", c.UserID)
	}
	return "匿名"
}

func toCommentVOList(items []model.Comment) []CommentVO {
	list := make([]CommentVO, 0, len(items))
	for _, item := range items {
		list = append(list, toCommentVO(item))
	}
	return list
}

// buildCommentTree 将扁平评论列表构建为两级树形结构，并按时间升序排序
func buildCommentTree(items []model.Comment) []CommentVO {
	nodes := make(map[uint64]*commentNode, len(items))
	ids := make([]uint64, 0, len(items))

	for _, item := range items {
		nodes[item.ID] = &commentNode{CommentVO: toCommentVO(item)}
		ids = append(ids, item.ID)
	}

	roots := make([]*commentNode, 0, len(items))
	for _, id := range ids {
		node := nodes[id]
		if node == nil {
			continue
		}
		parent, ok := nodes[node.ParentID]
		if node.ParentID > 0 && ok && parent != nil && parent.CommentVO.ID != node.CommentVO.ID {
			parent.Children = append(parent.Children, node)
			continue
		}
		roots = append(roots, node)
	}

	sortCommentNodes(roots)

	result := make([]CommentVO, 0, len(roots))
	for _, root := range roots {
		result = append(result, root.toVO())
	}
	return result
}

func (n *commentNode) toVO() CommentVO {
	vo := n.CommentVO
	if len(n.Children) > 0 {
		vo.Replies = make([]CommentVO, 0, len(n.Children))
		for _, child := range n.Children {
			vo.Replies = append(vo.Replies, child.toVO())
		}
	}
	return vo
}

func sortCommentNodes(nodes []*commentNode) {
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := nodes[i], nodes[j]
		if a.CreatedAt.Equal(b.CreatedAt) {
			return a.ID < b.ID
		}
		return a.CreatedAt.Before(b.CreatedAt)
	})
	for _, node := range nodes {
		sortCommentNodes(node.Children)
	}
}
