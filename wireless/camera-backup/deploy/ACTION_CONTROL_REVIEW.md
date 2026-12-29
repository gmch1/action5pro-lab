# Action Control 部署机制审查

**决定：保留现有 GUI 私有挂载，优先做 USB 安装和兼容更新免重启。** 先解决安装和恢复的可靠性，再决定是否需要常驻加载器。当前不支持把两个项目的 GUI 扩展直接叠装。

对照版本为 [AlliotTech/action-control 的 b888a66](https://github.com/AlliotTech/action-control/tree/b888a66adebdf6c65649efc074ff6867782756b4) 和本项目 `13bb6e0`。结论来自源码与临时文件系统测试。未将上游程序装到相机，未触发真实重启、断电或卸载。下文保留审查当时的发现与建议。后续已落地的安装工具、版本恢复和验证边界见[部署手册](README.md)与[实机记录](../../device-evidence/README.md)。

## 先分清三件事

| 问题 | Action Control | 本项目 |
| --- | --- | --- |
| 电脑如何交付程序 | [Shell](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/install.sh#L37-L110) 和 [PowerShell](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/install.ps1) 通过已有 root ADB 传入安装程序和发布包 | [push.py](push.py) 通过已有非交互 root SSH、传统 SCP 传入文件和清单 |
| 相机如何管理后台 | [两份 systemd 单元](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/install_payload.go#L19-L24)分别管理控制台和网络。还会向延迟挂载的 /etc 添加启动块 | [一个后台服务](ac204-nas.service)协调备份与联网。开机启动可选，机身 SSH 由独立限时单元管理 |
| 后屏如何找到插件 | [持久修改显示配置](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/gui_plugin.go#L138-L204)，指向安装目录中的 GUI 库 | [session.py](../../camera-gui/session.py) 只为新启动的后屏进程临时指定配置副本，之后撤销规则 |

USB 交付、开机自启与后屏持久注册可以分开实现。增加 USB 安装不需要改写原厂显示配置，也不等同于能向未取得管理员访问的相机刷入第三方固件。上游脚本里的 `bootstrap` 是暂存区内的安装可执行文件，不能据此认定已有一个常驻、独立于业务插件的 GUI 加载器。

## 最值得采用的做法

1. **电脑端只负责交付，机身统一安装。** 上游核对设备、root 身份、架构和启动 ID，使用独立暂存目录。要求重启时通过启动 ID 变化确认。我们的 USB 和 SSH 应复用同一份发布包、机型检查、事务记录和恢复逻辑。检测到多台设备时要求明确选择并核对 AC204，不能只检查 root 和 ARM64。保留 SSH 升级，USB 可用时优先用它执行可能切网的操作。
2. **先落盘再停服。** [上游更新流程](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/install_update.go#L180-L381)记录旧文件及候选文件，在替换前准备回滚副本。发现上一次更新中断时，先处理旧事务，要求重新明确发起更新。我们保留版本目录和 current 链接，并把恢复入口独立于 current，覆盖开机无人干预的恢复场景。现有 [manage.py](manage.py) 在异常恢复块前就调用 stop，仍有半停服风险。
3. **记录所有权，拒绝覆盖意外变化。** [上游文件校验](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/install_state.go#L239-L280)与[更新回滚检查](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/install_update.go#L77-L102)值得采用。项目独占文件校验路径、类型、权限、所有者及内容。共享文件只修改本项目拥有的配置块，遇到第三方修改时停止并报告。安装前备份与每轮更新的回滚副本分开保留。
4. **验收实际运行的版本。** [上游 waitReady](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/install.go#L179-L205)检查服务返回的版本、设备状态和 PID 归属。本项目应通过现有私有套接字返回进程启动时确定的构建标识、协议版本与健康状态，分别报告后台和菜单。网页当前读取的是 [current 链接](../cmd/camerad/manage.go)，无法独立证明运行中的进程版本。无需为安装验收开放新的局域网 HTTP 端口。
5. **只在确有必要时重启 GUI。** 上游以插件摘要和注册参数变化作为依据。我们还应验证正在运行的插件、后端协议与回调是否兼容。应用规则见下表。

## 更新决策

以下是拟实施策略。审查时安装器仍会先拆下已加载菜单。没有可靠证据时不走免重启路径。

| 变化 | 本项目下一版应执行的动作 |
| --- | --- |
| 文件清单、期望开机策略和实际运行版本都一致 | 只读验收，零重启。若仅启动策略变化，只处理自有启动块 |
| 仅网页变化 | 网页嵌入 camerad。结束配对、确认空闲和协议兼容后只更新后台，保留 GUI PID |
| 仅后台或辅助脚本变化 | 明确协议兼容且旧菜单健康时只替换必要文件。相同摘要的运行库不重新写入；保留手动联网状态，检查更新前后网络和菜单 |
| GUI 库、注册方式或本地协议不兼容 | 等待安全窗口，按[恢复设计](RECOVERY.md)执行一次受保护的 GUI 加载。验证失败不能记录为完整成功 |
| 网络单元或网络管理策略变化 | 明示断线风险，使用独立维护通道，不能静默切换网络 |
| 发现试验插件、未知注册、残留事务或固件不匹配 | 停止新安装，区分可恢复的自有残留与外部改动，不抢占入口 |

**免重启的验收**要同时看 GUI 的 PID 与进程启动时间、插件映射身份、回调进展、菜单操作、后台版本及套接字重新连接。还要检查原有联网页面、手动 Wi-Fi 和限时 SSH。不能只看磁盘上两个库的摘要。后台更新期间不得把“服务暂不可用”显示成“没有新文件”。

## 持久注册的代价

上游通过同一个 `gui_image_loader_create` 入口接入原厂 GUI。[原生插件](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/native/gui/plugin.c#L221-L279)读取模式和运行目录参数，调用原厂图片加载器，并在进程内检查 GUI 指纹和事件槽。这与本项目的代理和 EW 回调同源。

**需要修正一个容易误读的结论。** 配置不存在或缺少图片入口时，上游安装器跳过注册。GUI 指纹不符时的保护位于插件运行阶段，不能保证安装器事先不改配置。库缺失、动态加载失败等情况也发生在插件自检生效之前。仅靠库内禁用标记无法处理这类故障。

| 风险 | 源码依据与后果 | 我们的决策 |
| --- | --- | --- |
| 首次登记原件的顺序 | [先写配置、后写恢复记录](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/gui_plugin.go#L170-L202)。两步之间失败，重试可能将已修改的配置认作原件 | 先持久保存原件、预期变更和操作代号，复读验证后才允许修改 |
| 磁盘已更新，运行状态未知 | AppliedSHA 在重启 GUI 前已保存。[主安装](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/install.go#L160-L177)把 GUI 激活失败作为警告。再次应用相同版本可能不再触发重启 | 分开记录准备、已写入、已启动、已验证。后台可用但菜单失败时明确报告部分成功并给出恢复入口 |
| 卸载时恢复失败 | [恢复 GUI 出错后仍可继续移除](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/install.go#L313-L361)。若配置仍引用即将删除的库，下一次启动可能受影响 | 未确认原厂引用和 GUI 健康前保留所需库、备份与恢复器，保持待恢复状态 |
| 恢复整份共享配置 | [GUI 恢复](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/gui_plugin.go#L209-L226)和[共享配置恢复](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/install_state.go#L593-L631)可能抹掉后续合法编辑 | 只有当前内容仍等于本项目写入版本时才允许整份恢复。其他情况仅撤销可唯一识别的自有修改，无法判定则停止 |

### 两个项目能否共存

- 先安装上游且 GUI 注册成功时，系统显示配置摘要会变化。本项目 [verify](manage.py) 对该原件有固定摘要要求，新安装、重新 stage、升级乃至卸载可能被拒绝。
- 先运行本项目再安装上游时，后者重启 GUI 后可能加载自己的注册。本项目私有挂载只属于原进程。两个菜单没有共同的插件调度器，不能指望它们自动串联。
- 两边还涉及 `/etc/init.post_boot.sh` 和网络管理。就算端口不同，卸载还原旧启动脚本或重新配置网络仍可能影响另一方。

以上是源码推演及离线冲突测试，未在同一真机叠装。部署前应检查当前显示配置、启动块、实际映射和网络所有权。发现冲突时保持现场，不要改摘要跳过校验，也不要直接卸载另一方来尝试修复。

## 离线复核记录

在独立临时副本中使用上游 Go 1.27.1 工具链及项目自带的临时文件系统测试。前端导出目录为空，补入占位 index.html 只为满足 Go 嵌入构建。没有运行安装脚本、设备服务或真实 systemd。下列结果不代表 Windows、USB 或相机实机验收。

- 选取 [安装测试](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/install_test.go) 和 [GUI 测试](https://github.com/AlliotTech/action-control/blob/b888a66adebdf6c65649efc074ff6867782756b4/cmd/action-control/gui_plugin_test.go) 的 8 个顶层用例。umask 0022 下全部通过，0077 下 5 个通过。失败的 3 个涉及安装还原、更新拒绝后重试、更新中断恢复。测试环境新建的 wants 目录实际权限与记录不符。真实设备若目录预先存在，未必触发此情况。建议记录创建后核实的实际权限，不放宽全局权限。
- 另外在上游临时夹具中做了四项观察，均在测试目录完成。下表记录的是观察到的行为，并非四项恢复保障通过。

| 条件 | 结果 |
| --- | --- |
| 缺少 GUI 恢复记录的父目录，首次写记录失败，再补目录、重试并恢复 | 配置在第一次报错时已改变；恢复后仍指向扩展库 |
| 注册后改动另一个插件的参数，再恢复 GUI | 后改的参数未保留 |
| 同名图片入口原本指向其他加载器，再执行注册 | 原加载器路径被替换 |
| 在测试启动脚本中加入上游启动块，随后再追加独立标记，再执行共享恢复 | 后加标记未保留 |

## 实施顺序

1. 先补当前安装器的只读诊断、冲突检测和分阶段结果。将上述四项观察反向写成保护性测试，加入两种 umask、服务启动失败和旧映射场景。
2. 依照恢复设计落实安全窗口、独立救援和升级事务。让 USB 和 SSH 共用设备端入口，验证断线后可以继续恢复。
3. 在协议兼容检查和重新连接测试通过后，开放后台单独升级，再评估 USB 一键安装体验。
4. 只有私有挂载的实测恢复成本仍不可接受，且已验证加载器缺失、启动前崩溃、守护失效、整机断电及卸载恢复，才重新评估持久注册。暂不把常驻 `bootstrap.so` 加入默认方案。
