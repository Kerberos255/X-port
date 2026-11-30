# X-port

<p align="center"><strong>面向个人 Linux VPS 的轻量级 Xray 管理面板</strong></p>
<p align="center"><strong>简体中文</strong> · <a href="README.en.md">English</a></p>

<p align="center">
  <a href="https://github.com/Kerberos255/X-port/releases/latest"><img src="https://img.shields.io/github/v/release/Kerberos255/X-port?label=Release" alt="最新版本"></a>
  <a href="https://github.com/Kerberos255/X-port/actions/workflows/ci.yml"><img src="https://github.com/Kerberos255/X-port/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/Kerberos255/X-port/actions/workflows/security.yml"><img src="https://github.com/Kerberos255/X-port/actions/workflows/security.yml/badge.svg" alt="Security"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="AGPL-3.0"></a>
</p>

<p align="center"><img src="docs/images/overview.webp" alt="X-port 概览 · 深色模式" width="100%"></p>

> **一个账号 = 一个 Xray inbound = 一个独立端口 = 一组凭据。**
> 面板内置 Web 界面，服务器无需安装 Go 或 Node.js。

## 主要功能

- **概览**：CPU、内存、磁盘、流量、服务健康、IPv4 / IPv6 信息。
- **账号**：新增、编辑、克隆、启停、删除、流量配额、到期限制、月度重置、分享链接、二维码和批量导出。
- **协议与传输**：VLESS、VMess、Trojan、Shadowsocks、SOCKS、HTTP；RAW、XHTTP、gRPC、WebSocket、HTTPUpgrade 等适用传输。支持 REALITY + Vision，提供可自定义的 Target / Server Names 模板。
- **防火墙**：检查 firewalld / UFW、监听端口及账号关联；受保护地管理简单规则。经确认后，可编辑或删除符合安全条件的闲置外部 firewalld 放行规则；危险修改使用 **120 秒独立恢复机制**。SSH、面板、活跃端口和复杂规则受到保护，底层 nftables 只读。
- **Xray**：服务状态、日志、核心与 GeoData 更新，变更校验和失败回滚。
- **系统**：面板设置、压缩备份、导入/下载、事务式恢复，以及校验和与重启看门狗保护的面板升级。

账号页可切换本月和累计流量。限额账号重置配额，不清统计；不限额账号重置本月显示值，不清累计或月度明细。月度明细按服务器时区保留本月和前 11 个自然月。到期只合并进累计上传和下载，不影响配额；备份包含保留下来的明细和累计。已有旧明细首次清理前会生成一份专用备份。含归档累计的新备份不能用旧版面板恢复。汇总只统计当前 X-port 账号，不代表整机用量。

## 界面预览

| 账号管理 · 深色 | REALITY 高级配置 · 深色 |
|:---:|:---:|
| <img src="docs/images/accounts.webp" alt="账号管理" width="100%"> | <img src="docs/images/reality.webp" alt="REALITY 高级配置" width="100%"> |

| 防火墙 · 浅色 | 系统设置与备份 · 浅色 |
|:---:|:---:|
| <img src="docs/images/firewall.webp" alt="防火墙规则" width="100%"> | <img src="docs/images/system.webp" alt="系统设置与备份 · 浅色模式" width="100%"> |

<p align="center"><img src="docs/images/xray.webp" alt="Xray 管理" width="100%"></p>

支持深色和浅色主题。桌面端使用侧栏导航，手机端使用底部导航。

## 安装

支持使用 systemd 的 Linux（amd64 / arm64）。在交互终端运行以下命令，安装最新稳定版：

```bash
curl -fsSL https://raw.githubusercontent.com/Kerberos255/X-port/main/install.sh | sudo bash
```

安装器校验下载文件的 SHA-256，并引导设置管理员密码。全新安装默认仅监听 `127.0.0.1:8080`；如需远程管理，应先设置安全的 HTTPS 入口。

无终端的自动化安装须通过安全方式为 root 安装进程注入 `XPORT_ADMIN_PASSWORD`（至少 12 个字符）；不要把真实密码写进命令行或脚本。

安装后，运行以下命令打开终端管理器：

```bash
sudo xport
```

已有部署请在管理菜单里选择「更新 X-port」，无需重跑安装脚本。

参阅 [终端管理器说明](docs/terminal-manager.md) 和 [最新 Release](https://github.com/Kerberos255/X-port/releases/latest)。

## 配置第一个账号

以 **VLESS + RAW + REALITY（Vision）** 直连为例。第一次配置不需要手改 Xray JSON。

1. **在浏览器打开面板。** 已配置公网 HTTPS 入口，就直接打开该地址。全新安装默认只在服务器本机提供 `http://127.0.0.1:8080/`，不能从自己的电脑直接打开 `公网IP:8080`。

   如果没有 HTTPS 入口、面板仍使用默认监听，而你要从自己的电脑访问，先运行 `ssh -N -L 127.0.0.1:8080:127.0.0.1:8080 user@VPS_IP`。只替换末尾的 SSH 用户名和 VPS 地址，不用改面板监听。SSH 验证通过后没有输出是正常的；保持终端打开，再在自己的浏览器访问 `http://127.0.0.1:8080/`。

   打开面板后，用管理员账号（默认 `admin`）和安装时设置的密码登录。

2. **新增账号。** 在「账号 → 新增账号」填名称，保留建议端口和自动生成的 UUID。选择协议 **VLESS**、传输 **RAW**、传输安全 **REALITY**、Flow **`xtls-rprx-vision`**。展开「高级 → REALITY」，在「伪装目标模板」里选一个 VPS 能访问的目标，面板会填好 Target 和 Server Names，无需自备域名。`Private Key` 和 `Short IDs` 留空，创建时由面板生成。点「创建并应用」。

   <img src="docs/images/first-account-create.webp" width="560" alt="新增账号弹窗：VLESS、RAW、REALITY 和 Vision；高级区展开后可选伪装目标模板。">

3. **放行账号端口。** 在 VPS 防火墙及云平台安全组（如有）允许上一步的 **TCP 端口**。只放账号端口，不要为了连接而开放面板的 `8080`。
4. **导入并测试。** 点账号行的「分享」，把「服务器域名 / IP」填成客户端能连到的 **VPS 公网 IP 或域名**，不是 SSH 隧道的 `127.0.0.1`，也不是 REALITY 的 Target。点「刷新」更新链接，再点「复制链接」。导入支持 REALITY 的客户端（如 v2rayN），测试连通性。分享链接和二维码含账号凭据，请勿公开。

   <img src="docs/images/first-account-share.webp" width="560" alt="分享弹窗：服务器域名或 IP、二维码、复制链接和刷新按钮。">

   图中的 `192.0.2.10` 是示例地址，实际配置时请换成你的 VPS 地址。

## 使用前须知

- 新建账号**不会自动放行** VPS 防火墙或云平台安全组，需单独确认端口。
- 修改防火墙或管理端口前，保留 SSH / 控制台等备用管理入口；不同防火墙管理器不能保证跨进程原子变更。
- 流量采集依赖本机 Xray 的累计计数；其他监控应只读计数，不要清零。面板在受控变更前会尽量先结算；Xray 意外退出前尚未采到的流量无法补记。回退到仍会清零计数的旧版面板时，应在切换时重启 Xray，避免旧面板重复累计。
- 自定义部署使用 `xport serve --xray-api-port` 时，系统页只显示面板用来连接 Xray 的端口，不能修改已保存的偏好。启动面板不会单独重启 Xray 或改写已有配置；请确认运行中的 Xray 与该端口一致。面板之后重新生成配置或从网页恢复备份时，仍用启动参数指定的端口。
- 备份包含敏感账号配置与管理员密码哈希，应妥善保存。 新版可完整恢复账号配置；旧版生成的备份若缺少原始 Xray 账号配置，恢复会在写入前拒绝。请在原面板升级后重新导出，或保留原始数据库用于恢复。
- 适用于合法的个人学习和小型部署，不用于多租户或关键业务托管。软件依 [AGPL-3.0](LICENSE) **按原样**提供，不附带担保。

## 开发

从源码构建需要 Go 1.27.4 或更新版本。静态界面文件位于 `web/dist`。

```bash
go test ./...
go vet ./...
./scripts/build-linux.sh
```
