# Action5 Pro Lab

**Action5 Pro Lab** 面向 DJI Osmo Action 5 Pro（AC204），涵盖设备备份与恢复、家庭 Wi-Fi、NAS 备份、原生后屏菜单和网页管理。充电转码仍在规划中。

## 无线备份与相机管理（实验版）

支持通过已授权的 [USB ADB 安装工具](wireless/camera-backup/deploy/USB.md)或已有 SSH 维护通道交付同一份扩展包。更新前用 `--plan` 查看是否需要重启后屏。已在单台 AC204 通过 SSH 验证升级、兼容版本切换与菜单修复。通过 USB 在真机安装和冷启动尚待验收。

| 使用场景 | 文档 |
| --- | --- |
| 安装或使用相机 | [首次安装前检查](wireless/camera-backup/deploy/FIRST_INSTALL.md) · [安装与升级](wireless/camera-backup/deploy/README.md) · [机身操作](wireless/camera-gui/MANAGEMENT.md) · [网页管理](wireless/camera-web/README.md) |
| 菜单消失或升级异常 | [当前可用的排查与恢复](wireless/camera-backup/deploy/README.md#只读检查) · [守护与版本恢复](wireless/camera-backup/deploy/RECOVERY.md) |
| 理解源码 | [无线模块入口](wireless/README.md) · [整体架构](docs/08-project-roadmap.md) · [原厂 GUI 接入原理](wireless/camera-gui/ARCHITECTURE.md) · [增量备份](wireless/camera-backup/README.md) |
| 了解测试覆盖 | [固件兼容性](wireless/device-evidence/COMPATIBILITY.md) · [实机结果和未验证项](wireless/device-evidence/README.md) |

**仅适用于已有管理员访问且固件匹配的 AC204。** 已有单机安装、升级和备份实测，尚未完成全流程验收。网页遥控拍摄、真实原片删除、物理断电恢复、SD 热插拔、自动关机和长期运行仍待验证。请先用测试素材。备份不会自动删除原片，网页另有需要明确确认的单文件永久删除功能。

无线模块的命令从 `wireless/` 目录执行。仓库根目录的 EDL 工具用于设备研究和分区备份，日常安装和恢复菜单无需运行。

本项目只支持 Action 5 Pro，不是 DJI Action 系列或 QCS8550 设备的通用项目。
Action 4、其他 Action 型号、Pocket 系列以及其他厂商设备均不在支持范围内。

仓库的目标是记录**方法和证据链**，不是分发刷机包。仓库不包含：

- 原厂或修改后的固件、ABL、boot、devinfo、GPT 镜像；
- Firehose programmer/loader 本体；
- 设备序列号、USB 唯一标识和设备绑定哈希；
- 真实 Wi-Fi 名称、NAS 账号、局域网地址、密钥或个人文件；
- 本机使用的设备绑定写入工具。

### 界面预览

从相机顶部下滑，向左滑一次进入快捷备份。首次使用时，按提示连接 Wi-Fi 并设置 NAS。接电并停止拍摄后，点「立即备份」。下次只传新增、变化或未传完的文件。清卡前请先在网页核验。

| 快捷备份 · 本地预览 | 备份设置 · 后屏实机截图 |
| --- | --- |
| ![待备份数量和立即备份按钮](wireless/camera-gui/screens/preview-quick-new.png) | ![接电备份、完成后动作和素材范围](wireless/camera-gui/screens/backup.png) |

<details>
<summary>查看竖屏实机截图与 SSH 登录界面（示例数据）</summary>

| 首次设置 | 选择备份目标 | 开启 SSH |
| --- | --- | --- |
| ![首次设置](wireless/camera-gui/screens/portrait-first.png) | ![手机扫码或相机设置](wireless/camera-gui/screens/portrait-target.png) | ![SSH 开启前的说明](wireless/camera-gui/screens/portrait-ssh-off.png) |

</details>

**网页管理台**截图来自当前内嵌网页包，使用模拟数据。实机截图来自早前的 AC204 测试，已[逐组核对来源和适用范围](wireless/camera-gui/SCREENS.md#截图来源与复核)。

<table>
<tr><th>电脑端</th><th>手机端</th></tr>
<tr>
<td width="79%"><a href="wireless/camera-web/screens/desktop.png"><img src="wireless/camera-web/screens/desktop.png" alt="电脑端管理台首页"></a></td>
<td width="21%"><a href="wireless/camera-web/screens/phone.png"><img src="wireless/camera-web/screens/phone.png" alt="手机端管理台首页"></a></td>
</tr>
</table>

[更多机身截图与预览](wireless/camera-gui/SCREENS.md) · [网页配对](wireless/camera-web/screens/pair.png) · [网络管理](wireless/camera-web/screens/network.png) · [相机控制](wireless/camera-web/screens/camera.png) · [素材选择](wireless/camera-web/screens/media.png) · [网页设置](wireless/camera-web/screens/settings.png)

## 已验证结论

- 设备基于 QCS8550/SM8550 平台，运行定制嵌入式 Linux，而非 Android 用户空间。
- 存储采用 A/B 槽；槽位必须从当前设备读取，不能按教程或分区名猜测。
- 实验机启动时活动槽为 B；A 槽保持原样作为恢复路径。这只是一次实机结论，不能套用到其他设备。
- FACTORY ABL 与工程状态组合可启动 FACTORY 模式并提供 root ADB。
- 系统包含 `wpa_supplicant`、`hostapd` 和 DHCP 客户端，硬件支持 STA/AP。
- 设备的 Linux 可见内存少于物理内存，主要原因是相机流水线等预留内存。

## 设备研究与恢复文档

1. [范围、安全边界与脱敏规则](docs/01-scope-and-safety.md)
2. [进入 9008 与只读备份](docs/02-edl-backup.md)
3. [A/B 槽的判断方法](docs/03-ab-slots.md)
4. [FACTORY 模式实验与恢复顺序](docs/04-factory-mode.md)
5. [CPU、内存、闪存等硬件信息采集](docs/05-hardware-inventory.md)
6. [Wi-Fi 与无线 ADB 调研](docs/06-network-and-adb.md)
7. [故障恢复清单](docs/07-recovery-runbook.md)
8. [项目边界、架构与路线图](docs/08-project-roadmap.md)
9. [解锁改动的字节级记录](docs/09-unlock-diff.md)
10. [参考资料与来源说明](REFERENCES.md)
11. [第三方工具与二进制说明](THIRD_PARTY.md)

## 仓库中的工具

`action5_edl.py` 是只读包装器，只允许以下 EDL 操作：

- `printgpt`：显示 GPT；
- `gpt`：导出 GPT 元数据；
- `rl`：按分区读取；
- `rs`：按明确扇区范围读取。

它拒绝写入、擦除、切槽和复位命令。所有输出默认进入已被 Git 忽略的本地目录。
EDL 客户端、Firehose programmer 和 FACTORY ABL 均为仓库外部输入，详见
`THIRD_PARTY.md`。

```bash
python3 action5_edl.py doctor \
  --edl-script <EDL_REPO>/edl.py \
  --loader <LOCAL_FIREHOSE_PROGRAMMER> \
  --python <VENV_PYTHON>

python3 action5_edl.py scan \
  --edl-script <EDL_REPO>/edl.py \
  --loader <LOCAL_FIREHOSE_PROGRAMMER> \
  --python <VENV_PYTHON>

python3 action5_edl.py backup \
  --edl-script <EDL_REPO>/edl.py \
  --loader <LOCAL_FIREHOSE_PROGRAMMER> \
  --python <VENV_PYTHON>
```

## 只读 EDL 工具测试

```bash
python3 -m unittest discover -s tests -v
python3 -m py_compile action5_edl.py
```

## 重要提醒

9008 能绕过正常系统读取底层存储，也能在使用错误命令时破坏启动链。本文档不是通用刷机包：不同固件版本、硬件批次和活动槽可能不同。执行任何写入前，必须重新读取当前设备 GPT、完整备份目标分区、计算哈希并准备经过验证的恢复路径。
