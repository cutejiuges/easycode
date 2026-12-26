package builtin

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"hash"
	"io"
	"strconv"
	"strings"

	"easycode/internal/domain"
)

// gitBlob 将批量查询的位置映射回原始侧，区分缺失、空对象和读取失败。
type gitBlob struct {
	oid    string
	header string
	size   int
	target *string
}

func (repo *gitRepository) gitBlobs(ctx context.Context, c gitComparison) ([2]string, string, error) {
	var texts [2]string
	var blobs []gitBlob
	for i, side := range [...]gitSide{c.old, c.next} {
		if side.mode == "000000" || side.disk {
			continue
		}
		blobs = append(blobs, gitBlob{oid: side.oid, target: &texts[i]})
	}
	if notice, err := repo.readGitBlobs(ctx, blobs); notice != "" || err != nil {
		return [2]string{}, notice, err
	}
	return texts, "", nil
}

// readGitBlobs 同批校验所需对象。规则只需确认可读与完整，不保留正文。
func (repo *gitRepository) readGitBlobs(ctx context.Context, blobs []gitBlob) (string, error) {
	if len(blobs) == 0 {
		return "", nil
	}
	var request strings.Builder
	for _, blob := range blobs {
		request.WriteString(blob.oid + "\n")
	}
	input := []byte(request.String())
	headers, partial, err := repo.run(ctx, input, 128*len(blobs), "cat-file", "--batch-check")
	if err != nil {
		return "", err
	}
	if partial {
		return "", domain.GitPreviewFailed
	}
	total, notice, err := checkGitBlobs(string(headers), blobs)
	if err != nil || notice != "" {
		return notice, err
	}
	if total > 2*gitSideBytes+len(headers)+len(blobs) {
		return gitLargeFile, nil
	}
	payload, partial, err := repo.run(ctx, input, total, "cat-file", "--batch")
	if err != nil {
		return "", err
	}
	if partial {
		return "", domain.GitPreviewFailed
	}
	return unpackGitBlobs(string(payload), blobs)
}

// checkGitBlobs 按请求顺序核对完整对象编号及规范十进制长度。容量包含每个头和尾部分隔符。
func checkGitBlobs(data string, blobs []gitBlob) (int, string, error) {
	total := len(data) + len(blobs)
	for i := range blobs {
		blob := &blobs[i]
		header, rest, ok := strings.Cut(data, "\n")
		if !ok {
			return 0, "", domain.GitPreviewFailed
		}
		data = rest
		if header == blob.oid+" missing" {
			return 0, "", domain.GitObjectMissing
		}
		length, ok := strings.CutPrefix(header, blob.oid+" blob ")
		if !ok {
			return 0, "", domain.GitPreviewFailed
		}
		n, err := strconv.ParseUint(length, 10, 64)
		if err != nil || strconv.FormatUint(n, 10) != length {
			return 0, "", domain.GitPreviewFailed
		}
		if n > gitSideBytes {
			return 0, gitLargeFile, nil
		}
		blob.header = header + "\n"
		blob.size = int(n)
		total += blob.size
	}
	if data != "" {
		return 0, "", domain.GitPreviewFailed
	}
	return total, "", nil
}

func unpackGitBlobs(data string, blobs []gitBlob) (string, error) {
	var notice string
	for _, blob := range blobs {
		body, ok := strings.CutPrefix(data, blob.header)
		if !ok || len(body) <= blob.size || body[blob.size] != '\n' {
			if strings.HasPrefix(data, blob.oid+" missing\n") {
				return "", domain.GitObjectMissing
			}
			return "", domain.GitPreviewFailed
		}
		text := body[:blob.size]
		if !matchesGitBlob(blob.oid, text) {
			return "", domain.GitPreviewFailed
		}
		if !isWorkspaceText(text) {
			notice = gitBinaryFile
		} else if blob.target != nil {
			*blob.target = text
		}
		data = body[blob.size+1:]
	}
	if data != "" {
		return "", domain.GitPreviewFailed
	}
	return notice, nil
}

// Git 可能原样回显请求编号，需按仓库对象格式复算实际正文的身份。
func matchesGitBlob(oid, text string) bool {
	var digest hash.Hash
	if len(oid) == sha1.Size*2 {
		digest = sha1.New()
	} else {
		digest = sha256.New()
	}
	_, _ = io.WriteString(digest, "blob "+strconv.Itoa(len(text))+"\x00")
	_, _ = io.WriteString(digest, text)
	return hex.EncodeToString(digest.Sum(nil)) == oid
}
