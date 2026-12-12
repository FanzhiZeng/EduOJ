package classroomapi

import (
	"encoding/csv"
	"strings"
	"testing"
)

func TestGradeSummaryAndCSV(t *testing.T) {
	g := gradeReport{Class: true, Exercises: []gradeColumn{{1, "单选,题", 5}, {2, "编程", 100}},
		Students: []gradeRow{
			{Username: "a", Display: " \t=1+1", Scores: map[int64]float64{1: 2.5, 2: 100}},
			{Username: "b", Display: "张,三", Scores: map[int64]float64{1: 0}},
			{Username: "c", Display: "＋1", Scores: map[int64]float64{}},
		}}
	g.summarize()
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
func TestEmptyGradeReport(t *testing.T) {
	for _, g := range []gradeReport{{Class: true, Exercises: []gradeColumn{{1, "题", 5}}}, {Class: true, Students: []gradeRow{{Username: "a"}}}, {Students: []gradeRow{{Username: "b"}}, Exercises: []gradeColumn{{1, "题", 5}}}} {
		g.summarize()
		if g.Average != nil || g.Rates != nil {
			t.Fatalf("unexpected class statistics: %+v", g)
		}
	}
}
