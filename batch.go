package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

type Direction uint8

const (
	Encrypt Direction = iota + 1
	Decrypt
)

type Protection struct{ Exe, KeyDir string }
type Entry struct {
	Path       string
	Dir        bool
	Action     Direction
	problem    error
	parent     *Entry
	children   []*Entry
	info       os.FileInfo
	parentInfo os.FileInfo // retained for selections through different parent aliases
	head       header
}
type Batch struct {
	entries               []*Entry          // children before parents
	selections            map[string]*Entry // selected paths, including aliases and nested selections
	keepDirs              bool              // process files only, leaving every directory name untouched
	Plain, Cipher         int
	PlainDirs, CipherDirs int
}

func (b *Batch) choice() (Direction, bool) {
	p, c := b.Plain, b.Cipher
	if !b.keepDirs {
		p += b.PlainDirs
		c += b.CipherDirs
	}
	if c > p {
		return Decrypt, p > 0
	}
	// When both counts are zero, prepare still needs a valid direction
	// to build the list of failures and skips. The heading omits it.
	return Encrypt, p > 0 && c > 0
}

var errLink = errors.New("拒绝符号链接和重解析点")
var changed = errors.New("扫描后内容、文件身份或目录结构已变化，已停止处理此项")
var errProtected = errors.New("拒绝处理程序自身或密钥存放目录")

// A later scan has no recovery history. A reserved name alone cannot prove
// that a file has been restored or that its contents are damaged.
const checkRestoredFile = "请先保留副本，核对恢复清单和内容，确认后换普通名再转换。"
const legacyHint = "若这是旧版改短名后解密成功的文件，内容已恢复。" + checkRestoredFile
const legacyDirHint = "请先核对密钥指纹。若这是旧版特殊目录名，请核对上次清单中的恢复成功记录和目录内容，确认已恢复后再改用普通目录名。请勿改动尚未解密的目录名。"

var errStageName = errors.New("此名称保留给暂存文件，来源不明请另行核实。" + legacyHint)
var errCipherLikeName = errors.New("名称像密文，但未识别到密文头。" + legacyHint)
var errShortMagic = errors.New("文件只含部分隐匣标识，可能是被截断的密文。已保留源文件，请核实来源和文件长度。")

func checkPath(path string) error {
	var parts []string
	for {
		parts = append(parts, path)
		if filepath.Dir(path) == path {
			break
		}
		path = filepath.Dir(path)
	}
	for i := len(parts) - 1; i >= 0; i-- {
		st, err := os.Lstat(parts[i])
		if err != nil {
			return err
		}
		if reparse(st) {
			return errLink
		}
	}
	return nil
}

func sameOrInside(path, dir string) bool {
	if dir == "" {
		return false
	}
	dir = filepath.Clean(dir)
	return strings.EqualFold(path, dir) || strings.HasPrefix(strings.ToUpper(path), strings.ToUpper(dir+string(filepath.Separator)))
}

func (p Protection) reject(path string, st os.FileInfo) bool {
	if strings.EqualFold(p.Exe, path) || sameOrInside(path, p.KeyDir) {
		return true
	}
	if p.Exe != "" && !st.IsDir() {
		if exe, err := os.Stat(p.Exe); err == nil && os.SameFile(st, exe) {
			return true
		}
	}
	if p.KeyDir != "" {
		if dir, err := os.Stat(p.KeyDir); err == nil {
			for parent := path; ; parent = filepath.Dir(parent) {
				if info, e := os.Stat(parent); e == nil && os.SameFile(dir, info) {
					return true
				}
				if parent == filepath.Dir(parent) {
					break
				}
			}
		}
	}
	return false
}

// os.SameFile compares volume and file identity. Hard links share both, so
// require the same on-disk leaf spelling and the same parent directory too.
type selectionIndex struct {
	all, roots map[string][]*Entry
}

func (index *selectionIndex) match(e *Entry, diskName string, parent os.FileInfo) *Entry {
	if index.all == nil {
		index.all = make(map[string][]*Entry)
		index.roots = make(map[string][]*Entry)
	}
	// A child can overlap a previously selected root through a drive alias.
	// Two directory enumerations never need a pairwise comparison.
	candidates := index.roots[diskName]
	if e.parent == nil {
		candidates = index.all[diskName]
	}
	for _, prior := range candidates {
		if os.SameFile(prior.info, e.info) && os.SameFile(prior.parentInfo, parent) {
			return prior
		}
	}
	e.parentInfo = parent
	index.all[diskName] = append(index.all[diskName], e)
	if e.parent == nil {
		index.roots[diskName] = append(index.roots[diskName], e)
	}
	return nil
}

func collect(ctx context.Context, paths []string, protect Protection) (*Batch, error) {
	roots := make([]string, 0, len(paths))
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			return nil, errors.New("没有可用的路径")
		}
		root, err := filepath.Abs(path)
		if err != nil {
			return nil, err
		}
		roots = append(roots, root)
	}
	// An 8.3 alias of a child can be shorter than its selected parent.
	sep := string(filepath.Separator)
	sort.SliceStable(roots, func(i, j int) bool { return strings.Count(roots[i], sep) < strings.Count(roots[j], sep) })
	b := new(Batch)
	seen := map[string]*Entry{}
	byName := selectionIndex{}
	var scan func(string, *Entry)
	scan = func(path string, parent *Entry) {
		if ctx.Err() != nil || seen[path] != nil {
			return
		}
		selected := path
		e := &Entry{Path: path, parent: parent}
		seen[selected] = e
		defer func() {
			if e == nil {
				return
			}
			if parent != nil {
				parent.children = append(parent.children, e)
			}
			b.entries = append(b.entries, e)
		}()
		if parent == nil {
			if filepath.Dir(path) == path || !safeRoot(path) {
				e.problem = errors.New("不支持盘符根目录或特殊设备路径")
				return
			}
			if e.problem = checkPath(path); e.problem != nil {
				return
			}
		}
		st, err := os.Lstat(path)
		if err != nil {
			e.problem = err
			return
		}
		if reparse(st) {
			e.problem = errLink
			return
		}
		e.info = st
		e.Dir = st.IsDir()
		// Pin the identity before opening the file for reading on Windows.
		if !os.SameFile(st, st) {
			e.problem = changed
			return
		}
		name := filepath.Base(path)
		if parent == nil {
			name, err = selectedName(path)
			if err != nil {
				e.problem = err
				return
			}
			if name != filepath.Base(path) {
				path = sibling(path, name)
				if !unchanged(path, st) {
					e.problem = changed
					return
				}
				e.Path = path
			}
		}
		if len(roots) > 1 {
			var parentInfo os.FileInfo
			if parent != nil {
				parentInfo = parent.info
			} else {
				parentInfo, err = os.Lstat(filepath.Dir(path))
				if err != nil {
					e.problem = err
					return
				}
			}
			if prior := byName.match(e, name, parentInfo); prior != nil {
				if parent != nil && prior.parent == nil {
					prior.parent = parent
					parent.children = append(parent.children, prior)
				}
				seen[selected] = prior
				e = nil
				return
			}
		}
		if stageName(filepath.Base(path)) {
			e.problem = errStageName
			return
		}
		if protect.reject(path, st) {
			e.problem = errProtected
			return
		}
		if e.Dir {
			e.Action = Encrypt
			if reservedCipherName(filepath.Base(path), true) {
				e.Action = Decrypt
				b.CipherDirs++
			} else {
				b.PlainDirs++
			}
			children, err := os.ReadDir(path)
			if err != nil {
				e.problem = err
				return
			}
			for _, child := range children {
				if ctx.Err() != nil {
					return
				}
				scan(filepath.Join(path, child.Name()), e)
			}
			return
		}
		if !st.Mode().IsRegular() {
			e.problem = errors.New("仅支持普通文件和文件夹")
			return
		}
		if e.problem = e.inspect(); e.problem == nil {
			if e.Action == Decrypt {
				b.Cipher++
			} else {
				b.Plain++
			}
		}
	}
	for _, path := range roots {
		scan(path, nil)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	b.selections = make(map[string]*Entry, len(roots))
	for _, root := range roots {
		b.selections[root] = seen[root]
	}
	return b, nil
}

func (e *Entry) inspect() error {
	f, err := os.Open(e.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(e.info, st) || !st.Mode().IsRegular() {
		return changed
	}
	e.info = st
	var first [len(magic)]byte
	n := int(min(st.Size(), int64(len(first))))
	if err := readFull(f, first[:n]); err != nil {
		return readFailure("读取文件标识", err)
	}
	// Require the entire six-byte identifier. Only the CR/LF may be missing.
	if n >= len(magicID) && n < len(magic) && string(first[:n]) == magic[:n] {
		return errShortMagic
	}
	if string(first[:n]) == magic {
		e.Action = Decrypt
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if e.head, err = readHeader(f); err != nil {
			return err
		}
		if size := e.head.diskSize(); size != st.Size() {
			if st.Size() < size {
				return errors.New("密文长度不足，文件可能已截断")
			}
			return errors.New("密文长度超出预期，文件尾可能有多余数据")
		}
		return nil
	}
	// Fail closed when a damaged or truncated encrypted file lost its magic.
	base := filepath.Base(e.Path)
	if n == len(magic) && almostMagic(first) && st.Size() >= headerSize {
		// A renamed ciphertext may have lost its marker in a one-byte edit.
		var rest [headerSize - len(magic)]byte
		if err := readFull(f, rest[:]); err != nil {
			return readFailure("读取疑似密文固定头", err)
		}
		if rest[0] == formatVersion && rest[len(rest)-1] > 0 {
			return malformed
		}
	}
	if reservedCipherName(base, false) {
		return errCipherLikeName
	}
	if st.Size() > maxSize {
		return errors.New("超过单文件 10 GiB 上限")
	}
	e.Action = Encrypt
	return nil
}

func (b *Batch) longNames() []*Entry {
	var list []*Entry
	for _, e := range b.entries {
		if !(e.Dir && b.keepDirs) && e.problem == nil && e.Action == Encrypt && len(filepath.Base(e.Path)) > limit(e.Dir) {
			list = append(list, e)
		}
	}
	return list
}

type job struct {
	*Entry
	target         string
	problem        error
	targetGroup    *targetConflict
	recoveryGroup  int // one-based, zero when the recovery name is unique
	parentConflict bool
}

func (j *job) hasConflict() bool {
	return j.targetGroup != nil || j.recoveryGroup != 0
}

type Plan struct {
	keepDirs       bool
	jobs           []*job
	Conflicts      []string // source paths, one per conflicting job
	recoveryGroups int
	action         Direction
	key            *Key
	fingerprint    string
}

// Compare only leaf names case-insensitively. A walked directory has a unique
// Entry. Individually selected roots can refer to one parent through aliases.
type nameKey struct {
	parent *Entry
	name   string
}

type nameIndex map[nameKey][]*job

func (index nameIndex) lookup(j *job, key nameKey) *job {
	for _, first := range index[key] {
		if j.parent != nil || filepath.Dir(first.Path) == filepath.Dir(j.Path) || os.SameFile(first.parentInfo, j.parentInfo) {
			return first
		}
	}
	return nil
}

// SimpleFold visits an EqualFold class in increasing order, wrapping back
// to its smallest rune. Use that rune only for comparison, never for output.
func foldName(name string) string {
	return strings.Map(func(r rune) rune {
		for {
			next := unicode.SimpleFold(r)
			if next <= r {
				return next
			}
			r = next
		}
	}, name)
}

func (j *job) nameKey(name string) nameKey {
	return nameKey{j.parent, foldName(name)}
}

// Reserve the name, returning the first job to claim it in this directory.
func (index nameIndex) reserve(j *job, name string) *job {
	key := j.nameKey(name)
	if first := index.lookup(j, key); first != nil {
		return first
	}
	index[key] = append(index[key], j)
	return nil
}

func (p *Plan) groupRecovery(first, j *job) {
	if first.recoveryGroup == 0 {
		p.recoveryGroups++
		first.recoveryGroup = p.recoveryGroups
	}
	j.recoveryGroup = first.recoveryGroup
}

type targetConflict struct {
	existing entryKind
	jobs     []*job
}

// Reuse the reservation's first job so parent aliases and case variants
// are grouped exactly as they were during preflight.
func (j *job) groupTarget(first *job, existing entryKind) {
	if first == nil {
		if existing == 0 {
			return
		}
		j.targetGroup = &targetConflict{}
	} else {
		if first.targetGroup == nil {
			first.targetGroup = &targetConflict{jobs: []*job{first}}
		}
		j.targetGroup = first.targetGroup
	}
	g := j.targetGroup
	g.existing |= existing
	g.jobs = append(g.jobs, j)
}

// A renamed ciphertext still carries its original token in the file header.
func (e *Entry) recoveryName(k *Key) (string, error) {
	token := e.head.token
	if e.Dir {
		token = filepath.Base(e.Path)
	}
	return k.decodeName(token, e.Dir)
}

type conflictPrompt struct {
	title, heading, advice, list string
}

func (g *targetConflict) appendLines(lines []string, number int) []string {
	header := fmt.Sprintf("第 %d 组　", number)
	if g.existing&existingFile != 0 {
		header += "【已有文件】"
	}
	if g.existing&existingDir != 0 {
		header += "【已有文件夹】"
	}
	if len(g.jobs) > 1 {
		header += "【同批重名】"
	}
	first := g.jobs[0]
	label := "目标　"
	if first.Action == Decrypt {
		label = "恢复目标　"
	}
	lines = append(lines, header, label+first.target)
	name := filepath.Base(first.target)
	for _, j := range g.jobs {
		line := "来源　" + j.Path
		if other := filepath.Base(j.target); other != name {
			line += "　（目标名 " + other + "）"
		}
		lines = append(lines, line)
	}
	return lines
}

func (p *Plan) conflictPrompt() conflictPrompt {
	groups := make([][]string, p.recoveryGroups+1)
	var targets []string
	count := 0
	for _, j := range p.jobs {
		if n := j.recoveryGroup; n != 0 {
			path := j.Path
			if j.Action == Decrypt {
				path = "【已有密文】" + path
			}
			groups[n] = append(groups[n], path)
		}
		if g := j.targetGroup; g != nil && g.jobs[0] == j {
			count++
			targets = g.appendLines(targets, p.recoveryGroups+count)
		}
	}
	if p.recoveryGroups == 0 {
		return conflictPrompt{
			title:   "发现同名目标",
			heading: fmt.Sprintf("有 %d 组目标冲突，涉及 %d 项", count, len(p.Conflicts)),
			advice:  "已有文件和文件夹不会被覆盖。可跳过整组，或取消整批。",
			list:    strings.Join(targets, "\r\n"),
		}
	}
	var lines []string
	for i := 1; i < len(groups); i++ {
		lines = append(lines, fmt.Sprintf("第 %d 组", i))
		lines = append(lines, groups[i]...)
	}
	if len(targets) > 0 {
		lines = append(lines, "其他同名目标")
		lines = append(lines, targets...)
	}
	return conflictPrompt{
		title:   "加密前发现恢复名冲突",
		heading: fmt.Sprintf("有 %d 组恢复名相同或仅大小写不同", p.recoveryGroups),
		advice:  "同组项目无法一起原地恢复。请放到不同文件夹分开处理。",
		list:    strings.Join(lines, "\r\n"),
	}
}

type entryKind uint8

const (
	existingFile entryKind = 1 << iota
	existingDir
)

func kindOf(dir bool) entryKind {
	if dir {
		return existingDir
	}
	return existingFile
}

type directoryIndex map[string]map[string]entryKind

func (index directoryIndex) lookup(path string) (entryKind, error) {
	parent := filepath.Dir(path)
	if _, ok := index[parent]; !ok {
		names, err := os.ReadDir(parent)
		if err != nil {
			return 0, err
		}
		index[parent] = make(map[string]entryKind, len(names))
		for _, n := range names {
			index[parent][foldName(n.Name())] |= kindOf(n.IsDir())
		}
	}
	if kind := index[parent][foldName(filepath.Base(path))]; kind != 0 {
		return kind, nil
	}
	st, err := os.Lstat(path) // includes short name aliases on Windows
	if err == nil {
		return kindOf(st.IsDir()), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	}
	return 0, nil
}

// Validate all proposed recovery names without touching their source paths.
func (b *Batch) prepare(ctx context.Context, k *Key, action Direction, short map[string]string) (*Plan, error) {
	if k == nil || action != Encrypt && action != Decrypt {
		return nil, errors.New("请先设置密钥并选择转换方向")
	}
	plan := &Plan{keepDirs: b.keepDirs, action: action, key: k, fingerprint: k.fingerprint()}
	targets := nameIndex{}
	recoveries := nameIndex{}
	proposed := nameIndex{}
	index := directoryIndex{}
	for _, e := range b.entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		j := &job{Entry: e, problem: e.problem}
		plan.jobs = append(plan.jobs, j)
		if j.problem != nil || e.Action != action || e.Dir && b.keepDirs {
			continue
		}
		name := filepath.Base(e.Path)
		if action == Encrypt {
			if len(name) > limit(e.Dir) {
				s, ok := short[e.Path]
				if !ok {
					return nil, fmt.Errorf("需要改短名称：%s", e.Path)
				}
				if err := validateShortName(s, e.Dir); err != nil {
					return nil, fmt.Errorf("%s：%w", e.Path, err)
				}
				path := sibling(e.Path, s)
				existing, err := index.lookup(path)
				if err != nil {
					return nil, err
				}
				if existing != 0 || proposed.reserve(j, s) != nil {
					return nil, fmt.Errorf("新名称与已有或计划名称冲突：%s", path)
				}
				name = s
			}
			recoveryName := name
			name, j.problem = k.encodeName(recoveryName, e.Dir)
			if j.problem == nil {
				if first := recoveries.reserve(j, recoveryName); first != nil {
					plan.groupRecovery(first, j)
				}
			}
		} else {
			name, j.problem = e.recoveryName(k)
			if e.Dir && errors.Is(j.problem, badName) {
				j.problem = fmt.Errorf("%w。%s", j.problem, legacyDirHint)
			}
		}
		if j.problem != nil {
			continue
		}
		j.target = sibling(e.Path, name)
		existing, err := index.lookup(j.target)
		if err != nil {
			j.problem = err
			continue
		}
		j.groupTarget(targets.reserve(j, name), existing)
	}
	// Match existing ciphertext only against this batch's new encryptions.
	// Do this after indexing all plaintexts so order doesn't matter. A failed
	// name check must not turn an opposite-direction skip into a failure.
	if action == Encrypt && len(recoveries) != 0 && b.Cipher+b.CipherDirs > 0 {
		for _, j := range plan.jobs {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			// Even a retained encrypted folder still has a recovery name.
			// Do not create a file that would conflict with it on a later restore.
			if j.Action != Decrypt || j.problem != nil {
				continue
			}
			name, err := j.recoveryName(k)
			if err != nil {
				continue
			}
			if first := recoveries.lookup(j, j.nameKey(name)); first != nil {
				plan.groupRecovery(first, j)
			}
		}
	}
	// A folder that the user chose to skip must retain all its contents.
	byEntry := make(map[*Entry]*job, len(plan.jobs))
	for _, j := range plan.jobs {
		byEntry[j.Entry] = j
	}
	for i := len(plan.jobs) - 1; i >= 0; i-- {
		j := plan.jobs[i]
		if parent := byEntry[j.parent]; parent != nil {
			j.parentConflict = parent.hasConflict() || parent.parentConflict
		}
		if j.hasConflict() {
			plan.Conflicts = append(plan.Conflicts, j.Path)
		}
		if len(proposed) != 0 && j.target != "" && proposed.lookup(j, j.nameKey(filepath.Base(j.target))) != nil {
			return nil, fmt.Errorf("与计划名称冲突：%s", j.target)
		}
	}
	return plan, nil
}
