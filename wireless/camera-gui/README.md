# Action 5 Pro 后屏 NAS 无线备份

[新版使用指南 · 机身设置、手机管理、核验与协议](MANAGEMENT.md)

[持久安装](../camera-backup/deploy/README.md) · [备份策略与保护](../camera-backup/README.md) · [实机验证](../device-evidence/README.md)

家庭联网可先通过独立的[Wi-Fi 网络管理](WIFI.md)页面操作。该页面不依赖 NAS 配置或手机扫码。

1. 从预览顶部下滑，左滑一次。首次使用点「设置备份」。如果还没有联网，点「连接 Wi-Fi」加入 NAS 所在的网络。屏幕询问是否允许备份时，请核对网络名。
2. 选择「手机扫码设置」或「在相机上设置」。填写 NAS 地址、共享名、文件夹、用户名和密码。保存后相机会测试连接，成功后才会使用新目标。
3. 日常备份只需在第二屏点「立即备份」。传输中可以点「暂停」或「继续备份」。退出页面不会中断传输。没有新文件时只显示状态。
4. 要修改配置，打开「系统设置」，点「无线麦克风」下方的「Wi-Fi / NAS」。在「备份目标」中修改地址或扫码，进入「备份设置」调整接电自动备份、完成后的动作、照片、预览和录音。

[首次使用](screens/first-use.png) · [设置保存位置](screens/preview-target.png) · [设置菜单](screens/home.png)

[第二屏 · 快捷备份](SCREENS.md) · [第三屏 · 存储](screens/third.png) · [系统设置入口](screens/settings.png) · [备份设置](screens/backup.png)

横屏流程已实机测试。竖屏布局已实现，实际旋转和竖屏触控未验证。

## 开发者临时测试

下面只适用于没有安装持久服务时的独立实验。不要覆盖运行中的库。普通安装请用上面的持久安装入口。

## 构建与测试

从项目根目录执行。需要 Python 3、readelf/nm 和 AArch64 Linux GCC，或使用本轮验证的 Zig 0.14.1。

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

输出在 artifacts/gui/。menu.so 为交互版。trial.so 仅用于界面实验，编译期包含从私有目录读取合成触摸事件的代码。日常使用只部署 menu.so。后台选择目标，界面不保存口令。电量右侧数字按百分比显示，电池图形按比例填充。

## 临时启用

仅支持 session.py 中三份摘要匹配的 AC204 横屏后屏界面。先确认设备在供电、空闲预览，无拍摄或回放。脚本会重启后屏 GUI，切勿在相机正在拍摄时部署。用全新运行目录，避免覆盖正在映射的动态库。

```sh
set -e
cam="root@${CAMERA_IP:?请设置相机地址}"
ssh "$cam" 'umask 077; mkdir /run/ac204-nas-ui'
scp -O camera-gui/session.py camera-backup/power.py camera-backup/camera_state.py artifacts/gui/menu.so artifacts/gui/camerad "$cam":/run/ac204-nas-ui/
python3 camera-backup/start-worker.py --camera "$cam"
ssh "$cam" 'cd /run/ac204-nas-ui && python3 -I -B session.py menu'
```

脚本先设独立的 180 秒回退定时器，用临时 systemd 配置让后屏 GUI 单独读取插件列表副本。成功加载后立即撤销服务配置。未保留时定时器将尝试重启原 GUI，发现媒体文件打开则延后到下次人工恢复或正常重启。只在确认预览、界面、返回路径和显示均正常后选择保留。

```sh
ssh "$cam" 'python3 -I -B /run/ac204-nas-ui/session.py keep'
```

后台与后屏进程独立。若后屏已经回到原厂版本且不再使用服务，执行 `systemctl stop ac204-videos.service` 结束后台。菜单保留仅持续到 gui.service 下次重启或相机重启。要提前退出，在空闲时执行以下命令。

```sh
ssh "$cam" 'python3 -I -B /run/ac204-nas-ui/session.py rollback'
```

部署未修改 /etc/disp0_plugins_config.json 或开机项。/run 中的文件随设备重启消失。若未确认撤销或服务仍在运行，不要覆盖或删除映射中的库。

## 验证边界与来源

初版端口检测实验于 2026-12-27 在 712×400 后屏、原列表 32 项的实机上，试验版连续进入与返回 3 次，完成 4 次端口检测，退出设置再进成功。确认了 EW 回调、刷新计数、后屏帧完成时间和 AR24 显示平面，截图来自 scanout.py。没有拍摄取景画面或读取 GUI 进程内存内容。交互版另行确认加载、预览恢复、服务和显示状态。没有手指实触、录像共存、前屏菜单、其他语言、旋转过程或长期运行验收。其他列表长度和固件未经实测。测试版截图在后屏调试模式下采集。

插件转发、固件校验、EW 菜单及实验事件适配、显示读回改编自 [AlliotTech/action-control](https://github.com/AlliotTech/action-control/tree/b888a66adebdf6c65649efc074ff6867782756b4/native/gui) 和同版本 tools/gui_display.py。保留 [MIT 许可](LICENSE.AlliotTech)。原项目的热点、二维码及 HTTP 控制代码不参与此插件。
