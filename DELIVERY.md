# 隐匣（YinXia）v1.0.4 交付记录

已修复全部 3 条低度问题。**旧版特殊目录恢复后再次选中解密，仍可能报「名称无效、被改动或密钥不匹配」。** 本版在这次的失败行也提醒核对上次恢复成功记录和内容，确认已恢复后再改用普通目录名。请勿改动尚未解密的目录名。程序不保存历史，仍会拒绝无法通过认证的名称。解密冲突确认框已按目标列出来源和原因，四处名称预检也已统一大小写规则。

Linux amd64 上 61 项顶层测试和 57 项子测试全部通过。Windows 程序已交叉编译并核验资源，**尚未在 Windows 上运行**。转换成功会永久删除源文件，请先用独立副本验证，并单独备份密钥。

## 成品

| 项目 | 核验结果 |
| --- | --- |
| 程序 | [YinXia.exe](YinXia.exe)，单文件免安装 |
| 系统 | Windows 10 1607 及以上版本或 Windows 11，amd64（x64） |
| 大小 | 2,475,008 字节 |
| SHA-256 | `598069e38cc5a3a5326723ebe0bd5cd8bf4f6f24c2a581d6e092b4fe2b52e9e9` |
| 格式 | PE32+，x86-64，Windows GUI，子系统值 2 |
| 工具链 | go1.27.5 linux/amd64，目标 windows/amd64，CGO_ENABLED=0 |
| 标题与资源 | 窗口标题「隐匣（YinXia）  v1.0.4」，内嵌清单版本 `1.0.4.0`，清单及 6 幅图标与原件逐字节一致 |
| 依赖 | `go list -m all` 和 Windows 目标的非标准库依赖列表均只列出本模块 `yinxia` |

根目录包含 Go 源码与测试、`go.mod`、`build.sh`、`build.bat`、[README](README.md)、[使用说明](使用说明.md) 和图标资源。已比对修改前后的 SHA-256，`TASK.md`、`YinXia.exe.manifest`、`rsrc_windows_amd64.syso`、两份图标、`names.go` 和 `stream.go` 均未改动。

## 修复与回归

三条问题均在对应修复前用合成样本复现，再用同一组测试验证修复结果。

### 低 1　旧版特殊目录再次解密时的失败提示

`TestLegacyShortDirectoryRescan` 覆盖 `yx-quarterly-operations-review-2026-release-notes` 和 `yx-` 加 13 个「中」（恰好 42 个 UTF-8 字节）。目录和子文件首次恢复成功。开始下一批会清空上一批清单，再选解密时本批目录仍报失败，明文子文件跳过。失败行保留原错误，并在条件提示中说明何时可以改名。确认后改为普通目录名可以正常往返。

`TestWrongKeyDirectoryRescan` 验证真正的密文目录和子文件用错密钥时均失败，目录名和密文内容保持原样，没有发布结果。文件错误不带目录提示。换回正确密钥后能恢复目录、文件名和内容。

### 低 2　解密确认框按恢复目标列出来源

`TestDecryptConflictPrompt` 将两份内容不同、原名都为 `报告.txt` 的密文分别改为 `甲.bin`、`乙.bin`。确认框显示一组「同批重名」，目标路径只出现一次，两条来源路径各出现一次。加入已存在的 `报告.txt` 和另一组 `笔记.txt` 后，第一组同时显示「已有文件」「同批重名」，第二组仅显示「已有文件」。未确认时整批不动，跳过后 3 份密文与 2 份已有文件内容不变。

`TestDirectoryConflictKeepsContents` 验证「已有文件夹」和对应的来源、目标路径，跳过后保留冲突目录中的内容。组内目标名仅大小写不同时，来源行补充不同的拼写。确认框仍提供「跳过冲突并继续」和「取消整批」。

### 低 3　同目录统一使用 Unicode 简单大小写折叠

短名、恢复名、已有条目和计划目标都用 `unicode.SimpleFold` 生成与 `strings.EqualFold` 等价的比较键。仅比较真实父目录内的末段名称，保留原始拼写。规则不做多字符展开、Unicode 规范化或语言特定转换。

- `TestUnicodeShortNames` 验证同目录的 `Straße` 与 `STRAẞE`、`Été` 与 `ÉTÉ` 在提交前被拦，短名也不能与已有条目冲突。普通不同名和不同父目录下完全相同的短名均能一起往返。
- `TestUnicodeRecoveryNames` 验证明密混拖的恢复名、解密已有目标和同批计划目标均能识别 `Straße` 与 `STRAẞE` 的冲突。`TestCaseDistinctParents` 和 `TestRecoveryParentIdentity` 继续验证父目录身份与别名。
- `TestFoldNameMatchesEqualFold` 遍历工具链 Unicode 表中的所有非平凡折叠映射。本次使用 Unicode 17.0.0，共核对 2,994 个有大小写折叠变化的码点。另测希腊字母、开尔文符号和不应合并的 `ß` 与 `ss`、预组与分解形式等边界。

## 旧版本兼容与数据保护

文件、文件名和目录名格式仍为 v1。以下四份固定密文均使用 00 至 1f 顺序字节作为合成密钥。各项均验证独立解名、目录恢复和完整文件内容。

| 旧版来源 | 兼容回归结果 |
| --- | --- |
| v1.0.0，保留已有样本 | `TestV100Compatibility` 恢复「旧相册/合成.txt」的 20 字节内容（8、8、4 字节分块），再用本版往返 |
| v1.0.1，保留已有样本 | `TestV101Compatibility` 恢复「样本集/Memo.txt」的 18 字节内容（8、8、2 字节分块） |
| v1.0.2，保留已有样本 | `TestV102Compatibility` 恢复「归档/记录.txt」的 18 字节内容（8、8、2 字节分块） |
| v1.0.3，本次修改前用原版转换代码生成 | `TestV103Compatibility` 恢复「资料/摘要.txt」的 18 字节内容（8、8、2 字节分块） |

已有回归继续覆盖嵌套目录、空文件和空目录、长度限制、混合方向、取消、错密钥、截断、篡改、块调换、尾随数据、密钥清除、暂存清理和发布失败。转换逐项提交，取消不会回滚已成功的项。解密暂存和已发布结果可能含明文，永久删除不保证介质安全擦除。

## 实际执行结果

使用本地 Go 工具链、`GOPROXY=off` 和 `GOFLAGS=-buildvcs=false`。缓存、临时文件和合成样本均在当前工作区内。环境设置见 [README](README.md)。

| 命令 | 结果 |
| --- | --- |
| `gofmt -w *.go`、`gofmt -l *.go` | 格式化成功，复查无输出 |
| `go vet ./...` | Linux 通过，无诊断 |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` | Windows 目标通过，无诊断 |
| `go test ./...` | Linux 1 个包通过，2.516 秒 |
| `go test -count=1 -json ./...` | 顶层 61 通过、0 失败、0 跳过。子测试 57 通过、0 失败、0 跳过 |
| `go test -count=1 -cover ./...` | Linux 语句覆盖率 86.2%，不含 Windows 专用代码 |
| `CGO_ENABLED=1 go test -count=1 -race ./...` | Linux 竞态检测通过，4.387 秒。仅此项启用 cgo |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o .tmp/yinxia.test.exe .` | Windows 测试程序交叉编译成功，未执行 |
| 下方构建命令及 `./build.sh` | 均成功，`sha256sum -c` 确认产物一致 |
| `file YinXia.exe`、`objdump -x YinXia.exe`、`go version -m YinXia.exe` | 确认 PE 格式、GUI 子系统、资源节、工具链、目标及禁用 cgo |
| `stat -c %s YinXia.exe`、`sha256sum YinXia.exe` | 实测大小和摘要见成品表 |

JSON 统计只计含 Test 字段的 pass、fail、skip 事件，按名称中是否有斜线区分顶层和子测试。另用 Go 标准库 `debug/pe` 读取成品资源目录，核对清单、图标组和图标，并检查程序中的窗口标题及提示文字。

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o YinXia.exe .
```

## 未测项

- 未在 Windows 或 Wine 中运行。未实机验证 GUI、弹窗与清单显示、拖放、系统选择器、剪贴板、DPI、取消、关闭拦截和 `build.bat`。弹窗文本和转换决策在 Linux 上测试。
- Windows 专用的 DPAPI、Win32 结构大小、关闭句柄清理暂存、附加数据流和大小写别名 5 项测试仅交叉编译。未实测跨用户、跨机器载入或重启后清除密钥。
- 大小写冲突在 Linux 区分大小写的文件系统上复现。未实测 Windows 卷及大小写模式、8.3 别名、文件锁、长路径、权限、重解析点、写穿透及句柄删除。
- 10 GiB 仅验证边界计算与超限拒绝。未做实际 10 GiB 传输、超大目录压力、磁盘写满、断电、强制终止、硬件故障或杀毒软件干预测试。未做第三方安全审计或代码签名。
