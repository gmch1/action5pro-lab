# Action 5 Pro 安装、升级和移除

本文只列当前版本可执行的操作。[后屏接入原理](../../camera-gui/ARCHITECTURE.md)解释挂载机制。[恢复设计](RECOVERY.md)里的长期守护、紧急禁用标记和断电事务尚未实现。

## 安装前

首次安装先完成[维护通道与免交互登录检查](FIRST_INSTALL.md)，并核对[固件兼容性](../../device-evidence/COMPATIBILITY.md)。推送脚本使用批处理模式。仅有 6 位临时密码时，先向相机添加开发机公钥。

- 仅适用于已有 root SSH、固件指纹匹配的 AC204。安装包不会替你开通首次 SSH。升级前保留独立的 USB 维护通道，备份现有配置，旧版可能不识别新字段。
- 接通外部供电，电量至少 40%，停留在空闲预览。结束拍摄、回放、配对、切网和备份任务。安装过程中后屏 GUI 会重启。当前脚本不能排除所有拍摄竞态。
- 下文将开发机命令和相机命令分开。开发机从仓库根目录先执行 `cd wireless`，把 `CAMERA_IP` 设为当前已核验的相机地址。需要 Python 3、Go 1.22 或兼容版本、nm、AArch64 Linux GCC 或 [Zig 构建环境](../../camera-gui/README.md#构建与测试)。

**已有其他后屏扩展时先停止安装。** Action Control 与本项目使用同一个原厂图片加载入口，还会涉及同一份启动脚本。请先阅读[共存限制](ACTION_CONTROL_REVIEW.md#两个项目能否共存)。

## 构建与推送

**开发机，工作目录为 wireless。** 网页资源包已入库。只有修改了网页源码才需要先执行 `(cd camera-web && npm ci && npm run build)`。

```sh
set -e
sh camera-gui/build.sh
(cd camera-backup && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags '-s -w' -o ../artifacts/gui/camerad ./cmd/camerad)
python3 -B camera-backup/deploy/push.py --camera "root@${CAMERA_IP:?请设置相机地址}" --port "${CAMERA_PORT:-22}" --boot
```

首次安装和升级使用相同命令。上方命令默认使用端口 22。机身 SSH 用户先在同一终端设置 `CAMERA_PORT=2222`。仅推送正式版 `menu.so`。脚本校验发布文件、机型及后屏指纹，通过 `/data/ac204-nas/current` 指向按内容命名的发布目录。

**省略 `--boot` 会关闭本项目的开机启动，包括升级时。** 选择开机启动时，安装器在 `/etc/init.post_boot.sh` 管理一段启动命令。它不把 SSH 设置成开机自启。看到 `systemctl is-enabled ac204-nas.service` 返回 `disabled` 时还要检查启动块。

安装过程直接调用菜单加载流程。之后后台独立启动时，约 9 秒后尝试加载一次。若当时条件不满足，或原厂 GUI 后来重启，菜单可能消失。当前没有周期性重挂。

## 只读检查

**开发机。** 有本地构建时可比较版本目录名。沿用推送时的地址和端口。

```sh
python3 -B camera-backup/deploy/push.py --camera "root@${CAMERA_IP:?请设置相机地址}" --port "${CAMERA_PORT:-22}" --check
```

查看输出里的 `match True` 或 `match False`。脚本只比较本地清单推导的目录名和远端 current 链接，版本不匹配时也可能返回退出码 0。它不能证明磁盘内容完整、后台已运行或插件已加载。

**相机 root shell。** 可通过已有维护连接进入。SSH 不通时，可在直连相机的开发机先用 `adb devices -l` 核对设备，再通过已授权的 `adb -d shell` 进入。

```sh
systemctl is-active ac204-nas.service gui.service
readlink /data/ac204-nas/current
grep -F 'AC204 NAS managed boot' /etc/init.post_boot.sh
systemctl is-active ac204-nas-panel.timer nas-ui-rollback.timer
pid=$(systemctl show gui.service --value -p MainPID)
if [ -n "$pid" ] && [ "$pid" != 0 ]; then
    grep -E '/run/ac204-nas-ui/(menu|trial)\.so|libgui_image_loader\.so' "/proc/$pid/maps"
    grep -F '/etc/disp0_plugins_config.json' "/proc/$pid/mountinfo"
fi
cat /run/ac204-nas-ui/status.json
```

- 两个服务应为 `active`。正式菜单加载后通常能看到 `menu.so` 和原厂图片库。加载完成后两个一次性定时器通常已不活动或已回收。查不到定时器本身不代表故障。
- 将状态文件中的 `pid` 与 GUI 的 MainPID 对照，查看 `attached`、`root_ready` 和 `error`。间隔数秒再次查看回调计数，空闲时状态更新会变慢。预览页上的 `menu_attached=0` 不能单独判定菜单丢失。
- 映射为 `trial.so`、带 `(deleted)` 或版本不一致时，先确认是否有试验或升级仍在进行。不要覆盖正在映射的库。
- 最后在机身验证两处入口。下拉后左滑一次到快捷页，再从系统设置中「无线麦克风」下方进入「Wi-Fi / NAS」。

## 按症状恢复

以下命令均在**相机 root shell** 执行。每次只执行对应操作，完成后重新做只读检查。涉及界面变更时先确认相机空闲、没有任务或其他安装会话。

### 后台正常，菜单消失

确认当前 GUI 未加载本项目插件、没有试验回退定时器后执行。此操作可能重启后屏 GUI。

```sh
python3 -I -B /data/ac204-nas/current/manage.py panel
```

如果运行中的 GUI 已映射运行目录下的文件，现有实现可能直接返回。不要用反复重启后台来强制刷新菜单。

### 后台没有运行

先查失败原因。固件或文件校验失败时停止操作。确认安装完整、后台处于停止状态且没有遗留任务后，可启动已安装服务。

```sh
systemctl start ac204-nas.service
```

等待启动及一次性菜单加载完成再检查。停止后台可能恢复相机热点，让当前 SSH 断开。

### 新版本有问题，切回上一版本

确认 `/data/ac204-nas/previous` 指向的发布目录仍然存在，并备份用户配置。此操作会切换整个程序版本并重新启动服务。

```sh
python3 -I -B /data/ac204-nas/current/manage.py rollback
```

当前回滚依赖 current 下的管理器和发布校验。当前版本损坏、固件改变或上次安装中断时可能失败。保留现场和维护通道，不要手工混用两个版本。开发者临时测试中的 `session.py rollback` 只尝试退出后屏扩展，不能切换软件版本。

### Wi-Fi 或 SSH 断开

切回 Mimo 热点会断开路由器网络。先重新加入可信 Wi-Fi，核对 DHCP 地址。机身开关控制 2222，旧维护服务可能独立使用 22。两者的开启状态和授权列表彼此独立。具体操作见 [Wi-Fi 与 SSH](../../camera-gui/WIFI.md)。不要把某台开发机的私有调试脚本当成仓库自带命令。

## 卸载

先关闭机身 SSH，改用独立维护通道。在相机空闲时执行以下命令。停止服务可能会切网。

```sh
python3 -I -B /data/ac204-nas/current/manage.py uninstall
```

正常完成后移除本项目的服务、启动块、发布文件和后屏覆盖。保留设置、备份成功记录、相机原片、NAS 文件和可选 SSH 目录。卸载不会替你撤销所有 SSH 公钥。设备转交前请单独清理凭据。不要分享配置、密钥或配对码。

## 可选的机身 SSH 开关

仅适用于已自行安装匹配的纯公钥 Dropbear 和可信授权公钥的 AC204，仓库不分发服务器、主机私钥或授权列表。先通过受信任的维护连接确认设备、程序来源、主机密钥和授权列表，安装备份服务之后，在开发机的 `wireless/` 目录执行一次。

```sh
ssh root@"$CAMERA_IP" 'python3 -I -B -' < camera-backup/deploy/prepare_ssh.py
```

导入程序检查机型、已知二进制摘要和密钥文件权限，仅在设备本地将运行所需文件复制到管理员私有目录 `/data/ac204-nas/ssh`。不会覆盖已有安装或启动服务。授权列表是独立副本，撤销公钥时请同时更新该目录下的 `home/.ssh/authorized_keys`。卸载备份服务不会删除这个目录，转交设备前需单独清理，先关闭 SSH 并保留独立维护通道。

[确认公钥登录可用](FIRST_INSTALL.md)后，从机身开启 SSH，用 `python3 -B camera-backup/deploy/push.py --camera "root@$CAMERA_IP" --port 2222 --boot` 可通过此连接升级。升级程序检测到本项目的手动联网标记时会尝试保留连接。普通停止服务仍按原有策略恢复热点。

需要 6 位一次性密码时，另行准备[临时密码组件](../ssh/README.md)。仅运行公钥导入脚本不会启用密码登录。
