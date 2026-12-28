package secret

import "strings"

// SensitiveText 识别外部工具不得展示或持久化的常见认证形式。自由文本仍需用户审阅。
func SensitiveText(text string) bool {
	return sensitive(text, false)
}

// ContainsCredential 检查脚本和资料中的认证值或敏感字段赋值，允许正文讨论字段名。
func ContainsCredential(text string) bool {
	return sensitive(text, true)
}

func sensitive(text string, assignmentsOnly bool) bool {
	s := strings.ToLower(text)
	// 规范 JSON 会转义内嵌文本的引号和换行，不能让反斜线黏住敏感字段名。
	if strings.Contains(s, "\\") {
		s = strings.ReplaceAll(s, `\"`, `"`)
		for _, sep := range []string{`\n`, `\r`, `\t`, `\b`, `\f`} {
			s = strings.ReplaceAll(s, sep, " ")
		}
	}
	for _, marker := range []string{"authorization:", "proxy-authorization:", "cookie:", "bearer ", "private key-----", "sk-ant-", "sk-proj-", "ghp_", "github_pat_", "npm_", "xoxb-"} {
		if strings.Contains(s, marker) {
			return true
		}
	}
	const delimiters = "=: \t\r\n\"',&?(){}[]"
	for s != "" {
		s = strings.TrimLeft(s, delimiters)
		n := strings.IndexAny(s, delimiters)
		if n < 0 {
			n = len(s)
		}
		field := s[:n]
		s = s[n:]
		if strings.HasPrefix(field, "sk-") && len(field) >= 16 {
			return true
		}
		after := strings.TrimLeft(s, " \t\r\n\"'")
		assigned := strings.HasPrefix(after, ":") || strings.HasPrefix(after, "=")
		if (!assignmentsOnly || assigned) && credentialField(field, assigned) {
			return true
		}
	}
	return false
}

func credentialField(field string, assigned bool) bool {
	key := strings.ReplaceAll(strings.TrimLeft(field, "-"), "-", "_")
	switch key {
	case "authorization", "cookie", "token", "secret":
		return true
	}
	// 环境变量常带服务前缀。只在赋值处匹配后缀，避免把普通工具名当作凭据。
	for _, name := range []string{"api_key", "apikey", "access_token", "auth_token", "refresh_token", "password", "client_secret", "private_key"} {
		if key == name || assigned && strings.HasSuffix(key, "_"+name) {
			return true
		}
	}
	return false
}
