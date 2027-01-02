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

// Parse the authenticated stage before assigning hidden/system attributes.
// Check the entire document, including any data following the display name.
func readDesktopName(ctx context.Context, src io.Reader) (string, error) {
	r := bufio.NewReader(src)
	head, err := r.Peek(512)
	if err != nil && err != io.EOF {
		return "", err
	}
	reader := desktopReader{r: r}
	switch {
	case bytes.HasPrefix(head, []byte{0xff, 0xfe}):
		reader.wide, reader.bom = true, true
		r.Discard(2)
	case bytes.HasPrefix(head, []byte{0xef, 0xbb, 0xbf}):
		reader.bom = true
		r.Discard(3)
	case bytes.HasPrefix(head, []byte{0xfe, 0xff}):
		return "", errDesktopEncoding
	default:
		reader.wide = looksUTF16LE(head)
	}

	var config desktopConfig
	for {
		line, err := reader.readLine(ctx)
		if err == io.EOF {
			if !config.complete() {
				return "", errDesktopOrdinary
			}
			return config.name, nil
		}
		if err != nil {
			return "", err
		}
		if !config.accept(line) {
			return "", errDesktopOrdinary
		}
	}
}

var (
	errDesktopOrdinary = errors.New("未识别到完整有效的 Windows 文件夹配置")
	errDesktopEncoding = errors.New("无法确认 desktop.ini 的文字编码")
	errDesktopCorrupt  = errors.New("desktop.ini 文字编码损坏")
	errDesktopLine     = errors.New("desktop.ini 配置行过长")
)

const maxDesktopLine = 64 << 10

type desktopReader struct {
	r         *bufio.Reader
	wide, bom bool
	line      [maxDesktopLine]byte
}

func (d *desktopReader) invalidEncoding() error {
	if d.bom {
		return errDesktopCorrupt
	}
	return errDesktopEncoding
}

// A code unit is a byte or a little-endian uint16. Distinguish an odd
// trailing byte from a real read error, which must stop the conversion.
func (d *desktopReader) readUnit() (rune, error) {
	lo, err := d.r.ReadByte()
	if err != nil || !d.wide {
		return rune(lo), err
	}
	hi, err := d.r.ReadByte()
	if err == io.EOF {
		return 0, d.invalidEncoding()
	}
	return rune(lo) | rune(hi)<<8, err
}

// The storage limit never resets the decoder. Validate each UTF-16 pair or
// UTF-8 sequence across reads, even when discarding the entire comment.
func (d *desktopReader) readLine(ctx context.Context) (string, error) {
	var high rune
	var seq [utf8.UTFMax]byte
	var pending int
	var started, comment, invalidUTF8 bool
	var size int64
	line := d.line[:0]
	for {
		if size%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return "", err
			}
		}
		ch, err := d.readUnit()
		if err == io.EOF && size > 0 {
			break
		}
		if err != nil {
			return "", err
		}
		if ch == '\r' || ch == '\n' {
			break
		}
		if d.wide {
			size += 2
			switch {
			case high != 0:
				if utf16.DecodeRune(high, ch) == utf8.RuneError {
					return "", d.invalidEncoding()
				}
				high = 0
			case utf16.IsSurrogate(ch):
				if ch >= 0xdc00 {
					return "", d.invalidEncoding()
				}
				high = ch
			}
		} else {
			size++
			if pending > 0 || ch >= utf8.RuneSelf {
				seq[pending] = byte(ch)
				pending++
				if utf8.FullRune(seq[:pending]) {
					if !utf8.Valid(seq[:pending]) {
						invalidUTF8 = true
					}
					pending = 0
				}
			}
		}
		if ch < ' ' && ch != '\t' {
			return "", errDesktopOrdinary
		}
		if !started {
			if ch == ' ' || ch == '\t' {
				continue
			}
			started = true
			comment = ch == ';' || ch == '#'
		}
		if comment || size > maxDesktopLine {
			continue
		}
		if d.wide {
			line = binary.LittleEndian.AppendUint16(line, uint16(ch))
		} else {
			line = append(line, byte(ch))
		}
	}
	if high != 0 {
		return "", d.invalidEncoding()
	}
	overflow := size > maxDesktopLine
	if invalidUTF8 || pending != 0 {
		// Only a complete unmarked setting can be retried with Windows ACP.
		// Never infer a code page from a truncated or discarded byte sequence.
		if d.bom || overflow || comment {
			return "", d.invalidEncoding()
		}
		return decodeANSI(line)
	}
	if comment {
		return "", nil
	}
	if overflow {
		return "", errDesktopLine
	}
	if d.wide {
		units := make([]uint16, len(line)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(line[2*i:])
		}
		return string(utf16.Decode(units)), nil
	}
	return string(line), nil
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
	case errDesktopOrdinary, errDesktopEncoding, errDesktopCorrupt, errDesktopLine:
		d.warning = err.Error() + "。疑似普通文件，已保留，请核对"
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
