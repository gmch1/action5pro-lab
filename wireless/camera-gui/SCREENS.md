# 后屏界面

[网页管理台截图](../camera-web/README.md) · [机身操作](MANAGEMENT.md) · [实机验证范围](../device-evidence/README.md)

## 下拉第二屏

下列为本地预览，使用界面代码中的布局和示例数据。字体、图标与真机会有差异。左侧文字显示当前状态，右侧黄色按钮执行操作。

| 没有新文件 | 有文件待备份 |
| --- | --- |
| ![没有新文件](screens/preview-quick.png) | ![待备份](screens/preview-quick-new.png) |
| 首次设置 | 正在上传 |
| ![首次设置](screens/preview-quick-setup.png) | ![进度和暂停](screens/preview-quick-upload.png) |

[首次选择备份目标](screens/preview-target.png)

## SSH

下列为本地预览，使用示例地址和无效密码。关闭时只显示用途和开启按钮，开启后才显示登录命令和一次性密码。

| 关闭 | 开启 |
| --- | --- |
| ![开启 SSH](screens/preview-ssh-off.png) | ![查看连接信息](screens/preview-ssh-on.png) |

## 后屏试验版截图

以下图片从相机读取。无线网络和首次设置使用模拟数据。截图拍摄后又调整了热点切换确认和备份按钮的触摸处理，备份按钮已在下方竖屏试验版复测。未在真机再次执行热点切换。

| 系统设置 | 备份设置 |
| --- | --- |
| ![系统设置](screens/home.png) | ![备份设置](screens/backup.png) |
| 无线网络 | 首次设置 |
| ![无线网络](screens/wifi-example.png) | ![首次设置](screens/first-use.png) |

## 竖屏实机截图

AC204 后屏试验版使用模拟触摸。首次配置、网络名、文件数量和 SSH 开启状态使用示例数据，图中地址和密码不能用于登录。已验证点击「设置备份」进入目标配置页。

| 首次使用 | 备份目标 | 确认网络 |
| --- | --- | --- |
| ![首次使用](screens/portrait-first.png) | ![备份目标](screens/portrait-target.png) | ![确认网络](screens/portrait-trust.png) |
| 有文件待备份 | SSH 关闭 | SSH 开启示例 |
| ![待备份](screens/portrait-pending.png) | ![SSH 关闭](screens/portrait-ssh-off.png) | ![SSH 开启](screens/portrait-ssh-example.png) |

## 截图来源与复核

2026-12-30 按当前源码复核。机身和网页用不同的示例场景，文件数、连接状态和上传速度仅用于说明界面。真机图片来自早前的 AC204 后屏测试，本轮未在正式版上重新拍摄。

| 图片 | 来源 | 能说明什么 |
| --- | --- | --- |
| 7 张横屏预览 | [本地工具](../tools/preview.c)调用当前绘制函数，Chromium 代画系统控件 | 快捷备份的 4 个状态、目标选择和 SSH 开关的布局与文案 |
| 8 张网页截图 | [浏览器测试](../camera-backup/test_phone.py)直接加载当前 `site.zip`，模拟相机接口 | 配对、电脑与手机首页、无新文件、选片、相机、网络和设置 |
| [系统设置入口](screens/settings.png)、[第三屏存储](screens/third.png) | 机身截图收录于 `e44c72c` | 原厂存储页和扩展入口的位置 |
| 横屏设置及引导 4 张 | 机身截图收录于 `e0f39ba` | 设置层级、无线网络与首次设置 |
| 竖屏 6 张 | 机身截图收录于 `25c55f4` | 竖屏试验版的引导、待备份和 SSH 界面 |

从 `wireless/` 目录运行 `python3 -B tools/screens.py`，只需 Python 标准库。工具核对[已复核的文件摘要](../device-evidence/screens.json)、图片尺寸和文档引用。检查能发现受跟踪的源码、网页包、图片发生变化，不能代替真机验收或判断文案是否准确。

重新生成本地预览和网页截图时，需要 Linux、C 编译器、Node.js、npm、Noto Sans CJK SC 字体以及安装了 Playwright 和 Chromium 的 Python 环境。可用环境变量 `CHROMIUM` 指定浏览器路径。

```sh
(cd camera-web && npm ci)
python3 -B tools/screens.py --write
python3 -B tools/screens.py
```

生成器在临时目录构建网页并运行浏览器测试，成功后才更新网页包、预览图、网页截图和索引。它不会连接相机或覆盖真机图。若机身界面源码或真机图片变化，请逐页比对、更新不符的图片和本页来源，确认无真实网络、账号、密钥和有效配对信息后，使用 `--write --accept-hardware` 记录复核。提交前仍需查看图片差异。
