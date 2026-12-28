package app

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	maxConfigSize  = 20 << 20 // 单个配置文件上限 20MB
	maxProfileName = 100
)

var profileNameRe = regexp.MustCompile(`^[\p{L}\p{N}_][\p{L}\p{N} ._()\-]{0,96}\.(yaml|yml)$`)

// ValidProfileName 校验配置文件名称：禁止路径分隔符与目录穿越，必须以 .yaml/.yml 结尾。
func ValidProfileName(name string) bool {
	if name == "" || len(name) > maxProfileName || strings.Contains(name, "..") {
		return false
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return false
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return profileNameRe.MatchString(name)
}

// ValidateYAMLConfig 校验内容是一份可解析为映射结构的 YAML（Clash / mihomo 配置）。
func ValidateYAMLConfig(content []byte) error {
	if len(bytes.TrimSpace(content)) == 0 {
		return errors.New("配置文件内容不能为空")
	}
	if len(content) > maxConfigSize {
		return fmt.Errorf("配置文件超过 %d MB 上限", maxConfigSize>>20)
	}
	var m map[string]any
	if err := yaml.Unmarshal(content, &m); err != nil {
		return fmt.Errorf("YAML 格式无效：%v", err)
	}
	if m == nil {
		return errors.New("配置文件必须是 YAML 映射结构（key: value）")
	}
	return nil
}

// ProfileInfo 是配置文件的列表项。
type ProfileInfo struct {
	Name           string    `json:"name"`
	Size           int64     `json:"size"`
	UpdatedAt      time.Time `json:"updated_at"`
	Active         bool      `json:"active"`
	SubscriptionID string    `json:"subscription_id,omitempty"`
}

// ProfileStore 管理共享目录中的 Clash 配置文件。
type ProfileStore struct {
	dir string
}

func NewProfileStore(dir string) *ProfileStore {
	return &ProfileStore{dir: dir}
}

func (ps *ProfileStore) Dir() string { return ps.dir }

func (ps *ProfileStore) path(name string) (string, error) {
	if !ValidProfileName(name) {
		return "", fmt.Errorf("配置文件名称不合法")
	}
	full := filepath.Join(ps.dir, name)
	// 双重确认：结果必须仍在配置目录内
	rel, err := filepath.Rel(ps.dir, full)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("配置文件名称不合法")
	}
	return full, nil
}

func (ps *ProfileStore) EnsureDir() error {
	return os.MkdirAll(ps.dir, 0o755)
}

// List 列出目录下所有合法的 YAML 配置（按修改时间倒序）。
func (ps *ProfileStore) List() ([]ProfileInfo, error) {
	entries, err := os.ReadDir(ps.dir)
	if os.IsNotExist(err) {
		return []ProfileInfo{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]ProfileInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !ValidProfileName(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, ProfileInfo{
			Name:      e.Name(),
			Size:      info.Size(),
			UpdatedAt: info.ModTime(),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Exists 判断配置文件是否存在。
func (ps *ProfileStore) Exists(name string) bool {
	full, err := ps.path(name)
	if err != nil {
		return false
	}
	st, err := os.Stat(full)
	return err == nil && !st.IsDir()
}

// Read 读取配置文件内容。
func (ps *ProfileStore) Read(name string) ([]byte, error) {
	full, err := ps.path(name)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(full)
	if os.IsNotExist(err) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, os.ErrNotExist
	}
	if st.Size() > maxConfigSize {
		return nil, fmt.Errorf("配置文件超过 %d MB 上限", maxConfigSize>>20)
	}
	return os.ReadFile(full)
}

// Write 原子写入配置文件（不负责校验 YAML，调用方应先校验或由 ValidateYAMLConfig 负责）。
func (ps *ProfileStore) Write(name string, content []byte) error {
	full, err := ps.path(name)
	if err != nil {
		return err
	}
	if len(content) > maxConfigSize {
		return fmt.Errorf("配置文件超过 %d MB 上限", maxConfigSize>>20)
	}
	if err := ps.EnsureDir(); err != nil {
		return err
	}
	return atomicWriteFile(full, content, 0o644)
}

// Delete 删除配置文件。
func (ps *ProfileStore) Delete(name string) error {
	full, err := ps.path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil {
		return err
	}
	return nil
}

// Rename 重命名配置文件（目标不存在时才允许）。
func (ps *ProfileStore) Rename(oldName, newName string) error {
	if oldName == newName {
		return nil
	}
	src, err := ps.path(oldName)
	if err != nil {
		return err
	}
	dst, err := ps.path(newName)
	if err != nil {
		return err
	}
	if _, err := os.Stat(src); err != nil {
		if os.IsNotExist(err) {
			return os.ErrNotExist
		}
		return err
	}
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("目标配置文件已存在")
	}
	return os.Rename(src, dst)
}

// EnsureDefault 在配置目录中没有任何 YAML 时写入内置默认配置。
func (ps *ProfileStore) EnsureDefault() (bool, error) {
	if err := ps.EnsureDir(); err != nil {
		return false, err
	}
	entries, err := os.ReadDir(ps.dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if !e.IsDir() && ValidProfileName(e.Name()) {
			return false, nil
		}
	}
	if err := ps.Write("config.yaml", []byte(DefaultProfileYAML)); err != nil {
		return false, err
	}
	return true, nil
}

// DefaultProfileYAML 是首次安装时写入的示例配置，仅包含直连规则。
const DefaultProfileYAML = `# OpenClash 默认配置文件
# 该配置仅包含直连规则，请在此处添加自己的代理节点，或到“配置文件 / 订阅”页面导入自己的配置。
mixed-port: 7890
allow-lan: false
mode: rule
log-level: info

dns:
  enable: true
  listen: 127.0.0.1:1053
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  default-nameserver:
    - 223.5.5.5
    - 119.29.29.29
  nameserver:
    - 223.5.5.5
    - 119.29.29.29

proxies: []
proxy-groups: []
rules:
  - MATCH,DIRECT
`
