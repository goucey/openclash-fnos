package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// tailFile 读取文件尾部最多 maxLines 行（同时限制读取字节数）。
// 文件不存在时返回空列表而不是错误：日志尚未产生是正常状态。
func tailFile(path string, maxLines, maxBytes int) ([]string, error) {
	if maxLines <= 0 {
		maxLines = 200
	}
	if maxBytes <= 0 {
		maxBytes = 256 << 10
	}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return []string{}, nil
	}
	start := st.Size() - int64(maxBytes)
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	text := strings.TrimRight(string(data), "\r\n")
	if text == "" {
		return []string{}, nil
	}
	lines := strings.Split(text, "\n")
	if start > 0 && len(lines) > 0 {
		// 第一行可能被截断
		lines = lines[1:]
	}
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], "\r")
	}
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	return lines, nil
}

func (a *App) coreLogPath() string   { return filepath.Join(a.paths.LogsDir, "mihomo.log") }
func (a *App) serverLogPath() string { return filepath.Join(a.paths.LogsDir, "server.log") }
