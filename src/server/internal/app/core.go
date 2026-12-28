package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// CoreStatus 描述 mihomo 内核当前状态。
type CoreStatus struct {
	Running    bool       `json:"running"`
	PID        int        `json:"pid,omitempty"`
	Version    string     `json:"version,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	CorePath   string     `json:"core_path"`
	CoreSource string     `json:"core_source,omitempty"` // bundled（应用包内置）或 managed（数据目录中的在线更新版本）
	CoreExists bool       `json:"core_exists"`
	LastExit   string     `json:"last_exit,omitempty"`
	LastError  string     `json:"last_error,omitempty"`
}

// Core 负责 mihomo 子进程的启动、停止与状态维护。
type Core struct {
	paths Paths

	opMu sync.Mutex // 串行化 Start / Stop / Restart
	mu   sync.Mutex // 保护以下状态字段

	cmd        *exec.Cmd
	pid        int
	version    string
	ctrlSocket string // mihomo 控制接口 Unix Socket 路径（仅本机 Unix Socket，不监听 TCP）
	secret     string
	startedAt  time.Time
	lastExit   string
	lastError  string
}

func NewCore(paths Paths) *Core {
	return &Core{paths: paths}
}

func (c *Core) coreExists() bool {
	st, err := os.Stat(c.effectiveCorePath())
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}

// Status 返回内核当前状态快照。
func (c *Core) Status() CoreStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := CoreStatus{
		Running:    c.cmd != nil,
		PID:        c.pid,
		Version:    c.version,
		CorePath:   c.effectiveCorePath(),
		CoreSource: c.coreSource(),
		CoreExists: c.coreExists(),
		LastExit:   c.lastExit,
		LastError:  c.lastError,
	}
	if !c.startedAt.IsZero() {
		t := c.startedAt
		st.StartedAt = &t
	}
	return st
}

// Running 返回内核是否处于运行状态。
func (c *Core) Running() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cmd != nil
}

// Endpoint 返回运行中内核的控制接口 Unix Socket 路径与密钥；内核未运行时返回空。
func (c *Core) Endpoint() (string, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cmd == nil {
		return "", ""
	}
	sock := c.ctrlSocket
	if sock == "" {
		sock = c.paths.ControllerSocket()
	}
	return sock, c.secret
}

// unixHTTPClient 返回通过 Unix Socket 访问 mihomo 控制接口的 HTTP 客户端（不走 TCP、不走环境变量代理）。
func unixHTTPClient(socketPath string, timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socketPath)
			},
			DisableKeepAlives: true,
		},
	}
}

// removeControllerSocket 清理 mihomo 控制接口 Unix Socket 残留文件（幂等）。
func removeControllerSocket(path string) {
	if path == "" {
		return
	}
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSocket != 0 {
		_ = os.Remove(path)
	}
}

func checkTCPPortFree(port int) error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return err
	}
	return ln.Close()
}

func checkUDPPortFree(port int) error {
	pc, err := net.ListenPacket("udp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	return pc.Close()
}

func rotateLogIfNeeded(path string, limit int64) {
	st, err := os.Stat(path)
	if err != nil || st.Size() < limit {
		return
	}
	_ = os.Rename(path, path+".1")
}

func (c *Core) logTailHint() string {
	lines, err := tailFile(filepath.Join(c.paths.LogsDir, "mihomo.log"), 30, 16<<10)
	if err != nil || len(lines) == 0 {
		return ""
	}
	var picked []string
	for i := len(lines) - 1; i >= 0 && len(picked) < 2; i-- {
		l := strings.TrimSpace(lines[i])
		low := strings.ToLower(l)
		if l == "" {
			continue
		}
		if strings.Contains(low, "error") || strings.Contains(low, "fatal") || strings.Contains(low, "failed") || strings.Contains(low, "invalid") || strings.Contains(low, "permission denied") || strings.Contains(low, "address already in use") {
			picked = append([]string{l}, picked...)
		}
	}
	if len(picked) == 0 {
		picked = []string{strings.TrimSpace(lines[len(lines)-1])}
	}
	msg := strings.Join(picked, "；")
	if len(msg) > 360 {
		msg = msg[:360] + "…"
	}
	return msg
}

// httpVersion 通过 Unix Socket 查询 mihomo 控制接口的 /version，成功返回版本号。
func httpVersion(socketPath, secret string) string {
	if socketPath == "" {
		return ""
	}
	client := unixHTTPClient(socketPath, 1500*time.Millisecond)
	req, err := http.NewRequest(http.MethodGet, "http://unix/version", nil)
	if err != nil {
		return ""
	}
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&v); err != nil {
		return ""
	}
	return v.Version
}

// Start 在未运行时启动 mihomo。已运行则直接返回 nil。
// profileContent、s 与 ov 用于生成运行配置。
func (c *Core) Start(profileContent []byte, s Settings, ov OverwriteConfig) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	return c.startLocked(profileContent, s, ov)
}

// Stop 停止 mihomo（SIGTERM，超时后 SIGKILL 整个进程组）。
func (c *Core) Stop() error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.mu.Lock()
	cmd, pid := c.cmd, c.pid
	if cmd == nil {
		c.mu.Unlock()
		return nil
	}
	c.cmd = nil
	c.pid = 0
	c.version = ""
	sock := c.ctrlSocket
	c.ctrlSocket = ""
	c.secret = ""
	c.startedAt = time.Time{}
	c.mu.Unlock()

	c.terminate(cmd, pid)
	removeControllerSocket(sock)
	return nil
}

// Restart 使用给定配置重启 mihomo。
func (c *Core) Restart(profileContent []byte, s Settings, ov OverwriteConfig) error {
	c.opMu.Lock()
	defer c.opMu.Unlock()
	c.stopLocked()
	return c.startLocked(profileContent, s, ov)
}

// stopLocked 与 Stop 相同，但调用方已持有 opMu。
func (c *Core) stopLocked() {
	c.mu.Lock()
	cmd, pid := c.cmd, c.pid
	if cmd == nil {
		c.mu.Unlock()
		return
	}
	c.cmd = nil
	c.pid = 0
	c.version = ""
	sock := c.ctrlSocket
	c.ctrlSocket = ""
	c.secret = ""
	c.startedAt = time.Time{}
	c.mu.Unlock()
	c.terminate(cmd, pid)
	removeControllerSocket(sock)
}

func (c *Core) terminate(cmd *exec.Cmd, pid int) {
	if pid <= 0 {
		return
	}
	// 进程组方式启动，向整个组发送 TERM
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(-pid, 0); err != nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	time.Sleep(200 * time.Millisecond)
}

// startLocked 调用方必须持有 opMu。
func (c *Core) startLocked(profileContent []byte, s Settings, ov OverwriteConfig) error {
	c.mu.Lock()
	if c.cmd != nil {
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()

	corePath := c.effectiveCorePath()
	if !c.coreExists() {
		msg := fmt.Sprintf("未找到可执行的 mihomo 内核：%s，请确认应用包完整或重新安装", corePath)
		c.setLastError(msg)
		return errors.New(msg)
	}

	if err := os.MkdirAll(c.paths.RuntimeDir, 0o700); err != nil {
		return fmt.Errorf("创建运行目录失败：%w", err)
	}
	// 运行目录含控制接口 Socket（以及密钥运行配置），仅允许包用户访问
	_ = os.Chmod(c.paths.RuntimeDir, 0o700)
	if err := os.MkdirAll(c.paths.LogsDir, 0o755); err != nil {
		return fmt.Errorf("创建日志目录失败：%w", err)
	}
	if err := copyGeoAssets(c.paths, false); err != nil {
		return err
	}

	sockPath := c.paths.ControllerSocket()
	runtimeCfg, err := BuildRuntimeConfig(profileContent, s, ov, sockPath)
	if err != nil {
		c.setLastError(err.Error())
		return err
	}

	// 端口占用预检（此时内核已停止）；mihomo 控制接口只监听 Unix Socket，不占用 TCP 端口
	portChecks := []struct {
		name  string
		port  int
		check func(int) error
	}{}
	for _, pp := range enabledProxyPorts(s) {
		portChecks = append(portChecks, struct {
			name  string
			port  int
			check func(int) error
		}{pp.Name, pp.Port, checkTCPPortFree})
	}
	portChecks = append(portChecks,
		struct {
			name  string
			port  int
			check func(int) error
		}{"DNS 端口（TCP）", s.DNSPort, checkTCPPortFree},
		struct {
			name  string
			port  int
			check func(int) error
		}{"DNS 端口（UDP）", s.DNSPort, checkUDPPortFree},
	)
	if s.TProxyEnable {
		portChecks = append(portChecks,
			struct {
				name  string
				port  int
				check func(int) error
			}{"TProxy 端口（TCP）", s.TProxyPort, checkTCPPortFree},
			struct {
				name  string
				port  int
				check func(int) error
			}{"TProxy 端口（UDP）", s.TProxyPort, checkUDPPortFree},
		)
	}
	for _, pc := range portChecks {
		if err := pc.check(pc.port); err != nil {
			msg := fmt.Sprintf("%s %d 已被占用，请在设置中更换端口", pc.name, pc.port)
			c.setLastError(msg)
			return errors.New(msg)
		}
	}

	// 清理上次残留的控制 Socket（mihomo 退出后不会自动删除 Socket 文件）
	removeControllerSocket(sockPath)

	cfgPath := filepath.Join(c.paths.RuntimeDir, "config.yaml")
	if err := atomicWriteFile(cfgPath, runtimeCfg, 0o600); err != nil {
		msg := fmt.Sprintf("写入运行配置失败：%v", err)
		c.setLastError(msg)
		return errors.New(msg)
	}

	logPath := filepath.Join(c.paths.LogsDir, "mihomo.log")
	rotateLogIfNeeded(logPath, 8<<20)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		msg := fmt.Sprintf("无法打开内核日志文件：%v", err)
		c.setLastError(msg)
		return errors.New(msg)
	}

	cmd := exec.Command(corePath, "-d", c.paths.DataDir, "-f", cfgPath)
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(), "HOME="+c.paths.DataDir)
	// 独立进程组，便于停止时连同可能的子进程一起回收。
	// 注意：不使用 Pdeathsig —— Go 运行时可能销毁创建子进程的线程，导致内核被误杀。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		logFile.Close()
		removeControllerSocket(sockPath)
		msg := fmt.Sprintf("启动 mihomo 内核失败：%v", err)
		c.setLastError(msg)
		return errors.New(msg)
	}
	// 子进程已继承文件描述符，父进程可以关闭
	_ = logFile.Close()

	pid := cmd.Process.Pid
	c.mu.Lock()
	c.cmd = cmd
	c.pid = pid
	c.startedAt = time.Now()
	c.ctrlSocket = sockPath
	c.secret = s.Secret
	c.lastError = ""
	c.lastExit = ""
	c.mu.Unlock()

	// 等待进程退出并同步状态
	go func(ch *exec.Cmd, p int) {
		err := ch.Wait()
		exitedCurrent := false
		c.mu.Lock()
		if c.cmd == ch {
			if err != nil {
				c.lastExit = err.Error()
			} else {
				c.lastExit = fmt.Sprintf("内核进程已退出（pid=%d）", p)
			}
			c.cmd = nil
			c.pid = 0
			c.version = ""
			c.ctrlSocket = ""
			c.secret = ""
			c.startedAt = time.Time{}
			exitedCurrent = true
		}
		c.mu.Unlock()
		if exitedCurrent {
			removeControllerSocket(sockPath)
		}
	}(cmd, pid)

	// 等待控制接口就绪（最长 10 秒）；期间不持有 c.mu，进程退出时由上面的 goroutine 清理状态
	deadline := time.Now().Add(10 * time.Second)
	for {
		c.mu.Lock()
		gone := c.cmd != cmd
		ver := c.version
		c.mu.Unlock()
		if gone {
			removeControllerSocket(sockPath)
			hint := c.logTailHint()
			msg := "mihomo 内核启动失败"
			if hint != "" {
				msg += "：" + hint
			}
			c.setLastError(msg)
			return errors.New(msg)
		}
		// mihomo 创建 Unix Socket 后默认权限较宽（0666），进程启动后立即收紧为 0600
		if fi, serr := os.Stat(sockPath); serr == nil && fi.Mode()&os.ModeSocket != 0 {
			_ = os.Chmod(sockPath, 0o600)
		}
		if ver == "" {
			if v := httpVersion(sockPath, s.Secret); v != "" {
				_ = os.Chmod(sockPath, 0o600)
				c.mu.Lock()
				if c.cmd == cmd {
					c.version = v
				}
				c.mu.Unlock()
			}
		}
		c.mu.Lock()
		ready := c.cmd == cmd && c.version != ""
		c.mu.Unlock()
		if ready {
			return nil
		}
		if time.Now().After(deadline) {
			c.mu.Lock()
			cmd, pid := c.cmd, c.pid
			c.cmd = nil
			c.pid = 0
			c.version = ""
			c.ctrlSocket = ""
			c.secret = ""
			c.startedAt = time.Time{}
			c.mu.Unlock()
			if cmd != nil {
				c.terminate(cmd, pid)
			}
			removeControllerSocket(sockPath)
			hint := c.logTailHint()
			msg := "mihomo 内核启动超时（10 秒内控制接口未就绪）"
			if hint != "" {
				msg += "：" + hint
			}
			c.setLastError(msg)
			return errors.New(msg)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func (c *Core) setLastError(msg string) {
	c.mu.Lock()
	c.lastError = msg
	c.mu.Unlock()
}

// PatchConfig 通过 Unix Socket 访问 mihomo 的 PATCH /configs 热更新配置字段（例如代理模式 mode），无需重启内核。
func (c *Core) PatchConfig(payload map[string]any) error {
	sockPath, secret := c.Endpoint()
	if sockPath == "" {
		return errors.New("内核未运行")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPatch, "http://unix/configs", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if secret != "" {
		req.Header.Set("Authorization", "Bearer "+secret)
	}
	client := unixHTTPClient(sockPath, 5*time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("mihomo 返回 HTTP %d：%s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}
