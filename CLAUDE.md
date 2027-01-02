@AGENTS.md
@LESSONS.md

# ToolPocket（PangVivaSuite）工作约定

改代码前先读 [docs/code-standards.md](docs/code-standards.md) 和 [LESSONS.md](LESSONS.md)；动某个子系统前读 [docs/subsystems/README.md](docs/subsystems/README.md)。AGENTS.md 是 Viva 界面开发手册，界面相关的写法与错误以它为准。

- 功能新增或改动：同一轮更新 `README.md`（必要时 `docs/VivaAPI.md`、`docs/subsystems/README.md`）。
- 验证：`gofmt`、`go vet ./...`、`go tool viva vet`、`go test ./... -count=1`；界面改动按 AGENTS.md 用 `app.NewDriver` 测试。
- 修复验证通过后，按本机已有的 `Ignite Local Sign` 流程打包并替换安装（见 `docs/code-standards.md` 的「交付」），不把凭据写入仓库或对话。
- 与用户交流始终使用中文。
- 不要自行执行 `git commit` / `git push`，提交由用户操作，除非当次明确要求。
