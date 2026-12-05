//go:build bench

// 本文件在 bench 构建标签下启动独立 pprof 监听并打开互斥锁采样
// 默认构建不包含本文件 只有 go build -tags bench 才会启用 pprof
//
// This file starts a separate pprof listener and enables mutex sampling under the bench build tag
// Default builds exclude this file and only go build -tags bench enables pprof
package main

import (
	"log"
	"net/http"
	_ "net/http/pprof"
	"os"
	"runtime"
)

func init() {
	runtime.SetBlockProfileRate(1)
	runtime.SetMutexProfileFraction(1)
	go func() {
		addr := os.Getenv("OPENFIELD_PPROF_ADDR")
		if addr == "" {
			addr = "127.0.0.1:28882"
		}
		if err := http.ListenAndServe(addr, nil); err != nil {
			log.Printf("[pprof] listener stopped: %v", err)
		}
	}()
}
