package engine

import (
	"path"
	"sort"
	"strings"

	"github.com/HanoCode/agent-cache-clean/internal/domain"
)

// StorageNode 是存储占用树中的一个节点。它对应
// docs/STORAGE_MAP.md §2 与 web/src/types.ts 的 StorageNode —— 是 Go 引擎
// 与 React treemap 之间的唯一契约。
//
// size 是该节点自身的字节数加上所有后代节点的字节数（目录汇总），因此
// 父节点的面积始终等于其子节点面积之和。risk 把后代节点中最高（最危险）
// 的风险向上传递，使 treemap 能按最坏情况为整棵子树着色。
type StorageNode struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Path      string        `json:"path"`
	Size      int64         `json:"size"`
	FileCount int           `json:"fileCount"`
	Children  []StorageNode `json:"children"`
	Agent     string        `json:"agent"`
	Kind      string        `json:"kind"`
	Risk      string        `json:"risk"`
	Locked    bool          `json:"locked"`
}

// Aggregate 把扁平的候选列表重建为一棵存储树：将每个候选的显示路径切分成
// 多段，并把它们嵌套到一个共享根节点下。size 向父节点汇总，risk 把最高
// 层级向上传递，这样前端 treemap 就能从这一棵树为每个矩形着色和定尺寸。
//
// 根节点是一个合成的 "AI 相关占用" 节点（本工具的关注点），而非整块
// 磁盘 —— 规格（STORAGE_MAP.md §4）刻意避免先展示无关的系统文件。
func Aggregate(cands []domain.Candidate) StorageNode {
	root := StorageNode{
		ID:   "root",
		Name: "AI 相关占用",
		Path: "~",
		Risk: string(domain.RiskUnknown),
	}

	for _, c := range cands {
		// 遍历显示路径的各段，按需创建中间节点。DisplayPath 是
		// "~/.codex/computer-use/old.bin" 这种形式 —— 去掉 "~" 前缀后，
		// 每一个 "/" 分段成为一层。
		segs := splitDisplayPath(c.DisplayPath)
		if len(segs) == 0 {
			// 退回到以解析后的路径为键的单个节点。
			segs = []string{path.Base(c.ResolvedPath)}
		}
		cur := &root
		for i, seg := range segs {
			child := cur.findChild(seg)
			if child == nil {
				childPath := strings.TrimSuffix(cur.Path, "/") + "/" + seg
				if cur.Path == "~" {
					childPath = "~/" + seg
				}
				cur.Children = append(cur.Children, StorageNode{
					ID:   cur.ID + "." + seg,
					Name: seg,
					Path: childPath,
					Risk: string(domain.RiskUnknown),
				})
				child = &cur.Children[len(cur.Children)-1]
			}
			_ = i
			cur = child
		}
		// 此时 cur 就是代表该候选的叶子节点。
		cur.Size += c.Size
		cur.FileCount += c.Files
		cur.Agent = c.AgentName
		cur.Kind = string(c.Kind)
		cur.Risk = string(c.Risk)
		if c.Locked {
			cur.Locked = true
		}
	}

	rollup(&root)
	sortChildren(&root)
	return root
}

// splitDisplayPath 把 "~/.codex/computer-use/" 切分成多段，去掉开头的 "~"
// 以及末尾斜杠产生的空片段。
func splitDisplayPath(p string) []string {
	p = strings.TrimPrefix(p, "~")
	var out []string
	for _, seg := range strings.Split(p, "/") {
		if seg = strings.TrimSpace(seg); seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// findChild 返回具有给定名称的已有子节点，若无则返回 nil。
func (n *StorageNode) findChild(name string) *StorageNode {
	for i := range n.Children {
		if n.Children[i].Name == name {
			return &n.Children[i]
		}
	}
	return nil
}

// rollup 把每个节点的 size/filecount 在其所有后代上求和，并把最高风险
// 与 locked 标志向上传递。叶子节点上设置的 size 被保留；内部节点从子节点
// 累加而来。
func rollup(n *StorageNode) (int64, int, domain.Risk, bool) {
	var size int64
	var files int
	worst := domain.RiskUnknown
	locked := n.Locked

	for i := range n.Children {
		c := &n.Children[i]
		cs, cf, cr, cl := rollup(c)
		size += cs
		files += cf
		locked = locked || cl
		if riskRank(cr) > riskRank(worst) {
			worst = cr
		}
	}
	size += n.Size
	files += n.FileCount
	n.Size = size
	n.FileCount = files
	n.Locked = locked
	// 拥有自身显式风险的节点（叶子候选）若其风险层级高于子节点传递上来的
	// 风险，则保留自身的风险。
	if own := domain.Risk(n.Risk); riskRank(own) > riskRank(worst) {
		worst = own
	}
	n.Risk = string(worst)
	return size, files, worst, locked
}

// riskRank 按严重程度为各风险层级排序，用于向上传递。排名越高越危险；
// unknown 排名最低，因此任何真实的分类结果总会胜出。
func riskRank(r domain.Risk) int {
	switch r {
	case domain.RiskProtected:
		return 6
	case domain.RiskMeasureOnly:
		// 模型权重层：结构性不可删（只测量），与 protected 同属"最需上浮呈现"，
		// 排在 protected 之下、sensitive 之上。
		return 5
	case domain.RiskSensitive:
		return 4
	case domain.RiskRegret:
		return 3
	case domain.RiskConfirm:
		return 2
	case domain.RiskSafe:
		return 1
	default: // unknown（未知）
		return 0
	}
}

// sortChildren 将每一层按 size 降序排列，使 treemap 先布局占用最大的
// 项（squarify 算法在生成接近正方形的矩形时更偏好这种顺序）。
func sortChildren(n *StorageNode) {
	sort.SliceStable(n.Children, func(i, j int) bool {
		return n.Children[i].Size > n.Children[j].Size
	})
	for i := range n.Children {
		sortChildren(&n.Children[i])
	}
}
