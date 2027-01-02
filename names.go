package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	prefix      = "yx-"
	suffix      = ".yinxia"
	nonceSize   = 12
	tagSize     = 16
	maxFileName = (255-len(prefix)-len(suffix))*3/4 - nonceSize - tagSize
	maxDirName  = (255-len(prefix))*3/4 - nonceSize - tagSize
)

func limit(dir bool) int {
	if dir {
		return maxDirName
	}
	return maxFileName
}

func validateName(name string, dir bool) error {
	if len(name) > limit(dir) {
		return fmt.Errorf("原名为 %d 字节，最多 %d 字节（含扩展名）", len(name), limit(dir))
	}
	if name == "" || !utf8.ValidString(name) || strings.ContainsAny(name, "<>:\"/\\|?*") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") || strings.IndexFunc(name, func(r rune) bool { return r < 32 }) >= 0 {
		return errors.New("名称为空或含有 Windows 不允许的字符、结尾空格或句点")
	}
	base, _, _ := strings.Cut(name, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "CLOCK$":
		return errors.New("请避开 Windows 保留设备名")
	}
	if (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && utf8.RuneCountInString(base) == 4 && strings.ContainsAny(base[3:], "0123456789¹²³") {
		return errors.New("请避开 Windows 保留设备名")
	}
	return nil
}

var nameEncoding = base64.RawURLEncoding.Strict()
var badName = errors.New("名称无效、被改动或密钥不匹配")

func nameAAD(dir bool) []byte {
	if dir {
		return []byte("YinXia/v1/directory")
	}
	return []byte("YinXia/v1/file")
}

func (k *Key) encodeName(name string, dir bool) (string, error) {
	if err := validateName(name, dir); err != nil {
		return "", err
	}
	a, err := k.aead(nil, "name")
	if err != nil {
		return "", err
	}
	nonce := make([]byte, nonceSize)
	rand.Read(nonce)
	data := a.Seal(nonce, nonce, []byte(name), nameAAD(dir))
	token := prefix + nameEncoding.EncodeToString(data)
	if !dir {
		token += suffix
	}
	return token, nil
}

func (k *Key) decodeName(token string, dir bool) (string, error) {
	if len(token) > 255 || !strings.HasPrefix(token, prefix) {
		return "", badName
	}
	raw := token[len(prefix):]
	if !dir {
		if !strings.HasSuffix(raw, suffix) {
			return "", badName
		}
		raw = strings.TrimSuffix(raw, suffix)
	}
	data, err := nameEncoding.DecodeString(raw)
	if err != nil || len(data) <= nonceSize+tagSize || nameEncoding.EncodeToString(data) != raw {
		return "", badName
	}
	a, err := k.aead(nil, "name")
	if err != nil {
		return "", err
	}
	plain, err := a.Open(nil, data[:nonceSize], data[nonceSize:], nameAAD(dir))
	if err != nil || validateName(string(plain), dir) != nil {
		return "", badName
	}
	return string(plain), nil
}

func looksEncoded(name string) bool {
	return strings.HasPrefix(name, prefix) && len(name) >= len(prefix)+nameEncoding.EncodedLen(nonceSize+tagSize+1)
}

func reservedCipherName(name string, dir bool) bool {
	return looksEncoded(name) && (dir || strings.HasSuffix(strings.ToLower(name), suffix))
}

func stageName(name string) bool { return strings.HasPrefix(name, ".yinxia-tmp-") }

// Only newly proposed names must be safe to scan again. Existing ciphertext
// may authenticate a recovery name accepted by an earlier release.
func validateShortName(name string, dir bool) error {
	if err := validateName(name, dir); err != nil {
		return err
	}
	if !dir && asciiEqualFold(name, desktopFile) {
		return errors.New("desktop.ini 是 Windows 文件夹配置文件名，改短文件名时请换一个名称（不区分大小写）")
	}
	if reservedCipherName(name, dir) {
		return errors.New("此名称会被识别为疑似密文，请换一个不以 yx- 开头的短名")
	}
	if stageName(name) {
		return errors.New("此名称保留给暂存文件，请换一个短名")
	}
	return nil
}

func (k *Key) decodePasted(line string) (string, error) {
	line = strings.Trim(strings.TrimSpace(line), "\"' \t/\\")
	if i := strings.LastIndexAny(line, "/\\"); i >= 0 {
		line = line[i+1:]
	}
	line = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, line)
	if len(line) >= len(suffix) && strings.EqualFold(line[len(line)-len(suffix):], suffix) {
		line = line[:len(line)-len(suffix)]
	}
	tryName := func(token string) (string, error) {
		if name, err := k.decodeName(token+suffix, false); err == nil {
			return name, nil
		}
		return k.decodeName(token, true)
	}
	// The Base64url body can itself start with "yx-". Prefer a complete name.
	if strings.HasPrefix(line, prefix) {
		if name, err := tryName(line); err == nil {
			return name, nil
		}
	}
	return tryName(prefix + line)
}

func (k *Key) decodeLines(input string) string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(input, "\r", "\n"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, err := k.decodePasted(line)
		if err != nil {
			name = "【失败】" + err.Error()
		}
		out = append(out, name)
	}
	return strings.Join(out, "\r\n")
}

func sibling(path, name string) string { return filepath.Join(filepath.Dir(path), name) }
