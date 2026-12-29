# Action 5 Pro 后屏插件

[机身使用指南](MANAGEMENT.md) · [界面截图](SCREENS.md) · [Wi-Fi 与 SSH](WIFI.md) · [安装与恢复](../camera-backup/deploy/README.md)

日常操作从下拉第二屏进入。长期配置位于「系统设置 → Wi-Fi / NAS」。[后屏接入原理](ARCHITECTURE.md)说明原厂插件代理、EW 回调、两个入口的实现和固件适配边界。

## 构建与测试

以下命令从仓库的 `wireless/` 目录执行。需要 Python 3、Go、nm 和本机 GCC。交叉编译优先使用 AArch64 Linux GCC，缺少时使用下方 Zig 环境。后台浏览器测试另需 [Playwright 和 Chromium](../camera-web/README.md#构建)。

```sh
python3 -m venv artifacts/gui/env
artifacts/gui/env/bin/python -m pip install ziglang==0.14.1
sh camera-gui/build.sh
gcc -std=c11 -Wall -Wextra -Werror -pthread camera-gui/test_controls.c camera-gui/wifi.c -ldl -o artifacts/gui/test-controls
artifacts/gui/test-controls
(cd camera-backup && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags '-s -w' -o ../artifacts/gui/camerad ./cmd/camerad)
python3 -B -m unittest discover -s camera-backup -v
python3 -B -m unittest discover -s camera-gui -v
```

输出在 `artifacts/gui/`。正式部署只用 `menu.so`。`trial.so` 包含从私有目录读取合成触摸事件的代码。连接真实后台时，合成操作也可能切换网络或发起备份。

Linux 开发机可单独运行 `(cd camera-gui && AC204_SYSTEMD_TEST=1 python3 -B -m unittest test_mount_systemd)`。需要非 root 用户、用户级 systemd 和可用挂载命名空间。测试仅创建临时模拟服务，不会连接相机。

## 开发者临时启用

仅适用于没有安装持久服务的独立实验。普通安装见[部署手册](../camera-backup/deploy/README.md)。以下流程要求已有可信的 root SSH 通道，使用单独启动的临时后台。普通临时后台仍使用 `/data/ac204-nas` 保存状态，不能视为隔离测试环境。

仅支持 session.py 中三份摘要匹配的 AC204 后屏。先确认设备在供电、空闲预览，无拍摄或回放。脚本会重启后屏 GUI，切勿在相机正在拍摄时部署。用全新运行目录，避免覆盖正在映射的动态库。

```sh
set -e
cam="root@${CAMERA_IP:?请设置相机地址}"
ssh "$cam" 'umask 077; mkdir /run/ac204-nas-ui'
scp -O camera-gui/session.py camera-backup/network.py camera-backup/power.py camera-backup/camera_state.py artifacts/gui/menu.so artifacts/gui/camerad "$cam":/run/ac204-nas-ui/
python3 camera-backup/start-worker.py --camera "$cam"
ssh "$cam" 'cd /run/ac204-nas-ui && python3 -I -B session.py menu'
```

会话脚本先设独立的 15 秒短救援和 180 秒回退定时器，用临时 systemd 配置让后屏 GUI 单独读取插件列表副本。成功加载后立即撤销服务配置。未保留时定时器将尝试重启原 GUI，发现媒体占用则延后处理。只在确认预览、界面、返回路径和显示均正常后选择保留。

```sh
ssh "$cam" 'python3 -I -B /run/ac204-nas-ui/session.py keep'
```

后台与后屏进程独立。若后屏已经回到原厂版本且不再使用服务，在相机 root shell 执行 `systemctl stop ac204-videos.service` 结束临时后台。菜单保留仅持续到 gui.service 下次重启或相机重启。要提前退出，在空闲时执行以下命令。

```sh
ssh "$cam" 'python3 -I -B /run/ac204-nas-ui/session.py rollback'
```

以上临时流程不会覆盖 /etc/disp0_plugins_config.json 原件或写入开机项。/run 中的文件随设备重启消失。若未确认撤销或服务仍在运行，不要覆盖或删除映射中的库。

## 验证边界与来源

当前结果见[验证清单](../device-evidence/README.md)。横屏和竖屏均有真机模拟触摸记录。可用 `scanout.py` 读取后屏界面层，竖屏使用 `--portrait`。不要在显示真实网络、配对码或 SSH 密码时发布截图。

### 初版实验记录

初版端口检测实验于 2026-12-27 在 712×400 后屏、原列表 32 项的实机上，试验版连续进入与返回 3 次，完成 4 次端口检测，退出设置再进成功。确认了 EW 回调、刷新计数、后屏帧完成时间和 AR24 显示平面，截图来自 scanout.py。没有拍摄取景画面或读取 GUI 进程内存内容。交互版另行确认加载、预览恢复、服务和显示状态。没有手指实触、录像共存、前屏菜单、其他语言、旋转过程或长期运行验收。其他列表长度和固件未经实测。测试版截图在后屏调试模式下采集。

插件转发、固件校验、EW 菜单及实验事件适配、显示读回改编自 [AlliotTech/action-control](https://github.com/AlliotTech/action-control/tree/b888a66adebdf6c65649efc074ff6867782756b4/native/gui) 和同版本 tools/gui_display.py。保留 [MIT 许可](LICENSE.AlliotTech)。原项目的热点、二维码及 HTTP 控制代码不参与此插件。
