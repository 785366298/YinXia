# 隐匣（YinXia）v1.0.3 交付记录

已修复 2 条中度问题和 2 条低度问题。Linux amd64 上 55 项顶层测试、53 项子测试全部通过。**Windows 程序已交叉编译并核验资源，尚未在 Windows 上运行。** 转换成功会永久删除源文件，请先用独立副本验证，并单独备份密钥。

## 成品

| 项目 | 核验结果 |
| --- | --- |
| 程序 | [YinXia.exe](YinXia.exe)，单文件免安装 |
| 系统 | Windows 10 1607 及以上版本或 Windows 11，amd64（x64） |
| 大小 | 2,469,376 字节 |
| SHA-256 | `829ebd5738c6c13c64e024fceec453ef3792da9a31fb1b0dd016ab21e2b9bba9` |
| 格式 | PE32+，x86-64，Windows GUI，子系统值 2 |
| 工具链 | go1.27.5 linux/amd64，目标 windows/amd64，CGO_ENABLED=0 |
| 标题及资源 | 窗口标题「隐匣（YinXia）  v1.0.3」，内嵌清单版本 `1.0.3.0`，清单及 6 幅图标与原件逐字节一致 |
| 依赖 | `go list -m all` 及 Windows 目标的非标准库依赖列表均只列出本模块 `yinxia` |

根目录包含 Go 源码和测试、`go.mod`、`build.sh`、`build.bat`、[README](README.md)、[使用说明](使用说明.md) 和图标资源。已比对修改前后的 SHA-256，`TASK.md`、`YinXia.exe.manifest`、`rsrc_windows_amd64.syso`、两份图标、`names.go` 和 `stream.go` 均未改动。

## 修复与回归

下列四条均先在修改前的转换代码上用合成样本复现，再通过对应回归测试。

### 中 1　区分真实父目录，保留同目录防覆盖

短名去重、同批目标去重和目标与短名的交叉检查共用父目录及末段名称索引。扫描目录树时按父目录条目区分，单独选择的项目通过 `os.SameFile` 核对不同路径下的父目录身份。只对末段名称做大小写转换。

- `TestCaseDistinctParents` 在区分大小写的卷上只选 `Top/Memo` 和 `top/memo`，同批加密成功 2 项，原地整批解密冲突 0 项、成功 2 项。两边各用一个 156 字节原名，短名 `Note`、`note` 一起预检通过，往返后名称和内容正确。
- `TestRecoveryCaseConflicts`、`TestSeparateCaseVariantsRoundTrip`、`TestShortNamesPreflight` 继续验证同目录的大小写冲突、已有目标和重复短名保护。`TestRecoveryParentIdentity` 用合成路径和实际目录身份验证父目录别名。

### 中 2　混拖选加密时提前分组提醒

先登记本次明文的原名或确认的短名，再核对本批已选密文。文件使用文件头里的名称，目录使用当前目录名。当前密钥能解名且与本次明文恢复名相同或仅大小写不同的项目会分组列出，标明「已有密文」。只在已有密文之间重复的名称不影响其他明文。无法解名的反方向项目仍跳过。

- `TestMixedRecoveryConflicts` 覆盖旧 `Memo` 密文分别与新 `memo`、新 `Memo` 混拖，调换选择顺序后也能在写入前提示 1 组 2 项。未确认时整批不动。选择跳过冲突后，旧密文与新明文原样保留，同批无关明文可加密。
- `TestMixedRecoveryScope` 覆盖外部改名、多个密文副本、计划短名、不同父目录、未选密文和不同密钥。`TestMixedRecoveryDirectories` 验证冲突的两个目录及各自的子文件全部跳过。

### 低 1　旧版特殊目录恢复成功后提示核对

`TestLegacyShortDirectoryRescan` 用 v1 格式合成旧目录名 `yx-quarterly-operations-review-2026-release-notes`，验证目录及子文件恢复成功。成功行和使用说明均提示先核对清单与内容，再改用普通目录名。再次选择仍可能触发混拖或「名称无效、被改动或密钥不匹配」，这不代表上次恢复失败。测试还验证再次扫描的分类及换普通名后的往返。扫描识别规则和解名校验保持原样。

### 低 2　跳过冲突目录时保留子项的具体原因

`TestSkippedFolderChildDetails` 选择包含 `Memo` 和 `memo` 两个冲突目录的外层目录。选择跳过后共跳过 5 项，失败 0 项。受保护程序和 `.yinxia-tmp-oldfile` 的清单行除「所在文件夹重名」外，分别保留「拒绝处理」和「来源不明请另行核实」，两个文件内容不变。

## 旧版本兼容与数据保护

文件、文件名和目录名格式仍为 v1。以下三份固定密文均使用 00 至 1f 顺序字节作为合成密钥，已验证独立解名、目录恢复和完整文件内容。

| 旧版来源 | 兼容回归结果 |
| --- | --- |
| v1.0.0，保留已有样本 | `TestV100Compatibility` 恢复「旧相册/合成.txt」的 20 字节内容（8、8、4 字节分块），再用本版往返 |
| v1.0.1，保留已有样本 | `TestV101Compatibility` 恢复「样本集/Memo.txt」的 18 字节内容（8、8、2 字节分块） |
| v1.0.2，修改转换代码前生成的样本 | `TestV102Compatibility` 恢复「归档/记录.txt」的 18 字节内容（8、8、2 字节分块） |

已有回归继续覆盖空文件和空目录、嵌套树、中文及表情、多分块文件、长度上限、混合方向、同名冲突、取消、错密钥、截断、篡改、块调换、尾随数据、密钥清除、暂存清理和发布失败。转换逐项提交，中途取消不会回滚已经成功的项。解密暂存和已发布结果可能含明文，永久删除不保证介质安全擦除。

## 实际执行结果

使用本地 Go 工具链、`GOPROXY=off` 和 `GOFLAGS=-buildvcs=false`，缓存与临时目录均在工作区内。文件、密钥及故障测试均使用合成样本。环境设置见 [README](README.md)。

| 命令 | 结果 |
| --- | --- |
| `gofmt -w *.go`、`gofmt -l *.go` | 格式化成功，复查无输出 |
| `go vet ./...` | Linux 通过，无诊断 |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` | Windows 目标通过，无诊断 |
| `go test ./...` | Linux 1 个包通过，2.215 秒 |
| `go test -count=1 -json ./...` | 顶层 55 通过、0 失败、0 跳过。子测试 53 通过、0 失败、0 跳过 |
| `go test -count=1 -cover ./...` | Linux 语句覆盖率 85.4%，不含 Windows 专用代码 |
| `CGO_ENABLED=1 go test -count=1 -race ./...` | Linux 竞态检测通过，3.608 秒。仅此项测试启用 cgo |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o .tmp/yinxia.test.exe .` | Windows 测试程序交叉编译成功，未执行 |
| 下方命令及 `./build.sh` | 两次构建均成功，`sha256sum -c` 确认产物一致 |
| `file YinXia.exe`、`objdump -x YinXia.exe`、`go version -m YinXia.exe` | 确认格式、GUI 子系统、资源节、工具链、目标及禁用 cgo |
| `stat -c %s YinXia.exe`、`sha256sum YinXia.exe` | 实测结果见成品表 |

JSON 统计只计含 Test 字段的 pass、fail、skip 事件，按名称中是否有斜线区分顶层和子测试。另用 Go 标准库 `debug/pe` 读取资源目录，核对清单、图标组和图标，并检查成品中的窗口标题与提示文字。交叉编译命令如下。

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o YinXia.exe .
```

## 未测项

- 未在 Windows 或 Wine 中运行。未实机验证 GUI、冲突弹窗和清单显示、拖放、系统选择器、剪贴板、DPI、取消、关闭拦截和 `build.bat`。弹窗数据和转换决策在 Linux 上测试。
- Windows 专用的 DPAPI、Win32 结构大小、关闭句柄清理暂存、附加数据流和大小写别名 5 项测试仅交叉编译。未实测跨用户、跨机器载入或重启后清除密钥。
- 大小写冲突在 Linux 区分大小写的文件系统上复现。未实测 Windows 卷和大小写模式、8.3 别名、文件锁、长路径、权限、重解析点、写穿透及句柄删除。
- 10 GiB 仅验证边界计算与超限拒绝。未做实际 10 GiB 传输、超大目录压力、磁盘写满、断电、强制终止、硬件故障或杀毒软件干预测试。未做第三方安全审计或代码签名。
