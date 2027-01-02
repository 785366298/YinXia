package main

import (
	"strconv"
	"strings"
)

// Cleanup requires a complete display name or icon setting. Other recognized
// fields may accompany it, but cannot authorize deletion by themselves.
type desktopConfig struct {
	view, mode             bool
	seen                   map[string]bool // nil until [.ShellClassInfo]
	name                   string
	inlineIndex, iconIndex string
}

func (c *desktopConfig) complete() bool {
	resource, file := c.seen["iconresource"], c.seen["iconfile"]
	if c.view && !c.mode {
		return false
	}
	// IconFile requires a separate index. IconResource may include its own.
	if c.iconIndex == "" {
		if file || resource && c.inlineIndex == "" {
			return false
		}
	} else if !resource && !file || c.inlineIndex != "" && c.inlineIndex != c.iconIndex {
		return false
	}
	return c.name != "" || resource || file
}

func (c *desktopConfig) accept(line string) bool {
	if line == "" {
		return true
	}
	if line[0] == '[' {
		section := strings.TrimRight(line, " \t")
		switch {
		case c.seen == nil && asciiEqualFold(section, "[.shellclassinfo]"):
			c.seen = make(map[string]bool)
		case c.seen != nil && !c.view && asciiEqualFold(section, "[viewstate]"):
			c.view = true
		default:
			return false
		}
		return true
	}
	key, value, ok := strings.Cut(line, "=")
	if !ok || c.seen == nil {
		return false
	}
	key = strings.TrimRight(key, " \t")
	value = strings.TrimLeft(value, " \t")
	if c.view {
		if c.mode || !asciiEqualFold(key, "mode") || len(value) != 1 || value[0] < '1' || value[0] > '8' {
			return false
		}
		c.mode = true
		return true
	}
	for _, ch := range key {
		if ch > 127 {
			return false
		}
	}
	key = strings.ToLower(key)
	if c.seen[key] {
		return false
	}
	value, ok = desktopValue(key, value)
	if !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "待填写", "待填", "待定", "草稿", "todo", "tbd", "placeholder":
		return false
	}
	c.seen[key] = true
	switch key {
	case "localizedresourcename":
		c.name = value
		if strings.HasPrefix(value, "@") {
			return desktopReference(value)
		}
		return validateShortName(value, true) == nil
	case "iconresource":
		path, index, inline := strings.Cut(value, ",")
		c.inlineIndex = strings.TrimSpace(index)
		return desktopResourcePath(path, true) && (!inline || desktopIndex(c.inlineIndex))
	case "iconfile":
		return desktopResourcePath(value, true)
	case "iconindex":
		c.iconIndex = strings.TrimSpace(value)
		return desktopIndex(c.iconIndex)
	case "infotip":
		return !strings.HasPrefix(value, "@") || desktopReference(value)
	case "confirmfileop", "nosharing":
		return value == "0" || value == "1"
	case "flags":
		_, err := strconv.ParseUint(value, 10, 32)
		return err == nil
	}
	return false
}

func desktopValue(key, value string) (string, bool) {
	if !strings.ContainsAny(value, `"'`) {
		// Keep trailing spaces on unquoted names so validation can reject them.
		return value, true
	}
	value = strings.TrimRight(value, " \t")
	quoted := value
	ref := (key == "localizedresourcename" || key == "infotip") && strings.HasPrefix(value, "@")
	if ref {
		quoted = value[1:]
	}
	if len(quoted) < 2 || (quoted[0] != '"' && quoted[0] != '\'') {
		return "", false
	}
	inner, rest, closed := strings.Cut(quoted[1:], quoted[:1])
	if !closed || strings.ContainsAny(inner, `"'`) {
		return "", false
	}
	if rest == "" && !ref {
		return inner, true
	}
	// Only IconResource="path",index and @"module",index can quote just
	// the path. Leave both parts intact for path and integer validation.
	return value, (key == "iconresource" || ref) && quoted[0] == '"' && strings.HasPrefix(rest, ",")
}

func desktopIndex(value string) bool {
	_, err := strconv.ParseInt(value, 10, 32)
	return err == nil
}

func desktopReference(value string) bool {
	path, index, ok := strings.Cut(value[1:], ",")
	return ok && desktopIndex(index) && desktopResourcePath(path, false)
}

// Check Windows path syntax without opening anything referenced by the INI.
// Relative icon files may still have their encrypted names at this stage.
func desktopResourcePath(path string, icon bool) bool {
	if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	path = strings.ReplaceAll(path, "/", "\\")
	switch {
	case len(path) >= 3 && path[1:3] == ":\\":
		if drive := path[0] | 0x20; drive < 'a' || drive > 'z' {
			return false
		}
		path = path[3:]
	case strings.HasPrefix(path, ".\\"):
		path = path[2:]
	case strings.HasPrefix(path, "%"):
		root, rest, ok := strings.Cut(path, "\\")
		if !ok || !(asciiEqualFold(root, "%systemroot%") || asciiEqualFold(root, "%windir%")) {
			return false
		}
		path = rest
	}
	if strings.ContainsAny(path, "%,") {
		return false
	}
	var base string
	for part := range strings.SplitSeq(path, "\\") {
		if validateName(part, false) != nil {
			return false
		}
		base = part
	}
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 {
		return false
	}
	switch strings.ToLower(base[dot:]) {
	case ".dll", ".exe", ".cpl", ".mun":
		return true
	case ".ico", ".icl":
		return icon
	}
	return false
}
