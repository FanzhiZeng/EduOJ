"""Exercise the deployed classroom with a trusted Chrome profile and two lab accounts."""
import argparse
import getpass
import http.client
import json
import socket
import ssl
from urllib.parse import urlsplit
import os
import re

from playwright.sync_api import expect, sync_playwright


def fill_password(page,password):
    try:
        page.get_by_label("密码", exact=True).fill(password)
    except Exception:
        raise RuntimeError("Password field unavailable") from None


def sign_in(page, base, username, password):
    page.goto(base)
    page.get_by_label("用户名或邮箱").fill(username)
    fill_password(page,password)
    page.get_by_role("button", name="登录", exact=True).click()
    expect(page.get_by_role("heading", name=re.compile(r"^(我的课程|全部课程)$"))).to_be_visible()


def verify_backends(base, addresses, sid, username, password):
    # Connect directly to each real server while retaining VIP SNI and certificate validation.
    host = urlsplit(base).hostname
    context = ssl.create_default_context()
    nodes = set()
    token = None
    for address in addresses:
        conn = http.client.HTTPSConnection(host, context=context, timeout=5)
        conn._create_connection = lambda _target, timeout, source_address=None: socket.create_connection((address,443),timeout,source_address)
        try:
            if token is None:
                conn.request("POST","/api/v1/auth/login",json.dumps({"login":username,"password":password}),
                             {"Content-Type":"application/json"})
                login_response = conn.getresponse()
                if login_response.status != 200:
                    raise RuntimeError("Cross-node sign-in failed")
                token = json.load(login_response)["data"]["access_token"]
            conn.request("GET","/api/v1/submissions/"+sid,headers={"Authorization":"Bearer "+token})
            response = conn.getresponse()
            node = response.getheader("X-EduOJ-Node")
            grade = json.load(response)["data"]
            if response.status != 200 or not node or str(grade["id"]) != sid or grade["score"] != 100 or grade["status"] != "AC":
                raise RuntimeError("Cross-node grade mismatch")
            nodes.add(node)
        finally:
            conn.close()
    if len(nodes) != len(addresses):
        raise RuntimeError("Expected a different node for each address")
    print("Submission #"+sid+" verified on "+", ".join(sorted(nodes)))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--student", required=True)
    parser.add_argument("--teacher", default="eduoj_teacher")
    parser.add_argument("--register-student", action="store_true")
    parser.add_argument("--backend-ip",action="append",default=[])
    args = parser.parse_args()
    teacher_pass = os.getenv("EDUOJ_VERIFY_TEACHER_PASSWORD") or getpass.getpass("Teacher password: ")
    student_pass = os.getenv("EDUOJ_VERIFY_STUDENT_PASSWORD") or getpass.getpass("Student password: ")
    with sync_playwright() as pw:
        browser = pw.chromium.launch(channel="chrome", headless=True, args=["--no-proxy-server"])
        teacher, student = browser.new_page(), browser.new_page()
        sign_in(teacher, args.url, args.teacher, teacher_pass)
        for title in ("EduOJ 使用教学", "Python 语言入门"):
            teacher.get_by_role("button", name=re.compile(title)).click()
            expect(teacher.get_by_role("heading", name=title, exact=True)).to_be_visible()
            opening = teacher.get_by_role("button", name="开始授课", exact=True)
            if opening.count():
                teacher.once("dialog", lambda dialog: dialog.accept())
                opening.click()
            expect(teacher.get_by_role("button", name="关闭学习入口", exact=True)).to_be_visible()
            if title == "EduOJ 使用教学":
                expand = teacher.get_by_role("button", name="全部展开", exact=True)
                if expand.count():
                    expand.click()
                heading = teacher.get_by_role("button",name="认识判题结果",exact=True)
                if not heading.count():
                    add = teacher.get_by_role("button", name="在本章新增课时", exact=True)
                    if add.count():
                        add.first.click()
                    else:
                        teacher.get_by_role("button", name="直接新增课时", exact=True).click()
                    teacher.get_by_label("课时标题").fill("认识判题结果")
                    teacher.get_by_label("Markdown 正文").fill("提交后先查看总判定，再查看每个测试点。\\n\\n- **AC** 表示通过。\\n- **WA** 表示答案与预期不同。\\n- 部分测试点通过时会得到部分分。\\n\\n修改代码后可以再次提交，成绩簿保留该题最高有效得分。")
                    teacher.get_by_label("课时可见",exact=True).check()
                    teacher.get_by_label("课件可见",exact=True).check()
                    teacher.get_by_role("button",name="保存课时").click()
                    expect(heading).to_be_visible()
            teacher.get_by_role("button", name="← 全部课程").click()
        if args.register_student:
            student.goto(args.url)
            student.get_by_role("button", name="创建账号").click()
            student.get_by_label("用户名", exact=True).fill(args.student)
            student.get_by_label("邮箱", exact=True).fill(args.student+"@example.invalid")
            fill_password(student,student_pass)
            student.get_by_role("button",name="注册并登录").click()
            expect(student.get_by_role("heading",name="我的课程",exact=True)).to_be_visible()
        else:
            sign_in(student,args.url,args.student,student_pass)
        expect(student.locator(".course-card, .course-home [role=status]").first).to_be_visible()
        expect(student.get_by_text("正在读取课程…", exact=True)).to_have_count(0)
        if not student.get_by_role("button", name=re.compile("Python 语言入门")).count():
            student.get_by_role("button", name="加入课程", exact=True).click()
        student.get_by_role("button", name=re.compile("Python 语言入门")).click()
        expect(student.get_by_role("heading",name="Python 语言入门",exact=True)).to_be_visible()
        join = student.get_by_role("button", name="加入课程",exact=True)
        if join.count():
            join.click()
        expect(student.get_by_label("提交语言")).to_be_visible()
        student.get_by_label("提交语言").select_option("python3")
        editor = student.get_by_label("Python 3 代码")
        editor.click()
        editor.press("ControlOrMeta+a")
        student.keyboard.insert_text("import sys\nprint(sum(map(int, sys.stdin.read().split())))")
        student.get_by_role("button",name="提交判题").click()
        result = student.locator(".verdict")
        expect(result).to_contain_text("100 分",timeout=60000)
        expect(result.locator("p")).to_have_count(4)
        teacher.get_by_role("button",name=re.compile("Python 语言入门")).click()
        teacher.get_by_role("button",name="成绩簿").click()
        row=teacher.get_by_role("row").filter(has_text=args.student)
        expect(teacher.get_by_role("columnheader",name=re.compile("两数之和"))).to_be_visible()
        expect(row).to_contain_text("100")
        if args.backend_ip:
            sid = re.search(r"#(\d+)",result.inner_text()).group(1)
            verify_backends(args.url,args.backend_ip,sid,args.student,student_pass)
        student.get_by_role("button",name="账号菜单",exact=True).click()
        student.get_by_role("button",name="退出",exact=True).click()
        expect(student.get_by_role("button",name="登录",exact=True)).to_be_visible()
        print("PASS: trusted HTTPS, learning access, student enrollment, Python AC (4/4), gradebook 100, logout")
        browser.close()


if __name__ == "__main__":
    main()
