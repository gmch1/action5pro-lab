# Action 5 Pro 后屏 NAS 无线备份

[新版使用指南 · 机身设置、手机管理、核验与协议](MANAGEMENT.md)

[持久安装](../camera-backup/deploy/README.md) · [备份策略与保护](../camera-backup/README.md) · [实机验证](../device-evidence/README.md)

家庭联网可先通过独立的[Wi-Fi 网络管理](WIFI.md)页面操作。该页面不依赖 NAS 配置或手机扫码。

1. 从横屏预览顶部下滑，点右上角设置，滚到系统设置最下面的「NAS 无线备份」。
2. 点右上角「设置」生成配对码。手机与相机连接同一网络，扫码进入临时 HTTPS 页面。在输入账号前，核对浏览器证书 SHA-256 前 12 位与相机显示一致。浏览器无法查看指纹或指纹不符时不要填写凭据。
3. 填写家庭 Wi-Fi、NAS 私网 IPv4、共享名、目标子目录和专用账号。需要从相机热点自动切换时，勾选切换并填写 Wi-Fi 密码。勾选 SD 卡后，未插卡时备份将中止。可单独选择照片、伴随文件、自动任务和冲突处理。
4. 点「测试连接并保存」。若手机连着相机热点，请在 12 秒倒计时内断开，避免占用热点。手机页面关闭后，结果在机身显示。验证失败保留旧设置。
5. 「检测连接」会使用当前配置做小文件写入、改名、读回及清理。点「立即备份」，在 8 秒内再次点「确认上传」才开始手动归档。进度条包括上传、校验和最终复查。点「返回」不会中止后台工作，「取消备份」才会请求停止。已经完成的文件保留。

6. 「暂停」会保留进度。点「继续备份」再点「确认继续」后，服务先核对 NAS 上现有片段。点「后台运行」可以关闭面板，任务仍会继续。传输和暂停时，点「取消备份」再点「确认取消」才会停止。暂停时取消会清理本次配置下可确认归属的未完成片段，清理失败可以再次取消。暂停时要先继续或取消才能修改备份配置。
7. 「备份记录」逐页显示最近 32 次任务的总大小、核验数量、新上传、已有文件和耗时。扫码后可在手机「记录」查看发送量、续传量和中断文件名。「概览」显示配对时的估算和空间检测时间。没有保存过 NAS 时直接进入「设置」。
8. 默认保留所有日期和原目录。可选最近 24 小时、7 天、30 天，也可在存储来源目录下按月或按天分组。依据相机文件修改时间，切换归档路径可能产生新的副本。



录制或拍照时会让出资源。新素材需稳定至少 30 秒。如系统选中 SD 卡但没有插卡，先用原厂「存储管理」选择内置存储。机身仅支持此固件的后屏横屏布局。

## 开发者临时测试

下面只适用于没有安装持久服务时的独立实验。不要覆盖运行中的库。普通安装请用上面的持久安装入口。

## 构建与测试

从项目根目录执行。需要 Python 3、readelf/nm 和 AArch64 Linux GCC，或使用本轮验证的 Zig 0.14.1。

```sh
python3 -m venv artifacts/gui/env
artifacts/gui/env/bin/python -m pip install ziglang==0.14.1
sh camera-gui/build.sh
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
