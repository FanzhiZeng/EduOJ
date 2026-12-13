"""Verify C17 and C++17 submissions in the deployed demo exercise with a dedicated account."""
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
    programs = [
        ("c", "C17", '#include <stdio.h>\nint main(void){long long a,b;if(scanf("%lld%lld",&a,&b)==2)printf("%lld",a+b);return 0;}'),
        ("cpp", "C++17", "#include <iostream>\nint main(){long long a,b;std::cin>>a>>b;std::cout<<a+b;}"),
    ]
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
        exercise = page.locator("article.problem").filter(has=page.get_by_role("heading", name="两数之和", exact=True))
        trials = []
        for lang, label, source in programs:
            exercise.get_by_label("提交语言").select_option(lang)
            editor = exercise.get_by_label(label + " 代码")
            editor.click()
            editor.press("ControlOrMeta+a")
            page.keyboard.insert_text(source)
            with page.expect_response(lambda r: r.url.endswith("/submissions") and r.request.method == "POST") as sent:
                exercise.get_by_role("button", name="试答判题").click()
            assert sent.value.status == 201, (lang, sent.value.status)
            sid = sent.value.json()["data"]["submission_id"]
            trials.append(sid)
            verdict = exercise.locator(".verdict")
            expect(verdict).to_contain_text(f"提交 #{sid}")
            expect(verdict).to_contain_text("AC · 100 分", timeout=45000)
            print(f"PASS: {label}, submission {sid}, 100/100")
        page.get_by_role("button", name="我的提交", exact=True).click()
        for sid in trials:
            item = page.locator(".submission-history article").filter(has_text=f"#{sid} ·")
            expect(item.get_by_text("试答", exact=True)).to_be_visible()
        page.get_by_role("button", name="成绩簿", exact=True).click()
        expect(page.get_by_role("button", name="导出全班 CSV")).to_be_visible()
        expect(page.locator(".grade-scroll tbody th small").filter(
            has_text=re.compile("^" + re.escape(args.teacher) + "$"))).to_have_count(0)
        browser.close()

if __name__ == "__main__":
    main()
