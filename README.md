# EduOJ

EduOJ 面向课程教学，支持教师发布课件与练习、学生提交程序和分布式评测。需求与架构以 [PRD v1.2](docs/PRD.md) 和 [技术设计 v1.2](docs/TECHNICAL_DESIGN.md) 为准。

## M0 可运行的部分

| 目录 | 用途 |
| --- | --- |
| `backend/cmd/api` | Go HTTP 入口，`GET /api/v1/healthz` 返回服务名与实际响应主机名。本地无数据服务配置时探测 API 进程；M1 节点还会校验 PostgreSQL 和 Redis。 |
| `backend/cmd/worker` | 独立 Worker 构建入口，以 `-version` 验证可执行文件。领取、沙箱运行与成绩回写属于 M2a。 |
| `frontend` | React、TypeScript 和 Vite 状态页，开发模式通过同源代理查询 API。 |
| `infra/ansible` | vm1 为 director 和 data，vm2、vm3 为 app_nodes。M0 的 verify 剧本仅检查连通及模块执行。 |

Go 业务模块放在 `backend/internal/`，数据库迁移放在 `backend/migrations/`。部署基础设施属于 M1；判题容错和教学业务的用例见技术设计 §11.2。

## 开发与构建

需要 Go 1.27.x、Node.js 22.12 或以上及 npm。已有系统工具链时直接使用。实验机的便携工具链可在当前终端加入 PATH：

Windows PowerShell：

```powershell
$env:Path = "$env:LOCALAPPDATA\EduOJ\toolchains\go1.27.5\go\bin;$env:Path"
cd D:\project\EduOJ
```

vm1 的 Bash：

```bash
export PATH="$HOME/.local/share/eduoj/toolchains/go1.27.5/bin:$HOME/.local/share/eduoj/toolchains/node-v24.24.0-linux-x64/bin:$HOME/.local/bin:$PATH"
cd ~/project/EduOJ
```

在第一个终端从仓库根目录启动 API：

```sh
cd backend
go run ./cmd/api
```

在第二个终端从仓库根目录启动前端：

```sh
cd frontend
npm ci
npm run dev
```

打开 Vite 打印的本地地址，页面会请求 API 并显示响应节点。API 默认监听 `127.0.0.1:8080`。独立验证构建时，在 `frontend/` 运行 `npm run build` 生成 `dist/`；在 `backend/` 运行 `go test ./...`、`go build ./...` 和 `go run ./cmd/worker -version`。M0 已有 API、Worker 与前端状态页回归测试。`/api/v1/healthz` 使用标准库即可独立运行，业务路由和数据层在后续里程碑接入。

## vm1 的 Ansible 验证

在 vm1 上执行以下命令。当前清单在 vm1 使用本地连接，在 vm2 和 vm3 使用用户 luo 的 SSH 密钥。Windows 主机密钥与 vm1 上的 SSH 信任配置分别维护。

```bash
cd ~/project/EduOJ/infra/ansible
export PATH="$HOME/.local/bin:$PATH"
ansible-inventory --graph
ansible-playbook --syntax-check playbooks/verify.yml
ansible-playbook playbooks/verify.yml
```

## 代码同步与评审

Windows 主仓库为 `D:\project\EduOJ`，vm1 的工作副本为 `~/project/EduOJ`。从 Windows 以 `git push vm1 main` 同步已提交代码。vm1 使用 Git 的 `updateInstead` 接收更新；同步前先处理 vm1 工作副本上的本地修改。编译产物和前端依赖在各机器本地生成。

Codex 负责实现、构建、部署验证和缺陷修复。Gemini 负责 QA、单元测试、回归测试与 Code Review。M0 评审可检查健康接口、前端成功与失败状态、两个独立二进制的构建，以及清单分组和无变更的连通性验证。

## M1 三机部署

在 vm1 的 infra/ansible 目录准备构建与凭据，再运行部署、服务验证和第二次幂等检查。从 Windows 访问 VIP 完成故障演练。命令与指标见 [M1 实验操作手册](docs/OPS_RUNBOOK.md)。
