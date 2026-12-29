import { useEffect, useState } from "react";
import {
  BatteryCharging,
  Battery,
  Wifi,
  Thermometer,
  ArrowUpRight,
  ChevronRight,
  Video,
  Pause,
  HardDrive,
  ShieldCheck,
  CloudUpload,
  FolderOpen,
  CheckCircle2,
  History,
  RefreshCw,
  CircleStop,
  Play,
  Clock3,
  Camera,
} from "lucide-react";
import {
  useApp,
  size,
  stamp,
  describe,
  active,
  busy,
  paused,
  isAudit,
  trigger,
  clock,
} from "./shared";
import CameraArt from "./CameraArt";
export function Reading({ icon: Icon, label, value }) {
  return (
    <div className="reading">
      <div className="muted">
        <Icon />
        {label}
      </div>
      <strong>{value}</strong>
    </div>
  );
}
function Hero() {
  const { t, go, live: v } = useApp();
  return (
    <section className="hero">
      <div className="heroCopy">
        <div className="eyebrow">
          <i />
          {t("我的相机", "My camera")}
        </div>
        <h2>Osmo Action 5 Pro</h2>
        <div className="telemetry">
          <span>
            <Wifi />
            {v.SSID || v.IP || "Wi-Fi"}
          </span>
          <span>
            {v.Powered ? <BatteryCharging /> : <Battery />}
            {v.Battery}%
          </span>
          <span>
            <Thermometer />
            {(v.Temp / 10).toFixed(1)}°C
          </span>
        </div>
        <button className="heroLink" onClick={() => go(2)}>
          <Video />
          {t("相机控制", "Camera controls")}
          <ArrowUpRight />
        </button>
      </div>
      <CameraArt />
    </section>
  );
}
function Actions() {
  const { t, task, go, live: v, saved, locked, online } = useApp();
  const checking = isAudit(v),
    running = active(v),
    resume = paused(v),
    power = v.Phase === "powerdown";
  const blocked = locked || v.Busy || !online;
  const startLabel = !saved.Host
    ? t("设置备份位置", "Set up backup")
    : resume
      ? checking
        ? t("继续检查", "Resume check")
        : t("继续备份", "Resume backup")
      : t("开始备份", "Start backup");
  function start() {
    if (!saved.Host) return go(4);
    if (
      !(checking && resume) &&
      saved.After === "off" &&
      !confirm(
        t(
          "全部备份完成后相机会自动关机，继续吗？",
          "Camera will shut down after full backup. Continue?",
        ),
      )
    )
      return;
    task("start");
  }
  return (
    <div className="actions">
      {!busy(v) && (
        <button
          className="primary"
          id="start"
          disabled={blocked}
          onClick={start}
        >
          {resume ? <Play /> : <CloudUpload />}
          {startLabel}
        </button>
      )}
      {running && (
        <button id="pause" disabled={blocked} onClick={() => task("pause")}>
          <Pause />
          {t("暂停", "Pause")}
        </button>
      )}
      {(running ||
        resume ||
        power ||
        ["countdown", "connecting"].includes(v.Phase)) && (
        <button
          id="cancel"
          className="danger"
          disabled={locked || !online}
          onClick={() => {
            if (
              power ||
              confirm(
                checking
                  ? t(
                      "停止检查？不会改动文件。",
                      "Stop checking? No files will change.",
                    )
                  : t(
                      "取消本次任务？已完成的备份和原片会保留。",
                      "Cancel? Completed copies and originals will stay.",
                    ),
              )
            )
              task("cancel");
          }}
        >
          {power
            ? t("取消关机", "Cancel shutdown")
            : checking
              ? t("停止检查", "Stop check")
              : v.Trigger === "check"
                ? t("停止测试", "Stop test")
                : t("取消备份", "Cancel backup")}
        </button>
      )}
    </div>
  );
}
function Backup() {
  const { t, live: v, go, saved, blocked, task } = useApp(),
    d = v.Dashboard;
  const running = active(v),
    checking = isAudit(v);
  return (
    <section className="panel backup">
      <div className="title">
        <h2>{t("无线备份", "Wireless backup")}</h2>
        <button className="text" onClick={() => go(4)}>
          {t("修改设置", "Edit settings")}
          <ChevronRight />
        </button>
      </div>
      <div className="metrics">
        <Reading
          icon={CloudUpload}
          label={t("预计待备份", "Pending")}
          value={d.Scanned ? d.Pending + " " + t("个文件", "files") : "—"}
        />
        <Reading
          icon={FolderOpen}
          label={t("合计", "Total size")}
          value={d.Scanned ? size(d.PendingBytes) : "—"}
        />
        <Reading
          icon={HardDrive}
          label={t("NAS 剩余", "NAS free")}
          value={size(d.Free)}
        />
      </div>
      {running ? (
        <div className="progress">
          <div className="split">
            <b>
              {checking
                ? t("正在检查备份", "Checking backup")
                : describe(t, v.Phase)}{" "}
              · {v.Index}/{v.Count}
            </b>
            <span>{v.Percent}%</span>
          </div>
          <progress value={v.Percent} max="100" />
          <small>
            {v.File} · {size(d.Rate)}/s{" "}
            {d.ETA > 0 && " · " + t("剩余 ", "Left ") + clock(d.ETA)}
          </small>
        </div>
      ) : (
        <div className="destination">
          <small>{t("备份到", "Destination")}</small>
          <b>
            {saved.Host
              ? [
                  saved.Host,
                  saved.Share,
                  saved.Path,
                  saved.Device,
                  saved.Project,
                ]
                  .filter(Boolean)
                  .join(" / ")
              : t("还没设置 NAS", "No NAS configured")}
          </b>
          {saved.Host && (
            <div>
              <button
                id="check"
                className="text"
                disabled={blocked}
                onClick={() => task("check")}
              >
                {t("测试连接", "Test connection")}
              </button>
              {d.LastCheck > 0 && (
                <small>
                  {t("上次检查 ", "Checked ")}
                  {stamp(d.LastCheck)}
                </small>
              )}
            </div>
          )}
        </div>
      )}
      {!running && v.Phase !== "pairing" && (
        <div className="notice">
          {describe(t, v.Phase)}{" "}
          {["powerdown", "countdown"].includes(v.Phase) && v.Percent + " s"}
          {v.ReportReady && (
            <button className="text" onClick={() => go(1, true)}>
              {t("查看检查结果", "View results")}
            </button>
          )}
        </div>
      )}
      <Actions />
      <div className="quick">
        <button id="quickFiles" onClick={() => go(1)}>
          <FolderOpen />
          {t("挑选文件", "Choose files")}
        </button>
        <button id="quickAudit" onClick={() => go(1, true)}>
          <ShieldCheck />
          {t("清卡前检查", "Check before clearing")}
        </button>
      </div>
      <small>
        {t("备份后保留相机原片。", "Originals stay on the camera.")}
      </small>
    </section>
  );
}
function Storage() {
  const { live, t } = useApp();
  return (
    <section className="panel">
      <div className="title">
        <h2>{t("相机存储", "Camera storage")}</h2>
        <HardDrive />
      </div>
      {(live.Storage || []).map((m) => (
        <div key={m.Name} className="storage">
          <div className="split">
            <b>
              {m.Name === "SD"
                ? t("SD 卡", "SD card")
                : t("内置存储", "Internal storage")}
            </b>
            <span>
              {size(m.Total - m.Free)} / {size(m.Total)}
            </span>
          </div>
          <progress max={m.Total} value={m.Total - m.Free} />
          <small>
            {t("可用 ", "Available ")}
            {size(m.Free)}
          </small>
        </div>
      ))}
      {!live.Storage?.length && (
        <p>{t("暂时无法读取存储信息", "Storage unavailable")}</p>
      )}
      {!!live.Storage?.length && !live.Storage.some((m) => m.Name === "SD") && (
        <small>{t("未检测到 SD 卡", "No SD card detected")}</small>
      )}
    </section>
  );
}
export function Home() {
  return (
    <>
      <Hero />
      <div className="grid">
        <Backup />
        <div className="stack">
          <Storage />
          <Records limit={3} />
        </div>
      </div>
    </>
  );
}
export function Records({ limit }) {
  const { history, t, go } = useApp();
  return (
    <section className="panel records">
      <div className="title">
        <h2>
          {limit
            ? t("最近记录", "Recent activity")
            : t("备份记录", "Backup history")}
        </h2>
        {limit ? (
          <button className="text" onClick={() => go(5)}>
            {t("查看全部", "All")}
            <ChevronRight />
          </button>
        ) : (
          <History />
        )}
      </div>
      {!history.length && <p>{t("还没有备份记录。", "No backups yet.")}</p>}
      {history.slice(0, limit || 32).map((r, i) => (
        <article key={r.At + "-" + i}>
          <div className="record">
            <div className={"badge " + (r.Phase === "verified" ? "good" : "")}>
              {r.Phase === "verified" ? <CheckCircle2 /> : <Clock3 />}
            </div>
            <div>
              <b>{trigger(t, r.Trigger)}</b>
              <small>
                {stamp(r.At)}
                {!r.Current && t(" · 旧设置", " · Old profile")}
              </small>
            </div>
            <div>
              <b className={r.Phase === "verified" ? "green" : "warn"}>
                {describe(t, r.Phase)}
              </b>
              <small>
                {r.Verified}/{r.Count} {t("个文件", "files")}
              </small>
            </div>
          </div>
          {!limit && (
            <div className="historyDetail">
              <span>
                {t("新上传", "Uploaded")} {r.Uploaded}
              </span>
              <span>
                {t("已存在", "Existing")} {r.Existing}
              </span>
              <span>
                {size(r.Sent)} · {r.Duration}s
              </span>
              {r.Resumed > 0 && (
                <span>
                  {t("续传跳过 ", "Resumed ")}
                  {size(r.Resumed)}
                </span>
              )}
              {r.File && <small>{r.File}</small>}
            </div>
          )}
        </article>
      ))}
    </section>
  );
}
export function CameraPage() {
  const {
    live: v,
    t,
    api,
    run,
    refresh,
    blocked,
    seconds,
    online,
    locked,
  } = useApp();
  const [info, setInfo] = useState(),
    [duration, setDuration] = useState(5),
    [reading, setReading] = useState(false);
  async function read() {
    setReading(true);
    try {
      setInfo(await api("camera"));
    } catch {
      setInfo(null);
    } finally {
      setReading(false);
    }
  }
  useEffect(() => {
    if (!busy(v) && !v.Busy && online) read();
  }, [v.Clip, online]);
  const own = !!v.ClipID && ["starting", "recording"].includes(v.Clip);
  const ready = info?.Mode === 1 && info.State[0] === 3 && info.State[1] === 0;
  const reason = !v.Powered
    ? t("请接上外部电源。", "Connect external power.")
    : v.Storage?.length !== 1 || v.Storage[0].Name !== "Internal"
      ? t(
          "短录像仅支持未插 SD 卡时的内置存储。",
          "Use internal storage without an SD card.",
        )
      : v.Storage[0].Free < 1073741824
        ? t("至少需要 1 GB 可用空间。", "At least 1 GB free required.")
        : v.Temp >= 430 || v.Battery < 20
          ? t("请等相机降温或充电。", "Let the camera cool or recharge.")
          : seconds <= duration + 10
            ? t("配对即将结束，请重新扫码。", "Pair again before recording.")
            : blocked
              ? t("请先结束当前任务。", "Finish the current task first.")
              : !ready
                ? t(
                    "请在机身切到录像模式，停止拍摄后刷新。",
                    "Switch to idle video mode and refresh.",
                  )
                : null;
  return (
    <div className="grid">
      <div className="stack">
        <section className="panel cameraPanel">
          <div className="title">
            <h2>Osmo Action 5 Pro</h2>
            <button
              className="text"
              disabled={reading || blocked}
              onClick={read}
            >
              <RefreshCw />
              {t("刷新", "Refresh")}
            </button>
          </div>
          <CameraArt />
          <div className="metrics">
            <Reading
              icon={Camera}
              label={t("当前状态", "State")}
              value={
                v.Clip === "starting"
                  ? t("启动中", "Starting")
                  : own || v.Clip === "other"
                    ? t("短录像中", "Recording")
                    : info?.State[0] === 1
                      ? t("录像中", "Recording")
                      : ready
                        ? t("录像待机", "Video idle")
                        : info
                          ? t("其他模式", "Other mode")
                          : "—"
              }
            />
            <Reading
              icon={Battery}
              label={
                v.Powered ? t("已接电", "Plugged in") : t("电池", "Battery")
              }
              value={v.Battery + "%"}
            />
            <Reading
              icon={Thermometer}
              label={t("电池温度", "Temperature")}
              value={(v.Temp / 10).toFixed(1) + "°C"}
            />
          </div>
        </section>
        <Storage />
      </div>
      <div className="stack">
        <section className="panel">
          <h2>{t("遥控短录像", "Remote clip")}</h2>
          <p>
            {t(
              "沿用机身的拍摄参数。到时自动停止，也可以提前结束本页发起的录像。",
              "Uses current camera settings. Stops automatically or end this clip early.",
            )}
          </p>
          <div className="segments">
            {[5, 10, 15].map((s) => (
              <button
                key={s}
                disabled={own}
                aria-pressed={s === duration}
                onClick={() => setDuration(s)}
              >
                {s} {t("秒", "sec")}
              </button>
            ))}
          </div>
          {own ? (
            <button
              className="stop primary"
              disabled={locked || !online}
              onClick={() =>
                run(async () => {
                  await api("stopRecord", { ID: v.ClipID });
                  await refresh();
                })
              }
            >
              <CircleStop />
              {t("停止短录像", "Stop clip")}
            </button>
          ) : (
            <button
              className="primary"
              disabled={!!reason || reading}
              onClick={() => {
                if (
                  confirm(
                    t(
                      "现在开始录像吗？请确认拍摄环境合适。",
                      "Start recording now? Check your surroundings.",
                    ),
                  )
                )
                  run(async () => {
                    await api("record", { Seconds: duration });
                    await refresh();
                  });
              }}
            >
              <Video />
              {t("开始录像", "Record")} · {duration}s
            </button>
          )}
          <p role="status">
            {v.Clip === "other"
              ? t(
                  "另一台设备正在控制短录像。",
                  "Another session controls this clip.",
                )
              : v.Clip === "starting"
                ? t("正在等待相机开始录像…", "Waiting for the camera…")
                : own
                  ? t("正在录制…", "Recording…")
                  : v.Clip === "failed"
                    ? t(
                        "未确认录像结果，请查看机身。",
                        "Check the camera for the result.",
                      )
                    : reason ||
                      (v.Clip === "finished"
                        ? t(
                            "录制结束。稍后可在素材中查看。",
                            "Clip ended. It will appear in Media shortly.",
                          )
                        : t(
                            "使用内置存储，录制前请确认机身模式。",
                            "Using internal storage. Check camera mode.",
                          ))}
          </p>
        </section>
        <section className="panel">
          <h2>{t("设备信息", "Device information")}</h2>
          {[
            [t("无线网络", "Wi-Fi"), v.SSID],
            ["IP", v.IP],
            [t("信号", "Signal"), v.Signal ? v.Signal + " dBm" : "—"],
            [t("插件版本", "Release"), v.Version],
          ].map(([k, x]) => (
            <div className="detail" key={k}>
              <small>{k}</small>
              <span>{x || "—"}</span>
            </div>
          ))}
        </section>
      </div>
    </div>
  );
}
