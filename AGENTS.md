<!-- File metadata (manifest mirror): -->
<!-- Purpose: Defines repository boundaries, business invariants, iteration and Issue lifecycle, verification cadence, and shared-checkout ownership rules that govern agent work. -->
<!-- Author: Bai Junhao <baijunhao@cq.chinamobile.com> -->
<!-- Contact: +86 13617696321 -->
<!-- Created: 2026-10-25 -->
<!-- Updated: 2026-11-28 -->
<!-- Revision: r6 -->
<!-- Copyright: See LICENSE -->
<!-- End file metadata. -->

# 合同智能审计工作台 Agent 约束

以当前仓库代码为准。不要按旧仓库的缺失清单重复建设已经存在的案件、证据冻结、规则包、人工决定、整改、报告、RLS、模型预算、任务租约或 Outbox。

## 仓库边界

源码仓保留运行所需源码、配置、锁文件、接口契约、测试、小型 fixture，以及经过审查的长期维护文档。精选用户、工程、运维手册和术语说明位于 `docs/`；`docs/` 是唯一可编辑的长期手册源，docs-site 仅从这里构建阅读视图。机器可读概念源固定为 `docs/glossary/concepts.json`，供用户与系统术语视图共同引用。根目录长期 Markdown 限于 `README.md`、本文件、`CHANGELOG.md` 和必要的 `CONTRIBUTING.md`。

设计说明包、执行提示词、调研、评测报告、截图、课件、批量样本、真实合同和运行产物放在仓库外。默认目录是源码仓库同级的 `contract-audit-delivery/`，也可用 `CAW_DELIVERY_DIR` 指定。`docs-site/` 只保留独立文档站的必要配置、锁文件和维护说明；依赖、缓存与构建产物不入仓。稳定文档规则不扩大原始素材和产物的提交范围。不要改写现有精简历史，也不要强制提交已被忽略的文件。

许可状态与作者元信息按专门 Issue 处理：许可未明确前，不据此声称许可已生效；逐文件作者元信息遵循 #115，不预先添加全仓文件头。

## 业务边界

- 审查输入、解析结果和规则快照按尝试冻结。后续索引或重新解析不得改写旧审查。
- 人工决定追加历史，禁止为了展示新 SQL 覆盖旧决定。
- 模型输出只是建议。没有引用、或引用不能对上冻结原文时，不得变成已确认结论。
- 案件授权默认拒绝。租户、组织、角色和范围仍由服务端解析。
- 服务使用各自的数据库角色。行级安全、预算账本、租约和 Outbox 继续是权威边界。
- PostgreSQL 是任务和业务状态的权威存储。NATS 只承载短通知。
- 工具网关保持只读。外部系统先读证据，写回必须经过人工授权。
- 向量距离和检索排名不是风险可信度。

## 界面风格

- 合同、案件和记录列表使用白色底；列表上方的汇总数据保持透明，与页面底色一致。新页面沿用这一约定。
- 状态和数据分类用颜色区分，数字本身保持中性；颜色沿用现有语义 token，不新增装饰性色板。

## 迭代与 Issue

优先交付已授权目标的最小完整闭环。前端优先复用 Ant Design、现有语义 token、页面模式与 TanStack Query。后端优先复用 Go `net/http`、已有请求处理入口及所属领域模块；对照[领域边界](docs/architecture/domain-boundaries.md)定位权威实现。

开放 Issue 只表示本轮承诺完成的工作。每轮对应一个以下一个产品版本命名的 Milestone（如 `v0.1.2`），收口时发布同名版本。三类信息分开存放：

- 本轮工作：开放 Issue，挂本轮 Milestone。
- 以后可能做的事：GitHub Project「合同审计待办池」（<https://github.com/users/Rupert-WLLP-Bai/projects/2>）的草稿项，包括想法、用户暂缓的外部审核/试用/交接、等外部条件的验收，以及 Agent 发现的问题。草稿项不是 Issue；排进某一轮时再转为 Issue。
- 质量状态：每轮发布说明和 `CHANGELOG.md` 中的验证表与已知限制。

查询当前轮、记录草稿项、规划下一轮和收口的具体命令见 [贡献与协作](docs/engineering/contributing.md) 的「迭代、Issue 与待办池」。

### Issue 准入

新建 Issue 或把草稿项转为 Issue 前，先查本轮 Issue 和待办池避免重复，再逐项确认：

- 一到两个 PR 能完成；
- 验收条款本轮可执行，所需环境、数据、模型和账号已经具备；
- 不依赖外部人员、用户暂缓事项或其他未排期工作；
- 写明不做什么。

任一项不满足就留在待办池，或先拆小。轮中不向已开放 Issue 追加范围；新发现的工作记入待办池，阻塞本轮收口的缺陷可直接建 Issue 并挂本轮 Milestone。

### 关闭

- 完成：PR 用 `Closes` 逐项列出，快速门槛通过并合并后关闭。
- 移出：轮中发现无法在本轮完成的 Issue，以 `not planned` 关闭，评论写明原因、已完成部分和对应的待办池草稿项，并列入发布说明的「本轮移出」。
- 关闭表示本轮对该项的工作结束，不等于验收 PASS。FAIL、BLOCKED、NOT_RUN 写进发布说明，不靠保持 Issue 开放来记录。

### 收口

以下条件全部满足才结束本轮；未满足前不创建下一轮 Milestone：

1. 本轮 Milestone 的开放 Issue 为 0。
2. `quality.yml` 在本轮最终提交上派发，五个阶段全部 `success`。
3. 在该提交上打版本 tag，发布 GitHub Release，并更新 `CHANGELOG.md`：完成的 Issue、本轮移出、验证表（快速门槛、完整五阶段、发布级检查各自的结论）和已知限制。
4. 关闭 Milestone。

测试保持可信：完整五阶段变红就在本轮修复；过时用例随对应功能改写或删除，并在 PR 说明原因；不通过降低覆盖率阈值、跳过用例或放宽断言转绿。需要人工执行的检查清单不写进 Issue 长期挂起，要么自动化进完整入口，要么明确放弃。

## 路线

排期以待办池和当前 Milestone 为准。每轮从待办池挑选能在本轮关闭的事项，依赖顺序记录在草稿项中。发布级检查（真实模型/OCR、容量、故障、安装恢复、目标环境部署）只在以其为目标且环境具备的轮次排入；其他轮次在发布说明中记 `NOT_RUN`。

Valkey、Temporal、Kafka、独立搜索引擎、服务网格和微前端不进入默认路线，除非测到对应的容量或组织边界。

## 检查节奏

日常迭代用 `make check-fast` 查看和执行本批受影响的检查。先用 `python3 scripts/check_fast.py --plan` 确认范围。日常 PR 必需检查为 `pr-fast-gate`，以实际目标分支为基线。定点数据库验证可显式启用 `CAW_FAST_DATABASE=1`。浏览器、覆盖率、真实模型/OCR 与恢复演练按发布或明确的验证目标运行。固定 SHA 的完整五阶段与版本收口规则见上文，命令和证据格式见[检查与验收](docs/engineering/verification.md)。

## 协作与结论

主协调者管理 Git worktree、分支和提交。并行任务开工前明确目标、基线、可写路径、依赖及局部验收。互不重叠的切片可同时实施，默认使用隔离 worktree。公共接口、授权、数据库结构、依赖锁、CI 与本文件每批由一名指定写入者负责。实施和交接流程见[贡献与协作](docs/engineering/contributing.md#agent-并行)。

`main` 是唯一长期主线。从最新 `main` 创建 `fix/<issue>-<slug>`、`feat/<issue>-<slug>` 或 `refactor/<issue>-<slug>`。按共同目标、依赖和可回退范围组织批次，不设 Issue 数量或必须同域的硬上限；已有耦合改动可以同批收口，独立工作保持较小提交。直接向 `main` 提 PR，用 `Closes` 逐项列出本批确实完成的 Issue；达到快速门槛后 Squash merge 并删除分支。单项失败只修复受影响部分，不整批重做。

在用户已授权的实施和合并范围内，协调者可对批次大小、轮内顺序和验证安排作有依据的流程例外，并在 PR 说明原因、复用证据和未完成事项，无需为这些流程选择反复确认。例外仍须遵守仓库实际 required checks、业务授权、冻结证据、数据库角色与预算边界；Issue 准入与收口条件不属于可例外范围；发布和外部系统写操作按其实际授权执行。

新业务入口放在对应领域模块；`internal/store` 的存量接口渐进迁移，继续允许缺陷修复与迁移适配。新增业务逻辑进入 `internal/store` 须先有 ADR，说明原因、数据所有权、事务与授权边界及迁移路径。机器侧的渐进约束由架构守卫承接，不因本条款批量搬动现有代码。

验收结论只用 `PASS`、`FAIL`、`BLOCKED`、`NOT_RUN`、`NOT_APPLICABLE`。没有运行的检查写成 `NOT_RUN`，不能写成通过。
