package main

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Captured from v1.0.0 before updating the code. The synthetic key contains
// bytes 00..1f. The 20-byte file was encrypted in three 8/8/4-byte chunks.
func TestV100Compatibility(t *testing.T) {
	const folder = "yx-tuCJsRqo47YtydwykrTSi2Rc1CGPqAErvixXkbYlxmZBhes3Cg"
	const file = "yx-45UKG8eHtrvBpXHhgPRqweWD7DkfgDKmnuleCgr5V5rXeS41OQ4.yinxia"
	const data = "WUlOWElBDQoBc4djXK0+FHzZqVdRrH7YXwAAAAgAAAAAAAAAFD15eC00NVVLRzhlSHRydkJwWEhoZ1BScXdlV0Q3RGtmZ0RLbW51bGVDZ3I1VjVyWGVTNDFPUTQueWlueGlhvKprG1PvoOHp7kh/np1dvglN56viovAvpLigs3EoBx18SsSFTKYV6MrrnBb+eGuIFdGmeaUt0iz39ELyS91bH4JTFSk="
	const legacyShort = "yx-7R3zDuLNiFb11I-JcVspDKP2Hz_GQjACdP55cK7ej6BHfRwNU-lzcjbllXuKmyRdR0sLUOz4lzaPkrAZthkqrLM2I3rM84f366Q9iuo"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file + "\n" + legacyShort); got != "旧相册\r\n合成.txt\r\nyx-"+strings.Repeat("z", 46) {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	for i := 0; i < 2; i++ {
		if i != 0 {
			auto(t, k, only(t, dir), 2, 0)
		}
		auto(t, k, only(t, dir), 2, 0)
		path := only(t, only(t, dir))
		if path != filepath.Join(dir, "旧相册", "合成.txt") || string(read(t, path)) != "YinXia\x00兼容样本\n" {
			t.Fatal(path)
		}
	}
}

// Compatibility fixture captured with the unmodified v1.0.1 converter.
// The synthetic key contains bytes 00..1f, with 8/8/2-byte file chunks.
func TestV101Compatibility(t *testing.T) {
	const folder = "yx-IRc8Lu54MXcvYHBfnRtzq5NN7IYQRL0dvJfpHbSODOSNMfOKVw"
	const file = "yx-m-qEALv-DhMhylz_50NV7Q2Iss3FP8BiT_zpexS2ijzC7miG.yinxia"
	const data = "WUlOWElBDQoBfW/ayJzM6aA0pP5LsIN/2gAAAAgAAAAAAAAAEjp5eC1tLXFFQUx2LURoTWh5bHpfNTBOVjdRMklzczNGUDhCaVRfenBleFMyaWp6QzdtaUcueWlueGlhy7qPWV0wMoRXrL29C6mD87DxCKVO+L70kFIg6LMX3B5f9ZdUq7+GnHVFiALQ69i8ii6QvEC9AP1o7kxDAYB/ZN2Y"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file); got != "样本集\r\nMemo.txt" {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	auto(t, k, only(t, dir), 2, 0)
	path := only(t, only(t, dir))
	if path != filepath.Join(dir, "样本集", "Memo.txt") || string(read(t, path)) != "v101\x00合成数据\n" {
		t.Fatal(path)
	}
}

// Captured with the unmodified v1.0.2 converter, key 00..1f, chunks 8/8/2.
func TestV102Compatibility(t *testing.T) {
	const folder = "yx-lOWDyHs6lwd9QoQQH76BiZQBHoeN9qfa3rVKnkWOepj6Zg"
	const file = "yx-cUHt3dgOPqegJYxu4KN-FRwybCmot-veQayCp3SDVGr5NJ5ccDo.yinxia"
	const data = "WUlOWElBDQoBMl4DC5pC8jP5w71rmnwvjAAAAAgAAAAAAAAAEj15eC1jVUh0M2RnT1BxZWdKWXh1NEtOLUZSd3liQ21vdC12ZVFheUNwM1NEVkdyNU5KNWNjRG8ueWlueGlhupPIRggJLZPUPcM33nNxjiCKZHciFexiKZ0pbjbUQ+D6nZLSe1m1POdVwdMq79Fuio+rb+B9nsK8Z/6Cv3U5ydhQ"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file); got != "归档\r\n记录.txt" {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	auto(t, k, only(t, dir), 2, 0)
	path := only(t, only(t, dir))
	if path != filepath.Join(dir, "归档", "记录.txt") || string(read(t, path)) != "v102\x00合成数据\n" {
		t.Fatal(path)
	}
}

// Captured with the unmodified v1.0.3 converter, key 00..1f, chunks 8/8/2.
func TestV103Compatibility(t *testing.T) {
	const folder = "yx-VEpYjbLADnYCLFT-IjbHJ_BYRSAC1MAC2iGuyrP9-bsd9Q"
	const file = "yx-N97z9YZo50gRnefKpfc8-X8WkYWbNnuV5tnsVU5ST_uhM7aV-YU.yinxia"
	const data = "WUlOWElBDQoB/K/woECis/jyWGvRnbcYUQAAAAgAAAAAAAAAEj15eC1OOTd6OVlabzUwZ1JuZWZLcGZjOC1YOFdrWVdiTm51VjV0bnNWVTVTVF91aE03YVYtWVUueWlueGlhXF9j/toXRWKTh5SARZfBUXUZqzq8k8zd1Q8jmYc2DQL9QxPg3G1MpM+inw+bjteGjowfN0QFVkq1hhkVpInt9a7d"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file); got != "资料\r\n摘要.txt" {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	auto(t, k, only(t, dir), 2, 0)
	path := only(t, only(t, dir))
	if path != filepath.Join(dir, "资料", "摘要.txt") || string(read(t, path)) != "v103\x00合成数据\n" {
		t.Fatal(path)
	}
}

// Captured with the unmodified v1.0.4 converter, key 00..1f, chunks 8/8/2.
func TestV104Compatibility(t *testing.T) {
	const folder = "yx-IKYHOCvSIqSPIDejkihomNOmc6FUMMuLnyGNNG7Pmg2AkQ"
	const file = "yx-8p2FEADnZcyi5lkYkHaqK0vxQmFkvwex-ZDa-cEM5bPKvjp8MtU.yinxia"
	const data = "WUlOWElBDQoBtMc5aRv3Y6otkmsNGdfZcAAAAAgAAAAAAAAAEj15eC04cDJGRUFEblpjeWk1bGtZa0hhcUswdnhRbUZrdndleC1aRGEtY0VNNWJQS3ZqcDhNdFUueWlueGlhr9WH4CzbbWsj8GS9jkdTz7DdvwfoDKQIByxiztDZ4e0QSpsu8dCG3fzM8xVnjCTVoLvYqn9eg2LA1TpVaiMya0p/"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file); got != "存档\r\n清单.txt" {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	auto(t, k, only(t, dir), 2, 0)
	path := only(t, only(t, dir))
	if path != filepath.Join(dir, "存档", "清单.txt") || string(read(t, path)) != "v104\x00合成数据\n" {
		t.Fatal(path)
	}
}

// Captured with the unmodified v1.0.5 converter, key 00..1f, chunks 8/8/2.
func TestV105Compatibility(t *testing.T) {
	const folder = "yx-UFgHy-09feFpRGXXZPlSm0okWA4MN3obh9CO-jiJ_8q7cQ"
	const file = "yx-LlhmL4_rGqRLAS7s_rhvZn2L0PbhCYQBxCqMIJyWbSXU3w6RYnQ.yinxia"
	const data = "WUlOWElBDQoBYjtsRUjIaMqLeHTjybOcggAAAAgAAAAAAAAAEj15eC1MbGhtTDRfckdxUkxBUzdzX3JodlpuMkwwUGJoQ1lRQnhDcU1JSnlXYlNYVTN3NlJZblEueWlueGlhg8cILkKrP881POQtbMSqYb7FvcLvQaTCkahRnVpuoK34ZHND3Q/6yKdWJud1CREwrYgyYhs2ktG1KJEtlVAcj+Jw"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file); got != "记录\r\n笔记.txt" {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	auto(t, k, only(t, dir), 2, 0)
	path := only(t, only(t, dir))
	if path != filepath.Join(dir, "记录", "笔记.txt") || string(read(t, path)) != "v105\x00合成数据\n" {
		t.Fatal(path)
	}
}

// Captured with v1.0.6 before changing the converter. Its shortening dialog
// allowed a normal file to acquire the recovery name Desktop.INI.
func TestV106Compatibility(t *testing.T) {
	const folder = "yx-FQ71jGTy574tHqIK0oq7jQWgebWVJRJRCwqXu5D_0VIxrA"
	const file = "yx-YzYlSB3uATZB9KuDCe4l5wcZI57KdKKimcsYXQiTT-cliqHHAGUq.yinxia"
	const data = "WUlOWElBDQoBUygazO6VfUmO55DEsaQ3egAAAAgAAAAAAAAAEj55eC1ZellsU0IzdUFUWkI5S3VEQ2U0bDV3Y1pJNTdLZEtLaW1jc1lYUWlUVC1jbGlxSEhBR1VxLnlpbnhpYVXAMjkm23zpNO2uosnGyv/l7QdAuG7z9kpWKFlxbywlQYkuueWoXXHskr1I+FBWlxFJRWQmTcPzIQh/WDNfXpIgYA=="
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file); got != "档案\r\nDesktop.INI" {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	auto(t, k, only(t, dir), 2, 0)
	path := only(t, only(t, dir))
	if path != filepath.Join(dir, "档案", "Desktop.INI") || string(read(t, path)) != "v106\x00合成数据\n" {
		t.Fatal(path)
	}
}

// Captured with the unmodified v1.0.7 converter, key 00..1f, 8-byte chunks.
// This ordinary draft used to be lost on whole-directory decryption.
func TestV107Compatibility(t *testing.T) {
	const folder = "yx-hAdWAppxI54kReYvhand5kJ8cFZVSL_6mEdH9mNYLmg5rA"
	const file = "yx-xm-A7KwMdzm8PAlmSzFWH9no6jruGHEvPg8M6WT5smrEDLXrp0KM.yinxia"
	const data = "WUlOWElBDQoBZAqDPAR4TupanPyzpREdNQAAAAgAAAAAAAAAQT55eC14bS1BN0t3TWR6bThQQWxtU3pGV0g5bm82anJ1R0hFdlBnOE02V1Q1c21yRURMWHJwMEtNLnlpbnhpYXR9QQYBGXweuD1Ovsry2hvyns/DmYzu/HBSvTV+s98WSLTkUhF/3+dgsuiTJo5szGJ/Y68gNUImhpSDr6rnLinrvG0tr/vuZPVYE3ZoNWJNZ3186bQU0mN9EuDGyYWVFOtFKb+PLhKsnDfRzq5+iRaBu9Ty72lGJo5WZn/YBWAr08E38q9eHiFjITyDBDgRBeBP8E0H18778/0UP6CoyfZCIP+Aaj+ZgJprfkfc5X1puNCaPjCtNORy1/5EUQbRZscflsDbIa81Nzg6/5fRjS/J"
	const draft = "[.ShellClassInfo]\r\nIconIndex=待填写\r\n[笔记]\r\n草稿=保留\r\n"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file); got != "手稿\r\ndesktop.ini" {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	auto(t, k, only(t, dir), 2, 0)
	path := only(t, only(t, dir))
	if path != filepath.Join(dir, "手稿", desktopFile) || string(read(t, path)) != draft {
		t.Fatal(path)
	}
}

// Captured with the unmodified v1.0.8 converter, key 00..1f, chunks 8/8/2.
func TestV108Compatibility(t *testing.T) {
	const folder = "yx-iK-sAHEuCdHQKyBjEU0Eu3yfV-2Ju_TPD1JtGnDA_R4p_g"
	const file = "yx-mZw3q3nGc3mR3Fa2owlGJ4GA9qncmdc40ZTGC2aF_ynQ6gEpLog.yinxia"
	const data = "WUlOWElBDQoBUObkIlUzT+63NScIh8HnOgAAAAgAAAAAAAAAEj15eC1tWnczcTNuR2MzbVIzRmEyb3dsR0o0R0E5cW5jbWRjNDBaVEdDMmFGX3luUTZnRXBMb2cueWlueGlhqy+i4yWu446+dKdZD/HDZgGU4v3O1KVwuROXDOiCbrtrRvs8Glyvu9BbVLEzeiXRSy2N5A1Ure4h8SHiUN0fbnZH"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file); got != "样卷\r\n方向.txt" {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	auto(t, k, only(t, dir), 2, 0)
	path := only(t, only(t, dir))
	if path != filepath.Join(dir, "样卷", "方向.txt") || string(read(t, path)) != "v108\x00合成数据\n" {
		t.Fatal(path)
	}
}

// Captured with the original v1.0.9 converter, key 00..1f, 8-byte chunks.
// The final space after the quoted placeholder must survive decryption.
func TestV109Compatibility(t *testing.T) {
	const folder = "yx-HgvKWO4zGBW-u-DZ5DO3DLYt2kN92EW8utYVszCWSVe_bQ"
	const file = "yx-sQ8ijg94L1JqF2yhdulQHLB2tHL3KPnXhvX3FnIUmfTSe5-iG5jY.yinxia"
	const data = "WUlOWElBDQoBrpHPOfGeyVpmgdaQ6JsfSQAAAAgAAAAAAAAART55eC1zUThpamc5NEwxSnFGMnloZHVsUUhMQjJ0SEwzS1BuWGh2WDNGbklVbWZUU2U1LWlHNWpZLnlpbnhpYeJnPn4SltazWhg5b+0ghBuzOvQjy0ZyQHoqqVi3GKtQBxVVed5iyn++b3AOBNVswuWiCRfXCuUT5ft3iIUgXHm3add/lGSbj/iUijWNmYL3JlbNf12vEze6lZEIQ11qZ89p6LwvfYVVLYpVL8UZe5FnevMauggDg1zXB0er2LH4KcUtiXCihvnt5zHXjHOrG12Q6JnGChAAnPLR0gYQozwHBc+KAR3ovQbWZebmCKcrB/+5bFj2cOMLM58jHhJ0TaBuUMMuvP37AC8Zlkx0P5M/R3DzZw=="
	const draft = "[.ShellClassInfo]\r\nLocalizedResourceName=中文名\r\nInfoTip=\"TODO\" \r\n"
	k := new(Key)
	for i := range k {
		k[i] = byte(i)
	}
	if got := k.decodeLines(folder + "\n" + file); got != "底稿\r\ndesktop.ini" {
		t.Fatal(got)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sample(t, filepath.Join(dir, folder, file), raw)
	auto(t, k, only(t, dir), 2, 0)
	path := only(t, only(t, dir))
	if path != filepath.Join(dir, "底稿", desktopFile) || string(read(t, path)) != draft {
		t.Fatal(path)
	}
}

func TestLegacyShortDirectoryRescan(t *testing.T) {
	for _, name := range []string{"yx-quarterly-operations-review-2026-release-notes", "yx-" + strings.Repeat("中", 13)} {
		t.Run(name, func(t *testing.T) {
			checkLegacyDirectoryRescan(t, name)
		})
	}
}

func checkLegacyDirectoryRescan(t *testing.T, name string) {
	t.Helper()
	k := newKey()
	dir := t.TempDir()
	token, err := k.encodeName(name, true)
	if err != nil || validateShortName(name, true) == nil {
		t.Fatal(name, err)
	}
	folder := filepath.Join(dir, token)
	auto(t, k, sample(t, filepath.Join(folder, "child.txt"), []byte("restored")), 1, 0)
	log := run(t, prepare(t, scan(t, folder), k, Decrypt, nil), k, Options{}, Summary{OK: 2})
	restored := filepath.Join(dir, name)
	if log[1].Target != restored || string(read(t, only(t, restored))) != "restored" {
		t.Fatal(log)
	}
	for _, text := range []string{"【成功】", "已恢复", "核对", "普通目录名", "混拖", "密钥", "不代表恢复失败"} {
		if !strings.Contains(log[1].line(), text) {
			t.Fatal(log[1].line())
		}
	}
	b := scan(t, restored)
	if _, mixed := b.choice(); !mixed || b.CipherDirs != 1 || b.Plain != 1 {
		t.Fatal(b)
	}
	again := run(t, prepare(t, b, k, Decrypt, nil), k, Options{}, Summary{Failed: 1, Skipped: 1})
	failed := again[1]
	if failed.Status != Failure || failed.Path != restored || failed.Published || failed.Target != "" ||
		only(t, dir) != restored || string(read(t, only(t, restored))) != "restored" {
		t.Fatal(again)
	}
	for _, text := range []string{"【失败】", badName.Error(), "若", "旧版", "核对", "恢复成功记录", "确认已恢复后", "普通目录名", "勿改动尚未解密的目录"} {
		if !strings.Contains(failed.line(), text) {
			t.Errorf("missing %q in %s", text, failed.line())
		}
	}
	ordinary := filepath.Join(dir, "核对后")
	if err := os.Rename(restored, ordinary); err != nil {
		t.Fatal(err)
	}
	auto(t, k, ordinary, 2, 0)
	auto(t, k, only(t, dir), 2, 0)
	if string(read(t, filepath.Join(ordinary, "child.txt"))) != "restored" {
		t.Fatal("ordinary name round trip")
	}
}

func TestWrongKeyDirectoryRescan(t *testing.T) {
	k, wrong := newKey(), newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, "相册")
	sample(t, filepath.Join(root, "照片"), []byte("photo"))
	auto(t, k, root, 2, 0)
	folder := only(t, dir)
	file := only(t, folder)
	raw := read(t, file)
	log := run(t, prepare(t, scan(t, folder), wrong, Decrypt, nil), wrong, Options{}, Summary{Failed: 2})
	if log[1].Published || log[1].Target != "" || !strings.HasPrefix(log[1].Detail, badName.Error()) ||
		!strings.Contains(log[1].Detail, "若") || !strings.Contains(log[1].Detail, "勿改动尚未解密的目录") ||
		strings.Contains(log[1].Detail, "目录名已恢复") || log[0].Detail != badName.Error() {
		t.Fatal(log)
	}
	if only(t, dir) != folder || only(t, folder) != file || !bytes.Equal(read(t, file), raw) {
		t.Fatal("wrong key changed encrypted tree")
	}
	auto(t, k, folder, 2, 0)
	if string(read(t, only(t, root))) != "photo" {
		t.Fatal("correct key could not restore tree")
	}
}

// Simulate names accepted by the v1.0.0 shortening dialog using the unchanged
// v1 format directly. Current preflight must still reject new uses of them.
func TestLegacyShortFileRescan(t *testing.T) {
	for _, tc := range []struct{ kind, name, hint string }{
		{"cipher-like", "yx-" + strings.Repeat("a", 32) + ".YiNxIa", "密文头"},
		{"stage-like", ".yinxia-tmp-oldfile", "暂存"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			k := newKey()
			root := filepath.Join(t.TempDir(), "恢复目录")
			if validateShortName(tc.name, false) == nil {
				t.Fatal("new short name accepted", tc.name)
			}
			token, err := k.encodeName(tc.name, false)
			if err != nil || k.decodeLines(token) != tc.name {
				t.Fatal(tc.name, err)
			}
			data := []byte("旧文件\x00合成样本")
			h, err := makeHeader(int64(len(data)), 8, token)
			if err != nil {
				t.Fatal(err)
			}
			var enc bytes.Buffer
			if err := h.blocks(t.Context(), k, true, bytes.NewReader(data), &enc, nil); err != nil {
				t.Fatal(err)
			}
			path := sample(t, filepath.Join(root, token), enc.Bytes())
			got := run(t, prepare(t, scan(t, path), k, Decrypt, nil), k, Options{}, Summary{OK: 1})[0]
			plain := filepath.Join(root, tc.name)
			if got.Target != plain || !bytes.Equal(read(t, plain), data) {
				t.Fatal(got)
			}
			b := scan(t, root)
			if len(b.entries) != 2 || b.Plain != 0 || b.Cipher != 0 || b.PlainDirs != 1 {
				t.Fatal(b)
			}
			e := b.entries[0]
			if e.Path != plain || e.Action != 0 || e.problem == nil || e.problem == malformed {
				t.Fatal(e.Path, e.Action, e.problem)
			}
			log := run(t, prepare(t, b, k, Encrypt, nil), k, Options{}, Summary{Skipped: 2})
			line := log[0].line()
			for _, text := range []string{tc.hint, "若", "旧版", "改短名", "内容已恢复", "副本", "清单", "普通名", "再转换"} {
				if !strings.Contains(line, text) {
					t.Fatal(line)
				}
			}
			if strings.Contains(line, "损坏") || strings.Contains(line, "密钥不匹配") ||
				!strings.Contains(got.line(), "内容已恢复") || !strings.Contains(got.line(), "普通名") {
				t.Fatal(line, got.line())
			}
			if tc.kind == "stage-like" && !strings.Contains(line, "来源不明") {
				t.Fatal(line)
			}
			list, err := os.ReadDir(root)
			if err != nil || len(list) != 1 || list[0].Name() != tc.name || !bytes.Equal(read(t, plain), data) {
				t.Fatal(list, err)
			}
			ordinary := filepath.Join(root, "核对后的文件.txt")
			if err := os.Rename(plain, ordinary); err != nil {
				t.Fatal(err)
			}
			auto(t, k, ordinary, 1, 0)
			auto(t, k, only(t, root), 1, 0)
			if only(t, root) != ordinary || !bytes.Equal(read(t, ordinary), data) {
				t.Fatal(ordinary)
			}
		})
	}
}

func TestCipherLikeFileNameBoundary(t *testing.T) {
	k := newKey()
	for _, tc := range []struct {
		name string
		size int
	}{
		{"yx-note.YiNxIa", 14},
		{"yx-" + strings.Repeat("中", 10) + "a.YiNxIa", 41},
		{"yx-" + strings.Repeat("中", 10) + "ab.YiNxIa", 42},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := sample(t, filepath.Join(dir, tc.name), []byte("restored"))
			b := scan(t, path)
			if len(tc.name) != tc.size || b.Cipher != 0 {
				t.Fatal(tc.name, b)
			}
			d, _ := b.choice()
			p := prepare(t, b, k, d, nil)
			if tc.size < 42 {
				if b.Plain != 1 || d != Encrypt {
					t.Fatal(b)
				}
				run(t, p, k, Options{}, Summary{OK: 1})
				auto(t, k, only(t, dir), 1, 0)
			} else {
				r := run(t, p, k, Options{}, Summary{Skipped: 1})[0]
				if b.Plain != 0 || r.Published || !strings.Contains(r.Detail, "未识别到密文头") {
					t.Fatal(b, r)
				}
			}
			if only(t, dir) != path || string(read(t, path)) != "restored" {
				t.Fatal("name or contents changed")
			}
		})
	}
}

func TestReservedFileScanGuards(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	original := sample(t, filepath.Join(dir, "ordinary"), []byte("data"))
	auto(t, k, original, 1, 0)
	path := filepath.Join(dir, "yx-"+strings.Repeat("a", 32)+".YiNxIa")
	if err := os.Rename(only(t, dir), path); err != nil {
		t.Fatal(err)
	}
	raw := read(t, path)
	// A recognizable header still takes priority over a cipher-like name.
	for _, offset := range []int{0, 8} {
		bad := bytes.Clone(raw)
		bad[offset] ^= 1
		sample(t, path, bad)
		b := scan(t, path)
		if b.entries[0].problem != malformed {
			t.Fatal(b.entries[0].problem)
		}
		run(t, prepare(t, b, k, Decrypt, nil), k, Options{}, Summary{Failed: 1})
		if !bytes.Equal(read(t, path), bad) {
			t.Fatal("damaged file changed")
		}
	}
	sample(t, path, raw)
	auto(t, k, path, 1, 0)
	if only(t, dir) != original || string(read(t, original)) != "data" {
		t.Fatal("valid ciphertext not restored")
	}

	// A stage must not be opened for conversion even if it contains a full ciphertext.
	stage, err := os.CreateTemp(dir, ".yinxia-tmp-*")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stage.Write(raw); err != nil {
		stage.Close()
		t.Fatal(err)
	}
	if err := stage.Close(); err != nil {
		t.Fatal(err)
	}
	b := scan(t, stage.Name())
	if b.Cipher != 0 || b.Plain != 0 || b.entries[0].problem != errStageName {
		t.Fatal(b)
	}
	r := run(t, prepare(t, b, k, Decrypt, nil), k, Options{}, Summary{Skipped: 1})[0]
	if !strings.Contains(r.Detail, "来源不明请另行核实") || !bytes.Equal(read(t, stage.Name()), raw) {
		t.Fatal(r)
	}
}

func TestReservedShortName(t *testing.T) {
	k := newKey()
	dir := t.TempDir()
	root := filepath.Join(dir, strings.Repeat("长", 54))
	source := sample(t, filepath.Join(root, "照片"), []byte("photo"))
	b := scan(t, root)
	if len(b.longNames()) != 1 || b.PlainDirs != 1 {
		t.Fatal(b)
	}
	for _, s := range []string{"yx-" + strings.Repeat("x", 46), "yx-" + strings.Repeat("文", 13), ".yinxia-tmp-x"} {
		if _, err := b.prepare(t.Context(), k, Encrypt, map[string]string{root: s}); err == nil || !strings.Contains(err.Error(), "换一个") {
			t.Fatal(s, err)
		}
	}
	if validateShortName("yx-"+strings.Repeat("a", 38), true) != nil ||
		validateShortName("yx-"+strings.Repeat("a", 39), false) != nil ||
		validateShortName("yx-"+strings.Repeat("a", 39)+".YINXIA", false) == nil {
		t.Fatal("incorrect reserved name boundary")
	}
	if only(t, root) != source || string(read(t, source)) != "photo" {
		t.Fatal("preflight touched source")
	}
	for i := 0; i < 2; i++ {
		if b.Plain != 1 || b.PlainDirs != 1 || b.CipherDirs != 0 {
			t.Fatal(b)
		}
		run(t, prepare(t, b, k, Encrypt, map[string]string{root: "相册"}), k, Options{}, Summary{OK: 2})
		enc := only(t, dir)
		if !looksEncoded(filepath.Base(enc)) || k.decodeLines(enc) != "相册" || k.decodeLines(only(t, enc)) != "照片" {
			t.Fatal(enc)
		}
		auto(t, k, enc, 2, 0)
		plain := only(t, dir)
		if filepath.Base(plain) != "相册" || filepath.Base(only(t, plain)) != "照片" || string(read(t, only(t, plain))) != "photo" {
			t.Fatal(plain)
		}
		b = scan(t, plain)
	}
}
