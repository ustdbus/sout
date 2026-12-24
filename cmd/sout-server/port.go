package main

import (
	"fmt"
	"math/rand"
	"net"
)

// 随机端口的取值范围，落在 IANA 动态端口区间内，避开常见服务。
const (
	randPortMin = 20000
	randPortMax = 60000
)

// freeRandomPort 随机挑一个当前空闲的 TCP 端口。
//
// taken 里的端口会被跳过，用于避开本进程已经分配但还没真正监听的端口。
// 在 FreeBSD / 非 root 受限端口环境，或探测遇到 EPERM/EACCES 时，优雅返回 0
// （交由实际监听方直接绑定 127.0.0.1:0 由内核分配临时端口，避免先探后绑再次触发 EPERM）。
func freeRandomPort(taken map[int]bool) (int, error) {
	if isRestrictedPortEnv() {
		return 0, nil
	}
	permErrors := 0
	for i := 0; i < 200; i++ {
		port := randPortMin + rand.Intn(randPortMax-randPortMin)
		if taken[port] {
			continue
		}
		ok, err := portAvailableWithErr("0.0.0.0", port)
		if ok {
			return port, nil
		}
		if isBindPermissionError(err) {
			permErrors++
			if permErrors >= 3 {
				return 0, nil
			}
		}
	}
	return 0, fmt.Errorf("找不到可用端口（已尝试 200 次）")
}

// portAvailable 通过尝试监听来判断端口是否真的空闲。
func portAvailable(port int) bool {
	ok, _ := portAvailableWithErr("0.0.0.0", port)
	return ok
}

func portAvailableWithErr(host string, port int) (bool, error) {
	ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", host, port))
	if err != nil {
		return false, err
	}
	_ = ln.Close()
	return true, nil
}
