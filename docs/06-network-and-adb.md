# Wi-Fi 与无线 ADB 调研

本文保留早期联网实验。日常连接请使用[机身网络菜单](../wireless/camera-gui/WIFI.md)。后台已实现 STA 与原厂热点切换，运行期间不要同时手动启动第二套网络进程。无线 ADB 与机身 SSH 是不同的连接方式。

## 已确认组件

系统存在：

- `wlan0` 与对应的 802.11 PHY；
- `wpa_supplicant`：STA 客户端模式；
- `hostapd`：AP/热点模式；
- DHCP 客户端；
- DJI 自有的 `dji_network` 服务。

当前协调逻辑见[网络适配脚本](../wireless/camera-backup/network.py)和[后台网络管理](../wireless/camera-backup/cmd/camerad/wifi.go)。

## 临时 STA 验证流程

凭据只写入设备 `/tmp`，不写入仓库或命令记录：

1. 使用 `wpa_passphrase` 在设备上生成权限为 `0600` 的临时配置。
2. 启用 `wlan0`。
3. 用 `wpa_supplicant` 关联测试网络。
4. 通过驱动状态或 `wpa_cli status` 确认关联。
5. 运行 DHCP 客户端获取地址。
6. 验证网关、NAS 和 DNS 可达性。
7. 测试完成后停止临时进程并删除配置；或直接重启使 `/tmp` 清空。

不要把真实 SSID/PSK 写进 shell 脚本、Git 历史或截图。

## 早期实验结果

设备成功以 STA 模式关联 5 GHz WPA2 网络并取得 IPv4/IPv6 地址，说明家庭 Wi-Fi
和后续 NAS 同步路线可行。

## 无线 ADB 的现状

FACTORY 模式下观察到 `adbd` 监听 TCP 5555，普通 TCP 探测可以访问该端口。
但标准 ADB 协议握手会导致当前 `adbd` 重启；执行临时 `adb tcpip 5555` 后也未完成
无线 transport 建立。因此目前结论是：

- TCP 监听能力存在；
- 无线 ADB 尚未验证成功；
- 不能仅凭端口开放就宣称无线调试可用。

后续应在保留 USB 恢复路径的前提下检查 `adbd` 启动参数、认证配置和日志。TCP
5555 提供 root shell 时风险很高，只能在可信家庭网络使用，并应通过防火墙限制
来源地址。
