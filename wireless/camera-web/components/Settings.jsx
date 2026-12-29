import { useState } from "react";
import {
  Wifi,
  Server,
  ShieldCheck,
  FolderOpen,
  Settings2,
  Clock3,
  Bell,
  Search,
  Download,
  Save,
  Video,
  Gauge,
  HardDrive,
} from "lucide-react";
import { useApp, download } from "./shared";

const secrets = ["Password", "WiFiKey", "MirrorPassword", "NoticeURL"];
const numbers = ["Days", "Port", "StartHour", "EndHour", "MBps", "Minimum"];
function publicSettings(obj) {
  return Object.fromEntries(
    Object.entries(obj).filter(([k]) => !secrets.includes(k)),
  );
}
function Fields({ children, icon: Icon, title, more = false }) {
  return more ? (
    <details className="panel">
      <summary>
        <Icon />
        {title}
      </summary>
      {children}
    </details>
  ) : (
    <section className="panel">
      <h2>
        <Icon />
        {title}
      </h2>
      {children}
    </section>
  );
}
export function Config() {
  const {
    t,
    live: v,
    saved: s,
    form: f,
    setForm,
    run,
    diagnostic,
    request,
    blocked,
    close,
    go,
  } = useApp();
  const [results, setResults] = useState(null),
    [status, setStatus] = useState("");
  const denied = v.Networks?.some((n) => n.SSID === f.SSID && !n.Trusted);
  const proto = f.Protocol || "",
    smb = !proto;
  function set(k, value) {
    setForm((old) => ({ ...old, [k]: value }));
  }
  function field(k, title, opts = {}) {
    const {
      options,
      placeholder,
      required = false,
      type = secrets.includes(k)
        ? "password"
        : numbers.includes(k)
          ? "number"
          : "text",
      ...rest
    } = opts;
    const props = {
      name: k,
      value: f[k] ?? "",
      onChange: (e) => set(k, e.target.value),
      required,
      ...rest,
    };
    return (
      <label className="field">
        <span>{title}</span>
        {options ? (
          <select {...props}>
            {options.map(([key, value]) => (
              <option key={key} value={key}>
                {value}
              </option>
            ))}
          </select>
        ) : (
          <input
            type={type}
            autoComplete="off"
            autoCapitalize="none"
            placeholder={placeholder}
            {...props}
          />
        )}
      </label>
    );
  }
  function toggle(k, title) {
    return (
      <label className="switch">
        <span>{title}</span>
        <input
          name={k}
          type="checkbox"
          checked={!!f[k]}
          onChange={(e) => set(k, e.target.checked)}
        />
      </label>
    );
  }
  const changed =
    !s.Host ||
    ["Host", "SSID", "User", "Share", "Protocol", "Pin", "Port"].some(
      (k) => String(f[k] ?? "") !== String(s[k] ?? ""),
    );
  function values() {
    const value = { ...f };
    for (const k of numbers) value[k] = Number(value[k] || 0);
    if (!value.Switch) delete value.WiFiKey;
    if (value.Protocol !== "sftp") delete value.Pin;
    if (!value.Protocol || value.Protocol === "nfs") value.Port = 0;
    if (value.Protocol === "nfs") delete value.Password;
    if (!value.MirrorHost)
      for (const k of Object.keys(value))
        if (k.startsWith("Mirror")) delete value[k];
    if (!value.Notice) {
      delete value.NoticeURL;
      delete value.Chat;
    }
    return value;
  }
  function browse(action, path = "") {
    if (
      action !== "discover" &&
      !confirm(
        t("使用填写的账号连接 ", "Connect with these credentials to ") +
          f.Host +
          "?",
      )
    )
      return;
    run(async () => {
      setResults(null);
      const v = await diagnostic(action, { Settings: values(), Path: path });
      setResults({ action, path, names: v.Diagnostic.Names || [] });
    });
  }
  function choose(n) {
    const { action, path } = results;
    if (action === "discover") set("Host", n);
    if (action === "shares") setForm((old) => ({ ...old, Share: n, Path: "" }));
    if (action === "browse") set("Path", [path, n].filter(Boolean).join("/"));
    setResults(null);
  }
  function submit(e) {
    e.preventDefault();
    const value = values();
    if (denied || blocked) return;
    if (
      value.Notice &&
      !confirm(
        t(
          "备份结果将发送到指定的通知地址，继续吗？",
          "Send backup results to this endpoint?",
        ),
      )
    )
      return;
    if (
      value.After === "off" &&
      !confirm(t("启用备份完成后自动关机？", "Enable auto power off?"))
    )
      return;
    run(async () => {
      setStatus(t("正在提交…", "Submitting…"));
      try {
        await request("/settings", value);
        close(
          t(
            "已提交。如果手机连着相机热点，请在 12 秒内断开。相机会试存文件，后屏显示「设置已保存」后生效。",
            "Submitted. Disconnect from the camera hotspot within 12 seconds. Check the rear screen for confirmation after the write test.",
          ),
        );
      } finally {
        setStatus("");
      }
    });
  }
  const clips = (
    <Fields icon={Video} title={t("录像怎么备份", "Recording options")}>
      {toggle("Dashcam", t("行车记录仪模式", "Dashcam mode"))}
      <small>
        {t(
          "每段录像单独保存。停止录像后，从最早的一段开始备份，最后一段可能要等 30 秒。",
          "Clips stay separate. Oldest first after recording stops. The last clip may need 30 seconds.",
        )}
      </small>
      {toggle(
        "KeepBoth",
        t("同名文件内容不同，两份都保留", "Keep both on name conflict"),
      )}
      <small className={f.Dashcam && !f.KeepBoth ? "warn" : ""}>
        {t(
          "循环录像建议开启。否则遇到同名但内容不同的文件，备份会停下来。",
          "Recommended for loop recordings. Otherwise conflicts stop the job.",
        )}
      </small>
    </Fields>
  );
  const wifi = (
    <Fields icon={Wifi} title={t("相机的 Wi-Fi", "Camera Wi-Fi")}>
      {field("SSID", t("Wi-Fi 名称", "Wi-Fi name"), {
        required: true,
        maxLength: 32,
      })}
      {denied && (
        <button className="text" type="button" onClick={() => go(3)}>
          {t(
            "这个 Wi-Fi 已禁用备份，去网络页重新授权",
            "Backup blocked. Manage Wi-Fi access",
          )}
        </button>
      )}
      {v.SSID && v.SSID !== f.SSID && (
        <button
          className="text"
          type="button"
          onClick={() => set("SSID", v.SSID)}
        >
          {t("用当前网络", "Use current network")} · {v.SSID}
        </button>
      )}
      {toggle(
        "Switch",
        t("备份时自动切换到这个 Wi-Fi", "Switch to this network for backup"),
      )}
      {f.Switch &&
        field("WiFiKey", t("Wi-Fi 密码", "Wi-Fi password"), {
          minLength: 8,
          maxLength: 64,
          required: !s.Switch || s.SSID !== f.SSID,
          placeholder: t("未更改可留空", "Leave blank if unchanged"),
        })}
      <small>
        {t(
          "支持 WPA2。切换网络会断开手机和相机的连接。",
          "WPA2 only. Switching networks disconnects this device.",
        )}
      </small>
      <details>
        <summary>
          {t("手动指定 IP（可选）", "Static network (optional)")}
        </summary>
        {field("Address", t("地址与前缀", "Address and prefix"), {
          placeholder: "192.168.1.120/24",
        })}
        {field("Gateway", t("网关", "Gateway"))}
        {field("DNS", "DNS")}
        <small>
          {t(
            "一般留空。下次相机连接这个网络时生效。",
            "Leave blank for DHCP. Applies on next connection.",
          )}
        </small>
      </details>
    </Fields>
  );
  const target = (
    <Fields icon={Server} title={t("备份位置", "Destination")}>
      {field("Protocol", t("连接方式", "Protocol"), {
        options: [
          ["", "SMB"],
          ["sftp", "SFTP"],
          ["dav", "WebDAV · HTTPS"],
          ["nfs", "NFS v3"],
        ],
      })}
      {proto && (
        <p>
          {proto === "sftp"
            ? t(
                "请核对服务器的 SSH 主机指纹。需要支持硬链接和 fsync。",
                "Verify the SSH fingerprint. Requires hard links and fsync.",
              )
            : proto === "dav"
              ? t(
                  "需要可信 HTTPS 证书和禁止覆盖的 MOVE。未完成的文件会从头上传。",
                  "Requires trusted TLS and no-overwrite MOVE. Partial files restart.",
                )
              : t(
                  "仅在可信内网使用。请填写导出路径和非零 UID-GID。",
                  "Trusted LAN only. Enter export path and nonzero UID-GID.",
                )}
        </p>
      )}
      {field("Host", t("NAS 的 IP 地址", "NAS IP address"), {
        required: true,
        placeholder: "192.168.1.100",
        inputMode: "decimal",
      })}
      {smb && (
        <button
          type="button"
          className="text"
          disabled={blocked}
          onClick={() => browse("discover")}
        >
          <Search />
          {t("搜索 NAS", "Find NAS")}
        </button>
      )}
      {["dav", "sftp"].includes(proto) &&
        field("Port", t("端口 · 0 使用默认值", "Port · 0 for default"), {
          min: 0,
          max: 65535,
        })}
      {proto === "sftp" &&
        field("Pin", t("服务器指纹", "Host fingerprint"), {
          required: true,
          placeholder: "SHA256:…",
        })}
      {field("User", proto === "nfs" ? "UID-GID" : t("用户名", "Username"), {
        required: true,
        placeholder: proto === "nfs" ? "1000-1000" : "",
      })}
      {proto !== "nfs" &&
        field("Password", t("NAS 密码", "NAS password"), {
          required: changed,
          placeholder: changed
            ? t("请输入密码", "Password")
            : t("留空就用原来的密码", "Leave blank to keep password"),
        })}
      {field(
        "Share",
        smb
          ? t("共享文件夹名称", "Share name")
          : t("服务器文件夹", "Server folder"),
        { required: true, placeholder: smb ? "media" : "/volume/media" },
      )}
      {field("Path", t("备份文件夹", "Backup folder"), {
        required: true,
        placeholder: "Action5Pro",
      })}
      {smb && (
        <div className="row">
          <button
            type="button"
            disabled={blocked || !f.Host}
            onClick={() => browse("shares")}
          >
            {t("选择共享", "List shares")}
          </button>
          <button
            type="button"
            disabled={blocked || !f.Share}
            onClick={() => browse("browse")}
          >
            {t("浏览目录", "Browse folders")}
          </button>
          {f.Path && (
            <button
              type="button"
              disabled={blocked}
              onClick={() => browse("browse", f.Path)}
            >
              {t("下一级", "Open folder")}
            </button>
          )}
        </div>
      )}
      {results && (
        <div className="results">
          {!results.names.length && (
            <small>
              {t("没有找到，请手动填写。", "Nothing found. Enter manually.")}
            </small>
          )}
          {results.names.map((n) => (
            <button type="button" key={n} onClick={() => choose(n)}>
              {n}
            </button>
          ))}
        </div>
      )}
    </Fields>
  );
  return (
    <form autoComplete="off" onSubmit={submit}>
      <div className="grid settings">
        <div className="stack">
          {s.Host && clips}
          {wifi}
          {target}
          {!s.Host && clips}
        </div>
        <div className="stack">
          <Fields icon={FolderOpen} title={t("备份哪些文件", "Backup scope")}>
            <p>
              {t(
                "默认备份相机内置存储里的视频。",
                "Internal videos are included.",
              )}
            </p>
            {toggle("SD", t("同时备份 SD 卡", "Include SD card"))}
            {f.SD && (
              <small>{t("备份时必须插卡。", "Requires a mounted card.")}</small>
            )}
            {toggle("Photos", t("照片 · JPG / DNG", "Photos · JPG / DNG"))}
            {toggle(
              "Sidecars",
              t("预览视频和录音 · LRF / WAV", "Proxies and audio · LRF / WAV"),
            )}
            {field("Days", t("文件修改时间", "Modified"), {
              options: [
                [0, t("全部日期", "All dates")],
                [1, t("最近 24 小时", "Last 24 hours")],
                [7, t("最近 7 天", "Last 7 days")],
                [30, t("最近 30 天", "Last 30 days")],
              ],
            })}
            {field("DateFolder", t("文件夹怎么分", "Folder layout"), {
              options: [
                ["", t("保留原目录", "Original folders")],
                ["day", t("按天", "Daily")],
                ["month", t("按月", "Monthly")],
              ],
            })}
            <details>
              <summary>
                {t("按相机或项目分类", "Camera and project folders")}
              </summary>
              {field("Device", t("相机名称", "Camera folder"))}
              {field("Project", t("项目名称", "Project folder"))}
            </details>
            <small>
              {[
                f.Path,
                f.Device,
                f.Project,
                "Internal",
                f.DateFolder &&
                  new Date()
                    .toISOString()
                    .slice(0, f.DateFolder === "day" ? 10 : 7),
                "100MEDIA",
              ]
                .filter(Boolean)
                .join("/")}
            </small>
          </Fields>
          <Fields more icon={Clock3} title={t("自动备份", "Automation")}>
            {toggle(
              "Charging",
              t("接上电源后自动备份", "Back up on external power"),
            )}
            {toggle(
              "Retry",
              t("临时故障后自动重试", "Retry transient failures"),
            )}
            {toggle(
              "Shutdown",
              t("接电关机前尝试备份", "Try before shutdown on power"),
            )}
            {toggle(
              "Resume",
              t(
                "重启后接电继续未完成的备份",
                "Resume interrupted jobs on power",
              ),
            )}
            <div className="row">
              {field("StartHour", t("开始时间", "Start hour"), {
                min: 0,
                max: 23,
              })}
              {field("EndHour", t("结束时间", "End hour"), { min: 0, max: 23 })}
            </div>
            <small>
              {t(
                "按相机时间。两个小时数相同表示全天。",
                "Camera time. Equal hours mean all day.",
              )}
            </small>
            {field("Minimum", t("最低电量", "Minimum charge"), {
              options: [
                [0, "20%"],
                [30, "30%"],
                [50, "50%"],
                [80, "80%"],
              ],
            })}
            {field(
              "MBps",
              t("上传限速 · MB/s（0 不限速）", "Upload MB/s · 0 for unlimited"),
              { min: 0, max: 100 },
            )}
            {field("Band", t("Wi-Fi 频段", "Wi-Fi band"), {
              options: [
                ["", t("自动", "Auto")],
                ["prefer", t("优先 5 GHz", "Prefer 5 GHz")],
                ["5", t("仅 5 GHz", "5 GHz only")],
              ],
            })}
            {field("WakeMAC", t("唤醒 NAS · MAC 地址", "Wake-on-LAN · MAC"))}
            {field("After", t("全部备份完成后", "After full backup"), {
              options: [
                ["", t("按相机原设置待机", "Camera standby")],
                ["awake", t("保持开机 5 分钟", "Stay awake 5 min")],
                ["off", t("30 秒后关机", "Power off after 30 seconds")],
              ],
            })}
          </Fields>
          <Fields
            more
            icon={HardDrive}
            title={t("第二台 NAS · SMB", "Second NAS · SMB")}
          >
            <p>
              {t(
                "IP 留空表示关闭。默认两台各存一份。指定 Wi-Fi 后，在该网络只存第二台。",
                "Leave IP blank to disable. Mirror to both, or use only this NAS on a specific Wi-Fi network.",
              )}
            </p>
            {field("MirrorHost", "IP")}
            {field("MirrorShare", t("共享文件夹", "Share"), {
              required: !!f.MirrorHost,
            })}
            {field("MirrorPath", t("备份文件夹", "Folder"), {
              required: !!f.MirrorHost,
            })}
            {field("MirrorUser", t("用户名", "Username"), {
              required: !!f.MirrorHost,
            })}
            {field("MirrorPassword", t("密码", "Password"))}
            {field(
              "MirrorSSID",
              t("指定 Wi-Fi（可选）", "Wi-Fi override (optional)"),
            )}
          </Fields>
          <Fields more icon={Bell} title={t("结果通知", "Notifications")}>
            {field("Notice", t("通知方式", "Channel"), {
              options: [
                ["", t("关闭", "Off")],
                ["webhook", "Webhook"],
                ["wechat", t("企业微信", "WeCom")],
                ["telegram", "Telegram"],
                ["bark", "Bark"],
              ],
            })}
            {f.Notice &&
              field("NoticeURL", t("完整 HTTPS 地址", "Full HTTPS endpoint"), {
                required: s.Notice !== f.Notice,
              })}
            {f.Notice === "telegram" &&
              field("Chat", "Telegram chat_id", { required: true })}
            <small>
              {t(
                "只发结果和文件数量，不发送文件名。",
                "Only status and counts are sent.",
              )}
            </small>
          </Fields>
          <Fields
            more
            icon={Settings2}
            title={t("导入与导出", "Import and export")}
          >
            <button
              type="button"
              onClick={() =>
                download("action-settings", publicSettings(values()))
              }
            >
              <Download />
              {t("导出设置（不含密码）", "Export without passwords")}
            </button>
            <label className="field">
              {t(
                "导入设置，核对后再保存",
                "Import settings and review before saving",
              )}
              <input
                type="file"
                accept=".json"
                onChange={(e) => {
                  const file = e.target.files[0];
                  if (file)
                    run(async () => {
                      if (file.size > 16384)
                        throw Error(t("文件太大", "File too large"));
                      const incoming = JSON.parse(await file.text());
                      const draft = { ...f };
                      for (const k of Object.keys(s)) {
                        if (secrets.includes(k)) draft[k] = "";
                        else if (
                          Object.hasOwn(incoming, k) &&
                          typeof incoming[k] === typeof s[k]
                        )
                          draft[k] = incoming[k];
                      }
                      setForm(draft);
                    });
                }}
              />
            </label>
          </Fields>
        </div>
      </div>
      <div className="dock">
        <small>
          {status ||
            (blocked
              ? t("请先结束当前任务", "Finish the current task first")
              : t(
                  "请接上电源，停止拍摄后再保存。",
                  "Plug in and stop shooting before saving.",
                ))}
        </small>
        <button className="primary" disabled={blocked || denied} id="save">
          <Save />
          {t("测试连接并保存", "Test and save")}
        </button>
      </div>
    </form>
  );
}
export function Network() {
  const {
    live: v,
    form,
    setForm,
    t,
    diagnostic,
    run,
    api,
    go,
    blocked,
    close,
    refresh,
  } = useApp();
  const [ssid, setSSID] = useState(""),
    [key, setKey] = useState(""),
    [result, setResult] = useState(null);
  function change(action, args = {}) {
    if (
      !confirm(
        t(
          "切换后会断开当前连接，继续吗？",
          "This disconnects your session. Continue?",
        ),
      )
    )
      return;
    run(async () => {
      await api(action, args);
      close(
        t(
          "已提交，请在相机上查看网络状态。",
          "Check the camera for connection status.",
        ),
      );
    });
  }
  function probe(a) {
    run(async () => {
      setResult(null);
      setResult((await diagnostic(a)).Diagnostic);
    });
  }
  return (
    <div className="grid settings">
      <div className="stack">
        <Fields icon={Wifi} title={v.SSID || t("当前网络", "Current network")}>
          <p>
            {v.IP} {v.Signal ? " · " + v.Signal + " dBm" : ""}
          </p>
          <div className="row">
            <button disabled={blocked} onClick={() => probe("discover")}>
              <Search />
              {t("搜索 NAS", "Find NAS")}
            </button>
            <button disabled={blocked} onClick={() => probe("speed")}>
              <Gauge />
              {t("读写测速", "Speed test")}
            </button>
          </div>
          {result?.Message === "speed" && (
            <h2>{result.Mbps.toFixed(1)} MB/s</h2>
          )}
          {result?.Message === "discover" && (
            <div className="results">
              {!result.Names?.length && (
                <small>
                  {t(
                    "没找到 NAS，请到设置里填写地址。",
                    "Enter the IP manually in Settings.",
                  )}
                </small>
              )}
              {result.Names?.map((host) => (
                <button
                  key={host}
                  onClick={() => {
                    setForm({ ...form, Host: host });
                    go(4);
                  }}
                >
                  {host}
                </button>
              ))}
            </div>
          )}
          <small>
            {t(
              "测速会在备份文件夹写入、读回并移除 2 MB 的测试文件。",
              "Speed test writes, reads and removes a 2 MB file.",
            )}
          </small>
        </Fields>
        <Fields icon={Wifi} title={t("连接 Wi-Fi", "Join Wi-Fi")}>
          <label className="field">
            SSID
            <input
              maxLength={32}
              value={ssid}
              onChange={(e) => setSSID(e.target.value)}
            />
          </label>
          <label className="field">
            {t("密码", "Password")}
            <input
              type="password"
              autoComplete="off"
              value={key}
              maxLength={63}
              onChange={(e) => setKey(e.target.value)}
            />
          </label>
          <small>
            {t(
              "支持隐藏的 WPA2 网络。已保存的网络可留空密码。",
              "Hidden WPA2 networks supported. Leave password blank for a saved network.",
            )}
          </small>
          <div className="row">
            <button
              className="primary"
              disabled={blocked || !ssid}
              onClick={() => change("join", { SSID: ssid, Key: key })}
            >
              {t("连接并保存", "Connect")}
            </button>
            <button disabled={blocked} onClick={() => change("ap")}>
              {t("恢复热点", "Restore AP")}
            </button>
          </div>
        </Fields>
      </div>
      <div className="stack">
        <Fields icon={ShieldCheck} title={t("已保存的网络", "Saved networks")}>
          <p>
            {t(
              "按列表顺序连接。只在可信网络上允许备份。",
              "Networks in priority order. Allow backup only on trusted networks.",
            )}
          </p>
          {(v.Networks || []).map((n, i) => (
            <article className="network" key={n.SSID}>
              <b>
                {i + 1} · {n.SSID}
              </b>
              <div className="row compact">
                {[
                  [
                    n.Auto ? "manual" : "auto",
                    n.Auto
                      ? t("关闭自动连接", "Disable auto")
                      : t("自动连接", "Auto join"),
                  ],
                  [
                    n.Trusted ? "deny" : "allow",
                    n.Trusted
                      ? t("禁用备份", "Block backup")
                      : t("允许备份", "Allow backup"),
                  ],
                  ["first", t("优先", "First")],
                  ["forget", t("删除", "Forget")],
                ].map(([op, title]) => (
                  <button
                    key={op}
                    disabled={blocked || (!i && op === "first")}
                    className={op === "forget" ? "danger" : ""}
                    onClick={() => {
                      if (
                        ["forget", "allow"].includes(op) &&
                        !confirm(title + " · " + n.SSID + "?")
                      )
                        return;
                      run(async () => {
                        await api("wifi", { Op: op, SSID: n.SSID });
                        await refresh();
                      });
                    }}
                  >
                    {title}
                  </button>
                ))}
              </div>
            </article>
          ))}
        </Fields>
        <button
          onClick={() =>
            download("action-diagnostics", {
              Version: v.Version,
              Battery: v.Battery,
              Temp: v.Temp,
              Phase: v.Phase,
              Dashboard: v.Dashboard,
            })
          }
        >
          <Download />
          {t("导出诊断记录", "Export diagnostics")}
        </button>
      </div>
    </div>
  );
}
