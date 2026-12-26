# Agora 腾讯云中国大陆节点部署与运维手册

本目录提供一套针对 **腾讯云中国大陆节点（北京 / 上海 / 广州 / 成都）Ubuntu 24.04 LTS** 预配置好的生产部署套件，涵盖：

- 防火墙（UFW）+ Fail2Ban + SSH 加固 + Systemd 最小权限沙箱
- PostgreSQL 最小权限角色（仅本地 Unix Socket / `127.0.0.1`，绝不暴露 5432 端口）
- 应用层 **AES-256-GCM 全量数据库加密**（自动生成 32 字节 `AGORA_DATA_KEY`）
- 每日凌晨 03:30 自动执行 **AES-256-CBC 加密数据库备份**（保留 14 天）
- **两阶段平滑上线**：支持「域名备案前内测」与「备案完成后一键切 HTTPS 生产环境」

---

## 一、腾讯云服务器选购建议

| 项目 | 推荐配置 | 说明 |
| --- | --- | --- |
| 产品类型 | **轻量应用服务器（Lighthouse）** 或 **CVM** | 新客首选轻量 2核2G / 2核4G，性价比最高、自带大流量包 |
| 地域 | 广州 / 上海 / 北京 / 成都（离主要访客近） | 中国大陆节点访问延迟低（10~35ms） |
| 操作系统 | **Ubuntu 24.04 LTS** | 与 `bootstrap.sh` 100% 适配 |
| 登录方式 | **SSH 密钥对**（强烈推荐） | 购买时直接绑定公钥，杜绝弱口令爆破 |

> [!IMPORTANT]
> **中国大陆节点合规提醒**
> 1. 使用中国大陆公网节点对外开放 80/443 端口绑定域名时，需在腾讯云完成 **ICP 备案**，上线后 30 日内完成 **全国互联网安全管理服务平台（公安联网）备案**。
> 2. 备案审批期间（通常 7~20 天），可按下方 **阶段一（pre-icp 模式）** 部署并通过 SSH 隧道安全内测。

---

## 二、腾讯云控制台防火墙 / 安全组规则

在腾讯云控制台仅放行以下 **3 条入站规则**（其他端口全部拒绝）：

| 协议 / 端口 | 来源 | 用途 | 备注 |
| --- | --- | --- | --- |
| `TCP: 22` | `0.0.0.0/0`（更佳：仅限你常用 IP） | SSH 运维 | 绑定密钥后更安全 |
| `TCP: 80` | `0.0.0.0/0` | HTTP 跳转 & Let's Encrypt 证书校验 | 备案后必须放行 |
| `TCP: 443` | `0.0.0.0/0` | HTTPS 公网访问 | 备案后必须放行 |

> [!CAUTION]
> **严禁放行 `5432`（PostgreSQL）、`6379`（Redis）、`8080`（Agora 后端）到公网！**
> 任何扫段脚本在公网几分钟内就会扫描 5432 端口，保持后端与数据库仅监听 `127.0.0.1` 是最关键的安全防线。

---

## 三、在本地 Windows 编译并上传到腾讯云

在你的 Windows 电脑 PowerShell 中进入项目根目录，一条命令交叉编译出 Linux 64 位单文件二进制：

```powershell
$env:GOOS = "linux"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-s -w" -o .\bin\agora-linux-amd64 .
Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED
```

使用 `scp` 上传二进制和部署脚本到腾讯云服务器（将 `你的公网IP` 替换为实际 IP）：

```powershell
scp .\bin\agora-linux-amd64 root@你的公网IP:/tmp/agora-linux-amd64
scp .\deploy\tencent-cloud\bootstrap.sh .\deploy\tencent-cloud\upgrade.sh root@你的公网IP:/tmp/
```

---

## 四、阶段一：ICP 备案完成前（安全初始化与内测）

SSH 登录到腾讯云服务器后，执行：

```bash
sudo bash /tmp/bootstrap.sh --mode pre-icp --bin /tmp/agora-linux-amd64
```

脚本会自动完成：
1. 安装 PostgreSQL、`pg_trgm`、`ufw`、`fail2ban`、自动安全更新；
2. 创建最小权限 `agora` 系统用户与 `agora` 数据库；
3. 自动生成 64 位十六进制 **`AGORA_DATA_KEY`**（AES-256-GCM 数据库加密密钥）和备份加密口令，写入 `/etc/agora/.env`（权限 `0640`）；
4. 执行数据库迁移并启动 `agora.service`（仅监听本机 `127.0.0.1:8080`）。

在你的 Windows 电脑通过 SSH 隧道直接安全访问测试：

```powershell
ssh -L 8080:127.0.0.1:8080 root@你的公网IP
```

然后本地浏览器打开 `http://127.0.0.1:8080` 即可在公网不暴露 8080 的前提下完整体验！

---

## 五、阶段二：域名完成 ICP 备案后（一键切换 HTTPS 生产上线）

1. 在腾讯云 **DNSPod** 添加一条 `A` 记录：`forum.你的域名.com` -> `你的公网IP`。
2. 登录服务器，执行生产模式切换（会自动安装并配置 Caddy 自动签发 Let's Encrypt HTTPS 证书）：

```bash
sudo bash /tmp/bootstrap.sh --domain forum.你的域名.com --bin /tmp/agora-linux-amd64 --registration open
```

3. 初始化首位管理员账号（密码通过标准输入传入，不留命令行历史）：

```bash
printf '%s\n' '请换成16位以上强密码!' | sudo -u agora bash -c '
  set -a; source /etc/agora/.env; set +a
  /opt/agora/agora -init-admin 你的管理员用户名 -admin-email admin@你的域名.com
'
```

4. 启动服务并验证健康状态：

```bash
sudo systemctl enable --now agora
curl -s https://forum.你的域名.com/healthz
```

返回 `{"status":"ok"}` 即表示公网 HTTPS 生产环境正式上线成功！

---

## 六、日常安全升级与存量数据加密

### 1. 零停机风险升级（带自动备份与失败自动回滚）

本地重新编译并 `scp` 上传新版 `agora-linux-amd64` 到 `/tmp/` 后，在服务器执行：

```bash
sudo bash /tmp/upgrade.sh --bin /tmp/agora-linux-amd64
```

如果迁移或 `/healthz` 探活失败，脚本会自动回滚到旧版二进制并重启服务。

### 2. 存量明文数据库一键加密

如果你是从旧版明文数据库导入的数据，配置好 `AGORA_DATA_KEY` 后执行一次幂等加密命令：

```bash
sudo -u agora bash -c 'set -a; source /etc/agora/.env; set +a; /opt/agora/agora -encrypt-existing'
```

---

## 七、加密密钥保管与备份恢复演练

> [!CAUTION]
> 请务必将以下两份凭据离线保存在安全位置（如密码管理器 / 离线加密 U 盘）：
> 1. `/etc/agora/.env` 中的 **`AGORA_DATA_KEY`**（丢失则无法解密数据库内容）
> 2. `/etc/agora/backup.passphrase`（每日备份文件的解密口令）

### 手动触发一次加密备份

```bash
sudo /usr/local/sbin/agora-backup-encrypted.sh
ls -lh /var/backups/agora/
```

### 从加密备份恢复（演练/灾备）

```bash
# 1. 停止应用
sudo systemctl stop agora

# 2. 解密并恢复到指定库（建议先恢复到临时库验证）
openssl enc -d -aes-256-cbc -pbkdf2 -iter 200000 \
  -pass file:/etc/agora/backup.passphrase \
  -in /var/backups/agora/agora-YYYYMMDD-HHMMSS.dump.gz.enc \
  | gunzip \
  | sudo -u postgres pg_restore --clean --if-exists --dbname=agora

# 3. 启动应用
sudo systemctl start agora
```
