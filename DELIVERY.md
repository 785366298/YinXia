# 隐匣（YinXia）v1.0.2 交付记录

本版修复 1 条中度问题和 1 条低度问题。Linux amd64 上的 48 项顶层测试、49 项子测试全部通过。**Windows 成品已交叉编译并核验资源，尚未在 Windows 上运行。** 转换成功后会永久删除源文件。请先用独立副本验证，并单独备份密钥。

## 成品

| 项目 | 核验结果 |
| --- | --- |
| 程序 | [YinXia.exe](YinXia.exe)，单文件免安装 |
| 系统 | Windows 10 1607 及以上版本或 Windows 11，amd64（x64） |
| 大小 | 2,467,328 字节 |
| SHA-256 | `74b17e395b05bdfed73b6b7baccaccd27a31b43e0e0ab8c56a78ed92f746c588` |
| 格式 | PE32+，x86-64，Windows GUI，子系统值 2 |
| 工具链 | go1.27.5 linux/amd64，目标 windows/amd64，CGO_ENABLED=0 |
| 标题及资源 | 窗口标题「隐匣（YinXia）  v1.0.2」，内嵌清单版本 `1.0.2.0`，清单及 6 幅图标与原件逐字节一致 |
| 依赖 | `go list -m all` 及 Windows 目标的非标准库依赖列表均只列出本模块 `yinxia` |

根目录包含 Go 源码和测试、`go.mod`、`build.sh`、`build.bat`、[README](README.md)、[使用说明](使用说明.md) 和图标资源。工作前后 SHA-256 一致的文件包括 `TASK.md`、`YinXia.exe.manifest`、`rsrc_windows_amd64.syso`、`names.go` 和 `stream.go`。

## 中 1　加密前检查同目录的恢复名

修复前，`Memo` 与 `memo` 作为文件、各带一个子文件的文件夹，或一个文件与一个文件夹共同选择时，加密预检的冲突清单均为空。修复后，预检同时检查随机输出名和解密时要恢复的名称。按父目录分组，用与解密相同的大小写转换规则比较名称。单独选择的项目还核对父目录身份，避免别名绕过检查。

- 弹窗在写入前列出每组原路径，提示放到不同文件夹分开处理。点「取消整批」或关闭弹窗，整批不动。点「跳过冲突并继续」保留整组和冲突目录的所有子项，只转换可继续的项目。预检拒绝与已有名称或其他短名冲突的新短名。
- `TestRecoveryCaseConflicts` 验证三类组合。两文件各自保留原字节，两个目录加各自的子文件一共跳过 4 项，清单只列 2 个冲突目录，同批普通文件可以往返。`TestRecoveryGroupsInTree` 验证两组、组内三个名称、取消后名称与内容不变以及祖先目录保护。`TestRecoveryParentIdentity` 模拟父目录别名，覆盖非 ASCII 名称。
- `TestSeparateCaseVariantsRoundTrip` 与 `TestSeparateCaseDirectoriesRoundTrip` 核对分目录恢复的文件名、子文件和内容。解密仍保守防覆盖，分别加密后放在同一目录的两个文件仍报 2 项冲突，分到两个空目录后都能恢复。

## 低 1　区分旧版恢复文件和待核实的保留名称

修复前，旧版特殊短名解密后再扫描，密文外观的文件会误报损坏或密钥不匹配，暂存外观的文件只提示不参与转换。修复后，解密成功的清单会明确提示内容已恢复。再次扫描时根据名称和文件头给出核对提示，跳过该项，保留祖先目录名，不计入明文或密文数量。

- 程序不保存恢复历史，单凭文件名无法确认来源。再次扫描的提示采用条件表述。请先保留副本，核对解密成功的清单和实际内容，确认后换成普通名再转换。来源不明的真实暂存文件须另行核实，可能含明文。
- `TestLegacyShortFileRescan` 用未变的 v1 格式合成旧版允许的两种文件名，分别是 `yx-` 加 32 个字母和 `.YiNxIa`（共 42 字节），以及 `.yinxia-tmp-oldfile`。验证解密成功、再次选择整个目录的分类、提示文字、原字节保留及改普通名后往返。两种名称仍不能用作新短名。
- `TestReservedFileScanGuards` 验证外部改成特殊名的有效密文仍可解密，魔数单字节异常且有密文头特征、版本错误的样本仍失败并原样保留。即使暂存文件含完整密文也跳过并提示核实。

## 旧版本兼容与数据保护

文件及名称格式仍为 v1。两份固定样本均用顺序字节 00 至 1f 作为合成密钥，分别验证独立解名、目录恢复和完整文件内容。

| 旧版来源 | 兼容回归结果 |
| --- | --- |
| v1.0.0，保留已有固定样本 | `TestV100Compatibility` 恢复「旧相册/合成.txt」的 20 字节内容（8、8、4 字节分块），再用本版往返。旧版特殊目录短名也能解名 |
| v1.0.1，本次修改源码前生成的固定样本 | `TestV101Compatibility` 恢复「样本集/Memo.txt」的 18 字节内容（8、8、2 字节分块） |

已有回归继续覆盖空文件和空目录、嵌套树、中文及表情、5 MiB 加 777 字节文件、长度上限、混合方向、同名冲突、取消、错密钥、截断、篡改、块调换、尾随数据、密钥清除、暂存清理、发布失败、拖放及界面通知。转换逐项提交，取消不会回滚已经成功的项。解密暂存和已发布结果可能含明文，永久删除不保证介质安全擦除。

## 实际执行结果

使用本地 Go 工具链、`GOPROXY=off` 和 `GOFLAGS=-buildvcs=false`，缓存与临时目录均在工作区内。文件、密钥及故障测试均使用合成样本。完整环境设置见 [README](README.md)。

| 命令 | 结果 |
| --- | --- |
| `gofmt -w *.go`、`gofmt -l *.go` | 格式化成功，复查无输出 |
| `go vet ./...` | Linux 通过，无诊断 |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` | Windows 目标通过，无诊断 |
| `go test ./...` | Linux 1 个包通过，2.593 秒 |
| `go test -count=1 -json ./...` | 顶层 48 通过、0 失败、0 跳过。子测试 49 通过、0 失败、0 跳过 |
| `go test -count=1 -cover ./...` | Linux 语句覆盖率 85.1%，不含 Windows 专用代码 |
| `CGO_ENABLED=1 go test -count=1 -race ./...` | Linux 竞态检测通过，4.259 秒。仅此项测试启用 cgo |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o .tmp/yinxia.test.exe .` | Windows 测试程序交叉编译成功，未执行 |
| 下方命令及 `./build.sh` | 两次构建均成功，`sha256sum -c` 确认产物一致 |
| `file YinXia.exe`、`objdump -x YinXia.exe`、`go version -m YinXia.exe` | 确认格式、GUI 子系统、资源节、工具链、目标及禁用 cgo |
| `stat -c %s YinXia.exe`、`sha256sum YinXia.exe` | 实测结果见成品表 |

JSON 统计仅计含 Test 字段的 pass、fail、skip 事件，按名称中是否有斜线区分顶层和子测试。另用 Go 标准库 `debug/pe` 读取资源目录，核对清单、图标组和图标，在成品中核对窗口标题及两项修复的提示文字。交叉编译命令如下。

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o YinXia.exe .
```

## 未测项

- 未在 Windows 或 Wine 中运行。未实机验证 GUI、冲突弹窗和清单显示、拖放、系统选择器、剪贴板、DPI、取消、关闭拦截和 `build.bat`。弹窗数据和转换决策在 Linux 上测试。
- Windows 专用的 DPAPI、Win32 结构大小、关闭句柄清理暂存、附加数据流和大小写别名 5 项测试仅交叉编译。未实测跨用户、跨机器载入或重启后清除密钥。
- 大小写冲突在 Linux 区分大小写的文件系统上复现。未实测 Windows 卷和大小写模式、8.3 别名、文件锁、长路径、权限、重解析点、写穿透及句柄删除。
- 10 GiB 仅验证边界计算与超限拒绝。未做实际 10 GiB 传输、超大目录压力、磁盘写满、断电、强制终止、硬件故障或杀毒软件干预测试。未做第三方安全审计或代码签名。
