# VivaAPI

用 [Viva](https://atomgit.com/t8y2/viva)（Go 原生 GPU 桌面框架，无 WebView）写的本地 API 调试工具，参考 Apifox / Postman。

> 本文是 VivaAPI 模块的功能说明；代码已并入 ToolPocket 仓库的 `internal/vivaapi/`，独立入口在 `cmd/vivaapi/`。

## 运行与打包

```sh
go tool viva dev ./cmd/vivaapi           # 热重载运行（在 ToolPocket 根目录执行）
go test ./...                            # 单元测试 + 无头界面测试
go tool viva package -C cmd/vivaapi      # 生成 build/VivaAPI.app
# 跨平台打包：--target windows --format zip（或 nsis）、--target linux --format tar.gz（或 deb 等）
# 一次打包全部 App：scripts/package.sh all
```

## 功能

- 界面采用浅/深色圆角岛屿分栏（模块栏、接口栏、标签栏、请求区、响应区各自为独立圆角卡片）
- 多项目：左栏顶部「项目」选择器切换/新建/重命名/上移下移/删除项目；每个项目独立维护模块、打开的标签和当前标签，切换项目后最左模块列表、中间接口树与标签栏一并切换
- 最左模块栏最上方是「快捷调用」入口，下面是模块列表（以完整模块名显示，可滚动、右键菜单、底部「＋ 新建模块」；模块管理菜单在「模块」标题栏的 ⋯ 按钮）+ 中间接口树（文件夹可嵌套、搜索、右键菜单、拖拽排序与拖入文件夹，拖到底部区域可移回模块根目录；目录与下级接口带层级引导线，方法徽标只显示首字母）+ 右侧多标签请求/响应区
- 标题栏「当前模块」菜单：切换、新建、重命名、上移/下移、导出 Postman JSON、删除模块
- 快捷调用：最左模块栏**最上面**的独立入口（不在模块列表里），是项目级的临时接口工作台。每次点击入口都会自动打开一个空白接口（依次命名「未命名接口」「未命名接口 2」…）的编辑页，但它只是未保存的草稿：不显示在接口树里、不写入工作区文件、也不进入撤销记录；只有编辑（填写 URL、改方法等）后才正式保存进快捷调用列表，未编辑就离开（切到其他模块/接口/项目等）会自动丢弃并关闭标签。接口树显示这里的临时接口，也可再点「＋接口」新建随手试（没有文件夹）；接口右键菜单多出「移到模块」子菜单，列出各模块及其文件夹，选中后该接口立即挪成那个模块/文件夹下的正式接口（`Project.Quick` → `Module.Items`，提示「已移到模块」）。快捷调用本身不参与模块的排序、删除、认证/前置URL设置与导出，`Project.Quick` 只落工作区文件，项目 JSON 导出/导入不带它；旧工作区没有该字段时按无处理，首次点击入口才创建
- 参数 / 请求头表格带表头与斑马纹，支持类型列；JSON「结构」视图带字段名列与对齐的操作列
- 路径参数：接口路径中的 `{{name}}`（如 `/api/supInfo/info/{{supId}}`）自动识别为路径参数并显示在「参数」页签的路径参数表中；表中填写值后，发送与请求预览时把值替换到接口路径，未填写时按环境/全局变量解析，路径之外的查询串不受影响
- 参数与请求头支持数据类型维护（字符串 / 整数 / 数字 / 布尔 / 对象 / 数组），发送前校验并按类型规范化（对象/数组压缩 JSON）
- 请求体 JSON 支持「源码 / 结构」两种视图：结构视图按字段维护字段名、类型、值（支持嵌套对象/数组，字符串值使用自动增高多行输入框，长文本与换行完整折行显示），自动生成 JSON；源码编辑器支持回车自动缩进、括号自动闭合、Tab 缩进、JSON 格式化
- 接口用例（参考 Apifox）：用例挂在接口树中对应接口的下级，默认收起、点击箭头展开；接口右键「保存当前请求为用例…」可把当前 URL、参数、请求头、请求体、认证和前置/后置操作保存为命名用例；点击用例行只选中并在请求区显示该用例（不改动接口本身），点击「发送」才发起调用，响应区显示所用用例；用例右键支持用接口请求覆盖、重命名和删除
- 重启恢复：关闭或退出时立即保存当前项目、打开的活动接口标签及请求页签（参数/请求头/请求体等）、JSON 视图与响应页签，重新打开后回到上次的接口和页签
- 标签栏独占顶栏空间：标签按标题自适应宽度、最长不超过标题上限并自动折行，方法徽标只显示首字母以节省空间；标签可右键固定（固定后不可关闭）、关闭、关闭其他、关闭左侧、关闭右侧、关闭全部未固定；接口和用例都支持在新标签页多开（用例标签标题显示「接口名 / 用例名」），标签实例与运行状态持久化
- 请求：Method、URL、Params（与 URL 查询串双向同步）、Headers、Body（raw JSON/Text/XML/HTML、x-www-form-urlencoded、form-data 文件上传、二进制文件）、Auth（继承上级 / 无认证 / Bearer / Basic / API Key）
- 认证继承：模块与文件夹可分别配置认证（模块 ⋯ 菜单「模块认证设置…」、模块右键/文件夹右键「认证设置…」），接口认证默认「继承上级」，按 接口 → 上级文件夹链 → 模块 顺序解析；认证字段可点「变量」直接选择环境/全局/动态变量（{{var}}）
- 前置操作（参考 Apifox）：变量设置（发送前设置临时变量，支持嵌套 {{var}}）与 JavaScript 脚本（pm.variables / pm.environment / pm.globals.set/get、pm.request.method/url/headers.upsert/add/remove、console.log），可修改实际发送的 URL/方法/请求头；临时变量优先级最高
- 后置操作（参考 Apifox）：断言（状态码 / 响应 JSON 路径 / 响应头 / 响应文本 / 响应耗时 × 等于/不等于/包含/不包含/存在/不存在/小于/大于）、提取变量（响应 JSON 路径 / 响应头 / 状态码 / 正则 → 环境/全局/临时变量）、JavaScript 脚本（pm.response.json()/text()/headers/code/status/responseTime、pm.test + pm.expect、pm.response.to.have.status 等）；响应区显示「断言 N/M」「提取 N」徽章，并新增「测试」标签展示断言结果、提取值（或失败原因）与脚本日志；前置脚本出错会中止请求并在历史中记录
- 响应：状态码上色、耗时、大小；detailMessage Base64 解码面板使用可选中文本视图（支持拖选、双击选词、复制与右键菜单）；美化（JSON/XML 分色语法高亮与格式化，键名/字符串/数字/关键字不同颜色）/ 原始 / 响应头 / Cookies / 实际请求 / 测试；响应内容支持鼠标拖选、双击选词、Shift 扩选、复制/全选（macOS 为 `⌘C`/`⌘A`，Windows / Linux 为 Ctrl+C / Ctrl+A）以及右键菜单（复制、全选、复制全部）；「实际请求」展示变量解析、认证与默认请求头合并后的真实请求（方法、URL、请求头、请求体）并自动生成可复制的 cURL 命令（POSIX shell 语法；Windows 下生成 PowerShell 语法）；图片预览、复制响应体、保存到文件
- 变量：多环境 + 全局变量，`{{var}}` 在 URL/Params/Headers/Body/Auth 中替换；动态变量 `{{$timestamp}}`、`{{$uuid}}`、`{{$randomInt}}`；未定义变量发送前提示并原样保留
- 标「保密」的值不写入工作区文件：随机主密钥保存在仅当前用户可读的 `secrets.key`（0600），保密值经 AES-256-GCM 加密后保存在同目录 `secrets.vault`；目录为 `os.UserConfigDir()/VivaAPI`（macOS `~/Library/Application Support/VivaAPI`、Windows `%AppData%\VivaAPI`、Linux `~/.config/VivaAPI`）；启动和保存都不访问钥匙串，不会弹出系统密码框
- 历史记录：自动记录、搜索、点击回填、单条删除/清空（最多保留条数可调，不存响应体）
- 导入导出：粘贴 cURL（URL 栏也可直接粘贴）、导入 Postman Collection v2.1 / VivaAPI 原生 JSON / VivaAPI 项目 JSON；导出请求/文件夹/模块为 Postman JSON、导出/导入整个项目 JSON（含模块、接口、用例与环境变量，保密值不导出）、复制为 cURL
- 环境与全局变量：接口栏「接口 / 历史」标签页右侧的「当前环境」下拉（胶囊内左侧显示「环境」）切换或选「管理环境…」进入环境管理器；无需单独环境页，在「环境变量」页签顶部直接选择/新建/重命名/复制/设为当前/删除环境，下方用标签和分隔线将「前置URL」（模块基础地址）与普通「环境变量」（如 TOKEN）分区维护（均支持搜索、统计、添加和删除）；名为 `base_*` / `baseUrl` 的变量，或被任意模块、文件夹、接口的「前置URL」配置选中的变量（如以模块名命名的「供应商对外」），都归入「前置URL」区并在地址栏作为前置URL前缀识别；「全局变量」页签维护跨环境通用变量
- 设置：主题（跟随系统/浅/深）、默认超时、User-Agent、跟随重定向、忽略 TLS 校验、系统代理、历史条数、数据文件位置与清空历史
- 快捷键（macOS 为 ⌘，Windows / Linux 对应 Ctrl）：`⌘↵` 发送、`⌘N` 新建接口、`⌘W` 关闭当前标签、`⌘F` 搜索接口、`Esc` 取消请求

### 扩展能力

- 请求区：地址栏「协议」菜单支持 HTTP / SSE / WebSocket，「请求方法」菜单（GET / POST 等）与协议菜单样式一致；模块前置URL 生效时地址栏左侧显示为当前环境名称标签（悬停可看实际地址），点击可切换；请求分区为 参数 / 请求头 / 请求体 / 认证 / 脚本 / 设置（带计数与内容圆点）；支持上下 / 左右并排布局切换并记住分隔位置；「预览」在发送前展示变量解析、认证与默认头合并后的实际请求；请求设置可覆盖超时、跟随重定向、TLS 校验、代理与不代理主机，并管理临时 Cookie 会话、持久 Cookie 与按主机 mTLS 客户端证书（Cookie 与证书仅保存在本机 VivaAPI 配置目录，私钥文件 0600）
- 响应区：正文 / 响应头 / Cookies / Timeline / Trace / 测试 / 实际请求页签；正文支持美化 / 原始 / 预览（HTML 文本、图片），JSON/XML 折叠、正文查找、JSONPath 筛选；可固定基准响应与新响应做 JSON 结构或文本对比；失败诊断横幅（TLS 证书、超时、DNS、连接失败等）给出处理建议
- 协议：SSE 默认 `GET` + `Accept: text/event-stream`，响应区「事件流」实时展示并可断开；WebSocket 在请求区「消息」页签连接、收发并展示帧日志；GraphQL 作为请求体类型，支持 Query / Variables 编辑与基于当前地址、变量、认证的 Schema 自省和筛选
- 脚本沙箱（2 秒时限）：`pm.variables / pm.environment / pm.globals / pm.collectionVariables / pm.iterationData` 全作用域支持 `get/set/has/unset/clear/toObject/replaceIn`；`pm.sendRequest`（回调 / Promise / await）；`pm.visualizer.set`（Handlebars 渲染显示在「测试」页签）；`pm.vault`（本次发送前后置脚本共享的内存值）；`require()` 内置 lodash、uuid、crypto-js、json5、jsonpath、chai、moment、dayjs、jsencrypt、sm-crypto、handlebars、x2js 及常用 Node 子集（path、assert、util、url、querystring、events、buffer、stream、timers、string_decoder、punycode）；全局函数 md5、base64、unbase64、xml2Json、json2Xml 等
- 导入导出：统一「导入审查」对话框，支持 OpenAPI 3.0/3.1、Swagger 2.0（粘贴、文件或 Swagger URL，可按需添加 host / basePath）、Postman v2.0/v2.1、HAR 1.2 与 VivaAPI 模块；审查展示识别格式、请求/文件夹/用例/变量数量与兼容性提示（需显式确认），可新建模块或作为文件夹追加到现有模块；模块菜单支持「导出脱敏分享副本」（host 与参数变量化，移除凭据、敏感请求头、本地文件路径与脚本）
- 快捷键：保留原有 `⌘↵` 发送、`⌘N` 新建、`⌘W` 关闭、`⌘Z` 撤回、`Esc` 取消；新增 `⌘K` 快速打开（跨模块搜索接口/文件夹/用例）、`⌘F` 在响应正文或请求体编辑器聚焦时打开正文查找、否则聚焦接口搜索，`⌘T` 新建、`⌘⇧T` 重新打开刚关闭的标签、`Ctrl+Tab` / `Ctrl+Shift+Tab` 切换标签、`⌘,` 打开设置

工作区数据与 ToolPocket 其他模块统一保存在 ToolPocket 数据目录下的 `vivaapi/workspace.json`：macOS 下为 iCloud Drive 的 `~/Library/Mobile Documents/com~apple~CloudDocs/ToolPocket/vivaapi/workspace.json`，由 iCloud 自动同步；当 iCloud Drive 不可用或其他平台（Windows / Linux）时回退到 `os.UserConfigDir()/ToolPocket/vivaapi/workspace.json`（Windows `%AppData%\ToolPocket\...`，Linux `~/.config/ToolPocket/...`）。首次启动会自动迁移旧 `VivaAPI/workspace.json` 数据。
