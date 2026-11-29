# TODO.md — SenseScrub 待办清单

> 按里程碑拆解的待办事项。状态以 [PROJECTS.md](PROJECTS.md#milestones) 为准;
> 每一项都受 [AGENTS.md](AGENTS.md) 中的不变量约束。

## M0 — 核心引擎 ✅ 已完成

- [x] 领域模型(agent → component → target → candidate,五级风险)
- [x] 跨平台路径(macOS + Windows,`~` 展开,`FAKE_ROOT`)
- [x] 安全核心:symlink jail、受保护文件名/扩展名、OS 受保护目录树、
      24 小时近期守卫、用户自定义排除规则
- [x] Agent 注册表 + 安装检测(home / PATH / 桌面应用)
- [x] 并行只读扫描器(有界 worker、可取消、绝不跟随软链接)
- [x] AI-first CLI(`agents` / `scan` / `schema`)

## M1 — 治理、策略层、清理 + 撤销 🚧 进行中

- [x] **`clean` 执行器** —— `internal/clean`: 冻结计划 + 身份复核
      (inode/size/mtime TOCTOU) + 通过 `trash.Trash` 移动；只读预览
      与 `--yes` 确认强制分离；后端不可用则拒绝（绝不退回硬删）。
- [x] **`plan`** —— `internal/plan` 只读冻结差异；`PreviewOnly` 策略
      模式让 plan 能枚举「将会发生什么」而不授予删除权限。
- [x] **废纸篓后端** —— `trash_darwin.go`(直接移入 ~/.Trash) /
      `trash_windows.go`(诚实标记 Available=false, 待 Win32 shell) /
      `trash_other.go`(拒绝删除)。遵守 `Available()`。
- [ ] **运行中进程锁** —— 把 `proc.Procs` 喂给策略层,某个 agent 正在运行时,
      拒绝删除它的非 `RunSafe` 数据。(接口已建，CLI 尚未注入)
- [x] **`CapHardDelete`** —— CLI `--hard` 需与 `--yes` 同时传入，policy
      侧要求 `CapHardDelete` 能力；默认仍是移入废纸篓。
- [x] **历史 / 撤销账本** —— `internal/history` append-only JSONL 记录
      每次清理的 moved 项与可逆窗口；`sensesearch history` 可查。
      `sensesearch undo` 从废纸篓还原（已实现，e2e 验证）。
- [ ] **失控边界** —— policy 已有 `MaxEntries`/`MaxBytes` 字段；CLI
      尚未暴露 flag / 默认值。
- [x] **测试** —— clean 执行器测试覆盖: 后端不可用拒绝、身份漂移跳过、
      已消失文件 no-op、后端错误记失败；policy 预览/拒绝保护项测试；
      `make all` + win cross-compile + race 全绿。

## M2 — GUI + 托盘 ⏳

- [ ] 承载设计系统的 Wails 外壳(`web/src/App.tsx` 已有脚手架)。
- [ ] 依照 [EXPERIENCE_UX.md](docs/EXPERIENCE_UX.md) 实现各视图:扫描、
      按 agent、分类明细、报告。
- [ ] 用真实扫描状态驱动 **Organism**(`web/src/components/Organism.tsx`),
      替换掉当前的 fixture。
- [ ] 菜单栏托盘。
- [x] 移除虚拟数据(`fixture.ts` 已删除)；App 现从 Wails 绑定或
      `web/public/scan.json` 加载真实扫描数据。
- [ ] **存储占比视图** —— [STORAGE_MAP.md](docs/STORAGE_MAP.md) 里的
      可下钻 treemap;需要后端提供 `Aggregate(root, candidates) StorageNode`。

## M3 — 插件系统 ⏳

- [ ] 声明式 `agents.d/`(规则文件,无需重新编译)。
- [ ] 原生 `pluginrt` 运行时 —— 先在 `docs/` 里设计好 API 表面
      (依 [AGENTS.md](AGENTS.md),不要临时随手引入)。

## M4 — 常驻托盘、磁盘守卫、顾问 ⏳

- [ ] 低磁盘后台守卫(`CapAutostart`)。
- [ ] 操作系统通知(`CapNotify`)。
- [ ] 可选的 AI 顾问 —— **只做分类,绝不删除**。

## M5 — 打包 + 签名 ⏳

- [ ] macOS 公证(notarization)。
- [ ] Windows Authenticode 签名。

---

## 任何一项「完成」前的固定检查

`make vet` 干净、`make test` 通过(凡是涉及扫描器或安全的改动还要
`make race` 通过)、安全不变量没有被削弱,且每条破坏性路径都有测试证明它
会拒绝受保护输入 —— 一项改动才算完成。
