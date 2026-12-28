package mcp

import (
	"context"
	"crypto/tls"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"

	"easycode/internal/secret"

	"resty.dev/v3"
)

const (
	PackageBlocked   Failure = "package_source_blocked"
	BadPackage       Failure = "unsupported_package"
	Integrity        Failure = "package_integrity_failed"
	PackageLimit     Failure = "package_limit"
	DeniedDownload   Failure = "download_denied"
	npmHost                  = "registry.npmjs.org"
	pythonHost               = "pypi.org"
	wheelHost                = "files.pythonhosted.org"
	maxDownloads             = 128 << 20
	maxDistributions         = 512
)

type packageDialer struct {
	resolve func(context.Context, string, string) ([]netip.Addr, error)
	connect func(context.Context, string, string) (net.Conn, error)
}

func publicAddress(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsGlobalUnicast() || addr.IsPrivate() || addr.Zone() != "" {
		return false
	}
	// 非公网特殊用途地址也可能被系统归入单播。
	for _, block := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20"} {
		prefix, _ := netip.ParsePrefix(block)
		if prefix.Contains(addr) {
			return false
		}
	}
	return addr.Is4() || addr.As16()[0]&0xe0 == 0x20
}

func (d packageDialer) dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port != "443" || network != "tcp" || host != npmHost && host != pythonHost && host != wheelHost {
		return nil, PackageBlocked
	}
	ips, err := d.resolve(ctx, "ip", host+".")
	if err != nil || len(ips) == 0 {
		return nil, PackageBlocked
	}
	for _, ip := range ips {
		if !publicAddress(ip) {
			return nil, PackageBlocked
		}
	}
	for _, ip := range ips {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		c, err := d.connect(ctx, "tcp", netip.AddrPortFrom(ip, 443).String())
		if err != nil {
			continue
		}
		remote, ok := c.RemoteAddr().(*net.TCPAddr)
		if !ok || remote.Port != 443 || remote.AddrPort().Addr().Unmap() != ip.Unmap() {
			c.Close()
			return nil, PackageBlocked
		}
		return c, nil
	}
	return nil, PackageBlocked
}

func packageTransport() http.RoundTripper {
	d := packageDialer{resolve: net.DefaultResolver.LookupNetIP, connect: (&net.Dialer{}).DialContext}
	return &http.Transport{DialContext: d.dial, DisableCompression: true, MaxIdleConns: 3,
		MaxResponseHeaderBytes: 64 << 10, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
}

// registry 归单次准备操作串行持有。元数据只开放已登记的名称，制品还须匹配锁内摘要。
type registry struct {
	fetched   func(int64)
	check     func(context.Context) error
	client    *resty.Client
	kind      entryKind
	names     map[string]bool
	remaining int64
}

func openRegistry(kind entryKind, top string, transport http.RoundTripper) *registry {
	client := resty.New().SetLogger(secret.DiscardLogger{}).SetTransport(transport).
		SetCookieJar(nil).SetRedirectPolicy(resty.RedirectNoPolicy()).SetRetryCount(0).SetResponseDoNotParse(true)
	return &registry{client: client, kind: kind, names: map[string]bool{top: true}, remaining: maxDownloads}
}

func (r *registry) close() {
	r.client.Close()
	r.names = nil
}

func (r *registry) register(name string) error {
	if r.kind == npmPackage && !npmName(name) || r.kind == wheelPackage && !pythonName(name) {
		return BadPackage
	}
	if !r.names[name] && len(r.names) >= maxDistributions {
		return PackageLimit
	}
	r.names[name] = true
	return nil
}

func (r *registry) metadata(ctx context.Context, name string) ([]byte, error) {
	if !r.names[name] {
		return nil, PackageBlocked
	}
	if r.kind == npmPackage {
		return r.get(ctx, "https://"+npmHost+"/"+strings.ReplaceAll(name, "/", "%2f"), "application/vnd.npm.install-v1+json")
	}
	return r.get(ctx, "https://"+pythonHost+"/simple/"+name+"/", "application/vnd.pypi.simple.v1+json")
}

func (r *registry) artifact(ctx context.Context, name, uri string) ([]byte, error) {
	if !r.names[name] || !allowedArtifact(r.kind, name, uri) {
		return nil, PackageBlocked
	}
	return r.get(ctx, uri, "application/octet-stream")
}

func allowedArtifact(kind entryKind, name, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		u.Path != path.Clean(u.Path) || u.RawPath != "" || strings.ContainsAny(u.Path, "%\\") || raw != u.String() {
		return false
	}
	switch kind {
	case npmPackage:
		return u.Host == npmHost && path.Dir(u.Path) == "/"+name+"/-" && strings.HasSuffix(u.Path, ".tgz")
	case wheelPackage:
		return u.Host == wheelHost && strings.HasPrefix(u.Path, "/packages/") && strings.HasSuffix(u.Path, ".whl")
	}
	return false
}

func (r *registry) get(ctx context.Context, uri, accept string) ([]byte, error) {
	if r.check != nil {
		if err := r.check(ctx); err != nil {
			return nil, err
		}
	}
	if r.remaining <= 0 {
		return nil, PackageLimit
	}
	req := r.client.R().SetContext(ctx).SetHeader("Accept", accept).SetHeader("Accept-Encoding", "identity")
	resp, err := req.Get(uri)
	if resp != nil && resp.RawResponse != nil && resp.RawResponse.Body != nil {
		defer resp.RawResponse.Body.Close()
	}
	if err != nil || resp == nil || resp.StatusCode() != http.StatusOK {
		return nil, PackageBlocked
	}
	raw := resp.RawResponse
	if raw.TLS == nil || len(raw.TLS.VerifiedChains) == 0 || raw.Request == nil || raw.Request.URL.String() != uri ||
		raw.Header.Get("Content-Encoding") != "" && raw.Header.Get("Content-Encoding") != "identity" {
		return nil, PackageBlocked
	}
	content, _, err := mime.ParseMediaType(raw.Header.Get("Content-Type"))
	if err != nil {
		return nil, PackageBlocked
	}
	switch accept {
	case "application/octet-stream":
		switch content {
		case "application/octet-stream", "application/gzip", "application/x-gzip", "application/x-tar":
		case "binary/octet-stream":
			// PyPI 文件站的部分 wheel 使用此类型，下载后仍须按索引核验 SHA-256。
			if r.kind != wheelPackage {
				return nil, PackageBlocked
			}
		default:
			return nil, PackageBlocked
		}
	default:
		if content != "application/json" && content != accept {
			return nil, PackageBlocked
		}
	}
	if raw.ContentLength > r.remaining {
		return nil, PackageLimit
	}
	b, err := io.ReadAll(io.LimitReader(raw.Body, r.remaining+1))
	r.remaining -= int64(len(b))
	if r.remaining < 0 {
		return nil, PackageLimit
	}
	if err != nil || raw.ContentLength >= 0 && int64(len(b)) != raw.ContentLength {
		return nil, PackageBlocked
	}
	if r.fetched != nil {
		r.fetched(maxDownloads - r.remaining)
	}
	return b, nil
}
