// Package tunhelper 实现 TUN 模式所需的可选本地特权 helper。
//
// TUN 模式下 mihomo 需要 CAP_NET_ADMIN（创建 tun 设备、设置路由 / 策略路由）与 CAP_NET_RAW。
// helper 本身不是 root，仅持有 CAP_SETFCAP：后端通过本机 Unix Socket 请求它为当前/内置
// mihomo 内核二进制设置或清除安全文件能力（security.capability 扩展属性），
// 不代理流量、不修改配置、不执行 shell。该组件默认不安装、不启用。
package tunhelper

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	// ProtocolVersion 用于后端与 helper 之间的协议兼容检查。
	ProtocolVersion = 1
	// MaxMessageSize 是单条控制消息上限。
	MaxMessageSize = 64 << 10

	capNetAdmin = 12
	capNetRaw   = 13
	// CoreCapsMask 是授予 mihomo 的能力集合：CAP_NET_ADMIN | CAP_NET_RAW。
	CoreCapsMask uint32 = (1 << capNetAdmin) | (1 << capNetRaw)

	vfsCapRevision2 = 0x02000000
	vfsCapEffective = 0x00000001
	xattrName       = "security.capability"
)

const (
	minCoreSize = 1 << 10   // 1KB：防御明显无效文件
	maxCoreSize = 200 << 20 // 200MB
)

// Status 是 helper 的状态与能力探测结果。
type Status struct {
	Version      string   `json:"version"`
	Protocol     int      `json:"protocol"`
	Ready        bool     `json:"ready"`
	ReadyError   string   `json:"ready_error,omitempty"`
	TunDevice    bool     `json:"tun_device"`
	NFTables     bool     `json:"nftables"`
	IPRoute      bool     `json:"iproute"`
	TProxyActive bool     `json:"tproxy_active"`
	Warnings     []string `json:"warnings,omitempty"`
}

// TProxyParams 是 tproxy_apply 动作的参数。
type TProxyParams struct {
	Port        int      `json:"port"`
	UDP         bool     `json:"udp"`
	BypassCIDRs []string `json:"bypass_cidrs"`
	SkipUID     int      `json:"skip_uid"`
}

// SetCapsParams 是 set_caps 动作的参数：对给定 mihomo 内核二进制设置 / 清除文件能力。
type SetCapsParams struct {
	Enable bool     `json:"enable"`
	Paths  []string `json:"paths"`
}

// CapsStatusParams 是 caps_status 动作的参数：查询给定内核二进制当前是否具备全部 TUN 能力。
type CapsStatusParams struct {
	Paths []string `json:"paths"`
}

// Request 是控制 Socket 的请求结构（每行一个 JSON）。
type Request struct {
	Action string `json:"action"`
	Params any    `json:"params,omitempty"`
}

// Response 是控制 Socket 的响应结构。
type Response struct {
	OK     bool              `json:"ok"`
	Error  string            `json:"error,omitempty"`
	Status *Status           `json:"status,omitempty"`
	Caps   map[string]bool   `json:"caps,omitempty"`
	Env    *SystemProxyState `json:"env,omitempty"`
	TProxy *TProxyStatus     `json:"tproxy,omitempty"`
}

// ValidateCorePath 校验目标是否为合法的 mihomo 内核二进制路径：
// 绝对路径、规范化、以 /core/mihomo 结尾、非符号链接的普通可执行 ELF 文件、大小在限制内。
func ValidateCorePath(path string) error {
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("内核路径必须是规范化的绝对路径")
	}
	if !strings.HasSuffix(path, "/core/mihomo") {
		return errors.New("只允许操作路径以 /core/mihomo 结尾的内核文件")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("无法访问内核文件：%v", err)
	}
	if !st.Mode().IsRegular() {
		return errors.New("内核路径不是普通文件（不允许符号链接或目录）")
	}
	if st.Mode().Perm()&0o111 == 0 {
		return errors.New("内核文件不可执行")
	}
	if st.Size() < minCoreSize || st.Size() > maxCoreSize {
		return fmt.Errorf("内核文件大小异常（%d 字节）", st.Size())
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("无法打开内核文件：%v", err)
	}
	defer f.Close()
	head := make([]byte, 4)
	if _, err := f.Read(head); err != nil || string(head) != "\x7fELF" {
		return errors.New("内核文件不是有效的 ELF 可执行文件")
	}
	return nil
}

// encodeCap 生成 VFS_CAP_REVISION_2 格式的 security.capability 扩展属性值（小端）。
func encodeCap(mask uint32) []byte {
	buf := make([]byte, 20)
	binary.LittleEndian.PutUint32(buf[0:4], vfsCapRevision2|vfsCapEffective)
	binary.LittleEndian.PutUint32(buf[4:8], mask)
	// 8..20 保持 0（inheritable 与 rootid 2 区间）
	return buf
}

func decodeCapPermitted(buf []byte) (uint32, error) {
	if len(buf) < 12 {
		return 0, errors.New("security.capability 扩展属性长度不足")
	}
	magic := binary.LittleEndian.Uint32(buf[0:4])
	if magic&0xff000000 != vfsCapRevision2 && magic != 0x01000000 {
		return 0, fmt.Errorf("不支持的 security.capability 版本：0x%08x", magic)
	}
	return binary.LittleEndian.Uint32(buf[4:8]), nil
}

// SetCoreCaps 为指定 mihomo 内核设置（enable=true）或清除 TUN 所需文件能力。
func SetCoreCaps(path string, enable bool) error {
	if err := ValidateCorePath(path); err != nil {
		return err
	}
	if enable {
		if err := syscall.Setxattr(path, xattrName, encodeCap(CoreCapsMask), 0); err != nil {
			if errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP) {
				return errors.New("当前文件系统不支持 security.capability 扩展属性，无法授予 TUN 权限")
			}
			return fmt.Errorf("设置内核文件能力失败：%v（helper 需要 CAP_SETFCAP）", err)
		}
		return nil
	}
	if err := syscall.Removexattr(path, xattrName); err != nil {
		if errors.Is(err, syscall.ENODATA) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP) {
			return nil
		}
		return fmt.Errorf("清除内核文件能力失败：%v（helper 需要 CAP_SETFCAP）", err)
	}
	return nil
}

// HasCoreCaps 检查指定内核文件是否已具备全部 TUN 能力（CAP_NET_ADMIN | CAP_NET_RAW）。
func HasCoreCaps(path string) (bool, error) {
	buf := make([]byte, 64)
	n, err := syscall.Getxattr(path, xattrName, buf)
	if err != nil {
		if errors.Is(err, syscall.ENODATA) || errors.Is(err, syscall.ENOTSUP) || errors.Is(err, syscall.EOPNOTSUPP) {
			return false, nil
		}
		return false, err
	}
	permitted, err := decodeCapPermitted(buf[:n])
	if err != nil {
		return false, err
	}
	return permitted&CoreCapsMask == CoreCapsMask, nil
}
