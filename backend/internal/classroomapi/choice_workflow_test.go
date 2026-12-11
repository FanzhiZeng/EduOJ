package classroomapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
)

type choiceCall func(http.Handler, string, string, string, any, int, *http.Cookie) (json.RawMessage, []*http.Cookie)

func verifyChoices(t *testing.T, call choiceCall, a, b http.Handler, cp, teacher, student, other string, lesson int64) {
	t.Helper()
	request := func(h http.Handler, method, path, token string, body any, status int) json.RawMessage {
		t.Helper()
		data, _ := call(h, method, path, token, body, status, nil)
		return data
	}
	body := map[string]any{"type": "multiple_choice", "title": "选择题验收", "prompt_md": "选择两个正确选项", "options": []string{"甲", "乙", "丙"},
		"correct": []int{2, 0}, "explanation_md": "第一版解析", "partial_credit": true, "max_score": 5, "lesson_id": lesson, "is_published": true}
	request(a, "POST", cp+"/exercises", student, body, 403)
	created := request(a, "POST", cp+"/exercises", teacher, body, 201)
	var saved struct {
		ID       int64
		Revision int
	}
	if err := json.Unmarshal(created, &saved); err != nil || saved.ID == 0 || saved.Revision != 1 {
		t.Fatalf("unexpected saved choice: %s", created)
	}
	visible := request(b, "GET", cp, student, nil, 200)
	if bytes.Contains(visible, []byte("第一版解析")) || bytes.Contains(visible, []byte("\"correct\"")) || !bytes.Contains(visible, []byte("选择题验收")) {
		t.Fatal("student representation")
	}
	path := "/exercises/" + strconv.FormatInt(saved.ID, 10)
	attempt := func(ch []int, version, want int) json.RawMessage {
		return request(b, "POST", path+"/submissions", student, map[string]any{"answer": ch, "revision": version}, want)
	}
	for _, v := range []struct {
		keys   []int
		status string
		score  float64
	}{{[]int{2}, "partial", 2.5}, {[]int{1, 2}, "incorrect", 0}, {[]int{2, 0}, "correct", 5}} {
		data := attempt(v.keys, 1, 201)
		var r struct {
			Status      string
			Score       float64
			Explanation string `json:"explanation_md"`
			ID          int64
		}
		if err := json.Unmarshal(data, &r); err != nil || r.Status != v.status || r.Score != v.score || r.Explanation != "第一版解析" {
			t.Fatalf("unexpected grade %s", data)
		}
		sid := "/submissions/" + strconv.FormatInt(r.ID, 10)
		request(a, "GET", sid, other, nil, 404)
		request(a, "GET", sid, student, nil, 200)
	}
	for _, bad := range [][]int{{}, {1, 1}, {-1}, {9}} {
		attempt(bad, 1, 400)
	}
	body["revision"] = 1
	body["explanation_md"] = "第二版解析"
	body["type"] = "single_choice"
	body["correct"] = []int{1}
	body["partial_credit"] = false
	request(a, "PUT", path, teacher, body, 200)
	request(b, "PUT", path, teacher, body, 409)
	attempt([]int{1}, 1, 409)
	attempt([]int{0, 1}, 2, 400)
	attempt([]int{0}, 2, 201)
	history := request(b, "GET", path+"/choice-attempts", student, nil, 200)
	var attempts []struct {
		Score       float64
		Explanation string `json:"explanation_md"`
	}
	if err := json.Unmarshal(history, &attempts); err != nil || len(attempts) != 4 || attempts[1].Explanation != "第一版解析" || attempts[0].Explanation != "第二版解析" {
		t.Fatal("attempt snapshot changed")
	}
	if got := request(b, "GET", path+"/choice-attempts", other, nil, 200); string(got) != "[]" {
		t.Fatal("another student could see history")
	}
	var grades []struct {
		Exercise int64 `json:"exercise_id"`
		Score    float64
	}
	if err := json.Unmarshal(request(b, "GET", cp+"/gradebook", student, nil, 200), &grades); err != nil {
		t.Fatal(err)
	}
	for _, entry := range grades {
		if entry.Exercise == saved.ID && entry.Score == 5 {
			return
		}
	}
	t.Fatal("gradebook did not preserve the highest choice score")
}
