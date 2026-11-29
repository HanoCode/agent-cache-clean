#!/usr/bin/env bash
# sbin/run.sh —— 运行 SenseScrub 桌面应用（默认）或 CLI。
#
# 无参数时默认启动桌面应用（gui）。CLI 子命令（agents / scan / plan 等）仍调用
# ./bin/sensesearch，默认只读。破坏性的 `clean` 不在此处提供便捷入口：必须显式
# 传入 --yes，并且仍然经过 internal/policy -> internal/clean。本脚本不绕过 policy
# 层。`gui` 只负责启动应用；应用只会在用户于自身确认弹窗中确认后才删除文件。
set -euo pipefail

cd "$(dirname "$0")/.."

BIN=./bin/sensesearch      # CLI，由 `make cli` 构建（!gui 标签）
GUI_BIN=./bin/SenseScrub   # 桌面应用，由 `wails3 task build` 构建（gui 标签）

ensure_cli() {
  if [ ! -x "$BIN" ]; then
    echo "==> $BIN 不存在，先构建" >&2
    make cli
  fi
}

ensure_gui() {
  if [ ! -x "$GUI_BIN" ]; then
    # `wails3 task build` 会重新生成 web/src/bindings、构建 web/dist，并以
    # -tags production,gui 编译（见 Taskfile.yml 的 EXTRA_TAGS）。它还会运行
    # go mod tidy 与 npm install，因此首次构建可能改动 go.mod / go.sum。
    if ! command -v wails3 >/dev/null 2>&1; then
      echo "==> $GUI_BIN 不存在，且 PATH 中没有 wails3；请先安装 Wails v3 CLI" >&2
      exit 1
    fi
    echo "==> $GUI_BIN 不存在，先执行 wails3 task build" >&2
    wails3 task build
  fi
}

# 默认命令为 gui：直接运行 `sbin/run.sh` 即启动桌面应用。
CMD="${1:-gui}"   # gui（默认）| agents | scan | plan | schema | version | history
shift || true

case "$CMD" in
  gui)
    ensure_gui
    exec "$GUI_BIN" "$@"
    ;;
  agents|scan|plan|schema|version|help|-h|--help)
    ensure_cli
    exec "$BIN" "$CMD" "$@"
    ;;
  history)
    ensure_cli
    exec "$BIN" history "$@"
    ;;
  clean|undo)
    # 破坏性/撤销路径：必须交给真正的二进制执行 policy 检查。
    # 不设默认值；clean 必须显式带 --yes，避免误执行。
    echo "==> 注意：'$CMD' 是破坏性路径（internal/policy -> internal/clean）。" >&2
    if [ "$CMD" = "clean" ] && ! printf '%s\n' "$@" | grep -qx -- '--yes'; then
      echo "    拒绝执行：clean 必须显式带 --yes。请重新运行：sbin/run.sh clean --yes [...]" >&2
      exit 2
    fi
    ensure_cli
    exec "$BIN" "$CMD" "$@"
    ;;
  *)
    echo "    未知子命令 '$CMD'；运行 '$BIN help' 查看命令列表" >&2
    echo "    启动桌面应用：sbin/run.sh gui" >&2
    exit 2
    ;;
esac
