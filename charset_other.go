//go:build !windows

package main

import (
	"bytes"
	"os/exec"
)

// decodeGBKToUTF8 在 Linux/Unix 环境下借助系统内置 iconv 完成 GB18030/GBK 到 UTF-8 转码，保持零第三方依赖。
func decodeGBKToUTF8(raw []byte) ([]byte, bool) {
	if len(raw) == 0 {
		return raw, true
	}
	iconvBin, err := exec.LookPath("iconv")
	if err != nil {
		return raw, false
	}
	for _, enc := range []string{"GB18030", "GBK"} {
		cmd := exec.Command(iconvBin, "-f", enc, "-t", "UTF-8//IGNORE")
		cmd.Stdin = bytes.NewReader(raw)
		var out bytes.Buffer
		cmd.Stdout = &out
		if err := cmd.Run(); err == nil && out.Len() > 0 {
			return out.Bytes(), true
		}
	}
	return raw, false
}
