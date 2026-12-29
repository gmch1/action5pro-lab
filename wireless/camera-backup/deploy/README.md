# 安装、升级与恢复

已有 root USB ADB 或免交互 root SSH 的 AC204 可以使用同一套安装包。**先读[首次安装前检查](FIRST_INSTALL.md)和[固件兼容性](../../device-evidence/COMPATIBILITY.md)。** 本工具管理用户空间扩展，不刷写原厂固件，不提供解锁程序。已安装 Action Control 时请勿叠装，[两者共享 GUI 入口与启动脚本](ACTION_CONTROL_REVIEW.md#两个项目能否共存)。

接电、电量至少 40%，结束备份、配对与网络切换，退出菜单和回放，保持视频待机。安装过程中不要操作快门、切换 USB 模式或升级厂商固件。更新前另存重要配置，保留独立维护通道。摄像机的实体快门与安装器没有原子互斥，不能排除最后一次状态检查后的抢占。

## 使用离线安装包

需要 Python 3.10+。先解压，在解压后的 `Action5Pro-Lab` 目录选择一种连接。USB 需要 Android Platform Tools，SSH 需要已核验主机密钥、已授权公钥和传统 SCP。详见 [USB 与 Windows 命令](USB.md)。

| 目的 | USB · macOS / Linux | SSH · 使用当前终端的 CAMERA_IP |
| --- | --- | --- |
| 只读检查 | `sh install.sh --doctor` | `python3 -I -B push.py --camera "root@$CAMERA_IP" --doctor` |
| 预览安装影响 | `sh install.sh --plan --boot` | `python3 -I -B push.py --camera "root@$CAMERA_IP" --plan --boot` |
| 安装或更新并启用开机加载 | `sh install.sh --boot` | `python3 -I -B push.py --camera "root@$CAMERA_IP" --boot` |
| 核对部署结果 | `sh install.sh --check --boot` | `python3 -I -B push.py --camera "root@$CAMERA_IP" --check --boot` |

机身限时 SSH 使用 `--port 2222`。默认端口为 22。**省略启动选项时，首次安装不自启，升级沿用现有策略。** 需要明确关闭自启时使用 `--no-boot`。开机启动块位于 `/etc/init.post_boot.sh`，会启动独立管理器。单看 `systemctl is-enabled ac204-nas.service` 不能判断是否已启用开机加载。安装器不会自动开通 SSH。

## 构建与推送

从源码构建时，在开发机的 `wireless/` 目录执行。需要 Go 1.22 或兼容版本、nm、AArch64 Linux GCC 或 [Zig 环境](../../camera-gui/README.md#构建与测试)。仅在修改了网页后先执行 `(cd camera-web && npm ci && npm run build)`。

```sh
sh build-release.sh artifacts/Action5Pro-Lab.zip
```

省略输出路径只构建程序，指定全新目录名可生成解压版。当前构建关闭 Go 的 Git 自动标记并剥离插件调试路径。请使用一致的编译器版本和依赖。安装包仅含正式菜单、后台、部署工具、辅助脚本和许可等清单文件。校验和用于核对内容，不能证明发布者身份。未包含试验插件、设备配置、密钥或 SSH 服务器。不要用未经核实的第三方发布包。

从源码直接操作时，USB 使用 `sh camera-backup/deploy/install.sh --doctor`。SSH 示例假设当前终端已设置地址和端口。

```sh
python3 -I -B camera-backup/deploy/push.py --camera "root@${CAMERA_IP:?请设置相机地址}" --port "${CAMERA_PORT:-22}" --plan --boot
```

确认结果后去掉 `--plan` 执行。正式执行会重新检查现场条件。

## 只读检查

- `--doctor` 不需要本地构建产物。检查机型、关键文件指纹、第三方冲突、版本目录、后台实际可执行文件与套接字身份、GUI 映射和回调进度。已安装新版时还检查独立恢复目录和守护进程。没有未完成事务时，若恢复脚本与当前版本不一致，会报告 `recovery helper version mismatch`。
- `--plan` 比较本地发布包和设备。预计为 `unchanged` 时无需上传，`boot-only` 只改启动策略，`backend` 保留后屏，`full` 或 `first-install` 可能重启后屏。预览没有获得维护租约，不保证执行时仍然空闲。
- `--check` 要求安装版本、运行检查和显式请求的启动策略均符合预期。有问题返回非零。使用 `--json` 获取机器可读报告。旧版没有新协议，诊断会标明 `protocol: 0`，部分状态只能迁移后验证。

需要进一步检查时，在**相机 root shell** 执行以下只读命令。状态文件可能在重启后尚未建立。

```sh
systemctl is-active gui.service ac204-nas.service ac204-panel-guard.service
readlink /data/ac204-nas/current
readlink /data/ac204-nas/installer
grep -F 'AC204 NAS managed boot' /etc/init.post_boot.sh
cat /run/ac204-nas-ui/guard.json
cat /run/ac204-nas-ui/status.json
```

正式版正常运行时，三个服务通常均为 active。对照状态文件中的 PID 和当前 GUI 的 MainPID。预览时 `menu_attached=0` 正常。息屏时不以静态画面判断崩溃。最终还要在机身验证下拉第二屏、无线麦克风下方的设置项和返回预览。

## 按症状恢复

以下选项可加在安装包的 `sh install.sh` 或 `python3 -I -B push.py --camera "root@$CAMERA_IP"` 后。每次只选一项。它们使用已安装的独立恢复入口。**旧版没有 installer 目录时**，沿用该版本的管理脚本，在空闲时通过完整升级迁移。

| 情况 | 操作 |
| --- | --- |
| 安装中拔线，终端断开 | 相机上的 systemd 任务可继续。重新连接后先 `--doctor`，不要立即重装 |
| 安装任务已退出，仍有未完成事务 | `--recover` 根据提交点补完或回退。未完成的卸载只能继续卸载 |
| 后台正常，菜单消失 | 退出拍摄和回放，回到视频待机后 `--repair`。当前版本不会仅凭运行中 PID 变化反复重启后屏 |
| 恢复脚本与当前版本不同 | 空闲时运行 `--repair` 并复查。旧安装器可能无法修复该差异。若两份文件均通过校验，`--plan` 允许升级到不同版本，确认升级后恢复脚本随版本切换。文件缺失或校验失败时保留现场 |
| 仍加载菜单但心跳异常 | 检查是否息屏、拍摄或回放。状态不明时不会强制重载。保留独立维护通道，按[恢复说明](RECOVERY.md#4-监测与重试)检查 |
| 已安装的服务处于停止状态 | 确认无冲突和遗留事务后执行 `--repair`。若先恢复到原厂，确认状态后再重新挂接 |
| 新版本有问题 | 核对上一版存在并备份配置，使用 `--rollback` 切换项目版本。遇到未知文件或服务改动时保留现场 |
| Wi-Fi 或 SSH 中断 | 重新加入可信网络，确认 DHCP 地址。机身 2222 与独立维护 22 分别管理。详见 [Wi-Fi 与 SSH](../../camera-gui/WIFI.md) |

### 临时停用菜单

确认相机空闲后，在相机 root shell 创建 `/data/ac204-nas/disable-ui` 标记。守护服务检测到后禁止新挂载，并等待安全条件恢复原厂界面。该标记跨重启保留，不关闭后台。重新启用时仅移除自己建立的标记，再用 `--repair`。版本隔离与管理员标记是两回事，遇到反复启动失败请先排查或回滚。

如果不能从开发机运行工具，可在相机 root shell 使用 `python3 -I -B /data/ac204-nas/installer/manage.py repair`。同一入口的 `recover` 和 `rollback` 分别用于事务恢复和版本切换。请勿将三者串联执行。勿手工删除 transaction.json、覆盖映射中的库或移除其他程序的服务配置。

[菜单加载原理](../../camera-gui/ARCHITECTURE.md) · [恢复机制与测试边界](RECOVERY.md) · [实机结果](../../device-evidence/README.md)

## 卸载

先关闭机身 SSH 并保留独立维护通道。相机空闲时使用 `--uninstall`。停止服务可能切回原厂热点。正常完成后，项目的服务、受控启动块、后屏扩展和已验证发布文件移除。配置、成功记录、原片、NAS 文件与可选 SSH 目录保留。卸载不会撤销所有公钥，设备转交前请单独清理凭据。真机完整卸载尚未验收。

## 可选的机身 SSH 开关

仅适用于已自行安装匹配的纯公钥 Dropbear 和可信授权公钥的 AC204，仓库不分发服务器、主机私钥或授权列表。先通过受信任的维护连接确认设备、程序来源、主机密钥和授权列表，安装备份服务之后，在开发机的 `wireless/` 目录执行一次。

```sh
ssh root@"$CAMERA_IP" 'python3 -I -B -' < camera-backup/deploy/prepare_ssh.py
```

导入程序检查机型、已知二进制摘要和密钥文件权限，仅在设备本地将运行所需文件复制到管理员私有目录 `/data/ac204-nas/ssh`。不会覆盖已有安装或启动服务。授权列表是独立副本，撤销公钥时请同时更新该目录下的 `home/.ssh/authorized_keys`。卸载备份服务不会删除这个目录，转交设备前需单独清理，先关闭 SSH 并保留独立维护通道。

[确认公钥登录可用](FIRST_INSTALL.md)后，从机身开启 SSH，用 `python3 -B camera-backup/deploy/push.py --camera "root@$CAMERA_IP" --port 2222 --boot` 可通过此连接升级。升级程序检测到本项目的手动联网标记时会尝试保留连接。普通停止服务仍按原有策略恢复热点。

需要 6 位一次性密码时，另行准备[临时密码组件](../ssh/README.md)。仅运行公钥导入脚本不会启用密码登录。
