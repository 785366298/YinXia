# 隐匣（YinXia）v1.0.7 交付记录

五项修复均已完成。Linux amd64 上 **94 项顶层测试、125 项子测试全部通过**，无失败或跳过。v1.0.0 至 v1.0.6 的七组固定合成密文均能恢复。Windows 程序与测试程序已交叉编译，未在 Windows 上运行。

**整目录解密会完整保留同名普通文件。** 经内容确认的 Windows 文件夹配置仍会整份删除，包括图标等设置。要保留配置，请在整目录操作前另存副本，或单独解密该文件。转换成功会永久删除源文件，请先用副本验证并单独备份密钥。

## 成品

| 项目 | 核验结果 |
| --- | --- |
| 程序 | [YinXia.exe](YinXia.exe)，单文件免安装 |
| 系统 | Windows 10 1607 及以上版本或 Windows 11，amd64（x64） |
| 大小 | 2,570,240 字节 |
| SHA-256 | `e32f80c9a9ac95be7a2af47fee962246cb99d6c4d76f5968a61fc557da1e403a` |
| 格式 | PE32+，x86-64，Windows GUI，子系统值 2 |
| 工具链 | go1.27.5 linux/amd64，目标 windows/amd64，CGO_ENABLED=0 |
| 标题与资源 | 窗口标题「隐匣（YinXia）  v1.0.7」，内嵌清单 `1.0.7.0`。清单、图标组和 6 幅图标已核对 |
| 依赖 | `go list -m all` 及 Windows 目标非标准库依赖列表都只有本模块 `yinxia` |

构建与格式见 [README](README.md)，操作与风险见[使用说明](使用说明.md)。修改前后以 SHA-256 核对了 `TASK.md`、`YinXia.exe.manifest`、`rsrc_windows_amd64.syso`、`icon.ico`、`icon.png`、`stream.go`、`go.mod` 和两个构建脚本，内容均未变动。

## 五项修复与回归

### 高 1　保护恢复名为 desktop.ini 的普通文件

- 改短原名窗口在文件输入框上方提示避开系统配置名。确认时和批次预检都拒绝 `desktop.ini` 及其 ASCII 大小写变体，说明 Windows 文件夹配置占用此名。文件夹短名、原本同名的文件和旧密文解名不受此限制。
- 对旧密文采用内容判定。仅在整目录解密时检查本批恢复的候选文件。通过认证及落盘复核后，先在暂存句柄上检查 INI 结构和 `[.ShellClassInfo]` 下的已知配置项，如 `LocalizedResourceName`、`IconResource` 和 `InfoTip`。空文件、仅有节名、普通文本、二进制、无可识别配置项或编码无法确认时，完整保留文件，清单提示核对。不会对这些文件设置隐藏或系统属性。
- 只有确认的配置才进入显示名处理和清理。显示名非法、超限、无法解析或冲突时保留原磁盘名，并说明原因。配置只有图标设置时也会清理。单独解密文件、已有明文和冲突跳过项不触发清理。
- 含候选文件的目录及其子树延后删源，需要同时容纳明文和密文。各级目录改名完成后，重新锁定文件、核对身份并复核内容。配置须确认已删除才删对应密文。普通文件只删除对应密文。读取、改名或复核失败时保留受影响的源密文。已提交的改名不会回滚。

`TestDesktopShortName` 验证拒绝原因和预检不动源文件。`TestDesktopOrdinaryRoundTrip` 核对原名、逐字节内容、复核和清单状态。`TestDesktopRoundTrip`、`TestDesktopNested` 检查真实配置恢复显示名、删除配置和保留其他文件。`TestV106Compatibility` 用修改前版本实际生成的旧短名密文复现并验证修复。Windows 属性另有 `TestWindowsDesktopOrdinaryVisible`，仅交叉编译。

### 高 2　只接受 desktop.ini 的 ASCII 大小写变化

改短名与配置识别共用 ASCII 比较。防覆盖的重名检查继续使用 Unicode 简单大小写折叠。`TestDesktopUnicodeRoundTrip` 为 `deſktop.ini`（U+017F）、`desKtop.ini`（U+212A）及混合变体写入真实显示名配置，验证均不进入清理流程，文件名、内容和父目录名完整往返。

### 中 1　无 BOM 的 UTF-16LE 中文注释

结合起始注释符、空白、节标记和连续对齐的 ASCII 码元判断 UTF-16LE。解析会继续检查显示名之后的内容。疑似宽字符无法确认、码元截断、代理项错误时保留文件并提示核对。单行解析缓冲上限仍为 64 KiB，过长显示名不会被截短使用。

`TestDesktopRoundTrip` 覆盖中文注释开头、加空格、带 BOM 以及超过探测范围的长中文注释。四组都按显示名改目录并清理配置。`TestDesktopOrdinaryRoundTrip` 覆盖无法确认的编码和截断。`TestDesktopReadFailure` 注入探测时、名称中途及读完名称后的读取错误。

### 低 1　删除与属性兜底的两项错误均可追溯

配置清理受阻时，在核对身份后尝试补设隐藏和系统属性。若兜底也失败，`Result.Err` 以 `errors.Join` 同时保留主因和包装后的属性错误，清单分别说明。Linux 的 `TestDesktopCleanupFailure` 用只读和替换场景验证删除或身份错误、属性兜底错误及源密文保留，`errors.Is` 可追溯身份变化和 `errors.ErrUnsupported`。Windows 实际属性操作未运行。

### 低 2　分数缩放下的按钮边界

按钮背景、外框和文字共用 `DRAWITEMSTRUCT.Bounds` 的物理边界。焦点环从该边界向内等距缩进，仅缩放间距。其他面板保留原来的逻辑坐标布局。

`TestUIButtonPhysicalBounds` 对 9 种界面的 30 个按钮位置、11 档缩放和两种绘制起点进行 660 组计算。旧算法在 330 个位置与缩放组合中有 54 个出现尺寸偏差。新算法 **660 组外框偏差均为 0 像素**，焦点环四边缩进一致。此项验证布局计算，未进行 Windows 屏幕像素比对。

## 格式兼容

文件头、分块、密钥派生、名称编码及认证格式均沿用 v1。固定合成样本用 00 至 1f 顺序字节作为密钥。每组都核对独立解名、目录路径和文件内容。

| 测试 | 生成版本 | 恢复路径 | 分块字节数 |
| --- | --- | --- | --- |
| `TestV100Compatibility` | v1.0.0 | 旧相册/合成.txt | 8、8、4，另测本版往返 |
| `TestV101Compatibility` | v1.0.1 | 样本集/Memo.txt | 8、8、2 |
| `TestV102Compatibility` | v1.0.2 | 归档/记录.txt | 8、8、2 |
| `TestV103Compatibility` | v1.0.3 | 资料/摘要.txt | 8、8、2 |
| `TestV104Compatibility` | v1.0.4 | 存档/清单.txt | 8、8、2 |
| `TestV105Compatibility` | v1.0.5 | 记录/笔记.txt | 8、8、2 |
| `TestV106Compatibility` | v1.0.6 | 档案/Desktop.INI，原为超长名普通文件 | 8、8、2 |

## 实际执行结果

使用本地工具链，`GOPROXY=off`、`GOFLAGS=-buildvcs=false`，缓存、临时文件和合成样本均在当前工作区内。复跑环境见 [README](README.md)。

| 命令 | 结果 |
| --- | --- |
| `gofmt -w *.go`、`gofmt -l *.go` | 格式化成功，复查无输出 |
| `go vet ./...` | Linux 通过，无诊断 |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...` | Windows 目标通过，无诊断 |
| `go test ./...` | Linux 1 个包通过，0 失败 |
| `go test -count=1 -json ./...` | 顶层 94 通过、0 失败、0 跳过。子测试 125 通过、0 失败、0 跳过 |
| `go test -count=1 -cover ./...` | Linux 语句覆盖率 89.3%，不含 Windows 专用代码 |
| `CGO_ENABLED=1 go test -count=1 -race ./...` | Linux 竞态检测通过，仅此项开启 cgo |
| `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go test -c -o .tmp/yinxia.test.exe .` | Windows 测试程序交叉编译成功，未执行 |
| 下方构建命令及 `./build.sh` | 两次构建均成功，`sha256sum -c` 核对产物一致 |
| `file YinXia.exe`、`objdump -x YinXia.exe`、`go version -m YinXia.exe` | 确认 PE32+、GUI 子系统、资源节、工具链、目标和禁用 cgo |
| `stat -c %s YinXia.exe`、`sha256sum YinXia.exe` | 成品表列出实测大小和摘要 |

```sh
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o YinXia.exe .
```

JSON 统计只计有 Test 字段的 pass、fail、skip 事件，按名称中是否有斜线区分顶层和子测试。另用 Go 标准库 `debug/pe` 读取成品资源目录，对照原始清单、图标组和各图标字节，并在成品中检查窗口标题和改短名、普通文件保留提示。

## 未测项

- **未在 Windows 真机或 Wine 中运行。** 尚未验证实际字体、自绘按钮和焦点环、跨屏 DPI、窗口缩放、拖放、弹窗、系统选择器、剪贴板、长清单、取消和关闭操作以及 `build.bat`。
- 12 项 Windows 专用测试仅交叉编译。未实测资源管理器显示名、系统资源解析、不同 ANSI 代码页、普通文件可见性、删除受阻时的隐藏和系统属性兜底、Rich Edit、DPAPI、附加数据流、大小写别名及暂存句柄清理。
- 未实测不同 Windows 卷、权限、重解析点、长路径、写穿透、8.3 别名、文件锁、跨机器或跨用户使用密钥。
- 读取故障采用合成注入。未做断电、强制终止、物理介质故障、磁盘写满、杀毒软件干预或超大目录压力测试。10 GiB 仅验证边界计算及超限拒绝，未传输实际 10 GiB 文件。未做第三方安全审计或代码签名。
