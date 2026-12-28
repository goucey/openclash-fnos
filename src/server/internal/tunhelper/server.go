package tunhelper

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"syscall"
	"time"
)

// Helper 是无状态的 TUN 文件能力辅助器：只响应 status / set_caps / caps_status。
type Helper struct {
	Version string
}

// Status 返回 helper 状态与只读环境探测结果。
func (h *Helper) Status() Status {
	st := Status{
		Version:  h.Version,
		Protocol: ProtocolVersion,
		Ready:    true,
		Warnings: []string{},
	}
	if fi, err := os.Stat("/dev/net/tun"); err == nil && !fi.IsDir() {
		st.TunDevice = true
	} else {
		st.Warnings = append(st.Warnings, "未检测到 /dev/net/tun，TUN 模式无法使用")
	}
	if _, err := os.Stat("/sys/module/tun"); err != nil {
		st.Warnings = append(st.Warnings, "未检测到内核模块 tun（可能未加载或内核不支持 TUN）")
	}
	tp := TProxyStatusInfo()
	st.NFTables = tp.NFTables
	st.IPRoute = tp.IPRoute
	st.TProxyActive = tp.Active
	if !tp.Supported {
		st.Warnings = append(st.Warnings, "TProxy 不可用："+tp.Detail)
	}
	return st
}

type server struct {
	helper      *Helper
	allowedUIDs map[uint32]bool
}

// Serve 在已监听的 Unix Socket 上提供控制服务；ctx 取消时关闭 listener 并返回 nil。
func Serve(ctx context.Context, ln net.Listener, h *Helper, allowedUIDs []uint32) error {
	allowed := map[uint32]bool{}
	for _, uid := range allowedUIDs {
		allowed[uid] = true
	}
	// helper 自身进程的 UID 总是允许（便于本地调试，且同 UID 本来即可操作进程）
	allowed[uint32(os.Getuid())] = true
	s := &server{helper: h, allowedUIDs: allowed}

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			log.Printf("accept 失败：%v", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go s.handleConn(ctx, conn)
	}
}

func peerUID(conn net.Conn) (uint32, bool) {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return 0, false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return 0, false
	}
	var (
		uid    uint32
		credOk bool
	)
	_ = raw.Control(func(fd uintptr) {
		cred, err := syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
		if err != nil {
			return
		}
		uid = cred.Uid
		credOk = true
	})
	return uid, credOk
}

func (s *server) handleConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	uid, ok := peerUID(conn)
	if !ok || !s.allowedUIDs[uid] {
		return
	}
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 4096), MaxMessageSize)
	enc := json.NewEncoder(conn)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		resp := s.handleRequest(ctx, line)
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if err := enc.Encode(resp); err != nil {
			return
		}
	}
}

func (s *server) handleRequest(ctx context.Context, line []byte) Response {
	var req wireRequest
	if err := json.Unmarshal(line, &req); err != nil {
		return Response{OK: false, Error: "请求 JSON 解析失败"}
	}
	st := s.helper.Status()
	fail := func(err error) Response {
		return Response{OK: false, Error: err.Error(), Status: &st}
	}
	_ = ctx

	switch req.Action {
	case "status":
		return Response{OK: true, Status: &st}
	case "set_caps":
		var p SetCapsParams
		if len(req.Params) == 0 {
			return fail(errors.New("缺少 params"))
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(fmt.Errorf("params 解析失败：%v", err))
		}
		if len(p.Paths) == 0 {
			return fail(errors.New("paths 不能为空"))
		}
		if len(p.Paths) > 8 {
			return fail(errors.New("paths 不能超过 8 个"))
		}
		// 先校验全部路径，再统一设置 / 清除，避免部分修改
		for _, path := range p.Paths {
			if err := ValidateCorePath(path); err != nil {
				return fail(fmt.Errorf("%s：%v", path, err))
			}
		}
		for _, path := range p.Paths {
			if err := SetCoreCaps(path, p.Enable); err != nil {
				return fail(fmt.Errorf("%s：%v", path, err))
			}
		}
		return Response{OK: true, Status: &st}
	case "caps_status":
		var p CapsStatusParams
		if len(req.Params) == 0 {
			return fail(errors.New("缺少 params"))
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(fmt.Errorf("params 解析失败：%v", err))
		}
		if len(p.Paths) > 8 {
			return fail(errors.New("paths 不能超过 8 个"))
		}
		caps := map[string]bool{}
		for _, path := range p.Paths {
			has, err := HasCoreCaps(path)
			if err != nil {
				caps[path] = false
				continue
			}
			caps[path] = has
		}
		return Response{OK: true, Status: &st, Caps: caps}
	case "env_proxy_set":
		var p SystemProxyParams
		if len(req.Params) == 0 {
			return fail(errors.New("缺少 params"))
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(fmt.Errorf("params 解析失败：%v", err))
		}
		envState, err := ApplySystemProxy(p)
		if err != nil {
			return fail(err)
		}
		return Response{OK: true, Status: &st, Env: &envState}
	case "env_proxy_status":
		envState := SystemProxyStatus()
		return Response{OK: true, Status: &st, Env: &envState}
	case "env_proxy_cleanup":
		if err := CleanupSystemProxy(); err != nil {
			return fail(err)
		}
		envState := SystemProxyStatus()
		return Response{OK: true, Status: &st, Env: &envState}
	case "tproxy_apply":
		var p TProxyParams
		if len(req.Params) == 0 {
			return fail(errors.New("缺少 params"))
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(fmt.Errorf("params 解析失败：%v", err))
		}
		tp, err := ApplyTProxy(p)
		if err != nil {
			return Response{OK: false, Error: err.Error(), Status: &st, TProxy: &tp}
		}
		return Response{OK: true, Status: &st, TProxy: &tp}
	case "tproxy_clear":
		_ = ClearTProxy()
		tp := TProxyStatusInfo()
		return Response{OK: true, Status: &st, TProxy: &tp}
	case "tproxy_status":
		tp := TProxyStatusInfo()
		return Response{OK: true, Status: &st, TProxy: &tp}
	default:
		return fail(fmt.Errorf("未知动作：%s", req.Action))
	}
}

type wireRequest struct {
	Action string          `json:"action"`
	Params json.RawMessage `json:"params,omitempty"`
}
