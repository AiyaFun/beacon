// Go 本机执行体（批5）：rod 驱动已接（只连本机 CDP，不下载浏览器）。
// 配置闸门：BEACON_PUBLISHER_ENABLED=1 且 BEACON_CDP_URL 已配才轮询领活；
// 默认只做只读自检，绝不领活。防双发由服务端领取乐观锁+回执状态校验兜底。
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"iyunci.cn/beacon/internal/executor"
)

// PublisherGate 领活闸纯函数：默认关；开启须同时有 CDP，缺一明确拒绝（防领了活却做不了、防与 TS publisher 双跑）。
func PublisherGate(enabled, cdp string) (on bool, reason string) {
	if enabled != "1" {
		return false, "未开启领活（BEACON_PUBLISHER_ENABLED != 1）"
	}
	if cdp == "" {
		return false, "已开启但未配 BEACON_CDP_URL，拒绝领活"
	}
	return true, ""
}

func main() {
	base := strings.TrimRight(os.Getenv("BEACON_API_URL"), "/")
	if base == "" {
		base = "http://127.0.0.1:3000"
	}
	token := os.Getenv("BEACON_INGEST_TOKEN")
	if v := os.Getenv("BEACON_PUBLISHER_TOKEN"); v != "" {
		token = v
	}
	r := &executor.Runner{Client: executor.NewClient(base, token)}
	if os.Getenv("BEACON_PUBLISHER_ENABLED") == "1" {
		if _, reason := PublisherGate("1", os.Getenv("BEACON_CDP_URL")); reason != "" {
			fmt.Println(reason + "，拒绝领活退出。")
			os.Exit(2)
		}
		cdp := os.Getenv("BEACON_CDP_URL")
		r.Driver = executor.NewRodDriver(cdp)
		r.AutoClick = os.Getenv("BEACON_PUBLISHER_AUTOCLICK") == "1"
	}
	chk := r.Check(context.Background())
	if r.Driver != nil {
		fmt.Println("publisher 已开启：轮询领取发布/代读任务（Ctrl+C 停）。自动点击:", r.AutoClick)
		for {
			_, _ = r.RunBrowserOnce(context.Background())
			for _, pf := range []string{"douyin", "xiaohongshu", "bilibili", "shipinhao", "zhihu", "toutiao", "baijiahao", "kuaishou"} {
				_, _ = r.RunPublishOnce(context.Background(), pf)
			}
			time.Sleep(15 * time.Second)
		}
	}
	fmt.Printf("version 连通: %v latest=%v\n", chk.VersionOK, chk.Latest)
	if token == "" {
		fmt.Println("未配 BEACON_INGEST_TOKEN/BEACON_PUBLISHER_TOKEN，跳过令牌握手")
	} else {
		fmt.Printf("ingest 握手: %v workspace=%v\n", chk.HandshakeOK, chk.Workspace)
	}
	fmt.Printf("浏览器驱动就绪: %v\n", chk.DriverReady)
	fmt.Println("未开启领活（设 BEACON_PUBLISHER_ENABLED=1 + BEACON_CDP_URL 才轮询）；本自检到此结束。")
	if !chk.VersionOK {
		os.Exit(1)
	}
}
