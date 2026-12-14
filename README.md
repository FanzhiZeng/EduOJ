# EduOJ

**把「在线课件学习」与「随堂编程判题（OJ）」合二为一的开源教学平台。**

在计算机课程教学里，老师和学生往往需要在网课平台和在线判题网站之间来回切换。EduOJ 把它们整合到同一个浏览器页面里：老师在一个地方发课件、管班级、留编程题、看成绩；学生点开网页就能边看 Word / PPT / PDF / Markdown 讲义，边写代码并立即获得自动评测反馈。

---

## 一眼看懂：它能帮谁做什么？

### 👩‍🏫 老师与助教
* **直接发常见格式的课件**：上传 Word（`.docx`）、PDF、PPT（`.pptx`）或在线编写 Markdown 讲义与幻灯片，学生打开网页就能直接看，不用折腾格式转换。
* **轻松管班级与权限**：按课程生成邀请码，支持设置试看章节、控制草稿与发布状态，并可分配助教协助管理。
* **布置编程作业与批改**：编写编程题与测试数据，系统自动判题并汇总学生成绩。

### 👨‍🎓 学生
* **浏览器里一站式学习**：免装插件即可在线阅读多格式课件（也支持下载原文件复习）。
* **写完代码立刻知道对错**：在线提交程序，后台安全沙箱自动运行并返回详细结果（通过 / 答案错误 / 超时 / 超内存 / 运行错误等）及每组测试点耗时。

### 🛠️ 学校 / 课程管理员
* **集中管理课程与账号**：创建课程并指派授课教师、启停用户账号，查看集群状态、判题队列和操作审计。

---

## 核心特点

* **浏览器原生预览多格式课件**：`.docx`、`.pdf`、`.pptx` 与 Markdown 幻灯片均在浏览器端直接渲染，服务器负责鉴权和分发原文件。
* **细粒度双层权限控制**：同时支持全局角色（游客 / 普通用户 / 管理员）和课程内角色（游客 / 学生 / 助教 / 教师），未选课或未公开的课件与受保护下载链接会自动拦截。
* **安全隔离的分布式判题**：基于 `go-judge` + Linux cgroup v2 沙箱隔离执行学生代码，支持多台判题节点协同消费与单点故障自动接管。
* **三台服务器协作**：当前已验证一台调度与数据节点和两台应用与判题节点。单台应用节点故障时另一台可接管。调度与数据节点仍是单点。

---

## 当前功能进度

- [x] **账号与双层权限**：用户注册/登录、独立初始管理员引导、全局与课程双层 RBAC 权限校验
- [x] **课程与班级管理**：课程创建/归档/软删除、邀请码加入与轮换、成员角色管理（教师 / 助教 / 学生）
- [x] **多格式课件阅读与受控下载**：Markdown、Word（`.docx`）、PDF、PPT（`.pptx`）、Markdown 幻灯片在线预览及鉴权下载
- [x] **在线编程判题（C、C++、Python 3）**　支持语言模板、异步沙箱判题、多节点接管、提交审阅和批量重判
- [x] **多机高可用自动化部署**：基于 Ansible 一键编排 LVS-DR + Keepalived + Nginx（HTTPS）+ PostgreSQL + Redis + NFSv4
- [x] **选择题**：单选与多选、Markdown 题干与公式、即时判分和解析、个人作答记录与历史最高分
- [x] **测试点管理**：按版本导入 ZIP，逐点设置可见性与备注，学生按需预览或下载完整文件
- [x] **独立题库**　登录用户可编写并授权题目。课程引用固定版本，共享测试文件，原题更新不会自动改变已有课程。
- [x] **Checker**　可编辑默认文本、逐词与浮点比对模板，支持 C++17 和 testlib.h。[出题说明](docs/UI_Design.md#checker--019)
- [x] **成绩与运维**　成绩簿和 CSV 导出、管理员用户管理、集群监控、判题排查和全局操作审计
- [ ] **后续版本**　单机 `Docker Compose` 体验包与 Ansible 跨环境配置模板

---

## 🤖 使用 AI Agent 快速部署

如果你是老师或普通用户，**不需要手动敲复杂运维命令**，可以直接把本仓库交给任意具备终端能力的 AI Agent（如 Claude Code、Codex、Antigravity 等）协助完成部署。

### 1. 给普通用户的推荐提问方式
把下面这段话发给你的 AI Agent（按实际情况替换括号内容）：

> 请阅读本仓库的 `README.md` 和 `docs/OPS_RUNBOOK.md`，帮我部署 EduOJ。
> 我有【3】台 Ubuntu 服务器，IP 分别是【...】，SSH 登录用户是【...】，希望通过【某个同网段空闲 VIP 或域名】访问。请先检查环境并告知需要我确认的信息，再执行部署。

### 2. 给 AI Agent 的部署指引（Agent-Readable Guide）

在动手修改配置或执行部署前，请先向用户确认以下信息：

| 需确认项 | 说明 |
| :--- | :--- |
| **机器拓扑与 IP** | 调度/数据节点（`[director]` / `[data]`）与应用/判题节点（`[app_nodes]`）的 IP、主机名与角色分配 |
| **SSH 与提权方式** | 登录用户名、是否已配置免密 SSH、`sudo` 是否需要交互密码 |
| **网络与入口** | 内网网卡名称（如 `eth0` / `ens37`）、内网 CIDR、LVS 入口 VIP（多机集群模式）以及 HTTPS 证书策略（自签 CA 或已有证书） |
| **运行模式** | 多机集群请走下方 Ansible 流程；当前单机一键 `docker-compose.yml` 仍在规划中（详见 [技术架构文档 §3.3](docs/TECHNICAL_DESIGN.md)） |

**核心环境要求**：
* **目标服务器**：Ubuntu 22.04 LTS（x86_64，内核开启 cgroup v2；单应用节点建议 ≥ 1C 2G，数据/调度节点建议 ≥ 2C 4G）
* **控制机 / 构建机**：Go ≥ 1.27、Node.js ≥ 22.12（含 npm）、Ansible、Python 3

**关键文件与入口导航**：
* **机器清单**：[`infra/ansible/inventory/hosts.ini`](infra/ansible/inventory/hosts.ini) — 配置 `[director]`、`[data]`、`[app_nodes]` 主机 IP 与 SSH 用户
* **集群参数**：[`infra/ansible/inventory/group_vars/all.yml`](infra/ansible/inventory/group_vars/all.yml) — 配置 `eduoj_vip`、`eduoj_lan`、`eduoj_interface`、`eduoj_ubuntu_mirror` 等
* **基础设施编排**：[`infra/ansible/playbooks/site.yml`](infra/ansible/playbooks/site.yml)（或入口脚本 [`infra/ansible/m1.sh`](infra/ansible/m1.sh)）
* **应用与判题部署**：[`infra/ansible/playbooks/m2a.yml`](infra/ansible/playbooks/m2a.yml)、[`infra/ansible/playbooks/m2a-web.yml`](infra/ansible/playbooks/m2a-web.yml)（或入口脚本 [`infra/ansible/m2a.sh`](infra/ansible/m2a.sh)）
* **详细分步手册**：[`docs/OPS_RUNBOOK.md`](docs/OPS_RUNBOOK.md) — 包含凭据初始化、HTTPS 证书签发、部署命令、故障演练与验证步骤
* **密码恢复**：在 vm1 通过部署账号执行 `bash infra/ansible/reset-admin.sh` 恢复 eduoj_admin。平台管理员可从「管理员后台 → 用户管理」重置普通用户密码。[操作说明](docs/OPS_RUNBOOK.md#密码恢复与用户管理)
* **首次管理员领密**：首次部署会自动创建全局管理员账号 `eduoj_admin` 并仅在部署控制终端显示一次性初始密码；若领取中断且尚未确认，可在控制机执行 `bash infra/ansible/show-admin.sh` 领取，登录后请立即修改密码。

---

## 本地开发与测试

如需在本地电脑开发或运行测试（需要 Go ≥ 1.27 与 Node.js ≥ 22.12）：

```bash
# 1. 启动后端 API（默认监听 http://127.0.0.1:8080）
cd backend
go run ./cmd/api

# 2. 另开终端启动前端开发服务器
cd frontend
npm ci
npm run dev
```

运行自动化测试与生产构建：

```bash
# 后端单元测试与静态检查
cd backend
go test -count=1 ./...
go vet ./...

# 前端单元测试与构建产物（输出至 frontend/dist/）
cd ../frontend
npm test
npm run build
```

---

## 目录结构与延伸阅读

```text
EduOJ/
├── backend/                # Go 后端（API 服务、判题 Worker、数据库迁移与管理工具）
├── frontend/               # React + TypeScript + Vite 前端（含多格式课件浏览器端渲染）
├── infra/ansible/          # Ansible 自动化运维清单、Roles、Playbooks 与验证脚本
└── docs/                   # 产品需求、技术架构与运维部署手册
```

* 📖 **[产品需求文档（PRD.md）](docs/PRD.md)** — 完整功能定义、双层权限矩阵与用户使用旅程
* 🏗️ **[技术架构与实施方案（TECHNICAL_DESIGN.md）](docs/TECHNICAL_DESIGN.md)** — LVS-DR 原理、判题流水线、数据模型与多环境设计
* 🧰 **[运维与部署手册（OPS_RUNBOOK.md）](docs/OPS_RUNBOOK.md)** — 详细部署命令、HTTPS 配置、管理员初始化与高可用验收指南
