package scan

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// TestSizeTree_DedupesHardlinks 是承重的诚实性属性：同一 inode 在树内被多个路径
// 引用（硬链接）时，磁盘上只存一份，因此 size 只把它算一次，重复部分计入
// sharedSize。这正是需求 §1.4 的"按目录大小估算会高估可释放空间"的修复：
// 可回收量 = size - sharedSize。
//
// 场景模拟 Hugging Face hub：一个 blob 被硬链接进 blobs/ 和 snapshots/<rev>/。
func TestSizeTree_DedupesHardlinks(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "hub")
	blobs := filepath.Join(root, "blobs")
	snap := filepath.Join(root, "snapshots", "rev1")
	if err := os.MkdirAll(blobs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(snap, 0o755); err != nil {
		t.Fatal(err)
	}

	// 一个 2048 字节的真实 blob，被硬链接到 4 个快照位置（真实 HF hub 场景：
	// blobs/ 存一份，snapshots/<rev>/ 每个版本各硬链一份）。
	blob := filepath.Join(blobs, "sha256-abc")
	if err := os.WriteFile(blob, make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if err := os.Link(blob, filepath.Join(snap, fmt.Sprintf("model.bin.%d", i))); err != nil {
			t.Fatal(err)
		}
	}

	sc := New(Options{})
	size, files, shared, errs := sc.sizeTree(root)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	// 5 个路径引用同一 inode（blobs/ 一份 + snapshots/ 四份）。逐文件累加=5×2048，
	// 磁盘真实占用=2048。
	if size != 2048*5 {
		t.Fatalf("size 应为逐文件累加 2048*5=10240（显示体积），got %d", size)
	}
	// 重复引用 4 次 → 虚增部分 = 4×2048 = 8192。
	if shared != 2048*4 {
		t.Fatalf("sharedSize 应为 2048*4=8192（4 个重复引用），got %d", shared)
	}
	// 可回收量 = size - sharedSize = 2048（删除后真正释放的磁盘字节）。
	if size-shared != 2048 {
		t.Fatalf("可回收量 size-shared 应为 2048（真实磁盘占用），got %d", size-shared)
	}
	// 文件计数仍应反映 5 个路径（files 是路径数，不是 inode 数）。
	if files != 5 {
		t.Fatalf("files 应为 5（路径数，含硬链接引用），got %d", files)
	}
}

// TestSizeTree_NoHardlinks_SharedZero 验证没有硬链接时 sharedSize 为 0，行为与
// 之前完全一致（不回归）。
func TestSizeTree_NoHardlinks_SharedZero(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "cache")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a.bin", "b.bin", "c.bin"} {
		if err := os.WriteFile(filepath.Join(root, f), make([]byte, 1024), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sc := New(Options{})
	size, files, shared, errs := sc.sizeTree(root)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if size != 3072 || files != 3 || shared != 0 {
		t.Fatalf("no-hardlink 基线错误：size=%d files=%d shared=%d", size, files, shared)
	}
}
