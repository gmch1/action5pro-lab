# Action 5 Pro 安装、升级和移除

[菜单守护与升级恢复设计（待实现）](RECOVERY.md)

适用已授权的 AC204，需现有 root SSH。先核对版本、外部供电和拍摄状态。安装会在相机空闲时重启后屏 GUI，升级前应取消任务并等待收尾。只安装普通交互版，不安装模拟触摸或测试录制工具。

## 构建与推送

网页资源包已随源码提交。改动网页后，先执行 `(cd camera-web && npm ci && npm run build)`。以下命令在项目根目录执行。依赖 Go 1.22、Python 3、AArch64 GCC 或 [Zig 构建环境](../../camera-gui/README.md)。

```sh
set -e
sh camera-gui/build.sh
(cd camera-backup && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags '-s -w' -o ../artifacts/gui/camerad ./cmd/camerad)
python3 -B camera-backup/deploy/push.py --camera "root@${CAMERA_IP:?请设置相机地址}" --boot
```

用 `--camera root@相机地址` 指定其他已验证的 SSH 地址。不加 `--boot` 将保持安装但关闭开机启动。脚本检查发布文件摘要、相机型号和后屏指纹，在 /data/ac204-nas 中按内容分版本，current 指向生效版本。/etc/systemd/system/ac204-nas.service 负责运行和异常重启。开机模式在 /etc/init.post_boot.sh 添加有边界标记的加载命令，以适应延迟挂载的 /etc。不会安装 SSH 自启。相机重启后调试连接可能需要 USB ADB 恢复。

后台起来后使用短期 systemd 计时器尝试挂接菜单。检测到相机正在使用素材、图形服务不健康或指纹改变时保留原界面。确认后屏系统设置出现入口，查看服务状态和帧完成时间。前后屏共存和实际冷启动仍需实机验收。

## 操作与恢复

以下命令在相机 root shell 执行。

```sh
systemctl status ac204-nas.service
python3 -I -B /data/ac204-nas/current/manage.py panel
python3 -I -B /data/ac204-nas/current/manage.py rollback
```

第二条仅在服务运行且菜单未加载时使用。第三条切回上一份已通过检查的发布，配置和数据保留。若新版本发布后无法启动且 SSH 不可达，可用同一台已授权相机的 USB ADB 运行管理命令。

要卸载，在相机空闲时执行：

```sh
python3 -I -B /data/ac204-nas/current/manage.py uninstall
```

卸载移除本项目的服务、启动块、发布文件和后屏覆盖，保留设置、任务记录、相机原片和 NAS 文件。配置中包含 SMB 和可选 Wi-Fi 凭据，管理员目录权限 0700，文件权限 0600，未加密。若设备将交给他人，请另行清除专用配置并撤销 NAS 专用账号权限。不要公开这些文件或有效配对码。

## 比较版本

从项目根目录执行 `python3 -B camera-backup/deploy/push.py --camera "root@$CAMERA_IP" --check`，按与安装相同的清单规则比较本地构建和相机当前发行目录，仅读取版本，不上传。网页「相机」也会显示当前发行目录名。

## 可选的机身 SSH 开关

仅适用于已自行安装匹配的纯公钥 Dropbear 和可信授权公钥的 AC204，仓库不分发服务器、主机私钥或授权列表。先通过受信任的维护连接确认设备、程序来源、主机密钥和授权列表，安装备份服务之后在开发机上执行一次：

```sh
ssh root@"$CAMERA_IP" 'python3 -I -B -' < camera-backup/deploy/prepare_ssh.py
```

导入程序检查机型、已知二进制摘要和密钥文件权限，仅在设备本地将运行所需文件复制到管理员私有目录 `/data/ac204-nas/ssh`。不会覆盖已有安装或启动服务。授权列表是独立副本，撤销公钥时请同时更新该目录下的 `home/.ssh/authorized_keys`。卸载备份服务不会删除这个目录，转交设备前需单独清理，先关闭 SSH 并保留独立维护通道。

从机身打开后，用 `python3 -B camera-backup/deploy/push.py --camera "root@$CAMERA_IP" --port 2222 --boot` 可通过此连接升级。升级已安装的服务时，手动连接的 Wi-Fi 会保留。普通停止服务仍按原有策略恢复热点。
