# Windows 待办：堡垒机连接状态与初始化

macOS 上的「堡垒机连接状态」已经能看状态、切换客户端，并把普通 DBeaver 初始化成堡垒机拦截版（`internal/toolbox/bastion_init.go`：把 `bastion-shim` / `bastion2datagrip` / `bastion2dbx` 装到 `~/bin`，把 `DBeaver.app/Contents/MacOS/dbeaver` 换成 stub，原二进制改名成 `dbeaver.orig`）。

Windows 上同样的东西还没做：`bastion_view.go` 里 `runtime.GOOS != "darwin"` 时整页只显示「该工具仅支持 macOS」，初始化逻辑也不会在 Windows 生效。下面是把这套能力搬到 Windows 需要逐项处理的地方，做的时候按这份清单来，做完删掉对应条目。

## 1. 路径按平台拆开

`defaultBastionPaths()` 现在全是 macOS 路径，需要拆成 `_darwin` / `_windows`（参考 `internal/ignite/idea_*`、`process_*` 的写法）。

| 用途 | macOS（现状） | Windows 需要确认 / 取值 |
| --- | --- | --- |
| helper 脚本目录 | `~/bin/` | 建议 `%USERPROFILE%\bin\`，或放 `%LOCALAPPDATA%\ToolPocket\bastion\` |
| 会话目录 | `~/.bastion_tns/sessions` | `%USERPROFILE%\.bastion_tns\sessions` |
| `tnsnames.ora` | `~/.bastion_tns/tnsnames.ora` | `%USERPROFILE%\.bastion_tns\tnsnames.ora` |
| 客户端选择文件 | `~/.bastion_tns/client` | `%USERPROFILE%\.bastion_tns\client` |
| OperationsClient 配置 | `~/Library/Application Support/OperationsClient/store-conf.json` | 待确认：大概 `%APPDATA%\OperationsClient\store-conf.json` |
| 堡垒机注入的连接文件 | `~/Library/DBeaverData/workspace6/General/.dbeaver/data-sources-tns-127.0.0.1.json` | 待确认：DBeaver 在 Windows 是 `%APPDATA%\DBeaverData\workspace6\General\.dbeaver\` |
| shim 日志 | `~/Library/Logs/bastion-shim.log` | 待确认：`%LOCALAPPDATA%\bastion-shim\bastion-shim.log` 或 `%USERPROFILE%\.bastion_tns\bastion-shim.log` |
| DBeaver 启动器 | `/Applications/DBeaver.app/Contents/MacOS/dbeaver` | `C:\Program Files\DBeaver\dbeaver.exe`（确认安装方式：安装包 / zip / `%LOCALAPPDATA%`） |
| DBeaver 原二进制 | 同目录 `dbeaver.orig` | `dbeaver.orig.exe`（Windows 上改名要保留 `.exe`） |
| DBX / DataGrip | `/Applications/DBX.app`、`/Applications/DataGrip.app` | `%LOCALAPPDATA%\Programs\DBX\DBX.exe` 等，实际路径待确认 |

## 2. 拦截 DBeaver 启动

macOS 的做法是「`dbeaver` 换成 bash stub → exec `~/bin/bastion-shim`」。
Windows 上 shell stub 不好当 `.exe` 用，两个候选方向：

- **A（推荐）**：写一个很小的 Go 程序，用 `go build -ldflags "-H=windowsgui"` 编出 `dbeaver.exe`；它把参数原样转给 helper（PowerShell 脚本或同一仓库里另外一个 Go 子命令），并把原 `dbeaver.exe` 改名成 `dbeaver.orig.exe`。
  - 好处：不依赖 bash，进程句柄/退出码处理跟原生一致，`scripts/winpatch` 现有构建流程能复用。
- **B**：用 `.cmd` 包一层再改名。usmsso 是否接受不明确的启动器类型要先验证；`taskkill` 之类的子进程关系也更容易出问题。

usmsso 在 Windows 上以什么方式拉起 DBeaver（命令行、工作目录、环境变量）需要实测确认。

## 3. 脚本本身要换语言

`internal/toolbox/bastionshim/bastion-shim`、`bastion2datagrip`、`bastion2dbx` 都是 bash / python3 脚本，Windows 上没有：

- `bastion2datagrip`（写 `tnsnames.ora` + 补 DataGrip 数据源 XML）→ 直接改写成 Go 实现并 `go:embed` 或在 `internal/toolbox` 内调用，比换 PowerShell 更省事；
- `bastion2dbx`（读 macOS Keychain 里 DBX 的加密密钥、写 sqlite `dbx.db`）→ Windows 的密钥存储不是 Keychain（DBX 在 Windows 大概率用 DPAPI），这段要单独确认 DBX 的存储方式后再写；
- `bastion-shim` 里的 `osascript` 弹窗（「旧连接要关闭吗」）→ Windows 换成 Win32 MessageBox，或改由 ToolPocket 界面来问。

## 4. 进程与端口探测

`systemProcesses()` 用的是 `ps -axo pid=,comm=`，`systemListeners()` 用的是 `lsof -nP -iTCP -sTCP:LISTEN -Fpcn`，Windows 都没有：

- 进程：`tasklist /FO CSV /NH`，或 Win32 `CreateToolhelp32Snapshot`（参考 `internal/ignite/process_windows.go`）；
- 监听端口：`netstat -ano -p tcp` 解析 `LISTENING` 行的 PID；
- 进程名匹配也要按 Windows 改（`OperationsClient.exe`、`gmcli.exe`、`DBX.exe`、`DataGrip64.exe`、`dbeaver.exe`）。

## 5. 初始化（「初始化」按钮）

`installBastionShim()` 现在假设：

- 目标脚本是 bash + 可执行位（`0o711` / `0o755`）→ Windows 上不适用，要改成写 `.exe` / `.ps1` 并按 Windows 的权限模型；
- DBeaver 启动器改名 `dbeaver → dbeaver.orig` → Windows 上要是 `dbeaver.exe → dbeaver.orig.exe`，并且改名可能被正在运行的 DBeaver 挡住（需要提示先退出 DBeaver）；
- 备份文件名 `<file>.bak-YYYYMMDD-HHMMSS` 在 Windows 上要保证不带非法字符。

## 6. 界面与文档

- 去掉 `bastion_view.go` 里 `runtime.GOOS != "darwin"` 的硬拦截，改成按平台取路径；
- 页面上的文案（`~/bin/bastion-shim`、`~/Library/Logs/bastion-shim.log`）要按平台显示实际路径；
- `README.md` 里「堡垒机连接状态（仅 macOS）」要同步改，`docs/subsystems/README.md` 也要改。

## 7. 验证清单（Windows 上必须逐条跑过）

- [ ] `go test ./internal/toolbox -count=1`（带 `_windows` 路径夹具）
- [ ] `window-build.bat` / `go tool viva package --target windows` 能打出包
- [ ] 干净机器（只有 DBeaver）点「初始化」后：脚本装好、DBeaver 启动器被换成 stub、`dbeaver.orig.exe` 保留
- [ ] 从 OperationsClient 发起一次 Oracle 会话：tnsnames 更新、DBX 连接补齐、目标客户端按 `client` 文件打开
- [ ] 手动双击 DBeaver：仍能正常打开原始 DBeaver（走 `dbeaver.orig.exe`）
- [ ] 再点一次「初始化」：不重复备份、不破坏已安装状态
