//go:build !windows

package main

import (
	"errors"
	"os"
)

func decodeANSI([]byte) (string, error)    { return "", errDesktopEncoding }
func resolveDesktopResource(string) string { return "" }
func hideDesktop(*os.File) error           { return errors.ErrUnsupported }

func ensureDesktopHidden(string, os.FileInfo) error { return errors.ErrUnsupported }
