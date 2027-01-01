package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"
)

type dropItem struct {
	size, read int // UTF-16 code units, excluding the terminator
	path       string
}

type dropList struct {
	total int
	items []dropItem
}

// A nil buffer queries the size. Keep one result for every advertised index,
// including failures, so no subset can silently become a new batch.
func readDrop(total int, query func(int, []uint16) int) dropList {
	d := dropList{total: total}
	for i := 0; i < total; i++ {
		item := dropItem{size: query(i, nil)}
		if item.size > 0 && item.size < 32768 {
			buf := make([]uint16, item.size+1)
			item.read = query(i, buf)
			if item.read == item.size && buf[item.size] == 0 {
				units := buf[:item.size]
				runes := utf16.Decode(units)
				if !slices.Contains(units, 0) && slices.Equal(utf16.Encode(runes), units) {
					item.path = string(runes)
				}
			}
		}
		d.items = append(d.items, item)
	}
	return d
}

func (d dropList) paths() ([]string, error) {
	if d.total <= 0 {
		return nil, errors.New("无法取得拖入总数，本批未开始。请重新拖入或使用选择按钮。")
	}
	if len(d.items) != d.total {
		return nil, fmt.Errorf("拖入 %d 项，收到 %d 项读取记录，本批未开始。请重新选择。", d.total, len(d.items))
	}
	paths := make([]string, 0, d.total)
	first := 0
	for i, item := range d.items {
		if item.size <= 0 || item.read != item.size || strings.TrimSpace(item.path) == "" {
			if first == 0 {
				first = i + 1
			}
			continue
		}
		paths = append(paths, item.path)
	}
	if first != 0 {
		return nil, fmt.Errorf("拖入 %d 项，成功读取 %d 项，%d 项路径读取失败（首个为第 %d 项）。本批未开始，请重新拖入或使用选择按钮。", d.total, len(paths), d.total-len(paths), first)
	}
	return paths, nil
}
