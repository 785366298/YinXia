package main

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestDropCompleteness(t *testing.T) {
	paths := []string{"C:\\一", "C:\\文件🧾", "C:\\三"}
	for _, mode := range []string{"complete", "zero", "mismatch", "empty", "invalid", "multiple", "missing", "noCount"} {
		t.Run(mode, func(t *testing.T) {
			list := readDrop(len(paths), func(i int, buf []uint16) int {
				raw := utf16.Encode([]rune(paths[i]))
				if i == 1 && mode == "zero" || i > 0 && mode == "multiple" {
					if buf != nil {
						t.Fatal("queried an invalid size")
					}
					return 0
				}
				if buf == nil {
					return len(raw)
				}
				if len(buf) != len(raw)+1 {
					t.Fatal(len(buf))
				}
				copy(buf, raw)
				if i == 1 {
					switch mode {
					case "mismatch":
						return len(raw) - 1
					case "empty":
						buf[0] = 0
					case "invalid":
						buf[0] = 0xdc00
					}
				}
				return len(raw)
			})
			if len(list.items) != 3 || list.total != 3 {
				t.Fatal(list)
			}
			switch mode {
			case "missing":
				list.items = list.items[:2]
			case "noCount":
				list = dropList{}
			}
			got, err := list.paths()
			if mode == "complete" {
				if err != nil || !slices.Equal(got, paths) {
					t.Fatal(got, err)
				}
				return
			}
			if err == nil || got != nil || !strings.Contains(err.Error(), "本批未开始") {
				t.Fatal(got, err)
			}
			if mode != "missing" && mode != "noCount" && (!strings.Contains(err.Error(), "第 2 项") || !strings.Contains(err.Error(), "拖入 3 项")) {
				t.Fatal(err)
			}
			if mode == "multiple" && !strings.Contains(err.Error(), "2 项路径读取失败") {
				t.Fatal(err)
			}
		})
	}
}
