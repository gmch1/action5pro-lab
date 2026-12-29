import { useEffect, useState } from "react";
import {
  ShieldCheck,
  RefreshCw,
  ChevronLeft,
  ChevronRight,
  Eye,
  Info,
  Trash2,
  Download,
  Upload,
} from "lucide-react";
import { useApp, size, stamp, describe, download } from "./shared";

function mediaLabel(t, d) {
  if (!d.Media) return describe(t, d.Message);
  const { Width, Height, Duration, FPS, Channels, SampleRate } = d.Media;
  const fields = [];
  if (Width && Height) fields.push(`${Width} × ${Height}`);
  if (Duration) {
    const seconds = Math.round(Duration * 100) / 100;
    if (seconds < 60) fields.push(t(`${seconds} 秒`, `${seconds} s`));
    else {
      const total = Math.round(seconds);
      const mm = Math.floor(total / 60),
        ss = total % 60;
      fields.push(
        t(
          `${mm} 分${ss ? " " + ss + " 秒" : ""}`,
          `${mm} min${ss ? " " + ss + " s" : ""}`,
        ),
      );
    }
  }
  if (FPS) fields.push(`${Number(FPS.toFixed(2))} fps`);
  if (SampleRate) fields.push(`${SampleRate / 1000} kHz`);
  if (Channels) fields.push(t(`${Channels} 声道`, `${Channels} ch`));
  return fields.join(" · ") || describe(t, "no_details");
}

function MediaRow({ entry: x, checked, toggle }) {
  const { api, run, diagnostic, blocked, t } = useApp();
  const [image, setImage] = useState(""),
    [info, setInfo] = useState("");
  useEffect(
    () => () => {
      if (image) URL.revokeObjectURL(image);
    },
    [image],
  );
  const preview = /\.(mp4|mov|lrf|jpe?g)$/i.test(x.Name);
  return (
    <article className="mediaRow">
      <div className="fileLine">
        <label>
          <input type="checkbox" checked={checked} onChange={toggle} />
          <span>
            <b>{x.Name.split("/").pop()}</b>
            <small>
              {x.Name.startsWith("SD/") ? "SD · " : ""}
              {stamp(x.Modified)} · {size(x.Size)}
            </small>
          </span>
        </label>
        <div className="fileTools">
          <span className={x.State === "verified" ? "green" : "warn"}>
            {describe(t, x.State)}
          </span>
          {preview && (
            <button
              className="square"
              title={t("查看缩略图", "Thumbnail")}
              aria-label={t("查看缩略图", "Thumbnail")}
              disabled={blocked}
              onClick={() =>
                image
                  ? setImage("")
                  : run(async () =>
                      setImage(
                        URL.createObjectURL(
                          await api("thumbnail", { ID: x.ID }),
                        ),
                      ),
                    )
              }
            >
              <Eye />
            </button>
          )}
          <button
            className="square"
            title={t("文件详情", "File details")}
            aria-label={t("文件详情", "File details")}
            disabled={blocked}
            onClick={() =>
              info
                ? setInfo("")
                : run(async () => {
                    const d = (await diagnostic("details", { ID: x.ID }))
                      .Diagnostic;
                    setInfo(mediaLabel(t, d));
                  })
            }
          >
            <Info />
          </button>
        </div>
      </div>
      {image && <img alt={t("素材预览", "Preview")} src={image} />}
      {info && (
        <p>
          {x.Name}
          <br />
          {info}
        </p>
      )}
    </article>
  );
}
export function Library() {
  const {
    api,
    t,
    task,
    run,
    diagnostic,
    fail,
    picked,
    setPicked,
    auditOpen,
    blocked,
    live,
  } = useApp();
  const [files, setFiles] = useState([]),
    [page, setPage] = useState(0),
    [filters, setFilters] = useState({}),
    [report, setReport] = useState(null),
    [loading, setLoading] = useState(true);
  const [open, setOpen] = useState(auditOpen);
  const [removal, setRemoval] = useState("");
  const day = (x) => stamp(x.Modified).slice(0, 10);
  const folder = (x) => x.Name.slice(0, x.Name.lastIndexOf("/") + 1);
  const hasCard = live.Storage?.some((m) => m.Name === "SD");
  const hasInternal = live.Storage?.some((m) => m.Name === "Internal");
  function updateFiles(list) {
    const keys = new Set(list.map((x) => x.ID));
    setPicked((prev) => new Set([...prev].filter((k) => keys.has(k))));
    // A removed day/folder has no option left. Don't keep applying a hidden filter.
    setFilters((prev) => {
      const next = { ...prev };
      if (prev.day && !list.some((x) => day(x) === prev.day)) delete next.day;
      if (prev.folder && !list.some((x) => folder(x) === prev.folder))
        delete next.folder;
      return next;
    });
    setFiles(list);
    setPage(0);
  }
  async function reload() {
    setLoading(true);
    try {
      updateFiles(await api("files"));
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    reload().catch(fail);
  }, []);
  useEffect(() => {
    let current = true;
    setReport(null);
    if (open && live.ReportReady) {
      api("report")
        .then((rows) => {
          if (current) setReport(rows);
        })
        .catch((e) => {
          if (current) fail(e);
        });
    }
    return () => {
      current = false;
    };
  }, [open, live.ReportReady, live.ControlKey]);
  const matches = files.filter(
    (x) =>
      (!filters.day || day(x) === filters.day) &&
      (!filters.folder || folder(x) === filters.folder) &&
      (!filters.state || filters.state === x.State) &&
      (!filters.source || x.Name.startsWith(filters.source)),
  );
  const items = matches.slice(page * 10, page * 10 + 10);
  const selected = files.filter((x) => picked.has(x.ID)),
    outside = picked.size - items.filter((x) => picked.has(x.ID)).length;
  function pick(rows) {
    setRemoval("");
    const next = new Set(picked);
    for (const x of rows) if (next.size < 512) next.add(x.ID);
    setPicked(next);
  }
  function filter(name, label, options) {
    return (
      <select
        aria-label={label}
        id={name}
        value={filters[name] || ""}
        onChange={(e) => {
          setPage(0);
          setFilters({ ...filters, [name]: e.target.value });
        }}
      >
        <option value="">{label}</option>
        {options.map(([key, v]) => (
          <option key={key} value={key}>
            {v}
          </option>
        ))}
      </select>
    );
  }
  function change(n) {
    setPage(n);
    document.getElementById("files").scrollIntoView({ block: "start" });
  }
  async function release() {
    const x = selected[0];
    if (
      !confirm(
        t(
          "先重新核对这个文件的备份？这一步不会删除原片。",
          "Recheck the backup first? This step does not delete files.",
        ),
      )
    )
      return;
    const v = await diagnostic("prepare_release", { ID: x.ID });
    if (v.ReleaseID !== x.ID || !v.ReleaseCode)
      throw Error(
        t(
          "没有通过检查，请保留原片。",
          "Keep the original. Verification did not pass.",
        ),
      );
    const name = x.Name.split("/").pop();
    if (
      prompt(
        t(
          "永久删除相机上的原片？输入完整文件名确认。",
          "Permanently delete from the camera? Type the exact filename.",
        ) +
          "\n" +
          x.Name +
          "\n" +
          name,
      ) !== name
    )
      return;
    const result = await diagnostic("release", {
      ID: x.ID,
      Op: name,
      Key: v.ReleaseCode,
    });
    if (result.Diagnostic.Message !== "removed")
      throw Error(
        t("未确认删除，请检查机身。", "Check the camera for the result."),
      );
    updateFiles(files.filter((file) => file.ID !== x.ID));
    try {
      await reload();
      setRemoval(
        t(
          "已删除相机上的原片，NAS 备份已保留。",
          "Removed the original. The NAS copy remains.",
        ),
      );
    } catch {
      setRemoval(
        t(
          "原片已删除，列表未更新。请点「刷新」。",
          "Original removed. Refresh the file list.",
        ),
      );
    }
  }
  return (
    <div className="stack">
      <details
        className="panel"
        open={open}
        onToggle={(e) => setOpen(e.currentTarget.open)}
      >
        <summary>
          <ShieldCheck />
          {t("清卡前检查", "Check before clearing")}
        </summary>
        <p>
          {!hasInternal
            ? t(
                "无法确认存储状态，请先检查相机。",
                "Cannot confirm storage. Check the camera first.",
              )
            : hasCard
              ? t(
                  "检查内置存储和 SD 卡中所有日期的素材，不上传也不删除。",
                  "Check all dates on internal storage and the SD card without changing files.",
                )
              : t(
                  "未检测到 SD 卡，仅检查内置存储中所有日期的素材。",
                  "No SD card detected. Only internal storage will be checked, for all dates.",
                )}
        </p>
        <div className="row">
          <button
            id="auditall"
            disabled={blocked || !hasInternal}
            onClick={() => task(hasCard ? "auditcard" : "auditall")}
          >
            {t("开始检查", "Start check")}
          </button>
        </div>
        {report?.length > 0 && (
          <div id="auditReport">
            <p>
              {t("已核验", "Verified")}{" "}
              {report.filter((x) => x.State === "verified").length} /{" "}
              {report.length}
            </p>
            <small>
              {t("本次报告", "This report")} · {t("内置存储", "Internal")}{" "}
              {report.filter((x) => x.Name.startsWith("Internal/")).length} ·{" "}
              {t("SD 卡", "SD card")}{" "}
              {report.filter((x) => x.Name.startsWith("SD/")).length}
            </small>
            {report
              .filter((x) => x.State !== "verified")
              .map((x) => (
                <small key={x.ID}>
                  {describe(t, x.State)} · {x.Name}
                </small>
              ))}
            <button onClick={() => download("action-audit", report)}>
              <Download />
              {t("导出报告", "Export report")}
            </button>
          </div>
        )}
      </details>
      <section className="panel">
        <div className="title">
          <h2>
            {t("挑选文件", "Choose files")} · {matches.length}
          </h2>
          <button
            className="text"
            disabled={loading}
            onClick={() => run(reload)}
          >
            <RefreshCw />
            {t("刷新", "Refresh")}
          </button>
        </div>
        <div className="filters">
          {filter(
            "day",
            t("全部日期", "All dates"),
            [...new Set(files.map(day))]
              .sort()
              .reverse()
              .map((k) => [k, k]),
          )}
          {filter(
            "state",
            t("全部状态", "All states"),
            ["pending", "verified", "missing", "mismatch"].map((k) => [
              k,
              describe(t, k),
            ]),
          )}
          {filter("source", t("全部来源", "All sources"), [
            ["Internal/", t("内置存储", "Internal")],
            ["SD/", "SD"],
          ])}
          {filter(
            "folder",
            t("全部目录", "All folders"),
            [...new Set(files.map(folder))].map((k) => [k, k]),
          )}
        </div>
        <div className="row compact">
          <button
            id="selectAll"
            onClick={() => pick(items)}
            disabled={!items.length || picked.size >= 512}
          >
            {t("全选本页", "Select page")}
          </button>
          <button
            id="pickAll"
            disabled={!matches.length || picked.size >= 512}
            onClick={() => pick(matches)}
          >
            {matches.length > 512
              ? t("最多选 512 个", "Up to 512")
              : t("全选结果", "Select all")}
          </button>
          <button
            id="clearAll"
            disabled={!picked.size}
            onClick={() => setPicked(new Set())}
          >
            {t("清空选择", "Clear")}
          </button>
        </div>
        <div id="files">
          {items.map((x) => (
            <MediaRow
              key={x.ID}
              entry={x}
              checked={picked.has(x.ID)}
              toggle={() => {
                if (!picked.has(x.ID)) pick([x]);
                else {
                  const next = new Set(picked);
                  next.delete(x.ID);
                  setPicked(next);
                }
              }}
            />
          ))}
          {!items.length && (
            <p>
              {loading
                ? t("正在读取…", "Loading…")
                : t(
                    "没有符合条件的文件。刚录完的视频请等 30 秒再刷新。",
                    "No matching files. Allow 30 seconds for recent clips.",
                  )}
            </p>
          )}
        </div>
        <div className="pager">
          <button disabled={!page} onClick={() => change(page - 1)}>
            <ChevronLeft />
            {t("上一页", "Previous")}
          </button>
          <small>
            {page + 1} / {Math.max(1, Math.ceil(matches.length / 10))}
          </small>
          <button
            id="next"
            disabled={(page + 1) * 10 >= matches.length}
            onClick={() => change(page + 1)}
          >
            {t("下一页", "Next")}
            <ChevronRight />
          </button>
        </div>
      </section>
      <details className="panel dangerPanel">
        <summary>
          <Trash2 />
          {t("删除相机上的一个原片", "Remove one original")}
        </summary>
        {removal && <p role="status">{removal}</p>}
        <p>
          {t(
            "请先点「检查备份」，再选一个已核验的文件。相机会再次检查副本，输入完整文件名后永久删除原片。请确保另有独立备份。",
            "Run Check backup first. Select one verified file, recheck the copy, then type its name to delete it permanently. Keep an independent backup.",
          )}
        </p>
        <button
          className="danger"
          disabled={
            blocked ||
            !live.CanPrepareRelease ||
            selected.length !== 1 ||
            selected[0].State !== "verified"
          }
          onClick={() => run(release)}
        >
          {t("删除前再检查一次", "Recheck before removal")}
        </button>
      </details>
      <div className="dock">
        <small>
          {size(selected.reduce((n, x) => n + x.Size, 0))}
          {outside > 0 ? " · " + t("其他页面 ", "Other pages ") + outside : ""}
        </small>
        <button id="audit" disabled={blocked} onClick={() => task("audit")}>
          {t("检查备份", "Check backup")}
        </button>
        <button
          id="send"
          className="primary"
          disabled={blocked || !picked.size || picked.size > 512}
          onClick={() => {
            if (confirm(t("备份选中的文件？", "Back up selected files?")))
              task("selected", { Keys: [...picked] });
          }}
        >
          <Upload />
          {t("备份 ", "Upload ")}
          {picked.size}
          {t(" 个文件", " files")}
        </button>
      </div>
    </div>
  );
}
