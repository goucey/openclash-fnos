package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// BuildRuntimeConfig 在用户配置基础上注入应用设置与“覆写”配置，生成最终交给 mihomo 的运行配置。
// 覆盖端口、控制接口（仅 Unix Socket，不监听 TCP）、密钥、DNS 监听等运行参数，并注入
// DNS / Hosts / Sniffer 覆写；不改动 proxies / proxy-groups / rules，除非覆写显式修改 hosts 等。
func BuildRuntimeConfig(profileContent []byte, s Settings, ov OverwriteConfig, controllerSocket string) ([]byte, error) {
	if controllerSocket == "" {
		return nil, errors.New("mihomo 控制接口 Unix Socket 路径不能为空")
	}
	if len(controllerSocket) > 100 {
		return nil, fmt.Errorf("mihomo 控制接口 Unix Socket 路径过长（%d 字节，最多 100 字节）：%s", len(controllerSocket), controllerSocket)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(profileContent, &cfg); err != nil {
		return nil, fmt.Errorf("YAML 解析失败：%v", err)
	}
	if cfg == nil {
		cfg = map[string]any{}
	}

	if s.MixedPortEnabled {
		cfg["mixed-port"] = s.MixedPort
	} else {
		cfg["mixed-port"] = 0
	}
	if s.SocksPortEnabled {
		cfg["socks-port"] = s.SocksPort
	} else {
		cfg["socks-port"] = 0
	}
	if s.HTTPPortEnabled {
		cfg["port"] = s.HTTPPort
	} else {
		cfg["port"] = 0
	}
	cfg["allow-lan"] = s.AllowLan
	if s.AllowLan {
		cfg["bind-address"] = "*"
	} else {
		cfg["bind-address"] = "127.0.0.1"
	}
	cfg["mode"] = s.Mode
	cfg["log-level"] = s.LogLevel
	cfg["ipv6"] = s.IPv6
	cfg["unified-delay"] = s.UnifiedDelay
	// 控制接口仅监听 Unix Socket（不走 TCP 端口）；删除配置文件中的 TCP / 其他控制入口，
	// 避免绕过应用反代或意外暴露控制端口。
	delete(cfg, "external-controller")
	cfg["external-controller-unix"] = controllerSocket
	cfg["secret"] = s.Secret
	cfg["geo-auto-update"] = false

	// 移除可能绕过应用设置的其他控制入口与自带面板配置
	delete(cfg, "external-ui")
	delete(cfg, "external-ui-url")
	delete(cfg, "external-ui-name")
	delete(cfg, "external-controller-pipe")
	delete(cfg, "external-controller-tls")

	dnsMap, ok := cfg["dns"].(map[string]any)
	if !ok || dnsMap == nil {
		dnsMap = map[string]any{
			"enhanced-mode":      "fake-ip",
			"fake-ip-range":      "198.18.0.1/16",
			"default-nameserver": []string{"223.5.5.5", "119.29.29.29"},
			"nameserver":         []string{"223.5.5.5", "119.29.29.29"},
		}
	}
	dnsMap["enable"] = true
	dnsMap["listen"] = fmt.Sprintf("127.0.0.1:%d", s.DNSPort)
	if s.DNSMode != "" {
		dnsMap["enhanced-mode"] = s.DNSMode
	} else if v, _ := dnsMap["enhanced-mode"].(string); v == "" {
		dnsMap["enhanced-mode"] = "fake-ip"
	}
	cfg["dns"] = dnsMap

	// 覆写：DNS / Fake-IP / Hosts 注入、Sniffer
	applyOverwriteToConfig(cfg, dnsMap, ov)

	// TUN 透明代理（本地可选 helper 增强）：注入 mihomo tun 配置并强制启用 sniffer，
	// 否则 TUN 接管后的纯 IP 连接无法命中域名规则。
	if s.TunEnable {
		stack := s.TunStack
		if stack == "" {
			stack = "mixed"
		}
		tunMap := map[string]any{
			"enable":                true,
			"stack":                 stack,
			"auto-route":            s.TunAutoRoute,
			"auto-redirect":         s.TunAutoRedirect,
			"auto-detect-interface": s.TunAutoDetectInterface,
			"strict-route":          s.TunStrictRoute,
			"mtu":                   s.TunMTU,
			"route-address":         []string{"0.0.0.0/0"},
		}
		if s.TunCongestionController != "" {
			tunMap["congestion-controller"] = s.TunCongestionController
		}
		if s.TunDNSHijack {
			tunMap["dns-hijack"] = []string{"any:53", "tcp://any:53"}
		}
		if excludes := effectiveTunExcludes(s.TunBypassCIDRs); len(excludes) > 0 {
			tunMap["route-exclude-address"] = excludes
		}
		cfg["tun"] = tunMap
		ensureSnifferEnabled(cfg)
	}
	// TProxy 透明代理（nftables + 策略路由由 opencode-helper 配置）：开启时让 mihomo 监听 tproxy-port，
	// 并移除配置内的 tun 以免与 TProxy 冲突；关闭时显式写入 0 避免残留监听。
	if s.TProxyEnable {
		cfg["tproxy-port"] = s.TProxyPort
		delete(cfg, "tun")
		ensureSnifferEnabled(cfg)
	} else {
		cfg["tproxy-port"] = 0
	}
	cfg["dns"] = dnsMap

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(cfg); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// copyGeoAssets 把随包分发的 GEO 数据（以及规则集）同步到 mihomo 运行目录。
// 目标不存在或大小变化时覆盖，这样应用升级后数据也会随之更新。
func copyGeoAssets(paths Paths, force bool) error {
	if err := os.MkdirAll(paths.DataDir, 0o755); err != nil {
		return err
	}
	files := []string{"Country.mmdb", "GeoSite.dat", "GeoIP.dat", "ASN.mmdb"}
	for _, name := range files {
		src := filepath.Join(paths.AssetsDir, name)
		st, err := os.Stat(src)
		if err != nil || st.IsDir() {
			continue
		}
		dst := filepath.Join(paths.DataDir, name)
		dstInfo, err := os.Stat(dst)
		if err == nil && dstInfo.Size() == st.Size() && !force {
			continue
		}
		data, err := os.ReadFile(src)
		if err != nil {
			continue
		}
		if err := atomicWriteFile(dst, data, 0o644); err != nil {
			return fmt.Errorf("同步 %s 失败：%w", name, err)
		}
	}
	// 规则集目录（oc-cn-domain.mrs 等）可选同步
	srcDir := filepath.Join(paths.AssetsDir, "rule_provider")
	if entries, err := os.ReadDir(srcDir); err == nil {
		dstDir := filepath.Join(paths.DataDir, "rule_provider")
		if err := os.MkdirAll(dstDir, 0o755); err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			src := filepath.Join(srcDir, e.Name())
			dst := filepath.Join(dstDir, e.Name())
			si, serr := e.Info()
			if serr != nil {
				continue
			}
			di, derr := os.Stat(dst)
			if derr == nil && di.Size() == si.Size() && !force {
				continue
			}
			data, rerr := os.ReadFile(src)
			if rerr != nil {
				continue
			}
			if werr := atomicWriteFile(dst, data, 0o644); werr != nil {
				return fmt.Errorf("同步规则集 %s 失败：%w", e.Name(), werr)
			}
		}
	}
	return nil
}
