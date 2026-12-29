# 后屏菜单如何接入原厂 GUI

**当前实现使用插件代理和进程内回调 Hook。** DJI 的后屏程序本身会加载图片插件，项目借这个入口注册 Embedded Wizard（EW）界面回调，再接入设置列表和下拉分页。这里用到的符号、对象布局和回调槽均来自特定 AC204 构建的分析。仓库没有证据表明它们属于 DJI 对第三方承诺兼容的公开 SDK。

[看界面](SCREENS.md) · [安装与故障处理](../camera-backup/deploy/README.md) · [实机验证](../device-evidence/README.md) · [待实施的恢复设计](../camera-backup/deploy/RECOVERY.md)

## 从配置文件到一次点击

```text
原厂 gui.service（后屏进程）
  └─ 读取仅对本进程可见的插件配置副本
      └─ menu.so 导出 gui_image_loader_create
          ├─ 调用原厂 libgui_image_loader.so，交回原图片接口
          └─ 注册 EW 回调
              ├─ UI 线程维护设置项、下拉第二屏和详情页
              └─ 后台线程读状态、提交操作
                         │
              /run/ac204-nas-ui/backup.sock
                         │
            camerad（独立的相机后台进程）
              ├─ 网络、SSH、备份任务
              └─ 机身发起配对后提供 HTTPS 管理台
```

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

`start()` 先设 180 秒回退定时器，再通过 `BindReadOnlyPaths` 让新启动的后屏 GUI 在自己的挂载命名空间中读到副本。系统级临时规则撤销后，**当前进程仍持有私有挂载**。下一次单独重启 GUI 时，原厂配置会重新生效。开机启动后台、当前 GUI 已加载插件、菜单此刻正在显示，是三个独立状态。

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

## 5. 维护与固件适配

[AlliotTech/action-control 的原生 GUI 实现](https://github.com/AlliotTech/action-control/tree/b888a66adebdf6c65649efc074ff6867782756b4/native/gui) 为插件代理、EW 接入和后屏读回提供了参考，保留 [MIT 许可](LICENSE.AlliotTech)。本项目对照原厂插件清单、可用符号及界面行为确认调用关系。列表索引、对象布局和回调签名属于该构建的内部约定。

遇到新固件时，先保留原厂界面。不能只更新摘要就宣称兼容。

1. 分别记录 GUI、插件配置和原厂图片加载器的版本差异。确认 [部署校验](../camera-backup/deploy/manage.py)、[会话校验](session.py) 和 [进程内校验](plugin.c) 一致。
2. 复核 [gui.h](gui.h) 的类型和调用约定、`ac_ui_prepare()` 使用的符号、视图父子关系、列表行数及回调所有权。未确认的页面保持原样。
3. 先跑[本地控件测试](test_controls.c)，再在有独立恢复通道的空闲测试机上验证原厂预览、两个入口、邻近列表项、双向翻页、返回、横竖屏、退出与回退。再单独测拍摄共存和冷启动。
4. 记录具体构建和验证边界。试验版支持合成触摸，真实后端可能执行对应命令。使用隔离测试数据，逐步确认当前页面，避免误切网络或启动真实任务。

当前版本没有持续的菜单守护。独立救援、跨启动熔断和升级事务见[恢复设计](../camera-backup/deploy/RECOVERY.md)，均待实现。
