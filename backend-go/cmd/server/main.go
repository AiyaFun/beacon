// Beacon Go 服务入口（第0+1期）。默认只在本地跑：go run ./cmd/server
// 子命令: serve(默认) / healthcheck
package main

import (
	"context"
	"errors"
	"fmt"
	"iyunci.cn/beacon/internal/api"
	"iyunci.cn/beacon/internal/config"
	"iyunci.cn/beacon/internal/store"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg := config.Load()
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "healthcheck":
		c := &http.Client{Timeout: 3 * time.Second}
		res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/api/health", cfg.Port))
		if err != nil {
			os.Exit(1)
		}
		_ = res.Body.Close()
		if res.StatusCode >= 500 {
			os.Exit(1)
		}
		return
	case "migrate":
		if cfg.DatabaseURL == "" {
			log.Error("DATABASE_URL 未配置")
			os.Exit(1)
		}
		pg, err := store.NewPostgres(context.Background(), cfg.DatabaseURL)
		if err != nil {
			log.Error("db init", "err", err)
			os.Exit(1)
		}
		defer pg.Close()
		if err := pg.RunMigrations(context.Background()); err != nil {
			log.Error("migrate failed", "err", err)
			os.Exit(1)
		}
		log.Info("migrations completed successfully")
		return
	case "", "serve":
	default:
		log.Error("unknown command", "cmd", cmd)
		os.Exit(2)
	}
	var st store.Store
	if cfg.DatabaseURL == "" {
		log.Warn("DATABASE_URL 未配置：使用内存 store 仅供本地冒烟（数据不持久、令牌为空）")
		st = store.NewMemory()
	} else {
		pg, err := store.NewPostgres(context.Background(), cfg.DatabaseURL)
		if err != nil {
			log.Error("db init", "err", err)
			os.Exit(1)
		}
		defer pg.Close()
		pg.MasterKey, pg.Prod = cfg.MasterKey, cfg.IsProd()
		if err := pg.RunMigrations(context.Background()); err != nil {
			log.Warn("auto-migrate notice", "err", err)
		}
		st = pg
	}
	app := api.New(cfg, st, log)
	if bs, ok := st.(api.BotLookup); ok {
		app.SetBotStore(bs)
	}
	app.AssembleBotSender()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           app.Router(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// 将信号上下文传入请求 BaseContext，避免活跃 SSE 长连接拖死优雅停机。
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("beacon-go listening", "port", cfg.Port, "edition", cfg.Edition)
		errCh <- srv.ListenAndServe()
	}()
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("serve", "err", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		log.Info("beacon-go shutting down gracefully")
		shutCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutCtx); err != nil {
			log.Error("shutdown", "err", err)
		}
	}
}
