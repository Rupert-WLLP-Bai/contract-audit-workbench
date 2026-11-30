<!-- File metadata (manifest mirror): -->
<!-- Purpose: Documents deployment profiles, migration compatibility, service roles and configuration for the current source revision. -->
<!-- Author: Bai Junhao <baijunhao@cq.chinamobile.com> -->
<!-- Contact: +86 13617696321 -->
<!-- Created: 2026-11-01 -->
<!-- Updated: 2026-11-27 -->
<!-- Revision: r8 -->
<!-- Copyright: See LICENSE -->
<!-- End file metadata. -->

# 部署模式

## OIDC 身份提供方兼容要求

Core 使用授权码流程和 S256 PKCE。提供方的 token endpoint 必须接受表单中的 `client_id`、`client_secret` 和 `code_verifier`，并一次性完成 code exchange；系统固定使用 `client_secret_post`，不会探测后重试。成功响应须是包含非空 `access_token` 和 `id_token` 的标准 JSON token response。只返回 `id_token` 的非标准响应会被拒绝。

Discovery、token 和 JWKS 响应体各限制为 1 MiB，provider endpoint 不跟随重定向。生产 issuer 与其授权、token、JWKS endpoint 必须使用 HTTPS；仅 loopback 开发端点允许 HTTP。Core 启动时不会访问 issuer，发现请求在登录开始时进行。

## 主线版本与升级

历史固定基线 `0421831c5ca86fdf56ea6d32939da4f825f08c3d` 的应用兼容 schema 为 `[26,26]`；PR [#140](https://github.com/Rupert-WLLP-Bai/contract-audit-workbench/pull/140) 合入后的固定源码 `595fe2f` 接受 `[28,28]`。PR [#144](https://github.com/Rupert-WLLP-Bai/contract-audit-workbench/pull/144) 合入 main `1a9eae0` 时，固定源码接受 schema `[30,30]`：0029 增加本地付款资格核验和可信付款/冲正事实，0030 增加冻结资产计划、人工移交及可信 ERP 入账/冲正事实。当前源码的兼容范围为 `[49,51]`，迁移目录最新为 0051。0043 为审查受理回执分别记录发起会话组织与案件所属组织；0044 对报告生成回执采用同样的来源区分，并重新检查当前 Export 权限、会话、租户和案件状态；0045 增加带强制 RLS 和 Execution 专属 ACL 的 Agent planner、tool 与知识读取步骤检查点，恢复前复核当前 claim、generation、冻结输入和授权；started 未确认步骤保持 ambiguous。升级后需重新配置服务角色权限。

[0046](../../internal/store/migrations/0046_fulfillment_reminders.sql) 增加履约提醒、历史、送达和尝试记录及受限入队与领取函数，不接入外部通知渠道；[0047](../../internal/store/migrations/0047_governed_contract_templates.sql) 增加受治理模板类型及生成记录的模板摘要；[0048](../../internal/store/migrations/0048_governed_review_playbooks.sql) 增加受治理审查 playbook 类型；[0049](../../internal/store/migrations/0049_clause_proposals.sql) 增加条款提案、决定和幂等回执；[0050](../../internal/store/migrations/0050_operations_projection_unregistered_tenants.sql) 跳过无 identity tenant 的投影脏标记；[0051](../../internal/store/migrations/0051_experience_distill_admission_epoch.sql) 在经验蒸馏任务准入时绑定并校验租户 live epoch。兼容范围不代表目标数据库已经升级。

0043 以前的审查回执和 0044 以前的报告回执缺少可信来源组织，迁移不会从可变会话推测或回填。原会话及其原上下文仍可重放；新会话遇到来源不明的旧报告键会收到受控冲突，可按当前权限查看既有报告。报告 JSON/HTML、请求摘要、原命令印记和回执响应保持原样。完整迁移目录和兼容范围以 [`internal/store/migrations.go`](../../internal/store/migrations.go) 为准。应用连接通过 [`internal/store/pg.go`](../../internal/store/pg.go) 校验迁移名称、校验和与兼容范围，不会在应用启动时自动迁移；源码版本不能证明演示数据库已经升级，数据库状态须以目标环境证据确认。独立迁移作业由部署流程运行（本地编排见 [`deployments/local.py`](../../deployments/local.py)）。Schema 是数据库兼容边界，不是产品发布版本。PR #144 的 `pr-fast-gate` 为 `PASS`；目标环境数据库升级、部署、回退演练和完整候选验收仍为 `NOT_RUN`。当前独立部署不包含真实 finance/ERP 来源接入，相关接入验收为 `NOT_APPLICABLE`；本地可信回执处理不代表生产来源已连接。升级前停写并保留数据库与对象存储恢复点，迁移后使用兼容同一 schema 的服务。旧二进制不可直接对已升级数据库继续写入；回退只能使用已验证兼容版本或恢复同批快照，不支持删除迁移记录伪造降级。服务 `/ready` 仅确认服务数据库连接可用（[`internal/httpapi/health.go`](../../internal/httpapi/health.go)），不代表完整业务验收。

<a id="clm-maintenance-owner-前置配置"></a>
## CLM 维护负责人前置配置

包含 CLM outbox/metrics 与 tenant membership 的候选版本要求独立离线迁移登录和两个数据库级、schema 绑定的 `NOLOGIN` owner。离线迁移登录必须与管理员及 Core、Document、Execution、Model、Tool 运行身份不同，并为 `LOGIN CREATEROLE NOINHERIT NOSUPERUSER NOBYPASSRLS NOCREATEDB NOREPLICATION`。

部署按顺序运行 `provision-offline-migrator`、`provision-clm-maintenance`、`provision-tenant-identity`，再以仅有离线迁移 DSN 的普通迁移容器执行 schema 与 service-role 迁移。三个预置步骤只在短命管理容器接收 admin DSN。所有步骤按 `APP_ENV` 选择实际数据库槽，五个 `CORE_DATABASE_URL`、`DOCUMENT_DATABASE_URL`、`EXECUTION_DATABASE_URL`、`MODEL_DATABASE_URL`、`TOOL_DATABASE_URL` 必须指向同一数据库且为不同运行身份。

`provision-offline-migrator` 在显式 development/test 安装中可新建带数据库/schema 绑定的独立登录和 schema；production 必须由管理员预先审阅角色及其绑定，缺失时停止，不自动提权。已存在登录必须真实用给定密码认证，命令不重置它或运行角色的密码，不修改旧超级账号。对旧库，只接受完整校验通过的迁移记录、已知应用对象、受控管理员或绑定 owner 的所有权、受审 ACL 与五个精确 service-role 绑定；外来对象、额外成员或其它数据库/schema 权限均拒绝。只转移当前 schema 中经审计的旧 admin 应用对象，不执行全库 `REASSIGN OWNED`。迁移者获得 schema `USAGE/CREATE` 及转授权；两个 owner 成员关系仅为 `ADMIN FALSE, INHERIT FALSE, SET TRUE`。已有五个服务角色的必要离线管理授权仅为 `ADMIN TRUE, INHERIT FALSE, SET FALSE`，运行角色不能反向获得 owner 权限。生产手工预置角色需使用相同的 `contractaudit offline migrator:<database>:<schema>` 注释绑定；不应为绕过拒绝而修改未知角色绑定。

维护 owner 名称由数据库和 schema 确定；owner provisioning 会校验绑定和完整权限，未知权限不会被静默清除。不要把密码放入 SQL、命令行参数或日志。

示例通过部署 Secret 注入 URL，不在命令文本中填写密码：

```sh
# 五个运行 DSN 与 APP_ENV 的目标槽由私密部署环境注入。
APP_ENV=<target> DATABASE_SCHEMA=<application_schema> \
  AUTH_ADMIN_DATABASE_URL="$AUTH_ADMIN_DATABASE_URL" \
  MIGRATOR_DATABASE_URL="$MIGRATOR_DATABASE_URL" \
  go run ./cmd/migrate provision-offline-migrator

APP_ENV=<target> DATABASE_SCHEMA=<application_schema> \
  CLM_ADMIN_DATABASE_URL="$CLM_ADMIN_DATABASE_URL" \
  MIGRATOR_DATABASE_URL="$MIGRATOR_DATABASE_URL" \
  go run ./cmd/migrate provision-clm-maintenance

APP_ENV=<target> DATABASE_SCHEMA=<application_schema> \
  AUTH_ADMIN_DATABASE_URL="$AUTH_ADMIN_DATABASE_URL" \
  MIGRATOR_DATABASE_URL="$MIGRATOR_DATABASE_URL" \
  go run ./cmd/migrate provision-tenant-identity

# 后续 schema 迁移只使用离线迁移身份；不再传入任何 admin DSN。
APP_ENV=<target> DATABASE_SCHEMA=<application_schema> \
  MIGRATOR_DATABASE_URL="$MIGRATOR_DATABASE_URL" \
  SERVICE_DATABASE_ROLES=true go run ./cmd/migrate
```

若日志报告 owner 缺失，停止迁移并重新运行前置 provisioning 命令；不要临时把超级用户身份授给服务、把 owner 授给运行角色，或放宽数据库成员权限。owner provisioning 是部署前置步骤，不会自动执行生产写入或迁移。当前文档不表示包含 schema 32 的候选已部署。

## 租户身份 owner 前置配置

包含 tenant membership 的版本还要求一个独立于 CLM maintenance owner 的 `AUTH_FENCE` NOLOGIN/NOBYPASSRLS 角色。可信管理员须先准备应用 schema，并让离线迁移身份拥有 schema（或明确授予它可转授的 CREATE 权限）及 USAGE；由 `cmd/migrate provision-tenant-identity` 校验目标数据库、schema 和迁移身份后，创建或验证按数据库和 schema 唯一绑定的 `caw_auth_fence_<md5(database:schema)>`，并只授予离线迁移身份 `ADMIN FALSE, INHERIT FALSE, SET TRUE`。schema CREATE 的临时授权用于迁移中转移四个受限函数所有权，迁移后立即撤销。运行期服务角色不加入该角色。迁移失败或 owner 缺失时应停止；不得把 AUTH_FENCE 授给 Core 或其它运行角色，也不得用目录文件权限回退。

先用可信管理连接预置身份 owner，再由独立迁移登录执行迁移。两个 URL 通过部署 Secret 注入，不把密码放进命令文本：

```sh
APP_ENV=<target> DATABASE_SCHEMA=<application_schema> \
  AUTH_ADMIN_DATABASE_URL="$AUTH_ADMIN_DATABASE_URL" \
  MIGRATOR_DATABASE_URL="$MIGRATOR_DATABASE_URL" \
  go run ./cmd/migrate provision-tenant-identity

# schema migration remains an independent offline job.
APP_ENV=<target> DATABASE_SCHEMA=<application_schema> \
  MIGRATOR_DATABASE_URL="$MIGRATOR_DATABASE_URL" \
  SERVICE_DATABASE_ROLES=true go run ./cmd/migrate
```

显式 identity crosswalk 的真实组织映射须由授权方提供并单独审阅；本命令仅准备数据库 owner，不导入或推断任何人员、租户、组织、角色或案件授权。当前实现不表示生产 crosswalk 已导入或多租户切换已启用；#128 的事务围栏完成前，生产上下文切换保持关闭。当前迁移编号及运行兼容范围以 `internal/store/migrations.go` 为准；实际数据库升级与部署状态由目标环境执行证据确认。

Crosswalk 导入使用单独的离线管理命令，不从用户目录中的显示名、邮箱、角色或租户字段推导授权。JSON 必须显式列出 jurisdiction、tenant、org unit、principal（稳定 actor ID + 精确 issuer/subject）和 membership（tenant、组织、角色及 grants）；principal 的 issuer/subject 必须与 `IDENTITY_DIRECTORY_FILE` 中启用的同一 actor 完全一致。先对经过授权方审阅的文件执行默认 dry-run，再由受控管理员显式 `--apply`：

```sh
APP_ENV=<target> DATABASE_SCHEMA=<application_schema> \
  AUTH_ADMIN_DATABASE_URL="$AUTH_ADMIN_DATABASE_URL" \
  IDENTITY_DIRECTORY_FILE=<trusted-directory.json> \
  go run ./cmd/identity-import --file <reviewed-crosswalk.json>

APP_ENV=<target> DATABASE_SCHEMA=<application_schema> \
  AUTH_ADMIN_DATABASE_URL="$AUTH_ADMIN_DATABASE_URL" \
  IDENTITY_DIRECTORY_FILE=<trusted-directory.json> \
  go run ./cmd/identity-import --file <reviewed-crosswalk.json> --apply
```

命令输出 source SHA-256、模式（dry-run/apply）与变更计数，须随变更审批记录保存；数据库冲突或身份不一致会拒绝整批事务。不能使用 Core 运行凭据调用导入，不能把配置 fixture 或 dry-run 结果当作生产组织授权已落库的证据。真实 crosswalk 仍需目标授权方提供并审阅。

## 上下文切换功能开关

`CONTEXT_SWITCH_ENABLED` 由 Core 读取，默认 `false`；缺失或空值保持关闭，非法布尔值会使 Core 启动失败。生产基础模板明确关闭，只有经过审批的目标环境才可显式设为 `true`。Compose 只把它传给 `core-api`；Kubernetes 使用独立的 `contract-audit-core-runtime` ConfigMap，只有 Core Deployment 引用此键。K3d 默认关闭；本地未来验收可显式运行 `CONTEXT_SWITCH_ENABLED=true python3 deployments/k3d.py deploy`，Compose 联调可运行 `CONTEXT_SWITCH_ENABLED=true make apps-up`。

平台运营操作还要求 `CAW_PLATFORM_OPERATOR_ACTORS` 与 `CAW_PLATFORM_OPERATOR_DATABASE_PRINCIPALS` 双白名单同时匹配：前者填写精确 actor ID，后者填写 Core 实际数据库 login；普通租户管理员不会自动成为平台运营者。两项默认空值。身份 crosswalk 仅用于新 tenant 初始化 status；已有 tenant 的 status/live epoch 由租户生命周期操作维护。

关闭开关仅关闭上下文切换和 support 命令的入口，不会停用会话撤销、上下文版本校验、CSRF 或写入 fence；开启开关也不绕过迁移/schema/fence 前置条件。既有 `.env.distributed` profile 缺少此键时，部署 helper 从 `.env` 中显式值补齐，未设或空值默认 `false`；k3d 私有 `secrets.json` 缺键升级为 `false`。这些升级保留已有凭据，不因开关变更轮换密钥。此配置只是 Core 功能门控，不是租户授权或已完成验收的证明。

## CLM 版本密钥配置

当前源码使用 `CLM_ENVELOPE_KEYS` 的严格配置 JSON（`version: 1`），格式见[密钥配置类型](../../internal/clmenvelope/provider.go)。`keys` 中每个条目填写 `tenant_id`、`purpose`、`kind`、`ref`（`id` 与 `version`）、`material_base64` 和 `active`。供应商受限字段用途为 `contract.supplier.restricted`，外部来源观察正文用途为 `contract.source.observation`。`wrap` 和 `fingerprint` 分别配置独立的 32 字节密钥及版本；每个启用的 tenant/purpose/key kind 最多只能有一个 `active` 条目。JSON 从受控密钥管理注入私有环境文件或 Kubernetes Secret。`make app-config` 会把 `.env` 中这两个 CLM 配置项补入私有 `.env.distributed`，既有 profile 缺项时也只按显式输入补入，不生成或派生它们。

新写入使用带 tenant/object/field/purpose/epoch 绑定的 v2 envelope。旧 `clmv1:` 值没有对象绑定；只有 `CLM_ENVELOPE_KEYS` 中精确的 `legacy_data` 条目和显式 `CLM_LEGACY_DATA_KEY_REF=<id>:<version>` 才能读取。读取不会自动重封或回写旧值；旧 key 版本应按受控恢复/回滚政策保留。`CLM_DATA_KEY` 是早期单 key 配置，当前 `clmProvider` 不读取它，也不会据此推导 wrap/fingerprint/legacy key；单独设置它不能启用当前版本化加密。不要删除仍为旧版本回滚或经批准恢复所需的历史 key。

Compose 只向 Core API 传递 `CLM_ENVELOPE_KEYS` 和 `CLM_LEGACY_DATA_KEY_REF`。Kubernetes 使用 `contract-audit-clm` Secret，Core workload 只挂载这两个值及旧版 `CLM_DATA_KEY`。本地 k3d `secrets.json` 中这两个新字段默认为空且可由操作者受控填写；工具不会自动创建或变换密钥。缺少所需的 wrap、fingerprint 或 legacy key 配置时，相关受限字段操作或旧值读取会失败关闭，不得用空密钥或未验证回退替代。

## 本地 Compose

应用通过官方 OpenTelemetry SDK 发送 OTLP/HTTP protobuf 到 Collector 的 /v1/traces 与 /v1/metrics；Collector 应返回 HTTP 200 和 protobuf acknowledgement。Exporter 不自动重试，也不使用环境代理。

`make apps-up` 通过 `deployments/local.py` 和 `compose.app.yaml` 迁移数据库并启动 Gateway、Core、Document、Execution、Worker、Model/Tool Gateway 以及三个前端站点。先完成[本地开发](../engineering/local-development.md)中的基础设施和私有配置步骤，并确认容器能够访问模型端点。容器内 `127.0.0.1` 指向容器自身；模型服务若在宿主机运行，应配置容器可达地址。

- `make apps-up` 使用已配置的 Model Gateway。
- `make apps-up-fixture` 使用 Compose fixture 模型端点和 fixture 模型名，便于本地联调；fixture 结果不代表真实模型质量。
- `make apps-down` 停止独立应用服务。
- 分站部署时可设置 `VITE_ADMIN_URL`；留空使用同源 `/admin/rulepacks`。
- 前端可分别构建：`make web-client`、`make web-admin`、`make web-portal`。

Document 通过短期 opaque ticket 向 Core 回查一次建案上传授权。Document、Worker、Tool Gateway 和 Execution 使用同一组 authority-only transport 配置：`CORE_AUTHORITY_URL`、可选 `CORE_AUTHORITY_CA_FILE` 和 `CORE_AUTHORITY_ALLOW_INSECURE_DEV`。分布式开发配置使用 `CORE_AUTHORITY_URL=http://core-api:8081` 与 `CORE_AUTHORITY_ALLOW_INSECURE_DEV=true`；该精确 Compose/k3d service origin 只用于 APP_ENV=development/test 的本地受控网络，不提供对 hostile 本地网络的 TLS 保证。进程内 Document 模式沿用 direct Store 路径，不需要回调地址或 insecure 开关。

生产 Document、Worker、Tool Gateway 和 Execution 必须设置 `CORE_AUTHORITY_URL` 为指向现有 Core API 的 HTTPS origin。可通过 `CORE_AUTHORITY_CA_FILE` 指向容器内可信 PEM CA bundle；空值使用系统证书库。证书链和 URL hostname 必须匹配。生产必须省略或设置 `CORE_AUTHORITY_ALLOW_INSECURE_DEV=false`；设置 true、未知 APP_ENV、非法布尔值、无可信证书或非 HTTPS URL 都会拒绝启动。开发例外只允许上述精确 `http://core-api:8081` 或带显式端口的 loopback origin；不会接受任意内部网段地址。客户端不使用环境代理，也不跟随重定向。生产 endpoint、DNS/TLS 终止和 CA 配置由交付平台提供；未配置时不得称为生产可用。Document 的 `CORE_DOCUMENT_TOKEN` 只认证配对请求，不能代替 TLS 对 Core 响应进行服务器认证；Tool Gateway 使用用户当前 session bearer 请求 Core，Execution 使用浏览器当前 session bearer 请求 Core，响应均依靠 TLS 验证且不新增 service token。

条款建议接受时，Core 使用既有 `DOCUMENT_SERVICE_URL` 和成对的 `CORE_DOCUMENT_TOKEN`，读取 Document 的精确原件 GET 路由并核对修改稿字节。此凭据在该路径只增加读取入口，不能访问其他公开路由；请求同时携带本次用户会话，Document 仍核验当前案件权限。两项配置须在 Core/Document 配对，传输使用交付环境的受信链路；生产部署为该地址提供 HTTPS 及可信证书。客户端不使用环境代理，不跟随重定向，并限制响应大小和时间。材料服务或当前授权不可用时，保留已上传材料，接受阶段拒绝继续。

`TOOL_CORE_AUTHORITY_TOKEN` 是 Tool Gateway 调用 Core job-claim authority endpoint 的独立高熵凭据，由 `make app-bootstrap` 或受控部署秘密管理生成；只注入 Core 和 Tool Gateway，并且必须不同于 `WORKER_CORE_TOKEN`、`WORKER_TOOL_TOKEN`、`GATEWAY_TOOL_TOKEN`、`CORE_DOCUMENT_TOKEN` 等服务凭据。它不会授予 Tool 数据库身份表权限。Worker 使用独立 `WORKER_CORE_TOKEN` 解析其确切 job claim；Worker 和 Tool 的 authority 回查都要求上述 Core TLS 配置。密钥缺失、复用或 Core endpoint 不可达时，相关调用拒绝继续，不降级到目录租户或 actor 字段。

私有配置设置 `OBSERVE=1` 与 `GRAFANA_ADMIN_PASSWORD` 后，`apps-up` / `apps-up-fixture` 会一并启动 Collector、Tempo、Prometheus 和 Grafana；`apps-down` 同时停止。Collector 地址为 `http://otel-collector:4318`。Grafana、Tempo、Prometheus 默认仅绑定主机回环端口 13000、13200、19090。导出的执行指标带有有限标签组合，不包含合同原文。

## Kubernetes

Kubernetes 基础清单与本地 k3d 演练不同。先准备目标集群、密钥和存储，再按实际部署清单验收网络策略、数据库角色、对象存储、证据导出凭据与外部依赖。`deployments/k8s/optional/evidence-export.yaml` 需要部署方提供指定 Secret 和字体 PVC。

单机 k3d 仅用于部署和故障行为演练，不能作为生产 HA、跨故障域容灾或容量证明。操作步骤见[k3d 手册](k3d.md)。本手册不宣称线上发布、生产集群接入或密钥配置已执行。
