# ToolPocket

> 瑞士军刀式的原生桌面工具箱：把多个开发小工具折叠进一个 App。

基于 [Viva](https://atomgit.com/t8y2/viva)（Go 原生 GPU 桌面框架，无 WebView）的桌面工具合集，把五个工具放在一个 App 里，用顶部标签切换。Ignite、VivaAPI、Pdma、Claude 历史也可以各自打包成独立 App（工具箱只在合并版中提供）。

五个页面共享同一套浅/深色主题（顶部右侧切换）和各页面自己的 island 圆角卡片分栏；切换标签保留各页状态，重启恢复上次所在标签。

## 模块

### Ignite

本地微服务启动器。

- 扫描 Spring / npm 服务，一键启动与停止（停止时清理整个进程树）
- 端口检测与占用查看
- 日志与 SQL 查看
- 默认工程根目录为 `~/IdeaProjects`，可用环境变量 `IGNITE_PROJECTS_ROOT` 覆盖，或在导入界面点「选择目录」

### VivaAPI

本地 API 调试工具（参考 Apifox / Postman）。

- 多项目、模块与接口树、多标签请求/响应区
- 支持参数、请求头、多种请求体、认证继承、环境与全局变量 `{{var}}`
- 接口用例、前置/后置操作（变量设置、断言、提取、JavaScript 脚本）
- 历史记录、cURL / Postman / 项目 JSON 导入导出
- 完整功能说明见 [docs/VivaAPI.md](docs/VivaAPI.md)

### Pdma

查看和维护 `.pdma.json`（4.x）数据库模型文件，参考 [PDManer](https://gitee.com/robergroup/pdmaner)。

- 三栏布局：左侧文件列表（可拖动排序，只显示去掉 `.pdma.json` / `.chr.json` 后缀的文件名）；中间「数据表 / 逻辑实体 / 多表透视 / 关系图 / 数据字典 / 域」分类列表（可滚动、拖拽调宽，支持表名和字段模糊搜索，表按 `table_name[显示名称]` 单行显示并带字段数）；右侧多标签页展示打开的内容
- 支持数据表、字段、数据字典、域的新增、编辑、删除（删除前确认，支持撤回）；逻辑实体、多表透视、关系图只读展示
- 表详情以单行一字段的表格维护，表头列宽和中间栏宽度都可拖动调整；未编辑字段原样写回
- 记住上次打开的文件、标签页、栏宽和字段列宽，重启自动恢复

### Claude 历史

只读浏览本机 `~/.claude/projects` 下的 Claude Code 会话。

- 三栏布局：项目列表 → 会话列表（支持全内容搜索）→ 对话详情
- 转录展示用户/助手文本、思考、工具调用、文件 diff、子代理，可按类型显隐，偏好自动记忆
- 「大纲与用量」抽屉展示 token 用量与消息大纲

### 工具箱

左侧工具列表（可拖动排序），右侧为工具内容。

- Base64 编解码：编码 / 解码 / 变体解码（清除末尾 `=` 后把最后两位移到开头再解码）
- 中国身份证生成：省市区、性别、出生日期、生成数量（默认 北京市/海淀区、男、今天、10 个）
- 通用信息：多行 ID 转 SQL IN 条件、去除空格、逗号分隔转换、按当前时间生成数据表备份 SQL

## 目录结构

```
cmd/
  toolpocket/   合并版入口（ToolPocket.app）
  ignite/          Ignite 独立 App 入口
  vivaapi/         VivaAPI 独立 App 入口
  pdma/            Pdma 独立 App 入口
  history/         Claude 历史独立 App 入口
internal/
  appdir/          统一的数据目录解析与旧数据迁移
  ignite/          各模块实现（独立入口 Run() 与供套件嵌入的 New()/View() 共用同一份代码）
  vivaapi/
  history/
  pdmaner/         pdma 实现（.pdma.json 读写与实体/字段/字典/域编辑，含 4.7 空白模板）
  toolbox/         工具箱实现（Base64 编解码 + 中国身份证生成 + 通用信息，含嵌入的 regions.json 行政区划数据）
  httpclient/ importer/ script/ store/   共享库
assets/
  icons/           各 App 图标（toolpocket / ignite / vivaapi / pdma / claude-history）
  icon-candidates/ 历史候选图标（含 migrate 来的 ignite / vivaapi 候选）
docs/
  VivaAPI.md        VivaAPI 模块功能说明
scripts/
  package.sh       一键打包脚本
build/             打包产物（已被 .gitignore 忽略）
```

每个 `cmd/<app>/viva.toml` 定义对应 App 的名称、Bundle ID、图标，统一输出到根目录 `build/`。

## 数据位置

独立 App 与合并版共用同一套数据，统一放在 iCloud Drive 的 `~/Library/Mobile Documents/com~apple~CloudDocs/ToolPocket/`（iCloud 不可用时回退 `~/Library/Application Support/ToolPocket/`）。首次启动会自动把旧版 `PangVivaSuite/` 目录里的数据复制过来（旧目录保留，新目录已有文件不覆盖）：

- `vivaapi/workspace.json`：VivaAPI 工作区（首次启动自动从旧 `VivaAPI/workspace.json` 复制）
- `ignite/`：Ignite 的 `services.json`、`ui.json`（首次启动自动从 `~/.svc` 复制；可用环境变量 `SVC_HOME` 覆盖目录）
- `history.json`：Claude 历史页偏好（上次会话、分栏宽度、项目筛选）
- `history-index.json`：会话索引缓存（按文件 mtime/size 复用）
- `settings.json`：合并版上次所在标签
- `toolbox.json`：工具箱的工具顺序与左侧栏宽度
- `pdma-files.json`：Pdma 最近打开的文件列表

VivaAPI 中标为「保密」的变量值不写入 iCloud 工作区，只存放本机 `~/Library/Application Support/VivaAPI/`（`secrets.key` 与 `secrets.vault`）。

## 运行与打包

```sh
go tool viva dev ./cmd/toolpocket          # 热重载运行合并版；独立版换成 ./cmd/ignite 等
go vet ./... && go tool viva vet && go test ./...

go tool viva package -C cmd/toolpocket     # build/ToolPocket.app
go tool viva package -C cmd/ignite         # build/Ignite.app
go tool viva package -C cmd/vivaapi        # build/VivaAPI.app
go tool viva package -C cmd/pdma           # build/Pdma.app
go tool viva package -C cmd/history        # build/Claude 历史.app

scripts/package.sh all                     # 一次打包全部
scripts/package.sh ignite                  # 只打包指定 App（suite/ignite/vivaapi/pdma/history）
```

## 快捷键

- 合并版：`⌘1` Ignite、`⌘2` VivaAPI、`⌘3` Pdma、`⌘4` Claude 历史、`⌘5` 工具箱
- Claude 历史页：`⌘F` 会话内查找
