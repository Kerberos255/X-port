# X-port

<p align="center"><strong>A lightweight Xray control panel for personal Linux VPS use</strong></p>
<p align="center"><a href="README.md">简体中文</a> · <strong>English</strong></p>

<p align="center">
  <a href="https://github.com/Kerberos255/X-port/releases/latest"><img src="https://img.shields.io/github/v/release/Kerberos255/X-port?label=Release" alt="Latest release"></a>
  <a href="https://github.com/Kerberos255/X-port/actions/workflows/ci.yml"><img src="https://github.com/Kerberos255/X-port/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/Kerberos255/X-port/actions/workflows/security.yml"><img src="https://github.com/Kerberos255/X-port/actions/workflows/security.yml/badge.svg" alt="Security"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue.svg" alt="AGPL-3.0"></a>
</p>

<p align="center"><img src="docs/images/overview.webp" alt="X-port dashboard · dark mode" width="100%"></p>

> **One account = one Xray inbound = one dedicated port = one set of credentials.**
> The panel includes its web interface. You do not need Go or Node.js on the server.

## Features

- **Overview** — CPU, memory, disk, traffic, service health, IPv4 and IPv6.
- **Accounts** — create, edit, clone, enable/disable and delete, traffic quotas, expiration, monthly reset, QR/share links and bulk export.
- **Protocols and transports** — VLESS, VMess, Trojan, Shadowsocks, SOCKS, HTTP; compatible transports include RAW, XHTTP, gRPC, WebSocket and HTTPUpgrade. REALITY + Vision is supported, with editable Target / Server Names presets.
- **Firewall** — inspect firewalld/UFW, listening ports and account associations; guarded management of simple rules. Safe, idle external firewalld allowances can be edited or removed with explicit consent and a **120-second independent recovery timer**. SSH, panel, active ports and complex rules are protected. Raw nftables is read-only.
- **Xray** — service status, logs, core and GeoData updates, config validation and rollback.
- **System** — panel settings, compressed backups, import/download, transactional restore and verified self-update with a restart watchdog.

The Accounts page switches between monthly and lifetime totals. Limited accounts reset quota usage; unlimited accounts reset the current month’s displayed traffic without clearing lifetime totals or monthly history. Monthly detail keeps the current month and the previous 11 calendar months in the server time zone. Older detail is folded into lifetime upload and download totals without changing quotas. Backups include retained detail and totals; the first cleanup of existing history saves a separate checkpoint. Backups with archived directional totals require a panel that supports them. Totals cover current X-port accounts, not the entire server.

## Interface previews

| Accounts · dark | REALITY advanced options · dark |
|:---:|:---:|
| <img src="docs/images/accounts.webp" alt="Account management" width="100%"> | <img src="docs/images/reality.webp" alt="REALITY settings" width="100%"> |

| Firewall · light | System settings and backups · light |
|:---:|:---:|
| <img src="docs/images/firewall.webp" alt="Firewall rules" width="100%"> | <img src="docs/images/system.webp" alt="System backups · light mode" width="100%"> |

<p align="center"><img src="docs/images/xray.webp" alt="Xray management" width="100%"></p>

Light and dark themes are available on desktop and mobile. Navigation uses a desktop sidebar and a mobile bottom bar.

## Install

X-port supports Linux with systemd on amd64 and arm64. Run the following command in an interactive terminal to install the latest stable release:

```bash
curl -fsSL https://raw.githubusercontent.com/Kerberos255/X-port/main/install.sh | sudo bash
```

The installer verifies SHA-256 checksums and prompts for an administrator password. A fresh panel binds to `127.0.0.1:8080` by default; configure a secure HTTPS entry point for remote administration.

For unattended installs without a terminal, inject `XPORT_ADMIN_PASSWORD` (at least 12 characters) securely into the root installer process; do not put the actual password in shell commands or scripts.

Open the terminal manager:

```bash
sudo xport
```

To upgrade an existing installation, select the X-port update option in the menu instead of rerunning the installer.

See [terminal manager documentation](docs/terminal-manager.md) and the [latest release](https://github.com/Kerberos255/X-port/releases/latest).

## Set up your first account

This example uses a direct **VLESS + RAW + REALITY (Vision)** connection. You do not need to edit Xray JSON.

1. **Open the panel in your browser.** If you've set up a public HTTPS URL for the panel, open it directly. A fresh install serves `http://127.0.0.1:8080/` on the server itself, so `PUBLIC_IP:8080` won't work from your computer.

   If you haven't set up HTTPS and the panel still uses the default listen address, run `ssh -N -L 127.0.0.1:8080:127.0.0.1:8080 user@VPS_IP` on your computer. Replace only the SSH username and VPS address at the end. Leave the panel's listen address unchanged. No output after SSH authentication is normal. Keep the terminal open and visit `http://127.0.0.1:8080/` in your browser.

   Once the panel opens, sign in with the admin username (default: `admin`) and the password you set during installation.

2. **Create an account.** In **Accounts → New account** (账号 → 新增账号), enter a name and keep the suggested port and generated UUID. Select **VLESS**, **RAW**, **REALITY**, and Flow **`xtls-rprx-vision`**. Under **Advanced → REALITY** (高级 → REALITY), choose a reachable **target preset** (伪装目标模板). It fills in Target and Server Names; you don't need your own domain. Leave **Private Key** and **Short IDs** blank to generate them on creation. Select **Create and apply** (创建并应用).

   <img src="docs/images/first-account-create.webp" width="560" alt="New account dialog with VLESS, RAW, REALITY and Vision selected, and the target preset under Advanced. The panel UI is in Chinese.">

3. **Allow the account port.** Allow inbound **TCP** on the account's port in the VPS firewall and, if applicable, the cloud security group. Do not expose the panel port `8080` for client access.
4. **Import and test.** Open **Share** (分享) on the account row and in **Server hostname / IP** (服务器域名 / IP), enter the **public VPS IP or hostname reachable by the client**, not the SSH tunnel's `127.0.0.1` or the REALITY Target. Select **Refresh** (刷新) to update the link, then **Copy link** (复制链接). Import it into a client that supports REALITY (such as v2rayN) and test connectivity. Keep the link and QR code private: they contain account credentials.

   <img src="docs/images/first-account-share.webp" width="560" alt="Share dialog showing the server hostname or IP, QR code, Copy link and Refresh buttons. The panel UI is in Chinese.">

   The screenshot uses `192.0.2.10` as an example. Replace it with the address of your VPS.

## Important notes

- Creating an account does **not** automatically open VPS firewall or cloud security-group ports.
- Keep SSH/console recovery access before changing management or firewall rules. Different firewall managers cannot provide atomic cross-process changes.
- Traffic collection reads cumulative local Xray counters. Other monitors must not reset them. The panel attempts a final collection before managed changes. Traffic not yet sampled when Xray unexpectedly exits cannot be recovered. If rolling back to an older panel that resets counters on read, restart Xray at the version switch to avoid double-counting.
- With `xport serve --xray-api-port`, the settings page shows the port the panel uses to connect to Xray and leaves the saved preference unchanged. Starting the panel alone does not restart Xray or rewrite its existing configuration; make sure the running Xray uses the same port. Subsequent panel config regeneration and web restores use the override.
- Backups contain sensitive account data and administrator password hashes; handle them securely. If an older archive lacks the raw Xray account configuration, X-port rejects it before restoring any data. Export a fresh archive after upgrading the original panel, or retain the original database for recovery.
- For lawful personal use and small deployments, not multi-tenant or mission-critical hosting. Provided **as is** under [AGPL-3.0](LICENSE) without warranty.

## Development

Building from source requires Go 1.27.4 or newer. The static web interface is in `web/dist`.

```bash
go test ./...
go vet ./...
./scripts/build-linux.sh
```
