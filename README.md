# PlumeLog for DBX

在 DBX 中接入 [PlumeLog](https://github.com/fayechenlong/plumelog) 分布式日志服务的插件。通过 PlumeLog 的 Web API（Session Cookie 鉴权，`/` 与 `/plumelog` 双路径前缀）提供日志检索、链路追踪、应用与扩展字段、告警规则、监控消息、服务状态和索引诊断。

插件由三部分组成：

- `connection-provider`：在 DBX 连接对话框中声明 PlumeLog 连接表单；
- Go Sidecar：负责登录会话保持、路径前缀探测、查询 DSL 构造和上游 HTTP 调用；
- Svelte 工作台：运行在 DBX 沙箱 iframe 中，通过 `window.dbxPlugin.invoke` 调用 Sidecar。

## 功能

| 页面 | 能力 |
| --- | --- |
| 日志检索 | 时间范围（预设 / 自定义）、应用、环境、级别、正文、Trace ID、类名、服务器、排除应用、扩展字段（MDC）、索引、排序和分页；行内高亮、详情面板、其他字段与原始 JSON |
| 链路追踪 | 按 Trace ID 查询链路索引（`trace=true`），按 `dtTime`/`seq` 正序展示时间线、耗时和涉及应用/服务器/级别；无结果时可一键在运行日志中继续查找 |
| 应用 | 从服务端缓存或 ES 聚合读取应用列表；按应用管理扩展字段（查看、添加、删除） |
| 告警 | 告警规则列表、详情、启用/停用、删除；监控消息查询（`plumelog_monitor_message_key`） |
| 系统 | 运行模式、Redis 队列深度、连接信息、索引诊断（`getServerInfo`，支持运行/链路索引通配模式） |

## MCP 与内置 AI 工具

插件声明了 `mcp` 贡献，向 DBX 内置 AI 助手和外部 `dbx` MCP 服务器提供 13 个工具，分为只读查询和写操作：

| 工具 | 权限 | 说明 |
| --- | --- | --- |
| `search_logs` | read | 按应用、环境、级别、正文、Trace ID、类名、服务器、扩展字段、时间范围查询运行日志 |
| `get_trace` | read | 按 Trace ID 查询链路索引，返回按 `dtTime`/`seq` 排序的链路事件 |
| `list_apps` | read | 列出应用及环境（服务端缓存或 ES 聚合） |
| `list_extend_fields` | read | 列出应用配置的扩展字段（MDC 键） |
| `list_alarm_rules` | read | 告警规则列表（不返回 webhook 地址） |
| `search_alarm_messages` | read | 查询 `plumelog_monitor_message_key` 监控消息 |
| `get_status` | read | 运行模式、队列深度、服务地址、路径前缀和只读状态 |
| `get_index_info` | read | 索引诊断（`getServerInfo`） |
| `save_alarm_rule` | write | 新建告警规则（省略 `id` 自动生成）或按 `id` 合并更新已有规则 |
| `set_alarm_rule_status` | write | 启用 / 停用告警规则（0 停用，1 启用） |
| `delete_alarm_rule` | full | 删除告警规则（破坏性） |
| `add_extend_field` | write | 添加或更新应用的扩展字段 |
| `delete_extend_field` | full | 删除应用的扩展字段（破坏性） |

权限与安全：

- 8 个查询工具声明 `readOnlyHint: true`，内置 AI 助手会直接执行；5 个写工具声明 `readOnlyHint: false`，内置 AI 每次调用都需要用户确认。
- 外部 `dbx` MCP 按 Manifest 的 `tools` 声明执行访问级别：`write` 需要用户授予读+写或完全访问，`full`（删除）需要完全访问；用户可在 MCP 设置中限制单个工具的访问级别和允许的连接。删除工具同时带 `destructiveHint: true`。
- 连接在 DBX 中标记为只读时，所有写/删除工具都会返回 `Connection is read-only`，UI 也会禁用修改操作。
- 每个工具 Schema 都声明 `connectionId`，由宿主注入已授权连接，模型无法访问未授权连接；告警输出不包含带令牌的 webhook URL。
- 清空队列、删除/重置索引、`deleteByQuery` 等高危管理操作仍不暴露给 MCP，保留给 CLI / Web 控制台人工执行。

启用方式：

- **内置 AI 助手**：插件中心 → 已安装 → PlumeLog 开启内置 AI 工具；在对话中附带/打开 PlumeLog 连接并使用 Agent 模式，工具以 `plumelog__search_logs`、`plumelog__save_alarm_rule` 等名称出现。
- **外部 `dbx` MCP**：在 DBX 的 MCP 设置 → 能力（Capabilities）中启用 PlumeLog 并选择允许的连接与访问级别；可通过 `dbx_plugin_list` / `dbx_plugin_tools` / `dbx_plugin_call` 使用，也可直接调用 `dbx_plumelog__search_logs` 等扁平工具名。调用时连接由宿主绑定（`dbx_connection` 选择器），凭据不会离开宿主生命周期通道。

## 连接配置

| 字段 | 说明 |
| --- | --- |
| 连接名称 | 保存到 DBX 的连接名称 |
| 服务地址 | 包含 `http://` 或 `https://` 的 PlumeLog 服务地址，默认 `http://127.0.0.1:8891`；末尾带 `/plumelog` 会自动识别 |
| 路径前缀 | `auto`（默认，先试根路径，404 回退 `/plumelog`）、`root`、`plumelog` |
| 登录用户名 | 服务端未开启登录校验时可留空 |
| 登录密码 | 以插件密钥保存（`connection_secrets.login_password`），不写入连接配置 JSON |
| 连接超时（秒） | 连接测试与登录握手超时，1–120 秒，默认 15；查询请求使用独立有界超时（55 秒） |

连接测试会调用 `POST /getRunModel` 验证连通性；返回 `{"code":401}` 或 HTTP 401 时自动使用配置的账号执行 `POST /login` 并重放一次。登录失败（`code=402`）会返回明确错误。Session Cookie 仅保存在 Sidecar 进程内存中，不落盘。

## 安全与边界

- **只读连接**：在 DBX 中将连接标记为只读后，Sidecar 会拒绝扩展字段增删和告警规则修改/删除，UI 同时隐藏或禁用对应操作。
- **不暴露高危管理接口**：清空队列（`deleteQueue`）、删除索引（`deleteIndex`）、重置索引（`resetIndex`）和按条件删除（`deleteByQuery`）未在本插件中提供。需要时请使用 `plumelog-cli` 等带确认与 `adminPassWord` 的运维工具。
- **UI 沙箱**：插件 UI 不声明任何 `host.network` 来源，无法直接访问网络；所有上游请求由 Go Sidecar 发起。UI 仅声明 `host.storage` 用于保存少量界面偏好（当前标签页、日志筛选条件、时间范围等）。
- **输出转义**：日志内容按纯文本渲染，高亮通过分段 `<mark>` 渲染；不使用 `{@html}`，也不会把上游返回的 `<em>` 标签直接注入页面。
- **响应边界**：单个上游响应上限 16 MiB；单条日志正文最多 16 KiB、其他字段最多 4 KiB，超出会截断并提示；单次查询最多返回 300 条，序列化结果超过 6 MiB 时会继续裁剪并提示缩小筛选范围。
- **凭据不落日志**：错误信息不包含密码、Cookie 或请求体；开发宿主会把声明的 secret 字段脱敏。

## 开发

前置条件：Node.js 22+、Go 1.22+，以及 `@dbx-app/plugin-cli`。

```bash
npm install
# 运行 UI 辅助函数单元测试
npm test
# 运行 Go Sidecar 测试
cd backend && go test ./...
```

不启动 DBX，使用官方浏览器开发宿主联调：

```bash
npx @dbx-app/plugin-cli dev --path . --port 5190
```

`dbx-plugin.toml` 的 `[dev]` 使用 `node scripts/build-ui.mjs` 执行 Vite 构建（避免 Windows 下 CMD 不支持 `\\?\` 工作目录的问题），`ui_watch` 支持前端改动自动重建。开发连接保存在 `.dbx-dev/`（明文、已忽略提交），不要提交或打包。

### 打包

```bash
npm run build
npx @dbx-app/plugin-cli package .
```

产物位于 `dist/`：

```text
io.github.xiaoxiaolin.plumelog-0.1.0-<target>.dbxp
io.github.xiaoxiaolin.plumelog-0.1.0-<target>.artifact.json
```

在 DBX 中验证本地包：插件中心 → 设置 → 允许安装未签名的开发包，然后安装 `.dbxp`。

### 发布

GitHub Release 工作流（`.github/workflows/plugin-release.yml`）会执行 `npm ci && npm run build && dbx-plugin package .` 并上传未签名候选包。经 `t8y2/dbx-store` 审核后由官方仓库密钥签名发布；`.dbx-store.json` 保存商店展示文案，发版时更新其中的 `releaseNotes`。

## 项目结构

```text
dbx-plugin-plumelog/
├── manifest.json               # 连接表单、工作台、权限与中文本地化
├── dbx-plugin.toml             # Sidecar 构建与开发时 UI 构建配置
├── assets/plugin.svg
├── backend/
│   ├── main.go                 # Sidecar 入口与 RPC 分发
│   ├── client.go               # 配置解析、登录会话、路径前缀回退与 HTTP 调用
│   ├── query.go                # 查询参数校验、时间窗解析、ES DSL 与响应归一化
│   ├── operations.go           # 日志/链路/应用/告警/状态/索引等业务方法
│   ├── mcp.go                  # mcp/tools 定义与只读查询工具实现
│   ├── mcp_write.go            # 告警规则与扩展字段写入工具实现
│   └── *_test.go               # 使用 httptest 模拟 PlumeLog 的单元测试
├── scripts/build-ui.mjs        # 跨平台 Vite 构建包装
├── src/
│   ├── App.svelte              # 外壳、标签页、状态、确认框与提示
│   ├── components/             # LogsView / TraceView / AppsView / AlarmsView / SystemView 等
│   └── lib/                    # 文案、格式化、查询构造、偏好与复制工具
└── ui/                         # Vite 构建产物（不入库，打包前生成）
```

## 已知限制

- 不包含 WebSocket 实时日志流；查询为按需拉取。
- 不提供高危索引/队列删除操作；MCP 写工具覆盖告警规则和扩展字段，清空队列、删索引、删数据仍需使用 CLI/Web 控制台。
- EFK/ES 的 `hits.total` 关系为 `gte` 时按服务端返回值展示并附带 `+`。
- 历史索引名可自动对齐全天时间窗（如 `plume_log_run_20261016` 且未显式指定时间）；使用通配索引（`plume_log_run_*`）时请配合时间范围。
- 依赖 PlumeLog 服务端现有接口；不同版本或二次开发若修改了端点路径/返回结构，可能需要适配 Sidecar。

## 许可

Apache-2.0，见 [LICENSE](./LICENSE)。
