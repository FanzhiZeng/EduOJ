# EduOJ M1 实验操作手册

### 拓扑与部署范围

Windows 通过 VMnet1（Host-only，宿主机地址为 192.168.3.209/29）新建 TCP 连接到 VIP `192.168.3.210:80`。三台虚拟机的 ens37 使用实验网段 192.168.3.208/29，桥接网卡 ens33 通过 DHCP 获取外网地址和默认路由。vm1（.211）运行 Keepalived、IPVS、PostgreSQL 14、Redis 与 NFSv4；vm2（.212）和 vm3（.213）分别运行系统级 Nginx 与 API，通过本机回环上的 VIP 接收 DR 请求。ARP 抑制先于 VIP 配置生效。API 使用应用账号执行 PostgreSQL 和 Redis 的认证探测，只有两者可用才返回 200。课程数据和测试点通过限定客户端 IP 的 NFSv4 导出，Nginx 对相应目录使用 internal location。

本次部署的 Ubuntu Jammy 镜像为华为云 HTTPS。镜像地址由 inventory 中的 eduoj_ubuntu_mirror 指定，common 角色在三台机器上备份并更新 /etc/apt/sources.list 中匹配的 Ubuntu 条目。

### 在 vm1 准备

三台虚拟机均开机，从 Windows 运行 `ssh vm1`，在 vm1 执行：

```bash
cd ~/project/EduOJ/infra/ansible
bash prepare-m1.sh
```

此命令从当前仓库构建 Linux API 和前端，使用 vm1 的用户级工具链。首次运行在 `~/.config/eduoj/m1/` 创建各自独立的随机 PG/Redis 密码，凭据文件经 Ansible Vault 加密，解密密钥由 luo 本机保管。再次运行复用原凭据。保管此目录时使用与数据备份相同的访问控制；代码仓库仅存变量名。

### 部署、服务检查、幂等检查

```bash
bash m1.sh apply
bash m1.sh verify
bash m1.sh repeat
```

每次由 Ansible 在本机终端提示 BECOME password，输入三机共同的 sudo 密码。部署先更新软件源和 UFW，再配置共享服务，最后将已通过健康检查的两个节点加入 LVS。首次广告 VIP 前会从 vm1 进行重复地址检测。停用旧的 vm1 系统 Nginx 和 luo 的 `oj-lab-web` 单元会影响原先的 80/8088 演示入口。应用节点的 SSH 仍使用原有公钥信任。M2a 才引入判题执行、Worker 与队列业务。

结果保存在 vm1 的 `~/.local/state/eduoj/m1/{apply,verify,repeat}.log`。verify 核对内核 IPVS 表、NFS 挂载、应用进程访问共享目录的权限、节点响应及受保护文件地址。repeat 重新执行相同 site.yml，逐台检查 `changed=0`。

首次 apply 成功后，也可以在 Windows PowerShell 的项目根目录执行 `python infra/ansible/probe_vip.py --accept`。这条命令从宿主机先验证分流，再用一次交互式 sudo 认证完成第二次部署、服务检查和故障演练。幂等判据取 site.yml 的第一个 PLAY RECAP。单项排查仍可使用上面的 verify、repeat 命令。

### 从 Windows 验证 VIP 并演练故障

```powershell
cd D:\project\EduOJ
python infra/ansible/probe_vip.py --baseline-only
python infra/ansible/probe_vip.py
```

第二条命令先测 12 个全新连接，再连续采样。它通过 SSH 调用 vm1 的 Ansible 演练剧本，届时在终端输入 sudo 密码。停止 vm2 Nginx 后，vm1 的独立观察进程同步采样 vm2 端口和 IPVS 成员；演练在 always 块恢复 Nginx。Windows 客户端以自己的采样核对摘除窗口、vm3 单独服务和恢复后的双节点响应。检测时间使用“最后一次探测健康”到“观察到内核摘除”的保守上界，目标 ≤ 5 秒。TCP RST 停服的结果仅代表本次故障类型。检测窗口报告发起请求数和失败数；摘除后的统计排除时钟不确定的边界样本。

Windows 原始记录在 `.artifacts/m1/vip-*.json`；vm1 的 `~/.local/state/eduoj/m1/drill.json` 保存同次采样时间，可与 `journalctl -u keepalived` 和 `sudo ipvsadm -Ln --stats` 核对。若本地终端或网络中断，先在 vm2 确认 `sudo systemctl start nginx`，再复测基线。比较 RR/WRR 时可在 inventory 中用 `eduoj_scheduler` 和节点级 `eduoj_weight` 指定实验参数，重新部署后让 Windows 发起独立连接统计。

### M2a 教学平台

在已经部署 M1 的 vm1 上执行以下命令，构建 Go API、Worker 与 React 网页，然后部署 HTTPS 与 Python 评测。执行前确认三台机器均由操作者启动。

```bash
cd ~/project/EduOJ
bash infra/ansible/m2a.sh web
```

Windows 的教学入口是 `https://192.168.3.210/`，集群状态页是 `https://192.168.3.210/status`。浏览器所在的 Windows 用户需信任 vm1 的 `~/.config/eduoj/m2a/pki/ca.crt` 公共证书。导入前可在 vm1 运行 `openssl x509 -in ~/.config/eduoj/m2a/pki/ca.crt -noout -fingerprint -sha256` 核对指纹。CA 私钥与教师初始密码保存在 vm1 操作者的私有目录。

首次部署会创建教师 `eduoj_teacher` 与两门示例草稿课。教师初始密码可在自己的终端运行 `ssh vm1 'cat ~/.config/eduoj/m2a/teacher.password'` 查看。教师可公开课程内容，在《EduOJ 使用教学》中新增或编辑 Markdown 课时，同一课时的并发编辑按版本校验。学生可自行注册、加入《Python 语言入门》并提交「两数之和」；教师可查看该题每位学生的最高有效得分。重复初始化保留课程、修改、提交和成绩。

隔离验证使用临时 PostgreSQL 和 Redis 实例。以下命令通过 SSH 转发到真实沙箱，测试原子提交、断投补偿、跨机租约接管与迟到回写，以及课程权限和成绩。测试直接调整隔离实例中的到期时间。

```bash
cd ~/project/EduOJ
bash infra/ansible/test-m2a.sh both
```

Windows 浏览器复测使用已安装的 Chrome 和 Python Playwright。用专用演示学生执行以下命令。首次使用新账号加 `--register-student`；脚本通过交互提示读取账号密码，在示例课中提交真实代码并检查教师成绩。请求 vm2/vm3 时仍按 VIP 验证证书。

```powershell
python infra/ansible/verify-m2a-web.py --url https://192.168.3.210 --student eduoj_student --backend-ip 192.168.3.212 --backend-ip 192.168.3.213
```

### 部署管理员与密码交付

完整 Web 部署入口为 vm1 项目目录下的 `bash infra/ansible/m2a.sh web`。剧本成功退出后，控制机自动创建独立的全局管理员 `eduoj_admin`。初始密码由 32 字节密码学随机数生成，数据库仅保存 bcrypt 哈希。普通注册接口保留该用户名与系统邮箱，部署程序遇到同名普通账号时会中止并提示处理。

初始密码在部署者自己的交互终端显示。保存后按回车确认领取，控制机会清理仅供本次交付的临时文件。若部署在无终端的环境运行，或领取过程意外中断，在同一控制机的交互终端运行 `bash infra/ansible/show-admin.sh` 继续。重复部署会保留当前密码。凭据领取后请用浏览器访问教学平台，登录并选择「管理员后台 → 修改管理员密码」。改密需输入当前密码，新密码为 12–72 字节；所有旧会话失效，请用新密码重新登录。

### M2b 课程成员与课件

管理员在「管理员后台」创建课程草稿并按现有用户名或邮箱指派首位教师。教师在「成员与设置」添加学生、任命助教或调整教师，服务端会保留至少一名在用教师。私有课可由教师手动添加成员，或开启邀请码让学生在课程首页输入；旋转邀请码后原码立即失效。归档后学生停止访问，课程删除采用软删除以保留原有记录。

教师、助教可以创建章节，设置课时排序、发布与免费试看。助教在「课程设置」可修改本课名称、简介、可见性和邀请码，无成员管理权限。只有本课教师和平台管理员能公开整门课程的内容、归档或删除课程。「公开课程内容」会同时公开全部课时和习题草稿，保留原来的公开或私有设置，操作前请先核对草稿。新增课时支持 Markdown、Markdown 幻灯片、Word DOCX、PDF 或 PowerPoint PPTX。文件上限 30 MiB，上传、关联课时和每次获取原件均验证课程归属与权限。公开课程的试看片段可匿名阅读；撤销试看或移除成员后，新的文件请求立即按新权限处理。

集群配置使用 EDUOJ_STORAGE_DIR=/mnt/eduoj 与 EDUOJ_FILE_SERVE_MODE=x-accel，授权通过后由 Nginx 从 internal 目录下发原件。单机可以把存储根设为可写本地目录，并设 EDUOJ_FILE_SERVE_MODE=direct，由 Go 处理鉴权后的内容与 Range 请求。Word/PPTX 在浏览器隔离框架内解析，复杂版式建议另附 PDF。

隔离回归入口仍为 bash infra/ansible/test-m2a.sh both，覆盖课程角色、私有邀请码、最后教师保护、匿名试看与撤权、跨课程文件引用、两种文件分发方式及沙箱接管。Windows 的真实浏览器验收脚本为 infra/ansible/verify-m2b-web.py，需要 Chrome、Python Playwright、python-docx 和 python-pptx；使用教师与演示学生验证，不读取管理员凭据。

## 多语言判题与模板

完整部署入口为 vm1 上的 `bash infra/ansible/m2a.sh web`。编译器剧本使用 inventory 的 app_nodes 分组安装 GCC、G++ 和 C 开发头文件。部署会在各节点的 go-judge 容器中检查两个编译器。编译与运行均使用节点本地沙箱。C17 和 C++17 每次领取任务时编译一次，各测试点复用同一产物；Worker 完成后清理，沙箱另设 24 小时缓存过期。Python 3 先检查语法，再逐点执行。编译阶段的 CPU 限额为 10 秒，墙钟限额为 15 秒，内存为 512 MiB；运行阶段使用题目限额。

教师或助教在编程题内展开「设置语言与起始代码」即可修改语言白名单和公开模板。代码编辑器按账号、题目和语言保存草稿；模板更新后，已有草稿可以手动重置。提交保存实际源码、语言和提交时的模板版本，旧客户端的 Python 提交仍可使用。

隔离验收在 vm1 仓库执行 `bash infra/ansible/test-m2a.sh both`。真实 Chrome 验收从 Windows 执行 `python infra/ansible/verify-m3-languages-web.py --url https://192.168.3.210`，在终端输入演示教师密码；脚本会在「两数之和」产生 C、C++ 两条练习提交。

## M3 提交审阅与重判

在课程内打开「提交审阅」，按题目、学生姓名或用户名、最新状态和语言筛选。点击提交编号可查看源码、编译日志和每次判题的结果。教师、助教和全局管理员可操作，归档课程只读。

单条重判在提交详情中发起。选择一道编程题并点击「筛选」后可展开整题重判。**整题操作包括该题所有提交**，即便列表只显示部分学生、状态或语言。建议填写原因，确认后系统按最新测试集、时空限制和评分规则排队。系统复用原提交的语言与源码。任一目标还在排队或判题时，整批返回 409，等待结束再试。

「最新状态」显示最近发起的判题，「有效分」保留已完成的有效分。新判题完成后按提交逐条切换，成绩簿动态取最高分。系统错误 SE 留在历史记录中，不替换原成绩。编译失败 CE 属于有效的 0 分。学生可查询本人记录，重判原因和操作者仅对教职人员与管理员可见。

学生提交后，前端通过带认证头的 SSE 获取进度，收到终态后再请求逐点详情。Redis 通知只用于提醒，服务端从 PostgreSQL 读状态，每 4 秒复核会话与权限并补查。单次连接最长 60 秒，连接中断或超时会转为轮询。排查时在浏览器网络面板检查 `/api/v1/submissions/stream?id=...` 的响应类型为 `text/event-stream`，以及后续详情请求。快速任务可能直接返回终态。

在 vm1 的仓库运行 `bash infra/ansible/test-m2a.sh both`，检查 `TestRejudgeAndStream`、`TestM3LanguagesTemplatesAndCEFencing` 与 `TestTakeoverAcrossSandboxes`。整题重判只在隔离数据库中验收，避免改变已有教学记录。

在 Windows 运行 `python infra/ansible/verify-m3-rejudge-web.py --url https://192.168.3.210`，输入演示教师密码。脚本只对当次新建的 Python 练习提交执行单条重判，验证 SSE 响应、原始记录与新有效成绩。

## M4 成绩簿与教务导出

在课程的「成绩簿」里，学生可看本人的各题最高有效分和总分。教师、助教和全局管理员默认看全班，可切换到「查看我的成绩」核对自己的练习。全班表格支持按姓名或用户名查找学生，查找不改变平均分、通过率和导出范围。窄屏下可横向滚动，首列保留姓名和用户名。

- 统计以当前课程角色为学生的名单为准，含暂无成绩的学生。课程教职人员的练习不参与班级统计。只统计已发布课时内的已发布习题。归档课程的教职人员仍可查看和导出。
- 每题取各次提交当前有效成绩的最高值，保留原有计分规则。未产生有效成绩的单元格在页面显示「—」，导出时留空，汇总按 0 计算。实际得 0 分会写入数字 0。班级平均分为全班总分之和除以学生人数。每题通过率为达到当前满分的人数除以全班学生人数。两项统计均四舍五入到两位小数。若教师修改过满分，旧成绩仍保留原得分。
- 「导出全班 CSV」会重新读取数据库，以点击导出时的成绩为准。文件使用 UTF-8 BOM 和 CRLF，标题带题号以区分重名题。汇总行列出通过率和班级平均分。若恰逢重判完成，点击「刷新成绩」核对最新结果。

接口保留 `GET /api/v1/courses/{id}/gradebook` 原有明细格式。新页面读取 `GET /api/v1/courses/{id}/gradebook/matrix`，教职人员可附加 `?scope=mine`。全班文件使用 `GET /api/v1/courses/{id}/gradebook.csv`，每次校验当前权限。

vm1 运行 `bash infra/ansible/test-m2a.sh both`。Windows 运行 `python infra/ansible/verify-m4-grades-web.py --url https://192.168.3.210`，使用「EduOJ 使用教学」现有演示教师和已选课学生核验两种视图与导出。该脚本不提交答案，下载的临时 CSV 在读取后删除。
