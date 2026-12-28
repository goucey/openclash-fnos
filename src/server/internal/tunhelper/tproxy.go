package tunhelper

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	tproxyTable      = "openclash_tproxy"
	tproxyMark       = 2026
	tproxyRouteTable = 2026
)

// TProxyStatus 描述 TProxy 透明代理规则与依赖状态。
type TProxyStatus struct {
	Supported bool   `json:"supported"`
	NFTables  bool   `json:"nftables"`
	IPRoute   bool   `json:"iproute"`
	Active    bool   `json:"active"`
	Table     string `json:"table,omitempty"`
	Detail    string `json:"detail,omitempty"`
}

func findSystemBin(names ...string) string {
	for _, name := range names {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
		for _, dir := range []string{"/usr/sbin", "/sbin", "/usr/bin", "/bin"} {
			p := dir + "/" + name
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	return ""
}

func nftBinary() string { return findSystemBin("nft") }
func ipBinary() string  { return findSystemBin("ip") }

func tproxyTools() (nft, ip string) { return nftBinary(), ipBinary() }

func nftTableActive(nft string) bool {
	if nft == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, nft, "list", "table", "ip", tproxyTable).Run() == nil
}

func normalizeTProxyBypass(cidrs []string) ([]string, error) {
	if len(cidrs) > 64 {
		return nil, errors.New("TProxy bypass 网段不能超过 64 条")
	}
	out := make([]string, 0, len(cidrs))
	seen := map[string]bool{}
	for _, raw := range cidrs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		prefix, err := netip.ParsePrefix(raw)
		if err != nil {
			return nil, fmt.Errorf("TProxy bypass 网段不合法：%s", raw)
		}
		if !prefix.Addr().Is4() {
			return nil, fmt.Errorf("TProxy 仅支持 IPv4 网段：%s", raw)
		}
		if prefix.Bits() == 0 {
			return nil, errors.New("TProxy bypass 网段不能是 0.0.0.0/0")
		}
		s := prefix.Masked().String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out, nil
}

func runHelperCmd(timeout time.Duration, name string, stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// clearIPRule 删除本应用创建的 fwmark 策略路由规则（可能残留多条，循环清理）。
func clearIPRules(ip string) {
	for i := 0; i < 8; i++ {
		if _, err := runHelperCmd(3*time.Second, ip, "", "rule", "del", "fwmark", fmt.Sprintf("%d", tproxyMark), "lookup", fmt.Sprintf("%d", tproxyRouteTable)); err != nil {
			break
		}
	}
	_, _ = runHelperCmd(3*time.Second, ip, "", "route", "del", "local", "0.0.0.0/0", "dev", "lo", "table", fmt.Sprintf("%d", tproxyRouteTable))
}

// TProxyStatusInfo 返回当前 TProxy 依赖与规则状态。
func TProxyStatusInfo() TProxyStatus {
	nft, ip := tproxyTools()
	st := TProxyStatus{
		NFTables: nft != "",
		IPRoute:  ip != "",
	}
	st.Supported = st.NFTables && st.IPRoute
	if st.NFTables {
		st.Active = nftTableActive(nft)
	}
	if st.Active {
		st.Table = "ip " + tproxyTable
		st.Detail = "nftables 透明代理规则已生效"
	} else if st.Supported {
		st.Detail = "TProxy 规则未启用"
	} else {
		var miss []string
		if !st.NFTables {
			miss = append(miss, "nft")
		}
		if !st.IPRoute {
			miss = append(miss, "ip")
		}
		st.Detail = "缺少依赖命令：" + strings.Join(miss, " / ")
	}
	return st
}

// ApplyTProxy 清理旧规则并应用 nftables TProxy 透明代理规则与策略路由。
func ApplyTProxy(p TProxyParams) (TProxyStatus, error) {
	nft, ip := tproxyTools()
	st := TProxyStatus{NFTables: nft != "", IPRoute: ip != ""}
	st.Supported = st.NFTables && st.IPRoute
	if !st.NFTables {
		return st, errors.New("未找到 nft 命令，无法启用 TProxy")
	}
	if !st.IPRoute {
		return st, errors.New("未找到 ip 命令，无法启用 TProxy")
	}
	if p.Port < 1 || p.Port > 65535 {
		return st, errors.New("TProxy 端口必须在 1-65535 之间")
	}
	if p.SkipUID < 0 || p.SkipUID > 65535 {
		return st, errors.New("SkipUID 不合法")
	}
	cidrs, err := normalizeTProxyBypass(p.BypassCIDRs)
	if err != nil {
		return st, err
	}
	_ = ClearTProxy()

	var b strings.Builder
	b.WriteString("table ip " + tproxyTable + " {\n")
	if len(cidrs) > 0 {
		b.WriteString("  set bypass_v4 {\n    type ipv4_addr\n    flags interval\n    auto-merge\n    elements = { " + strings.Join(cidrs, ", ") + " }\n  }\n")
	}
	b.WriteString("  chain prerouting {\n    type filter hook prerouting priority mangle; policy accept;\n")
	if len(cidrs) > 0 {
		b.WriteString("    ip daddr @bypass_v4 return\n")
	}
	b.WriteString(fmt.Sprintf("    meta l4proto tcp tproxy to :%d accept\n", p.Port))
	if p.UDP {
		b.WriteString(fmt.Sprintf("    meta l4proto udp tproxy to :%d accept\n", p.Port))
	}
	b.WriteString("  }\n")
	b.WriteString("  chain output {\n    type route hook output priority mangle; policy accept;\n")
	b.WriteString(fmt.Sprintf("    meta skuid %d return\n", p.SkipUID))
	if len(cidrs) > 0 {
		b.WriteString("    ip daddr @bypass_v4 return\n")
	}
	b.WriteString(fmt.Sprintf("    meta l4proto tcp meta mark set %d accept\n", tproxyMark))
	if p.UDP {
		b.WriteString(fmt.Sprintf("    meta l4proto udp meta mark set %d accept\n", tproxyMark))
	}
	b.WriteString("  }\n}\n")

	if out, err := runHelperCmd(8*time.Second, nft, b.String(), "-f", "-"); err != nil {
		_ = ClearTProxy()
		if out != "" {
			return st, fmt.Errorf("应用 nftables TProxy 规则失败：%v（%s）", err, out)
		}
		return st, fmt.Errorf("应用 nftables TProxy 规则失败：%v", err)
	}
	if out, err := runHelperCmd(5*time.Second, ip, "", "rule", "add", "fwmark", fmt.Sprintf("%d", tproxyMark), "lookup", fmt.Sprintf("%d", tproxyRouteTable)); err != nil {
		_ = ClearTProxy()
		if out != "" {
			return st, fmt.Errorf("添加策略路由规则失败：%v（%s）", err, out)
		}
		return st, fmt.Errorf("添加策略路由规则失败：%v", err)
	}
	if out, err := runHelperCmd(5*time.Second, ip, "", "route", "replace", "local", "0.0.0.0/0", "dev", "lo", "table", fmt.Sprintf("%d", tproxyRouteTable)); err != nil {
		_ = ClearTProxy()
		if out != "" {
			return st, fmt.Errorf("添加本地路由表失败：%v（%s）", err, out)
		}
		return st, fmt.Errorf("添加本地路由表失败：%v", err)
	}
	st.Active = true
	st.Table = "ip " + tproxyTable
	st.Detail = "nftables 透明代理规则已生效"
	return st, nil
}

// ClearTProxy 清理本应用创建的 nftables 表、策略路由规则与路由表。
func ClearTProxy() error {
	nft, ip := tproxyTools()
	if nft != "" {
		_, _ = runHelperCmd(5*time.Second, nft, "", "delete", "table", "ip", tproxyTable)
	}
	if ip != "" {
		clearIPRules(ip)
	}
	return nil
}
