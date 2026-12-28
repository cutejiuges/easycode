// Package stdio 负责受限服务的系统资源，不解释工具目录或消息。
package stdio

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"easycode/internal/extension/localfile"

	"golang.org/x/sys/unix"
)

var errImage = errors.New("read-only image unavailable")

const diskutil = "/usr/sbin/diskutil"

// Image 只管理本次挂载，不按卷名搜索，更不强制卸载其他设备。
type Image struct {
	root         *os.File
	path, device string
	fsid         unix.Fsid
	closing      atomic.Bool
	eject        func(context.Context, string) error
	done         chan struct{}
	err          error
}

func (i *Image) Path() string          { return i.path }
func (i *Image) Done() <-chan struct{} { return i.done }

func fixedCommand(ctx context.Context, program string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// 对受保护的系统工具及其父目录逐段检查。最终执行仍使用受系统保护的固定绝对路径。
func Protected(ctx context.Context, path string, directory bool) bool {
	for current := path; current != "/"; current = filepath.Dir(current) {
		dir := directory || current != path
		f, err := localfile.Open(ctx, current, dir, localfile.Options{})
		if err != nil {
			return false
		}
		var st unix.Stat_t
		err = unix.Fstat(int(f.Fd()), &st)
		f.Close()
		if err != nil || st.Uid != 0 || st.Mode&0022 != 0 || st.Mode&0001 == 0 || !dir && st.Mode&unix.S_IFMT != unix.S_IFREG {
			return false
		}
	}
	return true
}

func VerifySignature(ctx context.Context, path string) error {
	const verifier = "/usr/bin/codesign"
	if !Protected(ctx, verifier, false) || fixedCommand(ctx, verifier, "--verify", "--strict", path).Run() != nil {
		return errImage
	}
	return nil
}

// Attach 在挂载接纳后等系统返回设备归属。取消只能阻止交付，不能放弃已挂载的卷。
func Attach(ctx context.Context, staging string) (*Image, error) {
	if !Protected(ctx, diskutil, false) || !Protected(ctx, "/Volumes", true) {
		return nil, errImage
	}
	name := "easycode-mcp-" + rand.Text()
	file := filepath.Join(staging, "content.dmg")
	key := make([]byte, 65)
	var random [32]byte
	rand.Read(random[:])
	hex.Encode(key, random[:])
	clear(random[:])
	key[64] = '\n'
	defer clear(key)
	create := fixedCommand(ctx, diskutil, "image", "create", "from", "--encrypt", "--stdinpassphrase", "--format", "UDRO", "--volumeName", name, filepath.Join(staging, "content"), file)
	create.Stdin = bytes.NewReader(key)
	if create.Run() != nil || ctx.Err() != nil {
		return nil, errImage
	}
	img, err := localfile.Open(ctx, file, false, localfile.Options{})
	if err != nil {
		return nil, errImage
	}
	defer img.Close()
	var st unix.Stat_t
	if unix.Fstat(int(img.Fd()), &st) != nil || int(st.Uid) != os.Geteuid() || st.Nlink != 1 || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0022 != 0 {
		return nil, errImage
	}
	i := &Image{path: filepath.Join("/Volumes", name), done: make(chan struct{}), eject: ejectDevice}
	// 系统挂载一旦接纳，保留接收设备归属的责任。未知归属时保留预留，禁止猜测设备。
	marker := filepath.Join(staging, "attaching")
	if err := os.WriteFile(marker, []byte(name), 0600); err != nil {
		return nil, errImage
	}
	mount := i.path
	attach := fixedCommand(context.WithoutCancel(ctx), diskutil, "image", "attach", "--readOnly", "--nobrowse", "--mountOptions", "nodev,nosuid,owners", "--stdinpassphrase", "--plist", file)
	attach.Stdin = bytes.NewReader(key)
	result, err := attach.Output()
	if err != nil {
		return nil, errImage
	}
	device, point, err := mountedDevice(result)
	if err != nil {
		return nil, errImage
	}
	i.path, i.device = point, device
	i.root, err = localfile.Open(context.WithoutCancel(ctx), point, true, localfile.Options{})
	if err != nil {
		return nil, errImage
	}
	fs, err := i.verify(i.root)
	if err != nil {
		i.root.Close()
		return nil, err
	}
	i.fsid = fs.Fsid
	if mount != point || os.Remove(file) != nil || ctx.Err() != nil {
		if i.Close() == nil {
			os.Remove(marker)
		}
		return nil, errImage
	}
	if os.Remove(marker) != nil {
		i.Close()
		return nil, errImage
	}
	return i, nil
}

// 只读取单卷映像对应的设备和挂载点，不分析本地化命令行输出。
func mountedDevice(raw []byte) (string, string, error) {
	d := xml.NewDecoder(bytes.NewReader(raw))
	var mount, device, key, chosen string
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", "", errImage
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "dict":
				device = ""
				key = ""
			case "key":
				if d.DecodeElement(&key, &t) != nil {
					return "", "", errImage
				}
			case "string":
				var v string
				if d.DecodeElement(&v, &t) != nil {
					return "", "", errImage
				}
				switch key {
				case "dev-entry":
					device = strings.TrimPrefix(v, "/dev/")
				case "mount-point":
					mount = v
				}
				key = ""
			}
		case xml.EndElement:
			if t.Name.Local == "dict" && mount != "" && device != "" {
				if chosen != "" {
					return "", "", errImage
				}
				chosen = device
				device = ""
			}
		}
	}
	if !strings.HasPrefix(chosen, "disk") || strings.Trim(chosen[4:], "0123456789s") != "" || filepath.Dir(mount) != "/Volumes" || !strings.HasPrefix(filepath.Base(mount), "easycode-mcp-") {
		return "", "", errImage
	}
	return "/dev/" + chosen, mount, nil
}

func (i *Image) verify(root *os.File) (unix.Statfs_t, error) {
	var fs unix.Statfs_t
	var st unix.Stat_t
	const must = unix.MNT_RDONLY | unix.MNT_LOCAL | unix.MNT_NODEV | unix.MNT_NOSUID | unix.MNT_DONTBROWSE
	if unix.Fstatfs(int(root.Fd()), &fs) != nil || unix.Fstat(int(root.Fd()), &st) != nil ||
		int(st.Uid) != os.Geteuid() || st.Mode&0077 != 0 || fs.Flags&must != must || fs.Flags&unix.MNT_IGNORE_OWNERSHIP != 0 ||
		unix.ByteSliceToString(fs.Mntonname[:]) != i.path || unix.ByteSliceToString(fs.Mntfromname[:]) != i.device ||
		unix.ByteSliceToString(fs.Fstypename[:]) != "apfs" {
		return fs, errImage
	}
	return fs, nil
}

func (i *Image) Check(ctx context.Context) error {
	f, err := localfile.Open(ctx, i.path, true, localfile.Options{})
	if err != nil {
		return errImage
	}
	defer f.Close()
	fs, err := i.verify(f)
	if err != nil || fs.Fsid != i.fsid {
		return errImage
	}
	return nil
}

// Close 由资源所有者在使用者终止后调用。忙碌时仍持有责任，等待方可独立停止等待。
func (i *Image) Close() error {
	if !i.closing.CompareAndSwap(false, true) {
		<-i.done
		return i.err
	}
	i.err = i.release()
	close(i.done)
	return i.err
}

func ejectDevice(ctx context.Context, device string) error {
	return fixedCommand(ctx, diskutil, "eject", device).Run()
}

func (i *Image) release() error {

	i.root.Close()
	for {
		if err := i.Check(context.Background()); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := i.eject(ctx, i.device)
		cancel()
		if err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
}
