"""Opt-in upgrade for the original pair of public lab courses, not a schema migration."""
import argparse
import hashlib
import http.client
import io
import json
from pathlib import Path
import re
import socket
import ssl
import zipfile

import psycopg2
from psycopg2.extras import Json

from exercises import PROGRAMS, QUIZZES, SLIDES

ROOT = Path(__file__).resolve().parent
TEACHER = "eduoj_teacher"
GUIDE, PYTHON = "eduoj-guide", "python-intro"
ORIGINAL = {
    "从选课到看成绩": "21a4be04dd313627760b9e3ac77e39240f0879b9bbe83f30a35e01989e2c927b",
    "认识判题结果": "82c1771be96a01bc582f1cec57d6984ad7cb27f53b2b68da96921f729e33223f",
    "使用 Markdown 幻灯片": "911a3cfd4d6891a6e9e4c5a49090aef51b4a0a0608f4e0f6f9ac56c4dcda081e",
    "读取两个整数": "e99bad460651c8372f2cf562f243fcb9423263c81e2a79680d35e5a1e7f9bc5a",
}


def require(condition, detail):
    if not condition:
        raise ValueError(detail)


def read_book(name):
    data = (ROOT / name).read_text(encoding="utf-8").strip()
    header, *sections = re.split(r"^## ", data, flags=re.M)
    title, description = header[2:].strip().split("\n\n")
    chapters = []
    for section in sections:
        heading, *texts = re.split(r"^### ", section.strip(), flags=re.M)
        lessons = [part.strip().split("\n\n", 1) for part in texts]
        require(lessons and all(len(pair) == 2 for pair in lessons), heading)
        chapters.append((heading.strip(), lessons))
    return title, description, chapters


BOOKS = {GUIDE: read_book("guide.md"), PYTHON: read_book("python.md")}


def packages():
    for lesson, (_, _, _, pairs) in PROGRAMS.items():
        files = {f"{n}.{suffix}": (value + "\n").encode()
                 for n, pair in enumerate(pairs[1:], 1) for suffix, value in zip(("in", "out"), pair)}
        yield lesson, files


class Node(http.client.HTTPSConnection):
    """Use the VIP certificate, but dial a real server from the LVS director."""

    def __init__(self, address):
        ca = Path.home() / ".config/eduoj/m2a/pki/ca.crt"
        super().__init__("192.168.3.210", timeout=10, context=ssl.create_default_context(cafile=str(ca)))
        self._create_connection = lambda _, timeout, source: socket.create_connection((address, 443), timeout)
        self.token = None

    def api(self, path, data=None):
        headers = {"Content-Type": "application/zip" if isinstance(data, bytes) else "application/json"}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        if isinstance(data, dict):
            data = json.dumps(data)
        self.request("GET" if data is None else "POST", "/api/v1/" + path, data, headers)
        response = self.getresponse()
        raw = response.read()
        require(response.status in (200, 201), f"{path} HTTP {response.status}")
        return json.loads(raw)["data"]


def upload_and_check(ids):
    a, b = Node("192.168.3.212"), Node("192.168.3.213")
    password = (Path.home() / ".config/eduoj/m2a/teacher.password").read_text().strip()
    try:
        a.token = b.token = a.api("auth/login", {"login": TEACHER, "password": password})["access_token"]
        for lesson, files in packages():
            path = f"exercises/{ids[lesson]}/testcases"
            if not a.api(path):
                buf = io.BytesIO()
                with zipfile.ZipFile(buf, "w") as archive:
                    for name, value in files.items():
                        archive.writestr(name, value)
                result = a.api(path, buf.getvalue())
                require(result == {"count": len(files)//2, "version": 2}, lesson)
            for node in (a, b):
                cases = node.api(path)
                require(len(cases)*2 == len(files), lesson)
                for case in cases:
                    require(not case["is_public"] and not case.get("note"), lesson)
                    preview = node.api(f"testcases/{case['id']}/preview")
                    for field, suffix in (("input", "in"), ("output", "out")):
                        part = preview[field]
                        require(not part["truncated"] and
                                part["text"].encode() == files[f"{case['case_no']}.{suffix}"], lesson)
            print("Verified both NFS readers:", lesson)
    finally:
        a.close()
        b.close()


def lock_courses(cur):
    cur.execute("SELECT pg_advisory_xact_lock(10837292)")
    cur.execute("""SELECT c.slug,c.id,c.revision,u.id,c.title FROM courses c
        JOIN users u ON u.username=%s AND u.is_active AND c.created_by=u.id
        JOIN course_members m ON m.course_id=c.id AND m.user_id=u.id AND m.role='teacher'
        JOIN demo_course_revisions d ON d.course_id=c.id AND d.slug=c.slug AND d.revision=1
        WHERE c.slug IN (%s,%s) AND c.archived_at IS NULL AND c.deleted_at IS NULL
        AND c.visibility='public' AND c.enrollment_mode='self' AND c.learning_open
        ORDER BY c.id FOR UPDATE OF c""", (TEACHER, GUIDE, PYTHON))
    result = {slug: (cid, rev, uid, title) for slug, cid, rev, uid, title in cur}
    require(result.keys() == BOOKS.keys(), "Unexpected course owner or enrollment")
    return result


def record(cur, cid, rev, uid, action, meta):
    cur.execute("UPDATE courses SET revision=revision+1 WHERE id=%s AND revision=%s", (cid, rev))
    require(cur.rowcount == 1, "Revision changed")
    cur.execute("""INSERT INTO audit_logs(actor_id,course_id,course_revision,action,target_type,target_id,meta_json)
        VALUES(%s,%s,%s,%s,'course',%s,%s)""", (uid, cid, rev+1, action, cid, Json(meta)))


def baseline(cur, courses):
    for slug, (cid, rev, _, title) in courses.items():
        require(title == BOOKS[slug][0] and (rev == 1 or (slug == PYTHON and rev == 2)), title)
        cur.execute("SELECT description FROM courses WHERE id=%s", (cid,))
        require(cur.fetchone() == ("",), "Description changed")
        cur.execute("""SELECT title,content_md,revision,is_visible,asset_visible
            FROM lessons WHERE course_id=%s FOR UPDATE""", (cid,))
        rows = cur.fetchall()
        require(len(rows) == (6 if slug == GUIDE else 1), "Check existing lessons")
        for name, body, version, visible, asset in rows:
            require(version == 1 and visible and asset, name)
            if name in ORIGINAL:
                require(hashlib.sha256(body.encode()).hexdigest() == ORIGINAL[name], name)
        cur.execute("SELECT title FROM chapters WHERE course_id=%s FOR UPDATE", (cid,))
        require(cur.fetchall() == ([("课件阅读与下载",)] if slug == GUIDE else []), "Chapters changed")


def stage(cur):
    courses = lock_courses(cur)
    cur.execute("""SELECT count(*) FROM demo_course_revisions
        WHERE slug IN (%s,%s) AND revision=3""", (GUIDE, PYTHON))
    installed = cur.fetchone()[0]
    if installed:
        require(installed == 2, "Incomplete revision markers")
        return None
    baseline(cur, courses)
    cid, rev, uid, _ = courses[PYTHON]
    if rev == 2:
        cur.execute("""SELECT meta_json FROM audit_logs WHERE course_id=%s AND course_revision=2
            AND action='demo.v3.stage'""", (cid,))
        row = cur.fetchone()
        require(row and row[0].keys() == PROGRAMS.keys(), "Unrecognized draft")
        return row[0]
    ids = {}
    for lesson, (title, prompt, starter, examples) in PROGRAMS.items():
        # Hidden drafts permit the ordinary teacher upload API to assign private NFS paths.
        cur.execute("""INSERT INTO exercises(course_id,lesson_id,title,prompt_md,max_score,purpose,is_visible)
            SELECT course_id,id,%s,%s,100,'practice',false FROM lessons
            WHERE course_id=%s AND title='读取两个整数' RETURNING id""", (title, prompt, cid))
        ex = ids[lesson] = cur.fetchone()[0]
        sample = [{"input": examples[0][0]+"\n", "output": examples[0][1]+"\n"}]
        cur.execute("""INSERT INTO oj_problems(exercise_id,time_limit_ms,memory_limit_mb,samples_json,allowed_languages)
            VALUES(%s,1000,128,%s,ARRAY['python3'])""", (ex, Json(sample)))
        cur.execute("INSERT INTO oj_problem_templates VALUES(%s,'python3',%s)", (ex, starter))
    record(cur, cid, rev, uid, "demo.v3.stage", ids)
    return ids


def attach(cur, cid, lid, lesson, ids):
    if lesson in QUIZZES:
        title, prompt, options, correct, explanation = QUIZZES[lesson]
        single = isinstance(correct, int)
        config = {"options": options, "correct": [correct] if single else correct,
                  "partial_credit": False, "explanation_md": explanation}
        cur.execute("""INSERT INTO exercises
            (course_id,lesson_id,title,prompt_md,max_score,type,choice_config,is_visible,purpose)
            VALUES(%s,%s,%s,%s,10,%s,%s,true,'practice')""",
                    (cid, lid, title, prompt, "single_choice" if single else "multiple_choice", Json(config)))
    if lesson in ids:
        title, prompt, _, examples = PROGRAMS[lesson]
        cur.execute("""UPDATE exercises SET lesson_id=%s,is_visible=true WHERE course_id=%s AND id=%s
            AND NOT is_visible AND purpose='practice' AND title=%s AND prompt_md=%s
            AND grading_rule_version=1 AND max_score=100 AND type='programming'""",
                    (lid, cid, ids[lesson], title, prompt))
        require(cur.rowcount == 1, title)
        cur.execute("""SELECT testcase_version,template_version FROM oj_problems
            WHERE exercise_id=%s FOR UPDATE""", (ids[lesson],))
        require(cur.fetchone() == (2, 1), "Draft version changed")
        cur.execute("""SELECT case_no FROM oj_testcases WHERE exercise_id=%s AND testcase_version=2
            AND NOT is_public AND note='' ORDER BY case_no FOR UPDATE""", (ids[lesson],))
        require([n for n, in cur] == list(range(1, len(examples))), title)


def publish(cur, ids):
    courses = lock_courses(cur)
    baseline(cur, courses)
    require(courses[PYTHON][1] == 2, "Unexpected stage")
    for slug, (cid, rev, uid, _) in courses.items():
        _, summary, chapters = BOOKS[slug]
        for index, (heading, lessons) in enumerate(chapters, 1):
            # Existing attachment chapter keeps its original order (0).
            order = -10 if slug == GUIDE and index == 1 else index * 10
            cur.execute("""INSERT INTO chapters(course_id,title,sort_order,is_visible)
                VALUES(%s,%s,%s,true) RETURNING id""", (cid, heading, order))
            chapter = cur.fetchone()[0]
            for position, (name, body) in enumerate(lessons, 1):
                if name in ORIGINAL:
                    cur.execute("""UPDATE lessons SET content_md=%s,chapter_id=%s,sort_order=%s,
                        revision=revision+1 WHERE course_id=%s AND title=%s AND revision=1 RETURNING id""",
                                (body, chapter, position, cid, name))
                else:
                    cur.execute("""INSERT INTO lessons(course_id,title,content_md,chapter_id,sort_order,
                        is_visible,asset_visible) VALUES(%s,%s,%s,%s,%s,true,true) RETURNING id""",
                                (cid, name, body, chapter, position))
                require(cur.rowcount == 1, name)
                attach(cur, cid, cur.fetchone()[0], name, ids)
        if slug == GUIDE:
            cur.execute("""UPDATE lessons SET content_md=%s,revision=revision+1
                WHERE title='使用 Markdown 幻灯片' AND course_id=%s AND content_type='slide_md'""",
                        (SLIDES, cid))
            require(cur.rowcount == 1, "Slide deck changed")
        cur.execute("UPDATE courses SET description=%s WHERE id=%s", (summary, cid))
        cur.execute("INSERT INTO demo_course_revisions(slug,revision,course_id) VALUES(%s,3,%s)", (slug, cid))
        record(cur, cid, rev, uid, "demo.v3.publish", {"slug": slug, "revision": 3})


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true", required=True)
    parser.parse_args()
    db = psycopg2.connect(connect_timeout=6, options="-c lock_timeout=5s -c statement_timeout=15s")
    try:
        with db, db.cursor() as cur:
            cur.execute("SELECT pg_try_advisory_lock(10837293)")
            require(cur.fetchone()[0], "Upgrade already running")
            ids = stage(cur)
        if ids is None:
            print("Already installed.")
            return
        upload_and_check(ids)
        with db, db.cursor() as cur:
            publish(cur, ids)
        print("Published both courses.")
    finally:
        db.close()


if __name__ == "__main__":
    main()
