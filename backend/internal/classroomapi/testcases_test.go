package classroomapi_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The caller uses two API handlers sharing isolated PG/Redis and testcase storage.
func verifyTestcaseAccess(t *testing.T, a, b http.Handler, teacher, student, course, exercise, submission string, graded bool) {
	t.Helper()
	request := func(h http.Handler, method, path, token string, body []byte, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "https://eduoj.test/api/v1"+path, bytes.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d", method, path, w.Code, status)
		}
		return w
	}
	list := "/exercises/" + exercise + "/testcases"
	old := request(a, "GET", list, teacher, nil, 200)
	type row struct {
		ID         int64
		Public     bool `json:"is_public"`
		Note       string
		InputBytes int `json:"input_bytes"`
	}
	entries := func(w *httptest.ResponseRecorder) []row {
		t.Helper()
		var res struct{ Data []row }
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		return res.Data
	}
	original := entries(old)
	if len(original) != 4 {
		t.Fatalf("expected four demo cases, got %d", len(original))
	}
	before := request(a, "GET", course, student, nil, 200).Body.String()
	oldCase := fmt.Sprintf("/testcases/%d", original[0].ID)
	request(a, "PATCH", oldCase, teacher, []byte(`{"note":"思考边界值"}`), 200)
	data := bytes.Repeat([]byte("🙂"), (20<<20)/4)
	makeZip := func(files map[string][]byte) []byte {
		t.Helper()
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for name, content := range files {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write(content); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	request(b, "POST", list, teacher, makeZip(map[string][]byte{"1.in": data}), 400)
	if rows := entries(request(b, "GET", list, teacher, nil, 200)); rows[0].ID != original[0].ID {
		t.Fatal("rejected bundle replaced current version")
	}
	archive := makeZip(map[string][]byte{"1.in": data, "1.out": []byte("预期输出\n")})
	request(a, "POST", list, student, archive, 403)
	request(a, "POST", list, teacher, archive, 201)
	rows := entries(request(b, "GET", list, teacher, nil, 200))
	if len(rows) != 1 || rows[0].Public || rows[0].Note != "" || rows[0].InputBytes != len(data) {
		t.Fatal("incorrect initial imported metadata")
	}
	if len(entries(request(b, "GET", list, student, nil, 200))) != 0 {
		t.Fatal("hidden metadata leaked")
	}
	base := fmt.Sprintf("/testcases/%d", rows[0].ID)
	request(a, "GET", base+"/preview", student, nil, 403)
	request(a, "PATCH", base, student, []byte(`{"is_public":true}`), 403)
	request(a, "PATCH", base, teacher, []byte(`{"is_public":true,"note":"提交后可见"}`), 200)
	if visible := entries(request(b, "GET", list, student, nil, 200)); len(visible) != 1 || visible[0].Note != "" {
		t.Fatal("public list or note visibility mismatch")
	}
	if after := request(b, "GET", course, student, nil, 200).Body.String(); before != after {
		t.Fatal("course material changed with testcase visibility")
	}
	request(b, "GET", base+"/preview", "", nil, 403)
	var pre struct {
		Data struct {
			Input, Output struct {
				Text      string
				Truncated bool
				Bytes     int
			}
		}
	}
	if err := json.Unmarshal(request(b, "GET", base+"/preview", student, nil, 200).Body.Bytes(), &pre); err != nil {
		t.Fatal(err)
	}
	if pre.Data.Input.Text != strings.Repeat("🙂", 4000) || !pre.Data.Input.Truncated || pre.Data.Input.Bytes != len(data) || pre.Data.Output.Text != "预期输出\n" || pre.Data.Output.Truncated {
		t.Fatal("incorrect bounded Unicode preview")
	}
	file := request(b, "GET", base+"/download?part=in", student, nil, 200)
	if !bytes.Equal(file.Body.Bytes(), data) || !strings.Contains(file.Header().Get("Cache-Control"), "no-store") {
		t.Fatal("input download mismatch")
	}
	if out := request(b, "GET", base+"/download?part=out", student, nil, 200); out.Body.String() != "预期输出\n" {
		t.Fatal("output download mismatch")
	}
	request(a, "PATCH", base, teacher, []byte(`{"is_public":false}`), 200)
	for _, suffix := range []string{"/preview", "/download?part=in", "/download?part=out"} {
		request(b, "GET", base+suffix, student, nil, 403)
	}
	request(b, "GET", base+"/preview", teacher, nil, 200)
	if graded {
		result := request(b, "GET", submission, student, nil, 200).Body.String()
		if !strings.Contains(result, "思考边界值") || strings.Contains(result, "提交后可见") || strings.Contains(result, ".in\"") {
			t.Fatal("wrong testcase version in verdict")
		}
	}
}
