package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestUIPathAndQueue(t *testing.T) {
	dir := t.TempDir()
	a, b, c := filepath.Join(dir, "甲 乙"), filepath.Join(dir, "乙"), filepath.Join(dir, "丙")
	if path, err := enteredPath("  \"" + a + "\"  "); err != nil || path != a {
		t.Fatal(path, err)
	}
	for _, path := range []string{"", ".", "relative", a + "\" \"" + b, a + "\r\n" + b, a + "*", filepath.VolumeName(dir) + string(filepath.Separator)} {
		if _, err := enteredPath(path); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
	var rows fileRows
	rows.add([]string{a, b, a})
	rows[0].status = Success
	rows.add([]string{c, b})
	if paths, indices := rows.waiting(); !reflect.DeepEqual(paths, []string{b, c}) || !reflect.DeepEqual(indices, []int{1, 2}) {
		t.Fatal(rows, paths, indices)
	}
	rows.remove(map[int]bool{1: true, 2: true})
	if paths, _ := rows.waiting(); len(paths) != 0 || len(rows) != 1 {
		t.Fatal(rows)
	}
	rows.add([]string{a})
	if len(rows) != 1 || rows[0].status != pending {
		t.Fatal(rows)
	}
}

func TestUIBatchCompletion(t *testing.T) {
	dir := t.TempDir()
	good := sample(t, filepath.Join(dir, "报告.txt"), []byte("合成数据"))
	bad := sample(t, filepath.Join(dir, "截断"), []byte(magic))
	skip := sample(t, filepath.Join(dir, ".yinxia-tmp-sample"), []byte("保留"))
	var rows fileRows
	rows.add([]string{good, bad, skip})
	paths, _ := rows.waiting()
	key := newKey()
	b := scan(t, paths...)
	tracker := b.trackRows(paths)
	log := []string{"上一批"}
	appendLine := func(line string, _ Status) { log = append(log, line) }
	s, err := prepare(t, b, key, Encrypt, nil).run(t.Context(), key, Options{
		Report: func(r Result) {
			appendLine(r.line(), r.Status)
			tracker.report(r, func(i int, status Status) { rows[i].status = status })
		},
	})
	if err != nil || s != (Summary{OK: 1, Failed: 1, Skipped: 1}) {
		t.Fatal(s, err, log)
	}
	msg := rows.finishBatch(&s, err, appendLine)
	if len(rows) != 0 || len(log) != 5 || log[0] != "上一批" || log[4] != msg || msg != "已完成　"+s.String() {
		t.Fatal(rows, log, msg)
	}
	for i, want := range []string{"【成功】" + good, "【失败】" + bad, "【跳过】" + skip} {
		if !strings.HasPrefix(log[i+1], want) {
			t.Fatal(log)
		}
	}
	rows.add([]string{bad})
	if !slices.Equal(rows, fileRows{{bad, pending}}) {
		t.Fatal("stale rows in next batch", rows)
	}
}

func TestUICancelWholeBatch(t *testing.T) {
	// Mixed directions, shortening and conflict prompts all return this
	// outcome before Plan.run, without any per-item reports.
	rows := fileRows{{"乙", pending}, {"甲", pending}}
	before := slices.Clone(rows)
	log := []string{"上一批"}
	msg := rows.finishBatch(nil, context.Canceled, func(line string, _ Status) { log = append(log, line) })
	if !slices.Equal(rows, before) || msg != "已取消，未改动文件" || !slices.Equal(log, []string{"上一批", msg}) {
		t.Fatal(rows, log)
	}
}

func TestUICancelDuringExecution(t *testing.T) {
	dir := t.TempDir()
	skip := sample(t, filepath.Join(dir, "已跳过"), []byte(magicID))
	root := filepath.Join(dir, "部分处理")
	done := sample(t, filepath.Join(root, "a"), []byte("成功"))
	active := sample(t, filepath.Join(root, "b"), []byte("中断"))
	next := sample(t, filepath.Join(root, "c"), []byte("稍后"))
	other := filepath.Join(dir, "尚未处理")
	sample(t, filepath.Join(other, "d"), []byte("稍后"))
	// Select the parent and children separately, in a different order from
	// the scan. Only the untouched child and the entire untouched root stay.
	var rows fileRows
	rows.add([]string{next, skip, root, active, other, done})
	paths, _ := rows.waiting()
	b := scan(t, paths...)
	tracker := b.trackRows(paths)
	update := func(i int, status Status) { rows[i].status = status }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	key := newKey()
	var log []string
	appendLine := func(line string, _ Status) { log = append(log, line) }
	s, err := prepare(t, b, key, Encrypt, nil).run(ctx, key, Options{
		StartFile: func(path string) {
			tracker.startFile(path, update)
			if path == active {
				cancel()
			}
		},
		Report: func(r Result) {
			appendLine(r.line(), r.Status)
			tracker.report(r, update)
		},
	})
	if err != context.Canceled || s != (Summary{OK: 1, Skipped: 6}) {
		t.Fatal(s, err, log)
	}
	msg := rows.finishBatch(&s, err, appendLine)
	if !slices.Equal(rows, fileRows{{next, pending}, {other, pending}}) ||
		len(log) != 8 || !strings.HasPrefix(log[0], "【跳过】"+skip) || !strings.HasPrefix(log[1], "【成功】"+done) ||
		!strings.HasPrefix(log[3], "【跳过】"+next) || log[7] != msg || msg != "已取消　"+s.String() || string(read(t, active)) != "中断" {
		t.Fatal(rows, log)
	}
	retry, indices := rows.waiting()
	if !slices.Equal(indices, []int{0, 1}) {
		t.Fatal(indices)
	}
	run(t, prepare(t, scan(t, retry...), key, Encrypt, nil), key, Options{}, Summary{OK: 3})
}

func TestUIDirection(t *testing.T) {
	if d, mixed := Direction(0).resolve(nil); d != Encrypt || mixed {
		t.Fatal("empty preview", d, mixed)
	}
	for _, tc := range []struct {
		b     Batch
		want  Direction
		mixed bool
	}{
		{Batch{Plain: 1}, Encrypt, false},
		{Batch{Cipher: 1}, Decrypt, false},
		{Batch{Plain: 1, Cipher: 3}, Decrypt, true},
		{Batch{Plain: 2, Cipher: 1}, Encrypt, true},
		{Batch{PlainDirs: 1, Cipher: 1}, Encrypt, true},
		{Batch{PlainDirs: 3, Cipher: 1, keepDirs: true}, Decrypt, false},
		{Batch{CipherDirs: 1}, Decrypt, false},
		{Batch{CipherDirs: 1, Plain: 2, keepDirs: true}, Encrypt, false},
	} {
		for _, manual := range []Direction{0, Encrypt, Decrypt} {
			want := tc.want
			if manual != 0 {
				want = manual
			}
			if d, mixed := manual.resolve(&tc.b); d != want || mixed != tc.mixed {
				t.Error(tc, manual, d, mixed)
			}
		}
	}
}

func manualDirectionCases(t *testing.T, check func(t *testing.T, want Direction, queued, selectFirst bool)) {
	for _, want := range []Direction{Encrypt, Decrypt} {
		for _, tc := range []struct {
			name                string
			queued, selectFirst bool
		}{
			{"input/select-first", false, true},
			{"input/toggle-first", false, false},
			{"queued/select-first", true, true},
			{"queued/toggle-first", true, false},
		} {
			t.Run(want.verb()+"/"+tc.name, func(t *testing.T) {
				check(t, want, tc.queued, tc.selectFirst)
			})
		}
	}
}

// Automatic selection must disagree with the requested action in every case.
func oppositeSample(t *testing.T, key *Key, want Direction) string {
	t.Helper()
	dir := t.TempDir()
	path := sample(t, filepath.Join(dir, "方向.txt"), []byte("合成样本"))
	if want == Encrypt {
		auto(t, key, path, 1, 0)
		path = only(t, dir)
	}
	return path
}

func TestUIManualDirection(t *testing.T) {
	manualDirectionCases(t, func(t *testing.T, want Direction, queued, selectFirst bool) {
		key := newKey()
		path := oppositeSample(t, key, want)
		before := read(t, path)
		var rows fileRows
		enter := func() {
			p, err := enteredPath(path)
			if err != nil {
				t.Fatal(err)
			}
			rows.add([]string{p})
		}
		if queued {
			enter()
		}
		var manual Direction
		if selectFirst {
			manual = want
		}
		// Unchecking folder names triggers a preview, even with no waiting rows.
		var preview *Batch
		if paths, _ := rows.waiting(); len(paths) > 0 {
			preview = scan(t, paths...)
			preview.keepDirs = true
		}
		shown, mixed := manual.resolve(preview)
		if mixed || selectFirst && shown != want {
			t.Fatal("preview", shown, mixed)
		}
		if !selectFirst {
			manual = want
		}
		if !queued {
			enter()
		}
		paths, _ := rows.waiting()
		b := scan(t, paths...)
		b.keepDirs = true
		if automatic, _ := b.choice(); automatic == want {
			t.Fatal("sample agrees with manual direction")
		}
		action, mixed := manual.resolve(b)
		if action != want || mixed {
			t.Fatalf("execute got %v, want %v, mixed %v", action, want, mixed)
		}
		run(t, prepare(t, b, key, action, nil), key, Options{}, Summary{Skipped: 1})
		if only(t, filepath.Dir(path)) != path || !bytes.Equal(read(t, path), before) {
			t.Fatal("opposite-direction source changed")
		}
	})
}

func TestKeepDirectoriesRoundTrip(t *testing.T) {
	key := newKey()
	root := filepath.Join(t.TempDir(), strings.Repeat("长", 55))
	sub := filepath.Join(root, "子目录")
	empty := filepath.Join(sub, "空")
	if err := os.MkdirAll(empty, 0700); err != nil {
		t.Fatal(err)
	}
	config := []byte("[.ShellClassInfo]\r\nLocalizedResourceName=其他名字\r\n")
	ini := sample(t, filepath.Join(sub, desktopFile), config)
	data := bytes.Repeat([]byte("合成样本"), 42)
	file := sample(t, filepath.Join(sub, "测试.txt"), data)
	before, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []Direction{Encrypt, Decrypt} {
		b := scan(t, root)
		b.keepDirs = true
		if d, mixed := b.choice(); d != action || mixed || len(b.longNames()) != 0 {
			t.Fatal(d, mixed, b.longNames())
		}
		p := prepare(t, b, key, action, nil)
		log := run(t, p, key, Options{Chunk: 16}, Summary{OK: 2, Skipped: 3})
		progress := b.trackRows([]string{root})
		var status Status
		for _, r := range log {
			progress.report(r, func(_ int, s Status) { status = s })
			if r.Status == Skipped && (r.Detail != keptDirectory || r.Published) {
				t.Fatal(r)
			}
		}
		if status != Success || !unchanged(root, before) || len(contents(t, empty)) != 0 {
			t.Fatal(status, log)
		}
		if action == Encrypt {
			for _, name := range contents(t, sub) {
				if name != "空" && !reservedCipherName(name, false) {
					t.Fatal(name)
				}
			}
		}
	}
	if !bytes.Equal(read(t, ini), config) || !bytes.Equal(read(t, file), data) {
		t.Fatal("changed content or cleaned configuration in a retained folder")
	}
}

func TestKeepEncryptedFolderAndConflicts(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, "测试")
	sample(t, filepath.Join(root, "a.txt"), []byte("合成"))
	auto(t, k, root, 2, 0)
	enc := only(t, dir)
	child := only(t, enc)
	original := read(t, child)
	other := sample(t, filepath.Join(enc, "a.txt"), []byte("已有"))
	b := scan(t, enc)
	b.keepDirs = true
	p := prepare(t, b, k, Decrypt, nil)
	if len(p.Conflicts) != 1 {
		t.Fatal(p.Conflicts)
	}
	run(t, p, k, Options{SkipConflicts: true}, Summary{Skipped: 3})
	if string(read(t, other)) != "已有" || !bytes.Equal(original, read(t, child)) {
		t.Fatal("overwritten")
	}
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	b = scan(t, enc)
	b.keepDirs = true
	run(t, prepare(t, b, k, Decrypt, nil), k, Options{}, Summary{OK: 1, Skipped: 1})
	if string(read(t, other)) != "合成" {
		t.Fatal("did not restore under unchanged ciphertext directory")
	}
}

func TestKeepDirectoryRecoveryConflict(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, "报告")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	auto(t, k, root, 1, 0)
	encryptedDir := only(t, dir)
	child := sample(t, filepath.Join(encryptedDir, "笔记"), []byte("不应改动"))
	file := sample(t, root, []byte("重名"))
	b := scan(t, file, encryptedDir)
	b.keepDirs = true
	p := prepare(t, b, k, Encrypt, nil)
	if p.recoveryGroups != 1 || len(p.Conflicts) != 2 || !strings.Contains(p.conflictPrompt().list, "【已有密文】"+encryptedDir) {
		t.Fatal(p.conflictPrompt())
	}
	run(t, p, k, Options{SkipConflicts: true}, Summary{Skipped: 3})
	if string(read(t, child)) != "不应改动" || string(read(t, file)) != "重名" {
		t.Fatal("skipping a retained directory conflict changed contents")
	}
}

func TestKeepEmptyDirectory(t *testing.T) {
	k := newKey()
	root := filepath.Join(t.TempDir(), "空文件夹")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	b := scan(t, root)
	b.keepDirs = true
	d, mixed := b.choice()
	if mixed || !strings.Contains(b.heading(d), "没有可转换的项目") {
		t.Fatal(b.heading(d))
	}
	log := run(t, prepare(t, b, k, d, nil), k, Options{}, Summary{Skipped: 1})
	if log[0].Detail != keptDirectory || len(contents(t, root)) != 0 {
		t.Fatal(log)
	}
}

func TestUIWorkingAndDeferredResults(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, "相册")
	sample(t, filepath.Join(root, desktopFile), []byte("[.ShellClassInfo]\r\nLocalizedResourceName=照片\r\n"))
	sample(t, filepath.Join(root, "图片"), []byte("合成样本"))
	auto(t, k, root, 3, 8)
	enc := only(t, dir)
	paths := []string{enc, filepath.Join(enc, contents(t, enc)[0]), filepath.Join(enc, contents(t, enc)[1])}
	b := scan(t, paths...)
	tracker := b.trackRows(paths)
	history := make([][]Status, len(paths))
	update := func(i int, s Status) { history[i] = append(history[i], s) }
	var reports int
	p := prepare(t, b, k, Decrypt, nil)
	s, err := p.run(t.Context(), k, Options{
		StartFile: func(path string) { tracker.startFile(path, update) },
		Progress: func(_, _ int64) {
			if !reflect.DeepEqual(history[0], []Status{working}) {
				t.Fatal("directory status during conversion", history)
			}
		},
		Report: func(r Result) {
			reports++
			tracker.report(r, update)
			if reports < len(p.jobs) && len(history[0]) != 1 {
				t.Fatal("directory finalized before its contents", history)
			}
		},
	})
	if err != nil || s != (Summary{OK: 3}) || string(read(t, filepath.Join(dir, "照片", "图片"))) != "合成样本" {
		t.Fatal(s, err)
	}
	for _, got := range history {
		if !reflect.DeepEqual(got, []Status{working, Success}) {
			t.Fatal(history)
		}
	}
}

func TestUIRowReports(t *testing.T) {
	root := filepath.Join(t.TempDir(), "目录")
	child := sample(t, filepath.Join(root, "正常"), []byte("测试"))
	bad := sample(t, filepath.Join(root, "截断"), []byte(magic))
	// collect normalizes this alias before linking it to the child entry.
	alias := root + string(filepath.Separator) + "." + string(filepath.Separator) + filepath.Base(child)
	paths := []string{child, root, bad, alias}
	b := scan(t, paths...)
	tracker := b.trackRows(paths)
	status := make([]Status, len(paths))
	k := newKey()
	for _, r := range run(t, prepare(t, b, k, Encrypt, nil), k, Options{}, Summary{OK: 1, Failed: 1, Skipped: 1}) {
		tracker.report(r, func(i int, s Status) { status[i] = s })
	}
	if !reflect.DeepEqual(status, []Status{Success, Failure, Failure, Success}) {
		t.Fatal(status)
	}
}

func TestKeepDirectoriesCancel(t *testing.T) {
	k := newKey()
	root := filepath.Join(t.TempDir(), "目录")
	data := bytes.Repeat([]byte("合成"), 100)
	src := sample(t, filepath.Join(root, "数据"), data)
	b := scan(t, root)
	b.keepDirs = true
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s, err := prepare(t, b, k, Encrypt, nil).run(ctx, k, Options{Chunk: 8, Progress: func(int64, int64) { cancel() }})
	if err != context.Canceled || s != (Summary{Skipped: 2}) || only(t, root) != src || !bytes.Equal(read(t, src), data) {
		t.Fatal(s, err)
	}
}
