package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const desktopFile = "desktop.ini"

// A spelling that collides for Windows name checks need not be a shell file.
// Compare with a lowercase ASCII literal without folding Unicode lookalikes.
func asciiEqualFold(s, lower string) bool {
	if len(s) != len(lower) {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}

func looksUTF16LE(head []byte) bool {
	// A comment may start with ';' followed by thousands of non-ASCII
	// characters. Otherwise look for a run of aligned ASCII code units.
	if len(head) >= 2 && head[1] == 0 && strings.IndexByte(";#[ \t\r\n", head[0]) >= 0 {
		return true
	}
	run := 0
	for i := 0; i+1 < len(head); i += 2 {
		if head[i+1] == 0 && head[i] >= ' ' && head[i] <= '~' {
			run++
			if run >= 4 {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

// Only a recognized Shell setting in the correct section authorizes cleanup.
// A section heading alone, arbitrary INI data or a text excerpt is insufficient.
func shellSetting(key string) bool {
	for _, setting := range []string{"iconresource", "iconfile", "iconindex", "infotip",
		"confirmfileop", "nosharing", "clsid", "clsid2", "uiclsid", "flags"} {
		if asciiEqualFold(key, setting) {
			return true
		}
	}
	return false
}

// Parse the authenticated stage before assigning hidden/system attributes.
// Check the entire document, including any data following the display name.
func readDesktopName(ctx context.Context, src io.Reader) (string, error) {
	r := bufio.NewReader(src)
	head, err := r.Peek(512)
	if err != nil && err != io.EOF {
		return "", err
	}
	wide := bytes.HasPrefix(head, []byte{0xff, 0xfe})
	bomUTF8 := bytes.HasPrefix(head, []byte{0xef, 0xbb, 0xbf})
	switch {
	case wide:
		r.Discard(2)
	case bomUTF8:
		r.Discard(3)
	case bytes.HasPrefix(head, []byte{0xfe, 0xff}):
		return "", errDesktopEncoding
	default:
		wide = looksUTF16LE(head)
	}

	var line []byte
	var name string
	var nameErr error
	var section, inShell, recognized bool
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		var overflow bool
		line, overflow, err = readDesktopLine(ctx, r, line[:0], wide)
		if err == io.EOF {
			if !recognized {
				return "", errDesktopOrdinary
			}
			return name, nameErr
		}
		if err != nil {
			return "", err
		}
		s, err := decodeDesktopLine(line, wide, bomUTF8)
		if err != nil {
			return "", err
		}
		s = strings.TrimLeft(s, " \t")
		if strings.HasPrefix(s, ";") || strings.HasPrefix(s, "#") {
			continue
		}
		if s == "" && !overflow {
			continue
		}
		if strings.HasPrefix(s, "[") {
			s = strings.TrimSpace(s)
			if overflow || len(s) < 3 || !strings.HasSuffix(s, "]") {
				return "", errDesktopOrdinary
			}
			section = true
			inShell = asciiEqualFold(s, "[.shellclassinfo]")
			continue
		}
		key, value, ok := strings.Cut(s, "=")
		key = strings.TrimSpace(key)
		if !section || !ok || key == "" {
			return "", errDesktopOrdinary
		}
		if !inShell {
			continue
		}
		if !asciiEqualFold(key, "localizedresourcename") {
			if shellSetting(key) && strings.TrimSpace(value) != "" {
				recognized = true
			}
			continue
		}
		recognized = true
		if name != "" || nameErr != nil {
			continue // use the first LocalizedResourceName
		}
		if overflow {
			nameErr = errDesktopLine
			continue
		}
		value = strings.TrimLeft(value, " \t")
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		if value == "" {
			nameErr = errDesktopEmpty
		}
		name = value
	}
}

// Bound memory even for an ordinary file with no line breaks. Never use a
// truncated value as a name or silently accept an incomplete UTF-16 unit.
func readDesktopLine(ctx context.Context, r *bufio.Reader, line []byte, wide bool) ([]byte, bool, error) {
	const maxLine = 64 << 10
	overflow := false
	for {
		lo, err := r.ReadByte()
		if err == io.EOF && len(line) != 0 {
			break
		}
		if err != nil {
			return nil, false, err
		}
		var hi byte
		if wide {
			hi, err = r.ReadByte()
			if err == io.EOF {
				return nil, false, errDesktopEncoding
			}
			if err != nil {
				return nil, false, err
			}
		}
		if hi == 0 && (lo == '\r' || lo == '\n') {
			break
		}
		if hi == 0 && lo < ' ' && lo != '\t' {
			return nil, false, errDesktopEncoding
		}
		if len(line) >= maxLine {
			overflow = true
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
			continue
		}
		line = append(line, lo)
		if wide {
			line = append(line, hi)
		}
	}
	return line, overflow, nil
}

var errDesktopOrdinary = errors.New("未识别到有效的 Windows 文件夹配置")
var errDesktopLine = errors.New("显示名所在行过长")
var errDesktopEncoding = errors.New("无法识别 desktop.ini 的文字编码")
var errDesktopEmpty = errors.New("显示名为空")

func decodeDesktopLine(line []byte, wide, bomUTF8 bool) (string, error) {
	if wide {
		units := make([]uint16, len(line)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(line[2*i:])
		}
		for i := 0; i < len(units); i++ {
			if utf16.IsSurrogate(rune(units[i])) {
				if i+1 == len(units) || utf16.DecodeRune(rune(units[i]), rune(units[i+1])) == utf8.RuneError {
					return "", errDesktopEncoding
				}
				i++
			}
		}
		return string(utf16.Decode(units)), nil
	}
	if utf8.Valid(line) {
		return string(line), nil
	}
	if bomUTF8 {
		return "", errDesktopEncoding
	}
	return decodeANSI(line)
}

// The name and any warning are carried to the directory's result. Resolve
// indirect strings only after the containing file has passed verification.
type desktopName struct {
	name, warning string
	config        bool
	resolved      bool
}

func (d *desktopName) isConfig() bool { return d != nil && d.config }

func (d *desktopName) inspect(ctx context.Context, src io.Reader) error {
	name, err := readDesktopName(ctx, src)
	switch err {
	case nil:
		d.config, d.name = true, name
	case errDesktopEmpty, errDesktopLine:
		d.config = true
		d.reject(err.Error())
	case errDesktopOrdinary, errDesktopEncoding:
		d.warning = err.Error() + "，已按普通文件保留，请核对文件内容和显示名"
	default:
		return fmt.Errorf("读取 desktop.ini 失败，已保留源密文：%w", err)
	}
	return nil
}

func (d *desktopName) reject(reason string) {
	d.name = ""
	d.warning = "显示名未能设为真实文件夹名（" + reason + "）"
}

func (d *desktopName) propose(original string, resolve func(string) string) {
	if strings.HasPrefix(d.name, "@") {
		d.name = resolve(d.name)
		if d.name == "" || strings.HasPrefix(d.name, "@") {
			d.reject("无法解析资源引用，显示名可能变回磁盘名")
			return
		}
		d.resolved = true
	}
	if d.name == "" || d.name == original {
		d.name = ""
		return
	}
	if len(d.name) > maxDirName {
		d.reject(fmt.Sprintf("名称过长，文件夹名最多 %d 个 UTF-8 字节", maxDirName))
	} else if err := validateShortName(d.name, true); err != nil {
		d.reject("名称不合法，" + err.Error())
	}
}

func (d *desktopName) detail(deleted bool) string {
	if !d.config {
		return "保留原文件夹名"
	}
	var s string
	if d.resolved {
		s = "已解析资源引用。"
	}
	switch {
	case d.name != "":
		s += "已把显示名设为真实文件夹名"
	case d.warning != "":
		s += d.warning
	default:
		s += "保留原文件夹名"
	}
	if deleted {
		if d.warning != "" {
			return s + "。已保留原磁盘名，已删除 desktop.ini"
		}
		return s + "，并删除 desktop.ini"
	}
	return s + "。desktop.ini 未确认删除，请核对文件清单"
}
