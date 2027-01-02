# 子系统参考

这里列出 ToolPocket（PangVivaSuite）各子系统的职责、源码入口、文档与验证方式。改某个子系统前先看对应一行与关联文档；改动后按文末规则同步更新。

| 子系统 | 职责与边界 | 源码与入口 | 文档 / 验证 |
| --- | --- | --- | --- |
| 合并版壳（标签、设置、托盘、皮肤） | ToolPocket 主窗口的标签切换与顺序、共享设置、托盘与快速窗口、皮肤与悬停动效 | `cmd/toolpocket/app.go`、`internal/appconfig`、`internal/tray`、`internal/skin`、`internal/uistyle` | `cmd/toolpocket/app_test.go`、`icon_test.go`；README「通用能力」「皮肤」 |
| VivaAPI | API 调试：项目/模块/接口/用例、请求与响应工作区、协议、脚本、变量、导入导出、脱敏 | `internal/vivaapi`、`internal/store`、`internal/httpclient`、`internal/importer`、`internal/script` | [docs/VivaAPI.md](../VivaAPI.md)；`internal/vivaapi` 等包的 `*_test.go` |
| Ignite | 本地微服务启动器：服务发现、启动/停止、Maven 依赖、健康检查、端口、日志与 SQL；默认退出时保留服务进程并在下次启动接管（`running.json` + 日志文件） | `internal/ignite` | `internal/ignite/*_test.go`；README「Ignite」 |
| Pdma | 数据建模工具：`.pdma.json` 读写、实体/字段/字典/域编辑与关系图查看/编辑（画布节点/连线、缩放平移、新建/删除关系图、增删表节点与关系、拖动布局，未知字段原样保留） | `internal/pdmaner`（`diagram.go`、`diagram_view.go`、`diagram_doc.go`、`diagram_edit_view.go`）、`internal/pdmaner/empty.pdma.json` | `internal/pdmaner/*_test.go`；README「Pdma」 |
| AI 历史 | 多 AI 工具会话扫描、解析、索引缓存与搜索 | `internal/history` | `internal/history/*_test.go`；README「AI 历史」 |
| Elk | Kibana REST 客户端、连接配置（SM4 加密密码）、日志搜索、过滤条件、周围文档、视图分组与数据视图元数据缓存（`elk-cache.json`） | `internal/elk` | `internal/elk/*_test.go`；README「Elk」 |
| 工具箱 | Base64、身份证、通用信息、堡垒机连接状态与初始化（内嵌 `regions.json` 与堡垒机脚本模板），Windows 待办见 [windows-todo.md](../windows-todo.md) | `internal/toolbox` | `internal/toolbox/*_test.go`；README「工具箱」 |
| 数据目录与迁移 | 统一数据目录（iCloud 优先，回退 `os.UserConfigDir`）、旧数据复制迁移、路径可移植、跨平台修饰键 | `internal/appdir`、`internal/pathportable`、`internal/modkey` | 对应 `*_test.go`；README「数据位置」 |
| 打包与发布脚本 | Viva 打包、macOS 一键打包与签名、Windows 无控制台构建与图标资源 | `scripts/package.sh`、`scripts/winpatch`、`window-build.bat`、`cmd/*/viva.toml` | README「从源代码构建」「开发」 |

一个子系统可以跨多个包；表中只列出主要入口，不要求列出每个函数。

## 维护规则

- 改动改变了某个子系统的职责、接口、状态转换、运行路径、兼容规则或失败行为时，在**同一轮改动**里更新这张表与对应文档（`docs/VivaAPI.md` 或 README 相应章节）。只改内部实现、不改变这些约定的重构不需要改文字。
- 每个事实只写在一个地方（以 README 与 `docs/VivaAPI.md` 为准），这里与别处链接过去；链接到源码文件与符号，而不是复制会频繁变化的实现细节。
- 新增子系统时，补一行职责、边界、源码入口、文档与验证命令；如果内容变长，再拆成 `docs/subsystems/<name>.md` 并在这里链接。

## 描述一次改动

对受影响的每个子系统，说明用户可观察到的变化：触发条件、改动前与改动后的行为；涉及接口、持久化格式、兼容性与失败行为时一并说明。链接受影响的文档、实现与验证证据（测试名或实际运行结果）；纯重构要说明保持了文档描述的行为。

例如：新增一个持久化字段时，说明旧工作区如何归一化、导入与导出如何带上它、脱敏如何处理，以及哪个测试覆盖了这条链路。

## 评审一次改动

1. 确认受影响的子系统与实际运行路径（合并版入口、独立 App 入口、托盘与独立运行是否都经过同一份代码）。
2. 对照改动前后的实现，核对声称的行为变化；沿调用方、状态转换与副作用追到改动行之外。
3. 检查变化后的约定是否已写入对应文档（README / `docs/VivaAPI.md` / 本页）。
4. 检查引用的测试或运行结果是否真的覆盖了声称的行为；未运行的检查如实列出。

只改文档不能证明实现；行为变化仍然需要测试或实际运行证据。
