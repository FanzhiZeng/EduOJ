"""Compare a staff member's read-only preview with an enrolled student's course."""
import argparse
import getpass
import os
import re

from playwright.sync_api import expect, sync_playwright


def open_course(browser, args, role):
    user = getattr(args, role)
    password = os.getenv(f"EDUOJ_VERIFY_{role.upper()}_PASSWORD") or getpass.getpass(f"{role} password: ")
    page = browser.new_page(viewport={"width": 390, "height": 844})
    page.goto(args.url)
    page.get_by_label("用户名或邮箱").fill(user)
    page.get_by_label("密码", exact=True).fill(password)
    page.get_by_role("button", name="登录", exact=True).click()
    with page.expect_response(lambda r: re.search(r"/api/v1/courses/\d+$", r.url)) as loaded:
        page.get_by_role("button", name=re.compile(re.escape(args.course))).click()
    assert loaded.value.status == 200
    return page, loaded.value.json()["data"]


def verify(browser, args):
    teacher, course = open_course(browser, args, "teacher")
    student, expected = open_course(browser, args, "student")
    assert expected["role"] == "student" and expected["id"] == course["id"]
    expect(student.get_by_text("查看学生视图")).to_have_count(0)
    writes = []
    teacher.on("request", lambda req: writes.append(req.method)
               if req.method not in ("GET", "HEAD") and "/api/v1/" in req.url and "/auth/" not in req.url else None)
    with teacher.expect_response(lambda r: r.url.endswith("?view=student")) as preview:
        teacher.get_by_text("查看学生视图", exact=True).click()
    assert preview.value.status == 200
    assert preview.value.json()["data"] == expected, "Student and preview payloads differ"
    expect(teacher.get_by_role("heading", name=args.course, exact=True)).to_be_visible()
    for name in ("保存设置", "新增课时", "编辑课时", "提交答案", "提交判题", "我的作答记录",
                 "我的提交", "成绩簿", "选课与成员", "提交审阅", "开始授课", "关闭学习入口"):
        expect(teacher.get_by_role("button", name=name, exact=True)).to_have_count(0)
    for page in (teacher, student):
        expect(page.locator(".lesson")).to_have_count(len(expected["lessons"]))
        expect(page.locator("article.problem")).to_have_count(len(expected["exercises"]) + len(expected["choices"]))
        assert page.evaluate("document.documentElement.scrollWidth <= window.innerWidth")
    teacher.get_by_text("返回教学工作台", exact=True).click()
    expect(teacher.get_by_text("查看学生视图", exact=True)).to_be_visible()
    assert not writes
    print("PASS staff preview, student content, narrow layout and return to staff view")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--course", default="EduOJ 使用教学")
    parser.add_argument("--teacher", default="eduoj_teacher")
    parser.add_argument("--student", default="eduoj_student")
    with sync_playwright() as pw:
        chrome = pw.chromium.launch(channel="chrome", headless=True, args=["--no-proxy-server"])
        verify(chrome, parser.parse_args())
        chrome.close()
