# DJI Osmo Action 5 Pro 无线备份与相机管理

适用于已取得管理员权限且固件指纹匹配的 AC204。第三方实验项目，非 DJI 官方功能。使用前请另存重要素材。**发布版整体未完成实机验收，尤其不要仅凭网页状态清卡。**

- [从机身或浏览器开始](camera-gui/MANAGEMENT.md) · [Wi-Fi](camera-gui/WIFI.md) · [安装、回滚与卸载](camera-backup/deploy/README.md)
- [后屏插件](camera-gui/README.md) · [Go 备份服务](camera-backup/README.md) · [Next.js 管理台](camera-web/README.md) · [只读观测](device-probe/README.md)
- [机身截图与预览](camera-gui/SCREENS.md) · [电脑端截图](camera-web/screens/desktop.png) · [手机端截图](camera-web/screens/phone.png)
- [已验证与未验证清单](device-evidence/README.md)

## 发布范围

提供当前管理台、相机服务、后屏插件及相关测试源码。不包含设备凭据、原片、固件、旧原型、解包分析脚本或私人实验环境。网页截图使用模拟数据。文档中的示例地址需要换成自己的设备地址。部署必须显式指定目标相机。

配对窗口内的客户端可以操作设备，请只在可信网络使用。口令等配置以明文存储于相机管理员目录，不要上传运行时目录。自动上传、关机、通知等选项请在了解风险后自行开启。
