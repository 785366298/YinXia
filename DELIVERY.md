# 隐匣（YinXia）v1.0.5 交付记录

本版修复短密文误加密、文本框省略前缀时解名失败、读取错误丢失原因三项问题。文件、文件名和文件夹名沿用 v1 格式。v1.0.0 至 v1.0.4 的五组固定样本均能恢复。

Linux amd64 上 **68 项顶层测试和 71 项子测试全部通过**。Windows 程序已交叉编译并核验资源，尚未在 Windows 上运行。转换成功会永久删除源文件，请先用独立副本验证，并单独备份密钥。

## 成品

| 项目 | 核验结果 |
| --- | --- |
| 程序 | [YinXia.exe](YinXia.exe)，单文件免安装 |
| 系统 | Windows 10 1607 及以上版本或 Windows 11，amd64（x64） |
| 大小 | 2,479,104 字节 |
| SHA-256 | `5d91ea42cd3c608b29cd92da481d87ef4d4004ded75887a98ba314b841e88a00` |
| 格式 | PE32+，x86-64，Windows GUI，子系统值 2 |
| 工具链 | go1.27.5 linux/amd64，目标 windows/amd64，CGO_ENABLED=0 |
| 标题与资源 | 窗口标题「隐匣（YinXia）  v1.0.5」，内嵌清单 `1.0.5.0`，清单和 6 幅图标与原件逐字节一致 |
| 依赖 | `go list -m all` 和 Windows 目标的非标准库依赖列表均只列出本模块 `yinxia` |

根目录包含 Go 源码和测试、`go.mod`、`build.sh`、`build.bat`、[README](README.md)、[使用说明](使用说明.md) 和图标资源。修改前后核对了 SHA-256，`TASK.md`、`YinXia.exe.manifest`、`rsrc_windows_amd64.syso`、`icon.ico` 和 `icon.png` 均未改动。

## 修复与回归

每项问题均先用合成样本复现，再用同组测试验证修复。

### 低 1　改名后仅剩 6 或 7 字节魔数的文件

`TestRenamedMagicPrefixes` 先加密文件，改名为 `download.bin`，再分别截断到 0–8 字节。旧版会把 6、7 字节的样本加密并删除源文件。本版以完整的六字节标识 `YINXIA` 为阈值。

| 剩余内容 | 本版结果 |
| --- | --- |
| 0–5 字节 | 普通名称下按明文处理，加密解密后原名和内容一致 |
| 6 字节 `YINXIA` 或 7 字节 `YINXIA\r` | 不计入明密数量，提示核实并跳过，未发布结果，源文件保持原样 |
| 8 字节 `YINXIA\r\n` | 识别到密文标识，读取固定头时报截断，失败并保留源文件 |

`TestSmallPlaintextAndSuspectSibling` 验证同目录普通小文件及 `YINXIA!`、`YINXIA\rX` 等明文能正常往返。可疑文件和所在目录名保持不变。整个文件恰好等于上述 6 或 7 字节的合法明文也会跳过。更短的前缀不足以可靠识别截断密文，来源不明时请先核对原件大小。

### 低 2　名称主体以 yx- 开头时省略外层前缀

文本框先尝试完整名称，失败后再补一个 `yx-`。每次解释都沿用原有的严格编码检查、文件或目录类型认证和 Windows 名称校验。磁盘名称解析规则未变。

`TestPastedRepeatedPrefix` 使用固定的 `yx-yx-…` 文件名和目录名，验证完整输入、去掉最外层前缀、带路径和省略文件后缀时都能还原。错密钥、改写一个字符和认证通过但原名是保留设备名 `CON` 的样本均明确失败。`TestPastedNames` 补测普通文件和目录省略前缀。

### 低 3　读取失败保留阶段及原始原因

`TestReadFailureStages` 分别在读取固定头、读取加密名、检查文件尾、逐字节比对、发布后尾检注入非 EOF 的 `os.PathError`。五路均验证了阶段、排查存储的提示和原始错误文字，`errors.Is` 可追溯到路径错误和底层原因。解密前和落盘后复查密文头时也保留读取错误。批处理失败项通过 `Result.Err` 提供错误链。

`TestTruncationAndMismatch` 区分预期 EOF、提前结束、尾随字节、头部差异、逐字节不符和发布后摘要不符。`TestReadErrorWithLastBytes` 验证最后一批数据与底层错误同时返回时仍然失败。`TestRejectDamaged` 验证认证失败提示核对密钥、源文件保留及暂存清理。`TestPublishedFailureReport` 继续验证发布后的撤回、撤回失败和身份不明等状态。

## 旧版本兼容

固定样本使用 00 至 1f 顺序字节作为合成密钥。各项均验证独立解名、目录恢复和文件内容。

| 测试 | 来源 | 恢复路径 | 分块字节数 |
| --- | --- | --- | --- |
| `TestV100Compatibility` | v1.0.0 | 旧相册/合成.txt | 8、8、4，另测本版往返 |
| `TestV101Compatibility` | v1.0.1 | 样本集/Memo.txt | 8、8、2 |
| `TestV102Compatibility` | v1.0.2 | 归档/记录.txt | 8、8、2 |
| `TestV103Compatibility` | v1.0.3 | 资料/摘要.txt | 8、8、2 |
| `TestV104Compatibility` | v1.0.4，本次修改前用原版转换代码生成并回读 | 存档/清单.txt | 8、8、2 |

原有回归继续覆盖空文件和目录、混拖、超长名、旧版特殊名称、同目录大小写冲突、取消、密钥清除、篡改和无覆盖发布。转换逐项提交，取消不会回滚已成功的项。解密暂存和已发布结果可能含明文，永久删除不保证介质安全擦除。

## 实际执行结果

使用本地工具链、`GOPROXY=off` 和 `GOFLAGS=-buildvcs=false`。缓存、临时文件和合成样本均在当前工作区内。环境设置见 [README](README.md)。

| 命令 | 结果 |
| --- | --- |
| `gofmt -w *.go`、`gofmt -l *.go` | 格式化成功，复查无输出 |
| `go vet ./...` | Linux 通过，无诊断 |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` | Windows 目标通过，无诊断 |
| `go test ./...` | Linux 1 个包通过，0 失败 |
| `go test -count=1 -json ./...` | 顶层 68 通过、0 失败、0 跳过。子测试 71 通过、0 失败、0 跳过 |
| `go test -count=1 -cover ./...` | Linux 语句覆盖率 87.1%，不含 Windows 专用代码 |
| `CGO_ENABLED=1 go test -count=1 -race ./...` | Linux 竞态检测通过。仅此项启用 cgo |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o .tmp/yinxia.test.exe .` | Windows 测试程序交叉编译成功，未执行 |
| 下方构建命令及 `./build.sh` | 均成功，`sha256sum -c` 确认两次产物一致 |
| `file YinXia.exe`、`objdump -x YinXia.exe`、`go version -m YinXia.exe` | 确认 PE 格式、GUI 子系统、资源节、工具链、目标及禁用 cgo |
| `stat -c %s YinXia.exe`、`sha256sum YinXia.exe` | 实测大小和摘要见成品表 |

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o YinXia.exe .
```

JSON 统计只计含 Test 字段的 pass、fail、skip 事件，按名称中是否有斜线区分顶层和子测试。另用 Go 标准库 `debug/pe` 读取成品资源目录，核对清单、图标组和图标，并检查成品中的窗口标题及提示文字。

## 未测项

- 未在 Windows 或 Wine 中运行。未实机验证 GUI、弹窗与清单显示、拖放、系统选择器、剪贴板、DPI、取消、关闭拦截和 `build.bat`。
- Windows 专用的 DPAPI、Win32 结构大小、关闭句柄清理暂存、附加数据流和大小写别名 5 项测试仅交叉编译。未实测跨用户、跨机器载入或重启后清除密钥。
- 未实测 Windows 卷及大小写模式、8.3 别名、文件锁、长路径、权限、重解析点、写穿透及句柄删除。
- 读取异常采用合成故障注入。未做物理介质故障、磁盘写满、断电、强制终止或杀毒软件干预测试。10 GiB 仅验证边界计算与超限拒绝，未做实际 10 GiB 传输或超大目录压力测试。未做第三方安全审计或代码签名。
