package classroomapi

import (
	"encoding/csv"
	"strings"
	"testing"
)

func TestGradeSummaryAndCSV(t *testing.T) {
	g := gradeReport{Class: true, Exercises: []gradeColumn{{ID: 1, Title: "单选,题", Max: 5, Included: true}, {ID: 2, Title: "编程", Max: 100, Included: true}}}
	g.summarize([]gradeInput{
		{gradeRow{Username: "a", Display: " \t=1+1"}, map[int64]gradeMark{1: {250, false}, 2: {10000, true}}},
		{gradeRow{Username: "b", Display: "张,三"}, map[int64]gradeMark{1: {0, false}}},
		{gradeRow{Username: "c", Display: "＋1"}, nil},
	})
	if g.Maximum != 105 || g.Average == nil || *g.Average != 34.17 || g.Rates[1] != 0 || g.Rates[2] != 33.33 {
		t.Fatalf("summary: %+v", g)
	}
	raw, err := g.csv()
	if err != nil || !strings.HasPrefix(string(raw), "\uFEFF") {
		t.Fatal("invalid UTF-8 CSV", err)
	}
	rows, err := csv.NewReader(strings.NewReader(string(raw[3:]))).ReadAll()
	if err != nil || len(rows) != 5 {
		t.Fatal(rows, err)
	}
	if rows[1][1][0] != '\'' || rows[2][1] != "张,三" || rows[3][1][0] != '\'' || rows[2][2] != "0" || rows[2][3] != "" || rows[1][4] != "102.5" || rows[4][3] != "33.33%" || rows[4][4] != "34.17" {
		t.Fatal(rows)
	}
}
func TestRoundedWAAndPractice(t *testing.T) {
	g := gradeReport{Class: true, Exercises: []gradeColumn{{ID: 1, Max: 1, Included: true}, {ID: 2, Max: 10, Purpose: "practice"}}}
	g.summarize([]gradeInput{{Marks: map[int64]gradeMark{1: {100, false}, 2: {1000, true}}}, {}})
	if g.Maximum != 1 || *g.Average != 0.5 || g.Rates[1] != 0 || g.Rates[2] != 50 || g.Students[0].Total != 1 {
		t.Fatal(g)
	}
}
func TestEmptyGradeReport(t *testing.T) {
	for _, g := range []gradeReport{{Class: true, Exercises: []gradeColumn{{ID: 1, Max: 5, Included: true}}}, {Class: true}, {Exercises: []gradeColumn{{ID: 1, Max: 5, Included: true}}}} {
		g.summarize(nil)
		if g.Average != nil || g.Rates != nil {
			t.Fatalf("unexpected class statistics: %+v", g)
		}
	}
}
