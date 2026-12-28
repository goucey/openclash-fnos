package tunhelper

import (
	"strings"
	"testing"
)

func TestNormalizeTProxyBypass(t *testing.T) {
	out, err := normalizeTProxyBypass([]string{" 192.168.1.1/16 ", "192.168.0.0/16", "10.0.0.0/8", ""})
	if err != nil {
		t.Fatalf("合法 IPv4 网段校验失败：%v", err)
	}
	if len(out) != 2 || out[0] != "192.168.0.0/16" || out[1] != "10.0.0.0/8" {
		t.Errorf("bypass 规范化结果不正确：%v", out)
	}
	if _, err := normalizeTProxyBypass([]string{"fc00::/7"}); err == nil || !strings.Contains(err.Error(), "IPv4") {
		t.Errorf("IPv6 网段应被拒绝，实际：%v", err)
	}
	if _, err := normalizeTProxyBypass([]string{"0.0.0.0/0"}); err == nil {
		t.Errorf("0.0.0.0/0 应被拒绝")
	}
	if _, err := normalizeTProxyBypass([]string{"not-a-cidr"}); err == nil {
		t.Errorf("非法 CIDR 应被拒绝")
	}
}

func TestTProxyStatusInfoShape(t *testing.T) {
	st := TProxyStatusInfo()
	if st.Supported != (st.NFTables && st.IPRoute) {
		t.Errorf("Supported 与依赖命令状态不一致：%+v", st)
	}
	if !st.Supported && st.Detail == "" {
		t.Errorf("不可用时应给出原因说明：%+v", st)
	}
}
