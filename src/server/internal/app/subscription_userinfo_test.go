package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseSubscriptionUserinfo(t *testing.T) {
	up, down, total, expire := parseSubscriptionUserinfo(" upload=1024; download=2048; total=1048576; expire=1767225600 ")
	if up != 1024 || down != 2048 || total != 1048576 || expire != 1767225600 {
		t.Fatalf("解析结果不正确：%d %d %d %d", up, down, total, expire)
	}
	up, down, total, expire = parseSubscriptionUserinfo("upload=bad; download=-1; total=abc; expire=")
	if up != 0 || down != 0 || total != 0 || expire != 0 {
		t.Fatalf("非法值应忽略：%d %d %d %d", up, down, total, expire)
	}
}

func TestSubscriptionUserinfoStoredAndRotated(t *testing.T) {
	p := testPaths(t)
	if _, err := NewProfileStore(p.ProfilesDir).EnsureDefault(); err != nil {
		t.Fatal(err)
	}
	a := newTestApp(t, p)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=100; download=900; total=10000; expire=1767225600")
		_, _ = w.Write([]byte("mode: rule\nproxies: []\nproxy-groups: []\nrules:\n  - MATCH,DIRECT\n"))
	}))
	defer srv.Close()

	sub, err := a.CreateSubscription(SubscriptionInput{Name: "测试订阅", URL: srv.URL})
	if err != nil {
		t.Fatalf("创建订阅失败：%v", err)
	}
	if sub.Upload != 100 || sub.Download != 900 || sub.Total != 10000 || sub.Expire != 1767225600 {
		t.Fatalf("订阅未保存 userinfo：%+v", sub)
	}
	// 编辑元数据（URL 不变）应保留流量信息
	updated, err := a.UpdateSubscriptionMeta(sub.ID, SubscriptionInput{Name: "测试订阅2", URL: srv.URL, Profile: sub.Profile})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Total != 10000 || updated.Expire != 1767225600 {
		t.Fatalf("编辑元数据不应清空 userinfo：%+v", updated)
	}
}
