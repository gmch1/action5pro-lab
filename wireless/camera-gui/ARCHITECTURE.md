# 后屏菜单如何接入原厂 GUI

**当前实现使用插件代理和进程内回调 Hook。** DJI 的后屏程序本身会加载图片插件，项目借这个入口注册 Embedded Wizard（EW）界面回调，再接入设置列表和下拉分页。这里用到的符号、对象布局和回调槽均来自特定 AC204 构建的分析。仓库没有证据表明它们属于 DJI 对第三方承诺兼容的公开 SDK。

[看界面](SCREENS.md) · [安装与故障处理](../camera-backup/deploy/README.md) · [实机验证](../device-evidence/README.md) · [守护与版本恢复](../camera-backup/deploy/RECOVERY.md)

## 系统架构

图中后屏与后台分别由 systemd 管理，独立守护服务的启动流程见下文。后屏插件在原厂 GUI 进程内运行。传输由相机后台直接完成，手机或电脑退出管理台不会切断相机到 NAS 的传输。

```mermaid
flowchart TB
    subgraph GUI["后屏进程 · gui.service"]
        loader["原厂 GUI"] -->|读取私有配置副本| proxy["menu.so"]
        proxy -->|转发图片加载| original["原厂图片加载器"]
        proxy -->|注册 EW 回调| ui["原生页面和点击事件"]
        ui <-->|请求与状态快照| worker["插件工作线程"]
    end
    subgraph NAS["相机后台 · ac204-nas.service"]
        daemon["camerad"] --> archive["增量计划与内容核验"]
        daemon --> controls["Wi-Fi 与限时 SSH 管理"]
    end
    worker <-->|本地 Unix 套接字| daemon
    browser["手机或电脑"] <-->|短期 HTTPS 配对| daemon
    media["内置存储与 SD 卡"] --> archive
    archive <-->|上传与读回| target["NAS"]
```

## 点击备份后发生什么

```mermaid
sequenceDiagram
    participant U as 使用者
    participant G as 后屏 UI
    participant W as 插件工作线程
    participant C as camerad
    participant N as NAS
    U->>G: 点立即备份
    G->>G: 核对页面、按钮和当前任务
    G->>W: 提交操作
    W->>C: start
    C-->>W: 返回当前任务状态
    C->>C: 复核本地文件与目标成功记录
    alt 没有待传文件
        C-->>W: 查询结果为 empty，无需连接 NAS
    else 有待处理文件
        C->>N: 检查目标，按需上传和读回
        N-->>C: 返回数据或错误
        C->>C: 记录通过核验的文件
    end
    loop 页面可见时
        W->>C: 查询任务进度与首页状态
        C-->>W: 进度、待传数量或错误
        W-->>G: 更新本地快照
        G-->>U: 刷新状态与可用按钮
    end
```

图中省略了供电、拍摄状态检查和网络恢复。工作线程通过轮询获取进度，传输中就能更新页面。首次配置、网络授权、暂停和重试由各自状态决定。

以备份为例。第二屏有待传文件时，用户点「立即备份」。[快捷页](shortcut.inc)的 `device_page_backup` 记录点击，`shortcut_tick` 检查当前页、按钮和任务状态。[菜单逻辑](hub.inc)决定进入首次配置还是提交任务。[工作线程](job.c)把请求交给 [camerad](../camera-backup/cmd/camerad/control.go)。文件扫描、网络传输和核验都在后台完成。用户关掉页面后，已经启动的任务可以继续。

## 1. 原厂文件与运行副本

| 位置 | 作用与寿命 |
| --- | --- |
| `/usr/bin/dji_gui_on_disp0`、`/usr/lib/libgui_image_loader.so` | 校验原厂文件，直接运行原程序并转发图片加载调用 |
| `/etc/disp0_plugins_config.json` | 原厂插件配置原件。系统和其他进程继续看到原件 |
| `/data/ac204-nas/current` | 指向已安装发布目录的链接，跨重启保留 |
| `/run/ac204-nas-ui/` | 本次启动的插件、配置副本、状态文件及本地套接字。重启后重新准备 |
| `/run/systemd/system/gui.service.d/80-nas-ui.conf` | 本次加载的临时 systemd 规则。加载流程退出时尝试撤销 |
| `/etc/systemd/system/ac204-nas.service`、`/etc/init.post_boot.sh` | 持久部署安装后台单元。选择开机启动时还会写入项目管理的启动块 |

[部署管理器](../camera-backup/deploy/manage.py)的 `stage()` 校验发布清单并准备运行目录。[session.py](session.py) 的 `check()` 核对机型、三个原厂文件的摘要、服务身份、电量、媒体占用和已有覆盖规则。`config()` 要求图片加载入口唯一且仍指向预期原厂库，只在配置副本里更换该入口。

`start()` 先设 180 秒超时回退和 15 秒短救援，再通过 `BindReadOnlyPaths` 让新启动的后屏 GUI 在自己的挂载命名空间中读到副本。系统级临时规则撤销后，**当前进程仍持有私有挂载**。下一次单独重启 GUI 时，原厂配置会重新生效。开机启动后台、当前 GUI 已加载插件、菜单此刻正在显示，是三个独立状态。

### 正式版启动与回退

下图描述开机启动路径。安装或修复时，管理器直接请求受保护的加载。单独重启后台不会强制重载健康的菜单。

```mermaid
sequenceDiagram
    participant B as systemd
    participant M as 独立管理器
    participant P as 菜单守护
    participant S as 挂载与救援
    participant G as 原厂后屏
    B->>M: 开机启动块调用 boot
    M->>M: 检查事务、确认版本和服务文件
    M->>B: 启动后台，核对实际进程
    M->>P: 启动独立守护
    P->>P: 等待初始窗口，检查挂载、禁用与占用
    alt 已有健康菜单
        P->>P: 持续观察，不重启
    else 需要加载且条件满足
        P->>S: 获得维护租约并检查相机空闲
        S->>B: 先设短救援和超时回退，再应用单次规则
        B->>G: 使用私有配置启动一次
        S->>B: 确认新进程挂载后撤规则并恢复重启策略
        G-->>P: 提供进程身份、扫描计数和错误状态
        alt 健康检查通过
            P->>S: 保留菜单并取消本代定时器
        else 加载失败
            S->>B: 确认安全后恢复原厂进程
        end
    else 相机忙或处于息屏
        P->>P: 延后检查
    end
```

临时规则生效时短暂使用 `Restart=no`，避免坏插件在原厂约 100 毫秒的重启间隔内反复载入。独立救援按启动 ID 和操作代号核对归属。处于拍摄或回放中时保留待办，不能仅凭计时器超时重启正在使用的后屏。详见[按症状恢复](../camera-backup/deploy/README.md#按症状恢复)。

## 2. 插件代理与线程

[plugin.c](plugin.c) 的 `gui_image_loader_create` 先通过 `dlopen` 和 `dlsym` 调用原厂实现，原厂接口创建成功后才执行一次 `attach_extension()`。扩展会复核当前可执行文件，查找 GUI 服务和 `EwGuiRegisterUserEvent`，检查用户事件槽是否空闲。原厂加载器自身打不开时会返回错误，代理不能保证 GUI 仍然可用。

- **UI 线程**：`user_event()` 核对线程身份，等根对象创建后调用 [ui.c](ui.c) 的 `ac_ui_tick()`。约每 50 毫秒检查一次视图树。创建、挂接、移除控件都在这里进行。
- **工作线程**：`report_worker()` 通过 [job.c](job.c) 和 [wifi.c](wifi.c) 轮询私有套接字并更新状态快照。空闲时会降低写入频率，状态不变时可以跳过写入。
- **后台进程**：`camerad` 独立运行。菜单异常可能影响原厂 GUI，因为二者在同一进程内。不要用重启后台来修复菜单，后台停止钩子可能让网络回到热点模式。

## 3. 两个入口分别如何实现

### 系统设置中的「Wi-Fi / NAS」

[ui.c](ui.c) 中的 `inspect_menu()` 查找原厂设置页，验证尺寸、原始行数和列表加载回调。当前代码接受 29 或 32 项，实机记录覆盖 32 项。初始化期间出现的临时列表会被跳过。

`menu_load()` 在从零开始的索引 3 插入新行，位置紧跟「无线麦克风」。前面三行仍使用原索引。后面的行只在原厂加载回调执行期间临时减一，返回前恢复显示索引。这样「增广镜」等原功能仍会调用自己的处理函数。离开页面时，`detach_menu()` 只恢复仍由本项目占用的回调和行数。

### 下拉第二屏

[shortcut.inc](shortcut.inc) 检查原厂分页容器、存储页尺寸、父对象和滑动结束回调。通过 `CoreGroup__AddBehind` 将快捷页插在存储页之前，复用原厂滑动手势。顺序固定为 **常用控制 → 快捷备份 → 存储**。

早期版本滑到第三屏时会闪一下。原厂滑动结束回调按两页重新布局，先把内容拉回第二页。当前 `snap_dot()` 根据实际偏移量和分页步长更新指示点，避免滑动结束后再次移动页面。页面离开或宽度变化时撤销已接管的回调，移除新增对象。

### 详情页与工厂模式提示

[controls.inc](controls.inc) 定义文字、按钮和开关样式。[wifi_view.inc](wifi_view.inc)、[tools.inc](tools.inc) 和 [portrait.inc](portrait.inc) 负责网络、SSH、SMB 表单及竖屏布局。状态文字不提交备份。按钮的回调必须核对它实际所属的控件组，避免页面切换后处理旧事件。

预览页只在类型和父对象匹配时隐藏 `FactoryMode` 对应的文字控件。红字消失不能证明工程模式已关闭。前屏未做相同验收。

## 4. 如何判断接入是否成功

先按[当前部署手册](../camera-backup/deploy/README.md#只读检查)检查进程和映射，再实际打开两个入口。仅看到后台运行，不能证明 GUI 已接入。

| 现象 | 判断 |
| --- | --- |
| 系统中没有临时 drop-in，但菜单仍在 | 正常。当前进程已保留私有挂载 |
| `menu_attached=0` | 预览时可以为零，进入系统设置后再看 |
| `callback_ticks` 增长 | 回调正在进入，还需核对 PID、错误码、页面响应和返回路径 |
| GUI PID 已变，状态文件仍显示旧 PID | 旧快照不能说明新进程已加载菜单 |
| 备份正常，菜单消失 | 先查 GUI 是否独立重启，再看插件映射和定时器。保留原有网络连接 |

### 内部接口索引

这些名称用于从行为定位本仓库源码。涉及字段偏移、函数签名或回调所有权的代码必须按[已核对的固件构建](../device-evidence/COMPATIBILITY.md)复查。

| 行为 | 对应入口或符号 | 本仓库实现 | 适配时应核对 |
| --- | --- | --- | --- |
| 图片插件入口 | `gui_image_loader_create` | [代理](plugin.c) · [配置副本](session.py) | 唯一入口、原厂库路径、返回接口 |
| 注册 UI 更新 | `get_gui_service_handle`、`EwGuiRegisterUserEvent` | [attach_extension](plugin.c) | 事件槽是否已占用、回调线程是否一致 |
| 查找和创建控件 | `CoreGroup_FindNextView`、`EwNewObjectIndirect` | [对象遍历与控件创建](ui.c) | 类型、父对象、控件寿命 |
| 加载设置列表 | `CameraCtrlCameraSettingPage_OnLoadItem` | [inspect_menu / menu_load](ui.c) | 原行数、插入点和回调是否仍归本项目 |
| 插入快捷页 | `CoreGroup__AddBehind` | [shortcut_tick](shortcut.inc) | 原厂容器、存储页归属、横竖屏尺寸 |
| 结束滑动 | `CameraCtrlCameraCtrlPage_UpdateCurrentDot`、`CameraCtrlDotStyleScrollBar_OnSetCurrentPage` | [swap_snap / snap_dot](shortcut.inc) | 页码与偏移一致，退出时恢复原回调 |
| 提交点击 | `WidgetsListItem_OnSetOnPressSlot` | [make_hit](ui.c) · [控件测试](test_controls.c) | 区分说明文字和按钮，忽略旧页面事件 |
| 隐藏工厂模式文字 | `CoreGroup__OnSetVisible` | [find_three](ui.c) | 只作用于预览页指定的文字对象 |

## 5. 维护与固件适配

[AlliotTech/action-control 的原生 GUI 实现](https://github.com/AlliotTech/action-control/tree/b888a66adebdf6c65649efc074ff6867782756b4/native/gui) 为插件代理、EW 接入和后屏读回提供了参考，保留 [MIT 许可](LICENSE.AlliotTech)。本项目对照原厂插件清单、可用符号及界面行为确认调用关系。列表索引、对象布局和回调签名属于该构建的内部约定。

遇到新固件时，先保留原厂界面。不能只更新摘要就宣称兼容。

1. 分别记录 GUI、插件配置和原厂图片加载器的版本差异。确认 [部署校验](../camera-backup/deploy/manage.py)、[会话校验](session.py) 和 [进程内校验](plugin.c) 一致。
2. 复核 [gui.h](gui.h) 的类型和调用约定、`ac_ui_prepare()` 使用的符号、视图父子关系、列表行数及回调所有权。未确认的页面保持原样。
3. 先跑[本地控件测试](test_controls.c)，再在有独立恢复通道的空闲测试机上验证原厂预览、两个入口、邻近列表项、双向翻页、返回、横竖屏、退出与回退。再单独测拍摄共存和冷启动。
4. 记录具体构建和验证边界。试验版支持合成触摸，真实后端可能执行对应命令。使用隔离测试数据，逐步确认当前页面，避免误切网络或启动真实任务。

启动期重试、运行中观察和紧急恢复见[恢复机制](../camera-backup/deploy/RECOVERY.md)。原厂 GUI 独立重启后，守护会报告菜单缺失，确认空闲后可执行 `--repair`。
