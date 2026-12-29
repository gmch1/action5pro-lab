import { useState, useRef, useEffect } from "react";
import {
  Camera,
  LayoutDashboard,
  Images,
  Wifi,
  Settings,
  Clock3,
  Languages,
  X,
  ChevronRight,
  Aperture,
  LogOut,
} from "lucide-react";
import { App, clock, busy, paused, wait, describe } from "../components/shared";
import { Home, CameraPage } from "../components/Dashboard";
import { Library } from "../components/Library";
import { Config, Network } from "../components/Settings";
import CameraArt from "../components/CameraArt";

const pages = [
  ["首页", "Overview", LayoutDashboard, Home],
  ["素材", "Media", Images, Library],
  ["相机", "Camera", Camera, CameraPage],
  ["网络", "Network", Wifi, Network],
  ["设置", "Settings", Settings, Config],
];
function Brand() {
  return (
    <div className="brand">
      <Aperture size={26} />
      <span>
        OSMO <b>CONTROL</b>
      </span>
    </div>
  );
}
export default function Console() {
  const [en, setEn] = useState(false),
    t = (cn, eng) => (en ? eng : cn);
  const auth = useRef(""),
    client = useRef(""),
    sequence = useRef(0),
    settingsVersion = useRef(""),
    init = useRef(false),
    expires = useRef(0),
    pending = useRef(false),
    alive = useRef(true),
    last = useRef(null);
  const [stage, setStage] = useState("loading"),
    [pin, setPin] = useState(""),
    [message, setMessage] = useState(""),
    [error, setError] = useState(""),
    [locked, setLocked] = useState(false),
    [online, setOnline] = useState(true);
  const [tab, setTab] = useState(0),
    [auditOpen, setAuditOpen] = useState(false),
    [seconds, setSeconds] = useState(0);
  const [saved, setSaved] = useState({}),
    [form, setForm] = useState({}),
    [live, setLive] = useState({}),
    [picked, setPicked] = useState(new Set());
  function go(i, audit = false) {
    setTab(i);
    setAuditOpen(audit);
    setError("");
    window.scrollTo(0, 0);
  }
  function close(text) {
    auth.current = "";
    client.current = "";
    sequence.current++;
    expires.current = 0;
    last.current = null;
    setSaved({});
    setForm({});
    setLive({});
    setPicked(new Set());
    setPin("");
    setMessage(text);
    setError("");
    setStage("done");
  }
  async function request(url, data) {
    // Some mobile browsers have AbortController but no AbortSignal.timeout.
    // Keep the timeout active until the response body has been read.
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 12000);
    try {
      return await fetchCamera(url, data, controller.signal);
    } finally {
      clearTimeout(timer);
    }
  }
  async function fetchCamera(url, data, signal) {
    const token = auth.current;
    const r = await fetch(url, {
      method: data ? "POST" : "GET",
      headers: {
        "Content-Type": "application/json",
        ...(url === "/settings" && data
          ? { "X-Settings-Version": settingsVersion.current }
          : {}),
        ...(token ? { Authorization: "Bearer " + token } : {}),
      },
      body: data ? JSON.stringify(data) : undefined,
      cache: "no-store",
      signal,
    });
    if (token !== auth.current) throw Error(t("连接已结束", "Disconnected"));
    if (!r.ok) {
      if (r.status === 423)
        throw Error(
          t(
            "这个 Wi-Fi 已禁用备份。请在网络页点「允许备份」。",
            "Allow backups on this Wi-Fi under Network first.",
          ),
        );
      if (r.status === 412 && url === "/settings")
        throw Error(
          t(
            "网络设置已改变，请核对后再保存。",
            "Network settings changed. Review and save again.",
          ),
        );
      if (r.status === 412)
        throw Error(
          t(
            "相机上的任务已经改变，请看最新状态后再操作。",
            "Job changed. Check the latest state and try again.",
          ),
        );
      if (url === "/pair")
        throw Error(
          r.status === 429
            ? t(
                "配对码已用过或失效，请在相机上重新打开「手机扫码设置」。",
                "Open pairing on the camera for a new code.",
              )
            : t(
                "配对码不对，请核对相机后屏。",
                "Check the code on the camera.",
              ),
        );
      if (r.status === 403)
        close(
          t(
            "配对已结束，请重新扫码或输入新配对码。",
            "Session ended. Scan or pair again.",
          ),
        );
      throw Error(
        r.status === 400
          ? t(
              "请检查地址、文件夹名称和账号，再试一次。",
              "Check the address, folder and credentials.",
            )
          : r.status === 422
            ? t("此文件暂时无法预览。", "Preview unavailable.")
            : t(
                "相机暂时无法操作，请检查电源、连接和拍摄状态。",
                "Check camera power, connection and activity.",
              ),
      );
    }
    if (r.status === 202) return true;
    if (url === "/settings" && !data)
      settingsVersion.current = r.headers.get("X-Settings-Version") || "";
    return r.headers.get("content-type")?.startsWith("image/")
      ? r.blob()
      : r.json();
  }
  const api = (Action, fields = {}) =>
    request("/manage", {
      Action,
      Client: client.current,
      Expected: live.ControlKey,
      ...fields,
    });
  function fail(e) {
    if (auth.current || stage === "pair")
      setError(
        e instanceof TypeError ||
          ["AbortError", "TimeoutError"].includes(e.name)
          ? t(
              "相机没有响应，请检查 Wi-Fi。",
              "Camera not responding. Check Wi-Fi.",
            )
          : e.message,
      );
  }
  async function run(fn) {
    if (pending.current) return;
    pending.current = true;
    setLocked(true);
    setError("");
    try {
      return await fn();
    } catch (e) {
      fail(e);
    } finally {
      pending.current = false;
      setLocked(false);
    }
  }
  async function refresh() {
    const seq = ++sequence.current;
    const v = await api("live");
    if (seq !== sequence.current || !auth.current || !alive.current) return;
    if (v.SettingsKey && v.SettingsKey !== settingsVersion.current) {
      const s = await request("/settings");
      if (!auth.current || seq !== sequence.current) return;
      setSaved(s);
      setForm((old) => ({
        ...old,
        SSID: s.SSID,
        Switch: s.Switch,
        WiFiKey: "",
        Address: s.Address,
        Gateway: s.Gateway,
        DNS: s.DNS,
      }));
      setError(
        t(
          "Wi-Fi 设置已更新，其他修改已保留。",
          "Wi-Fi updated. Other edits kept.",
        ),
      );
    }
    last.current = v;
    setLive(v);
    setOnline(true);
  }
  async function start(token) {
    auth.current = token;
    client.current = Array.from(
      crypto.getRandomValues(new Uint8Array(16)),
      (x) => x.toString(16).padStart(2, "0"),
    ).join("");
    try {
      const [s, o, v] = await Promise.all([
        request("/settings"),
        request("/overview"),
        api("live"),
      ]);
      if (!auth.current) return;
      last.current = v;
      expires.current = Date.now() + o.Remaining * 1000;
      setSeconds(o.Remaining);
      setSaved(s);
      setForm({ ...s, Path: s.Path || "Action5Pro" });
      setLive(v);
      go(s.Host ? 0 : 4);
      setStage("ready");
    } catch (e) {
      if (auth.current) {
        auth.current = "";
        setStage("pair");
        setError(e.message);
      }
    }
  }
  useEffect(() => {
    alive.current = true;
    if (!init.current) {
      init.current = true;
      setEn(location.pathname === "/en");
      const token = location.hash.slice(1);
      window.history.replaceState(window.history.state, "", location.pathname);
      if (token) start(token);
      else setStage("pair");
    }
    return () => {
      alive.current = false;
    };
  }, []);
  useEffect(() => {
    document.documentElement.lang = en ? "en" : "zh-CN";
    document.title = t("相机管理", "Camera control") + " · Action 5 Pro";
  }, [en]);
  useEffect(() => {
    if (stage !== "ready") return;
    let fetching = false;
    const timer = setInterval(() => {
      const n = Math.max(0, Math.ceil((expires.current - Date.now()) / 1000));
      setSeconds(n);
      if (n <= 0)
        return close(
          t(
            "配对已到期。请在相机上重新打开「手机扫码设置」。",
            "Pairing expired. Open pairing on the camera again.",
          ),
        );
      if (fetching || pending.current || document.hidden) return;
      fetching = true;
      refresh()
        .catch(() => setOnline(false))
        .finally(() => {
          fetching = false;
        });
    }, 1800);
    const tick = setInterval(
      () =>
        setSeconds(
          Math.max(0, Math.ceil((expires.current - Date.now()) / 1000)),
        ),
      500,
    );
    return () => {
      clearInterval(timer);
      clearInterval(tick);
    };
  }, [stage, en]);
  async function task(action, args = {}) {
    return run(async () => {
      await api(action, args);
      if (action === "selected") setPicked(new Set());
      go(0);
      await refresh();
    });
  }
  async function diagnostic(action, args = {}) {
    const operation = await api(action, args);
    for (let i = 0; i < 55; i++) {
      await wait(500);
      const v = await api("live");
      if (!operation.ReportID || v.ReportID !== operation.ReportID)
        throw Error(
          t(
            "另一个操作已开始，请重新检查。",
            "Another operation started. Check again.",
          ),
        );
      if (v.Diagnostic.Message !== "working") {
        const d = v.Diagnostic;
        if (
          ![
            "discover",
            "browse",
            "shares",
            "speed",
            "confirmed_copy",
            "removed",
          ].includes(d.Message) &&
          action !== "details"
        )
          throw Error(describe(t, d.Message));
        return v;
      }
    }
    throw Error(t("等待超时，请查看相机。", "Timed out. Check camera."));
  }
  const lang = (
    <button className="lang subtle" onClick={() => setEn(!en)}>
      <Languages />
      {en ? "中文" : "EN"}
    </button>
  );
  const alert = error && (
    <div className="alert" role="alert">
      {error}
      <button aria-label={t("关闭", "Close")} onClick={() => setError("")}>
        <X />
      </button>
    </div>
  );
  if (stage !== "ready")
    return (
      <div className="pairPage">
        <header>
          <Brand />
          {lang}
        </header>
        <main className="pairBox">
          <CameraArt />
          <h1>
            {stage === "loading"
              ? t("正在连接…", "Connecting…")
              : stage === "done"
                ? t("连接已结束", "Session ended")
                : t("连接相机", "Pair camera")}
          </h1>
          {stage === "pair" ? (
            <form
              onSubmit={(e) => {
                e.preventDefault();
                run(async () => {
                  const r = await request("/pair", { Code: pin });
                  setPin("");
                  await start(r.Token);
                });
              }}
            >
              <p>
                {t(
                  "在相机的「系统设置 → Wi-Fi / NAS → 备份目标」中点「手机扫码设置」，输入后屏上的 8 位配对码。",
                  "On the camera, open System Settings → Wi-Fi / NAS → Backup destination and choose phone setup. Enter the 8-digit code from the rear screen.",
                )}
              </p>
              <input
                aria-label="PIN"
                inputMode="numeric"
                autoComplete="one-time-code"
                value={pin}
                onChange={(e) =>
                  setPin(e.target.value.replace(/\D/g, "").slice(0, 8))
                }
                placeholder="0000 0000"
              />
              <button className="primary" disabled={locked || pin.length !== 8}>
                {t("连接", "Connect")}
                <ChevronRight />
              </button>
            </form>
          ) : (
            <p role="status">{message}</p>
          )}
          {alert}
        </main>
      </div>
    );
  const Page = pages[tab][3];
  const ctx = {
    t,
    en,
    go,
    api,
    task,
    request,
    run,
    fail,
    diagnostic,
    refresh,
    close,
    live,
    saved,
    form,
    setForm,
    seconds,
    picked,
    setPicked,
    auditOpen,
    locked,
    online,
    blocked: locked || !online || busy(live) || live.Busy || paused(live),
  };
  return (
    <App.Provider value={ctx}>
      <div className="shell">
        <aside>
          <Brand />
          <nav>
            {pages.map(([cn, eng, Icon], i) => (
              <button
                key={eng}
                aria-current={tab === i ? "page" : undefined}
                onClick={() => go(i)}
              >
                <Icon />
                {t(cn, eng)}
              </button>
            ))}
          </nav>
          <div className="sideBottom">
            <div className="sideDevice">
              <Camera />
              <div>
                Action 5 Pro<small>{live.IP || "—"}</small>
              </div>
            </div>
            <button
              className="subtle"
              onClick={() =>
                close(
                  t(
                    "已退出管理页，请在相机上关闭配对。",
                    "Signed out. Close pairing on camera.",
                  ),
                )
              }
            >
              <LogOut />
              {t("退出管理", "Sign out")}
            </button>
          </div>
        </aside>
        <div className="workspace">
          <header className="bar">
            <h1>{t(pages[tab][0], pages[tab][1])}</h1>
            <div className="barRight">
              <span className={online ? "status" : "status offline"}>
                {online
                  ? t("已连接", "Connected")
                  : t("正在重连", "Reconnecting")}
              </span>
              <span
                className={"time " + (seconds <= 30 ? "warn" : "")}
                title={t("配对剩余时间", "Session time left")}
              >
                <Clock3 />
                {clock(seconds)}
              </span>
              {lang}
              <button
                className="small-exit subtle"
                aria-label={t("退出管理", "Sign out")}
                onClick={() =>
                  close(
                    t(
                      "已退出管理页，请在相机上关闭配对。",
                      "Signed out. Close pairing on camera.",
                    ),
                  )
                }
              >
                <LogOut />
              </button>
            </div>
          </header>
          {alert}
          {!online && (
            <div className="alert">
              {t(
                "暂时连不上相机，请检查 Wi-Fi。连接恢复前不更新数据。",
                "Check Wi-Fi. Values may be out of date.",
              )}
            </div>
          )}
          <main key={tab}>
            <Page />
          </main>
        </div>
      </div>
    </App.Provider>
  );
}
