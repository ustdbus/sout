//go:build !linux && !freebsd

package main

import "os/exec"

// setDetachedProcess 在其他平台下保持空实现以支持跨平台编译
func setDetachedProcess(cmd *exec.Cmd) {
}
