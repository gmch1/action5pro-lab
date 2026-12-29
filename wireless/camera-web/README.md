# Action 5 Pro 相机管理

[电脑首页](screens/desktop.png) · [手机首页](screens/phone.png) · [相机控制](screens/camera.png) · [素材](screens/media.png) · [录像设置](screens/settings.png)

以上截图使用浏览器测试数据。相机图案是插画，不显示实时取景。实际状态和操作由相机上的 Go 服务提供。

## 连接

相机和浏览器需接入同一可信网络。从后屏打开「系统设置 → Wi-Fi / NAS → 备份目标 → 手机扫码设置」。首次使用也可以直接从下拉第二屏点「设置备份」。

- 手机扫描二维码。
- 电脑在浏览器输入后屏显示的完整地址，例如 `https://192.0.2.10:9443`，再输入后屏的 8 位 PIN。使用本次连接的实际 IP。
- 相机使用临时自签名证书。核对浏览器显示的 SHA-256 指纹与后屏前 12 位一致后再输入凭据。二维码、配对码及其截图均须保密。

会话从机身生成二维码起持续 3 分钟。PIN 成功后失效，连续失败 5 次后停止受理。要生成新码，先关闭旧配对，再打开设置。网页退出只清除当前页面的会话，要断开全部客户端请在机身关闭配对。保存配置会关闭本次连接，测试结果在后屏查看。

## 同时使用电脑和手机

两端可以查看同一任务。操作前网页会核对最新任务，避免旧页面上的取消或暂停影响刚启动的新备份。如果提示任务已改变，先核对当前状态再操作。删除确认和提前停止短录像只在发起操作的页面有效，刷新页面后需要重新检查文件。请勿把已配对的页面交给其他人。

在「网络」关闭某个 Wi-Fi 的备份权限后，保存普通设置不会重新授权。要恢复备份，请在「网络」找到该 Wi-Fi，点「允许备份」。另一端修改网络设置后，网页会刷新相关字段并保留其他草稿。

## 相机控制

「相机」显示拍摄状态、电池、温度、内置存储和 SD 卡空间。手动切换模式后点「刷新」。短录像沿用机身设置，可选 5、10、15 秒。需要接电、录像待机、无已挂载的 SD 卡、至少 1 GiB 内置剩余空间、满足电量和温度要求，且当前配对剩余时间充足。备份或其他操作占用时不能开拍。网页只能提前结束本次网页发起的短录像，其他录像由机身控制。关闭浏览器不保证立即停止，请用「停止短录像」或实体快门。切勿在未获允许时拍摄。

## 构建

使用 Next.js Pages Router、React 和 Lucide 图标。开发机验证环境为 Node.js 24、npm 11、Python 3。在 `wireless/` 目录执行以下命令，生成中英文静态入口与本地资源包。

```sh
cd camera-web
npm ci
npm run build
```

构建结束后，`pack.py` 将导出文件写入 [site.zip](../camera-backup/cmd/camerad/site.zip)。该文件随源码提交，Go 构建时通过 go:embed 嵌入。相机不需要 Node、外部 CDN 或常驻前端服务器。页面修改后请一起提交资源包，并按[安装流程](../camera-backup/deploy/README.md)重建和部署。

本地开发使用 `npm run dev`，只提供界面，设备接口需要配对。前端测试使用打包后的真实静态资源和模拟设备接口，避免误操作设备。重新回到 `wireless/` 目录运行以下命令。浏览器测试需要 Python Playwright 和 Chromium，可通过 CHROMIUM 指定浏览器路径。

```sh
python3 -B -m unittest discover -s camera-backup
(cd camera-backup && go test -race ./...)
```

[配对和接口](../camera-backup/cmd/camerad/pair.go) · [短录像控制](../camera-backup/cmd/camerad/camera.go) · [设备端状态与拍摄](../camera-backup/camera_state.py) · [使用指南](../camera-gui/MANAGEMENT.md)
