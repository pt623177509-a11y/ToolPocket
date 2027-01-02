<p align="center">
  <img src="./assets/icons/toolpocket.png" alt="ToolPocket" width="128" />
</p>

<h1 align="center">ToolPocket</h1>

<p align="center">
  把六个开发工具放进一个更轻、更快、原生绘制的桌面 App。
</p>

<p align="center">
  <a href="docs/VivaAPI.md">VivaAPI 文档</a> · <a href="AGENTS.md">界面开发说明</a>
</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white" />
  <img alt="Viva" src="https://img.shields.io/badge/Viva-0.7.1-6e40c9" />
  <img alt="No WebView" src="https://img.shields.io/badge/Runtime-No%20WebView-555" />
  <img alt="Platforms" src="https://img.shields.io/badge/Platforms-macOS%20%7C%20Windows%20%7C%20Linux-555" />
</p>

## 概述

ToolPocket 是基于 [Viva](https://github.com/vivaui/viva) 构建的原生桌面工具箱：界面全部由 Go 声明，并直接调用系统窗口与 GPU 接口绘制（macOS 用 Metal，Windows 用 Direct3D 11，Linux 用 Vulkan），不使用 WebView，不打包浏览器或运行时。交付物就是一个 Go 程序。

它把 **Ignite、VivaAPI、Pdma、AI 历史、Elk、工具箱** 六个开发工具集中在同一个窗口中，用顶部标签切换；Ignite、VivaAPI、Pdma、AI 历史、Elk 也能各自打包成独立 App。所有页面共享同一套浅/深色主题、圆角岛屿卡片分栏和系统托盘，切换标签会保留各页状态，重启后恢复上次所在的位置。

## 应用

### Ignite

本地微服务启动器。

- 扫描 Spring / npm 服务，一键启动与停止；停止时清理整个进程树
- 编译模式自动判断源码变更（`auto` / 编译并启动 / 直接启动）；自动识别本地依赖模块（同工程或同级目录下被当前服务依赖的独立 Maven 公共工程），也支持在编辑服务中手动添加；编译前按顺序 `mvn install` 这些依赖模块，避免使用本地仓库中的旧 jar
- 启动后持续做可用性检查：自动从本地网关配置（Zuul / Spring Cloud Gateway 路由）和服务接口映射中识别经网关的检查 URL，也可在编辑服务中手动填写 URL（手动优先）；探测通过显示「可用」，失败显示「接口异常」及 HTTP 状态与异常信息；识别不到网关路由时只检查服务自身 `/actuator/health` 并显示「健康（未检测接口）」（Nacos 已注册不再等同于接口可用）
- 按分组、文件夹管理服务，支持拖动排序，以及分组/文件夹的批量启动、停止、重启（左侧文件夹行与中间服务栏的文件夹分组标题右侧都有批量操作按钮）
- 退出时默认保留运行中的服务：关闭 Ignite 或退出 ToolPocket 后服务进程继续运行并写日志；再次打开 Ignite 会自动识别这些服务，显示为运行中并恢复控制台日志、继续跟随新输出。可在设置 → Ignite 关闭「退出时保留服务运行」
- 端口检测与占用查看
  - 启动前检查端口占用，冲突时列出占用进程（PID、命令），确认后结束占用进程再启动
  - 「检查端口」按钮查看占用详情，可单独结束占用进程（先优雅终止，3 秒内未退出则强杀）
  - 服务运行时持续探测其进程树监听的 TCP 端口（启动阶段 600ms 轮询，稳定后 3s）
  - macOS / Linux 使用 `lsof` 与 `ps`；Windows 使用 `netstat`、`tasklist`、`taskkill` 与 Toolhelp32 进程树快照
- 日志与 SQL 查看
- 记住窗口位置与大小、展开状态、选中服务、筛选条件、分组顺序、侧栏宽度等界面状态
- 默认工程根目录为 `~/IdeaProjects`，可用环境变量 `IGNITE_PROJECTS_ROOT` 覆盖，或在导入界面点「选择目录」

### VivaAPI

本地 API 调试工具（参考 Apifox / Postman）。

- 多项目、模块与接口树（目录与下级接口带层级引导线，方法徽标显示首字母），多标签请求/响应区（标签按标题自适应宽度并自动折行）；标签支持固定、关闭其他、关闭左右侧、多开用例
- 快捷调用：左侧栏最上方的入口，是一个项目级的临时接口工作台（不占正式模块位、不参与模块菜单/排序/导出）；每次点入口都会自动打开一个空白接口（「未命名接口」）的编辑页，编辑保存前只是草稿——不显示在接口树里、不写入工作区文件，未保存就离开会自动丢弃；编辑（如填写 URL）后才正式进入快捷调用列表。也可再点「＋接口」随手试，请求右键「移到模块」可选目标模块（或它的文件夹），挪过去即成为正式接口；工作区文件里按项目存 `quick` 字段，项目 JSON 导入导出不带它
- 参数、请求头、多种请求体（JSON / 文本 / XML / HTML / 表单 / 文件上传 / 二进制）、认证继承（Bearer / Basic / API Key）
- 路径参数：接口路径中的 `{{name}}`（如 `/api/supInfo/info/{{supId}}`）自动识别为路径参数，在「参数」页签的路径参数表中填写值，发送/预览时替换到接口路径（未填写时仍按环境/全局变量解析）
- 接口用例、前置/后置操作（变量设置、断言、提取、JavaScript 脚本）
- 多环境与全局变量、`{{var}}` 替换、动态变量；标为「保密」的值使用本机 AES-256-GCM 加密存储，不写入工作区
- 响应美化与语法高亮、原始响应、响应头、Cookies、实际请求、断言/提取/测试结果，支持图片预览、复制与保存；detailMessage Base64 解码面板支持拖选复制
- 历史记录、cURL / Postman / 项目 JSON 导入导出、可复制的 cURL 命令
- 右侧工作区对齐 Reva：请求区 参数/请求头/请求体/认证/脚本/设置 分区、上下/左右布局切换、发送前请求预览；响应区 美化/原始/预览、JSON/XML 折叠、正文查找、JSONPath 筛选、Timeline/Trace/对比基准/失败诊断；支持 SSE、WebSocket、GraphQL 协议
- 传输与脚本：请求级超时/重定向/TLS/代理覆盖、临时 Cookie 会话、持久 Cookie 与按主机 mTLS 客户端证书（本机 0600 存储）、跨域重定向剥离凭据；脚本沙箱支持完整 pm 作用域、`pm.sendRequest`、`pm.visualizer`、`pm.vault` 与 require 内置库（lodash、crypto-js、jsonpath、handlebars 等）
- 导入导出与快捷键：OpenAPI/Swagger、Postman v2.0/v2.1、HAR、cURL 统一导入审查（兼容提示确认、新建模块或追加）；导出脱敏分享副本；`⌘K` 快速打开、`⌘T`/`⌘⇧T`/`Ctrl+Tab`/`⌘,`、`⌘F` 情境化正文查找
- 完整功能说明见 [docs/VivaAPI.md](docs/VivaAPI.md)

### Pdma

查看和维护 `.pdma.json`（4.x）数据库模型文件，参考 [PDManer](https://gitee.com/robergroup/pdmaner)。

- 顶部操作：打开文件对话框、新建空白模型（PDManer 4.7 模板）、撤回（`⌘Z` / `Ctrl+Z`）、保存、另存为，以及文件名、保存状态和错误提示
- 三栏布局
  - 左侧文件列表：可拖动排序，只显示去掉 `.pdma.json` / `.chr.json` 后缀的文件名；鼠标悬浮文件名显示完整路径
  - 中间分类列表：数据表 / 逻辑实体 / 多表透视 / 关系图 / 数据字典 / 域，可滚动、拖拽调宽、分类可折叠；支持表名与字段模糊搜索，数据表可切换「主题域模式」分组
  - 右侧多标签详情：含「概览」页（项目版本、文件信息、数据库名、创建/更新时间、统计）
- 数据表、字段、数据字典及其选项、域支持新增、编辑、删除（删除前需二次确认，可撤回）；数据表可复制；逻辑实体、多表透视只读展示
- 关系图在右侧以画布展示：按 `.pdma.json` 中记录的坐标绘制数据表 / 逻辑实体节点（表名、`PK`/`FK` 标记、字段代码 / 名称 / 类型，隐藏 `hideInGraph` 字段，放不下的字段以「…」提示）和关系连线（`1:n` 等基数标记、自定义关系标签、分组框、备注与思维导图节点）；滚轮缩放、拖动空白平移，工具栏提供「适应画布」「缩小」「放大」「原始比例」；缩得很小时字段文字与基数标记让位给占位条，避免遮挡；编辑或撤回后关系图随之刷新
- 关系图支持编辑并随模型保存：中间栏「新建关系图」创建空白图，详情顶部可直接修改名称、代码、注释，「删除关系图」需二次确认且可撤回；工具栏「添加表」从数据表 / 逻辑实体中搜索添加节点，「添加关系」选择源表 / 源字段、目标表 / 目标字段与关系类型（`1:n`/`n:1`/`1:1`）生成连线；画布上拖动表节点调整位置（`position` 随保存写回），单击表节点或关系线选中，选中栏可打开数据表 / 修改关系类型 / 删除节点（同时移除相连关系）或删除关系线，双击表节点打开对应数据表 / 逻辑实体标签页；关系图里未改动的坐标、尺寸、顶点与未知字段（连线样式、标签位置、端口、分组等）原样保留写回
- 表详情可维护表名、表显示名、表注释，并以单行一字段的表格维护字段；字段列表支持按字段代码/名称模糊筛选（逻辑实体、多表透视的只读字段列表同样支持）；中间栏「搜索字段」或右侧字段名称搜索命中字段时，右侧详情中对应字段行会以皮肤主色高亮并自动滚动到首个匹配字段；表头列宽和中间栏宽度都可拖动调整；未编辑字段原样写回
- 标签页支持固定/取消固定、关闭、关闭其他、关闭左侧、关闭右侧、关闭全部（右键菜单）
- 记住上次打开的文件、每个文件的标签页会话（含固定状态与当前标签）、栏宽和字段列宽；切换文件后再切回会恢复该文件之前打开的标签，固定标签保持固定

### AI 历史

只读浏览本机多个 AI 编程工具的历史会话：Claude Code（`~/.claude/projects`）、Codex（`~/.codex/sessions`）、Gemini CLI（`~/.gemini/tmp`）、Qwen Code（`~/.qwen/tmp`）。

- 三栏布局：项目列表 → 会话列表（支持标题与消息内容模糊搜索）→ 对话详情；顶部「刷新」重新扫描各工具历史
- 项目按工作目录合并，同一目录下不同工具的会话放在同一个项目里；每个会话、搜索结果和详情都带对应工具的颜色图标标签
- 左侧按 AI 工具过滤会话（全部 / Claude Code / Codex / Gemini CLI / Qwen Code，带各工具会话数）；点击项目筛选该项目的会话
- 会话列表显示标题、工具、时间、消息数和 token 用量；全局搜索覆盖标题与用户/助手消息内容，忽略大小写，支持空格分隔的多关键词模糊匹配（所有关键词均需命中），显示匹配角色和消息序号
- 会话内查找（`⌘F` / `Ctrl+F`）：高亮匹配、上一个/下一个跳转与计数
- 转录展示用户/助手文本、思考、工具调用、文件 diff、子代理，可按类型显隐并自动记忆偏好；工具调用可展开详情，子代理对话可单独加载查看
- 右键会话可复制会话 ID 或恢复命令；不同工具的恢复命令自动适配（`claude --resume`、`codex resume`、`gemini --resume`、`qwen --resume`，并带上会话的 `cd` 工作目录）
- 「大纲与用量」抽屉展示 token 用量分项统计和消息大纲，点击可跳转到对应消息
- 记住上次会话、分栏宽度、项目/工具筛选和类型显隐；会话索引按文件 mtime/size 缓存到 `history-index.json`，打开页面时先用索引缓存立即显示上次的列表，同时在后台增量扫描更新；全局搜索所用的用户/助手消息文本按需缓存到压缩文件 `history-index.json.search.gz`（首次搜索或会话文件变化时才构建/更新，不占用页面加载时间），搜索只在内存中扫描缓存；最近打开的会话解析结果短暂保留在内存，切回时无需重新解析

### Elk

通过 Kibana REST API 查看 ELK 日志的原生界面，不嵌入 Kibana 网页。

- 多个 ELK 连接在顶部下拉切换，连接、默认查询和数据视图的备注与分组保存在 `elk.json`，密码按 SM4 加密保存
- 打开页面时先用本地缓存 `elk-cache.json` 立即显示上次的数据视图列表，并按上次的字段元数据立即发起查询，同时在后台并行刷新 Kibana 版本与数据视图列表；数据视图列表自带字段定义时直接复用，切换数据视图不再逐个等待字段接口；日志结果列表只布局可见行，高亮范围在结果到达时预先计算，日志量大时打开和滚动仍然流畅；结果总数统计到 10000 条为止（超出显示 `10000+`），避免超大索引的精确计数开销
- 左侧数据视图按分组展示：可手动分组、填写备注名称，配置仓库目录后按 `spring.application.name` 自动匹配项目分组，匹配不到的归入「未定义」；分组和数据视图都可拖动排序
- 关键字搜索（默认 message 字段，支持 `field:value`）；时间范围可选最近 15 分钟 / 1 小时 / 4 小时 / 当日 / 24 小时 / 7 天 / 30 天 / 全部时间，「当日」为本机时区的今天零点至今
- 结构化过滤条件（等于 / 不等于 / 包含 / 存在）始终展开的编辑行添加，默认「包含」；每条条件可勾选启用或停用、编辑、移除，修改后立即重新查询；当前数据视图、时间范围、搜索字段和过滤条件可保存为默认
- 结果列表分页浏览，日志消息与详情面板中以当前皮肤主色高亮显示本次查询命中的关键字（关键字与启用的等于/包含过滤值，不区分大小写，忽略已停用、排除、存在类条件）；右键可查看日志详情、复制日志内容、查看周围文档；详情面板的文本可选中复制
- 周围文档以所选日志为中心显示前后各 N 条（1–50，默认 5），查看时忽略时间范围、关键字和过滤条件，退出后恢复原来的列表

### 工具箱

左侧工具列表（可拖动排序、可拖拽调宽），右侧为工具内容。

- **Base64 编解码**：编码 / 解码 / 变体解码（清除末尾 `=` 后把最后两位移到开头再解码）
- **中国身份证生成**：省市区联动、性别、出生日期、生成数量（1–500，默认北京市/海淀区、男、今天、10 个），支持复制单个或全部
- **通用信息**：多行 ID 转 SQL IN 条件（支持换行、空格或逗号分隔）、去除空格、逗号分隔转换（英文/中文逗号）、复制结果，以及按当前时间（年月日_时）生成数据表备份 SQL
- **堡垒机连接状态**（仅 macOS，Windows 见 [docs/windows-todo.md](docs/windows-todo.md)）：查看 OperationsClient 登录账号与 `gmcli` 是否运行、每个 `usmsso` 会话（账号、端口、PID、进程存活、端口监听、`tnsnames.ora` 是否同步）、最新注入 DBeaver 的会话与 shim 最近一次决策；显示 DBeaver 入口当前会打开哪个客户端（DBX / DataGrip / 原始 DBeaver），可切换 `~/.bastion_tns/client`（下次堡垒机会话生效）。数据在进入工具或点击「刷新」时采集
  - 「初始化」把一台普通 DBeaver 接进堡垒机：按内嵌脚本安装 `~/bin/bastion-shim`、`~/bin/bastion2datagrip`、`~/bin/bastion2dbx`（`{{HOME}}` 按当前用户填入），创建 `~/.bastion_tns/sessions`，把 `DBeaver.app/Contents/MacOS/dbeaver` 换成指向 shim 的 stub 并把原二进制改名为 `dbeaver.orig`；已有的不同内容脚本会先备份为 `<文件>.bak-时间戳`，重复执行无副作用。执行步骤显示在页面顶部「最近一次初始化」

## 通用能力

| | |
| --- | --- |
| **界面** | 浅/深色主题与 7 套皮肤（经典、Linear、Vercel、GitHub、Stripe、Supabase、Cursor，每套含浅/深色与圆角、间距、阴影、字号造型），圆角岛屿卡片分栏，统一的列表悬停与恢复动效 |
| **合并版** | 顶部标签切换六个工具，标签可鼠标拖动排序并记住顺序；切换标签保留各页状态 |
| **托盘与设置** | 系统托盘图标与菜单、设置面板（主题、皮肤、点击托盘图标行为、关闭主窗口行为、快速窗口显示的工具）；皮肤在「基本」页选择并保存到共享设置，合并版与独立 App 共用 |
| **快捷键** | 可配置的窗口全局快捷键（打开主窗口或快速窗口，默认 `⌘⇧X` / `Ctrl+Shift+X`）与关闭窗口快捷键（默认 `⌘W` / `Ctrl+W`，优先关闭当前标签）；在设置「快捷键」页管理 |
| **状态恢复** | 各工具记住上次的标签、文件、筛选条件、栏宽、分栏宽度等界面状态 |
| **轻量运行** | 原生 GPU 绘制，无 WebView；界面由事件驱动重绘，空闲时没有帧循环 |

### 皮肤

新皮肤的设计语言来自 [VoltAgent/awesome-design-md](https://github.com/VoltAgent/awesome-design-md)：每个皮肤的颜色取自对应 `DESIGN.md` 色板并映射为语义 token，同时定义圆角、岛屿间距、阴影强度与控件字号/密度等造型参数；原设计只描述单一外观模式的皮肤，另一套浅/深配色按同一色系推导。用到的设计文档保存在 `internal/skin/designs/`，皮肤定义在 `internal/skin/palettes.go`，可按同一结构继续扩展新皮肤。

## 平台

主开发和发布环境是 macOS；同时支持 Windows 和 Linux。

| 平台 | 说明 | 打包方式 |
| --- | --- | --- |
| macOS | 主要开发与测试环境，默认产出 `.app` | `scripts/package.sh <app>` / `go tool viva package -C cmd/<app>` |
| Windows | 无控制台窗口的 GUI 可执行文件，图标与版本资源自动嵌入 | `window-build.bat` 或 `go tool viva package --target windows` |
| Linux | 通过 Viva 原生窗口与 GPU 接口运行 | `go tool viva package --target linux` |

平台相关实现：

- **Ignite**：Windows 下通过 `netstat`、`tasklist`、`taskkill`、Toolhelp32 查询端口与结束进程树；`mvn`/`npm` 支持 `MAVEN_HOME`、`M2_HOME`、`NVM_*`、Chocolatey、Scoop、Program Files 等常见位置；JDK 扫描覆盖 Oracle、Adoptium、Microsoft、Zulu、Corretto、BellSoft、`JAVA_HOME`、`~/.jdks`；`.cmd`/`.bat` 通过 `cmd.exe /d /s /c` 启动
- **AI 历史**：读取 Windows 用户目录下的 Claude Code、Codex、Gemini CLI、Qwen Code 历史；恢复命令生成 PowerShell `Set-Location -LiteralPath '…' -ErrorAction Stop; … --resume '…'`
- **VivaAPI**：HTTP 请求使用 Go `net/http`，JavaScript 脚本使用纯 Go 引擎；cURL 导入支持 `curl ` 与 `curl.exe `，导出按平台生成 POSIX shell 或 PowerShell 语法
- **Pdma / 工具箱**：`.pdma.json` 读写与纯计算，不依赖外部命令；堡垒机连接状态工具仅 macOS 可用，其它平台显示提示
- **Elk**：通过 HTTP 访问 Kibana REST API，配置与查询不依赖平台特性
- **快捷键提示**：绑定使用 `ui.Primary`（macOS 为 `⌘`，Windows / Linux 为 `Ctrl`），界面提示按系统显示

## 快速开始

要求 Go 1.26 或更新；Viva 作为 Go 工具依赖由 `go tool viva` 调用。

```sh
# 热重载运行合并版（独立版换成 ./cmd/ignite、./cmd/vivaapi、./cmd/pdma、./cmd/history、./cmd/elk）
go tool viva dev ./cmd/toolpocket

# 静态检查与测试
go vet ./... && go tool viva vet && go test ./...
```

## 从源代码构建

```sh
# 打包单个 App（输出到 build/）
go tool viva package -C cmd/toolpocket     # build/ToolPocket.app
go tool viva package -C cmd/ignite         # build/Ignite.app
go tool viva package -C cmd/vivaapi        # build/VivaAPI.app
go tool viva package -C cmd/pdma           # build/Pdma.app
go tool viva package -C cmd/history        # build/AI 历史.app
go tool viva package -C cmd/elk            # build/Elk.app

# macOS / POSIX 一键打包
scripts/package.sh all                     # 打包全部 App
scripts/package.sh ignite                  # 只打包指定 App（suite / ignite / vivaapi / pdma / history / elk）
scripts/package.sh suite --sign-identity "Ignite Local Sign"   # 本地固定签名，避免重装后重复授权

# Windows 本地直接编译为无控制台窗口、带应用图标的 GUI 可执行文件（输出到 build\）
window-build.bat                           # 默认构建合并版 build\toolpocket.exe
window-build.bat all                       # 一次构建全部
window-build.bat ignite                    # 只构建指定 App（toolpocket / suite / ignite / vivaapi / pdma / history）
# 等价手动命令：
go build -ldflags "-H=windowsgui" -o build\toolpocket.exe ./cmd/toolpocket

# 跨平台打包（默认 target 为当前系统；macOS 默认 .app）
go tool viva package -C cmd/ignite --target windows --format zip    # Windows 安装包/zip（nsis/zip）
go tool viva package -C cmd/ignite --target linux --format tar.gz   # Linux 包（tar.gz/deb/rpm 等）
```

每个 `cmd/<app>/viva.toml` 定义对应 App 的名称、Bundle ID、图标，统一输出到根目录 `build/`。

## 开发

界面遵循 Viva 的声明式页面模型：页面是读取模型的普通 Go 函数，布局由 `ui` 元素描述，状态留在模型中，界面测试用 `app.NewDriver` 在无窗口环境下驱动真实绘制、路由与焦点规则。详细约定见 [AGENTS.md](AGENTS.md)。

协作与沉淀文件：[CLAUDE.md](CLAUDE.md)（入口，加载 `AGENTS.md` 与 `LESSONS.md`）、[LESSONS.md](LESSONS.md)（复盘教训：规则 → 原因 → 证据，同一条在 3 个不同日期重复出现就升格）、[docs/code-standards.md](docs/code-standards.md)（必须遵守的代码规范与交付流程）、[docs/subsystems/README.md](docs/subsystems/README.md)（各子系统职责、源码入口与文档）。

```sh
gofmt -w ./*.go && go vet ./... && go tool viva vet
go test ./... -count=1
```

## 快捷键

`⌘` 在 Windows / Linux 上对应 `Ctrl`。

| 场景 | macOS | Windows / Linux | 作用 |
| --- | --- | --- | --- |
| 合并版 | `⌘1`–`⌘6` | `Ctrl+1`–`Ctrl+6` | 按当前标签顺序切换 Ignite / VivaAPI / Pdma / AI 历史 / Elk / 工具箱 |
| AI 历史 | `⌘F` | `Ctrl+F` | 会话内查找 |
| Pdma | `⌘Z` | `Ctrl+Z` | 撤回上一操作 |
| VivaAPI | `⌘↵` | `Ctrl+Enter` | 发送请求 |
| VivaAPI | `⌘N` | `Ctrl+N` | 新建接口 |
| VivaAPI | `⌘W` | `Ctrl+W` | 关闭当前标签 |
| VivaAPI | `⌘F` | `Ctrl+F` | 搜索接口 |
| VivaAPI | `Esc` | `Esc` | 取消请求 |

## 数据位置

独立 App 与合并版共用同一套数据。macOS 下优先放在 iCloud Drive 的 `~/Library/Mobile Documents/com~apple~CloudDocs/ToolPocket/`；iCloud 不可用或其他平台（Windows / Linux）回退到 `os.UserConfigDir()` 下的 `ToolPocket/`（Windows 为 `%AppData%\ToolPocket`，Linux 为 `~/.config/ToolPocket`）。首次启动会自动把旧版 `PangVivaSuite/` 目录里的数据复制过来（旧目录保留，新目录已有文件不覆盖）：

| 文件 / 目录 | 内容 |
| --- | --- |
| `vivaapi/workspace.json` | VivaAPI 工作区（首次启动自动从旧 `VivaAPI/workspace.json` 复制） |
| `ignite/` | Ignite 的 `services.json`、`ui.json`、`running.json`（退出时保留的运行中服务进程记录）与 `logs/`（首次启动自动从 `~/.svc` 复制；可用环境变量 `SVC_HOME` 覆盖目录） |
| `history.json` | AI 历史页偏好（上次会话、分栏宽度、项目/工具筛选） |
| `history-index.json` | 会话索引缓存（按文件 mtime/size 复用） |
| `settings.json` | 合并版上次所在标签、标签顺序、主题、托盘与快捷键设置等 |
| `toolbox.json` | 工具箱的工具顺序与左侧栏宽度 |
| `pdma-files.json` | Pdma 最近打开的文件列表、各文件标签页会话（含固定状态）、栏宽与字段列宽 |
| `elk.json` | Elk 的连接（密码 SM4 加密）、默认查询与过滤条件、数据视图备注、分组与排序 |
| `elk-cache.json` | Elk 数据视图列表与字段元数据的本地缓存（加速打开与切换数据视图，后台自动刷新） |

VivaAPI 中标为「保密」的变量值不写入工作区，只存放在本机 `os.UserConfigDir()` 下的 `VivaAPI/`（macOS 为 `~/Library/Application Support/VivaAPI/`，Windows 为 `%AppData%\VivaAPI`，Linux 为 `~/.config/VivaAPI`；`secrets.key` 与 `secrets.vault`）。

## 项目结构

```
cmd/
  toolpocket/   合并版入口（ToolPocket.app）
  ignite/        Ignite 独立 App 入口
  vivaapi/       VivaAPI 独立 App 入口
  pdma/          Pdma 独立 App 入口
  history/       AI 历史独立 App 入口
  elk/           Elk 独立 App 入口
internal/
  appconfig/     合并版与独立 App 共享的设置
  appdir/        统一的数据目录解析与旧数据迁移
  ignite/        Ignite 实现（独立入口 Run() 与套件嵌入的 New()/View() 共用同一份代码）
  vivaapi/       VivaAPI 实现
  history/       AI 历史实现
  elk/           Elk 实现（Kibana REST 客户端、查询与界面）
  pdmaner/       Pdma 实现（.pdma.json 读写与实体/字段/字典/域编辑，含 4.7 空白模板）
  toolbox/       工具箱实现（Base64 编解码、身份证生成、通用信息、堡垒机连接状态，含嵌入的 regions.json 行政区划数据）
  httpclient/    共享 HTTP 客户端
  importer/      cURL / Postman 等项目导入
  script/        JavaScript 脚本引擎与数据替换
  store/         VivaAPI 工作区数据模型与持久化
  tray/          系统托盘、设置面板、快速窗口与全局快捷键
  uistyle/       跨 App 共享的界面样式与悬停动效
  modkey/        跨平台修饰键处理
assets/
  icons/         各 App 图标（toolpocket / ignite / vivaapi / pdma / claude-history / elk）
docs/
  VivaAPI.md     VivaAPI 模块完整功能说明
  code-standards.md  代码规范、验证、文档与交付流程
  subsystems/    子系统参考（职责、源码入口、文档与验证）
scripts/
  package.sh     macOS / POSIX 一键打包脚本
  winpatch/      Windows .exe 图标与版本资源嵌入工具（供 window-build.bat 调用）
window-build.bat Windows 一键编译脚本（无控制台窗口 + 自动嵌入应用图标，输出到 build\）
```

## 相关项目

- [Viva](https://github.com/vivaui/viva)：Go 原生 GPU 桌面框架，ToolPocket 的界面和打包基础
- [PDManer](https://gitee.com/robergroup/pdmaner)：Pdma 的文件格式与交互参考
- [Apifox](https://apifox.com/) / [Postman](https://www.postman.com/)：VivaAPI 的交互与导入导出格式参考
