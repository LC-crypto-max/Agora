#!/usr/bin/env bash
set -euo pipefail

# Agora 腾讯云中国大陆节点（Ubuntu 24.04 LTS）一键初始化与安全加固脚本
# 支持两阶段部署：
#   阶段一（备案前测试）：sudo bash bootstrap.sh --mode pre-icp --bin /tmp/agora-linux-amd64
#   阶段二（备案后上线）：sudo bash bootstrap.sh --domain forum.example.com --bin /tmp/agora-linux-amd64

MODE=""
DOMAIN=""
BIN_SRC=""
SSH_PORT="22"
SKIP_SSH_HARDENING="0"
REGISTRATION_MODE="open"

usage() {
  cat <<'EOF'
用法:
  sudo bash bootstrap.sh [选项]

选项:
  --domain <域名>          正式 HTTPS 域名（提供后自动进入 production 模式并配置 Caddy HTTPS）
  --mode <pre-icp|production>
                           显式指定模式（不传 --domain 时默认为 pre-icp）
  --bin <路径>             本地已上传的 Linux amd64 二进制文件路径（如 /tmp/agora-linux-amd64）
  --registration <open|closed>
                           注册开关（默认 open，邀请制可设为 closed）
  --ssh-port <端口>        SSH 端口（默认 22）
  --skip-ssh-hardening     跳过 SSH 密码登录关闭加固
  -h, --help               显示帮助
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --domain) DOMAIN="${2:-}"; shift 2 ;;
    --mode) MODE="${2:-}"; shift 2 ;;
    --bin) BIN_SRC="${2:-}"; shift 2 ;;
    --registration) REGISTRATION_MODE="${2:-open}"; shift 2 ;;
    --ssh-port) SSH_PORT="${2:-22}"; shift 2 ;;
    --skip-ssh-hardening) SKIP_SSH_HARDENING="1"; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "未知参数: $1" >&2; usage; exit 1 ;;
  esac
done

if [[ "${EUID}" -ne 0 ]]; then
  echo "请使用 root 或 sudo 运行本脚本。" >&2
  exit 1
fi

if [[ -z "${MODE}" ]]; then
  if [[ -n "${DOMAIN}" ]]; then
    MODE="production"
  else
    MODE="pre-icp"
  fi
fi

if [[ "${MODE}" == "production" && -z "${DOMAIN}" ]]; then
  echo "production 模式必须通过 --domain 指定已备案域名（例如 --domain forum.example.com）。" >&2
  exit 1
fi

if [[ "${REGISTRATION_MODE}" != "open" && "${REGISTRATION_MODE}" != "closed" ]]; then
  echo "--registration 只能为 open 或 closed。" >&2
  exit 1
fi

log() {
  printf '\n\033[1;34m[Agora]\033[0m %s\n' "$1"
}

warn() {
  printf '\033[1;33m[注意]\033[0m %s\n' "$1"
}

# 1. 时区与基础安全组件
log "1/8 设置时区（Asia/Shanghai）并安装基础软件与安全组件..."
timedatectl set-timezone Asia/Shanghai 2>/dev/null || true
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq \
  postgresql postgresql-contrib \
  ufw fail2ban unattended-upgrades \
  curl ca-certificates gnupg openssl debian-keyring debian-archive-keyring apt-transport-https

systemctl enable --now postgresql unattended-upgrades

# 2. 仅在 production 模式安装 Caddy（自动申请 HTTPS 证书）
if [[ "${MODE}" == "production" ]]; then
  if ! command -v caddy >/dev/null 2>&1; then
    log "2/8 安装 Caddy（用于自动签发并续期 HTTPS 证书）..."
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
    curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' > /etc/apt/sources.list.d/caddy-stable.list
    apt-get update -qq
    apt-get install -y -qq caddy
  else
    log "2/8 Caddy 已安装，跳过安装步骤。"
  fi
else
  log "2/8 当前为 pre-icp（备案前测试）模式，暂不配置公网 Caddy HTTPS。"
fi

# 3. 防火墙与 Fail2Ban 加固
log "3/8 配置 UFW 防火墙（仅放行 SSH/80/443，严禁暴露 PostgreSQL 5432 与应用 8080）..."
ufw default deny incoming
ufw default allow outgoing
ufw allow "${SSH_PORT}/tcp" comment 'SSH'
ufw allow 80/tcp comment 'HTTP (ACME & HTTPS Redirect)'
ufw allow 443/tcp comment 'HTTPS'
ufw --force enable

cat > /etc/fail2ban/jail.d/agora-sshd.local <<EOF
[sshd]
enabled = true
port = ${SSH_PORT}
maxretry = 5
findtime = 10m
bantime = 1h
EOF
systemctl enable --now fail2ban
systemctl restart fail2ban

# 4. SSH 安全加固（仅在确认已配置 SSH 公钥时禁用密码登录，避免把管理员锁在外面）
log "4/8 检查 SSH 安全加固条件..."
HAS_SSH_KEY="0"
for keyfile in /root/.ssh/authorized_keys /home/*/.ssh/authorized_keys; do
  if [[ -f "${keyfile}" && -s "${keyfile}" ]]; then
    HAS_SSH_KEY="1"
    break
  fi
done

if [[ "${SKIP_SSH_HARDENING}" == "1" ]]; then
  warn "已按参数 --skip-ssh-hardening 跳过 SSH 配置修改。"
elif [[ "${HAS_SSH_KEY}" == "1" ]]; then
  cat > /etc/ssh/sshd_config.d/99-agora-hardening.conf <<'EOF'
PermitRootLogin prohibit-password
PasswordAuthentication no
KbdInteractiveAuthentication no
PubkeyAuthentication yes
MaxAuthTries 4
X11Forwarding no
EOF
  if sshd -t 2>/dev/null; then
    systemctl reload ssh 2>/dev/null || systemctl reload sshd 2>/dev/null || true
    log "已启用 SSH 密钥登录并关闭口令爆破入口。"
  else
    rm -f /etc/ssh/sshd_config.d/99-agora-hardening.conf
    warn "sshd 配置检测未通过，已回退 SSH 加固文件。"
  fi
else
  warn "未检测到 authorized_keys，为防止失联暂未关闭 SSH 密码登录！请尽快绑定 SSH 密钥后重新运行本脚本。"
fi

# 5. 创建最小权限系统账号与目录
log "5/8 创建最小权限运行账号 agora 及目录结构..."
if ! id -u agora >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin agora
fi
install -d -m 0755 -o root -g root /opt/agora
install -d -m 0750 -o root -g agora /etc/agora
install -d -m 0750 -o root -g agora /var/backups/agora

# 6. 初始化最小权限 PostgreSQL 角色与数据库（仅监听 127.0.0.1 + Unix Socket）
log "6/8 初始化 PostgreSQL 数据库 agora（最小权限角色 + pg_trgm 扩展）..."
PG_CONF="$(su - postgres -c "psql -tAc 'SHOW config_file;'")"
if [[ -f "${PG_CONF}" ]]; then
  sed -ri "s|^#?listen_addresses\s*=.*|listen_addresses = 'localhost'|" "${PG_CONF}"
  systemctl reload postgresql
fi

su - postgres -c "psql -v ON_ERROR_STOP=1" <<'SQL'
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'agora') THEN
    CREATE ROLE agora LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT;
  END IF;
END
$$;
SQL

if ! su - postgres -c "psql -tAc \"SELECT 1 FROM pg_database WHERE datname='agora'\"" | grep -q 1; then
  su - postgres -c "createdb -O agora agora"
fi
su - postgres -c "psql -d agora -v ON_ERROR_STOP=1 -c 'CREATE EXTENSION IF NOT EXISTS pg_trgm;'"

# 7. 生成/更新 /etc/agora/.env（自动生成 32 字节 AES-256-GCM 密钥与备份口令）
log "7/8 写入 /etc/agora/.env 并配置数据加密密钥 AGORA_DATA_KEY..."
ENV_FILE="/etc/agora/.env"
BACKUP_KEY_FILE="/etc/agora/backup.passphrase"

EXISTING_DATA_KEY=""
if [[ -f "${ENV_FILE}" ]]; then
  EXISTING_DATA_KEY="$(grep -E '^AGORA_DATA_KEY=' "${ENV_FILE}" | head -n1 | cut -d'=' -f2- | tr -d "'\"")"
fi
GENERATED_NEW_KEY="0"
if [[ -z "${EXISTING_DATA_KEY}" ]]; then
  EXISTING_DATA_KEY="$(openssl rand -hex 32)"
  GENERATED_NEW_KEY="1"
fi

if [[ ! -f "${BACKUP_KEY_FILE}" ]]; then
  openssl rand -base64 36 > "${BACKUP_KEY_FILE}"
  chown root:root "${BACKUP_KEY_FILE}"
  chmod 0600 "${BACKUP_KEY_FILE}"
fi

if [[ "${MODE}" == "production" ]]; then
  AGORA_ENV_VAL="production"
  PUBLIC_URL_VAL="https://${DOMAIN}"
else
  AGORA_ENV_VAL="local"
  PUBLIC_URL_VAL=""
fi

cat > "${ENV_FILE}" <<EOF
# Agora 生产/预发布环境配置（权限 0640，属主 root:agora）
# 请勿泄露 AGORA_DATA_KEY，也切勿丢失该密钥，否则无法解密库内加密内容！

AGORA_ENV=${AGORA_ENV_VAL}
AGORA_ADDR=127.0.0.1:8080
AGORA_PUBLIC_URL=${PUBLIC_URL_VAL}
AGORA_REGISTRATION=${REGISTRATION_MODE}
AGORA_LOG_FORMAT=json
AGORA_LOG_LEVEL=info

# 使用本机 Unix Domain Socket + peer 认证，无需在网络中传输数据库密码
DATABASE_URL='postgres:///agora?host=/var/run/postgresql&user=agora'

# 应用层全量 AES-256-GCM 数据加密主密钥（32 字节 64 位十六进制）
AGORA_DATA_KEY='${EXISTING_DATA_KEY}'

# 如需开启邮箱验证码（注册/绑定/找回密码），取消注释并填写 SMTP 信息：
# AGORA_SMTP_HOST='smtp.qq.com'
# AGORA_SMTP_PORT='465'
# AGORA_SMTP_USER='your-mail@qq.com'
# AGORA_SMTP_PASS='your-smtp-auth-code'
# AGORA_SMTP_FROM='Agora <your-mail@qq.com>'
# AGORA_SMTP_TLS='tls'
# AGORA_REQUIRE_EMAIL_VERIFY='false'
EOF
chown root:agora "${ENV_FILE}"
chmod 0640 "${ENV_FILE}"

# 安装二进制（如已通过 --bin 传入）
if [[ -n "${BIN_SRC}" ]]; then
  if [[ ! -f "${BIN_SRC}" ]]; then
    echo "指定的二进制文件不存在: ${BIN_SRC}" >&2
    exit 1
  fi
  install -m 0755 -o root -g root "${BIN_SRC}" /opt/agora/agora
fi

# 安装 systemd 服务
cat > /etc/systemd/system/agora.service <<'EOF'
[Unit]
Description=Agora Forum Web Service
After=network.target postgresql.service
Wants=postgresql.service

[Service]
Type=simple
User=agora
Group=agora
WorkingDirectory=/etc/agora
EnvironmentFile=/etc/agora/.env
ExecStart=/opt/agora/agora
Restart=on-failure
RestartSec=5
TimeoutStopSec=20
LimitNOFILE=65536
StandardOutput=journal
StandardError=journal
SyslogIdentifier=agora

# Systemd 进程沙箱加固
NoNewPrivileges=yes
PrivateTmp=yes
ProtectSystem=strict
ProtectHome=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
LockPersonality=yes
UMask=0077

[Install]
WantedBy=multi-user.target
EOF

# 安装每日加密备份脚本与 systemd timer（03:30 自动执行，保留 14 天）
cat > /usr/local/sbin/agora-backup-encrypted.sh <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

BACKUP_DIR="/var/backups/agora"
PASS_FILE="/etc/agora/backup.passphrase"
STAMP="$(date +%Y%m%d-%H%M%S)"
OUT="${BACKUP_DIR}/agora-${STAMP}.dump.gz.enc"

mkdir -p "${BACKUP_DIR}"
umask 0077
su - postgres -c "pg_dump --format=custom agora" \
  | gzip -9 \
  | openssl enc -aes-256-cbc -pbkdf2 -iter 200000 -salt -pass "file:${PASS_FILE}" -out "${OUT}"

chmod 0600 "${OUT}"
find "${BACKUP_DIR}" -type f -name 'agora-*.dump.gz.enc' -mtime +14 -delete
echo "Encrypted backup created: ${OUT}"
EOF
chmod 0750 /usr/local/sbin/agora-backup-encrypted.sh

cat > /etc/systemd/system/agora-backup.service <<'EOF'
[Unit]
Description=Agora Daily Encrypted PostgreSQL Backup
After=postgresql.service

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/agora-backup-encrypted.sh
EOF

cat > /etc/systemd/system/agora-backup.timer <<'EOF'
[Unit]
Description=Run Agora Daily Encrypted Backup at 03:30

[Timer]
OnCalendar=*-*-* 03:30:00
Persistent=true

[Install]
WantedBy=timers.target
EOF

systemctl daemon-reload
systemctl enable --now agora-backup.timer

# 8. 配置 Caddyfile（仅 production 模式）
if [[ "${MODE}" == "production" ]]; then
  log "8/8 配置 Caddy 反向代理与自动 HTTPS（域名：${DOMAIN}）..."
  install -d -m 0750 -o caddy -g caddy /var/log/caddy 2>/dev/null || mkdir -p /var/log/caddy
  cat > /etc/caddy/Caddyfile <<EOF
${DOMAIN} {
	encode zstd gzip

	request_body {
		max_size 512KB
	}

	reverse_proxy 127.0.0.1:8080 {
		header_up Host {host}
		header_up X-Forwarded-Proto {scheme}
		header_up X-Forwarded-For {remote_host}

		transport http {
			dial_timeout 5s
			response_header_timeout 25s
		}
	}

	log {
		output file /var/log/caddy/agora.log {
			roll_size 50MiB
			roll_keep 10
			roll_keep_for 336h
		}
		format json
	}
}
EOF
  caddy validate --config /etc/caddy/Caddyfile
  systemctl enable --now caddy
  systemctl reload caddy
else
  log "8/8 pre-icp 模式已就绪，可通过 SSH 端口转发安全访问：ssh -L 8080:127.0.0.1:8080 root@你的公网IP"
fi

# 如二进制已就位，执行迁移并尝试启动
if [[ -x /opt/agora/agora ]]; then
  log "正在执行数据库迁移..."
  sudo -u agora bash -c 'set -a; source /etc/agora/.env; set +a; /opt/agora/agora -migrate-only'
  if [[ "${MODE}" == "production" ]]; then
    warn "生产模式首次上线前，请先执行管理员初始化命令，再启动服务："
    echo "  printf '%s\n' '你的强密码' | sudo -u agora bash -c 'set -a; source /etc/agora/.env; set +a; /opt/agora/agora -init-admin AdminName -admin-email admin@example.com'"
    echo "  sudo systemctl enable --now agora"
  else
    systemctl enable --now agora
    log "Agora 服务已启动（监听 127.0.0.1:8080）。"
  fi
else
  warn "尚未检测到 /opt/agora/agora 二进制文件，上传后请运行 upgrade.sh --bin /tmp/agora-linux-amd64"
fi

echo ""
echo "=================================================================="
echo "  Agora 腾讯云节点初始化完成（模式：${MODE}）"
echo "=================================================================="
if [[ "${GENERATED_NEW_KEY}" == "1" ]]; then
  echo "  [重要] 已生成全新数据库加密主密钥 AGORA_DATA_KEY（位于 /etc/agora/.env）"
  echo "  [重要] 请立即离线备份 /etc/agora/.env 与 /etc/agora/backup.passphrase！"
  echo "         丢失 AGORA_DATA_KEY 将导致库内加密数据永久无法解密！"
fi
echo "  常用运维命令："
echo "    查看状态：sudo systemctl status agora"
echo "    查看日志：sudo journalctl -u agora -f"
echo "    健康检查：curl -s http://127.0.0.1:8080/healthz"
echo "    手动备份：sudo /usr/local/sbin/agora-backup-encrypted.sh"
echo "=================================================================="
