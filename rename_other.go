//go:build !windows && (!linux || !amd64)

package main

import "errors"

func moveDirNew(src, dst string) error { return errors.New("此平台不支持安全目录改名") }
