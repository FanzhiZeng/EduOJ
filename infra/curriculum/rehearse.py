"""Rehearse the two transactions on a private, socket-only copy of the lab DB."""
import psycopg2
import upgrade as v


def saved(cur):
    tables = ("exercise_submissions", "submission_judge_runs", "course_members", "courseware_assets",
              "exercise_grades", "exercises WHERE purpose='graded'")
    rows = []
    for table in tables:
        cur.execute("SELECT to_jsonb(t) FROM " + table.partition(" WHERE ")[0] + " t" +
                    (" WHERE purpose='graded'" if " WHERE " in table else "") + " ORDER BY 1")
        rows.append(cur.fetchall())
    return rows


with psycopg2.connect("") as db, db.cursor() as cur:
    cur.execute("SELECT current_database(),inet_server_addr()")
    v.require(cur.fetchone() == ("curriculum_rehearsal", None), "Use a local copy")
    before = saved(cur)
    ids = v.stage(cur)
    v.require(ids and ids == v.stage(cur), "Resuming an interrupted stage failed")
    cur.execute("SAVEPOINT before_missing_files")
    try:
        v.publish(cur, ids)
    except ValueError as exc:
        v.require(str(exc) == "Draft version changed", str(exc))
        cur.execute("ROLLBACK TO SAVEPOINT before_missing_files")
    else:
        raise RuntimeError("Missing files must prevent publishing")
    for key, files in v.packages():
        cur.execute("UPDATE oj_problems SET testcase_version=2 WHERE exercise_id=%s", (ids[key],))
        for i in range(1, len(files)//2 + 1):
            cur.execute("""INSERT INTO oj_testcases
              (exercise_id,testcase_version,case_no,input_rel_path,output_rel_path)
              VALUES(%s,2,%s,'mock.in','mock.out')""", (ids[key], i))
    v.publish(cur, ids)
    v.require(v.stage(cur) is None, "Expected no-op on repeat")
    v.require(before == saved(cur), "Existing data changed")
    cur.execute("""SELECT course_id,count(*) FROM lesson_access_v14 WHERE effective_visible
                   AND course_id IN (SELECT course_id FROM demo_course_revisions WHERE revision=3)
                   GROUP BY course_id ORDER BY 1""")
    v.require(sorted(n for _, n in cur) == [11, 13], "Lesson count")
    cur.execute("""SELECT count(*) FROM exercise_access_v14 WHERE effective_visible AND purpose='practice'
        AND course_id IN (SELECT course_id FROM demo_course_revisions WHERE revision=3)""")
    v.require(cur.fetchone() == (17,), "Practice count")
    print("PASS draft resume, incomplete publish blocked, repeat, grade & submission equality, 24 lessons, 17 practices")
