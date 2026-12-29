"""Run the packaged Next.js export in Chromium with synthetic data, no device writes."""

import os
import unittest
import zipfile
from pathlib import Path
from urllib.parse import urlsplit

try:
    from playwright.sync_api import expect, sync_playwright
except ImportError:
    sync_playwright = None


@unittest.skipIf(sync_playwright is None, "optional Playwright browser tests")
class ConsoleTests(unittest.TestCase):
    def test_responsive_console(self):
        site = zipfile.ZipFile(Path(__file__).parent / "cmd/camerad/site.zip")
        self.addCleanup(site.close)
        settings = dict(
            Host="192.168.1.10",
            Share="media",
            Path="Action5Pro",
            User="demo",
            SSID="Home-5G",
            Switch=True,
            Days=0,
            DateFolder="",
            Protocol="",
            Port=0,
        )
        rows = [
            dict(
                Current=True,
                Phase="verified",
                Trigger=kind,
                At=1798404400 - i * 3600,
                Count=16,
                Verified=16,
                Uploaded=12,
                Existing=4,
                Duration=42,
                Sent=350000000,
                Resumed=1500,
                File="",
            )
            for i, kind in enumerate(["charge", "audit", "start"])
        ]
        files = [
            dict(
                ID=str(i),
                Name="Internal/100MEDIA/"
                + (
                    "x" * 190
                    if i == 9
                    else ("DJI_20261228_" if i < 12 else "DJI_20261229_") + str(i).zfill(4)
                )
                + ".MP4",
                Modified=1798404400 + i * 60 if i < 12 else 1798504400,
                Size=24000000,
                State="pending",
            )
            for i in range(14)
        ]
        data = dict(
            Dashboard=dict(
                Scanned=True,
                Pending=len(files),
                PendingBytes=sum(x["Size"] for x in files),
                Free=491000000000,
                LastCheck=1798404400,
            ),
            History=rows,
            Remaining=175,
            Paused=False,
        )
        posts, errors = [], []
        live = dict(
            SettingsKey="settings1",
            ControlKey="current",
            Phase="pairing",
            Battery=95,
            Temp=360,
            Powered=True,
            SSID="Home-5G",
            IP="192.168.1.12",
            Version="release-demo",
            Signal=-48,
            Networks=[dict(SSID="Home-5G", Trusted=True, Auto=True)],
            Storage=[dict(Name="Internal", Free=32000000000, Total=50000000000)],
            Dashboard=data["Dashboard"],
            Diagnostic=dict(Message=""),
        )

        details = {
            "0": dict(Width=640, Height=360, FPS=25, Duration=60),
            "1": dict(SampleRate=48000, Channels=2, Duration=4.672),
            "2": dict(Width=8000, Height=4512),
        }

        def respond(route):
            req = route.request
            path = urlsplit(req.url).path
            if path == "/pair":
                self.assertEqual(req.post_data_json, {"Code": "00123456"})
                route.fulfill(json={"Token": "test"})
            elif path == "/manage":
                self.assertEqual(req.headers.get("authorization"), "Bearer test")
                action = req.post_data_json["Action"]
                if action == "files":
                    route.fulfill(json=files)
                elif action in ("prepare_release", "release"):
                    self.assertEqual(req.post_data_json["ID"], "fixture")
                    if action == "prepare_release":
                        live.update(
                            ReleaseID="fixture",
                            ReleaseCode="test-only",
                            Diagnostic=dict(Message="confirmed_copy"),
                        )
                    else:
                        self.assertEqual(req.post_data_json["Key"], "test-only")
                        self.assertEqual(req.post_data_json["Op"], "only.MP4")
                        self.assertEqual(files.pop()["ID"], "fixture")
                        live.update(ReleaseID="", ReleaseCode="", Diagnostic=dict(Message="removed"))
                    live.update(ReportID=action)
                    route.fulfill(json={"ReportID": action})
                elif action == "report":
                    route.fulfill(json=[dict(x, State="verified") for x in files])
                elif action == "camera":
                    route.fulfill(json={"State": [3, 0], "Mode": 1})
                elif action in ("details", "discover"):
                    token = "result-" + action + req.post_data_json.get("ID", "")
                    if action == "details":
                        media = details.get(req.post_data_json["ID"])
                        result = (
                            dict(Message="details", Media=media) if media else dict(Message="no_details")
                        )
                    else:
                        result = dict(Message="discover", Names=["192.168.1.20"])
                    live.update(ReportID=token, Diagnostic=result)
                    route.fulfill(json={"ReportID": token})
                elif action == "record":
                    self.assertEqual(req.post_data_json["Seconds"], 10)
                    self.assertEqual(req.post_data_json["Expected"], "current")
                    self.assertEqual(len(req.post_data_json["Client"]), 32)
                    live.update(Clip="recording", ClipID="clip", Busy=True)
                    route.fulfill(json=True)
                elif action == "stopRecord":
                    self.assertEqual(req.post_data_json["ID"], "clip")
                    live.update(Clip="finished", ClipID="", Busy=False)
                    route.fulfill(json=True)
                else:
                    route.fulfill(json=live)
            elif req.method == "POST":
                self.assertEqual(req.headers["x-settings-version"], live["SettingsKey"])
                posts.append(req.post_data_json)
                route.fulfill(status=202)
            elif path == "/settings":
                route.fulfill(json=settings, headers={"X-Settings-Version": live["SettingsKey"]})
            elif path == "/overview":
                route.fulfill(json=data)
            else:
                name = {"/": "index.html", "/en": "en.html"}.get(path, path[1:])
                if name not in site.namelist():
                    route.fulfill(status=404)
                    return
                mime = {".js": "application/javascript", ".css": "text/css", ".html": "text/html"}[
                    Path(name).suffix
                ]
                route.fulfill(
                    body=site.read(name),
                    content_type=mime + "; charset=utf-8",
                    headers={
                        "Content-Security-Policy": "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; img-src blob:"
                    },
                )

        with sync_playwright() as api:
            output = os.getenv("ACTION_SCREENSHOTS")
            browser = api.chromium.launch(
                executable_path=os.getenv("CHROMIUM"),
                # Repaint the full frame after hydration for repeatable captures.
                args=["--disable-partial-raster"] if output else [],
            )
            page = browser.new_page(timezone_id="Asia/Shanghai", locale="zh-CN")
            # The Xiaomi browser on the Android 13 test phone uses Chromium 100.
            # It supports AbortController but lacks AbortSignal.timeout.
            page.add_init_script("Object.defineProperty(AbortSignal, 'timeout', {value:undefined})")

            def capture(name):
                if not output:
                    return
                Path(output).mkdir(parents=True, exist_ok=True)
                page.mouse.move(0, 0)
                page.evaluate("document.fonts.ready")
                page.screenshot(
                    path=str(Path(output) / (name + ".png")), animations="disabled", caret="hide"
                )

            if output:
                # Freeze the displayed demo clock only. Requests and polling still run.
                page.add_init_script("Date.now = () => 1798404400000")
            page.set_default_timeout(7000)
            page.on("pageerror", lambda e: errors.append(str(e)))
            page.route("**/*", respond)
            page.set_viewport_size(dict(width=390, height=900))
            page.goto("https://camera/en")
            expect(page.locator(".pairBox p")).to_contain_text("System Settings")
            page.goto("https://camera/")
            expect(page.locator(".pairBox p")).to_contain_text("Wi-Fi / NAS → 备份目标")
            capture("pair")
            page.fill("[aria-label=PIN]", "00123456")
            page.locator(".pairBox button.primary").click()
            expect(page.locator("#start")).to_be_visible()
            page.goto("about:blank")
            settings.update(
                MirrorHost="192.168.1.20", MirrorPath="copy", MirrorShare="archive", MirrorSSID="Home-5G"
            )
            page.goto("https://camera/#test")
            expect(page.locator(".destination b")).to_have_text("192.168.1.20 / archive / copy")
            settings.update(MirrorSSID="")
            page.goto("about:blank")
            page.goto("https://camera/#test")
            expect(page.locator(".destination b")).to_have_count(2)
            page.locator("nav button").nth(3).click()
            expect(page.get_by_text("只测第一台 NAS", exact=False)).to_be_visible()
            page.get_by_text("搜索 NAS", exact=True).click()
            page.get_by_text("手动填写 NAS 地址", exact=True).click()
            expect(page.locator("[name=Host]")).to_have_value(settings["Host"])
            for k in ("MirrorSSID", "MirrorHost", "MirrorPath", "MirrorShare"):
                del settings[k]
            settings["Minimum"] = 50
            page.goto("about:blank")
            page.goto("https://camera/#test")
            expect(page.locator("#start")).to_be_visible()
            self.assertFalse(page.locator("#cancel").is_visible())
            self.assertFalse(page.locator("#pause").is_visible())
            self.assertNotIn("#", page.url)
            expect(page.locator(".metrics")).to_contain_text("14 个文件")
            live["Dashboard"].update(Pending=0, PendingBytes=0)
            expect(page.get_by_text("没有新文件", exact=True)).to_be_visible()
            self.assertTrue(page.locator("#start").is_hidden())
            capture("empty")
            live.update(Phase="verified", Trigger="audit")
            expect(page.locator(".notice")).to_have_text("已核验")
            self.assertTrue(page.locator("#start").is_hidden())
            live.update(Phase="pairing", Trigger="auditall", ReportReady=True)
            expect(page.get_by_text("查看检查结果", exact=True)).to_be_visible()
            self.assertTrue(page.locator("#start").is_hidden())
            live.update(Phase="mismatch", Trigger="audit", ReportReady=False)
            live["Dashboard"].update(AuditMissing=1, AuditDifferent=0, Pending=1)
            expect(page.locator(".notice")).to_contain_text("NAS 上缺少 1 个文件")
            self.assertNotIn("内容不同", page.locator(".notice").inner_text())
            live["Dashboard"].update(AuditDifferent=2)
            expect(page.locator(".notice")).to_contain_text("缺少 1 个文件，2 个文件内容不同")
            live.update(Phase="empty", Trigger="", ReportReady=False)
            live["Dashboard"].update(AuditMissing=0, AuditDifferent=0)
            live["Dashboard"].update(Pending=len(files), PendingBytes=sum(x["Size"] for x in files))
            expect(page.locator("#start")).to_be_visible()
            self.assertNotIn("没有可备份的文件", page.locator(".backup").inner_text())
            page.locator("#quickAudit").click()
            expect(page.get_by_text("未检测到 SD 卡，仅检查", exact=False)).to_be_visible()
            storage = live["Storage"]
            live.update(Storage=[])
            expect(page.locator("#auditall")).to_be_disabled()
            live.update(Storage=storage + [dict(Name="SD", Free=100000000, Total=200000000)])
            expect(page.get_by_text("检查内置存储和 SD 卡", exact=False)).to_be_visible()
            expect(page.locator("#auditall")).to_be_enabled()
            live.update(ReportReady=True)
            expect(page.locator("#auditReport")).to_contain_text("内置存储 14 · SD 卡 0")
            live.update(Storage=storage, ReportReady=False)
            page.locator("nav button").first.click()
            live.update(Phase="recheck", Trigger="audit", Count=14, Index=2, Percent=20)
            expect(page.locator("#cancel")).to_have_text("停止检查")
            self.assertTrue(page.locator("#start").is_hidden())
            live.update(Phase="paused")
            expect(page.locator("#start")).to_have_text("继续检查")
            live.update(Phase="idle", Trigger="")
            expect(page.locator("#start")).to_have_text("开始备份")
            page.locator("#quickFiles").click()
            page.locator("#files input").first.wait_for()
            for index, text in enumerate(
                (
                    "640 × 360 · 1 分 · 25 fps",
                    "4.67 秒 · 48 kHz · 2 声道",
                    "8000 × 4512",
                    "暂时无法读取文件详情。",
                )
            ):
                item = page.locator(".mediaRow").nth(index)
                button = item.get_by_role("button", name="文件详情")
                button.click()
                expect(item.locator("p")).to_contain_text(text)
                if index == 2:
                    self.assertNotIn("fps", item.locator("p").inner_text())
                button.click()
            page.select_option("#day", index=2)
            page.locator("#pickAll").click()
            self.assertIn("12 个文件", page.locator("#send").inner_text())
            page.locator("#next").click()
            self.assertEqual(page.locator("#files input:checked").count(), 2)
            page.locator("#clearAll").click()
            self.assertTrue(page.locator("#send").is_disabled())
            page.on("dialog", lambda d: d.accept("only.MP4") if d.type == "prompt" else d.accept())
            files.append(
                dict(
                    files[0],
                    ID="fixture",
                    Name="Internal/Test/only.MP4",
                    State="verified",
                    Modified=1798100000,
                )
            )
            page.locator("nav button").first.click()
            page.locator("#quickFiles").click()
            page.select_option("#folder", "Internal/Test/")
            page.select_option("#day", index=3)
            expect(page.locator(".mediaRow b")).to_have_text("only.MP4")
            page.locator(".mediaRow input").check()
            page.locator(".dangerPanel summary").click()
            recheck = page.locator(".dangerPanel button.danger")
            expect(recheck).to_be_disabled()
            live.update(CanPrepareRelease=True)
            expect(recheck).to_be_enabled()
            recheck.click()
            expect(page.locator(".dangerPanel [role=status]")).to_contain_text("NAS 备份已保留")
            expect(page.locator("#day")).to_have_value("")
            expect(page.locator("#folder")).to_have_value("")
            expect(page.locator(".mediaRow")).to_have_count(10)
            expect(page.locator("#send")).to_be_disabled()
            live.update(CanPrepareRelease=False)
            live.update(Battery=45)
            page.locator("nav button").nth(2).click()
            expect(page.get_by_role("status")).to_contain_text("请先充电至 50%")
            expect(page.locator(".primary")).to_be_disabled()
            live.update(Battery=95, Temp=-1)
            expect(page.get_by_role("status")).to_contain_text("电池温度")
            live.update(Temp=360, Storage=[])
            expect(page.get_by_role("status")).to_contain_text("暂时无法读取存储信息")
            live.update(Storage=storage + [dict(Name="SD", Free=100000000, Total=200000000)])
            expect(page.get_by_role("status")).to_contain_text("未插 SD 卡")
            expect(page.locator(".primary")).to_be_disabled()
            live.update(Storage=storage)
            expect(page.locator(".primary")).to_be_enabled()
            page.get_by_text("10 秒", exact=True).click()
            page.locator(".primary").click()
            expect(page.locator(".stop")).to_be_visible()
            page.locator(".stop").click()
            expect(page.locator(".stop")).to_be_hidden()
            live.update(Phase="pairing", Trigger="", Clip="", Index=0, Count=0, Percent=0)
            settings["Minimum"] = 0
            page.goto("about:blank")
            page.goto("https://camera/#test")
            expect(page.locator("#start")).to_be_visible()
            for width in (320, 390, 768, 1024, 1440):
                page.set_viewport_size(dict(width=width, height=900))
                for tab in (0, 2, 3, 1, 4):
                    page.locator("nav button").nth(tab).click()
                    if tab == 1:
                        page.locator("#files input").first.wait_for()
                        page.locator("#selectAll").click()
                        self.assertTrue(page.locator("#send").is_enabled())
                    if tab == 2:
                        expect(page.get_by_text("录像待机")).to_be_visible()
                    self.assertTrue(page.evaluate("document.body.scrollWidth<=innerWidth"), (width, tab))
                    if width in (1440, 390, 768):
                        if tab == 1:
                            page.locator("#clearAll").click()
                            page.select_option("#day", index=2)
                            page.locator("#pickAll").click()
                            expect(page.locator("#send")).to_contain_text("12 个文件")
                        capture(f"console-{width}-{tab}")
            live["Networks"][0]["Trusted"] = False
            live["SettingsKey"] = "settings2"
            expect(page.locator("#save")).to_be_disabled()
            live["Networks"][0]["Trusted"] = True
            live["SettingsKey"] = "settings3"
            expect(page.locator("#save")).to_be_enabled()
            page.fill("[name=WiFiKey]", "sample-only")
            page.uncheck("[name=Switch]")
            self.assertEqual(page.locator("[name=Dashcam],[name=SD]").count(), 0)
            self.assertEqual(
                page.locator("[name=KeepBoth],[name=DateFolder],[name=Device],[name=Project]").count(), 0
            )
            page.select_option("[name=Days]", "7")
            page.locator("#save").click()
            expect(page.get_by_role("status")).to_contain_text("已提交")
            expect(page.get_by_role("status")).to_contain_text("备份目标已保存")
            self.assertEqual(posts[0]["Days"], 7)
            self.assertNotIn("WiFiKey", posts[0])
            self.assertEqual(page.locator("input").count(), 0)
            self.assertFalse(errors, errors)
            browser.close()
