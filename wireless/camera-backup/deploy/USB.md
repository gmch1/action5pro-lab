# Action 5 Pro USB 安装工具

只适用于已有 root ADB 的 AC204。工具管理本项目的相机程序，不解锁设备，不刷写原厂固件。需要 Python 3.10 或更高版本、已在 PATH 中的 Android Platform Tools，以及完整的安装目录。安装前核对发布包来源。SHA256SUMS 用于检查文件是否完整，不能证明发布者身份。

1. 用数据线直连相机。接电、电量至少 40%，退出菜单或回放并停在视频待机画面，不要开始拍摄、备份、切换网络或进入 USB 存储。多台 USB 设备时额外指定 `--serial` 和相机的 ADB 序列号。不要公开真实序列号。
2. 在安装目录打开终端。先运行只读诊断，遇到现有第三方扩展、未知固件或恢复待办时先停止。不要重装来掩盖异常。
3. 确认设备和启动策略后，再运行安装命令。首次安装加 `--boot` 启用开机加载，省略时首次安装不自启，后续更新沿用已有选择。`--no-boot` 明确关闭开机加载。

| 操作 | macOS / Linux | Windows PowerShell |
| --- | --- | --- |
| 只读诊断 | `sh install.sh --doctor` | `.\install.ps1 --doctor` |
| 预览更新影响（只读） | `sh install.sh --plan --boot` | `.\install.ps1 --plan --boot` |
| 安装或更新并启用自启 | `sh install.sh --boot` | `.\install.ps1 --boot` |
| 核对当前版本 | `sh install.sh --check` | `.\install.ps1 --check` |
| 空闲时修复菜单 | `sh install.sh --repair` | `.\install.ps1 --repair` |
| 处理未完成的版本事务 | `sh install.sh --recover` | `.\install.ps1 --recover` |
| 回滚到上一版 | `sh install.sh --rollback` | `.\install.ps1 --rollback` |
| 卸载并保留用户数据 | `sh install.sh --uninstall` | `.\install.ps1 --uninstall` |

终端默认显示中文摘要。添加 `--json` 获取完整检查字段，重定向输出时也会使用 JSON。预览只是建议，开始安装时还会重新核对拍摄、服务与存储状态。

也可用 `python3 -I -B push.py --adb --doctor`。机身通过本地 systemd 任务执行变更，终端断线不代表成功或失败。重新连接后先运行只读诊断；有未完成事务时等原任务退出后再恢复。卸载会停止本项目的 2222 服务，可能切回相机热点。旧版没有独立恢复入口时，使用对应旧版维护说明。

安装后确认预览、下拉第二屏、系统设置入口和返回路径。关闭了自动加载时，重启后需手动修复或启动已安装的服务。配对码、SSH 密钥和个人备份配置不包含在安装包内。

## 常见问题

- 未找到 USB 相机时，请检查数据线、ADB 授权、设备是否已由用户准备好 root ADB。不会自动选择 Wi-Fi ADB 或尝试开通管理员访问。
- 提示 USB 模式不合适时，请退出 U 盘、文件传输或摄像头模式。未识别的组合不执行安装。
- 机身 USB 安装与 SSH 登录相互独立。安装不会生成默认 root 密码，也不会开启 SSH。
- 守护进程负责启动加载和持续观察。若原厂界面在运行中单独重启，当前版本会报告菜单缺失，确认待机后执行 `--repair`。
- `--recover` 只处理仍有事务记录的操作，不能替代版本回滚。遇到外部修改或不认识的文件时，请保留现场。
