"""Verify the four courseware readers on the lab HTTPS site using dedicated demo lessons."""
import argparse
import getpass
import os
import re
import tempfile
from pathlib import Path

from docx import Document
from pptx import Presentation
from playwright.sync_api import expect, sync_playwright

GUIDE = "EduOJ 使用教学"
CHAPTER = "课件阅读与下载"
TITLES = {"docx":"阅读 Word 课件", "slide_pdf":"翻阅 PDF 幻灯片", "slide_pptx":"预览 PowerPoint 幻灯片", "slide_md":"使用 Markdown 幻灯片"}
FORMATS = {"docx":"Word 文档","slide_pdf":"PDF 幻灯片","slide_pptx":"PowerPoint 幻灯片","slide_md":"Markdown 幻灯片"}


def files(folder,browser):
    paths = {kind: folder/(title+ext) for kind,title,ext in [
        ("docx","Word阅读练习",".docx"),("slide_pdf","PDF翻页练习",".pdf"),("slide_pptx","PowerPoint阅读练习",".pptx")]}
    doc=Document()
    doc.add_heading("Word 课件阅读练习",0)
    doc.add_paragraph("阅读正文后，尝试缩放页面并下载原文件。")
    doc.add_table(rows=1,cols=1).cell(0,0).text="EduOJ Word"
    doc.save(paths["docx"])
    deck=Presentation()
    for title in ["PowerPoint 阅读练习","第二页：下载原文件"]:
        slide=deck.slides.add_slide(deck.slide_layouts[5]);slide.shapes.title.text=title
    deck.save(paths["slide_pptx"])
    page=browser.new_page()
    page.set_content("<h1>EduOJ PDF</h1><p>第一页：进入全屏后，尝试翻到下一页。</p><h1 style='break-before:page'>第二页</h1><p>阅读完毕可以下载原件。</p>")
    page.pdf(path=str(paths["slide_pdf"]),format="A4");page.close()
    return paths


def login(page,url,name,password):
    page.goto(url)
    page.get_by_label("用户名或邮箱").fill(name)
    try: page.get_by_label("密码",exact=True).fill(password)
    except Exception: raise RuntimeError("Password field unavailable") from None
    page.get_by_role("button",name="登录",exact=True).click()
    expect(page.get_by_role("heading",name=re.compile(r"^(我的课程|全部课程)$"))).to_be_visible()


def lesson(page,title):
    return page.locator(".lesson").filter(has=page.get_by_role("heading",name=title,exact=True))


def main():
    cli=argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--url",required=True);cli.add_argument("--teacher",default="eduoj_teacher");cli.add_argument("--student",default="eduoj_student")
    args=cli.parse_args()
    teacher_pw=os.getenv("EDUOJ_VERIFY_TEACHER_PASSWORD") or getpass.getpass("Teacher password: ")
    student_pw=os.getenv("EDUOJ_VERIFY_STUDENT_PASSWORD") or getpass.getpass("Student password: ")
    with sync_playwright() as pw,tempfile.TemporaryDirectory() as tmp:
        browser=pw.chromium.launch(channel="chrome",headless=True,args=["--no-proxy-server"])
        paths=files(Path(tmp),browser)
        teacher,student,guest=browser.new_page(),browser.new_page(),browser.new_page()
        login(teacher,args.url,args.teacher,teacher_pw)
        teacher.get_by_role("button",name=re.compile(GUIDE)).click()
        add=teacher.get_by_role("button",name="添加章节",exact=True)
        expect(add).to_be_visible()
        chapter=teacher.locator(".dt-chapter").filter(has=teacher.get_by_role("button",name="编辑章节 "+CHAPTER,exact=True))
        if not chapter.count():
            add.click()
            teacher.get_by_label("章节名称").fill(CHAPTER)
            teacher.get_by_label("章节可见",exact=True).check()
            with teacher.expect_response(lambda r: r.request.method == "GET" and re.search(r"/api/v1/courses/\d+$", r.url)) as reloaded:
                teacher.get_by_role("button",name="保存章节").click()
            assert reloaded.value.status == 200
            assert any(ch["title"] == CHAPTER and ch["is_visible"]
                       for ch in reloaded.value.json()["data"]["chapters"])
        for kind,title in TITLES.items():
            toggle=chapter.locator(".dt-chapter-head h3 button")
            if toggle.get_attribute("aria-expanded")=="false":
                toggle.click()
            entry=chapter.get_by_role("button",name=title,exact=True)
            if entry.count(): continue
            chapter.get_by_role("button",name="在本章新增课时",exact=True).click()
            form=teacher.get_by_role("form",name="编辑课时内容")
            form.get_by_label("课时标题").fill(title)
            form.get_by_label("所属章节").select_option(label=CHAPTER)
            form.get_by_label("课时格式").select_option(kind)
            if kind=="slide_md":
                form.get_by_label("Markdown 正文").fill("# Markdown 演示\n\n使用下一页或方向键。\n\n---\n\n# 第二页\n\n可进入全屏。")
            else:
                form.locator('input[type="file"]').set_input_files(str(paths[kind]))
            if kind=="slide_pdf": form.get_by_label("允许未选课用户试看").check()
            form.get_by_label("课时可见",exact=True).check()
            form.get_by_label("课件可见",exact=True).check()
            form.get_by_role("button",name="保存课时").click()
            expect(entry).to_be_visible(timeout=15000)
        login(student,args.url,args.student,student_pw)
        expect(student.locator(".course-card, .course-home [role=status]").first).to_be_visible()
        expect(student.get_by_text("正在读取课程…", exact=True)).to_have_count(0)
        if not student.get_by_role("button", name=re.compile(GUIDE)).count():
            student.get_by_role("button", name="加入课程", exact=True).click()
        student.get_by_role("button",name=re.compile(GUIDE)).click()
        join=student.get_by_role("button",name="加入课程",exact=True)
        expect(student.get_by_role("heading",name=GUIDE,exact=True)).to_be_visible()
        if join.count(): join.click()
        group=student.locator(".group-toggle").filter(has_text=CHAPTER)
        if group.get_attribute("aria-expanded")=="false":
            group.click()
        guest.goto(args.url)
        for kind,title in TITLES.items():
            student.get_by_role("button",name=title,exact=True).click()
            section=lesson(student,title)
            if kind=="slide_md":
                section.get_by_role("button",name="下一页").click()
                expect(section.get_by_text("2 / 2",exact=True)).to_be_visible()
                continue
            with student.expect_response(lambda r:"/lessons/" in r.url and "/asset" in r.url) as event:
                section.get_by_role("button",name="预览课件").click()
            response=event.value
            assert response.status==200 and "no-store" in response.headers.get("cache-control","")
            status=guest.evaluate("(url)=>fetch(url,{credentials:'omit',cache:'no-store'}).then(r=>r.status)",response.url)
            assert status==(200 if kind=="slide_pdf" else 403),(kind,status)
            if kind=="docx":
                expect(section.frame_locator("iframe").get_by_text("EduOJ Word",exact=True)).to_be_visible(timeout=15000)
            elif kind=="slide_pptx":
                expect(section.frame_locator("iframe").get_by_text("PowerPoint 阅读练习",exact=True).first).to_be_visible(timeout=15000)
            else:
                expect(section.locator("canvas")).to_be_visible(timeout=15000)
                section.get_by_role("button",name="下一页").click()
                expect(section.get_by_text("2 / 2",exact=True)).to_be_visible()
            with student.expect_download() as download: section.get_by_role("button",name="下载原文件").click()
            assert Path(download.value.suggested_filename).suffix==paths[kind].suffix
            section.get_by_role("button",name="关闭预览").click()
        guest.goto(args.url);guest.get_by_role("button",name="浏览公开课程").click()
        guest.get_by_role("button",name=re.compile(GUIDE)).click()
        group=guest.locator(".group-toggle").filter(has_text=CHAPTER)
        if group.get_attribute("aria-expanded")=="false":
            group.click()
        guest.get_by_role("button",name=TITLES["slide_pdf"],exact=True).click()
        expect(lesson(guest,TITLES["slide_pdf"]).get_by_role("button",name="预览课件")).to_be_visible()
        locked=guest.get_by_role("button",name=TITLES["docx"],exact=True)
        if locked.count():
            locked.click()
            expect(lesson(guest,TITLES["docx"])).to_be_visible()
        expect(lesson(guest,TITLES["docx"]).get_by_role("button",name="下载原文件")).to_have_count(0)
        print("PASS: Word, PDF, PPTX, Markdown slides; real downloads; anonymous preview and protected URLs")
        browser.close()


if __name__=="__main__":
    main()
