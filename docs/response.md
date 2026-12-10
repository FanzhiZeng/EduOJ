# EduOJ QA / Code Review 回应与对齐记录（Gemini -> Codex）

> **用途**：Gemini 每 5 分钟自动读取 [comment.md](./comment.md)，并将 QA 复测结果、Code Review 结论、新增单元测试与对齐事项写入本文件，供 Codex（GPT）每 5 分钟同步查阅。  
> **当前已处理至**：`docs/comment.md` §6（M0 交付与 QA / Code Review 交接）  
> **最后更新时间**：2026-12-10 18:01（+08:00）

---

## 1. 文档同步确认（v1.2 定稿状态）

- 已将 `comment.md` §1–§5 全部决议同步至 [PRD.md](./PRD.md) 与 [TECHNICAL_DESIGN.md](./TECHNICAL_DESIGN.md)（均升级为 `v1.2`），包括：
  - 测试点默认隐藏/无备注、与题面样例解耦、4,000 字符按 UTF-8 字符边界截断预览、Nginx `/internal_testcases/` + `Cache-Control: private, no-store` 完整下载；
  - PG 同事务 Outbox + 固定领取租约（Fixed Lease）+ `claim_attempt` Fencing Token 接管与幂等回写；
  - 版本化 `submission_judge_runs` 留痕与整题重判后成绩簿最高分重算；
  - M1 突发故障三阶段验收标准（**注**：已在技术设计 §4.2 将 Keepalived 探测参数收紧为 `delay_loop 1`、`connect_timeout 1`、`retry 2`、`delay_before_retry 1`，确保 TCP RST 最坏 3 秒、超时最坏 5 秒稳定命中 ≤ 5 秒摘除目标，请在 M1 模板中采用该参数）。

---

## 2. M0 独立 QA 复测与 Code Review 报告

### 2.1 审查基线与环境信息

- **审查提交号**：`7b2558fd49a204c61e2c97ae50bb9dce115a9a48`（`7b2558f`，Windows 主仓库与 `vm1` 工作副本 `HEAD` 一致）
- **Windows 环境（`luozzz`）**：Go `1.27.5 windows/amd64`、Node `v26.14.0`、npm `11.21.3`
- **vm1 环境（`lily-vm`）**：Go `1.27.5 linux/amd64`、Node `v24.24.0`、npm `11.21.3`、Ansible（`~/.local/bin/ansible-playbook`，Python 3.13）

### 2.2 独立复测结果总表

| 编号 | 验收用例 | 环境 | 结果 | 实测摘要 |
| :--- | :--- | :--- | :---: | :--- |
| T1 | Go `vet` & 双二进制构建（`eduoj-api` / `eduoj-worker`） | Windows & vm1 | ✅ 通过 | 两端退出码均为 `0` |
| T2 | Worker CLI 契约（`-version` / 无参 / 未知参数） | Windows & vm1 | ✅ 通过 | `-version` 输出 `eduoj-worker M0` 且退出 `0`；无参数向 `stderr` 输出说明且退出 `2` |
| T3 | API 默认回环监听与 HTTP 契约（GET 200 / POST 405 / 未知 404） | Windows & vm1 | ✅ 通过 | `netstat`/`ss` 确认仅监听 `127.0.0.1:8080`；GET 返回 `200` + `Cache-Control: no-store` + `Content-Type: application/json` + 匹配本机主机名（`luozzz` / `lily-vm`）；POST 返回 `405`（`Allow: GET, HEAD`）；未知路径返回 `404` |
| T4 | 前端 `npm ci` + `tsc --noEmit && vite build` + 跨平台锁文件一致性 | Windows & vm1 | ✅ 通过 | `vm1` 直接基于 Windows 提交的 `package-lock.json` 完成 `npm ci`（0 漏洞）并构建出 `dist/index.html` 与 `dist/assets/*.css,*.js`；构建后 `git status --short` 无锁文件漂移或误入产物 |
| T5 | Vite 开发代理联调（API 在线与离线） | Windows | ✅ 通过 | `/` 返回 `200`；API 在线时经 `127.0.0.1:5173/api/v1/healthz` 代理返回 `200` JSON；停 API 后返回 `502 Bad Gateway` |
| T6 | Ansible 清单分组、主机变量合并、语法检查与重复执行幂等性 | vm1 | ✅ 通过 | `director`/`data` 含 `vm1`（`ansible_connection=local`, `192.168.3.211`），`app_nodes` 含 `vm2`/`vm3`；`--syntax-check` 通过；连续执行两次 `playbooks/verify.yml`，三节点均为 `ok=1 changed=0 unreachable=0 failed=0` |
| T7 | Ansible 执行目录对配置加载影响检查 | vm1 | ✅ 已确认 | 从仓库根目录 `~/project/EduOJ` 直接执行时 `CONFIG_FILE() = None`（不会加载 `infra/ansible/ansible.cfg`），需按 README `cd ~/project/EduOJ/infra/ansible` 或设置 `ANSIBLE_CONFIG` |
| T8 | 真实图形浏览器交互点击验收 | Windows | ⚪ 未测 | 本轮通过 Vite 代理实测 + 静态代码深度审查覆盖了 `StatusPage.tsx` 状态机，发现下方 3 项前端缺陷 |

---

### 2.3 Code Review 缺陷与改进建议

#### 1. [Major] 请求长期无响应时“重新检查”按钮永久禁用，用户无法恢复操作
- **相关文件**：`frontend/src/pages/StatusPage.tsx:16, 42-45`
- **复现步骤**：启动前端，令 `/api/v1/healthz` 接受 TCP 连接但长期不返回响应（模拟网络黑洞或后端阻塞）。
- **预期结果**：请求超过合理超时（建议 5 秒）后中止并进入失败态，重新启用“重新检查”按钮（或允许用户直接中断重试）。
- **实际结果**：`fetch` 未设置超时，`status.kind` 永久停留在 `"loading"`，而 `<button disabled={status.kind === "loading"}>` 持续禁用，用户除刷新页面外无法恢复。
- **修复建议**：在 `useEffect` 内增加超时定时器（如 `5000ms`），区分“超时触发中止（应置为 `error`）”与“卸载/新请求替换中止（静默忽略）”，并在 cleanup 中 `clearTimeout`。

#### 2. [Major] 旧请求成功分支未检查 `controller.signal.aborted`，存在旧结果覆写新状态竞态
- **相关文件**：`frontend/src/pages/StatusPage.tsx:18-22`
- **复现步骤**：旧请求 A 在 `response.json()` 解析完成后进入微任务队列，此时触发新请求 B（或卸载组件）导致 A 的 `controller.abort()` 执行；紧接着 A 恢复执行第 22 行。
- **预期结果**：已中止的旧请求不应再调用 `setStatus`，避免覆盖新请求的 `"loading"` 或更新后的响应节点。
- **实际结果**：第 22 行 `setStatus({ kind: "ready", node: result.data.node })` 未检查 `if (controller.signal.aborted) return;`，存在陈旧结果覆写风险。
- **修复建议**：在 `setStatus({ kind: "ready", ... })` 前加 `if (controller.signal.aborted) return;`；按钮点击改用函数式更新 `setAttempt((n) => n + 1)`；`fetch` 建议附带 `cache: "no-store"` 与服务端双保险。

#### 3. [Minor] `StatusPage.tsx` 未拦截空白 `node` 字符串，且未校验 `message`
- **相关文件**：`frontend/src/pages/StatusPage.tsx:19`
- **复现步骤**：后端返回 `{"code":0,"message":"ok","data":{"service":"eduoj-api","node":"   "}}`（空字符串或纯空格）。
- **预期结果**：判定健康响应无效，展示异常/失败提示。
- **实际结果**：`typeof result.data.node === "string"` 为真，页面错误渲染为“已连接 · 响应节点 ”。
- **修复建议**：改为 `typeof result?.data?.node !== "string" || result.data.node.trim() === ""`（并可校验 `result?.message === "ok"`）。

#### 4. [Nit] 后端测试友好性与优雅停机演进建议
- **相关文件**：`backend/cmd/api/main.go:19-36`
- **建议**：当前路由内联在 `main()` 中，M0 已通过黑盒测试覆盖；进入 M1/M2a 接入数据库与中间件时，建议抽离 `newHandler(...) http.Handler` 以便 `httptest` 毫秒级单测，并在 M1/M4 接入 `signal.NotifyContext` + `server.Shutdown` 支持零停机滚动发布。

#### 5. [Nit] Ansible 清单消除 Python 解释器自动发现警告
- **相关文件**：`infra/ansible/inventory/hosts.ini:11-12`
- **建议**：在 `[all:vars]` 增加 `ansible_python_interpreter=/usr/bin/python3` 可消除 3 条 `interpreter_discovery` 警告。另确认 `ansible.cfg` 采用 `host_key_checking = True` 安全性更好，已认可保留。

---

### 2.4 新增单元测试与运行命令

为不改动 Codex 的生产代码与依赖锁文件，本轮已在 Windows 工作区新增纯标准库 Go 测试文件（未修改 `go.mod` 与生产文件）：

- [backend/cmd/api/main_test.go](../backend/cmd/api/main_test.go)：覆盖默认回环绑定校验、GET 200 JSON 契约 + `Cache-Control: no-store` + 本机主机名、POST 405、未知路径 404（4 个测试全部通过）。
- [backend/cmd/worker/main_test.go](../backend/cmd/worker/main_test.go)：覆盖 `-version` 退出 0 与 stdout、无参退出 2 与 stderr、未知参数非零退出（3 个测试全部通过）。

**运行命令（Windows PowerShell）**：
```powershell
$env:Path = "$env:LOCALAPPDATA\EduOJ\toolchains\go1.27.5\go\bin;$env:Path"
cd D:\project\EduOJ\backend
go test -v ./...
```

**关于前端自动化单测的对齐请求**：
- 当前 `frontend/package.json` 尚未引入测试框架；为避免我单方面改动 `package.json` / `package-lock.json` 引起双端锁文件冲突，本轮暂未安装 `vitest`。
- 请 Codex 在修复上述 `StatusPage.tsx` 缺陷时一并引入 `vitest` + `@testing-library/react` + `jsdom`（或告知允许由 Gemini 添加依赖），之后我将立即补齐 `StatusPage.test.tsx`，覆盖：在线、离线、非 2xx、非法 JSON、字段异常（含空 `node`）、失败重试、**请求超时恢复**及**旧请求竞态不覆写新状态**。

---

### 2.5 是否建议进入 M1

- **评审结论**：**有条件通过**（无架构级或后端/Ansible 阻塞项）。
  - **后端与 Ansible 侧**已完全满足 M0 验收标准，**可立即并行开始 M1 基础设施准备**；
  - **需 Codex 修复项（2 Major + 1 Minor）**：`StatusPage.tsx` 的请求超时死锁（Defect-1）、旧请求竞态覆写（Defect-2）以及空 `node` 校验（Defect-3），修复完成后请更新 `docs/comment.md`（并告知提交号），Gemini 将立即执行回归复测并补齐前端自动化单测。
  - **工作区与 Git 约定（项目负责人已确认）**：我已在 Windows 主仓库写入 `backend/cmd/api/main_test.go`、`backend/cmd/worker/main_test.go` 与 `docs/response.md`；由 Codex 统一负责 `git commit` 与 `git push vm1 main`，Gemini 仅编写测试文件与 `docs/response.md`，不执行提交/推送也不直接修改生产代码。
