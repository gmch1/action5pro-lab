# 固件兼容性与识别

**当前只确认一台 AC204 的后屏构建。** 尚未建立 DJI 设置页显示的固件版本号与这些文件摘要的对应关系。下表使用原厂文件内容标识构建，不能用产品型号、发布日期或项目的 release 目录名代替。

| 机型或构建 | 判断 | 已验证范围 |
| --- | --- | --- |
| AC204，以下三个文件均匹配 | 已有实机记录，继续检查其他组件 | 后屏安装升级、设置列表 32 项、横竖屏模拟触摸、部分备份与 SSH 测试 |
| AC204，任一文件不同或无法读取 | 停止部署，等待适配 | 无兼容性结论。代码接受 29 项列表也不代表已有该布局的实机记录 |
| 其他机型 | 不支持 | 不复用本项目布局或部署脚本 |

## 只读核对

下列是原厂程序及配置文件的 SHA-256，与 [session.py 的 HASHES](../camera-gui/session.py) 对应。它们用于识别这一构建，不包含设备私钥、序列号或分区备份。

| 相机上的原厂文件 | SHA-256 |
| --- | --- |
| `/usr/bin/dji_gui_on_disp0` | `30eb933b1c2315984e150885124d277c13c1cef3194ba6c08cb3d4d1f6656db1` |
| `/usr/lib/libgui_image_loader.so` | `4774cc379c3cdbcc11242b7bde1b7490f3061c11c09ed79f05e2f0afd7c53c82` |
| `/etc/disp0_plugins_config.json` | `b196b2bd7415a2c4a4970a9292aac7e3b5b01e7f822aad4098aceed2ba6a41cf` |

在相机普通维护 shell 中运行。使用系统看到的配置原件，不能用 GUI 私有挂载中的运行副本做对比。

```sh
grep -x 'ro.product.name=qcs8550_ac204' /build.prop
sha256sum /usr/bin/dji_gui_on_disp0 /usr/lib/libgui_image_loader.so /etc/disp0_plugins_config.json
```

三个文件匹配仅覆盖后屏入口。拍摄状态、网络、电源和可选 SSH 还有各自的校验。具体指纹以对应版本的 [camera_state.py](../camera-backup/camera_state.py)、[network.py](../camera-backup/network.py)、[power.py](../camera-backup/power.py) 和 [prepare_ssh.py](../camera-backup/deploy/prepare_ssh.py) 为准。

## 增加兼容记录

新固件先记录公开版本号、三份摘要和测试所用项目提交。复核[内部接口和对象布局](../camera-gui/ARCHITECTURE.md#内部接口索引)，在可恢复的测试机上分别验证原厂功能、菜单进入与退出、后台通信及回退。将实测和未测项写入[验证清单](README.md)。仅替换摘要不能证明兼容。
