<!-- reviewed-through: 046aa16 (2026-12-30) -->
# 已合并工作中得到的教训

ToolPocket 的代码由 AI 代理在用户指导下编写、测试、打包，用户负责拍板与最终确认。每次交付后复盘当轮的改动：哪些返工了、哪些该改没改、哪些验证过薄、哪些文档漏了。复盘学到的内容记在这里，改代码前必读。

每条教训是：**规则 → 原因 → 证据**。「Seen」记在多少个不同日期复盘中遇到过；同一条在 3 个不同日期重复出现，就升格进 [docs/code-standards.md](docs/code-standards.md)，成为评审必须逐条检查的硬规范，并从本文件移到「已升格」一节只留索引。

## 文档与交付

**新增或改动 App 功能，同一轮更新 `README.md`。**
- 原因：功能已经提交并安装，用户却在 README 里找不到，说明与文档脱节。
- 证据：`5992c75`（2026-12-29）新增 ELK 应用，README 没有对应段落；用户指出后在 `58b34a7` 补写「Elk 功能说明」。检查范围：概述、应用章节、通用能力、平台、构建、快捷键、数据位置、项目结构。
- Seen 1×（2026-12-29）。

**修复验证通过后直接打包并替换安装，不等用户再提醒。**
- 原因：用户此前每次都要额外说一句「打包安装」，希望改完验证过就能直接用上新版。
- 证据：2026-12-23 用户要求以后修复通过验证后直接重打 Ignite 与 ToolPocket 并替换安装。
- Seen 1×（2026-12-23）。

**签名报 `errSecInternalComponent` 时先检查签名钥匙串是否解锁，不要默认退回 ad-hoc。**
- 原因：Viva 默认的 ad-hoc 签名会让 macOS 在重装后重新请求权限；该错误通常只是本地签名钥匙串未解锁，而不是配置损坏。
- 证据：2026-12-23 重新签名 Pdma 与 ToolPocket，确认两者 designated requirement 与旧版一致；解锁配置只保存在本机，不回显、不复制到聊天、项目记忆或仓库。
- Seen 1×（2026-12-23）。

## 跨平台与打包

**Windows 的打包与运行时兼容要单独验证，不能只凭 macOS 通过就认为完成。**
- 原因：Windows 有独立入口（`window-build.bat`、`scripts/winpatch`）、进程/端口实现（`*_windows.go`）与无控制台窗口要求，macOS 上的测试覆盖不到。
- 证据：`7711787`（2026-12-22）`improve Windows compatibility and project scanning`；`c4ed0e9`（2026-12-23）修复 Windows 打包图标写入重试；`c6bb263`（2026-12-23）新增 GUI 构建脚本、隐藏子进程控制台并嵌入图标。
- Seen 1×（2026-12-23）。

**新增一个 App 或工具是横切改动，先列出所有注册点再动手，逐项处理。**
- 原因：只加页面会漏掉入口、配置、持久化、托盘、打包或文档中的某一处。
- 证据：`5992c75` 新增 Elk 时同时改动了 `cmd/elk`、`internal/elk`、合并版标签页、`validTab`/`normalizeTabOrder`、标签顺序持久化、托盘工具项、`elk.json` 数据路径、`scripts/package.sh`、README 与多组测试。
- 检查清单：`cmd/<app>` 入口与 `viva.toml`；`internal/<app>`；`cmd/toolpocket` 的标签常量/`validTab`/`normalizeTabOrder`/页面切换；`internal/appconfig`；`internal/appdir.Paths`；`internal/tray`；`internal/skin`/`uistyle`（若涉界面）；`scripts/package.sh`；`window-build.bat`；`README.md`；`docs/subsystems/README.md`；测试。
- Seen 1×（2026-12-29）。

## 数据兼容与持久化

**新增模型字段或配置项，要覆盖整条数据链路。**
- 原因：字段只在发送时生效不够，旧数据读入、导入与导出、脱敏都会经过它。
- 证据：`e24256a`（2026-12-30）路径参数改动同时适配请求模型 `PathParams`、克隆、持久化、旧工作区归一化、cURL/HAR/Postman 导入、历史回填、保密存储与导出脱敏；`5992c75`（2026-12-29）为 ELK 旧版扁平配置做迁移。
- Seen 1×（2026-12-30）。

**新标签、新设置不能打乱老用户已保存的顺序或值。**
- 原因：老用户的 `settings.json` 里没有新项；若简单追加到末尾，新标签会跑到最右，用户熟悉的位置被打乱。
- 证据：`5992c75`（2026-12-29）调整标签顺序持久化逻辑，让新增标签插入默认位置（`normalizeTabOrder` 把缺失标签插到最近的前置默认标签之后）。
- Seen 1×（2026-12-29）。

**用户目录路径必须可移植，不写死。**
- 原因：macOS / Windows / Linux 与 iCloud 不可用的环境路径不同；写死会让旧配置失效或找不到文件。
- 证据：`6a6d04c`（2026-12-28）实现用户目录路径可移植化（`internal/pathportable`），自动迁移历史、服务与最近文件配置；数据目录统一走 `internal/appdir`。
- Seen 1×（2026-12-28）。

## 异步与状态

**可取消、防抖、防旧结果覆盖新结果。**
- 原因：快速输入或切换条件时，先发出的扫描/请求可能后返回，把新结果覆盖成旧状态。
- 证据：`004d97a`（2026-12-30）历史全局搜索支持取消和防抖，避免快速输入时重复扫描及旧结果覆盖新结果；`history-index.json.search.gz` 按文件 mtime/size 增量更新。
- Seen 1×（2026-12-30）。

## 验证

**只在一台机器、一个平台跑过的改动，不能写成已验证。**
- 原因：平台分支（`*_windows.go`、`*_darwin.go`、`*_unix.go`）与打包脚本覆盖不到另一套系统；报告要把没验证的部分写出来。
- 证据：见「Windows 的打包与运行时兼容要单独验证」；AGENTS.md 也要求「Say what you did not verify」。
- Seen 1×（2026-12-31）。

## 已升格到代码规范

（暂无。同一条教训在 3 个不同日期重复出现后，移入 [docs/code-standards.md](docs/code-standards.md)，并在这里留一行索引。）
