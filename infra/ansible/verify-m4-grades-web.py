"""Compare the existing demo student's grades with the class CSV without submitting work."""
import argparse
import csv
import getpass
import io
import os
import re
from decimal import Decimal

from playwright.sync_api import expect, sync_playwright


def open_grades(browser, url, role, username, course):
    password = os.getenv(f"EDUOJ_VERIFY_{role}_PASSWORD") or getpass.getpass(f"{role} password: ")
    page = browser.new_page()
    page.goto(url)
    page.get_by_label("用户名或邮箱").fill(username)
    page.get_by_label("密码", exact=True).fill(password)
    page.get_by_role("button", name="登录", exact=True).click()
    page.get_by_role("button", name=re.compile(re.escape(course))).click()
    with page.expect_response(lambda r: r.url.endswith("/gradebook/matrix")) as result:
        page.get_by_role("button", name="成绩簿", exact=True).click()
    assert result.value.status == 200
    return page, result.value.json()["data"]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--course", default="EduOJ 使用教学")
    parser.add_argument("--teacher", default="eduoj_teacher")
    parser.add_argument("--student", default="eduoj_student")
    args = parser.parse_args()
    with sync_playwright() as pw:
        browser = pw.chromium.launch(channel="chrome", headless=True, args=["--no-proxy-server"])
        teacher, book = open_grades(browser, args.url, "TEACHER", args.teacher, args.course)
        student, personal = open_grades(browser, args.url, "STUDENT", args.student, args.course)
        assert book["class_view"] and not personal["class_view"]
        assert "average" not in personal and "pass_rates" not in personal
        assert len(personal["rows"]) == 1 and personal["rows"][0]["username"] == args.student
        own = personal["rows"][0]
        assert own in book["rows"]
        # Closed courses redact titles for students while retaining the same scores.
        def columns(report):
            return [{k: v for k, v in ex.items() if k != "title"} for ex in report["exercises"]]
        assert columns(personal) == columns(book)
        assert all(s["title"] in (t["title"], "已关闭的习题")
                   for s, t in zip(personal["exercises"], book["exercises"]))
        counted = {str(ex["id"]) for ex in book["exercises"] if ex["included"]}
        assert book["max_total"] == personal["max_total"] == sum(
            ex["max_score"] for ex in book["exercises"] if ex["included"])
        for entry in book["rows"]:
            assert sum(Decimal(str(entry["scores"].get(key, 0))) for key in counted) == Decimal(str(entry["total"]))
        expect(student.get_by_role("table", name="我的成绩")).to_be_visible()
        expect(student.get_by_text("导出全班 CSV")).to_have_count(0)
        teacher.get_by_role("searchbox").fill(args.student)
        expect(teacher.get_by_role("rowheader", name=re.compile(re.escape(args.student))).first).to_be_visible()
        teacher.set_viewport_size({"width": 390, "height": 844})
        people = teacher.get_by_role("region", name="全班成绩 · 逐人明细", exact=True)
        expect(people).to_be_visible()
        person = people.locator("summary").filter(has_text=args.student).first
        person.click()
        expect(people.locator("details[open] dt")).to_have_count(len(book["exercises"]))
        assert teacher.evaluate("document.documentElement.scrollWidth <= window.innerWidth")
        teacher.get_by_role("button", name="全班矩阵", exact=True).click()
        expect(teacher.get_by_role("region", name="全班成绩 · 各题最高有效分", exact=True)).to_be_visible()
        expect(teacher.get_by_role("searchbox")).to_have_value(args.student)
        assert teacher.evaluate("document.documentElement.scrollWidth <= window.innerWidth")
        with teacher.expect_download() as saved:
            teacher.get_by_role("button", name="导出全班 CSV").click()
        data = saved.value.path().read_bytes()
        saved.value.delete()
        assert data.startswith(b"\xef\xbb\xbf")
        table = list(csv.reader(io.StringIO(data.decode("utf-8-sig"))))
        assert len(table) == len(book["rows"]) + 2
        if counted:
            assert Decimal(table[-1][-1]) == Decimal(str(book["average"]))
        else:
            assert "average" not in book and table[-1][-1] == ""
        for row, entry in zip(table[1:-1], book["rows"]):
            assert row[0] == entry["username"] and Decimal(row[-1]) == Decimal(str(entry["total"]))
            for i, ex in enumerate(book["exercises"], 2):
                key = str(ex["id"])
                assert table[0][i].startswith("#" + key + " ")
                assert ("计分作业" if ex["included"] else "练习，不计入总分") in table[0][i]
                assert Decimal(table[-1][i].removesuffix("%")) == Decimal(str(book["pass_rates"][key]))
                if key in entry["scores"]:
                    assert Decimal(row[i]) == Decimal(str(entry["scores"][key]))
                else:
                    assert row[i] == ""
        print("PASS personal grades, narrow viewport, class matrix and CSV, students",
              len(book["rows"]), "exercises", len(book["exercises"]))
        browser.close()


if __name__ == "__main__":
    main()
