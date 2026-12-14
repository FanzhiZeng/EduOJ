"""Offline cross-file QA consistency checks for curriculum markdown and exercises."""
from pathlib import Path
import re
import unittest

from exercises import PROGRAMS, QUIZZES, SLIDES

ROOT = Path(__file__).resolve().parent


def parse_book(filename):
    text = (ROOT / filename).read_text(encoding="utf-8").strip()
    header, *sections = re.split(r"^## ", text, flags=re.M)
    title, description = header[2:].strip().split("\n\n", 1)
    chapters = []
    for section in sections:
        heading, *parts = re.split(r"^### ", section.strip(), flags=re.M)
        lessons = [part.strip().split("\n\n", 1) for part in parts]
        chapters.append((heading.strip(), lessons))
    return title.strip(), description.strip(), chapters


class CurriculumQA(unittest.TestCase):
    def test_books_and_exercise_mapping(self):
        guide_title, guide_desc, guide_ch = parse_book("guide.md")
        py_title, py_desc, py_ch = parse_book("python.md")

        self.assertEqual(guide_title, "EduOJ 使用教学")
        self.assertEqual(py_title, "Python 语言入门")
        self.assertTrue(guide_desc and py_desc)
        # guide.md has 3 new chapters (+ existing attachment chapter = 4 chapters, 9 + 4 = 13 lessons).
        self.assertEqual(len(guide_ch), 3)
        self.assertEqual(len(py_ch), 4)

        guide_lessons = [name for _, ls in guide_ch for name, body in ls if body.strip()]
        py_lessons = [name for _, ls in py_ch for name, body in ls if body.strip()]
        self.assertEqual(len(guide_lessons), 9)
        self.assertEqual(len(py_lessons), 11)
        all_lessons = guide_lessons + py_lessons
        # No duplicate lesson titles across books.
        self.assertEqual(len(all_lessons), len(set(all_lessons)))

        # Every quiz and programming exercise key must attach to a real lesson.
        self.assertEqual(len(QUIZZES), 12)
        self.assertEqual(len(PROGRAMS), 5)
        self.assertTrue(set(QUIZZES) <= set(all_lessons), set(QUIZZES) - set(all_lessons))
        self.assertTrue(set(PROGRAMS) <= set(py_lessons), set(PROGRAMS) - set(py_lessons))
        self.assertEqual(sum(1 for k in QUIZZES if k in guide_lessons), 7)
        self.assertEqual(sum(1 for k in QUIZZES if k in py_lessons), 5)

        # Slide deck has non-empty pages on both sides of the separator.
        pages = [p.strip() for p in SLIDES.split("\n---\n")]
        self.assertEqual(len(pages), 2)
        self.assertTrue(all(pages))

    def test_program_input_constraints(self):
        # Verify all 35 (example + hidden) inputs obey the documented problem constraints.
        for sample, _ in PROGRAMS["整除与余数"][3]:
            s = int(sample)
            self.assertTrue(0 <= s <= 86400)

        for sample, _ in PROGRAMS["多个区间只命中一个"][3]:
            t = int(sample)
            self.assertTrue(-50 <= t <= 50)

        for sample, _ in PROGRAMS["累加器与计数器"][3]:
            lines = sample.splitlines()
            n = int(lines[0])
            self.assertTrue(1 <= n <= 100)
            self.assertEqual(len(lines) - 1, n)
            for v in lines[1:]:
                self.assertTrue(-1000 <= int(v) <= 1000)

        for sample, _ in PROGRAMS["逐个检查字符"][3]:
            self.assertTrue(1 <= len(sample) <= 100)
            self.assertTrue(sample.isascii() and sample.isalnum())

        for sample, _ in PROGRAMS["综合练习：一周气温报告"][3]:
            vals = [int(x) for x in sample.split()]
            self.assertTrue(1 <= len(vals) <= 7)
            for v in vals:
                self.assertTrue(-50 <= v <= 50)


if __name__ == "__main__":
    unittest.main()
