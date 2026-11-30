# X-port terminal manager

After X-port is installed, run:

```bash
sudo xport
```

with no arguments to open the interactive management menu.

Use the terminal menu to manage services, change administrator credentials, and run maintenance commands.

## Menu

```text
  1. 查看状态 / 面板地址
  2. 面板设置
  3. 修改管理员账号 / 密码

  4. 启动 X-port
  5. 停止 X-port
  6. 重启 X-port
  7. 重启 Xray
  8. 查看日志

  9. 更新 X-port
 10. 更新 Xray
 11. 更新 GeoData

 12. 备份与恢复
 13. x-ui / 3x-ui 迁移
 14. 开机自启设置
 15. 防火墙管理（终端命令）
 16. 修复 systemd 安装
 17. 卸载 X-port

  0. 退出
```

The low-level commands (`serve`, `init`, `migrate`, `render`, `xray-check`, `xray-update`, `version`) remain available for scripts and automation.

Useful direct management commands include:

```bash
xport status
sudo xport start
sudo xport stop
sudo xport restart
sudo xport restart-xray
xport logs xport
xport logs xray
xport logs xray --follow
xport autostart status
sudo xport autostart on
sudo xport autostart off
sudo xport settings
sudo xport admin
sudo xport update
sudo xport update-xray
sudo xport update-geodata
sudo xport backup
sudo xport firewall
sudo xport repair
sudo xport uninstall
```

Changing administrator credentials with `sudo xport admin` signs out existing panel sessions without restarting X-port or Xray.

## Firewall policy

The terminal menu remains available. The authenticated WebUI also supports guarded simple port rules for active firewalld/UFW backends, plus editable note and purpose metadata in SQLite. The WebUI keeps custom nftables/iptables rules read-only; never infer external reachability solely from one manager's rule list.

Firewall inspection and mutations are isolated in transient systemd jobs launched by X-port's validated CLI helpers. Therefore, after upgrading to a helper-enabled binary through the WebUI, legacy service-unit socket/filesystem restrictions do not require an automatic systemd rewrite. Custom panel and Xray units stay untouched. The WebUI fails closed if a helper cannot run, and independently scheduled rollback re-opens a deleted rule after 120 seconds unless the authenticated WebUI confirms connectivity. CLI `sudo xport repair` remains an explicitly requested administrative operation, never part of self-update.

- `ufw`: view rules, allow a TCP/UDP/both port, remove an allow rule.
- active `firewalld`: view rules, add/remove runtime and permanent TCP/UDP/both ports.
- custom `nftables` / `iptables`: read-only rule display. X-port does not guess how a custom ruleset should be modified.

This keeps the common personal-server cases convenient without rewriting an administrator's custom firewall policy.

## Backup restore

The terminal restore path creates a pre-restore backup, validates the target panel settings, applies the target Xray configuration, replaces the database snapshot and restarts the panel. If the database update or panel restart fails, the previous snapshot/Xray configuration is restored.

## Migration

`scripts/install.sh` installs the guarded migration helper under `/usr/local/lib/xport/`.

The x-ui / 3x-ui migration option supports a dry run, creates a backup before applying changes, and can roll back a failed migration.

## First installation

The [release installer](../README.en.md#install) is the easiest way to install X-port and does not require Go. To install from a local source checkout instead:

```bash
./scripts/build-linux.sh
sudo ./scripts/install.sh
```

After installation, use `sudo xport` for routine administration.
