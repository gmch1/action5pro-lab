import { createContext, useContext } from "react";
export const App = createContext(null);
export const useApp = () => useContext(App);
export const size = (n) => {
  if (!Number.isFinite(n) || n < 0) return "—";
  const u = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  while (n >= 1000 && i < 4) {
    i++;
    n /= 1000;
  }
  return n.toFixed(i && n < 100 ? 1 : 0) + " " + u[i];
};
export const stamp = (n) =>
  n ? new Date(n * 1000).toLocaleString("sv-SE").slice(0, 16) : "—";
export const clock = (n) =>
  [Math.floor(n / 60), Math.floor(n % 60)]
    .map((x) => String(x).padStart(2, "0"))
    .join(":");
export function download(file, data) {
  const a = document.createElement("a"),
    url = URL.createObjectURL(
      new Blob([JSON.stringify(data, null, 2)], { type: "application/json" }),
    );
  a.href = url;
  a.download = file + ".json";
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 2000);
}
export const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
export const isAudit = (v) => v.Trigger?.startsWith("audit");
export const active = (v) =>
  ["scan", "upload", "verify", "recheck"].includes(v.Phase);
export const paused = (v) => ["paused", "cleanup_failed"].includes(v.Phase);
export const busy = (v) =>
  active(v) ||
  [
    "connecting",
    "stopping",
    "restoring",
    "validating",
    "countdown",
    "powerdown",
  ].includes(v.Phase);
const labels = {
  idle: ["准备就绪", "Ready"],
  pairing: ["已连接", "Connected"],
  previous: ["上次已核验", "Last backup verified"],
  verified: ["已核验", "Verified"],
  empty: ["没有可备份的文件", "No files to back up"],
  paused: ["已暂停", "Paused"],
  cancelled: ["已取消", "Cancelled"],
  scan: ["正在检查文件", "Scanning"],
  upload: ["正在上传", "Uploading"],
  verify: ["正在核对文件", "Verifying"],
  recheck: ["正在复查", "Checking"],
  connecting: ["正在连接 NAS", "Connecting to NAS"],
  validating: ["正在测试连接", "Testing connection"],
  checked: ["连接正常", "Connection tested"],
  configured: ["设置已保存", "Saved"],
  stopping: ["正在停止", "Stopping"],
  restoring: ["正在恢复热点", "Restoring hotspot"],
  countdown: ["即将开始", "Starting soon"],
  powerdown: ["即将关机", "Shutting down"],
  hot: ["请等相机降温", "Let the camera cool"],
  low: ["请先充电", "Charge the camera"],
  power: ["请接上电源", "Connect power"],
  deferred: ["相机正忙，请稍后再试", "Camera busy, try again later"],
  shooting: ["请先停止拍摄或退出回放", "Stop recording or playback first"],
  changed: [
    "素材有变化，请等 30 秒再试。",
    "Files changed. Wait 30 seconds and try again.",
  ],
  network: ["请连接允许备份的 Wi-Fi", "Join an approved network"],
  unconfigured: ["请先设置备份位置", "Choose a destination first"],
  unreachable: ["连不上 NAS，请检查 IP", "Check the NAS address"],
  share: ["找不到共享文件夹", "Share unavailable"],
  auth: ["请检查用户名和密码", "Check your username and password"],
  permission: ["NAS 账号没有写入权限", "NAS write access required"],
  full: ["NAS 空间不足", "NAS full"],
  storage: ["请检查相机存储和 SD 卡", "Check camera storage and SD card"],
  conflict: ["同名文件内容不同，未覆盖", "Name conflict, no overwrite"],
  mismatch: ["内容不同，请保留原片", "Mismatch, keep the originals"],
  interrupted: ["上次备份中断", "Interrupted"],
  save_failed: ["保存失败，请检查存储", "Could not save"],
  restore_failed: ["相机热点恢复失败", "Hotspot recovery failed"],
  cleanup_failed: [
    "清理失败，可再次取消",
    "Cleanup failed, retry cancellation",
  ],
  failed: ["未完成，请重试", "Incomplete, try again"],
  missing: ["NAS 上没有", "Missing on NAS"],
  no_details: ["暂时无法读取文件详情。", "File details unavailable."],
  pending: ["待备份", "Pending"],
};
export const describe = (t, key) =>
  t(...(labels[key] || ["未完成", "Incomplete"]));
export const trigger = (t, key) =>
  t(
    ...({
      audit: ["检查备份", "Audit"],
      auditall: ["清卡前检查", "Full audit"],
      auditcard: ["检查相机和 SD 卡", "Camera and SD audit"],
      charge: ["接电备份", "On power"],
      selected: ["所选文件", "Selection"],
      newmedia: ["新增文件", "New files"],
      retry: ["自动重试", "Retry"],
      shutdown: ["关机前", "Shutdown"],
      resume: ["继续备份", "Resume"],
      discard: ["清理进度", "Cleanup"],
    }[key] || ["手动备份", "Manual backup"]),
  );
