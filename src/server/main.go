// OpenClash for fnOS 后端服务入口。
//
// 子命令：
//
//	serve        启动 HTTP 服务（Unix Socket + 统一网关，或 OPENCLASH_LISTEN 指定的 TCP 地址）
//	init         安装 / 升级后的幂等初始化（读取安装向导变量，写入设置与默认配置）
//	healthcheck  供 cmd/main 检查服务是否就绪：healthcheck --socket <path>
//	version      输出版本号
package main

import (
	"fmt"
	"os"

	"openclash-fnos/server/internal/app"
)

// Version 由构建脚本通过 -ldflags "-X main.Version=..." 注入。
var Version = "dev"

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "init":
		if err := app.Init(app.ResolvePaths()); err != nil {
			fmt.Fprintln(os.Stderr, "初始化失败：", err)
			os.Exit(1)
		}
	case "healthcheck":
		os.Exit(app.RunHealthcheck(os.Args[2:]))
	case "version":
		fmt.Println(Version)
	case "serve":
		if err := app.Serve(Version); err != nil {
			fmt.Fprintln(os.Stderr, "服务运行失败：", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "未知命令：%s\n", cmd)
		fmt.Fprintln(os.Stderr, "用法：openclash-server [init|healthcheck|serve|version]")
		os.Exit(2)
	}
}
