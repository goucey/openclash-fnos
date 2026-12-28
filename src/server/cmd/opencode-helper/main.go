// opencode-helper 是 OpenClash for fnOS 的内置受限 root 辅助组件入口。
// 由 root 生命周期脚本随应用自动启动，只通过白名单 Unix Socket 执行：
//   - 为 mihomo 内核文件设置 / 清除 CAP_NET_ADMIN / CAP_NET_RAW 文件能力（TUN 模式）；
//   - 受管写入 / 清除 /etc/environment、/etc/profile、/etc/bash.bashrc 中的系统代理环境变量块。
//
// 不代理流量、不读取配置、不执行 shell。Web 服务与 mihomo 仍以 fnOS 包用户身份运行。
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"

	"openclash-fnos/server/internal/tunhelper"
)

// Version 由构建脚本通过 -ldflags 注入。
var Version = "dev"

func main() {
	socketPath := flag.String("socket", "/tmp/opencode-helper.sock", "Unix Socket 监听路径")
	allowedUser := flag.String("allowed-user", "openclash", "允许连接控制 Socket 的包用户（应用包用户）")
	showVersion := flag.Bool("version", false, "输出版本并退出")
	flag.Parse()

	if *showVersion {
		fmt.Printf("opencode-helper %s (protocol %d)\n", Version, tunhelper.ProtocolVersion)
		return
	}

	log.SetFlags(log.LstdFlags)
	log.SetPrefix("[opencode-helper] ")

	// 卸载脚本可调用：opencode-helper cleanup-env —— 仅清理 /etc 下由本应用写入的系统代理受管块
	if flag.NArg() > 0 && flag.Arg(0) == "cleanup-env" {
		if err := tunhelper.CleanupSystemProxy(); err != nil {
			log.Printf("清理系统代理环境变量失败：%v", err)
			os.Exit(1)
		}
		return
	}

	allowedUIDs := []uint32{uint32(os.Getuid())}
	if u, err := user.Lookup(*allowedUser); err == nil {
		if uid, perr := strconv.ParseUint(u.Uid, 10, 32); perr == nil {
			allowedUIDs = append(allowedUIDs, uint32(uid))
		}
	} else {
		log.Printf("警告：无法解析包用户 %q（%v），仅允许自身 UID 连接", *allowedUser, err)
	}

	helper := &tunhelper.Helper{Version: Version}
	if err := os.MkdirAll(filepath.Dir(*socketPath), 0o750); err != nil {
		log.Fatalf("创建 Socket 目录失败：%v", err)
	}
	if st, err := os.Lstat(*socketPath); err == nil {
		if st.Mode()&os.ModeSocket == 0 {
			log.Fatalf("%s 已存在且不是 Socket，拒绝覆盖", *socketPath)
		}
		_ = os.Remove(*socketPath)
	}
	ln, err := net.Listen("unix", *socketPath)
	if err != nil {
		log.Fatalf("监听 %s 失败：%v", *socketPath, err)
	}
	if err := os.Chmod(*socketPath, 0o660); err != nil {
		log.Printf("设置 Socket 权限失败：%v", err)
	}
	defer os.Remove(*socketPath)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	st := helper.Status()
	log.Printf("已启动：version=%s socket=%s allowed_uids=%v tun_device=%v", Version, *socketPath, allowedUIDs, st.TunDevice)
	for _, w := range st.Warnings {
		log.Printf("提示：%s", w)
	}

	if err := tunhelper.Serve(ctx, ln, helper, allowedUIDs); err != nil {
		log.Printf("服务退出：%v", err)
	}
}
