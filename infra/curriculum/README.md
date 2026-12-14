# 示范课第三版

适用于已经完成权限迁移、保留初版内容的 EduOJ 教学集群。两门课需由 eduoj_teacher 创建，已开放学习和自主加入。本工具只更新指定的示范课，常规部署无需执行。新建课程不会被自动公开。

| 课程 | 章节 | 课时 | 原计分题 | 新增练习 |
| --- | ---: | ---: | ---: | ---: |
| EduOJ 使用教学 | 4 | 13 | 2 道选择题，20 分 | 7 道选择题 |
| Python 语言入门 | 4 | 11 | 两数之和，100 分 | 5 道选择题、5 道编程题 |

## 维护教材

- 在 [guide.md](guide.md) 和 [python.md](python.md) 中用一级标题写课程名，接一段简介。二级标题对应章，三级标题对应课时。在三级标题与正文之间空一行。
- [exercises.py](exercises.py) 使用课时标题关联习题。选择题答案从 0 编号。每道 Python 题的第一组输入输出用于题面，后六组作为隐藏测试点。题库文件含示范答案与测试数据，只用于教学练习，请勿直接用作保密考试题。
- 原有 Word、PDF 和 PowerPoint 课件沿用原记录。Markdown 幻灯片仍为两页。两门课的原计分题和历史作答保持原 ID。
- 从仓库根目录运行 `python3 -B infra/curriculum/test_content.py`，校验选择题配置和 35 组参考输出。新增题目时同步维护参考解。
- 后续教材升级请增加新的版本。已写入第三版标识的数据库会跳过本次更新，避免覆盖教师后续的编辑。

## 演练与发布

1. 在 vm1 使用现有 Ansible Vault 注入 libpq 连接环境。限制备份目录权限为 0700，设置 `umask 077`，执行 `pg_dump -Fc -f pre.dump` 并用 `pg_restore -l pre.dump` 检查目录。保留原有 NFS 课件和测试文件。数据库备份不包含这些文件。
2. 在独立 PostgreSQL 14 实例创建名为 `curriculum_rehearsal` 的空库，只允许私有 Unix 套接字连接。将 PGHOST、PGUSER、PGDATABASE 指向副本，执行 `pg_restore -e --no-owner --no-privileges -d curriculum_rehearsal pre.dump`。使用带 psycopg2 的 Python 3 运行 `python3 -B infra/curriculum/rehearse.py`，检查中断续跑、测试集缺失、重复发布及原数据一致性。演练使用模拟路径，不连接真实上传服务。测试结束后关闭临时实例并清理副本。
3. 确认课程维护期间没有教师同时编辑，复核目标库。仅在 vm1 运行 `python3 -B infra/curriculum/upgrade.py --apply`。使用部署已有的演示教师凭据、实验 CA 和应用数据库角色，无需在命令行中传密码。脚本检查原始课时摘要与课程版本，先创建学生不可见的编程练习草稿。它使用教师导入接口上传 ZIP，经实验网分别直连两个应用节点，校验证书和各测试点内容，最后在同一事务中更新两门课并记录审计。
4. 如果上传中断，先检查课程版本、审计中的 demo.v3.stage 和现有测试集。排除故障后重跑同一版本，已有测试点只核对，不重复覆盖。若内容或版本冲突，停止并核对教师编辑。请勿手工清除版本标识。
5. 通过 Windows VIP 运行 `infra/ansible/verify-m4-nodes.py`。分别用两门课程名运行 `verify-m4-workspace-web.py` 和 `verify-m4-grades-web.py`。确认学生只能看到新增程序题的题面样例，成绩簿原总分不变。
6. 若发布后需要回退，请先暂停编辑和提交，保留最新数据库与 NFS 快照。先在独立库恢复备份并核对发布后的新增作答。已有新数据时应采用修订版本，直接还原旧库会丢失后续提交。
