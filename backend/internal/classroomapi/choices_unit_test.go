package classroomapi

import (
	"slices"
	"strings"
	"testing"
)

func TestChoiceConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		kind string
		cfg  choiceConfig
		want bool
	}{
		{
			name: "valid_single_choice",
			kind: "single_choice",
			cfg:  choiceConfig{Options: []string{"A", "B"}, Correct: []int{1}, Explanation: "解析", Partial: false},
			want: true,
		},
		{
			name: "single_choice_rejects_partial_credit",
			kind: "single_choice",
			cfg:  choiceConfig{Options: []string{"A", "B"}, Correct: []int{0}, Partial: true},
			want: false,
		},
		{
			name: "single_choice_rejects_two_correct",
			kind: "single_choice",
			cfg:  choiceConfig{Options: []string{"A", "B", "C"}, Correct: []int{0, 1}},
			want: false,
		},
		{
			name: "valid_multiple_choice_unsorted_correct_gets_sorted",
			kind: "multiple_choice",
			cfg:  choiceConfig{Options: []string{"A", "B", "C"}, Correct: []int{2, 0}, Partial: true},
			want: true,
		},
		{
			name: "multiple_choice_rejects_single_correct",
			kind: "multiple_choice",
			cfg:  choiceConfig{Options: []string{"A", "B", "C"}, Correct: []int{1}},
			want: false,
		},
		{
			name: "rejects_fewer_than_two_options",
			kind: "single_choice",
			cfg:  choiceConfig{Options: []string{"only one"}, Correct: []int{0}},
			want: false,
		},
		{
			name: "rejects_more_than_26_options",
			kind: "single_choice",
			cfg:  choiceConfig{Options: slices.Repeat([]string{"opt"}, 27), Correct: []int{0}},
			want: false,
		},
		{
			name: "rejects_whitespace_option",
			kind: "single_choice",
			cfg:  choiceConfig{Options: []string{"ok", "   "}, Correct: []int{0}},
			want: false,
		},
		{
			name: "rejects_nul_in_option",
			kind: "single_choice",
			cfg:  choiceConfig{Options: []string{"ok", "bad\x00opt"}, Correct: []int{0}},
			want: false,
		},
		{
			name: "rejects_nul_in_explanation",
			kind: "single_choice",
			cfg:  choiceConfig{Options: []string{"A", "B"}, Correct: []int{0}, Explanation: "a\x00b"},
			want: false,
		},
		{
			name: "rejects_overlong_explanation",
			kind: "single_choice",
			cfg:  choiceConfig{Options: []string{"A", "B"}, Correct: []int{0}, Explanation: strings.Repeat("解", 16001)},
			want: false,
		},
		{
			name: "rejects_duplicate_correct",
			kind: "multiple_choice",
			cfg:  choiceConfig{Options: []string{"A", "B", "C"}, Correct: []int{1, 1}},
			want: false,
		},
		{
			name: "rejects_out_of_range_correct",
			kind: "single_choice",
			cfg:  choiceConfig{Options: []string{"A", "B"}, Correct: []int{2}},
			want: false,
		},
		{
			name: "rejects_unknown_kind",
			kind: "programming",
			cfg:  choiceConfig{Options: []string{"A", "B"}, Correct: []int{0}},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.cfg.valid(tc.kind)
			if got != tc.want {
				t.Fatalf("valid(%s) = %v, want %v", tc.kind, got, tc.want)
			}
			if tc.name == "valid_multiple_choice_unsorted_correct_gets_sorted" && !slices.Equal(tc.cfg.Correct, []int{0, 2}) {
				t.Fatalf("expected Correct sorted to [0 2], got %v", tc.cfg.Correct)
			}
		})
	}
}

func TestChoiceScoreRules(t *testing.T) {
	strictCfg := choiceConfig{Options: []string{"A", "B", "C", "D"}, Correct: []int{0, 2}, Partial: false}
	partialCfg := choiceConfig{Options: []string{"A", "B", "C", "D"}, Correct: []int{0, 2}, Partial: true}

	cases := []struct {
		name       string
		cfg        choiceConfig
		selected   []int
		max        int
		wantStatus string
		wantScore  float64
	}{
		{"strict_exact_match", strictCfg, []int{0, 2}, 10, "correct", 10},
		{"strict_subset_zero", strictCfg, []int{0}, 10, "incorrect", 0},
		{"strict_mixed_zero", strictCfg, []int{0, 1, 2}, 10, "incorrect", 0},
		{"partial_exact_match", partialCfg, []int{0, 2}, 5, "correct", 5},
		{"partial_subset_half_odd_max", partialCfg, []int{2}, 5, "partial", 2.5},
		{"partial_with_wrong_option_zero", partialCfg, []int{0, 1}, 5, "incorrect", 0},
		{"partial_superset_with_wrong_zero", partialCfg, []int{0, 1, 2}, 5, "incorrect", 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, score := choiceScore(tc.cfg, tc.selected, tc.max)
			if status != tc.wantStatus || score != tc.wantScore {
				t.Fatalf("choiceScore = (%q, %v), want (%q, %v)", status, score, tc.wantStatus, tc.wantScore)
			}
		})
	}
}
