package app

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

//go:embed web/index.html web/app.js web/app.css web/favicon.svg web/icon.svg web/vendor
var webAssets embed.FS

// 所有界面资源（含自研面板）全部来自同源内嵌文件，不加载外部脚本、样式或字体。
const contentSecurityPolicy = "default-src 'self'; img-src 'self' data: blob: https:; style-src 'self' 'unsafe-inline'; " +
	"script-src 'self' 'unsafe-inline'; connect-src 'self' ws: wss:; frame-src 'self'; " +
	"font-src 'self' data:; worker-src 'self' blob:; object-src 'none'; base-uri 'self'"

type ctxKey int

const ctxKeyBase ctxKey = 1

func baseFromContext(ctx context.Context) string {
	v, _ := ctx.Value(ctxKeyBase).(string)
	return v
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Handler 返回完整的 HTTP 入口：
//   - 兼容统一网关转发时保留的 /app/openclash 前缀（也支持不带前缀的直连，便于本地开发）
//   - 校验统一网关转发的管理员身份 Header
//   - 设置基础安全响应头
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	a.registerRoutes(mux)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		orig := r.URL.Path
		base := ""
		p := orig
		if a.paths.Prefix != "" {
			if p == a.paths.Prefix {
				base = a.paths.Prefix
				p = "/"
			} else if strings.HasPrefix(p, a.paths.Prefix+"/") {
				base = a.paths.Prefix
				p = strings.TrimPrefix(p, a.paths.Prefix)
				if p == "" {
					p = "/"
				}
			}
		}
		r2 := r
		if base != "" {
			r2 = r.Clone(r.Context())
			r2.URL.Path = p
			r2.URL.RawPath = ""
		}
		r2 = r2.WithContext(context.WithValue(r2.Context(), ctxKeyBase, base))

		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", contentSecurityPolicy)

		// 通过统一网关访问时系统会转发 X-Trim-Isadmin；不存在该 Header 视为本机直连
		//（健康检查、本地开发）。所有管理能力仅对管理员开放，入口本身也已限制为仅管理员可见。
		if v := strings.TrimSpace(r.Header.Get("X-Trim-Isadmin")); v != "" && !strings.EqualFold(v, "true") {
			writeErr(w, http.StatusForbidden, "需要管理员权限")
			return
		}

		mux.ServeHTTP(w, r2)

		// 访问日志：只记录写操作，以及耗时较长的面板 / 反代请求（例如 WebSocket 会话），避免轮询刷屏
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !strings.HasPrefix(p, "/assets/") && p != "/api/yaml/validate" {
			log.Printf("%s %s (%s)", r.Method, orig, time.Since(start).Round(time.Millisecond))
		} else if (strings.HasPrefix(p, "/panel/") || strings.HasPrefix(p, "/clash/")) && time.Since(start) > 2*time.Second {
			log.Printf("%s %s (%s)", r.Method, orig, time.Since(start).Round(time.Millisecond))
		}
	})
}

func (a *App) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", a.handleHealth)
	mux.HandleFunc("GET /api/status", a.handleStatus)
	mux.HandleFunc("GET /api/access/check", a.handleAccessCheck)
	mux.HandleFunc("GET /api/access/unlock", a.handleAccessUnlock)
	mux.HandleFunc("GET /api/settings", a.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", a.handlePutSettings)
	mux.HandleFunc("POST /api/core/start", a.handleCoreStart)
	mux.HandleFunc("POST /api/core/stop", a.handleCoreStop)
	mux.HandleFunc("POST /api/core/restart", a.handleCoreRestart)
	mux.HandleFunc("POST /api/core/reload", a.handleCoreRestart)
	mux.HandleFunc("GET /api/core/info", a.handleCoreInfo)
	mux.HandleFunc("PUT /api/core/source", a.handleCoreSourceConfig)
	mux.HandleFunc("GET /api/core/update/check", a.handleCoreUpdateCheck)
	mux.HandleFunc("POST /api/core/update", a.handleCoreUpdate)
	mux.HandleFunc("POST /api/core/update/reset", a.handleCoreUpdateReset)
	mux.HandleFunc("GET /api/profiles", a.handleListProfiles)
	mux.HandleFunc("POST /api/profiles", a.handleCreateProfile)
	mux.HandleFunc("GET /api/profiles/{name}", a.handleGetProfile)
	mux.HandleFunc("PUT /api/profiles/{name}", a.handleUpdateProfile)
	mux.HandleFunc("DELETE /api/profiles/{name}", a.handleDeleteProfile)
	mux.HandleFunc("POST /api/profiles/{name}/activate", a.handleActivateProfile)
	mux.HandleFunc("GET /api/profiles/{name}/enhancement", a.handleGetProfileEnhancement)
	mux.HandleFunc("PUT /api/profiles/{name}/enhancement", a.handlePutProfileEnhancement)
	mux.HandleFunc("DELETE /api/profiles/{name}/enhancement", a.handleDeleteProfileEnhancement)
	mux.HandleFunc("GET /api/global-enhancement", a.handleGetGlobalEnhancement)
	mux.HandleFunc("PUT /api/global-enhancement", a.handlePutGlobalEnhancement)
	mux.HandleFunc("DELETE /api/global-enhancement", a.handleDeleteGlobalEnhancement)
	mux.HandleFunc("POST /api/yaml/format", a.handleFormatYAML)
	mux.HandleFunc("POST /api/yaml/validate", a.handleValidateYAML)
	mux.HandleFunc("POST /api/rule-providers/fetch", a.handleFetchRuleProviderURL)
	mux.HandleFunc("GET /api/subscriptions", a.handleListSubscriptions)
	mux.HandleFunc("POST /api/subscriptions", a.handleCreateSubscription)
	mux.HandleFunc("PUT /api/subscriptions/{id}", a.handleUpdateSubscription)
	mux.HandleFunc("DELETE /api/subscriptions/{id}", a.handleDeleteSubscription)
	mux.HandleFunc("POST /api/subscriptions/{id}/update", a.handleUpdateSubscriptionNow)
	mux.HandleFunc("GET /api/logs", a.handleLogs)
	mux.HandleFunc("GET /api/logs/download", a.handleLogsDownload)
	mux.HandleFunc("POST /api/logs/debug", a.handleLogsDebug)
	mux.HandleFunc("GET /api/runtime-config", a.handleRuntimeConfig)
	mux.HandleFunc("GET /api/overwrite", a.handleGetOverwrite)
	mux.HandleFunc("PUT /api/overwrite", a.handlePutOverwrite)
	mux.HandleFunc("GET /api/geo/info", a.handleGeoInfo)
	mux.HandleFunc("PUT /api/geo/config", a.handleGeoConfig)
	mux.HandleFunc("POST /api/geo/update", a.handleGeoUpdate)
	mux.HandleFunc("POST /api/geo/reset", a.handleGeoReset)
	mux.HandleFunc("GET /api/tun/status", a.handleTunStatus)
	mux.HandleFunc("PUT /api/tun", a.handlePutTun)
	mux.HandleFunc("POST /api/tun/preflight", a.handleTunPreflight)
	mux.HandleFunc("GET /api/tproxy/status", a.handleTProxyStatus)
	mux.HandleFunc("PUT /api/tproxy", a.handlePutTProxy)
	mux.HandleFunc("GET /api/system-proxy", a.handleGetSystemProxy)
	mux.HandleFunc("PUT /api/system-proxy", a.handlePutSystemProxy)
	mux.HandleFunc("GET /api/egress/ip", a.handleEgressIP)

	mux.Handle("/clash/", a.clashProxy())
	mux.HandleFunc("/clash", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, baseFromContext(r.Context())+"/clash/", http.StatusFound)
	})
	// 兼容旧版内置面板（metacubexd / zashboard）地址的书签：统一重定向到自研面板页
	mux.HandleFunc("/panel", a.handleLegacyPanel)
	mux.HandleFunc("/panel/", a.handleLegacyPanel)
	mux.HandleFunc("/", a.handleStatic)
}

// ---------- 静态管理页面 ----------

func (a *App) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeErr(w, http.StatusMethodNotAllowed, "方法不允许")
		return
	}
	base := baseFromContext(r.Context())
	switch r.URL.Path {
	case "/", "/index.html":
		html, err := webAssets.ReadFile("web/index.html")
		if err != nil {
			http.Error(w, "管理页面资源缺失", http.StatusInternalServerError)
			return
		}
		page := strings.ReplaceAll(string(html), "{{BASE_JSON}}", jsonString(base))
		page = strings.ReplaceAll(page, "{{BASE}}", base)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, page)
	case "/assets/app.js":
		serveEmbedded(w, r, "web/app.js", "text/javascript; charset=utf-8")
	case "/assets/app.css":
		serveEmbedded(w, r, "web/app.css", "text/css; charset=utf-8")
	case "/favicon.svg":
		serveEmbedded(w, r, "web/favicon.svg", "image/svg+xml")
	case "/icon.svg":
		serveEmbedded(w, r, "web/icon.svg", "image/svg+xml")
	default:
		if strings.HasPrefix(r.URL.Path, "/vendor/") {
			clean := path.Clean(r.URL.Path)
			if !strings.HasPrefix(clean, "/vendor/") || strings.Contains(clean, "..") {
				http.NotFound(w, r)
				return
			}
			ext := strings.ToLower(path.Ext(clean))
			ctype := mime.TypeByExtension(ext)
			if ctype == "" {
				switch ext {
				case ".js":
					ctype = "text/javascript; charset=utf-8"
				case ".css":
					ctype = "text/css; charset=utf-8"
				case ".ttf":
					ctype = "font/ttf"
				case ".svg":
					ctype = "image/svg+xml"
				default:
					ctype = "application/octet-stream"
				}
			}
			serveEmbedded(w, r, "web"+clean, ctype)
			return
		}
		http.NotFound(w, r)
	}
}

func serveEmbedded(w http.ResponseWriter, r *http.Request, name, ctype string) {
	data, err := webAssets.ReadFile(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, path.Base(name), time.Time{}, bytes.NewReader(data))
}

// handleLegacyPanel 把旧版内置面板地址（/panel/metacubexd/、/panel/zashboard/ 等）重定向到自研面板页。
// 内置的 metacubexd / zashboard 静态资源已移除，面板功能由管理界面的“面板”页自行实现。
func (a *App) handleLegacyPanel(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, baseFromContext(r.Context())+"/#/panel", http.StatusFound)
}

// ---------- Clash 控制接口反向代理（REST + WebSocket） ----------

func (a *App) clashProxy() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sockPath, secret := a.core.Endpoint()
		if sockPath == "" {
			writeErr(w, http.StatusBadGateway, "mihomo 内核未运行，请先在管理页面启动内核")
			return
		}
		target, err := url.Parse("http://unix")
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "内部控制地址无效")
			return
		}
		proxy := httputil.NewSingleHostReverseProxy(target)
		// 仅通过本机 Unix Socket 访问 mihomo 控制接口（不走 TCP 端口，不走环境变量代理）
		proxy.Transport = &http.Transport{
			Proxy: nil,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		}
		origDirector := proxy.Director
		proxy.Director = func(req *http.Request) {
			origDirector(req)
			// 去掉 /clash 前缀并统一注入密钥：浏览器侧不需要也不应该知道 secret
			req.URL.Path = strings.TrimPrefix(req.URL.Path, "/clash")
			if req.URL.Path == "" {
				req.URL.Path = "/"
			}
			req.URL.RawPath = ""
			req.Host = target.Host
			req.Header.Set("Authorization", "Bearer "+secret)
		}
		proxy.FlushInterval = -1
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("clash 反代失败 %s %s：%v", r.Method, r.URL.Path, err)
			writeErr(w, http.StatusBadGateway, "无法连接 mihomo 控制接口，请确认内核正在运行")
		}
		proxy.ServeHTTP(w, r)
	})
}

// ---------- 服务启动 / 停止 ----------

// Serve 启动应用服务：监听 Unix Socket（统一网关）或 OPENCLASH_LISTEN 指定的 TCP 地址。
func Serve(version string) error {
	paths := ResolvePaths()
	a, err := NewApp(paths, version)
	if err != nil {
		return err
	}

	var ln net.Listener
	if paths.ListenAddr != "" {
		ln, err = net.Listen("tcp", paths.ListenAddr)
		if err != nil {
			return fmt.Errorf("监听 %s 失败：%w", paths.ListenAddr, err)
		}
	} else {
		if st, serr := os.Lstat(paths.SocketPath); serr == nil {
			if st.Mode()&os.ModeSocket != 0 {
				_ = os.Remove(paths.SocketPath)
			} else {
				return fmt.Errorf("Socket 路径已存在且不是 Socket 文件：%s", paths.SocketPath)
			}
		}
		if err := os.MkdirAll(filepath.Dir(paths.SocketPath), 0o755); err != nil {
			return fmt.Errorf("创建 Socket 目录失败：%w", err)
		}
		ln, err = net.Listen("unix", paths.SocketPath)
		if err != nil {
			return fmt.Errorf("监听 Unix Socket %s 失败：%w", paths.SocketPath, err)
		}
		if err := os.Chmod(paths.SocketPath, 0o666); err != nil {
			log.Printf("警告：设置 Socket 权限失败：%v", err)
		}
	}

	srv := &http.Server{
		Handler:           a.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}
	a.StartBackground()
	go a.autoStartCore()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case sig := <-sigCh:
			log.Printf("收到信号 %v，正在停止服务…", sig)
		case <-done:
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		_ = srv.Close()
	}()

	addr := paths.ListenAddr
	if addr == "" {
		addr = "unix:" + paths.SocketPath
	}
	log.Printf("OpenClash server %s 已启动，监听 %s，网关前缀 %q，配置目录 %s，数据目录 %s", version, addr, paths.Prefix, paths.ConfigDir, paths.DataDir)

	serveErr := srv.Serve(ln)
	close(done)
	signal.Stop(sigCh)
	a.Shutdown()
	if paths.ListenAddr == "" {
		_ = os.Remove(paths.SocketPath)
	}
	if serveErr != nil && serveErr != http.ErrServerClosed {
		return serveErr
	}
	log.Printf("OpenClash server 已停止")
	return nil
}

// RunHealthcheck 实现 `healthcheck --socket <path>` 子命令：连接 Unix Socket 请求 /api/health。
// cmd/main 用它判断服务是否就绪，避免依赖系统是否存在 curl。
func RunHealthcheck(args []string) int {
	socket := envFirst("OPENCLASH_SOCKET_PATH")
	for i := 0; i < len(args); i++ {
		if args[i] == "--socket" && i+1 < len(args) {
			socket = args[i+1]
		} else if strings.HasPrefix(args[i], "--socket=") {
			socket = strings.TrimPrefix(args[i], "--socket=")
		}
	}
	if socket == "" {
		return 1
	}
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socket)
			},
		},
	}
	resp, err := client.Get("http://unix/api/health")
	if err != nil {
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	var body struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body); err != nil || !body.OK {
		return 1
	}
	return 0
}
