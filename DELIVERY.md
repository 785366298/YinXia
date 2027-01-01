# 隐匣（YinXia）v1.0.1 交付记录

本版修复 3 条中度问题和 4 条低度问题，沿用 v1.0.0 的文件及名称格式。Linux amd64 上的 40 项顶层测试、44 项子测试全部通过。**Windows 版本已交叉编译并核验资源，尚未在 Windows 上运行。** 转换成功会永久删除源文件，首次使用请先用独立副本验证，并单独备份密钥。

## 成品

| 项目 | 核验结果 |
| --- | --- |
| 程序 | [YinXia.exe](YinXia.exe)，单文件免安装 |
| 系统 | Windows 10 1607 及以上版本或 Windows 11，amd64（x64） |
| 大小 | 2,458,112 字节 |
| SHA-256 | `426a572588b286932b36f6bb0eef0d0da320cf4022fbcc1b38190f28f148e27d` |
| 格式 | PE32+，x86-64，Windows GUI，子系统值 2 |
| 工具链 | go1.27.5 linux/amd64，目标 windows/amd64，CGO_ENABLED=0 |
| 版本与资源 | exe 含窗口标题「隐匣（YinXia）  v1.0.1」。清单版本为 `1.0.1.0`，资源节内有图标组，嵌入清单和 6 幅图标与原件逐字节一致 |
| 依赖 | `go list -m all` 和 Windows 目标的非标准库依赖列表均只列出本模块 `yinxia` |

根目录保留 Go 源码、测试、`go.mod`、`build.sh`、`build.bat`、[README](README.md)、[使用说明](使用说明.md) 和图标资源。已比对工作前后的 SHA-256，`TASK.md`、`YinXia.exe.manifest`、`rsrc_windows_amd64.syso` 与 `stream.go` 均未改变。

## 七项修复和回归验证

| 编号 | 本版行为 | 合成样本回归 |
| --- | --- | --- |
| 中 1　短名误识别 | 改名弹窗确认和批次预检共用扫描的保留名称规则。拒绝以 `yx-` 开头且至少 42 个 UTF-8 字节的目录短名、具有同类外观和密文后缀的文件短名，以及暂存名。解密旧名称时仍用原有合法性检查。 | `TestReservedShortName` 用 162 字节目录名复现，拒绝 49 字节和恰好 42 字节的疑似密文名，换普通短名后连续两轮恢复目录、文件名和内容。 |
| 中 2　发布后失败 | 逐项记录是否发布、实际结果路径、复核和撤回状态。清单区分「未发布」「已撤回」「已保留」「请核实」，解密时标明明文。打不开结果或无法确认身份时保留源文件，不自动删除结果。撤回后检查路径是否消失。 | `TestPublishedFailureReport` 覆盖重开失败、被替换、摘要异常、取消和撤回失败。`TestFailureBeforePublication` 和 `TestDecryptionKeptAfterSourceRemovalFailure` 核对未发布及保留明文的清单和磁盘状态。 |
| 中 3　拖放漏项 | 保存总数和每项的长度、实读长度及路径。任一项读取不全就停止整批，提示数量和首个出错位置，未启动扫描或转换。 | `TestDropCompleteness` 模拟完整拖入、零长度、长度不符、空路径、异常 UTF-16、多项失败、记录缺失及总数不可用。 |
| 低 1　重复选择 | Windows 取磁盘实际长名，用 `os.SameFile` 核对卷和文件身份，并要求父目录身份及真实名称一致。大小写和短路径别名只计一次，保留不同目录项。Windows 仍拒绝转换多重硬链接。 | `TestSelectionIdentity` 模拟大小写、8.3 别名和父子重叠。`TestCaseSensitiveEntries` 与 `TestDistinctDirectoryEntries` 核对独立大小写文件和同一文件的不同硬链接。 |
| 低 2　界面回送停滞 | 合并窗口通知。消息队列满时由 100 毫秒窗口计时器接手，失效窗口和其他投递错误会终止等待。清单和结束通知可由计时器处理并恢复按钮。确认请求等待界面接收最多 5 秒，已打开的弹窗不限制作答时间。取消和消息循环退出会使待处理交互失效。 | `TestUIInteractionEnds` 和 `TestUIQuotaFallbackAndLongDialog` 用标准库可控时钟模拟取消、退出、投递错误、超时和长时间阅读弹窗。`TestUIReportsAndCompletionSurvivePostFailure` 验证投递失败下 256 条报告及结束通知按序处理。 |
| 低 3　暂存清理 | 密钥写入、转换暂存初始化和失败退出时共用清理逻辑。记录创建时的身份，只清理仍属本次的文件，发布后不再清理旧路径。已消失时无需删除，其他关闭和清理错误带路径与主错误一并报告。 | `TestKeyStageWriteAndCleanupFailures` 模拟写入、关闭及清理同时失败。`TestStageCleanupOwnership`、`TestStageRemovalFailureIsReported` 和 `TestCancelAndStageCleanupFailure` 覆盖已消失、已发布、被替换、身份未知、只读及取消后清理失败。 |
| 低 4　最低系统要求 | README 和使用说明统一为 Windows 10 1607 及以上版本或 Windows 11，amd64（x64）。核查旧版本号和旧表述，旧版号只用于原任务书及兼容说明和样本来源。 | `TestReleaseDocumentationAndManifest` 核对文档标题、平台要求、程序版本、清单和资源对象。 |

## 兼容与数据保护

- `TestV100Compatibility` 使用改动前由 v1.0.0 源码生成的固定合成密文。测试密钥为顺序字节 00 至 1f，文件含 20 字节数据，按 8、8、4 字节分块。直接还原「旧相册」和「合成.txt」，核对内容后再用本版加解密往返。另验证旧版写入的 `yx-` 保留短名仍能解开。若旧目录恢复成这种原名，请在再次加密前手动换成普通名称。
- 既有回归继续覆盖空文件和空目录、嵌套树、中文与表情、5 MiB 加 777 字节文件、原名上限、混合方向、同名冲突、取消、错密钥、截断、篡改、块调换、尾随数据、清除密钥、受保护路径、子项失败阻止祖先改名和修复后重试。
- 按 UTF-8 计算原名长度，文件最多 155 字节（含扩展名），文件夹最多 161 字节。每项独立提交，完成落盘和最终复核后才删源，取消不会回滚已成功项。解密暂存和已发布结果可能含明文。若清单提示核实，请先保留源文件，检查结果和暂存路径。永久删除不保证介质安全擦除。

## 实际执行结果

使用本地 Go 工具链、`GOPROXY=off` 和 `GOFLAGS=-buildvcs=false`，缓存与临时文件位于工作区。所有文件转换、密钥及故障测试均使用合成样本。构建环境设置见 [README](README.md)。

| 命令 | 结果 |
| --- | --- |
| `gofmt -w *.go`、`gofmt -l *.go` | 成功，复查无输出 |
| `go vet ./...` | Linux 通过，无诊断 |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` | Windows 目标通过，无诊断 |
| `go test ./...` | 1 个包通过，2.103 秒 |
| `go test -count=1 -json ./...` | 顶层 40 通过、0 失败、0 跳过。子测试 44 通过、0 失败、0 跳过 |
| `go test -count=1 -cover ./...` | Linux 语句覆盖率 84.3%，不含 Windows 专用代码 |
| `CGO_ENABLED=1 go test -count=1 -race ./...` | Linux 竞态检测通过，3.904 秒。仅此项测试启用 cgo |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o .tmp/yinxia.test.exe .` | Windows 测试程序编译成功，未执行 |
| 下方交叉编译命令及 `./build.sh` | 两次均成功，`sha256sum -c` 确认产物一致 |
| `file YinXia.exe`、`objdump -x YinXia.exe`、`go version -m YinXia.exe` | 确认格式、GUI 子系统、资源节、工具链、目标和禁用 cgo |
| `stat -c %s YinXia.exe`、`sha256sum YinXia.exe` | 实测值见成品表 |

JSON 统计仅计含 Test 字段的 pass、fail、skip 事件，按名称是否含斜线区分顶层和子测试。另用 Go 标准库 `debug/pe` 读取成品资源目录，比对清单、图标和窗口标题。交叉编译命令如下。

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o YinXia.exe .
```

## 未测项

- 当前环境没有 Windows 或 Wine。未实机操作 GUI、拖放、系统选择器、剪贴板、DPI、确认弹窗、取消及关闭拦截，也未运行 `build.bat`。投递失败、计时器处理和按钮复位仅模拟核心逻辑。
- Windows 专用的 DPAPI、Win32 结构大小、关闭句柄清理暂存、附加数据流、大小写别名 5 项测试仅交叉编译。未实测跨用户或跨机器载入、重启和清除密钥。
- 未实测 Windows 文件锁、卷和大小写模式、8.3 别名、长路径、权限、重解析点、写穿透及句柄删除。Linux 上的替换、只读和清理故障测试不能验证这些系统行为。
- 10 GiB 仅验证边界计算与超限拒绝。未做实际 10 GiB 传输、超大目录压力、磁盘写满、断电、强制终止、硬件故障或杀毒软件干预测试。未做第三方安全审计或代码签名。
