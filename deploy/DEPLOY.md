# Agora 单机 Linux 公网部署与回滚手册

本手册面向单台 Linux 主机（Debian/Ubuntu）部署：Caddy 负责公网 HTTPS 与证书自动续期，Go 服务仅监听 `127.0.0.1:8080`，PostgreSQL 仅监听本机或 Unix Socket。

## 1. 主机与防火墙基线
- 仅对公网开放 TCP `80`（ACME/HTTP 跳转）与 `443`（HTTPS），拒绝外部访问 `8080` 与 `5432`。
- 创建系统专用运行账号：
  ```bash
  sudo useradd --system --home-dir /opt/agora --shell /usr/sbin/nologin agora
  sudo mkdir -p /opt/agora/deploy /etc/agora
  sudo install -d -m 0700 -o agora -g agora /var/backups/agora
  sudo chown root:agora /etc/agora
  sudo chmod 0750 /etc/agora
  ```

## 2. 初始化 PostgreSQL 独立生产库
禁止复用来历不明或含演示数据的数据库（程序内置 `forum_installation` 环境锁，会拒绝接管已有旧账号的未标记库）。

```bash
sudo -u postgres createuser --no-superuser --no-createdb --no-createrole agora
sudo -u postgres createdb --owner=agora agora
# 可选但强烈推荐：由管理员预装 pg_trgm 扩展，加速中文/子串模糊召回
sudo -u postgres psql -d agora -c "CREATE EXTENSION IF NOT EXISTS pg_trgm;"
```

## 3. 安装程序、配置与首个管理员
1. 解压与主机架构匹配的 Linux 发布包，在解压目录中安装程序和备份脚本。
   ```bash
   sudo install -m 0755 agora /opt/agora/agora
   sudo install -m 0755 deploy/backup-postgres.sh deploy/restore-postgres.sh /opt/agora/deploy/
   ```
2. 复制 `deploy/agora.env.example` 到 `/etc/agora/.env`，修改 `AGORA_PUBLIC_URL=https://你的域名` 与 `DATABASE_URL`，收紧权限：
   ```bash
   sudo chown root:agora /etc/agora/.env
   sudo chmod 0640 /etc/agora/.env
   ```
3. 在 `/etc/agora` 下运行程序，让它从当前目录读取 `.env`。管理员密码至少 15 字符，经标准输入传入。
   ```bash
   sudo -u agora sh -c 'cd /etc/agora && exec /opt/agora/agora -migrate-only'
   read -r -s -p "Admin password (min 15 chars): " ADMIN_PW; echo
   printf '%s\n' "$ADMIN_PW" | sudo -u agora sh -c 'cd /etc/agora && exec /opt/agora/agora -init-admin owner -admin-email owner@example.com'
   unset ADMIN_PW
   ```

## 4. 启动 systemd 服务与 Caddy HTTPS
```bash
sudo cp deploy/agora.service /etc/systemd/system/agora.service
sudo systemctl daemon-reload
sudo systemctl enable --now agora
sudo systemctl status agora
sudo journalctl -u agora -n 30 --no-pager
```

安装 Caddy 后，将 `deploy/Caddyfile` 中的 `forum.example.com` 替换为你的域名并部署到 `/etc/caddy/Caddyfile`。为默认的 `caddy` 服务账号准备日志目录，校验并重载。
```bash
sudo install -d -m 0750 -o caddy -g caddy /var/log/caddy
sudo -u caddy caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy
```

## 5. 上线验收清单
- `curl -i https://你的域名/healthz` 返回 `200 {"status":"ok"}` 且包含 `Strict-Transport-Security`、`Content-Security-Policy`（无 `unsafe-inline`）和 `X-Request-Id`。
- `GET /register` 在 `AGORA_REGISTRATION=closed` 时返回 `403`；`GET /playground` 和 `GET /api/v1/plugins` 对访客和普通成员返回 `403`，仅管理员可访问。
- 直接绕过 Caddy 访问 `http://127.0.0.1:8080/` 被 `403` 拒绝（防止未走代理的伪造请求）。
- 使用管理员账号登录、发帖、置顶/锁定、测试搜索与退出登录，确认浏览器 `Set-Cookie` 包含 `Secure; HttpOnly; SameSite=Lax`。
- 确认准备开放注册时，将 `/etc/agora/.env` 中 `AGORA_REGISTRATION=open` 后执行 `sudo systemctl restart agora`。

## 6. 定时备份、恢复演练与版本回滚
- **每日定时备份**。使用 `sudo -u agora crontab -e` 添加以下任务。示例使用本机 Unix Socket 和默认的 `agora` 数据库。
  ```cron
  15 3 * * * /opt/agora/deploy/backup-postgres.sh >> /var/backups/agora/backup.log 2>&1
  ```
- **独立库恢复演练**（不影响线上）：
  ```bash
  sudo -u postgres createdb --owner=agora agora_restore_test
  sudo -u agora /opt/agora/deploy/restore-postgres.sh /var/backups/agora/agora-YYYYMMDDTHHMMSSZ.dump agora_restore_test
  sudo -u postgres psql -d agora_restore_test -c 'SELECT count(*) FROM posts;'
  # 确认恢复结果符合预期后，再单独执行以下清理命令。
  # sudo -u postgres dropdb agora_restore_test
  ```
- **版本回滚**：
  1. 保留旧版二进制为 `/opt/agora/agora.prev`；
  2. `sudo systemctl stop agora`；
  3. 切回二进制，若涉及 schema 变更则用升级前备份执行 `restore-postgres.sh <dump> agora --confirm-live`；
  4. `sudo systemctl start agora` 并复查 `/healthz` 与日志。
