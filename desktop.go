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

// Only inspect the authenticated output. Keep memory bounded even if a large
// ordinary file was named desktop.ini. Never use a truncated value as a name.
func readDesktopName(ctx context.Context, src io.Reader) (string, error) {
	r := bufio.NewReader(src)
	head, err := r.Peek(4)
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
	case len(head) >= 4 && head[1] == 0 && head[3] == 0:
		wide = true // BOM-less UTF-16LE with an ASCII section or comment
	}
	const maxLine = 64 << 10
	var line []byte
	inShell := false
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		line = line[:0]
		overflow := false
		for {
			lo, err := r.ReadByte()
			if err == io.EOF {
				if len(line) == 0 {
					return "", nil
				}
				break
			}
			if err != nil {
				return "", err
			}
			var hi byte
			if wide {
				hi, err = r.ReadByte()
				if err == io.EOF {
					return "", errDesktopEncoding
				}
				if err != nil {
					return "", err
				}
			}
			if hi == 0 && (lo == '\r' || lo == '\n') {
				break
			}
			if len(line) >= maxLine {
				overflow = true
				if err := ctx.Err(); err != nil {
					return "", err
				}
				continue
			}
			line = append(line, lo)
			if wide {
				line = append(line, hi)
			}
		}
		s, err := decodeDesktopLine(line, wide, bomUTF8)
		if err != nil {
			return "", err
		}
		s = strings.TrimLeft(s, " \t")
		if strings.HasPrefix(s, "[") {
			inShell = !overflow && strings.EqualFold(strings.TrimSpace(s), "[.ShellClassInfo]")
			continue
		}
		if !inShell {
			continue
		}
		key, value, ok := strings.Cut(s, "=")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "LocalizedResourceName") {
			continue
		}
		if overflow {
			return "", errDesktopLine
		}
		value = strings.TrimLeft(value, " \t")
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		if value == "" {
			return "", errDesktopEmpty
		}
		return value, nil
	}
}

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
	resolved      bool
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
