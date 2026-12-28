//go:build darwin || linux

package mcp

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type packageFixture func(*http.Request) (*http.Response, error)

func (f packageFixture) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func fixtureResponse(req *http.Request, content string, data io.Reader) *http.Response {
	return &http.Response{Request: req, StatusCode: 200, Header: http.Header{"Content-Type": []string{content}}, Body: io.NopCloser(data), ContentLength: -1, TLS: &tls.ConnectionState{VerifiedChains: [][]*x509.Certificate{{{}}}}}
}

func TestRegistryBoundaries(t *testing.T) {
	ctx := t.Context()
	var requests int
	fixture := packageFixture(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.Method != "GET" || req.URL.Host != npmHost || req.URL.Scheme != "https" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
			t.Fatal("unexpected registry request")
		}
		r := fixtureResponse(req, "application/json", strings.NewReader("{}"))
		switch requests {
		case 1:
			if req.URL.Path != "/@scope/example" {
				t.Fatal("wrong package")
			}
		case 2:
			r.StatusCode = 302
			r.Header.Set("Location", "https://unrelated.invalid")
		case 3:
			r.TLS = nil
		}
		return r, nil
	})
	r := openRegistry(npmPackage, "@scope/example", fixture)
	defer r.close()
	if _, err := r.metadata(ctx, "other"); err != PackageBlocked {
		t.Fatal(err)
	}
	for _, uri := range []string{"https://registry.npmjs.org@other.invalid/a.tgz", "https://registry.npmjs.org/@scope/example/-/%2e%2e/a.tgz", "https://registry.npmjs.org/@scope/example/-/a.tgz?key=x"} {
		if _, err := r.artifact(ctx, "@scope/example", uri); err != PackageBlocked {
			t.Fatal("invalid URL accepted")
		}
	}
	if requests != 0 {
		t.Fatal("request before registration")
	}
	if _, err := r.metadata(ctx, "@scope/example"); err != nil {
		t.Fatal(err)
	}
	if err := r.register("dependency"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := r.metadata(ctx, "dependency"); err != PackageBlocked {
			t.Fatal("unverified response")
		}
	}
	if requests != 3 {
		t.Fatal("followed redirect")
	}
	r.remaining = 1
	if _, err := r.metadata(ctx, "dependency"); err != PackageLimit {
		t.Fatal("actual output not counted")
	}
	binary := packageFixture(func(req *http.Request) (*http.Response, error) {
		return fixtureResponse(req, "binary/octet-stream", strings.NewReader("wheel")), nil
	})
	wheels := openRegistry(wheelPackage, "example", binary)
	defer wheels.close()
	if _, err := wheels.metadata(ctx, "example"); err != PackageBlocked {
		t.Fatal("binary index accepted")
	}
	if data, err := wheels.artifact(ctx, "example", "https://files.pythonhosted.org/packages/example.whl"); err != nil || string(data) != "wheel" {
		t.Fatalf("PyPI wheel rejected: %v", err)
	}
	tarballs := openRegistry(npmPackage, "example", binary)
	defer tarballs.close()
	if _, err := tarballs.artifact(ctx, "example", "https://registry.npmjs.org/example/-/example.tgz"); err != PackageBlocked {
		t.Fatal("PyPI response type accepted by npm")
	}
	d := packageDialer{
		resolve: func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("::ffff:127.0.0.1")}, nil
		},
		connect: func(context.Context, string, string) (net.Conn, error) {
			t.Fatal("dialed a mixed private answer")
			return nil, nil
		},
	}
	if _, err := d.dial(ctx, "tcp", npmHost+":443"); err != PackageBlocked {
		t.Fatal(err)
	}
}

func TestSingleUseReview(t *testing.T) {
	loc := Locations{Home: t.TempDir(), Workspace: t.TempDir()}
	dir := filepath.Join(loc.Home, ".config/easycode")
	file := filepath.Join(dir, "mcp.json")
	raw := []byte(`{"mcpServers":{"clock":{"command":"uvx","args":["clock"]}}}`)
	if os.MkdirAll(dir, 0700) != nil || os.WriteFile(file, raw, 0600) != nil {
		t.Fatal("configuration")
	}
	inv, err := Load(t.Context(), loc)
	if err != nil || len(inv.Servers) != 1 {
		t.Fatal(err)
	}
	key := reviewKey{activation: "here", request: "request", generation: 1}
	c := consent{key: key, source: inv.Servers[0]}
	other := key
	other.update = true
	if c.accept(t.Context(), loc, other) != DeniedDownload || c.accept(t.Context(), loc, key) != nil || c.accept(t.Context(), loc, key) != DeniedDownload {
		t.Fatal("approval reuse")
	}
	if os.Rename(file, file+".previous") != nil || os.WriteFile(file, raw, 0600) != nil {
		t.Fatal("replacement")
	}
	if err = inv.Servers[0].recheck(t.Context(), loc); err != SourceChanged {
		t.Fatal("same-name configuration substitution")
	}
}
