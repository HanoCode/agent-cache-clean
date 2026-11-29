# STORAGE_MAP.md — 存储占比视图（CPU/磁力层级图）

> 一个"类似 CPU 结构图"的视图，让用户一眼看清当前电脑存储被谁占着。
> 配套交互原型：[docs/storage-map.html](./storage-map.html)

## 1. 为什么是"层级磁力树"而不是饼图/普通 treemap

| 方案 | 问题 |
|---|---|
| 饼图 | 只能表达一层占比，无法表达"磁盘→用户→agent→子目录"的嵌套 |
| 普通 squarify treemap | 有嵌套但边界模糊，深层目录看不清归属，难交互 |
| **层级磁力树（icicle / zoomable treemap 混合）** | ✅ 同时表达**占比 + 层级归属**，可逐层下钻，形态最像 CPU 结构图（一个根、多级分支、面积=占用） |

采用 **可下钻的嵌套 treemap（squarified）**：
- 每个矩形面积 ∝ 该节点的磁盘占用
- 颜色 = 归属维度（agent / 类型 / 风险 / 磁盘）
- **点击即下钻**一层，面包屑可回退 —— 这正是"CPU 结构图"那种"整体→模块→子模块"的阅读方式
- 矩形内文字随面积自适应（大块显示名称+体积+占比，小块只显示名称，更小不显示但可 hover tooltip）

## 2. 数据模型（前端 tree，后端 scan.Result 聚合而成）

```
StorageNode {
  id        string     // 稳定 id
  name      string     // 显示名（"~/.codex" / "computer-use" / "npm _npx"）
  path      string     // 绝对或 ~ 相对路径
  size      int64      // 自身+子孙占用（目录为累加）
  fileCount int
  children  []StorageNode
  // 归属维度，用于着色与筛选
  agent     string     // "codex" / "depcache" / "unknown"
  kind      Kind       // session/plugin/skill/mcp/codegraph/depcache/...
  risk      Risk       // 安全分级，最高风险子节点向上传播
  locked    bool       // 是否含锁定项
}
```

后端新增 `Aggregate(root string, candidates []Candidate) StorageNode`：把扁平的
`Candidate` 列表按真实路径前缀重建成一棵带 size 累加的树。

## 3. 布局算法：squarify（保证方块接近正方形）

朴素 slice-dice 会产生细长条，可读性差。**squarify** 递归地把每层按面积切分成
接近正方形的矩形，是最成熟的 treemap 布局。前端约 60 行纯函数实现，零依赖。

```
squarify(children[], x, y, w, h) -> rects[]
  按 size 降序
  逐个尝试把节点加入"当前行"，用 aspect-ratio 评分决定是否换行
  行内按面积比例分配宽度，列内按比例分配高度
```

## 4. 下钻与面包屑（"CPU 结构图"的阅读方式）

```
[整块磁盘 931GB]  ›  [用户 bws 468GB]  ›  [AI 相关 2.6GB]  ›  [Codex 185MB]
```

- 默认根 = "AI 相关占用"聚合根（本工具的关注面），不是整个磁盘，避免一进来全是
  与本工具无关的系统大文件
- **点击矩形 → 下钻成新根**；矩形内可继续点子块
- **面包屑**点击任意祖先 → 跳回该层
- 支持"回到全部 AI 占用"一键复位
- 深层矩形 hover 高亮 + tooltip（路径/体积/文件数/风险/是否可清）

## 5. 着色维度（可切换，与主 UI 风险色一致）

| 维度 | 说明 |
|---|---|
| **按风险**（默认） | 🟢安全/🟠待确认/🟡可再生/🔴敏感/⛔保护/⚪未识别 —— 与全局语义色一致 |
| 按 agent | 每个 agent 一个识别色 |
| 按类型 | session/plugin/skill/mcp/codegraph/depcache/model/log/temp |
| 按磁盘 | 仅"整盘视图"下按物理卷着色 |

风险色永远语义唯一，**不得被 agent 色或主题覆盖**（与 DESIGN.md 一致）。

## 6. 与清理动作的联动

- 点击矩形 → 右侧/下方面板显示该节点下**所有 Candidate 明细**，可直接勾选
- 节点含 ⛔保护项 → 边框加锁标记，tooltip 说明"含凭证/配置，不可整体清理"
- 节点整体 🟢 → 显示"整块可安全回收 X"
- 双击 🟢 叶子 → 快速加入/移出清理选择
- "只看可清理"开关 → 灰掉不可清理的子树，让 🟢 区域凸显

## 7. 视图模式

1. **AI 占用视图**（默认）：聚合所有已识别 agent + MCP/skill/codegraph/依赖缓存
2. **单 agent 视图**：只下钻某个 agent（从 Agent 页跳入）
3. **整盘概览视图**（可选，谨慎）：从 `/` 或用户目录聚合，AI 相关高亮、其余淡显
   —— 用于"我的磁盘到底被什么吃了"的总览，但**只能看不能从这里发起清理**，
   避免误删非 AI 文件

## 8. 性能

- 布局是纯函数、每帧 O(n)；节点数通常 < 2000，无需 web worker
- 仅对**展开的层**做布局，折叠层按 size 折叠为一个矩形
- 面积 < 阈值（如 < 0.3% 且像素过小）的节点折叠为"其他"聚合块，防止碎块不可读
- resize 用 ResizeObserver 重算，避免全量重渲染

## 9. 无障碍

- 整棵树同时提供**列表形态**（可键盘 Tab 遍历，每项 aria-label 含 名称+体积+占比+风险）
- 矩形 `role="img"` + aria-label；纯键盘用户可用列表视图完成与图形视图等价的操作
- 不依赖纯颜色：矩形内始终有文字或 tooltip 提供风险文字标签
