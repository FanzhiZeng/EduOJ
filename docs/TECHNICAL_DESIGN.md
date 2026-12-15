# EduOJ 技术架构与工程实施方案

## 020 · 章节工作台与课程封面

- 网页无章时向 `POST /api/v1/courses/{id}/lessons` 传 `create_default_chapter: true` 和 `course_revision`。服务端校验版本和无章前提，同一事务创建隐藏的默认章节、首课时并递增一次课程版本。冲突后重新读取目录，失败整体回滚。旧客户端仍可读取和维护未分章内容。
- 教师工作台复用课程详情。学生视图使用服务端 `?view=student` 返回的授权内容，再限制本章范围。翻页与位置从同一章内课时列表派生。课时编辑保留原版本，引用习题后先刷新课程版本再开放保存。
- 迁移 `020_course_cover.sql` 新增可空的 `courses.cover_key`。列表和详情返回 `has_cover`。课程设置 `PATCH /api/v1/courses/{id}` 可带 Base64 字段 `cover_jpeg`，省略保留，空串恢复默认。浏览器接收不超过 5 MiB 的 JPEG、PNG、WebP，居中裁为 1000 × 452。API 对输入 JPEG 限制 320 KiB 和像素尺寸，解码、重编码后以随机名存入共享课件目录的 `covers/`，成功提交后再清理旧封面。
- `GET /api/v1/courses/{id}/cover` 允许未归档公开课、课程成员或平台管理员读取，已删除、无权访问或未设置返回 404。响应设为 private、no-store。浏览器不直接获取存储路径。

## 019 · 可编程 Checker

- 登录后可读取 `GET /api/v1/checker/template`。作者通过 `POST /api/v1/checker/builds` 提交 `code`，按返回 ID 查询 `GET /api/v1/checker/builds/{id}`。限制每人每分钟 6 次、一个编译槽、源码 64 KiB。只保留当前槽的结果，完成后清空待编译源码。Worker 在普通判题队列空闲时领取任务，租约 35 秒，超时重领使用 attempt 防止旧结果覆盖新结果。排队 15 秒提示等待。创建满 90 秒且没有有效租约时，查询立即返回 SE，作者可发起新编译。Worker 每次领取前最多清理 32 条超时记录，清空临时源码并保留错误状态。已开工且租约有效的编译可继续执行。
- 模板接口保留默认源码字段 `code`，新增 `templates` 列表（文件名、名称与源码）。逐词比较要求各项文本完全相同。浮点模板逐项检查 `|实际值 − 标准值| ≤ ε × max(1, |标准值|)`，只接收有限十进制数，可用科学计数法。非法标答判 SE，非法学生输出、少项或多项判 WA。模板选择不增加数据库字段。
- `checker_code` 只有作者可提交或读取。保存时检查本人最近通过的源码摘要，原已保存代码与内置默认模板例外。旧客户端省略字段不覆盖现有自定义程序。`checker_sources` 用 SHA-256 去重，原题、引用版本与每轮判题绑定 checker_id。已有空引用保留原有 Go 比较逻辑，课程显式升级才接收新版。重判使用发起时的课程配置。
- 使用 [testlib.h 0.9.52](https://github.com/MikeMirzayanov/testlib/blob/4f3df1d02ff0d5c8c29195b3c7dbec6db45118df/testlib.h) 和 C++17。编译与执行使用单独的 [go-judge 请求](https://github.com/criyle/go-judge/blob/v1.14.2/README.md)。Worker 每进程最多缓存 32 个本节点程序句柄，23 小时过期，文件失效可重新编译。编译 CPU 10 秒、墙钟 15 秒、内存 512 MiB。执行 CPU 2 秒、墙钟 4 秒、内存 256 MiB、单进程，标准输出和标准错误分别限制 16 KiB。
- 学生程序正常退出后才运行 `./main input output answer`。正常退出码 0 判 AC，非零退出码 1 或 2 判 WA，其他退出码、超时、超内存或异常判 SE。系统错误不计零分，不向学生透传 Checker 输出。时间内存仍按学生程序统计。只有通过和未通过两种有效评分结果，暂不支持部分分 Checker 或交互题。

## 018 · 题库与固定版本引用

- `/api/v1/bank` 仅面向已登录用户。原题用 `bank_owner_id` 归属个人且没有课程、课时。授权记录在 `bank_grants`，授权和撤销进入 `global_audit_v18`。授权预览不含答案、隐藏测试点、作者试答或授权名单。
- `POST /api/v1/courses/{id}/bank-items` 同时检查教职权限、课时归属、课程版本、原题授权及版本号。首次引用建立唯一的 `bank_versions(source_id,revision)`。更多课程只关联同一版本。带 `exercise_id` 时仅允许升级同一来源的引用。`course_exercises_v18` 解析题面、样例、模板和选择题配置，保留旧课读取兼容性。
- 本课保存分值、公开状态及教学备注等元数据。测试点用 `source_testcase_id` 指向不可变输入输出路径。更换测试集建立新目录，不在原路径覆盖文件。Worker 以原题 ID 与原测试集版本缓存，同一节点可跨课复用。已排队提交继续按入队时的测试集版本执行。
- 作者验题在现有沙箱中运行，记录为无课程的试答，不计入成绩。单选、多选按课程锁定的答案判分。旧版课程内创建选择题的接口仅保留兼容，网页新题统一由题库创建。

> **v1.4.0 · 2026-12-12 · 课程与权限改造已部署**
> 产品规则见 [PRD](./PRD.md) 和 [权限表 R1–R14](./ROLE_PERMISSIONS.md)。第 7 至 9 节的课程权限、计分及审计实现已在 `8fee430` 部署至实验集群，操作与验收见[运维手册](./OPS_RUNBOOK.md)。
> **协作分工**：Codex 负责功能实现、部署验证与缺陷修复；Gemini 负责 QA、单元测试、回归测试与 Code Review。  
> **项目定位**：现代教学型网课 + 在线判题（OJ）一体化平台，兼顾 Linux + Nginx + LVS-DR + Ansible 生产级运维架构实践，并面向后续高校免费试用与 GitHub 开源发布。

---

## 目录

1. [项目背景、目标与约束](#1-项目背景目标与约束)
2. [实测硬件与网络基线](#2-实测硬件与网络基线)
3. [总体系统架构与节点职责](#3-总体系统架构与节点职责)
4. [核心运维架构：LVS-DR + Keepalived + Nginx + Ansible](#4-核心运维架构lvs-dr--keepalived--nginx--ansible)
5. [课件系统设计（纯前端零转换方案）](#5-课件系统设计纯前端零转换方案)
6. [习题与 OJ 判题系统设计（go-judge + Redis 队列）](#6-习题与-oj-判题系统设计go-judge--redis-队列)
7. [双层 RBAC 权限模型与安全架构](#7-双层-rbac-权限模型与安全架构)
8. [数据模型设计（PostgreSQL）](#8-数据模型设计postgresql)
9. [核心 API 契约与前后端协作](#9-核心-api-契约与前后端协作)
10. [内存与资源预算评估](#10-内存与资源预算评估)
11. [仓库目录结构与分阶段实施路线图](#11-仓库目录结构与分阶段实施路线图)
12. [关键架构权衡与 Review 检查清单](#12-关键架构权衡与-review-检查清单)

---

## 1. 项目背景、目标与约束

### 1.1 核心目标
1. **教学业务目标**：构建一个现代、轻量的「网课 + OJ」融合教学平台，支持课程管理、多格式课件在线学习（Markdown / Word `.docx` / Slide 演示文稿）、课后习题（单选 / 多选 / 编程题）、C / C++ / Python3 在线判题（支持 Starter Code 代码模板）以及双层 RBAC 权限体系。
2. **Linux 运维工程目标**：基于三台 VMware 虚拟机，完整落地 **LVS-DR（四层负载均衡）+ Keepalived（健康检查与自动摘除）+ Nginx（静态资源托管与七层反向代理）+ Ansible（全链路声明式自动化部署与幂等维护）** 架构，并具备可演示的高可用故障切换能力。

### 1.2 已对齐的核心技术栈选型
| 领域 | 最终选型 | 选型理由 |
| :--- | :--- | :--- |
| **四层负载均衡** | **LVS-DR + Keepalived**（VIP `192.168.3.210`） | 三台主机通过 VMnet1 共享二层实验网，响应直回客户端不压 `vm1`；Keepalived 自动健康检查与故障摘除 |
| **自动化运维** | **Ansible**（控制节点在 `vm1`） | 无 Agent、SSH 推送、幂等编排；`vm1` 已具备到 `vm2/vm3` 的免密 SSH |
| **Web 层** | **Nginx**（部署在 `vm2/vm3`） | 托管前端 SPA 静态产物、反向代理 Go API、SSE 转发、`X-Accel-Redirect` 鉴权文件下发 |
| **后端服务** | **Go**（Gin + `pgx`/sqlc 或 GORM + `go-redis`） | 单二进制编译部署简单、内存占用低（~25 MB）、天然无状态适配水平扩展 |
| **前端应用** | **React + TypeScript + Vite + Tailwind CSS + shadcn/ui + CodeMirror 6** | 现代化 UI、打包纯静态产物交 Nginx 托管、对 Markdown/Slide/代码编辑生态极友好 |
| **课件渲染** | **纯前端零转换方案**（`markdown-it` + `KaTeX` + `docx-preview` + `Reveal.js` + `PDF.js` + `pptx-preview`） | 服务端零转换 CPU/内存开销，极度契合 2C4G + 1C2G 硬件约束；数据库预留 V2 服务端转 PDF 字段 |
| **OJ 判题沙箱** | **`go-judge`**（部署在 `vm2/vm3`） | Go 原生轻量沙箱，利用内核 `cgroup v2` + `namespaces` + `seccomp`，适配 1C2G 节点 |
| **数据与队列层** | **PostgreSQL + Redis（缓存 + Stream/Asynq 判题队列 + Pub/Sub）+ NFSv4** | 原生 `systemd` 部署在 `vm1`，省内存、免 Docker 额外开销，全程由 Ansible 管理 |

---

## 2. 实测硬件与网络基线

以下数据来自对三台虚拟机的真实 SSH 探测结果（2026-12-10）：

| 节点 | 主机名 | 虚拟化 / OS / 内核 | CPU / 内存 / 磁盘 | 网卡与 IP | 防火墙 / cgroup | 现状备注 |
| :--- | :--- | :--- | :--- | :--- | :--- | :--- |
| **vm1** | `lily-vm` | VMware / Ubuntu 22.04.5 LTS / `6.8.0-149` | 2C / 3.8 GiB（可用 ~2.6 GiB）+ 2G Swap / 59G（可用 43G） | `ens37`: `192.168.3.211/29`（VMnet1）；`ens33` 桥接，DHCP 提供默认路由 | UFW `active` / `cgroup2fs` | 带桌面环境（`graphical.target`）；已装 `docker 29.10`、`nginx 1.18`（已确认停用释放 `:80`）；已配好阿里云源与到 `vm2/vm3` 免密 SSH |
| **vm2** | `vm2` | VMware / Ubuntu 22.04.5 LTS / `5.15.0-208` | 1C / 1.9 GiB（可用 ~1.4 GiB）+ 2G Swap / 28G（可用 21G） | `ens37`: `192.168.3.212/29`（VMnet1）；`ens33` 桥接，DHCP 提供默认路由 | UFW `active` / `cgroup2fs` | 极简干净环境，仅基础 `python3`；内置 `ip_vs.ko` |
| **vm3** | `vm3` | VMware / Ubuntu 22.04.5 LTS / `5.15.0-208` | 1C / 1.9 GiB（可用 ~1.4 GiB）+ 2G Swap / 28G（可用 21G） | `ens37`: `192.168.3.213/29`（VMnet1）；`ens33` 桥接，DHCP 提供默认路由 | UFW `active` / `cgroup2fs` | 同 `vm2`，极简干净环境 |

**关键前置约束与处理策略**：
1. **VIP 规划**：`192.168.3.210/32` 由 vm1 首次发布前在 ens37 检查占用情况，作为 LVS-DR 集群唯一对外入口 VIP。
2. **端口释放**：`vm1` 上旧版 `nginx`（监听 `:80` / `:8088` / `127.0.0.1:18081-18082`）将在 Ansible 初始化阶段停止并禁用，避免与 LVS VIP `:80` 冲突。
3. **软件源统一**：Ansible `common` role 将在三台机器上使用 inventory 配置的 Ubuntu 镜像（本次为华为云 HTTPS），加速 `nginx`、`gcc`、`g++`、`nfs-common` 等安装。
4. **提权与防火墙**：三台机 `luo` 用户 `sudo` 需输密码且 UFW 均已激活。Ansible 初期通过 `--ask-become-pass`（或受控 `sudoers.d` 配置）提权，并由 `ufw` role 精确按网段放行端口，不直接关闭防火墙。

---

## 3. 总体系统架构与节点职责

### 3.1 逻辑架构与流量拓扑

```mermaid
flowchart TB
    Client["Client Browser / curl\n(Windows VMnet1 192.168.3.209)"]

    subgraph VM1["vm1 (192.168.3.211) - Control + Director + Data Layer"]
        VIP["LVS-DR + Keepalived\nVIP: 192.168.3.210:80"]
        Ansible["Ansible Control Node"]
        PG["PostgreSQL 14\n192.168.3.211:5432"]
        Redis["Redis 6\n192.168.3.211:6379\n(Cache + Queue + PubSub)"]
        NFS["NFSv4 Server\n/srv/eduoj"]
    end

    subgraph VM2["vm2 (192.168.3.212) - App + Judge Node 1"]
        LO2["lo:0 VIP 192.168.3.210/32\n(ARP Suppressed)"]
        NGX2["Nginx :80\n(SPA + X-Accel + Proxy)"]
        API2["eduoj-api (Go :8080)"]
        WRK2["eduoj-worker (Go, conc=1)"]
        GJ2["go-judge (:5050)\ncgroup v2 Sandbox"]
        MNT2["NFS Mount /mnt/eduoj\n+ Local TC Cache"]
    end

    subgraph VM3["vm3 (192.168.3.213) - App + Judge Node 2"]
        LO3["lo:0 VIP 192.168.3.210/32\n(ARP Suppressed)"]
        NGX3["Nginx :80\n(SPA + X-Accel + Proxy)"]
        API3["eduoj-api (Go :8080)"]
        WRK3["eduoj-worker (Go, conc=1)"]
        GJ3["go-judge (:5050)\ncgroup v2 Sandbox"]
        MNT3["NFS Mount /mnt/eduoj\n+ Local TC Cache"]
    end

    Client -- "1. Request -> VIP:80" --> VIP
    VIP -. "2. L2 MAC Rewrite (DR)" .-> LO2
    VIP -. "2. L2 MAC Rewrite (DR)" .-> LO3
    LO2 --> NGX2
    LO3 --> NGX3
    NGX2 -- "3. Direct Response (Bypass vm1)" --> Client
    NGX3 -- "3. Direct Response (Bypass vm1)" --> Client

    NGX2 --> API2
    NGX3 --> API3
    API2 --> PG
    API2 --> Redis
    API3 --> PG
    API3 --> Redis

    WRK2 --> Redis
    WRK2 --> PG
    WRK2 --> GJ2
    WRK3 --> Redis
    WRK3 --> PG
    WRK3 --> GJ3

    MNT2 -. "NFSv4" .-> NFS
    MNT3 -. "NFSv4" .-> NFS
    NGX2 --> MNT2
    API2 --> MNT2
    WRK2 --> MNT2
    NGX3 --> MNT3
    API3 --> MNT3
    WRK3 --> MNT3

    Ansible -. "SSH Automation" .-> VM2
    Ansible -. "SSH Automation" .-> VM3
```

### 3.2 节点职责边界

| 节点 | 角色定位 | 运行组件 | 关键设计原则 |
| :--- | :--- | :--- | :--- |
| **vm1** (`192.168.3.211`) | 调度层 + 运维控制层 + 数据/共享存储层 | `keepalived`、`ipvsadm`、`ansible`、`postgresql`、`redis-server`、`nfs-kernel-server` | **不跑业务应用与 Nginx**；内核态做 L4 转发（零内存负担）；PostgreSQL / Redis 仅监听 `127.0.0.1` 与 `192.168.3.211` 并通过 UFW 仅放行 `vm2/vm3` |
| **vm2** (`192.168.3.212`) | 无状态应用 + 判题节点 1 | `nginx`、`eduoj-api`、`eduoj-worker`、`go-judge`、`gcc/g++/python3`、`nfs-common` | 完全无状态，可随时摘除/重建；判题 worker 严格限单并发（`concurrency=1`），确保 1C2G 下计时稳定、不 OOM |
| **vm3** (`192.168.3.213`) | 无状态应用 + 判题节点 2 | 与 `vm2` **100% 对称**（同一套 Ansible Role 编排） | 与 `vm2` 构成双活应用集群与 2 并发分布式判题池 |

### 3.3 多环境适配、弹性扩缩容与开源工程约束

三台虚拟机（`1 Director/Data + 2 App/Judge`）仅是当前实验室演示“LVS-DR 分流 + 故障摘除 + 分布式判题”的**最小高可用拓扑**，并非架构硬约束。为支撑后续**高校免费试用**与 **GitHub 开源**，业务代码必须与部署拓扑彻底解耦，同一份前后端与判题代码支持以下三种部署形态：

| 部署形态 | 典型设备条件 | 入口与存储方式 | 适用场景 |
| :--- | :--- | :--- | :--- |
| **形态 A：单机极简版** | 1 台 ≥ 2C4G Linux 服务器 | 单机 Nginx（或 Compose 网关）+ 本地目录卷（无 LVS / 无 NFS） | GitHub 5 分钟快速试用、高校单机免费试用 |
| **形态 B：多机机房 / 私有云集群（当前方案）** | 3 台起（可扩至 `N` 台 `app_nodes` 及独立 `[director]` / `[data]`） | `infra/ansible/` 编排 LVS-DR + Keepalived（可扩展 Master/Backup 双机）+ NFSv4 | 校内机房 / VMware / Proxmox 集群与运维实践 |
| **形态 C：公有云多机部署** | 多台 ECS + 托管或自建 DB/Redis | 公有云 SLB 或 Nginx 替代 LVS-DR（规避公有云 VPC 禁止私绑二层 VIP 限制），存储可切 NFS / S3 兼容存储 | 校外云上弹性部署 |

**弹性扩缩容要点**：
- **水平扩容**：Ansible 各角色已基于 `groups.app_nodes` 动态循环；当节点总数超过当前实验子网 `/29` 容量（剩 1 个空闲 IP `.214`）时，仅需放宽子网（如 `/24`）、同步调大 PG `max_connections` 并将验收脚本中的节点集合改为从 inventory 读取。
- **纵向拆分**：`[director]` 与 `[data]` 在清单中已天然分组，可随时拆到不同主机，或扩充备用 Director 组成 Keepalived 主备高可用。

**从 M2a 起必须遵守的 4 条多环境与开源编码约束（零返工防线）**：
1. **配置全环境变量化，应用代码零硬编码拓扑**：Go API 与 Worker 不得硬编码实验室 IP、网卡名、`/mnt/eduoj` 固定路径或固定单并发；统一通过环境变量注入 `EDUOJ_DATABASE_URL`、`EDUOJ_REDIS_ADDR`、`EDUOJ_REDIS_PASSWORD`、`EDUOJ_STORAGE_DIR`、`EDUOJ_JUDGE_URL`、`EDUOJ_WORKER_CONCURRENCY`（1C 设 `1`，多核可调大）、`EDUOJ_FILE_SERVE_MODE`（`x-accel` 走 Nginx 内部跳转零拷贝 / `direct` 走 Go 受控流式直出，兼顾无 Nginx 的本地或单机极简部署）。
2. **文件存储保持 `FileStore` 接口抽象**：课件与测试点读写通过 `internal/storage` 统一接口封装（首版实现本地/NFS POSIX 目录适配器），使未来接入 S3/MinIO 对象存储时业务层零改动。
3. **开源仓库卫生与脱敏**：应用代码与公开配置模板中不写死真实密码、校内域名或个人敏感信息；实验室专用清单与开源示例清单保持可分离，开源发布前补齐 `LICENSE`（MIT / Apache-2.0）并核查 `go-judge` 与前端渲染库许可证兼容性。
4. **交付节奏**：M2a–M4 仍优先完成业务 MVP 与三机运维验收；MVP 稳定后再补齐 `deploy/docker-compose.yml` 与开源双路径部署文档，不阻塞当前里程碑。

---

## 4. 核心运维架构：LVS-DR + Keepalived + Nginx + Ansible

### 4.1 LVS-DR 原理与数据包流转解析

```mermaid
sequenceDiagram
    participant C as Client (192.168.3.209)
    participant D as vm1 Director (VIP 3.210 / DIP 3.211)
    participant RS as vm2 RealServer (RIP 3.212 / lo:0 VIP 3.210)

    Note over C,D: ARP 解析 VIP(192.168.3.210) -> 只有 vm1 响应 ARP (vm2/vm3 已抑制 ARP)
    C->>D: DstIP=3.210, DstMAC=vm1_MAC, SrcIP=Client
    Note over D: IPVS (wrr/wlc) 选中 vm2，仅重写二层目标 MAC 为 vm2_MAC，IP 头完全不变
    D->>RS: DstIP=3.210, DstMAC=vm2_MAC, SrcIP=Client
    Note over RS: vm2 发现 DstIP=3.210 匹配本机 lo:0，交给 Nginx 处理
    RS->>C: SrcIP=3.210, DstIP=Client (经二层直接回包，完全绕过 vm1!)
```

**为什么必须配置 ARP 抑制（`arp_ignore` / `arp_announce`）？**
- 在 LVS-DR 中，`vm1`（`ens37`）与 `vm2/vm3`（`lo:0`）都配置了同一个 VIP `192.168.3.210`。
- 如果不做内核参数抑制，当客户端发 ARP 广播询问“谁是 `192.168.3.210`？”时，`vm2/vm3` 也会抢答，导致客户端流量直接打到单台 RS，绕过 LVS 引发 IP 冲突与负载失衡。
- 因此在 `vm2` 和 `vm3` 上必须配置：
  - `net.ipv4.conf.all.arp_ignore = 1` / `net.ipv4.conf.lo.arp_ignore = 1`：仅当目标 IP 配置在**收到 ARP 请求的那张网卡**上时才回复（因为 VIP 绑在 `lo` 而请求来自 `ens37`，所以不回复）。
  - `net.ipv4.conf.all.arp_announce = 2` / `net.ipv4.conf.lo.arp_announce = 2`：对外发起 ARP 请求时，始终使用出口网卡 `ens37` 的真实 IP（RIP）作为源 IP，绝不把 `lo` 上的 VIP 广播出去。

### 4.2 Keepalived + LVS-DR 参考配置（`vm1`）

> 说明：虽然当前只有 1 台 Director（`vm1`），依然用 Keepalived 管理 VIP 与 IPVS 规则，核心价值在于：1）声明式持久化配置；2）内置 `HTTP_GET` 健康检查，当 `vm2` 或 `vm3` 的 Nginx 或 Go API 故障时秒级自动摘除、恢复后自动回挂；3）未来加一台 `vm4` 即可无缝升级为 Master/Backup 双机热备。

```nginx
# /etc/keepalived/keepalived.conf (on vm1, managed by Ansible)
global_defs {
    router_id EDUOJ_LVS_01
    script_user root
    enable_script_security
}

vrrp_instance VI_EDUOJ {
    state MASTER
    interface ens37
    virtual_router_id 51
    priority 100
    advert_int 1
    authentication {
        auth_type PASS
        auth_pass EduOJ2026
    }
    virtual_ipaddress {
        192.168.3.210/32 dev ens37 label ens37:0
    }
}

virtual_server 192.168.3.210 80 {
    delay_loop 1
    lb_algo wrr
    lb_kind DR
    protocol TCP

    real_server 192.168.3.212 80 {
        weight 1
        HTTP_GET {
            url {
                path /healthz
                status_code 200
            }
            connect_timeout 1
            retry 2
            delay_before_retry 1
        }
    }

    real_server 192.168.3.213 80 {
        weight 1
        HTTP_GET {
            url {
                path /healthz
                status_code 200
            }
            connect_timeout 1
            retry 2
            delay_before_retry 1
        }
    }
}
```

> **健康检查时延预算说明**：上述参数（`delay_loop 1`、`connect_timeout 1`、`retry 2`、`delay_before_retry 1`）共需连续 3 次探测失败才摘除节点（防单次抖动误摘）；当节点 Nginx 停服返回 TCP RST 时，最坏摘除耗时约 `1 + 1 + 1 = 3 秒`（即使连接超时最坏约 `5 秒`），可稳定满足 **≤ 5 秒摘除目标**。

**突发故障分阶段验收方法（区别于计划内滚动发布）**：
- **建立基线**：从 Windows 宿主机持续新建 TCP 连接访问 VIP `192.168.3.210`，记录时间戳、HTTP 状态/连接错误与响应节点（`X-EduOJ-Node`），确认 `vm2` 与 `vm3` 均正常分流响应。
- **故障与摘除**：停止 `vm2` 的 Nginx 并记录故障时刻；以 `vm1` 的 Keepalived 日志与 `ipvsadm -Ln` 状态确认摘除生效时刻；如实汇报时间差（是否 ≤ 5 秒）及故障至摘除窗口内的探测总请求数与失败数（不强求突发故障检测窗口内零失败）。
- **摘除后与恢复**：`vm2` 停服期间持续探测，全部新连接均应由 `vm3` 成功处理；恢复 `vm2` 后确认重新加入调度，并再次观察到来自 `vm2` 的成功响应。计划内滚动发布的平滑切换在 M4 单独验收。

**Real Server（`vm2` / `vm3`）持久化方案**：
- 使用 systemd unit `lvs-rs-vip.service`（Ansible 下发）在开机时执行 `ip addr add 192.168.3.210/32 dev lo label lo:0`，同时通过 `/etc/sysctl.d/99-lvs-dr.conf` 持久化 `arp_ignore=1` 与 `arp_announce=2`。

**LVS-DR 常见踩坑提前规避清单**：
1. **不能在 `vm1` 本机测试 `curl http://192.168.3.210`**：Director 本机访问本地 VIP 走回环，不会按常规经过 LVS-DR 外部调度链路；必须从宿主机（Windows）或同一网段其他主机访问 VIP。
2. **UFW 与 IPVS 放行**：`vm1` 需放行到 VIP `:80` 的入站，且关闭 `vm1` 本地 Nginx；`vm2/vm3` 需放行 `:80` 入站。
3. **长连接与 `persistence_timeout`**：为方便演示负载均衡轮询效果，默认**不开启** `persistence_timeout`（因为后端完全无状态 + JWT 认证，无需会话粘滞）；SSE 长连接仅占用当前命中的 RS 连接，断开重连后通过 Redis Pub/Sub 仍可无感知接收事件。

### 4.3 Nginx 七层代理与安全静态分发（`vm2` / `vm3`）

```nginx
# /etc/nginx/sites-available/eduoj.conf (on vm2 & vm3, managed by Ansible)
upstream eduoj_api {
    server 127.0.0.1:8080;
    keepalive 32;
}

server {
    listen 80 default_server;
    server_name _;
    client_max_body_size 50m;

    # 供运维验收观察当前命中哪台 Real Server（Ansible 渲染 {{ inventory_hostname }}）
    add_header X-EduOJ-Node "vm2" always;

    # Keepalived 健康检查端点：同时探测 Nginx 与本机 Go API 健康度
    location = /healthz {
        proxy_pass http://eduoj_api/api/v1/healthz;
        proxy_connect_timeout 1s;
        proxy_read_timeout 2s;
        access_log off;
    }

    # 前端 SPA 静态资源（带内容哈希的 assets 强缓存，index.html 禁缓存）
    root /var/www/eduoj/dist;
    index index.html;

    location /assets/ {
        expires 30d;
        add_header Cache-Control "public, immutable";
    }

    location / {
        try_files $uri $uri/ /index.html;
    }

    # REST API 反向代理
    location /api/ {
        proxy_pass http://eduoj_api;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Connection "";
    }

    # 判题状态实时推送（SSE：关闭缓冲与代理缓存）
    location /api/v1/submissions/stream {
        proxy_pass http://eduoj_api;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header Connection "";
        proxy_buffering off;
        proxy_cache off;
        proxy_read_timeout 300s;
        chunked_transfer_encoding off;
    }

    # 内部受保护课件静态路径（禁止外部直接访问，仅允许 Go API 鉴权后通过 X-Accel-Redirect 跳转）
    location /internal_uploads/ {
        internal;
        alias /mnt/eduoj/uploads/;
        add_header X-Content-Type-Options "nosniff" always;
    }

    # 内部受保护测试点完整文件下载路径（仅允许 Go API 实时校验课程权限 + is_public 后通过 X-Accel-Redirect 跳转）
    # 配合后端下发 Cache-Control: private, no-store，确保教师将测试点改回隐藏后原有下载地址立刻失效
    location /internal_testcases/ {
        internal;
        alias /mnt/eduoj/testcases/;
        add_header X-Content-Type-Options "nosniff" always;
    }
}
```

> **亮点设计 — `X-Accel-Redirect`**：学生请求 `/api/v1/assets/{id}/content` 时，Go 后端仅校验课程 RBAC 权限，校验通过后返回空响应体 + 响应头 `X-Accel-Redirect: /internal_uploads/<path>`；随后由 Nginx 直接从 NFS 挂载点以零拷贝（`sendfile`）方式流式下发 `.docx` / `.pdf` / `.pptx`，既杜绝未授权 URL 越权下载，又避免大文件撑爆 Go 服务内存。

### 4.4 Ansible 自动化编排结构（控制节点：`vm1`）

```text
infra/ansible/
├── ansible.cfg                   # pipelining=True, host_key_checking=False, forks=5
├── inventory/
│   └── hosts.ini                 # [director] vm1; [data] vm1; [app_nodes] vm2 vm3
├── group_vars/
│   ├── all.yml                   # VIP、子网、镜像源、应用端口、公共路径
│   ├── director.yml              # Keepalived VRRP ID、调度算法、检查间隔
│   ├── data.yml                  # PG 内存参数、Redis maxmemory、NFS 导出配置
│   ├── app_nodes.yml             # Nginx 节点标识、go-judge 参数、worker 并发=1
│   └── vault.yml                 # Ansible Vault 加密：DB 密码、Redis 密码、JWT Secret
├── roles/
│   ├── common/                   # 时区、Ubuntu APT 镜像、基础工具、sysctl 优化、journald 限额
│   ├── ufw/                      # 最小权限防火墙规则（仅放行必要端口与来源 IP）
│   ├── lvs_director/             # 停用 vm1 nginx、安装 ipvsadm & keepalived、渲染配置
│   ├── lvs_realserver/           # lo:0 VIP 持久化 unit + arp_ignore/arp_announce sysctl
│   ├── postgresql/               # 原生安装 PG 14、低内存调优、建库建用户
│   ├── redis/                    # 原生安装 Redis、requirepass、maxmemory、AOF 持久化
│   ├── nfs_server/               # 导出 /srv/eduoj 给 192.168.3.212/213
│   ├── nfs_client/               # 挂载 /mnt/eduoj（soft/noatime + 本地测试点缓存目录）
│   ├── nginx/                    # 安装 Nginx、部署站点配置、下发前端 dist 静态产物
│   ├── go_judge/                 # 安装编译工具链(gcc/g++/python3)、部署 go-judge systemd
│   ├── eduoj_api/                # 下发 eduoj-api 二进制 + env + systemd + 滚动重启
│   └── eduoj_worker/             # 下发 eduoj-worker 二进制 + env + systemd
└── playbooks/
    ├── site.yml                  # 一键全量初始化（基础设施 + 中间件 + 应用）
    ├── deploy.yml                # 零停机滚动发布（先摘/更新 vm2 验证健康，再更新 vm3）
    └── verify.yml                # 自动化验收脚本（探测 VIP、双节点负载分发、DB/Redis/沙箱状态）
```

**零停机滚动发布机制（`deploy.yml`）**：设置 `serial: 1` 逐台更新 `app_nodes`（先 `vm2` 后 `vm3`），更新期间 Keepalived 自动将重启中的节点摘除，全部流量无缝切到另一台健康节点；待新版本 `/healthz` 返回 `200` 并重新加入 LVS 池后，再更新下一台节点。

**Ansible 开箱即用（仅改机器配置即可部署）泛化要求（归入 M4 / 开源整理收口）**：
为确保高校试用或 GitHub 开源用户在部署多机集群时，**只需修改机器清单与基础参数，无需改动任何 Playbook / Role / 验收脚本**，需在现有基于 `groups.app_nodes` 动态循环的基础上补齐以下 4 项改造（当前 M2b/M3 新增 Ansible 任务亦需遵循，避免引入新的实验室硬编码）：
1. **放宽操作系统版本校验**：`playbooks/site.yml` 不再写死仅允许 Ubuntu 22.04（`jammy`），应放宽为支持主流 Ubuntu LTS（如 `['jammy', 'noble']` 等）。
2. **支持异构网卡名**：不再强假设集群所有机器的业务网卡均名为 `ens37`；允许在 `hosts.ini` / `host_vars` 按主机覆盖网卡名，或由 Ansible facts 根据 `ansible_host` 自动匹配对应网卡。
3. **移除脚本“固定 3 节点”假设并补全前置组件自动获取**：验收/幂等检查脚本（如 `m1.sh` 中的 `n != 3`）改为按 inventory 实际主机数动态判定；控制机所需第三方组件（如 `go-judge` 二进制）支持按固定版本自动下载 + SHA-256 校验，同时保留本地离线缓存路径兼容。
4. **示例配置与用户配置分离**：开源发布前将实验室专用配置改为 `hosts.ini.example` 与 `all.yml.example` 模板提交入库，用户本地复制出的真实 `hosts.ini` / `all.yml` 加入 `.gitignore`，避免后续 `git pull` 产生配置冲突。（单机 1 台设备场景继续由 `deploy/docker-compose.yml` 覆盖，与多机 Ansible 形成双路径互补。）

---

## 5. 课件系统设计（纯前端零转换方案）

### 5.1 多格式课件渲染矩阵

| 课件类型 (`content_type`) | 存储方式 | 前端渲染方案 | 核心能力与安全控制 |
| :--- | :--- | :--- | :--- |
| **Markdown** (`markdown`) | 文本直接存 PostgreSQL `lessons.content_md`（配图走附件上传） | `markdown-it` + `KaTeX`（数学公式）+ `Shiki` / `highlight.js`（代码高亮） | 必须经过 `DOMPurify` 严格清洗防 XSS；支持自动提取大纲目录（TOC） |
| **Word 文档** (`docx`) | 原始 `.docx` 存 NFS `/srv/eduoj/uploads/courseware/`，Nginx `X-Accel-Redirect` 下发 | **`docx-preview`** 浏览器端原生解析渲染 | 零服务端负载；同时提供「下载原文件」按钮；上传时校验 ZIP Magic Bytes 与扩展名 |
| **Markdown 幻灯片** (`slide_md`) | 文本存 `lessons.content_md`（使用 `---` 分页） | **`Reveal.js`** 嵌入播放器 + 全屏演示模式 | 极适合计算机课程（代码高亮、公式、键盘翻页、缩略图总览、讲稿模式） |
| **PDF 演示文稿** (`slide_pdf`) | 原始 `.pdf` 存 NFS，`X-Accel-Redirect` 下发 | **`PDF.js`** 幻灯片全屏翻页模式 | 100% 还原教师本地 PPT 导出排版；零服务端负载 |
| **PPTX 演示文稿** (`slide_pptx`) | 原始 `.pptx` 存 NFS，`X-Accel-Redirect` 下发 | **`pptx-preview`** 前端解析预览 + 原文件下载 | 满足直接上传 `.pptx` 需求；UI 提示“复杂动画/排版建议导出 PDF 上传” |

### 5.2 文件上传安全与 V2 扩展预留
1. **上传校验**：限制单文件最大 `30 MB`（Nginx 放宽至 `50 MB`），后端校验 MIME + 文件头魔数（Magic Bytes：`PK\x03\x04` 对应 `.docx`/`.pptx`，`%PDF-` 对应 `.pdf`），以 UUID 重命名存储，彻底杜绝路径穿越与脚本上传执行。
2. **V2 演进预留**：`courseware_assets` 表预留 `converted_pdf_path`、`convert_status`（`none` / `pending` / `done` / `failed`）字段。当前恒为 `none`；若未来扩容硬件希望支持服务端 LibreOffice 转 PDF，只需新增独立转换 Worker 即可，前端无需破坏性重构。

---

## 6. 习题与 OJ 判题系统设计（`go-judge` + Redis 队列）

### 6.1 课后习题体系设计

本期 `exercises` 归属课时，课时可不分章。三种题型共用 `purpose` 和可见性规则。新题默认隐藏且为练习，教学团队试答与学生作答分开记录。

| 题型 (`type`) | 数据结构特点 | 自动判分规则 |
| :--- | :--- | :--- |
| **单选题** (`single_choice`) | `options_json`（A/B/C/D 选项列表）+ `answer_json`（单个正确 key）+ `explanation_md` | 服务端实时同步比对，立即返回得分与解析 |
| **多选题** (`multiple_choice`) | `options_json` + `answer_json`（排序后的多个 key 数组）+ `partial_credit` 开关 | 集合严格一致得满分；可选配置“漏选得一半分、错选 0 分” |
| **编程题** (`programming`) | 关联 `oj_problems`、`oj_problem_templates`、`oj_testcases`（题面、时空限制、语言白名单、Starter Code、独立样例、版本化公开/隐藏测试点与备注） | PG 同事务写提交 + `submission_judge_runs` + `judge_jobs`（Outbox）→ 投递 Redis → `eduoj-worker` + `go-judge` 幂等评测 → 回写留痕并 SSE 推送 |

### 6.2 编程题语言支持与 Starter Code（代码模板）设计

- **支持语言与运行环境**（Ansible 在 `vm2` / `vm3` 统一安装相同版本编译器）：
  - **C**：`gcc`（`-O2 -std=c17 -Wall -lm`）
  - **C++**：`g++`（`-O2 -std=c++17 -Wall`）
  - **Python 3**：`python3`（Ubuntu 22.04 默认 Python 3.10，先 `py_compile` 语法检查再运行）
- **Starter Code 代码模板机制**（`oj_problem_templates` 表，按 `(exercise_id, language)` 唯一）：
  - **核心字段**：
    - `starter_code`：打开题目编辑器时默认展示给学生的初始模板代码（例如带好函数签名、输入读取框架或注释提示）。
    - `prepend_code` / `append_code`（**可选扩展字段**）：默认为空（整文件编译模式）；当教师希望出“填空式/函数式编程题（类 LeetCode）”时，可在 `append_code` 放入隐藏测试驱动代码，判题前由 Worker 自动拼接 `prepend_code + student_code + append_code` 再编译，极大提升教学灵活性！
  - **前端体验**：CodeMirror 6 切换语言时自动加载对应 `starter_code`，并在 `localStorage` 按 `(user_id, problem_id, language)` 暂存草稿，提供“重置为默认模板”按钮。

### 6.3 分布式异步判题流水线（Transactional Outbox + 固定领取租约 + Fencing 幂等回写）

为彻底消除“提交落库但投递失败卡死 `Pending`”以及“Worker 领取后宕机/卡死导致永久卡在 `Judging` 或迟到旧 Worker 覆盖新结果”两类分布式一致性隐患，并支持历史重判留痕，采用 **PG 同事务 Outbox + 固定领取时限（Fixed Lease）+ 领取编号（Fencing Token）原子接管与幂等回写** 机制。

#### 两类计时器的严格区分

| 计时对象 | 起点与预算 | 到期行为 |
| :--- | :--- | :--- |
| **学生程序的单测试点运行** | 从该测试点实际在沙箱开始运行计时，使用题目设定的 `time_limit_ms` | 程序超时，该点判为 `TLE` |
| **Worker 对整份判题任务的一次领取** | 从 Worker 成功领取时开始（不含队列排队时间）；预算覆盖编译时限 + 全部测试点时限之和 + 必要开销缓冲（如 `compile_timeout + sum(case_time_limits) + 15s`），领取时一次性写定 `lease_expires_at` | 健康 Worker 可接管同一 `run_id`。**领取超时本身绝不产生学生的 `TLE`**；首版采用固定预算，不做心跳续期 |

#### 领取、接管与回写协议（同一轮判题沿用同一 `run_id`，每次成功领取递增 `claim_attempt`）

1. **原子领取 / 超时接管**（覆盖 `Pending` 与已过期的 `Judging`）：
   ```sql
   UPDATE submission_judge_runs
   SET status = 'Judging',
       claim_attempt = claim_attempt + 1,
       claimed_by = $worker_id,
       lease_expires_at = $now + $lease_duration
   WHERE id = $run_id
     AND (
       status = 'Pending'
       OR (status = 'Judging' AND lease_expires_at <= $now)
     )
   RETURNING claim_attempt, lease_expires_at;
   ```
   - 返回 **0 行**：说明该 `run_id` 已终态，或正被另一 Worker 持有且**租约未到期** → 直接 ACK 跳过，不触发重复领取。
   - 返回 **1 行**：获得本次领取唯一单调编号 `my_claim_attempt` 与截止时间 `lease_expires_at`。
2. **后台补偿找回（Outbox + 过期租约扫描）**：
   - 定时扫描两类未完成任务并重新投递至 Redis 队列（`FOR UPDATE SKIP LOCKED`）：
     1. `judge_jobs.dispatch_status = 'pending'` 且到重试时间的待投递任务；
     2. `judge_jobs.dispatch_status = 'dispatched'` 且关联 `submission_judge_runs.status = 'Judging' AND lease_expires_at <= NOW()` 的已过期未完成任务。
3. **Fencing 幂等回写（防迟到 Worker 污染成绩或提前关单）**：
   - 评测结束后，Worker 在**单一 PG 事务**中携带 `my_claim_attempt` 条件更新结果：
     ```sql
     UPDATE submission_judge_runs
     SET status = $final_status, score = $score, time_used_ms = $max_time,
         memory_used_kb = $max_mem, compile_output = $compile_out,
         case_results_json = $details, judge_node = $worker_id,
         finished_at = $now
     WHERE id = $run_id
       AND status = 'Judging'
       AND claim_attempt = $my_claim_attempt;
     ```
   - **仅当 `affected_rows == 1`** 时，才在同一事务内：1）更新 `exercise_submissions.current_run_id` 及冗余有效成绩字段；2）将 `judge_jobs.dispatch_status` 置为 `'done'`。
   - 若 `affected_rows == 0`（说明租约已过期并被其他健康 Worker 接管，`claim_attempt` 已递增）：事务回滚并丢弃旧结果，**绝不更新成绩簿，也绝不提前结束接管者的 `judge_jobs`**。

```mermaid
sequenceDiagram
    participant FE as Frontend (React)
    participant API as eduoj-api (vm2 or vm3)
    participant PG as PostgreSQL (vm1)
    participant R as Redis (vm1)
    participant W as eduoj-worker (vm2 or vm3)
    participant GJ as go-judge (localhost:5050)

    FE->>API: POST /api/v1/exercises/:eid/submissions
    Note over API,PG: 单一 PG 事务：写入 exercise_submissions + submission_judge_runs(run_id, Pending, attempt=0) + judge_jobs(pending)
    API->>PG: COMMIT TX
    API-->>FE: 202 Accepted (submission_id, run_id)
    API->>R: Fast-path 投递 judge_job(run_id) 并标记 dispatched
    Note over API,PG: 后台补偿扫表器找回 pending 任务及 lease_expires_at <= NOW() 的过期 Judging 任务

    FE->>API: GET /api/v1/submissions/stream?id=xxx (SSE)
    API->>R: SUBSCRIBE sub:event:{submission_id}

    W->>R: Consume job (run_id, concurrency=1 per node)
    W->>PG: 原子领取/接管：status=Pending OR (status=Judging AND lease_expires_at <= now) -> attempt+1
    Note over W: 若 affected_rows == 0（已终态或租约未到期），直接 ACK 跳过
    W->>R: PUBLISH {submission_id, run_id, status: Judging}
    R-->>API: Event -> SSE Push to FE

    Note over W: 校验本地 /var/cache/eduoj/testcases/{eid}/v{ver}，未命中则从 NFS 原子同步
    W->>GJ: Step 1: Compile (C/C++/Py syntax check, CPU=10s, wall=15s, mem=512MB)
    alt Compile Error
        W->>PG: 单事务 Fencing 回写 (WHERE id=run_id AND claim_attempt=my_attempt) -> CE + submission + job done
    else Compile OK
        loop Each Testcase (1..N)
            W->>GJ: Step 2: Run binary/script with stdin + time_limit + mem_limit
            GJ-->>W: cpu_time, real_time, memory, exit_status, stdout, stderr
            Note over W: 用入队时固定的 Checker 判定，旧题沿用内置文本比对
        end
        W->>PG: 单事务 Fencing 回写 (WHERE id=run_id AND claim_attempt=my_attempt) -> Final + submission + job done
        Note over W: 若 affected_rows == 0（已被接管），回滚丢弃旧结果，不触碰成绩簿与 job
    end
    W->>R: PUBLISH {submission_id, run_id, status: Final, summary...}
    R-->>API: Event -> SSE Push -> FE 展示逐点详情并关闭流
```

**版本化重判（Rejudge）与成绩簿一致性**：
- 教师、助教或管理员发起重判，事务内为每个目标新建判题记录和任务，保留触发人、原因与评分版本。重判不修改题目用途和可见性。
- 通过领取编号校验后，新的有效终态与 `current_run_id` 在同一事务生效。等待中及 SE 保留原有效分，合法的 0 分会生效。选择题使用作答快照。相同满分下，80、90 重判成 100、70 后取 100。
- **分别计算历史成绩和课程汇总**。保留每次提交的有效结果及试答标记。学生成绩只计正式作答，教职个人试答单独查询。矩阵、个人页、旧成绩接口、E07 影响预览及 CSV 复用同一折算逻辑。历史记录不因隐藏、修改满分或切换用途被重写。

#### 6.3.1 先折算，再取最高分（R11）

- 编程题从 `current_run_id` 指向的有效判题读取逐点结果。`round(当前满分 × AC 点数 / testcase_count, 2)` 用 PostgreSQL `numeric` 计算。CE 为有效零分，不要求逐点结果。Pending、Judging、SE 不产生有效分，重判期间仍使用旧的有效记录。仅历史页展示原始两位小数快照。
- 选择题从同一份 `choice_result` 读取原分和原满分，用 `round(原分 × 当前满分 / 原满分, 2)`。两种题都先折算每次提交再按用户、题目、课程和试答标记取最高。SQL 输出整数百分之一分，Go 汇总避免二次浮点舍入。
- 通过率按每名学生每题正式有效提交的 `bool_or` 计算，编程题只认 `AC`，选择题只认 `correct`。例如满分 1、通过 200/201 点，原分虽为 1.00，WA 仍未通过。改满分为 100 后得 99.50。当前计分范围另按第 7.2.1 节过滤。
- 升级前只读检查所有成绩快照、逐点结构和当前结果引用，列出异常 ID 及原因。异常阻断迁移。新增约束先 `NOT VALID` 再验证，未完成任务及 SE 允许空分。读取时先核对 JSON 字段类型、状态、范围和分母再计算，禁止按当前满分猜测历史，禁止用 0 代替不明成绩。

#### 6.3.2 历史摘要与本人源码（R12）

学生请求 `choice-attempts`、提交详情或历次判题时，先检查课程未删除、会话有效、成员仍在籍及提交归属。无权访问原题时，服务端按白名单组装，不透传整份 JSON 快照。

| 受限响应 | 允许返回 |
| --- | --- |
| 选择题 | `id / exercise_id / created_at / status / score / max_score`，不返回标题、题面、选项、作答或解析 |
| 编程题 | 上述摘要加 `language / source_code / run_id / finished_at`，仅本人原始代码。历次判题保留逐次摘要，`cases=[]`，不返回编译日志、测试点、备注、隐藏驱动或标准答案 |
| SSE | 仅 `id / run_id / status`。隐藏或关入口后仍可推到终态。移出成员、停用账号、会话失效或课程删除时在下次事件或心跳复查时断流 |

教职审阅按 E02 独立授权。

### 6.4 测试点公开预览与大文件下载架构

1. **题面样例与测试点数据解耦**：
   - `oj_problems.samples_json` 仅存储教师主动编排的教学样例；测试点元数据按版本存放在 `oj_testcases` 表，新建或导入新版本测试集时，所有测试点默认 `is_public = false`、`note = ""`。
   - 切换测试点 `is_public` 绝不修改 `samples_json`；测试点底层目录 `/mnt/eduoj/testcases/` 始终私有（Nginx `internal`），不暴露任何静态直链。
2. **受限预览接口（`GET /api/v1/testcases/:tid/preview`）**：
   - 反查当前测试集、习题、课时、可选章节和课程。教学团队及管理员可查隐藏点。学生必须在籍且有权访问题目，该点须属当前版本并公开。退出课程、隐藏上级、切换版本或撤回公开后，旧链接不得继续下发。
   - 服务端使用受限流式读取（例如最多读 `4,000 × 4 + 16` 字节），按 **UTF-8 rune（字符）边界**截断至最多 `4,000` 字符（可配置常量），避免把 20 MB 文件整体读入 Go 内存，也避免多字节中文被截断乱码；返回片段、截断布尔标记与原始字节数。
3. **完整大文件下载接口（`GET /api/v1/testcases/:tid/download?part=in|out`）**：
   - 执行与预览完全一致的实时权限 + `is_public` 校验。
   - 校验通过后，Go API 设置响应头 `Cache-Control: private, no-store`、`Content-Disposition: attachment; filename="case_<no>.<in|out>"` 和 `X-Accel-Redirect: /internal_testcases/<rel_path>`，交由 Nginx 零拷贝流式传输大文件。教师改回隐藏后，学生重新请求原预览或下载地址立即返回 `403 Forbidden`。
4. **备注（`note`）展示控制**：
   - 提交结果接口返回逐点结果时关联当前版本的 `oj_testcases.note`（非空则返回，空则省略），但不返回任何隐藏测试点的输入输出内容。

### 6.5 1C2G 节点上的沙箱隔离与稳定性保障

1. **为什么选择 `go-judge` 而非 Docker 容器判题？**
   - `vm2`/`vm3` 仅有 `1 vCPU / 1.9 GiB RAM`，且内核已原生启用 `cgroup v2`。
   - `go-judge` 单二进制常驻内存仅约 `20–30 MB`，通过 Linux `mount/pid/net/ipc/uts` namespaces + `cgroup v2` 精确计量 CPU 时间与峰值内存 + `rlimit` 限制进程数与文件输出大小，单测试点调度开销仅数毫秒，比 Docker 启停快 1–2 个数量级。
2. **单节点严格单并发（`concurrency = 1`）**：
   - `vm2` / `vm3` 均为单核 CPU，若同机并发跑 2 个判题任务会导致 CPU 争抢、真实耗时飙升（误判 TLE）甚至 OOM。
   - 双节点各限 1 并发，集群总计提供 **2 路并行判题能力**；超出部分平稳积压在 Redis 队列中，并通过前端展示排队状态。
3. **测试点本地缓存（避免 NFS I/O 抖动）**：
   - 测试点源数据以 `problem_id` + `testcase_version` 存放在 `vm1` 的 NFS `/srv/eduoj/testcases/`。
   - `eduoj-worker` 判题前检查本地磁盘 `/var/cache/eduoj/testcases/{problem_id}/v{version}`；未命中时原子复制（先拷到临时目录再 `rename`），之后全程读本地磁盘喂给 `go-judge`，既保证多节点数据强一致，又消除判题期网络 I/O 干扰。
4. **恶意代码防御（OJ 安全红线）**：
   - **网络隔离**：`go-judge` 启用独立 network namespace（无网卡），用户代码无法访问内网 `vm1` 数据库/Redis 或外网。
   - **Fork Bomb 防护**：cgroup `pids.max = 32` + `RLIMIT_NPROC`。
   - **编译炸弹防护**：编译阶段单独设置 CPU 10s、墙钟 15s、512 MB 内存限制、输出文件大小限制（如 C++ 模板递归展开炸弹或 `#include </dev/random>`）。
   - **输出泛洪防护（OLE）**：限制 `stdout`/`stderr` 最大捕获字节数（如 16 MB），超限直接判 `OLE`。
   - **过期接管与防脏写**：Worker 崩溃或卡死后，无需依赖心跳续期；一旦达到固定领取截止时间 `lease_expires_at`，后台补偿扫表器将重新投递该 `run_id` 由健康节点接管（递增 `claim_attempt`），迟到旧 Worker 的回写会被 Fencing 校验拒绝，既不丢单也不产生脏成绩。

---

## 7. 双层 RBAC 权限模型与安全架构

### 7.1 角色体系与判定优先级

- **平台角色**分为游客、普通用户和管理员。未登录时按 `guest` 处理，`users.global_role` 仅存储 `user` 或 `admin`。
- **课程角色**仅在指定课程内生效。`course_members.role` 存储 `student`、`ta` 或 `teacher`。没有本课成员记录时，课程角色为 `guest`。

**权限求值规则（Deterministic Evaluation）**：
1. 若 `global_role == 'admin'`：默认拥有全局及任意课程的全部管理权限（同时记录管理员审计日志）。
2. 若未登录：有效全局角色 = `guest`，有效课程角色 = `guest`。
3. 若已登录（`global_role == 'user'`）：访问特定课程资源（`/courses/:courseId/...` 或归属某课程的课件/习题/提交）时，查询 `course_members(course_id, user_id)`；存在则取其 `role`，不存在则有效课程角色 = `guest`。

### 7.2 按操作检查权限

完整矩阵见 [ROLE_PERMISSIONS.md](./ROLE_PERMISSIONS.md)。下表列出需要后端单独判定的操作。所有接口按资源关系反查课程，不能只依赖前端的角色、隐藏按钮或请求中的课程编号。

| 操作 | 允许的主体 | 服务端约束 |
| --- | --- | --- |
| A04–A07 建课、指派首任教师、平台账号与运维 | 平台管理员 | 普通用户在任何课任教均不得获得这些权限 |
| D01–D02 名单与添加学生 | 本课助教、教师、管理员 | 助教仅可新增学生，已有成员不得被覆盖。自助和凭码入口同样不可更新角色 |
| D03–D04 移除和角色变更 | 本课教师、管理员 | 在课程锁内重查角色，保留至少一名在用教师 |
| C01–C07 内容、显隐、展示、加入方式 | 本课助教、教师、管理员 | C07 无需审批，计分变化同事务留痕。拒绝借通用编辑接口改入口、用途或计分题满分 |
| C11、C08–C10、E07 学习入口、课程生命周期和计分方案 | 本课教师、管理员 | 归档后只允许恢复、软删除及授权只读操作。活动课程中助教仍能查班级成绩、导出、重判 |
| B01–B07 学习与试答 | 按第 7.2.1 节 | 试看只读。教师和助教可预览隐藏内容，试答不得计入班级成绩 |
| E01–E06 历史、重判和导出 | 学生限本人，教学团队及管理员按课程授权 | 已移除成员不能读取历史。归档只读、禁止重判。课内角色变化后下一次请求及流式复查须生效 |

#### 7.2.1 访问与计分分开计算

| 判断 | 规则 |
| --- | --- |
| 招生 | 正常课程可在开课前招生。私有课禁用自助。凭码加入须校验当前加入方式和有效码。关闭或轮换后旧码失效 |
| 内容可见 | 对目标题目检查题目、课时及所属章节。无章节时跳过该层。课件检查自己的展示设置和父级。课件隐藏不影响同课时习题 |
| 游客试看 | 正常、公开、学习入口已开、指定章节或课时允许试看且内容可见。公开但未开课仅可看简介和按规则报名 |
| 学生访问 | 在籍、入口已开、内容可见。临时关入口时保留个人历史成绩。归档复习沿用归档前可访问内容，禁止新提交。删除后所有常规访问均拒绝 |
| 新作答 | 正常课程、学生有题目访问权。选择题和编程题在提交事务内复查，拒绝旧页面提交。归档或关闭入口不接受新的正式提交 |
| 计入课程总分 | 仅当 `purpose = graded` 且题目、课时及所属章节均可见。**不引用**学习入口、课程展示、试看、招生、测试点开关或归档标记 |

汇总以当前学生名单为准，保留没有有效提交的学生行，零分与无成绩分开。题目进入或退出计分范围时，学生总分和课程满分同时调整。通过率分母取全部在籍学生。搜索不改变统计和 CSV 范围。个人页、矩阵和导出从同一套查询规则生成，各次请求用一致的数据库快照。

#### 7.2.2 写入顺序与审计

1. 按现有锁顺序先取必要的成员管理锁，再锁课程行，重查成员、归档状态、资源归属与修订号。选择题、编程题提交和加入操作与课程写入协调，避免读到旧权限后再写入。
2. C07 只更新目标节点。移动课时、调整题目归属同样可能改变计分集合。比较操作前后受影响的题目，记录操作者、时间、目标、变更前后值、受影响题号及前后计分状态。审计失败时回滚，不留半次修改。
3. E07 单独授权。已有提交时先展示人数、满分和示例分数差异，确认时复核修订号并记录原因。C07 无需教师审批。C11 仅变更入口，不批量写入下级内容。任何显隐变更均不调用重判、不删除判题记录。
4. 层级恢复以当前各级开关为准，恢复后取最新有效最高分。若隐藏期间有在途判题完成，按原任务正常保存，恢复可见后再纳入。

### 7.3 认证与 Web 安全设计
- **无状态认证**：`Access Token`（JWT HS256，有效期 30 min）+ `Refresh Token`（存 HttpOnly Secure Cookie，并在 Redis 维护 session 白名单支持主动登出/踢人）；双节点 `vm2`/`vm3` 共享同一 JWT Secret，天然适配 LVS 无粘滞负载分发。
- **密码存储**：`argon2id` 或 `bcrypt`（cost=12）。
- **限流保护**：基于 Redis 滑动窗口，对登录接口（防爆破）与编程题提交接口（如单用户 10 秒内最多 2 次提交，防刷爆判题队列）实施精准限流。

---

## 8. 数据模型设计（PostgreSQL）

### 8.1 核心实体关系图（ER）

```mermaid
erDiagram
    users ||--o{ course_members : "enrolls"
    courses ||--o{ course_members : "has"
    courses ||--o{ chapters : "contains"
    chapters ||--o{ lessons : "contains"
    lessons ||--o{ courseware_assets : "attaches"
    courses ||--o{ exercises : "owns"
    lessons ||--o{ exercises : "links_optional"
    exercises ||--o| oj_problems : "extends_when_programming"
    oj_problems ||--o{ oj_problem_templates : "defines_starter_code"
    oj_problems ||--o{ oj_testcases : "versioned_cases"
    exercises ||--o{ exercise_submissions : "receives"
    users ||--o{ exercise_submissions : "submits"
    exercise_submissions ||--o{ submission_judge_runs : "has_runs"
    submission_judge_runs ||--|| judge_jobs : "dispatched_via_outbox"
```

### 8.2 核心表结构清单

| 表名 | 关键字段 | 索引与约束要点 |
| :--- | :--- | :--- |
| `users` | `id`, `username`, `email`, `password_hash`, `display_name`, `global_role` (`user`/`admin`), `is_active`, `created_at` | `UNIQUE(username)`, `UNIQUE(email)` |
| `courses` | `id`、`slug`、`title`、`description`、`visibility`、`enrollment_mode`、`join_code`、`learning_open`、`archived_at`、`deleted_at`、`revision`、`created_by` | 新课默认 `private`、`manual`、入口关闭。`self` 仅允许公开课程，`invite` 才能持有有效码。删除优先于归档 |
| `course_members` | `course_id`, `user_id`, `role` (`student`/`ta`/`teacher`), `joined_at` | `PRIMARY KEY(course_id, user_id)`, `INDEX(user_id)` |
| `chapters` | `id`、`course_id`、`title`、`sort_order`、`is_visible`、`is_free_preview` | 可见性、试看默认关闭。保留未分章课时 |
| `lessons` | `id`, `course_id`, `chapter_id`, `title`, `content_type` (`markdown`/`docx`/`slide_md`/`slide_pdf`/`slide_pptx`), `content_md`, `primary_asset_id`, `is_free_preview`, `is_visible`、`asset_visible`, `sort_order` | `INDEX(course_id, chapter_id, sort_order)` |
| `courseware_assets` | `id`, `course_id`, `uploader_id`, `original_filename`, `storage_rel_path`, `mime_type`, `file_size`, `sha256`, `convert_status` (`none`), `converted_pdf_path` | `INDEX(course_id)`, 预留 V2 转换字段 |
| `exercises` | `id`, `course_id`, `lesson_id`, `title`, `type` (`single_choice`/`multiple_choice`/`programming`), `prompt_md`, `options_json`, `answer_json`, `explanation_md`, `max_score`, `grading_rule_version`, `sort_order`, `is_visible`、`purpose`（`practice` / `graded`） | `INDEX(course_id, lesson_id)` |
| `oj_problems` | `exercise_id` (PK/FK), `time_limit_ms`, `memory_limit_mb`, `allowed_languages` (`TEXT[]`), `samples_json`（独立题面样例）, `testcase_version`, `testcase_count`, `testcase_dir`, `judge_mode` (`standard`) | `PRIMARY KEY(exercise_id)` |
| `oj_problem_templates` | `id`, `exercise_id`, `language` (`c`/`cpp`/`python3`), `starter_code`, `prepend_code`, `append_code` | `UNIQUE(exercise_id, language)` |
| `oj_testcases` | `id`, `exercise_id`, `testcase_version`, `case_no`, `is_public` (default `false`), `note` (default `''`), `input_rel_path`, `input_size_bytes`, `output_rel_path`, `output_size_bytes`, `sha256`, `created_at` | `UNIQUE(exercise_id, testcase_version, case_no)`, `INDEX(exercise_id, testcase_version)` |
| `exercise_submissions` | `id`、`course_id`、`exercise_id`、`user_id`、`choice_result` 或 `language` / `source_code`、`current_run_id`、`is_trial`、`created_at` | 试答标记按提交时身份保存。已有历史无法可靠推断时列出待核对记录 |
| `submission_judge_runs` | `id`, `submission_id`, `testcase_version`, `grading_rule_version`, `trigger_type` (`submit`/`rejudge`), `triggered_by`, `rejudge_reason`, `status` (`Pending`/`Judging`/`AC`/`WA`/`TLE`/`MLE`/`RE`/`CE`/`OLE`/`SE`), `claim_attempt` (default `0`), `claimed_by`, `lease_expires_at`, `score`, `time_used_ms`, `memory_used_kb`, `compile_output`, `case_results_json`, `judge_node`, `created_at`, `finished_at` | `INDEX(submission_id, created_at DESC)`, `INDEX(status)`, 部分索引 `INDEX(lease_expires_at) WHERE status = 'Judging'`（用于过期租约高效找回） |
| `judge_jobs` | `id`, `run_id` (FK -> `submission_judge_runs.id`), `dispatch_status` (`pending`/`dispatched`/`done`/`dead`), `retry_count`, `next_retry_at`, `last_error`, `created_at`, `updated_at` | `UNIQUE(run_id)`, `INDEX(dispatch_status, next_retry_at)`（Outbox 补偿扫表索引） |
| `audit_logs` | `id`, `actor_id`, `action`, `target_type`, `target_id`, `meta_json`, `ip`, `created_at` | 记录权限变更、删课、测试点公开切换、重判等敏感操作 |

### 8.3 数据库迁移与兼容

**分批进度**　011–013 处理升级检查与旧数据，014 增加层级可见性，015 为成绩与预览共用的折算函数保留原始分子、分母。Batch 2 已替换整课发布与成员写入，Batch 3 和 4 已接入可见性与成绩接口。教学库已完成 015 迁移和双节点复测，详见[操作手册](./OPS_RUNBOOK.md)。

基线为 `010_rejudge.sql`。只追加迁移，保留既有迁移校验和。011 增加访问状态、显隐、用途、试答标记和审计表。012 补强逐点与快照一致性，合并待核对清单。`submission_scores_v14` 按提交折算，`exercise_grades_v14` 按课程、用户、题目及试答标记计算最高分和是否通过。两个视图不负责鉴权或汇总范围过滤。旧 `exercise_grades` 保留用于历史对账。单课时当前使用一个主附件，`lessons.is_visible` 控制整课时，`lessons.asset_visible` 同时约束 Markdown、Slide 正文和文件课件，不参与同课时习题的显隐或计分判断。学生与游客的文件读取须绑定具体课时，核对 `primary_asset_id`、上级显隐和试看授权。复用同一文件时，不能凭另一课时的授权放行已隐藏课时的旧链接。

| 旧数据 | 迁移规则 | 验收重点 |
| --- | --- | --- |
| `draft` / `published` | 旧草稿保持入口关闭，迁移时设为私有、仅手动添加，保留原始值供教师核对。原已发布课程保留展示范围并开放入口 | 旧草稿不能出现在广场，不能凭历史邀请码提前加入。仅原已发布课程套用下方招生映射 |
| `archived` / `deleted_at` | 归档优先级低于软删除。旧归档缺少归档前入口记录，单列供教师确认，不能直接开放 | 新归档保留入口状态，停止招生并废止旧码。恢复后仅手动添加，不复活邀请码 |
| `visibility` 与 `join_code` | 原已发布课程有有效码映射 `invite`，无码公开课映射 `self`，无码私有课映射 `manual` | 私有课禁止自助，切换展示不扩大招生权限 |
| 已有课时与题目 | 迁移原 `is_published`，保留原试看。旧章节和已挂载附件设为可见以维持原先父级语义。新内容默认隐藏 | 对比迁移前后每类角色可读资源集合，含未分章及复用附件 |
| 既有成绩 | 原可见或已有提交的旧题保留计分属性，已有提交的隐藏题单独核对。无提交的旧隐藏题及旧草稿课题目按练习处理。旧试答身份不明时 `is_trial` 置空并列入报告，待核实前不进入新聚合。其余记录按操作手册分类。新题默认练习 | 对账用户最高分、个人总分、满分和 CSV，不能用当前角色批量重写历史 |

采用先扩展、后回填校验、再切换读写的顺序。兼容期拒绝旧客户端的整课发布写入，双节点均切换后才启用新能力。首版在短维护窗口内隔离旧节点读写并核对双节点后再开放，不能只封旧写入。清理旧字段另行评审。

---

## 9. 核心 API 契约与前后端协作

所有接口统一前缀 `/api/v1`，JSON 返回统一封装 `{ "code": 0, "message": "ok", "data": ... }`。

| 模块 | 代表接口 | 权限要求 |
| :--- | :--- | :--- |
| **系统与健康** | `GET /healthz`（查 DB+Redis 连通性供 Keepalived）、`GET /admin/cluster/status`（查判题节点心跳与队列积压） | 公开 / `admin` |
| **认证与用户** | `POST /auth/register`, `POST /auth/login`, `POST /auth/refresh`, `POST /auth/logout`, `GET /me` | 公开 / 登录态 |
| **课程与成员** | `GET/POST /courses`、`GET/PATCH /courses/:cid`、`POST /courses/:cid/join`、`POST /courses/join-by-code`、`GET/PUT /courses/:cid/members`、`DELETE /courses/:cid/members/:member` | 依第 7.2 节。成员新增与改角色必须分权，助教路径只插入不覆盖 |
| **章节与课件** | `POST/PUT` 章节及课时、`POST /courses/:cid/assets`、`GET /lessons/:lid/asset` | 学生及游客只走按课时绑定的路由。校验当前附件与层级，裸 `/assets/:aid/content` 限授权教职，否则 403。直出和 Nginx 转发共用校验，拒绝时不返回内部转发头 |
| **习题与测试点** | `GET /courses/:cid/exercises`, `POST /courses/:cid/exercises`, `PUT /exercises/:eid`, `PUT /exercises/:eid/templates`, `POST /exercises/:eid/testcases`（ZIP 导入新版本，默认隐藏无备注）, `GET /exercises/:eid/testcases`, `PATCH /testcases/:tid`（设置 `is_public` / `note`）, `GET /testcases/:tid/preview`（限量按字符截断）, `GET /testcases/:tid/download?part=in\|out`（`X-Accel-Redirect` + `no-store`） | 课程成员（仅公开点可读）/ 教师助教 |
| **答题、判题与重判** | `POST /exercises/:eid/submissions`, `GET /submissions/:sid`, `GET /submissions/:sid/runs`（查历次判题与重判追溯）, `GET /submissions/stream?id=:sid`（SSE）, `GET /courses/:cid/submissions`, `POST /submissions/:sid/rejudge`, `POST /exercises/:eid/rejudge`（整题重判 + 成绩重算）, `GET /courses/:cid/gradebook` | 本人 / 教师助教 |
| **成绩汇总与导出** | `GET /courses/:cid/gradebook/matrix`、`GET /courses/:cid/gradebook/matrix?scope=mine`、`GET /courses/:cid/gradebook.csv` | 学生限本人。全班统计与导出限本课教师、助教和平台管理员。 |

### 9.1 Batch 2–4 课程、内容与成绩接口

- 列表和详情返回 `visibility`、`enrollment_mode`、`learning_open`、`archived_at`、`revision` 和本课角色。客户端结合平台角色显示操作，服务端逐次鉴权。邀请码明文仅在本课教职或管理员的详情及相应设置响应中返回，不写入审计。过渡期保留 `status` 供旧页面识别。
- 创建课程默认 `private/manual` 且学习入口关闭。修改设置时 `PATCH /courses/:cid` 提交名称、简介、展示、加入方式和版本，可选 `rotate_code`。私有与自助组合返回 400，退出凭码方式即清空旧码。课程设置不能夹带入口或角色变更。
- `PATCH /courses/:cid/learning-access` 接收 `learning_open` 和 `revision`。`POST /courses/:cid/archive`、`POST /courses/:cid/restore` 分别归档、解除归档，均须提交版本号。设置、入口、归档或恢复版本冲突返回 409，成功后递增版本并写入审计。恢复需有在用教师，恢复后加入方式为手动，旧码失效。旧 `POST /courses/:cid/publish` 停用，已登录请求返回 410，禁止沿用批量更新语义。
- `POST /courses/:cid/students` 用于按用户名或邮箱添加学生，传入角色字段须拒绝，只接收 `login`。新增返回 201，已有成员返回 200 和 `added=false`，角色不变。助教可读名单，不能用 PUT 或 DELETE 调整角色或移除成员。归档后不得写入。
- **Batch 3** 的 014 迁移定义 `lesson_access_v14` 与 `exercise_access_v14`。课时和习题返回本级 `is_visible` 和合并上级开关的 `effective_visible`。课件用 `asset_visible`，试看按章节或课时的 `is_free_preview` 判断。新建内容默认隐藏。教学团队可在未开课或隐藏时试答，归档或删除后禁止试答。
- 修改章节用 `PUT /courses/:cid/chapters/:chapter`。课时和选择题用各自编辑接口。变更现有层级、显隐和试看带 `course_revision`，同时保留对象原有版本检查。编程题显隐用 `PATCH /exercises/:eid/visibility`，传 `course_revision` 和 `is_visible`。结构版本过期返回 409。事务内写入 `content.visibility`，按题号记录受影响范围的前后快照，审计异常时回滚。
- 文件用 `GET /lessons/:lid/asset?asset_id=:aid`，服务端按课时反查文件，客户端附带预期附件 ID 防止旧链接返回替换后的文件。旧资产裸链接只允许本课教职或平台管理员。正文与附件使用同一显隐开关。
- `GET /courses/:cid/my-submissions?before=:sid` 仅列本人记录，按提交编号倒序，每页 20 条。隐藏题或关闭入口后题名为空。编程源码按需从本人判题记录接口获取。受限字段参见第 6.3.2 节。
### 9.2 Batch 4 计分与审计

- 迁移 `015_score_preview.sql` 保持 001–014 校验和不变。`submission_scores_v14` 增加原始 `earned`、`possible`。当前分和拟议分都以 `eduoj_score_cents` 逐次折算，再取最高。保留旧视图用于迁移对账，应用查询使用 `exercise_grades_v14`。
- 明细 `GET /courses/:cid/gradebook`、矩阵和 CSV 使用同一查询。教职的 `scope=mine` 仅展示本人试答，学生只看本人正式成绩。计分按当前在籍学生名单，排除管理员、试答和未确认身份的提交。暂时关闭入口时学生收到代称，汇总不变。隐藏题从成绩列移出，教职在课程详情和计分方案中仍能查看其状态。
- 可见题列提供 `purpose`、`effective_visible` 和 `included`。可见练习另标 `excluded_reason=practice`，保留分数、单题通过率和 CSV 列。总分、课程满分与平均分仅含计分作业。无计分作业时省略平均分，CSV 平均分留空。总分以整数百分之一分累加，通过率使用有效判定。
- `POST /exercises/:eid/grading/preview` 和 `PATCH /exercises/:eid/grading` 接收 `purpose`、`max_score`（1–100000 整数）、`revision`（题目版本）、`course_revision`。服务器在课程锁内核对现有用途和角色。仅本课教师和管理员可以改变用途或计分题满分。助教仅能将练习维持为练习并调整满分。已提交题目的满分修改统一经过预览，普通选择题编辑接口不能绕过。
- 预览返回 `impact` 和 `preview_token`。人数按本题有有效正式成绩的在籍学生去重，包括有效零分。示例最多三份，展示单题最高分前后值。另列前后计入状态与课程满分。确认时附带原令牌及 `reason`（最多 500 字），有提交时两项必填。令牌绑定操作者、课程、题目、版本、提交数、所有受影响学生的折算结果及方案。新增提交或影响变化返回 409，需重新预览。
- 确认时先锁课程，再按判题记录 ID 顺序锁定本题仍为 Pending 或 Judging 的判题行。首次判题完成时可能只写判题记录，不再修改提交上的指针。等写回提交后，用下一条 SQL 的新快照重新计算影响，旧预览失效时返回 409。用途与满分、题目版本、课程版本及 `exercise.grading` 审计同事务写入。审计含调整前后、示例、操作者、时间和原因。失败全部回滚，不触发重判。

---

### 9.3 Batch 5 工作台与学生视图

- 本课教师、助教和平台管理员在课程内容页选择「查看学生视图」。`GET /courses/:cid?view=student` 在同一查询中检查实际权限，再按在籍学生身份筛选内容。学生、访客和其他课程的教职请求此视图返回 404。不会临时选课、调整角色或切换账号。
- 预览展示当前学习入口允许的章节、课件和题面。未开放时仅有课程信息，归档按归档前的入口状态决定能否复习。预览不加载测试点、个人记录、提交工具或教职管理入口。退出预览会重新读取当前账号权限。
- 授课工作台显示课程角色、招生方式、具体隐藏原因和可试看状态。审阅列表按提交时的 `is_trial` 标注试答，未知身份显示待核对。审阅分数对应有效判题当时的满分，成绩簿按当前规则折算。
- 全班成绩刷新时同步读取课程和计分方案。测试点维护、重判、成员变更和课时编辑在归档后不可操作。教师与管理员保留解除归档及软删除权限。

## 10. 内存与资源预算评估

结合探测到的真实可用内存，确保三台虚拟机在满载演示场景下仍有充足安全余量：

### 10.1 `vm1`（2C / 3.8 GiB，开机后剩余 ~2.6 GiB）
| 组件 | 预估常驻内存 | 调优参数 |
| :--- | :---: | :--- |
| LVS (`ip_vs` 内核模块) + `keepalived` | ~15 MiB | 几乎零开销 |
| `postgresql` 14 | ~200–300 MiB | `shared_buffers=256MB`, `work_mem=4MB`, `max_connections=80` |
| `redis-server` | ~80–150 MiB | `maxmemory 256mb`, `maxmemory-policy noeviction`（保护队列消息不丢失；缓存键单独设 TTL） |
| `nfs-kernel-server` | ~30 MiB | 线程数 `RPCNFSDCOUNT=4` |
| `ansible`（按需运行，非常驻） | 0 MiB（运行时 ~100 MiB） | 仅发布时触发 |
| **业务合计占用** | **~330–500 MiB** | **剩余 ~2.1 GiB 余量**（建议后续也可将 `vm1` 切到 `multi-user.target` 再额外释放 ~600 MiB） |

### 10.2 `vm2` & `vm3`（单机 1C / 1.9 GiB，开机后剩余 ~1.4 GiB）
| 组件 | 预估常驻内存 | 调优与约束 |
| :--- | :---: | :--- |
| `nginx` | ~15–25 MiB | `worker_processes 1; worker_connections 1024;` |
| `eduoj-api`（Go） | ~30–60 MiB | `GOMEMLIMIT=256MiB`, DB 连接池 `MaxOpenConns=20` |
| `eduoj-worker`（Go） | ~20–40 MiB | `concurrency=1` |
| `go-judge`（含单次判题峰值） | 常驻 ~25 MiB / 峰值 ~256–512 MiB | 编译/运行严格走 cgroup 内存上限（默认题限 256 MB，编译 512 MB） |
| **常驻合计 / 峰值合计** | **~100 MiB / ~650 MiB** | **即使峰值仍留有 ~750 MiB 操作系统缓存余量，杜绝 OOM** |

---

## 11. 仓库目录结构与分阶段实施路线图

### 11.1 Monorepo 项目目录规划
```text
EduOJ/
├── docs/
│   ├── PRD.md                    # 产品需求文档
│   ├── TECHNICAL_DESIGN.md       # 本文档（技术架构与工程实施方案）
│   └── OPS_RUNBOOK.md            # 后续产出：运维手册、故障切换与验收演练记录
├── backend/                      # Go 后端（单仓双二进制）
│   ├── cmd/
│   │   ├── api/main.go           # eduoj-api 入口
│   │   └── worker/main.go        # eduoj-worker 入口
│   ├── internal/
│   │   ├── config/               # 配置加载
│   │   ├── auth/                 # JWT / 密码哈希 / 双层 RBAC 中间件
│   │   ├── course/               # 课程、成员、章节、课件、X-Accel-Redirect
│   │   ├── exercise/             # 单选、多选、编程题、模板、测试点管理
│   │   ├── judge/                # Redis 队列、go-judge 客户端、本地缓存、Pub/Sub
│   │   └── storage/              # PostgreSQL / Redis / NFS 文件抽象
│   └── migrations/               # SQL 版本化迁移脚本（golang-migrate）
├── frontend/                     # React + TS + Vite + Tailwind + shadcn/ui
│   └── src/
│       ├── components/           # 通用 UI、Markdown/Docx/Reveal/PDF 渲染器、CodeMirror
│       ├── pages/                # 课程广场、课程学习工作台、OJ 刷题页、教师管理台、Admin 面板
│       └── stores/               # 认证态、代码草稿缓存
└── infra/
    └── ansible/                  # 完整 Ansible Playbooks & Roles（见 4.4 节）
# 注：MVP 稳定后在 deploy/ 下补充面向单机试用与开源发布的 docker-compose.yml
```

### 11.2 分阶段实施路线图（先通运维骨架，再叠业务功能）

| 阶段 | 里程碑目标 | 核心验收标准 |
| :--- | :--- | :--- |
| **M0：方案评审与骨架搭建** | 完成 PRD 与技术方案 Review，初始化 Git 仓库与前后端/Ansible 目录骨架 | 文档定稿，本地与 `vm1` 构建链路打通 |
| **M1：运维基础设施全自动化（核心考核项）** | 编写并运行 Ansible `site.yml`：完成 APT 源、UFW、PG、Redis、NFS、LVS-DR + Keepalived、`vm2/vm3` Nginx + ARP 抑制部署 | 1）**基线**：Windows 宿主机持续新建 TCP 连接访问 VIP `192.168.3.210`，确认 `vm2` 与 `vm3` 均正常响应；2）**突发故障与摘除**：停掉 `vm2` Nginx，记录故障时刻、Keepalived 日志/IPVS 摘除生效时刻、时间差（**目标 ≤ 5 秒**）以及检测窗口内探测总请求数与失败数；3）**摘除后与恢复**：`vm2` 停服期间全部新连接由 `vm3` 成功响应，恢复 `vm2` 后重新加入调度并再次观察到 `vm2` 响应；4）二次运行 `site.yml` 满足幂等性 |
| **M2a：首个教学垂直切片（Walking Skeleton）** | 优先打通最小端到端业务闭环：**1 节 Markdown 课 + 1 道 Python3 编程题**（含基础认证、Outbox + 固定领取租约与 Fencing 回写、`go-judge` 判题与结果展示） | 1）教师开放入口且题目可见后，学生提交代码由空闲 Worker 判题，两台 Web 节点（`vm2`/`vm3`）均能查到同一条结果，教师看到成绩；2）**Outbox 补偿验收**：提交落库后中断投递，恢复后自动续判，重复投递只形成一次有效成绩；3）**租约接管与 Fencing 验收**：`vm2` 领取正确提交后写回前暂停，截止前重复投递不二次领取，截止后 `vm3` 接管同一 `run_id` 并写回 `AC`；恢复 `vm2` 尝试写回旧结果被拒绝，DB 与成绩簿仅保留 `vm3` 结果（单测配可控时钟推进） |
| **M2b：完整双层 RBAC 与多格式课件** | 补全全部全局/课程角色权限矩阵、课程成员管理、Word（`.docx`）与 Slide（Reveal.js / PDF / PPTX）上传与 `X-Accel-Redirect` 鉴权预览 | 三类全局角色 + 四类课程角色越权测试全部通过；三种课件格式流畅渲染且非试看直链返回 403 |
| **M3：完整习题、多语言 OJ 与测试点公开/重判闭环** | 补全单选/多选、C/C++ 编译运行、Starter Code 模板、测试点公开/备注与限量预览下载、版本化重判留痕 | 1）**大文件测试点验收**：导入 20 MB 测试点初始隐藏无备注；公开后题面样例不变，学生预览仅得前 4,000 字符且完整下载与原件一致；改回隐藏后原预览/下载链接被 403 拒绝；隐藏带备注点正确展示提示但隐藏原文；2）并发提交 10 份代码协同消费无丢单，准确拦截 AC/WA/TLE/MLE/CE/RE/Fork Bomb |
| **M4：成绩簿重算、滚动发布与验收演练** | 按权限表 R1–R14 改造课程入口、加入方式、显隐与审计，完成成绩簿（含整题重判后按新有效成绩重算最高分与 CSV 导出）、Admin 运维看板、Ansible `deploy.yml` 零停机滚动发布、4.4 节 Ansible 泛化收口与 `OPS_RUNBOOK.md` | 1）**重判重算验收**：某生原 `80/90` 重判为 `100/70` 后成绩簿准确显示 `100` 且可追溯历次 `run`；2）完整演示“Ansible 滚动发布 + LVS 故障摘除 + 并发判题压力测试”；3）Ansible 清单泛化自检（无固定 3 节点/单一网卡/单一 `jammy` 硬限制，示例模板与本地配置可分离） |

---

## 12. 关键架构权衡与 Review 检查清单

本节专门列出关键设计取舍，便于人工评审与 GPT Review 重点挑刺：

1. **Redis 同时承担 Cache + 判题队列（Stream/Asynq）+ Pub/Sub 是否合理？**
   - **取舍**：在 2C4G `vm1` 上避免引入 RabbitMQ/Kafka 节省 ~500 MB 内存；为此需将 Redis `maxmemory-policy` 设为 `noeviction`（或拆分为 2 个轻量实例 / 严格控制缓存键总量与 TTL），并开启 `appendonly yes`（`appendfsync everysec`），防止队列任务被 LRU 驱逐。*Review 关注点：若队列与缓存混用同一 Redis 实例，是否需要严格划分 Key 前缀与内存配额，或在 `vm1` 起两个极轻量 Redis 实例（如 `:6379` 专做缓存、`volatile-lru`，`:6380` 专做队列与 Pub/Sub、`noeviction` + AOF）？*（注：双实例仅多占 ~15 MB 内存，隔离度显著提升，非常值得在 Review 中评估！）
2. **NFS 共享存储 vs 对象存储（MinIO）**
   - **取舍**：NFSv4 几乎零内存开销，且能让 `vm2/vm3` 的 Nginx 直接 `X-Accel-Redirect` 本地挂载目录提供文件下载；对于判题测试点，采用“NFS 做权威源 + 节点本地磁盘缓存（按版本号校验）”消除网络 I/O 抖动。*Review 关注点：需在挂载参数中合理配置 `soft,timeo=30,retrans=3` 或 `hard,intr` 及目录权限，防止 `vm1` NFS 瞬断导致应用进程 D 状态卡死。*
3. **LVS-DR 单 Director 单点说明**
   - **取舍**：受限于三台 VM 资源分配，`vm1` 同时承担 LVS Director 与数据层，生产中 Director 与 DB 会做双机热备；本项目通过引入 **Keepalived** 在架构层面保留双活/主备演进能力，并重点演示 **Director → Real Server 层的自动故障摘除与恢复**。
4. **纯前端课件渲染边界**
   - **取舍**：零服务端转换使 `vm1` 内存极具余量；`.docx`/`.pptx` 若遇极复杂排版会有轻微样式偏差，通过「推荐 PDF 幻灯片 + 原文件下载 + 数据库预留 V2 服务端转 PDF 字段」实现优雅降级与演进。
5. **代码模板（Starter Code）的安全性与教学灵活性**
   - 预留 `prepend_code` / `append_code` 满足后续函数式题目扩展；需注意当启用拼接代码时，编译报错行号应做偏移修正提示，否则学生会看到不准确的行号。
6. **PostgreSQL 与业务部署细节**
   - Go 构建方式：由于当前 Windows 开发机未安装 Go（后续可安装），或在 `vm1`/CI 环境执行 `GOOS=linux GOARCH=amd64 go build` 生成静态链接二进制，再由 Ansible `deploy.yml` 分发到 `vm2/vm3`。

## 全局操作审计查询

迁移 017 使用新表记录无课程归属的账号事件和新增的教学事件，用视图合并课程审计、密码重置、课件、测试点显隐及重判来源。详见[运维手册](OPS_RUNBOOK.md#全局操作审计017)。原表及旧迁移校验和保持不变。

`GET /api/v1/admin/audit` 只允许已完成改密的平台管理员访问。查询参数包括 `q`、`group`（auth、account、course、teaching、assessment）、`result`（success、failure）、`from`、`to`（YYYY-MM-DD）、`page`、`page_size`（默认 20，上限 50）及 `as_of`（RFC3339）。返回 `items`、`page`、`page_size`、`total`、`started_at` 和 `as_of`。

同条查询汇总页数和列表。按事件时间降序、来源、来源内 ID 降序排列。跨页复用首屏的时间上界以隔离后续新事件，不承诺跨请求的数据库事务快照。记录按来源和来源内 ID 唯一标识。各来源只选定必要字段，成员角色值和历史动作按白名单映射。
