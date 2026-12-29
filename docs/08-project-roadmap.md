# Action5 Pro Lab 架构与路线图

本项目只支持 DJI Osmo Action 5 Pro（AC204）。后屏插件和相机状态接口还绑定到特定固件的二进制布局。相同型号或相同 SoC 都不足以证明兼容。

## 两条独立的使用路径

- **相机已经具备管理员维护通道**：从[无线模块](../wireless/README.md)开始。普通安装、更新、恢复菜单均不需要执行 EDL 命令。
- **调查设备或恢复启动链**：先看[范围与安全边界](01-scope-and-safety.md)、[分区备份](02-edl-backup.md)和[故障清单](07-recovery-runbook.md)。仓库只提供只读 EDL 包装工具，进入工程模式所涉及的外部材料见[第三方说明](../THIRD_PARTY.md)。

## 当前架构

| 模块 | 当前职责 | 入口 |
| --- | --- | --- |
| 后屏插件 `menu.so` | 代理原厂图片插件，在 EW 界面中加入下拉第二屏和设置项。原厂存储页移到第三屏 | [接入原理](../wireless/camera-gui/ARCHITECTURE.md) |
| 相机后台 `camerad` | 通过本地套接字接收机身请求，协调网络、备份、配对和限时 SSH | [服务说明](../wireless/camera-backup/README.md) |
| 归档引擎 | 按目标保存成功记录，普通备份只处理变动项，主动核验重新读取远端文件 | [增量决策](../wireless/camera-backup/cmd/camerad/incremental.go) · [文件校验](../wireless/camera-backup/archive/archive.go) |
| 网页管理台 | Next.js 导出静态页面并嵌入 Go 二进制。机身发起短期 HTTPS 配对后可在电脑和手机上管理 | [网页说明](../wireless/camera-web/README.md) |
| 安装管理 | 管理版本目录、开机启动块、临时 GUI 挂载和手动回滚 | [部署手册](../wireless/camera-backup/deploy/README.md) |

早期草案使用过 `action5d` 名称，现有可执行程序是 `camerad`，systemd 单元是 `ac204-nas.service`。后屏复用原厂 GUI。网页和机身共享同一个后台，传输直接从相机到 NAS。用户关闭网页或退出快捷页后，已启动的备份仍能继续。

## 能力与验证边界

- 主路径采用 SMB，默认把内置存储和 SD 卡素材分别平铺到两个目录。原厂分段视频逐个保留。SFTP、WebDAV 和 NFS 有对应实现，实际远端尚未完成验收。
- 普通备份不会删除相机原片。网页另有需要单文件核验与明确确认的永久删除操作，真实素材删除尚未验收。
- 后屏扩展只隐藏预览页的 FactoryMode 提示。工程模式、USB ADB、外部维护 SSH 与机身控制的 SSH 各有独立状态。
- 已有单机安装升级、横竖屏模拟触摸、混合存储核验和 SMB 增量测试。详细数据及未验证项见[验证清单](../wireless/device-evidence/README.md)。

## 部署进度与下一步

- [统一安装工具](../wireless/camera-backup/deploy/README.md)已支持 USB ADB、SSH 和离线 ZIP。安装、升级、修复及卸载在机身执行。相同且健康的版本可直接跳过上传，协议兼容时仅更新后台。
- [恢复管理器](../wireless/camera-backup/deploy/RECOVERY.md)独立于当前版本。已实现启动期守护、临时挂载救援、维护租约、禁用标记及升级事务。未永久修改原厂显示插件配置。设计取舍见 [Action Control 对照审查](../wireless/camera-backup/deploy/ACTION_CONTROL_REVIEW.md)。
- 下一步验证实际 USB 安装、冷启动、媒体忙时延后、卸载与断电场景。运行时菜单消失会报告，需要确认空闲后通过 `--repair` 恢复。可靠识别原厂回放和交互状态之前，不自动强制重挂。

充电转码仍处于规划阶段。需要先验证编码器、功耗、温控、内存和原片保护。目前没有可启用的转码服务。
