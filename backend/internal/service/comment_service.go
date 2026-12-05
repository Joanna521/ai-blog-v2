package service

import (
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// 领域模型
// ---------------------------------------------------------------------------

// Comment 表示一篇博客文章下的一条评论。
type Comment struct {
	ID        int64     `json:"id"`
	ArticleID int64     `json:"articleId"`
	Author    string    `json:"author"`
	Content   string    `json:"content"`
	ParentID  int64     `json:"parentId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// CreateCommentInput 创建评论的入参。
type CreateCommentInput struct {
	ArticleID int64  `json:"articleId"`
	Author    string `json:"author"`
	Content   string `json:"content"`
	ParentID  int64  `json:"parentId"`
}

// UpdateCommentInput 更新评论的入参。
type UpdateCommentInput struct {
	Author  string `json:"author"`
	Content string `json:"content"`
}

// CommentNode 面向前端的树形评论结构（支持一层或多层回复）。
type CommentNode struct {
	Comment
	Children []*CommentNode `json:"children"`
}

// ---------------------------------------------------------------------------
// 业务错误
// ---------------------------------------------------------------------------

var (
	ErrCommentNotFound     = errors.New("comment not found")
	ErrCommentContentEmpty = errors.New("comment content is required")
	ErrCommentAuthorEmpty  = errors.New("comment author is required")
	ErrCommentTooLong      = errors.New("comment content is too long")
	ErrArticleIDInvalid    = errors.New("article id is invalid")
	ErrCommentParentBroken = errors.New("parent comment does not belong to the same article")
)

// maxCommentContentLength 单条评论允许的最大字符数。
const maxCommentContentLength = 2000

// ---------------------------------------------------------------------------
// 存储抽象（后续可由 dao 层用 GORM / SQLite 实现）
// ---------------------------------------------------------------------------

// CommentStore 定义评论的持久化能力。
type CommentStore interface {
	Insert(c *Comment) error
	FindByID(id int64) (*Comment, error)
	FindByArticleID(articleID int64) ([]Comment, error)
	Update(c *Comment) error
	Delete(id int64) error
	CountByArticleID(articleID int64) (int64, error)
}

// MemoryCommentStore 是内置的线程安全内存实现，
// 保证在 dao 层就绪之前 service 层即可独立编译、独立测试与运行。
type MemoryCommentStore struct {
	mu       sync.RWMutex
	nextID   int64
	comments map[int64]*Comment
}

// NewMemoryCommentStore 创建一个内存评论存储。
func NewMemoryCommentStore() *MemoryCommentStore {
	return &MemoryCommentStore{
		nextID:   1,
		comments: make(map[int64]*Comment),
	}
}

// Insert 写入一条评论，并补全主键与时间戳。
func (s *MemoryCommentStore) Insert(c *Comment) error {
	if c == nil {
		return ErrCommentNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	c.ID = s.nextID
	s.nextID++
	c.CreatedAt = now
	c.UpdatedAt = now

	copyComment := *c
	s.comments[c.ID] = &copyComment
	return nil
}

// FindByID 按主键查询评论。
func (s *MemoryCommentStore) FindByID(id int64) (*Comment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	c, ok := s.comments[id]
	if !ok || c == nil {
		return nil, ErrCommentNotFound
	}
	copyComment := *c
	return &copyComment, nil
}

// FindByArticleID 查询某篇文章下的全部评论，按时间正序返回。
func (s *MemoryCommentStore) FindByArticleID(articleID int64) ([]Comment, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]Comment, 0)
	for _, c := range s.comments {
		if c != nil && c.ArticleID == articleID {
			result = append(result, *c)
		}
	}
	sortComments(result)
	return result, nil
}

// Update 覆盖写入一条已存在的评论。
func (s *MemoryCommentStore) Update(c *Comment) error {
	if c == nil {
		return ErrCommentNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.comments[c.ID]; !ok {
		return ErrCommentNotFound
	}
	copyComment := *c
	s.comments[c.ID] = &copyComment
	return nil
}

// Delete 按主键删除评论。
func (s *MemoryCommentStore) Delete(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.comments[id]; !ok {
		return ErrCommentNotFound
	}
	delete(s.comments, id)
	return nil
}

// CountByArticleID 统计某篇文章下的评论数量。
func (s *MemoryCommentStore) CountByArticleID(articleID int64) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var count int64
	for _, c := range s.comments {
		if c != nil && c.ArticleID == articleID {
			count++
		}
	}
	return count, nil
}

// ---------------------------------------------------------------------------
// 业务服务
// ---------------------------------------------------------------------------

// CommentService 评论业务逻辑。
type CommentService struct {
	store CommentStore
	mu    sync.Mutex
}

// NewCommentService 创建评论服务；store 为 nil 时自动使用内存实现。
func NewCommentService(store CommentStore) *CommentService {
	if store == nil {
		store = NewMemoryCommentStore()
	}
	return &CommentService{store: store}
}

var defaultCommentService = NewCommentService(NewMemoryCommentStore())

// CommentSvc 返回全局默认的评论服务实例，供 handler 层直接调用。
func CommentSvc() *CommentService {
	return defaultCommentService
}

// CreateComment 创建一条评论。
func (s *CommentService) CreateComment(input CreateCommentInput) (*Comment, error) {
	if input.ArticleID <= 0 {
		return nil, ErrArticleIDInvalid
	}

	author := strings.TrimSpace(input.Author)
	if author == "" {
		return nil, ErrCommentAuthorEmpty
	}

	content := strings.TrimSpace(input.Content)
	if content == "" {
		return nil, ErrCommentContentEmpty
	}
	if len([]rune(content)) > maxCommentContentLength {
		return nil, ErrCommentTooLong
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// 校验父评论：必须存在且属于同一篇文章，避免跨文章串楼。
	if input.ParentID > 0 {
		parent, err := s.store.FindByID(input.ParentID)
		if err != nil {
			return nil, ErrCommentParentBroken
		}
		if parent == nil || parent.ArticleID != input.ArticleID {
			return nil, ErrCommentParentBroken
		}
	}

	comment := &Comment{
		ArticleID: input.ArticleID,
		Author:    author,
		Content:   content,
		ParentID:  input.ParentID,
	}
	if err := s.store.Insert(comment); err != nil {
		return nil, err
	}
	return comment, nil
}

// GetComment 按主键查询单条评论。
func (s *CommentService) GetComment(id int64) (*Comment, error) {
	if id <= 0 {
		return nil, ErrCommentNotFound
	}
	return s.store.FindByID(id)
}

// ListComments 查询某篇文章下的全部评论（扁平列表，按时间正序）。
func (s *CommentService) ListComments(articleID int64) ([]Comment, error) {
	if articleID <= 0 {
		return nil, ErrArticleIDInvalid
	}
	return s.store.FindByArticleID(articleID)
}

// ListCommentTree 查询某篇文章下的评论并组装为树形结构。
func (s *CommentService) ListCommentTree(articleID int64) ([]*CommentNode, error) {
	comments, err := s.ListComments(articleID)
	if err != nil {
		return nil, err
	}
	return BuildCommentTree(comments), nil
}

// CountComments 统计某篇文章下的评论数量。
func (s *CommentService) CountComments(articleID int64) (int64, error) {
	if articleID <= 0 {
		return 0, ErrArticleIDInvalid
	}
	return s.store.CountByArticleID(articleID)
}

// UpdateComment 更新评论内容（仅允许修改作者昵称与正文）。
func (s *CommentService) UpdateComment(id int64, input UpdateCommentInput) (*Comment, error) {
	if id <= 0 {
		return nil, ErrCommentNotFound
	}

	author := strings.TrimSpace(input.Author)
	if author == "" {
		return nil, ErrCommentAuthorEmpty
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		return nil, ErrCommentContentEmpty
	}
	if len([]rune(content)) > maxCommentContentLength {
		return nil, ErrCommentTooLong
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	comment, err := s.store.FindByID(id)
	if err != nil {
		return nil, err
	}
	if comment == nil {
		return nil, ErrCommentNotFound
	}

	comment.Author = author
	comment.Content = content
	comment.UpdatedAt = time.Now()

	if err := s.store.Update(comment); err != nil {
		return nil, err
	}
	return comment, nil
}

// DeleteComment 删除一条评论，并级联删除它的所有子回复。
func (s *CommentService) DeleteComment(id int64) error {
	if id <= 0 {
		return ErrCommentNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	comment, err := s.store.FindByID(id)
	if err != nil {
		return err
	}
	if comment == nil {
		return ErrCommentNotFound
	}

	children, err := s.store.FindByArticleID(comment.ArticleID)
	if err != nil {
		return err
	}
	for _, child := range children {
		if child.ParentID == id {
			if err := s.store.Delete(child.ID); err != nil {
				return err
			}
		}
	}

	return s.store.Delete(id)
}

// ---------------------------------------------------------------------------
// 工具函数
// ---------------------------------------------------------------------------

// sortComments 按创建时间正序排序，时间相同则按主键升序，保证结果稳定。
func sortComments(comments []Comment) {
	sort.SliceStable(comments, func(i, j int) bool {
		if comments[i].CreatedAt.Equal(comments[j].CreatedAt) {
			return comments[i].ID < comments[j].ID
		}
		return comments[i].CreatedAt.Before(comments[j].CreatedAt)
	})
}

// BuildCommentTree 将扁平评论列表组装为树形结构。
// 找不到父节点的评论会被视为顶层评论，避免数据异常时丢失评论。
func BuildCommentTree(comments []Comment) []*CommentNode {
	nodes := make(map[int64]*CommentNode, len(comments))
	order := make([]int64, 0, len(comments))

	for _, c := range comments {
		nodes[c.ID] = &CommentNode{Comment: c}
		order = append(order, c.ID)
	}

	roots := make([]*CommentNode, 0)
	for _, id := range order {
		node := nodes[id]
		parent, ok := nodes[node.ParentID]
		if node.ParentID == 0 || !ok {
			roots = append(roots, node)
			continue
		}
		parent.Children = append(parent.Children, node)
	}
	return roots
}
