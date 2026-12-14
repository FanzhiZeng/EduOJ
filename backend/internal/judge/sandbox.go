// Package judge compiles and runs student programs in the local go-judge service.
package judge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"eduoj.local/backend/internal/teaching"
)

var errSandboxUnavailable = errors.New("sandbox temporarily unavailable")

type Sandbox struct {
	URL    string
	Client *http.Client
	Token  string
}

func (s Sandbox) Run(ctx context.Context, c teaching.Claim, number int, source, input, expected string) (teaching.CaseResult, error) {
	return s.runProgram(ctx, c, number, pythonProgram(source), input, expected)
}

func (s Sandbox) runProgram(ctx context.Context, c teaching.Claim, number int, p program, input, expected string) (teaching.CaseResult, error) {
	return s.runChecked(ctx, c, number, p, input, expected, nil)
}

type checkOutput func(string, string, string) (string, error)

func (s Sandbox) runChecked(parent context.Context, c teaching.Claim, number int, p program, input, expected string, check checkOutput) (teaching.CaseResult, error) {
	result := teaching.CaseResult{Number: number, Status: "SE"}
	limit := time.Duration(c.TimeLimitMS) * time.Millisecond
	wall := max(2*limit, limit+2*time.Second)
	ctx, cancel := context.WithTimeout(parent, wall+3*time.Second)
	defer cancel()
	command := map[string]any{
		"args":     p.args,
		"env":      []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"},
		"files":    []any{map[string]string{"content": input}, map[string]any{"name": "stdout", "max": 1 << 20, "pipe": true}, map[string]any{"name": "stderr", "max": 64 << 10, "pipe": true}},
		"copyIn":   p.files,
		"cpuLimit": limit.Nanoseconds(), "clockLimit": wall.Nanoseconds(),
		"memoryLimit": int64(c.MemoryLimitMB) << 20, "procLimit": 32,
	}
	r, err := s.execute(ctx, command)
	if err != nil {
		return result, err
	}
	if check != nil && r.Status == "Accepted" {
		stdout, ok := r.Files["stdout"]
		if !ok {
			return result, errors.New("missing collected stdout")
		}
		result.TimeMS = (r.Time + 999999) / 1000000
		result.MemoryKB = (r.Memory + 1023) / 1024
		result.Status, err = check(input, stdout, expected)
		return result, err
	}
	return caseVerdict(result, r, expected)
}

type sandboxResult struct {
	ExitStatus     int
	Status         string
	Files, FileIDs map[string]string
	Time, Memory   int64
}

func (s Sandbox) execute(ctx context.Context, command map[string]any) (sandboxResult, error) {
	var result sandboxResult
	body, err := json.Marshal(map[string]any{"cmd": []any{command}})
	if err != nil {
		return result, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", s.URL, bytes.NewReader(body))
	if err != nil {
		return result, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.Token)
	resp, err := s.Client.Do(req)
	if err != nil {
		return result, fmt.Errorf("%w: %v", errSandboxUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return result, fmt.Errorf("%w: HTTP %d", errSandboxUnavailable, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("sandbox returned HTTP %d", resp.StatusCode)
	}
	var rows []sandboxResult
	if err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&rows); err != nil {
		return result, err
	}
	if len(rows) != 1 {
		return result, errors.New("expected one sandbox result")
	}
	return rows[0], nil
}

func caseVerdict(result teaching.CaseResult, r sandboxResult, expected string) (teaching.CaseResult, error) {
	result.TimeMS = (r.Time + 999999) / 1000000
	result.MemoryKB = (r.Memory + 1023) / 1024
	switch r.Status {
	case "Accepted":
		stdout, ok := r.Files["stdout"]
		if !ok {
			return result, errors.New("missing collected stdout")
		}
		if normalize(stdout) == normalize(expected) {
			result.Status = "AC"
		} else {
			result.Status = "WA"
		}
	case "Time Limit Exceeded":
		result.Status = "TLE"
	case "Memory Limit Exceeded":
		result.Status = "MLE"
	case "Output Limit Exceeded":
		result.Status = "OLE"
	case "Nonzero Exit Status", "Non Zero Exit Status", "Signalled", "Dangerous Syscall":
		result.Status = "RE"
	default:
		return result, fmt.Errorf("sandbox status %q", r.Status)
	}
	return result, nil
}

func normalize(output string) string {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}
