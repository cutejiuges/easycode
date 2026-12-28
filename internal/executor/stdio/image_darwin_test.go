package stdio

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// 真实挂载只在原生验收时执行。默认测试不改变挂载表。
func TestPrivateImage(t *testing.T) {
	if os.Getenv("EASYCODE_TEST_MCP_IMAGE") != "1" {
		t.Skip("requires explicit native mount acceptance")
	}
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "content")
	if os.Mkdir(dir, 0700) != nil || os.WriteFile(filepath.Join(dir, "source"), []byte("before"), 0400) != nil {
		t.Fatal("staging")
	}
	i, err := Attach(t.Context(), tmp)
	if err != nil {
		t.Fatal(err)
	}
	defer i.Close()
	if err = os.Rename(dir, dir+".old"); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(i.Path(), "source")
	b, err := os.ReadFile(file)
	if err != nil || string(b) != "before" || os.WriteFile(file, []byte("after"), 0600) == nil {
		t.Fatal("unstable snapshot")
	}
	if err = i.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	busy := make(chan struct{})
	retry := make(chan struct{})
	first := true
	i.eject = func(ctx context.Context, dev string) error {
		if first {
			first = false
			close(busy)
			<-retry
			return os.ErrPermission
		}
		return ejectDevice(ctx, dev)
	}
	result := make(chan error, 1)
	go func() { result <- i.Close(); close(result) }()
	<-busy
	select {
	case <-i.Done():
		t.Fatal("released busy image")
	default:
	}
	close(retry)
	if err = <-result; err != nil {
		t.Fatal(err)
	}
	<-i.Done()
	if _, err = os.Stat(i.Path()); !os.IsNotExist(err) {
		t.Fatal("mount survived close")
	}
}
