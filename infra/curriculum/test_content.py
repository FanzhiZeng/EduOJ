"""Offline consistency checks for the teaching material."""
import contextlib
import io
import unittest
from unittest.mock import patch

from exercises import PROGRAMS, QUIZZES, SLIDES

SOLUTIONS = [
    "print(*divmod(s, 60))",
    "print('COLD' if t < 0 else 'HOT' if t >= 30 else 'MILD')",
    "print(sum(max(0, int(input())) for _ in range(n)))",
    "print(sum(ch.isdigit() for ch in code))",
    "print(min(temps), max(temps), sum(x < 0 for x in temps))",
]


class ContentTest(unittest.TestCase):
    def test_examples(self):
        self.assertEqual(len(PROGRAMS), len(SOLUTIONS))
        for (name, (_, _, starter, pairs)), solution in zip(PROGRAMS.items(), SOLUTIONS):
            self.assertEqual(len({s for s, _ in pairs}), 7)
            for sample, expected in pairs:
                with self.subTest(lesson=name, sample=sample):
                    output = io.StringIO()
                    with patch("builtins.input", side_effect=sample.splitlines()) as reader:
                        with contextlib.redirect_stdout(output):
                            exec(starter + solution, {})
                    self.assertEqual(reader.call_count, len(sample.splitlines()))
                    self.assertEqual(output.getvalue(), expected + "\n")

    def test_quizzes(self):
        self.assertEqual(SLIDES.count("\n---\n"), 1)
        for _, _, options, key, explanation in QUIZZES.values():
            self.assertEqual(len(set(options)), len(options))
            answers = [key] if isinstance(key, int) else key
            self.assertTrue(answers and explanation)
            self.assertEqual(answers, sorted(set(answers)))
            self.assertTrue(set(answers) < set(range(len(options))))


if __name__ == "__main__":
    unittest.main()
