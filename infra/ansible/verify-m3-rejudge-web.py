"""Exercise SSE and rejudge only the submission created by this run."""
import argparse
import getpass
import os
import re

from playwright.sync_api import expect, sync_playwright


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--teacher", default="eduoj_teacher")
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
            page.get_by_role("button", name=re.compile("Python 语言入门")).click()
        assert loaded.value.status == 200
        course = loaded.value.json()["data"]
        target = next(e for e in course["exercises"] if e["title"] == "两数之和")
        page.locator(f'[data-lesson-id="{target["lesson_id"]}"]').click()
        problem = page.locator("article.problem").filter(has=page.get_by_role("heading", name="两数之和", exact=True))
        problem.get_by_label("提交语言").select_option("python3")
        editor = problem.get_by_label("Python 3 代码")
        editor.click()
        editor.press("ControlOrMeta+a")
        page.keyboard.insert_text("import sys\nprint(sum(map(int, sys.stdin.read().split())))\n")
        with page.expect_response(lambda r: "/submissions/stream?id=" in r.url) as stream:
            with page.expect_response(lambda r: r.url.endswith("/submissions") and r.request.method == "POST") as sent:
                problem.get_by_role("button", name="试答判题").click()
        assert sent.value.status == 201
        data = sent.value.json()["data"]
        sid, original = data["submission_id"], data["run_id"]
        assert stream.value.url.endswith(f"/stream?id={sid}")
        assert stream.value.status == 200 and stream.value.headers["content-type"].startswith("text/event-stream")
        expect(problem.locator(".verdict")).to_contain_text("AC · 100 分", timeout=45000)
        page.get_by_role("button", name="提交审阅", exact=True).click()
        row = page.get_by_role("row").filter(has=page.get_by_role("button", name=f"#{sid}", exact=True))
        expect(row.get_by_text("试答", exact=True)).to_be_visible()
        row.get_by_role("button", name=f"#{sid}", exact=True).click()
        detail = page.locator(".review-detail")
        expect(detail.locator("pre").first).to_contain_text("sys.stdin.read")
        detail.get_by_label("重判原因（选填）").fill("M3 单条重判验收")
        page.once("dialog", lambda dialog: dialog.accept())
        with page.expect_response(lambda r: r.url.endswith(f"/submissions/{sid}/rejudge")) as result:
            detail.get_by_role("button", name=f"重判提交 #{sid}", exact=True).click()
        assert result.value.status == 202 and result.value.json()["data"]["queued"] == 1
        expect(detail.locator("summary").first).to_contain_text("重判 · AC · 100 / 100 · 当前有效", timeout=45000)
        expect(detail.locator("summary").last).to_contain_text(f"#{original} · 初判")
        expect(detail.locator("summary")).to_have_count(2)
        print(f"PASS SSE, submission {sid}, original run {original}, rejudge AC 100/100")
        browser.close()


if __name__ == "__main__":
    main()
