package judge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"eduoj.local/backend/internal/checker"
)

type program struct {
	args   []string
	files  map[string]any
	fileID string
}
type preparationFailure struct{ status, message string }

func (e *preparationFailure) Error() string { return e.status + ": " + e.message }
func pythonProgram(source string) program {
	return program{args: []string{"/usr/bin/python3", "-I", "-B", "main.py"}, files: map[string]any{"main.py": map[string]string{"content": source}}}
}

func (s Sandbox) prepare(ctx context.Context, language, source string) (program, error) {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	var args []string
	var name string
	switch language {
	case "c":
		name = "main.c"
		args = []string{"/usr/bin/gcc", "-O2", "-std=c17", "-Wall", name, "-o", "main", "-lm"}
	case "checker":
		name = "checker.cpp"
		args = []string{"/usr/bin/g++", "-std=c++17", "-O1", "-pipe", name, "-o", "main"}
	case "cpp":
		name = "main.cpp"
		args = []string{"/usr/bin/g++", "-O2", "-std=c++17", "-Wall", name, "-o", "main"}
	case "python3":
		name = "main.py"
		args = []string{"/usr/bin/python3", "-I", "-m", "py_compile", name}
	default:
		return program{}, &preparationFailure{"SE", "未知的评测语言"}
	}
	cmd := map[string]any{"args": args, "env": []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8", "TMPDIR=/w"},
		"files":    []any{map[string]string{"content": ""}, map[string]any{"name": "stdout", "max": 65536, "pipe": true}, map[string]any{"name": "stderr", "max": 65536, "pipe": true}},
		"cpuLimit": int64(10 * time.Second), "clockLimit": int64(15 * time.Second), "memoryLimit": 512 << 20, "procLimit": 48,
		"copyIn": map[string]any{name: map[string]string{"content": source}}}
	if language == "checker" {
		cmd["copyIn"].(map[string]any)["testlib.h"] = map[string]string{"content": checker.Header}
	}
	if language != "python3" {
		cmd["copyOutCached"] = []string{"main?"}
		cmd["copyOutMax"] = 2 << 20
	}
	r, err := s.execute(ctx, cmd)
	if err != nil {
		if errors.Is(err, errSandboxUnavailable) || ctx.Err() != nil {
			return program{}, err
		}
		return program{}, &preparationFailure{"SE", "编译服务暂不可用"}
	}
	id := r.FileIDs["main"]
	if r.Status == "Accepted" {
		if language == "python3" {
			return pythonProgram(source), nil
		}
		if id == "" {
			return program{}, &preparationFailure{"SE", "编译服务未返回可执行文件"}
		}
		return program{args: []string{"./main"}, files: map[string]any{"main": map[string]string{"fileId": id}}, fileID: id}, nil
	}
	if id != "" {
		_ = s.release(id)
	}
	switch r.Status {
	case "Nonzero Exit Status", "Non Zero Exit Status", "Time Limit Exceeded", "Memory Limit Exceeded", "Output Limit Exceeded", "Signalled":
		msg := strings.TrimSpace(strings.ReplaceAll(r.Files["stderr"], "\x00", ""))
		msg = strings.ToValidUTF8(msg[:min(len(msg), 65536)], "")
		if msg == "" {
			msg = "编译失败：" + r.Status
		}
		return program{}, &preparationFailure{"CE", msg}
	default:
		return program{}, &preparationFailure{"SE", "编译环境错误：" + r.Status}
	}
}

func (s Sandbox) release(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	endpoint, err := url.Parse(s.URL)
	if err != nil {
		return err
	}
	endpoint = endpoint.JoinPath("..", "file", id)
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, endpoint.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.Token)
	resp, err := s.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode != 404 {
		return fmt.Errorf("sandbox file cleanup HTTP %d", resp.StatusCode)
	}
	return nil
}
