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
                elif action == "report":
                    route.fulfill(json=[dict(x, State="verified") for x in files])
                elif action == "camera":
                    route.fulfill(json={"State": [3, 0], "Mode": 1})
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
            for k in ("MirrorSSID", "MirrorHost", "MirrorPath", "MirrorShare"):
                del settings[k]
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
            live.update(Phase="empty", Trigger="", ReportReady=False)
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
            page.select_option("#day", index=2)
            page.locator("#pickAll").click()
            self.assertIn("12 个文件", page.locator("#send").inner_text())
            page.locator("#next").click()
            self.assertEqual(page.locator("#files input:checked").count(), 2)
            page.locator("#clearAll").click()
            self.assertTrue(page.locator("#send").is_disabled())
            page.on("dialog", lambda d: d.accept())
            page.locator("nav button").nth(2).click()
            page.get_by_text("10 秒", exact=True).click()
            page.locator(".primary").click()
            expect(page.locator(".stop")).to_be_visible()
            page.locator(".stop").click()
            expect(page.locator(".stop")).to_be_hidden()
            live.update(Phase="pairing", Trigger="", Clip="", Index=0, Count=0, Percent=0)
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
