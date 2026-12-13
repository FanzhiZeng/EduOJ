"""Submit two practice answers using a dedicated student in the EduOJ guide course."""
import argparse
import getpass
import os
import re

from playwright.sync_api import expect, sync_playwright


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--student", default="eduoj_student")
    args = parser.parse_args()
    password = os.getenv("EDUOJ_VERIFY_STUDENT_PASSWORD") or getpass.getpass("Demo student password: ")
    with sync_playwright() as pw:
        browser = pw.chromium.launch(channel="chrome", headless=True, args=["--no-proxy-server"])
        page = browser.new_page()
        page.goto(args.url)
        page.get_by_label("用户名或邮箱").fill(args.student)
        page.get_by_label("密码", exact=True).fill(password)
        page.get_by_role("button", name="登录", exact=True).click()
        with page.expect_response(lambda r: re.search(r"/api/v1/courses/\d+$", r.url)) as loaded:
            page.get_by_role("button", name=re.compile("EduOJ 使用教学")).click()
        assert loaded.value.status == 200
        course = loaded.value.json()["data"]
        checks = (
            ("在哪里查看本题最高分？", "radio", "A · 课程成绩簿", "正确", 10),
            ("公开测试点能怎样使用？", "checkbox", "A · 按需查看限量预览", "部分正确", 5),
        )
        for title, role, option, status, score in checks:
            target = next(c for c in course["choices"] if c["title"] == title)
            page.locator(f'[data-lesson-id="{target["lesson_id"]}"]').click()
            problem = page.locator("article").filter(has=page.get_by_role("heading", name=title, exact=True))
            expect(problem.get_by_text("题目解析", exact=True)).to_have_count(0)
            problem.get_by_role(role, name=option).check()
            with page.expect_response(lambda r: r.url.endswith("/submissions") and r.request.method == "POST") as sent:
                problem.get_by_role("button", name="提交答案").click()
            assert sent.value.status == 201
            result = sent.value.json()["data"]
            assert result["score"] == score and result["explanation_md"]
            expect(problem.get_by_text(f"{status} · {score} / 10 分")).to_be_visible()
            problem.get_by_role("button", name="我的作答记录").click()
            expect(problem.get_by_text(re.compile(r"^#" + str(result["id"]) + " ·"))).to_be_visible()
        page.get_by_role("button", name="成绩簿").click()
        for title, _, _, _, score in checks:
            row = page.get_by_role("row").filter(has_text=title)
            expect(row).to_be_visible()
            assert float(row.get_by_role("cell").last.inner_text()) >= score
        print("PASS: live Chrome single-choice score, partial credit, feedback, attempt history and gradebook")
        browser.close()


if __name__ == "__main__":
    main()
