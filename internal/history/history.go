// Package history 持久化清理记录，使运行结果可以被列出和撤销。
//
// 它是 DESIGN.md §cleanup 中描述的撤销账本：每次成功的 clean 都会追加一条
// CleanupRecord，记录每个被移动的路径去向何处，以及可以进行恢复的时间窗口。
// Undo 读取最新的一条记录，并把条目从废纸篓移回其原始路径。
//
// 存储是 app 配置目录下的一个 JSON-lines 文件（每行一条记录），它天然是只追加
// 的、崩溃安全的（被截断的最后一行会被忽略），并且便于人工查看。
// 不使用数据库，也没有外部依赖。
package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// Store 持久化清理记录。
type Store struct {
	path string
}

// Open 打开（必要时创建）位于 dir 下的历史存储。
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{path: filepath.Join(dir, "history.jsonl")}, nil
}

// DefaultDir 返回每用户的历史目录，遵循应用自身的配置位置（见 DESIGN.md §appdir）。
func DefaultDir(env configDir) string {
	return filepath.Join(env.Config(), "sensesearch")
}

// Append 写入一条记录。它只追加单行，因此写入中途崩溃也不会损坏先前的记录。
func (s *Store) Append(rec domain.CleanupRecord) error {
	f, err := os.OpenFile(s.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = f.Write(b)
	return err
}

// List 返回所有记录，最新在前。格式错误的末尾行（来自被中断的写入）会被跳过，
// 而不是让整次读取失败。
func (s *Store) List() ([]domain.CleanupRecord, error) {
	f, err := os.Open(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	var out []domain.CleanupRecord
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1024*1024), 16*1024*1024) // 记录可能很大
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec domain.CleanupRecord
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue // 跳过被截断的末尾行
		}
		out = append(out, rec)
	}
	// 最新在前
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// Reversible 报告一条记录是否仍处于其撤销窗口内。
func Reversible(rec domain.CleanupRecord, now time.Time) bool {
	return now.Before(rec.ReversibleUntil)
}

// configDir 是 history store 所需的 paths.Env 子集，在此处声明，以便测试能够
// 注入一个临时目录，而无需构建完整的 Env。
type configDir interface {
	Config() string
}
