package catalog

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"easycode/internal/domain"
)

// ListScope 明确区分单个创建目录与全部目录。
type ListScope uint8

const (
	ListCurrentDirectory ListScope = iota + 1
	ListAllDirectories
	DefaultListLimit   = 20
	MaximumListLimit   = 200
	MaximumSearchRunes = 256
)

// ListQuery 描述同一观察上的筛选条件，不含分页位置。
type ListQuery struct {
	Scope           ListScope
	CreationCWD     string
	ExcludeThreadID domain.ThreadID
	Search          string
}

// Validate 在读取存储前也可用于检查外部输入。
func (q ListQuery) Validate() error {
	if !utf8.ValidString(q.Search) || utf8.RuneCountInString(q.Search) > MaximumSearchRunes || strings.ContainsFunc(q.Search, unicode.IsControl) {
		return errors.New("invalid session search text")
	}
	if q.ExcludeThreadID != "" && !q.ExcludeThreadID.Valid() {
		return errors.New("excluded session thread ID is invalid")
	}
	switch q.Scope {
	case ListCurrentDirectory:
		if !filepath.IsAbs(q.CreationCWD) || filepath.Clean(q.CreationCWD) != q.CreationCWD {
			return errors.New("session list directory must be normalized and absolute")
		}
	case ListAllDirectories:
		if q.CreationCWD != "" {
			return errors.New("all-directory query must not specify a directory")
		}
	default:
		return errors.New("session list scope is invalid")
	}
	return nil
}

// DiscoverySnapshot 只持有一次发布的有序条目，不保留存储句柄。
type DiscoverySnapshot struct{ entries []Entry }

// Snapshot 获取已安装的视图。协调每次另建工作切片，关闭实例不影响旧视图。
func (c *Catalog) Snapshot(ctx context.Context) (DiscoverySnapshot, error) {
	if err := c.ready(ctx); err != nil {
		return DiscoverySnapshot{}, err
	}
	return DiscoverySnapshot{entries: c.entries}, nil
}

// Matches 用原始位置表示一次筛选的结果，避免为每个命中项复制整行。
type Matches struct {
	entries    []Entry
	prefix     int
	positions  []int
	scopeCount int
	preferred  int
}

// Match 一次遍历完成范围计数、关键词筛选和所选线程的定位。
func (s DiscoverySnapshot) Match(ctx context.Context, q ListQuery, preferred domain.ThreadID) (Matches, error) {
	if err := q.Validate(); err != nil {
		return Matches{}, err
	}
	if preferred != "" && !preferred.Valid() {
		return Matches{}, errors.New("invalid selected session thread")
	}
	needle := strings.ToLower(q.Search)
	result := Matches{entries: s.entries, preferred: -1}
	// 无过滤和定位条件时整个有序切片都是匹配前缀。
	if q.Scope == ListAllDirectories && q.ExcludeThreadID == "" && needle == "" && preferred == "" {
		result.scopeCount, result.prefix = len(s.entries), len(s.entries)
	} else {
		for i := range s.entries {
			if err := ctx.Err(); err != nil {
				return Matches{}, err
			}
			e := &s.entries[i]
			if e.ThreadID == q.ExcludeThreadID || q.Scope == ListCurrentDirectory && e.CreationCWD != q.CreationCWD {
				continue
			}
			result.scopeCount++
			if needle != "" && !e.matchesSearch(needle) {
				continue
			}
			if e.ThreadID == preferred {
				result.preferred = result.Len()
			}
			// 当前目录或常用词可能命中全部条目，首个缺口之后才需要额外下标。
			if i == result.prefix {
				result.prefix++
			} else {
				result.positions = append(result.positions, i)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return Matches{}, err
	}
	return result, nil
}

func (e *Entry) matchesSearch(needle string) bool {
	if strings.Contains(strings.ToLower(string(e.Title)), needle) {
		return true
	}
	// 仅原有元数据可跨字段搜索，标题、父线程身份和预览不参与拼接。
	fields := [...]string{string(e.ThreadID), string(e.ProviderFamily), e.ProviderWire, e.Model, e.CreationCWD}
	if strings.Contains(needle, " ") {
		return strings.Contains(strings.ToLower(strings.Join(fields[:], " ")), needle)
	}
	for _, field := range fields {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	return false
}

// Preferred 返回定位身份在全部匹配中的下标，未命中为 -1。
func (m Matches) Preferred() int { return m.preferred }

// Len 返回匹配总数，未筛选的连续集合无需额外下标。
func (m Matches) Len() int { return m.prefix + len(m.positions) }

// At 只交付该位置的值拷贝，用于身份复核与离线列表摘要。
func (m Matches) At(position int) (Entry, bool) {
	if position < 0 || position >= m.Len() {
		return Entry{}, false
	}
	if position >= m.prefix {
		position = m.positions[position-m.prefix]
	}
	return m.entries[position], true
}

// ListResult 是一次匹配中的连续页。范围总数已扣除源线程。
type ListResult struct {
	Entries                  []Entry
	Start, ScopeCount, Total int
	HasMore                  bool
}

// Page 按全局起点取页，空集合只有首页有效。
func (m Matches) Page(ctx context.Context, start, limit int) (ListResult, error) {
	if err := ctx.Err(); err != nil {
		return ListResult{}, err
	}
	total := m.Len()
	if limit < 1 || limit > MaximumListLimit || start < 0 || start != 0 && start >= total {
		return ListResult{}, errors.New("invalid session page bounds")
	}
	count := min(limit, total-start)
	page := ListResult{Start: start, Total: total, ScopeCount: m.scopeCount, HasMore: count < total-start, Entries: make([]Entry, count)}
	for i := range page.Entries {
		page.Entries[i], _ = m.At(start + i)
	}
	if err := ctx.Err(); err != nil {
		return ListResult{}, err
	}
	return page, nil
}
