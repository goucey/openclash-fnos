package app

import (
	"os"
	"path/filepath"
	"strings"
)

// Paths 汇总后端需要的全部路径。路径全部来自 fnOS 运行时环境变量，
// 本地开发时可用 OPENCLASH_* 变量显式覆盖。
type Paths struct {
	AppDest     string
	ConfigDir   string
	DataDir     string
	ProfilesDir string
	RuntimeDir  string
	LogsDir     string
	AssetsDir   string
	CorePath    string
	SocketPath  string
	Prefix      string
	ListenAddr  string
}

// ControllerSocket 返回 mihomo 控制接口的 Unix Socket 路径（位于运行目录下，不走 TCP 端口）。
func (p Paths) ControllerSocket() string {
	return filepath.Join(p.RuntimeDir, "mihomo.sock")
}

func envFirst(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// ResolvePaths 根据 fnOS 注入的 TRIM_* 环境变量与 OPENCLASH_* 覆盖项解析路径。
func ResolvePaths() Paths {
	appDest := envFirst("OPENCLASH_APPDEST", "TRIM_APPDEST")
	if appDest == "" {
		// 安装后二进制位于 {TRIM_APPDEST}/server/openclash-server，可据此反推应用目录
		if exe, err := os.Executable(); err == nil {
			dir := filepath.Dir(filepath.Dir(exe))
			if st, err := os.Stat(filepath.Join(dir, "assets")); err == nil && st.IsDir() {
				appDest = dir
			}
		}
	}
	if appDest == "" {
		if wd, err := os.Getwd(); err == nil {
			appDest = wd
		} else {
			appDest = "."
		}
	}
	appDest = filepath.Clean(appDest)

	cfgDir := envFirst("OPENCLASH_CONFIG_DIR", "TRIM_PKGETC")
	if cfgDir == "" {
		cfgDir = filepath.Join(appDest, "localdev", "etc")
	}
	dataDir := envFirst("OPENCLASH_DATA_DIR", "TRIM_PKGVAR")
	if dataDir == "" {
		dataDir = filepath.Join(appDest, "localdev", "var")
	}

	// 共享目录：config/resource 声明了 openclash/profiles，TRIM_DATA_SHARE_PATHS 第一项即对应目录
	profilesDir := envFirst("OPENCLASH_PROFILES_DIR")
	if profilesDir == "" {
		share := envFirst("OPENCLASH_SHARE_DIR", "TRIM_DATA_SHARE_PATHS")
		if share != "" {
			for _, p := range strings.Split(share, ":") {
				if p = strings.TrimSpace(p); p != "" {
					profilesDir = p
					break
				}
			}
		}
	}
	if profilesDir == "" {
		profilesDir = filepath.Join(dataDir, "profiles")
	}

	assetsDir := envFirst("OPENCLASH_ASSETS_DIR")
	if assetsDir == "" {
		assetsDir = filepath.Join(appDest, "assets")
	}
	corePath := envFirst("OPENCLASH_CORE_PATH")
	if corePath == "" {
		corePath = filepath.Join(appDest, "core", "mihomo")
	}
	socketPath := envFirst("OPENCLASH_SOCKET_PATH")
	if socketPath == "" {
		socketPath = filepath.Join(appDest, "app.sock")
	}

	prefix := envFirst("OPENCLASH_GATEWAY_PREFIX")
	if prefix == "" {
		prefix = "/app/openclash"
	}
	prefix = "/" + strings.Trim(strings.TrimSpace(prefix), "/")
	if prefix == "/" {
		prefix = ""
	}

	return Paths{
		AppDest:     filepath.Clean(appDest),
		ConfigDir:   filepath.Clean(cfgDir),
		DataDir:     filepath.Clean(dataDir),
		ProfilesDir: filepath.Clean(profilesDir),
		RuntimeDir:  filepath.Join(filepath.Clean(dataDir), "runtime"),
		LogsDir:     filepath.Join(filepath.Clean(dataDir), "logs"),
		AssetsDir:   filepath.Clean(assetsDir),
		CorePath:    filepath.Clean(corePath),
		SocketPath:  filepath.Clean(socketPath),
		Prefix:      prefix,
		ListenAddr:  envFirst("OPENCLASH_LISTEN"),
	}
}
