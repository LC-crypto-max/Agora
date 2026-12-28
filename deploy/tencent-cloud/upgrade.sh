#!/usr/bin/env bash
set -euo pipefail

# Agora 腾讯云中国大陆节点安全升级与自动回滚脚本
# 支持直接传入本地上传的二进制/压缩包，或通过镜像 URL 下载，不强制直连海外 GitHub。

BIN_PATH=""
TAR_PATH=""
URL=""
EXPECTED_SHA256=""
SKIP_BACKUP="0"

usage() {
  cat <<'EOF'
用法:
  sudo bash upgrade.sh --bin /tmp/agora-linux-amd64 [--sha256 <hex>]
  sudo bash upgrade.sh --tarball /tmp/agora-linux-amd64.tar.gz [--sha256 <hex>]
  sudo bash upgrade.sh --url https://your-mirror/agora-linux-amd64.tar.gz [--sha256 <hex>]

选项:
  --bin <路径>        直接指定已上传的新版 agora 二进制文件
  --tarball <路径>    指定本地 .tar.gz 发布包（内含 agora 二进制）
  --url <地址>        从指定 URL / 国内加速镜像下载 .tar.gz 或二进制
  --sha256 <哈希>     可选，严格校验文件 SHA-256
  --skip-backup       跳过升级前加密数据库备份（不推荐）
  -h, --help          显示帮助
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --bin) BIN_PATH="${2:-}"; shift 2 ;;
    --tarball) TAR_PATH="${2:-}"; shift 2 ;;
    --url) URL="${2:-}"; shift 2 ;;
    --sha256) EXPECTED_SHA256="${2:-}"; shift 2 ;;
    --skip-backup) SKIP_BACKUP="1"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "未知参数: $1" >&2; usage; exit 1 ;;
  esac
done

if [[ "${EUID}" -ne 0 ]]; then
  echo "请使用 root 或 sudo 运行本脚本。" >&2
  exit 1
fi

TMP_DIR="$(mktemp -d /tmp/agora-upgrade.XXXXXX)"
trap 'rm -rf "${TMP_DIR}"' EXIT

SRC_FILE=""
if [[ -n "${URL}" ]]; then
  echo "[1/5] 正在下载安装包: ${URL}"
  DL_TARGET="${TMP_DIR}/download.pkg"
  curl -fSL --retry 3 --connect-timeout 15 -o "${DL_TARGET}" "${URL}"
  if [[ "${URL}" == *.tar.gz || "${URL}" == *.tgz ]]; then
    TAR_PATH="${DL_TARGET}"
  else
    BIN_PATH="${DL_TARGET}"
  fi
fi

if [[ -n "${TAR_PATH}" ]]; then
  SRC_FILE="${TAR_PATH}"
elif [[ -n "${BIN_PATH}" ]]; then
  SRC_FILE="${BIN_PATH}"
else
  echo "请通过 --bin、--tarball 或 --url 指定升级包。" >&2
  usage
  exit 1
fi

if [[ ! -f "${SRC_FILE}" ]]; then
  echo "找不到文件: ${SRC_FILE}" >&2
  exit 1
fi

if [[ -n "${EXPECTED_SHA256}" ]]; then
  echo "[校验] 验证 SHA-256 摘要..."
  ACTUAL_SHA256="$(sha256sum "${SRC_FILE}" | awk '{print $1}')"
  if [[ "${ACTUAL_SHA256,,}" != "${EXPECTED_SHA256,,}" ]]; then
    echo "SHA-256 校验失败！期望 ${EXPECTED_SHA256}，实际 ${ACTUAL_SHA256}" >&2
    exit 1
  fi
fi

NEW_BIN="${TMP_DIR}/agora.new"
if [[ -n "${TAR_PATH}" ]]; then
  tar -xzf "${TAR_PATH}" -C "${TMP_DIR}"
  FOUND="$(find "${TMP_DIR}" -maxdepth 2 -type f -name 'agora' | head -n1 || true)"
  if [[ -z "${FOUND}" ]]; then
    echo "压缩包中未找到 agora 可执行文件。" >&2
    exit 1
  fi
  cp "${FOUND}" "${NEW_BIN}"
else
  cp "${BIN_PATH}" "${NEW_BIN}"
fi
chmod 0755 "${NEW_BIN}"

# 升级前备份数据库
if [[ "${SKIP_BACKUP}" != "1" && -x /usr/local/sbin/agora-backup-encrypted.sh ]]; then
  echo "[2/5] 升级前执行加密数据库备份..."
  /usr/local/sbin/agora-backup-encrypted.sh
else
  echo "[2/5] 跳过备份（未安装备份脚本或传入 --skip-backup）。"
fi

# 保留旧版本用于失败自动回滚
HAVE_PREV="0"
if [[ -x /opt/agora/agora ]]; then
  cp -p /opt/agora/agora /opt/agora/agora.prev
  HAVE_PREV="1"
fi

rollback() {
  echo "[回滚] 检测到异常，正在回滚到上一版本..." >&2
  if [[ "${HAVE_PREV}" == "1" && -x /opt/agora/agora.prev ]]; then
    mv -f /opt/agora/agora.prev /opt/agora/agora
    systemctl restart agora || true
  fi
  exit 1
}

echo "[3/5] 安装新二进制并执行数据库迁移..."
install -m 0755 -o root -g root "${NEW_BIN}" /opt/agora/agora
if ! sudo -u agora bash -c 'set -a; source /etc/agora/.env; set +a; /opt/agora/agora -migrate-only'; then
  rollback
fi

echo "[4/5] 重启 agora.service..."
if ! systemctl restart agora; then
  rollback
fi

echo "[5/5] 探测本地健康接口 /healthz..."
HEALTHY="0"
for _ in $(seq 1 15); do
  if curl -fsS http://127.0.0.1:8080/healthz >/dev/null 2>&1; then
    HEALTHY="1"
    break
  fi
  sleep 1
done

if [[ "${HEALTHY}" != "1" ]]; then
  journalctl -u agora -n 30 --no-pager >&2 || true
  rollback
fi

echo "升级成功！服务已通过健康检查。"
curl -fsS http://127.0.0.1:8080/healthz
echo ""
