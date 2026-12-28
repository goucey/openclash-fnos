package tunhelper

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// writeFakeCore 在临时目录创建 .../core/mihomo 形式的伪 ELF 可执行文件。
func writeFakeCore(t *testing.T, dir string) string {
	t.Helper()
	coreDir := filepath.Join(dir, "core")
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(coreDir, "mihomo")
	data := append([]byte("\x7fELF"), make([]byte, 2048)...)
	if err := os.WriteFile(path, data, 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestValidateCorePath(t *testing.T) {
	dir := t.TempDir()
	good := writeFakeCore(t, dir)
	if err := ValidateCorePath(good); err != nil {
		t.Fatalf("合法内核路径校验失败：%v", err)
	}

	// 路径不是以 /core/mihomo 结尾
	other := filepath.Join(dir, "notcore")
	if err := os.WriteFile(other, append([]byte("\x7fELF"), make([]byte, 2048)...), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCorePath(other); err == nil {
		t.Errorf("非 /core/mihomo 路径应被拒绝")
	}
	// 相对路径 / 未规范化路径
	if err := ValidateCorePath("core/mihomo"); err == nil {
		t.Errorf("相对路径应被拒绝")
	}
	if err := ValidateCorePath(dir + "/core/../core/mihomo"); err == nil {
		t.Errorf("未规范化路径应被拒绝")
	}
	// 非 ELF
	badElf := filepath.Join(dir, "bad", "core", "mihomo")
	if err := os.MkdirAll(filepath.Dir(badElf), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badElf, []byte("#!/bin/sh\necho hi\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCorePath(badElf); err == nil || !strings.Contains(err.Error(), "ELF") && !strings.Contains(err.Error(), "大小") {
		t.Errorf("非 ELF 应被拒绝，实际：%v", err)
	}
	// 符号链接
	link := filepath.Join(dir, "link", "core", "mihomo")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(good, link); err != nil {
		t.Fatal(err)
	}
	if err := ValidateCorePath(link); err == nil {
		t.Errorf("符号链接应被拒绝")
	}
	// 缺少文件
	if err := ValidateCorePath(filepath.Join(dir, "missing", "core", "mihomo")); err == nil {
		t.Errorf("不存在的文件应被拒绝")
	}
}

func TestSetCoreCaps(t *testing.T) {
	path := writeFakeCore(t, t.TempDir())
	// 初始没有能力
	if has, err := HasCoreCaps(path); err != nil || has {
		t.Fatalf("初始不应具备能力：has=%v err=%v", has, err)
	}
	if err := SetCoreCaps(path, true); err != nil {
		if errors.Is(err, syscall.ENOTSUP) || strings.Contains(err.Error(), "不支持 security.capability") {
			t.Skipf("当前文件系统不支持 security.capability：%v", err)
		}
		t.Fatalf("设置能力失败：%v", err)
	}
	has, err := HasCoreCaps(path)
	if err != nil || !has {
		t.Fatalf("设置后应具备 CAP_NET_ADMIN|CAP_NET_RAW：has=%v err=%v", has, err)
	}
	// 校验 xattr 原始值符合 VFS_CAP_REVISION_2 + effective + mask 0x3000
	buf := make([]byte, 64)
	n, err := syscall.Getxattr(path, xattrName, buf)
	if err != nil {
		t.Fatalf("读取扩展属性失败：%v", err)
	}
	if n != 20 || buf[0] != 0x01 || buf[1] != 0x00 || buf[2] != 0x00 || buf[3] != 0x02 {
		t.Errorf("security.capability 头部不正确：n=%d % x", n, buf[:minInt(n, 8)])
	}
	if buf[4] != 0x00 || buf[5] != 0x30 {
		t.Errorf("permitted mask 应为 0x3000：% x", buf[:8])
	}

	// 重复设置幂等
	if err := SetCoreCaps(path, true); err != nil {
		t.Fatalf("重复设置应幂等：%v", err)
	}
	// 清除
	if err := SetCoreCaps(path, false); err != nil {
		t.Fatalf("清除能力失败：%v", err)
	}
	if has, err := HasCoreCaps(path); err != nil || has {
		t.Errorf("清除后不应具备能力：has=%v err=%v", has, err)
	}
	// 重复清除幂等
	if err := SetCoreCaps(path, false); err != nil {
		t.Errorf("重复清除应幂等：%v", err)
	}
	// 非法路径不允许设置
	if err := SetCoreCaps(filepath.Join(t.TempDir(), "evil"), true); err == nil {
		t.Errorf("非法路径应被拒绝")
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestServerProtocol(t *testing.T) {
	helper := &Helper{Version: "test-version"}
	sock := filepath.Join(t.TempDir(), "helper.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, ln, helper, []uint32{uint32(os.Getuid())}) }()
	defer func() {
		cancel()
		_ = ln.Close()
		<-done
	}()

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	send := func(req map[string]any) Response {
		raw, _ := json.Marshal(req)
		raw = append(raw, '\n')
		if _, err := conn.Write(raw); err != nil {
			t.Fatal(err)
		}
		if !scanner.Scan() {
			t.Fatalf("读取响应失败：%v", scanner.Err())
		}
		var resp Response
		if err := json.Unmarshal(scanner.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return resp
	}

	if r := send(map[string]any{"action": "status"}); !r.OK || r.Status == nil || r.Status.Version != "test-version" || r.Status.Protocol != ProtocolVersion {
		t.Fatalf("status 响应不正确：%+v", r)
	}
	path := writeFakeCore(t, t.TempDir())
	if r := send(map[string]any{"action": "set_caps", "params": SetCapsParams{Enable: true, Paths: []string{path}}}); !r.OK {
		t.Fatalf("set_caps 失败：%+v", r)
	}
	r := send(map[string]any{"action": "caps_status", "params": CapsStatusParams{Paths: []string{path}}})
	if !r.OK || !r.Caps[path] {
		t.Fatalf("caps_status 应显示已设置：%+v", r)
	}
	if r := send(map[string]any{"action": "set_caps", "params": SetCapsParams{Enable: false, Paths: []string{path}}}); !r.OK {
		t.Fatalf("清除能力失败：%+v", r)
	}
	r = send(map[string]any{"action": "caps_status", "params": CapsStatusParams{Paths: []string{path}}})
	if !r.OK || r.Caps[path] {
		t.Fatalf("清除后 caps_status 应为 false：%+v", r)
	}
	if r := send(map[string]any{"action": "set_caps", "params": SetCapsParams{Enable: true, Paths: []string{}}}); r.OK || r.Error == "" {
		t.Errorf("空路径应失败：%+v", r)
	}
	if r := send(map[string]any{"action": "unknown"}); r.OK || r.Error == "" {
		t.Errorf("未知动作应失败：%+v", r)
	}
	// 关闭写端测试 EOF 不崩溃
	_ = conn.(*net.UnixConn).CloseWrite()
	_, _ = io.ReadAll(conn)
}
