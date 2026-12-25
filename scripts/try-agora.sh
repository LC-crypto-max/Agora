#!/usr/bin/env bash
# Agora 一键试玩脚本（Linux / macOS / WSL2）
# 用法：bash scripts/try-agora.sh
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "============================================================"
echo "  Agora 一键试玩启动器（Go + PostgreSQL + Redis 轻量知识社区）"
echo "============================================================"

if ! command -v docker >/dev/null 2>&1; then
  echo "[错误] 未检测到 docker，请先安装 Docker Desktop 或 Docker Engine。"
  echo "提示：如果已安装 Go 1.24+ 与 PostgreSQL，也可运行：go run . -seed"
  exit 1
fi

if ! docker compose version >/dev/null 2>&1; then
  echo "[错误] 未检测到 docker compose v2 插件，请升级 Docker。"
  exit 1
fi

if [ ! -f .env ] && [ -f deploy/docker.env.example ]; then
  echo "[1/4] 首次运行：从 deploy/docker.env.example 生成本地试玩 .env..."
  cp deploy/docker.env.example .env
fi

PORT="${AGORA_PORT:-8080}"
echo "[2/4] 启动 PostgreSQL + Redis(128MB) + Agora 容器..."
docker compose up -d --build

echo "[3/4] 等待服务就绪（http://127.0.0.1:${PORT}/healthz）..."
READY=0
for i in $(seq 1 40); do
  if curl -fsS "http://127.0.0.1:${PORT}/healthz" >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 1
done

if [ "$READY" -ne 1 ]; then
  echo "[警告] 服务仍在初始化中，请运行 docker compose logs -f agora 查看日志。"
  exit 1
fi

# 如果数据库暂无示例内容，自动写入演示版块、账号与双链/辩论/胶囊示例数据
POST_COUNT="$(curl -fsS "http://127.0.0.1:${PORT}/healthz" | sed -n 's/.*"posts":\([0-9]*\).*/\1/p')"
if [ "${POST_COUNT:-0}" = "0" ]; then
  echo "[4/4] 首次试玩库为空，正在写入演示帖子、双链图谱、正反辩论台与时光胶囊..."
  docker compose exec -T agora /app/agora -migrate-only -seed
else
  echo "[4/4] 检测到社区已有 ${POST_COUNT} 篇内容，跳过演示数据写入。"
fi

echo ""
echo "✅ Agora 已就绪！"
echo "   访问地址：  http://127.0.0.1:${PORT}"
echo "   知识图谱：  http://127.0.0.1:${PORT}/graph"
echo "   健康检查：  http://127.0.0.1:${PORT}/healthz"
echo ""
echo "🔑 本地试玩演示账号："
echo "   管理员：    admin / Admin1234!"
echo "   普通成员：  linus_gopher / Member1234!"
echo ""
echo "停止试玩环境：docker compose down"
