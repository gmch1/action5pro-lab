# Action 5 Pro 无线备份与相机管理

相机直接把素材备份到 NAS。适用于已有管理员访问、固件指纹匹配的 AC204。请先用测试文件验证自己的设备和存储。

| 你要做什么 | 从这里开始 |
| --- | --- |
| 首次安装、升级、移除 | [USB 安装工具](camera-backup/deploy/USB.md) · [首次安装前检查](camera-backup/deploy/FIRST_INSTALL.md) · [部署手册](camera-backup/deploy/README.md) |
| 连接 Wi-Fi、设置备份、查找 NAS 文件 | [机身使用指南](camera-gui/MANAGEMENT.md) · [页面截图](camera-gui/SCREENS.md) |
| 管理保存的网络或开启 SSH | [Wi-Fi 与 SSH](camera-gui/WIFI.md) · [可选临时密码组件](camera-backup/ssh/README.md) |
| 通过手机或电脑设置、选片和核验 | [网页管理台](camera-web/README.md) · [电脑截图](camera-web/screens/desktop.png) · [手机截图](camera-web/screens/phone.png) |
| 相机能开机，但菜单消失 | [先检查后台和 GUI](camera-backup/deploy/README.md#只读检查) |
| 了解原厂页面接入与适配边界 | [插件与回调 Hook](camera-gui/ARCHITECTURE.md) · [构建与测试](camera-gui/README.md) |
| 了解增量记录、校验与自动任务 | [相机后台](camera-backup/README.md) · [只读观测](device-probe/README.md) |
| 判断哪些功能实测过 | [验证清单](device-evidence/README.md) · [截图来源与复核](camera-gui/SCREENS.md#截图来源与复核) · [守护与版本恢复](camera-backup/deploy/RECOVERY.md) |

## 开始前

从仓库根目录执行 `cd wireless`。以下各模块的开发机命令以这里为起点，进入子目录的命令会单独标出。相机 shell 与开发机终端请分开使用。

机身下拉第二屏用于日常备份。首次配置或修改目标，进入「系统设置 → Wi-Fi / NAS → 备份目标」。没有新文件时，快捷页只显示状态。清卡前应主动执行只读核验，普通增量备份无法发现所有远端变化。

配对只在可信网络上使用。相机的管理员目录保存账号和密钥材料，部分为明文。不要分享配置、运行目录、活动配对码或登录密码。项目不附带原厂固件、维护密钥或已配置的 SSH 服务器。

[返回项目首页](../README.md) · [架构与路线图](../docs/08-project-roadmap.md)
