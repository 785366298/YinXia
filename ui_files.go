package main

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
)

const (
	pending Status = "待处理"
	working Status = "处理中"
)

// A nil batch means the preview has no waiting rows yet. A manual choice
// still applies to a path in the input box. Mixed batches always need a prompt.
func (manual Direction) resolve(b *Batch) (Direction, bool) {
	d, mixed := Encrypt, false
	if b != nil {
		d, mixed = b.choice()
	}
	if manual != 0 {
		d = manual
	}
	return d, mixed
}

// An entered path must identify a specific object. In particular, an empty
// field or "." must never turn into a request to process the working tree.
func enteredPath(text string) (string, error) {
	path := strings.TrimSpace(text)
	if len(path) >= 2 && path[0] == '"' && path[len(path)-1] == '"' {
		path = path[1 : len(path)-1]
	}
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\x00\r\n\"*?") {
		return "", errors.New("请一次输入一个完整的本地路径，例如 D:\\资料\\报告.txt。")
	}
	path = filepath.Clean(path)
	if filepath.Dir(path) == path || !safeRoot(path) {
		return "", errors.New("请使用本地文件或文件夹的完整路径，不能选择整个磁盘。")
	}
	return path, nil
}

type fileRow struct {
	path   string
	status Status
}
type fileRows []fileRow

// Leave case, hard-link and 8.3 identity decisions to collect.
func (rows *fileRows) add(paths []string) {
	at := make(map[string]int, len(*rows))
	for i, row := range *rows {
		at[row.path] = i
	}
	for _, path := range paths {
		path = filepath.Clean(path)
		if i, ok := at[path]; ok {
			(*rows)[i].status = pending
			continue
		}
		at[path] = len(*rows)
		*rows = append(*rows, fileRow{path, pending})
	}
}

func (rows *fileRows) remove(selected map[int]bool) {
	i := 0
	*rows = slices.DeleteFunc(*rows, func(fileRow) bool {
		i++
		return selected[i-1]
	})
}

func (rows fileRows) waiting() (paths []string, indices []int) {
	for i, row := range rows {
		if row.status == pending {
			paths = append(paths, row.path)
			indices = append(indices, i)
		}
	}
	return
}

// Run on the UI thread after the last report. A nil summary means conversion
// never started, including cancellation at any of the confirmation dialogs.
func (rows *fileRows) finishBatch(summary *Summary, err error, appendLine func(string, Status)) string {
	var msg string
	switch {
	case summary == nil:
		if errors.Is(err, context.Canceled) {
			msg = "已取消，未改动文件"
		} else {
			msg = "未开始转换　" + err.Error()
		}
	case err == nil:
		*rows = nil
		msg = "已完成　" + summary.String()
	default:
		// Keep only untouched selections. A partially processed directory
		// can contain converted files even if its own rename never started.
		*rows = slices.DeleteFunc(*rows, func(row fileRow) bool { return row.status != pending })
		if errors.Is(err, context.Canceled) {
			msg = "已取消　" + summary.String()
		} else {
			msg = "转换已停止　" + summary.String() + "　" + err.Error()
		}
	}
	appendLine(msg, "")
	return msg
}

// A row represents a selected root, while the log includes every descendant.
// Use the actual scanner links so that aliases and overlapping selections
// receive the same results, even after a directory has changed its name.
type rowProgress struct {
	byPath    map[string]*Entry
	selected  map[*Entry]*rowState
	remaining map[*Entry]int
}

type rowState struct {
	indices []int
	started bool
	worst   Status
}

func (b *Batch) trackRows(paths []string) *rowProgress {
	t := &rowProgress{map[string]*Entry{}, map[*Entry]*rowState{}, map[*Entry]int{}}
	for i, path := range paths {
		e := b.selections[path]
		if e == nil {
			// collect keys selections by the absolute path, which Windows
			// can normalize even when the input already has a drive letter.
			if root, err := filepath.Abs(path); err == nil {
				e = b.selections[root]
			}
		}
		if e == nil {
			continue
		}
		if t.selected[e] == nil {
			t.selected[e] = new(rowState)
		}
		row := t.selected[e]
		row.indices = append(row.indices, i)
	}
	// The scan is postorder. Accumulate subtree sizes in a single pass.
	for _, e := range b.entries {
		t.byPath[e.Path] = e
		t.remaining[e]++
		if e.parent != nil {
			t.remaining[e.parent] += t.remaining[e]
		}
	}
	return t
}

func (row *rowState) show(status Status, update func(int, Status)) {
	if status == working && row.started {
		return
	}
	row.started = true
	for _, i := range row.indices {
		update(i, status)
	}
}

func (t *rowProgress) startFile(path string, update func(int, Status)) {
	for e := t.byPath[path]; e != nil; e = e.parent {
		if row := t.selected[e]; row != nil {
			row.show(working, update)
		}
	}
}

func (t *rowProgress) report(r Result, update func(int, Status)) {
	// The log still records these skips, but an untouched row stays pending.
	if r.NotStarted {
		return
	}
	for e := t.byPath[r.Path]; e != nil; e = e.parent {
		row := t.selected[e]
		if row == nil {
			continue
		}
		t.remaining[e]--
		switch {
		case r.Status == Failure:
			row.worst = Failure
		case r.Status == Skipped && r.Detail != keptDirectory && row.worst != Failure:
			row.worst = Skipped
		case r.Status == Success && row.worst == "":
			row.worst = Success
		}
		status := working
		if t.remaining[e] == 0 {
			status = row.worst
			if status == "" {
				status = Skipped
			}
		}
		row.show(status, update)
	}
}
