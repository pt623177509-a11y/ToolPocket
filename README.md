# ToolPocket

> 瑞士军刀式的原生桌面工具箱：把多个开发小工具折叠进一个 App。

基于 [Viva](https://atomgit.com/t8y2/viva)（Go 原生 GPU 桌面框架，无 WebView）的桌面工具合集，把五个工具放在一个 App 里，用顶部标签切换。Ignite、VivaAPI、Pdma、AI 历史也可以各自打包成独立 App（工具箱只在合并版中提供）。

五个页面共享同一套浅/深色主题（顶部右侧切换）和各页面自己的 island 圆角卡片分栏；切换标签保留各页状态，重启恢复上次所在标签。

## 模块

### Ignite

本地微服务启动器。

- 扫描 Spring / npm 服务，一键启动与停止（停止时清理整个进程树）
- 端口检测与占用查看：
  - 启动前检查端口占用，冲突时弹窗列出占用进程（PID、命令），确认后结束占用进程再启动；服务自身启动前也会再校验一次
  - 「检查端口」按钮查看端口占用详情，可单独结束占用进程（先优雅终止，3 秒内未退出则强杀）
  - 服务运行时持续探测其进程树监听的 TCP 端口（启动阶段 600ms 轮询，稳定后 3s）
  - macOS / Linux：`lsof` 查占用进程（先查 PATH，回退 `/usr/sbin/lsof`），`ps` 按进程组收集监听端口
  - Windows：`netstat -ano` 查 TCP/IPv4 与 TCP/IPv6 的 LISTENING 端点及 PID，`tasklist` 取进程名，`taskkill /T /F` 结束进程，进程树用 Toolhelp32 快照遍历
- 日志与 SQL 查看
- 记住窗口位置与大小、展开状态、选中服务、筛选条件、分组顺序、侧栏宽度等界面状态（存入 `ignite/ui.json`），重启恢复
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

- 顶部操作：路径框直接打开、打开文件对话框、新建空白模型（PDManer 4.7 模板）、撤回（`ui.Primary+Z`）、保存、另存为，以及当前文件名、未保存/已保存状态与错误提示
- 三栏布局：左侧文件列表（可拖动排序，只显示去掉 `.pdma.json` / `.chr.json` 后缀的文件名）；中间「数据表 / 逻辑实体 / 多表透视 / 关系图 / 数据字典 / 域」分类列表（可滚动、拖拽调宽、分类可折叠，支持表名和字段两个搜索框模糊过滤，数据表可切换「主题域模式」分组，表按 `table_name[显示名称]` 单行显示并带字段数）；右侧多标签页展示打开的内容（含「概览」页：项目版本、文件信息、数据库名、创建/更新时间、统计）
- 支持数据表、字段、数据字典及其选项、域的新增、编辑、删除（删除前确认，支持撤回）；数据表可复制；逻辑实体、多表透视、关系图只读展示
- 表详情以单行一字段的表格维护（表头列宽和中间栏宽度都可拖动调整）；未编辑字段原样写回
- 标签页支持固定/取消固定、关闭、关闭其他、关闭左侧、关闭右侧、关闭全部（右键菜单）
- 记住上次打开的文件、标签页（含固定状态与当前标签）、栏宽和字段列宽，重启自动恢复

### AI 历史

只读浏览本机多个 AI 编程工具的历史会话：Claude Code（`~/.claude/projects`）、Codex（`~/.codex/sessions`）、Gemini CLI（`~/.gemini/tmp`）、Qwen Code（`~/.qwen/tmp`）。

- 三栏布局：项目列表 → 会话列表（支持全内容搜索）→ 对话详情；顶部「刷新」重新扫描各工具历史
- 项目按工作目录合并，同一目录下不同工具的会话放在同一个项目里；每个会话、搜索结果和详情都带对应工具的颜色图标标签
- 左侧按 AI 工具过滤项目内的会话（全部 / Claude Code / Codex / Gemini CLI / Qwen Code，带各工具会话数）；点击项目筛选该项目的会话
- 会话列表显示标题、工具、时间、消息数和 token 用量；全局搜索覆盖标题、消息正文与工具入参/结果，显示匹配字段和消息序号，可清除搜索
- 会话内查找（`ui.Primary+F`）：高亮匹配，上一个/下一个跳转与计数
- 转录展示用户/助手文本、思考、工具调用、文件 diff、子代理，可按类型（用户/助手/思考/工具/元信息/系统）显隐，偏好自动记忆；工具调用可展开详情，子代理对话可单独加载查看
- 右键会话可复制会话 ID 或恢复命令；不同工具的恢复命令自动适配（`claude --resume`、`codex resume`、`gemini --resume`、`qwen --resume`，并带上会话的 `cd` 工作目录）
- 「大纲与用量」抽屉展示 token 用量分项统计与消息大纲，点击可跳转到对应消息
- 记住上次会话、分栏宽度、项目/工具筛选和类型显隐，重启自动恢复；会话索引按文件 mtime/size 缓存到 `history-index.json`

### 工具箱

左侧工具列表（可拖动排序、可拖拽调宽），右侧为工具内容。

- Base64 编解码：编码 / 解码 / 变体解码（清除末尾 `=` 后把最后两位移到开头再解码）
- 中国身份证生成：省市区联动、性别、出生日期、生成数量（1–500，默认 北京市/海淀区、男、今天、10 个），支持复制单个或全部
- 通用信息：多行 ID 转 SQL IN 条件（支持换行、空格或逗号分隔）、去除空格、逗号分隔转换（英文/中文逗号）、复制结果，以及按当前时间（年月日_时）生成数据表备份 SQL

## 目录结构

```
cmd/
  toolpocket/   合并版入口（ToolPocket.app）
  ignite/          Ignite 独立 App 入口
  vivaapi/         VivaAPI 独立 App 入口
  pdma/            Pdma 独立 App 入口
  history/         AI 历史独立 App 入口
internal/
  appdir/          统一的数据目录解析与旧数据迁移
  ignite/          Ignite 实现（独立入口 Run() 与供套件嵌入的 New()/View() 共用同一份代码）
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

独立 App 与合并版共用同一套数据。macOS 下优先放在 iCloud Drive 的 `~/Library/Mobile Documents/com~apple~CloudDocs/ToolPocket/`；iCloud 不可用或其他平台（Windows / Linux）回退到 `os.UserConfigDir()` 下的 `ToolPocket/`（Windows 为 `%AppData%\ToolPocket`，Linux 为 `~/.config/ToolPocket`）。首次启动会自动把旧版 `PangVivaSuite/` 目录里的数据复制过来（旧目录保留，新目录已有文件不覆盖）：

- `vivaapi/workspace.json`：VivaAPI 工作区（首次启动自动从旧 `VivaAPI/workspace.json` 复制）
- `ignite/`：Ignite 的 `services.json`、`ui.json`（首次启动自动从 `~/.svc` 复制；可用环境变量 `SVC_HOME` 覆盖目录）
- `history.json`：AI 历史页偏好（上次会话、分栏宽度、项目/工具筛选）
- `history-index.json`：会话索引缓存（按文件 mtime/size 复用）
- `settings.json`：合并版上次所在标签
- `toolbox.json`：工具箱的工具顺序与左侧栏宽度
- `pdma-files.json`：Pdma 最近打开的文件列表

VivaAPI 中标为「保密」的变量值不写入工作区，只存放本机 `os.UserConfigDir()` 下的 `VivaAPI/`（macOS 为 `~/Library/Application Support/VivaAPI/`，Windows 为 `%AppData%\VivaAPI`，Linux 为 `~/.config/VivaAPI`；`secrets.key` 与 `secrets.vault`）。

## 运行与打包

```sh
go tool viva dev ./cmd/toolpocket          # 热重载运行合并版；独立版换成 ./cmd/ignite 等
go vet ./... && go tool viva vet && go test ./...

go tool viva package -C cmd/toolpocket     # build/ToolPocket.app
go tool viva package -C cmd/ignite         # build/Ignite.app
go tool viva package -C cmd/vivaapi        # build/VivaAPI.app
go tool viva package -C cmd/pdma           # build/Pdma.app
go tool viva package -C cmd/history        # build/AI 历史.app

scripts/package.sh all                     # 一次打包全部
scripts/package.sh ignite                  # 只打包指定 App（suite/ignite/vivaapi/pdma/history）

# 跨平台打包（默认 target 为当前系统；macOS 默认 .app）
go tool viva package -C cmd/ignite --target windows --format zip    # Windows 安装包/zip（nsis/zip）
go tool viva package -C cmd/ignite --target linux --format tar.gz   # Linux 包（tar.gz/deb/rpm 等）
```

## 平台兼容

主开发和发布环境是 macOS（`viva package` 默认产出 `.app`）。各模块的平台相关点检查如下：

- **已兼容 Windows 的部分**
  - Ignite 端口检查：占用查询、运行中端口探测、结束占用进程在 macOS / Linux（`lsof`、`ps`、`SIGTERM`/`SIGKILL`）与 Windows（`netstat`、`tasklist`、`taskkill`、Toolhelp32 进程树）都有对应实现，见上文 Ignite 小节
  - VivaAPI（HTTP 请求用 Go `net/http`，JS 脚本用纯 Go 引擎）、Pdma（`.pdma.json` 读写）、AI 历史（本地文件解析）、工具箱（纯计算）与合并版页面**不调用任何外部命令**；文件对话框、剪贴板、系统主题监听、揭示文件均由 Viva 的跨平台 API 提供
- **数据目录**：macOS 且启用 iCloud Drive 时使用 `~/Library/Mobile Documents/com~apple~CloudDocs/ToolPocket/`；其他平台（或无 iCloud）回退到 `os.UserConfigDir()/ToolPocket`（Windows `%AppData%\ToolPocket`，Linux `~/.config/ToolPocket`）。`appdir.go` 与 `secrets.go` 中 `~/Library/Application Support` 的写法仅是 `os.UserConfigDir()` 失败时的 macOS 遗留兜底
- **VivaAPI 保密值**：同样基于 `os.UserConfigDir()`（Windows `%AppData%\VivaAPI`），不访问系统钥匙串
- **AI 历史恢复命令**：生成的恢复命令是 POSIX shell 形式（`cd '…' && claude --resume …`），Windows 下复制后需按 PowerShell/cmd 语法调整
- **VivaAPI cURL 导出**：「复制为 cURL」与「实际请求」生成的 cURL 命令使用 POSIX shell 单引号与 `\` 续行，Windows 下建议在 Git Bash / WSL 中执行，或自行改为 PowerShell 语法
- **快捷键提示**：快捷键绑定使用 `ui.Primary`（macOS 为 ⌘，Windows/Linux 为 Ctrl），功能跨平台；但部分界面提示文案写死了 `⌘`（VivaAPI：`internal/vivaapi/sidebar.go`、`request_pane.go`、`topbar.go`；Pdma：`internal/pdmaner/view.go`、`model.go`；AI 历史：`internal/history/view.go`；以及本文档和 `docs/VivaAPI.md` 的快捷键说明），Windows 下仅文案不准确
- **打包**：`scripts/package.sh` 是 POSIX sh 脚本；`cmd/<app>/viva.toml` 的 `[mac]` 段是 macOS bundle 配置；Windows / Linux 包用 `go tool viva package --target windows|linux`（见上节）
- **Ignite 其余 macOS 专属点（尚未适配 Windows）**
  - 系统通知：`osascript`（`defaultNotify`）
  - 打开浏览器 / 文件 / IDEA：`/usr/bin/open`、`/Applications/IntelliJ IDEA*.app`
  - 可执行文件查找：`mvn`、`npm` 优先查 `/opt/homebrew/bin`、`/usr/local/bin`、`~/.nvm`、`~/.volta`；启动环境的 `PATH` 按 Unix 冒号规则拼接
  - JDK 扫描：`/Library/Java/JavaVirtualMachines` 与 `~/Library/Java/JavaVirtualMachines`
  - 工程根目录默认 `~/IdeaProjects`

## 快捷键

以下以 macOS 为准（`ui.Primary` 在 Windows / Linux 上对应 Ctrl）：

- 合并版：`⌘1` Ignite、`⌘2` VivaAPI、`⌘3` Pdma、`⌘4` AI 历史、`⌘5` 工具箱
- AI 历史页：`⌘F` 会话内查找
- Pdma：`⌘Z` 撤回
- VivaAPI：`⌘↵` 发送、`⌘N` 新建接口、`⌘W` 关闭标签、`⌘F` 搜索接口、`Esc` 取消请求
