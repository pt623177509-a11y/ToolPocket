# 代码规范

这些规则来自 Viva 界面开发约定（[AGENTS.md](../AGENTS.md)）和已复盘的问题（[LESSONS.md](../LESSONS.md)）。评审者逐条检查，不符合的改动先改再交付。如何描述与评审一个子系统的变化见[子系统参考](subsystems/README.md)。

## 变更范围

| 规则 | 检查什么 |
| --- | --- |
| 一次提交只做一件事。 | 每个行为变化都有对应需求；顺带修复的另起提交，两个报告修两次提交，这样回退只拿回一个。 |
| 修复要覆盖所有同类入口。 | 新增 App、工具、持久化字段、平台分支时，用 grep 找出所有注册点与兄弟实现，在同一次改动里处理（见 LESSONS「新增一个 App 或工具是横切改动」）。 |
| 改动要走完整条链路。 | 从用户操作到落盘/发送：界面 → 模型 → 持久化 → 导入/导出 → 脱敏 → 旧数据迁移，确认每一步都正确。 |
| 新增字段覆盖整条数据链路。 | 新增模型字段或配置项时同时检查：克隆/拷贝、JSON 读写、旧工作区归一化、cURL/HAR/Postman/OpenAPI 导入、历史回填、保密存储、导出脱敏与迁移。 |
| 默认不覆盖用户已保存的值与位置。 | 新标签、新设置、新默认值只填补缺失项：新标签插入默认位置而不是最右；迁移先复制旧数据、不覆盖已有文件；旧配置格式要有迁移。 |
| 不推翻用户已拍板的方向。 | 已确认的交互、视觉与产品取舍照做；有不同意见先提出，不擅自改回或替换成别的设计。 |
| 用户报告的问题先复现再修。 | 按用户实际使用的 App（合并版/独立版）、平台和数据路径复现；读完问题描述再动手。 |

## 数据与兼容

- 数据目录统一通过 `internal/appdir` 解析，路径可移植逻辑放在 `internal/pathportable`，不要在业务代码里拼用户主目录。
- 新增配置文件在 `appdir.Paths` 登记，并在 `README.md`「数据位置」表中说明内容与位置。
- 标为「保密」的值不得明文落盘：VivaAPI 用 AES-256-GCM（`secrets.key` 0600 + `secrets.vault`）；ELK 密码用 SM4；mTLS 私钥文件 0600。凭据、口令、密钥不写入日志、README、测试、提交信息或对话；测试用假值。
- 没有把握的读取失败不能当作「空」处理；写入沿用既有策略（先保留旧文件/原子替换），迁移不删除旧数据。

## 跨平台

- 平台相关代码按 `_darwin` / `_windows` / `_unix` 构建标签拆分（参考 `internal/modkey`、`internal/ignite/process_*`、`portinfo_*`）。
- 涉及路径分隔符、换行、进程树、端口、图标、隐藏控制台、打包的改动，要检查 `scripts/package.sh`、`scripts/winpatch`、`window-build.bat` 与对应 `cmd/<app>/viva.toml`。
- 当前机器上无法验证的平台（Windows / Linux）在交付说明里写明「未验证」，不要写成已通过。

## Viva 界面

- 遵循 [AGENTS.md](../AGENTS.md)：页面函数只声明、不改模型状态（点击处理除外）；状态放在 model；不在结构体或全局保存 `ui.Box`；列表行用 `ui.Key` / `ui.KeyInt`；删除或修改列表在 `ui.After` 里做；`ui.Modal` 必须有标题；文字长度用 `float32`。
- 界面测试用 `app.NewDriver` 驱动真实页面，断言用户可见行为（数量、文案、打开/关闭、持久化结果），不要只测辅助函数。
- 改动界面时同步新增或更新对应 `*_test.go`；`cmd/*/headless.go` 用于无窗口检查。

## 验证

交付前必跑，并在交付说明中如实记录结果：

```sh
gofmt -l .
go vet ./...
go tool viva vet
go test ./... -count=1
```

- 没跑的检查必须写明「未运行」，不能省略。
- 单元测试不证明 IME、焦点丢失、窗口管理器关闭、真实 GPU 与真实设备行为；未验证的如实说明。
- 修 bug 要带一个在修改前代码上会失败的测试（或说明为什么无法自动化）；大改动写清跑了哪些包/测试。

## 文档

- 新增或改动 App 功能时，同一轮更新 `README.md` 中受影响的段落：概述、应用章节、通用能力、平台、快速开始、构建、快捷键、数据位置、项目结构。
- VivaAPI 的功能变化同步更新 [docs/VivaAPI.md](VivaAPI.md)。
- 改变子系统的职责、接口、状态转换、兼容规则或失败行为时，同步更新 [docs/subsystems/README.md](subsystems/README.md) 与对应文档；一个事实只写一处，其他地方链接过去。
- 新增 App、页面、配置文件、快捷键或命令时，检查 README 中的表格与清单是否齐全。

## 提交

- 代理不自行执行 `git commit` / `git push`，除非用户当次明确要求；改完停留在工作区并报告改动。
- 提交标题格式：`feat(scope): 中文摘要`、`fix(scope): 中文摘要`、`docs(scope): ...`、`refactor(scope): ...`；`scope` 用模块名（`ignite`、`vivaapi`、`elk`、`history`、`pdma`、`toolbox`、`ui`、`store`、`tray`、`windows` 等）。
- 正文用条目说明用户可见的变化与验证项；超过一个模块或 400 行的大改动，写清跑了哪些测试与未验证项。

## 交付

- 修复或功能通过验证后，直接重新打包并替换安装相关 macOS 应用，不等用户再提醒。
- macOS 打包沿用本机已有的 `Ignite Local Sign`：使用本机保存的解锁配置，以非交互方式解锁本机签名钥匙串；不向用户索取密码，不回显或复制凭据到聊天、项目记忆或仓库。签名报 `errSecInternalComponent` 时先确认钥匙串是否解锁，不要退回 ad-hoc 签名。
- 命令示例：

  ```sh
  scripts/package.sh ignite --sign-identity "Ignite Local Sign"
  scripts/package.sh suite --sign-identity "Ignite Local Sign"
  ```

- 安装前用 `codesign --verify --deep --strict` 验签，并用 `codesign -d -r-` 对比新旧应用的 designated requirement；通过后原子替换 `/Applications/` 下的对应 App。若应用正在运行，保留进程并提醒用户完全退出重开。

## 评审

1. 确认受影响的子系统与实际运行路径。
2. 对照改动前后的代码，核对声称的行为变化；沿调用方、状态变化与副作用追完整条链路。
3. 检查关联文档与 README 是否同步，链接是否仍然有效。
4. 检查新增/修改的测试是否真的覆盖了声称的行为；未运行的检查是否明确写出。
5. 对用户报告的问题，确认是按用户的使用场景复现并修复的。
