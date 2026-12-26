package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"easycode/internal/codec"
	"easycode/internal/domain"
	"easycode/internal/session/catalog"
)

var errSessionListChanged = errors.New("session list changed")

// sessionCursor 只是离线续页的一致性检查，不授予目标的读取权限。
type sessionCursor struct {
	thread  domain.ThreadID
	updated time.Time
	check   string
}

func parseSessionCursor(token string) (sessionCursor, error) {
	if token == "" {
		return sessionCursor{}, nil
	}
	invalid := errors.New("invalid session cursor")
	// 最长的 UTC 时间、完整标识、两个换行和校验值共 132 字节。
	if len(token) > 176 {
		return sessionCursor{}, invalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != token {
		return sessionCursor{}, invalid
	}
	stamp, rest, ok := strings.Cut(string(raw), "\n")
	if !ok {
		return sessionCursor{}, invalid
	}
	id, sum, ok := strings.Cut(rest, "\n")
	if !ok || len(sum) != hex.EncodedLen(sha256.Size) || strings.ToLower(sum) != sum {
		return sessionCursor{}, invalid
	}
	if _, err := hex.DecodeString(sum); err != nil {
		return sessionCursor{}, invalid
	}
	instant, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil || instant.IsZero() || instant.UTC().Format(time.RFC3339Nano) != stamp {
		return sessionCursor{}, invalid
	}
	thread, err := domain.ParseThreadID(id)
	if err != nil {
		return sessionCursor{}, invalid
	}
	return sessionCursor{thread: thread, updated: instant, check: sum}, nil
}

// 逐条编码固定字段，避免把完整 Catalog、日志路径或原始校验值纳入续页协议。
type listScopeKey struct {
	Scope  string `json:"scope"`
	CWD    string `json:"creation_cwd"`
	Search string `json:"search"`
}

type listEntryKey struct {
	Thread  domain.ThreadID       `json:"thread_id"`
	Parent  string                `json:"parent_thread_id"`
	Updated string                `json:"updated_at"`
	Title   domain.SessionTitle   `json:"title"`
	Family  domain.ProviderFamily `json:"provider_family"`
	Wire    string                `json:"provider_wire"`
	Model   string                `json:"model"`
	CWD     string                `json:"creation_cwd"`
}

func sessionListDigest(ctx context.Context, query catalog.ListQuery, matches catalog.Matches) ([]byte, error) {
	key := listScopeKey{Scope: "current", CWD: query.CreationCWD, Search: strings.ToLower(query.Search)}
	if query.Scope == catalog.ListAllDirectories {
		key.Scope = "all"
	}
	data, err := codec.MarshalStable(key)
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	hash.Write(append(data, '\n'))
	for i := 0; i < matches.Len(); i++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		e, _ := matches.At(i)
		data, err = codec.MarshalStable(listEntryKey{
			Thread: e.ThreadID, Parent: string(e.ParentThreadID), Updated: e.UpdatedAt.UTC().Format(time.RFC3339Nano),
			Title: e.Title, Family: e.ProviderFamily, Wire: e.ProviderWire, Model: e.Model, CWD: e.CreationCWD,
		})
		if err != nil {
			return nil, err
		}
		hash.Write(append(data, '\n'))
	}
	return hash.Sum(nil), ctx.Err()
}

func sessionAnchor(entry catalog.Entry) string {
	return entry.UpdatedAt.UTC().Format(time.RFC3339Nano) + "\n" + string(entry.ThreadID)
}

func cursorCheck(digest []byte, anchor string) string {
	sum := sha256.Sum256(append(digest, anchor...))
	return hex.EncodeToString(sum[:])
}

func encodeSessionCursor(digest []byte, entry catalog.Entry) string {
	anchor := sessionAnchor(entry)
	token := anchor + "\n" + cursorCheck(digest, anchor)
	return base64.RawURLEncoding.EncodeToString([]byte(token))
}

// sessionListPage 在输出前确认输入锚点。续页的两个锚点共用一次全量摘要。
func sessionListPage(ctx context.Context, matches catalog.Matches, query catalog.ListQuery, cursor sessionCursor, limit int) (catalog.ListResult, string, error) {
	var digest []byte
	var err error
	if cursor.thread != "" || matches.Len() > limit {
		digest, err = sessionListDigest(ctx, query, matches)
		if err != nil {
			return catalog.ListResult{}, "", err
		}
	}
	start := 0
	if cursor.thread != "" {
		anchor, ok := matches.At(matches.Preferred())
		start = matches.Preferred() + 1
		if !ok || start >= matches.Len() || anchor.ThreadID != cursor.thread || !cursor.updated.Equal(anchor.UpdatedAt) || cursor.check != cursorCheck(digest, sessionAnchor(anchor)) {
			return catalog.ListResult{}, "", errSessionListChanged
		}
	}
	page, err := matches.Page(ctx, start, limit)
	if err != nil || !page.HasMore {
		return page, "", err
	}
	return page, encodeSessionCursor(digest, page.Entries[len(page.Entries)-1]), nil
}
