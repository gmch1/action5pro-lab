# Action 5 Pro 只读观测

首次实验要确认相机在不同操作下实际报告了什么。脚本只读本机状态，不发起 Wi-Fi 连接、不打开素材内容、不安装服务，也不操作相机界面。已通过 SSH 完成[实机基础采样](../device-evidence/README.md)，切网实验仍需独立观测通道。

## 采集

先在仓库根目录执行 `cd wireless`。需要相机已有可用的 USB ADB 和 Python 3.10 标准库。显式指定目标相机，避免切换 Wi-Fi 时丢失采样通道。脚本会先核对 `/build.prop` 的机型，型号不符或文件不可读时退出。

```bash
# 将 CAMERA_SERIAL 设为当次实验目标相机的 ADB 序列号
: "${CAMERA_SERIAL:?请指定 Action 5 Pro 的序列号}"
mkdir -p artifacts/probe
run_dir=$(mktemp -d artifacts/probe/run.XXXXXXXX)
adb -s "$CAMERA_SERIAL" shell -T 'python3 -I -B -u - --samples 30 --interval 3' \
  < device-probe/probe.py > "$run_dir/timeline.jsonl"
```

第一轮保持相机空闲。第二轮使用新目录，按[实验记录模板](../device-evidence/README.md)标注实际动作。每条样本使用采集开始后的毫秒数。采样耗时超过间隔时不会补造缺失的点。单个命令超时为 2 秒。退出异常、序号不连续或行数不足时，记录为采样中断。USB 连接可能改变充电、休眠及媒体挂载行为，不能据此推断未插线表现。

只在相机空闲且需要核对媒体布局时额外采一次，限单次扫描。

```bash
adb -s "$CAMERA_SERIAL" shell -T 'python3 -I -B -u - --media' \
  < device-probe/probe.py > "$run_dir/media.jsonl"
```

## 如何读记录

- 每行是一个 JSON 对象。版本为 `schema=1`，`seq` 从 0 开始。命令缺失、超时或输出未知时保留 `null`。没有任何字段能直接触发正式备份。
- `wifi.mode` 是 AP 或 managed。后者还要区分关联成功和取得地址。即使两者均为真，也不能证明连接到了指定家庭网络或 NAS。脚本只解析固定接口 wlan0，不输出 SSID、MAC 或 IP。
- `power` 保留各供电节点报告的类型、状态、容量、外部电源在线值和温度原值。不输出节点名称。先与屏幕及插拔动作对照，再决定温度单位和充电判据。节点顺序不保证跨次一致。
- `storage` 分开记录内置和 SD。挂载表无该路径、DCIM 缺失、空目录、不可读各有不同含义。只匹配 `/mnt/media_rw/emulated` 和 `/mnt/media_rw/sd` 这两个路径，不能判断卡的身份。正式备份服务会[另外识别挂载设备和卡标识](../camera-backup/README.md#任务范围)。
- `--media` 按“相对 DCIM 的目录深度 / 命名样式 / 扩展名类别”计数。只看 DCIM 及向下两层，每个存储最多检查 10000 个目录项，不跟随目录内符号链接。遇到更深目录、读错、数量上限时标记 `partial` 或 `limit`。未识别类别归入 `other`。即使 `ok` 也只代表遍历完成，无法证明素材已停止写入。
- Mimo 重连、拍摄是否成功、录像回放、休眠和物理按键响应均需另记。脚本不能替代这些验收。仅提交复核后的匿名摘要，原始输出留在被忽略的 `artifacts/`。

## 离线检查

```bash
python3 -B -m unittest discover -s device-probe -v
```

测试使用临时目录和模拟命令输出，不访问相机。
