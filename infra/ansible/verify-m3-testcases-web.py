"""Read-only browser smoke test for the deployed Python demo and protected testcase downloads."""
import argparse
import getpass
import os
import re
from pathlib import Path

from playwright.sync_api import expect, sync_playwright


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--teacher", default="eduoj_teacher")
    parser.add_argument("--course", default="Python 语言入门")
    args = parser.parse_args()
    password = os.getenv("EDUOJ_VERIFY_TEACHER_PASSWORD") or getpass.getpass("Demo teacher password: ")

    with sync_playwright() as pw:
        browser = pw.chromium.launch(channel="chrome", headless=True, args=["--no-proxy-server"])
        page = browser.new_page()
        page.goto(args.url)
        page.get_by_label("用户名或邮箱").fill(args.teacher)
        page.get_by_label("密码", exact=True).fill(password)
        page.get_by_role("button", name="登录", exact=True).click()
        with page.expect_response(lambda r: re.search(r"/api/v1/courses/\d+$", r.url)) as loaded:
            page.get_by_role("button", name=re.compile(re.escape(args.course))).click()
        assert loaded.value.status == 200
        course = loaded.value.json()["data"]
        target = course["exercises"][0]
        page.locator(f'[data-lesson-id="{target["lesson_id"]}"]').click()
        problem = page.locator("article.problem").filter(has=page.get_by_role("heading",name=target["title"],exact=True))
        expect(problem).to_be_visible()
        with page.expect_response(lambda r: r.url.endswith("/testcases")) as listing:
            problem.get_by_text("测试点", exact=True).click()
        metadata = listing.value.json()["data"]
        assert metadata, "The selected demo exercise needs at least one testcase"
        first = metadata[0]
        row = problem.locator("section").filter(
            has=page.get_by_role("heading", name=f"测试点 {first['case_no']}", exact=True)
        )
        with page.expect_response(lambda r: r.url.endswith("/preview")) as loaded:
            row.get_by_role("button", name="查看数据").click()
        preview = loaded.value.json()["data"]["input"]
        assert len(preview["text"]) <= 4000 and preview["bytes"] == first["input_bytes"]
        with page.expect_download() as downloaded, page.expect_response(
            lambda r: r.url.endswith("/download?part=in")
        ) as delivered:
            row.get_by_role("button", name="下载输入").click()
        response = delivered.value
        assert response.status == 200
        assert sorted(value.strip().lower() for value in response.headers["cache-control"].split(",")) == ["no-store", "private"]
        node = response.headers["x-eduoj-node"]
        assert node and "attachment" in response.headers["content-disposition"]
        file = Path(downloaded.value.path())
        assert file.stat().st_size == preview["bytes"]
        if not preview["truncated"]:
            assert file.read_bytes() == preview["text"].encode("utf-8")
        guest = browser.new_context()
        guest_page = guest.new_page()
        guest_page.goto(args.url)
        status = guest_page.evaluate(
            "(url) => fetch(url, {credentials: 'omit', cache: 'no-store'}).then(r => r.status)",
            response.url,
        )
        assert status == 403, f"anonymous download returned {status}"
        print(f"PASS: HTTPS teacher preview, complete file, protected download headers on {node}, anonymous request denied")
        browser.close()


if __name__ == "__main__":
    main()
