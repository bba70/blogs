package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/bba70/blogs/internal/database"
	"github.com/bba70/blogs/internal/middleware"
	"github.com/bba70/blogs/internal/module/auth"
	blogModule "github.com/bba70/blogs/internal/module/blog"
	"github.com/bba70/blogs/internal/module/importer"
	"github.com/bba70/blogs/internal/module/media"
	"github.com/bba70/blogs/internal/module/moments"
	"github.com/bba70/blogs/internal/module/notion"
	"github.com/bba70/blogs/internal/module/profile"
	syncModule "github.com/bba70/blogs/internal/module/sync"
)

func main() {
	cfg, err := serverConfig()
	if err != nil {
		// 认证配置缺失或非法时拒绝启动，不以关闭认证或默认密码方式降级。
		slog.Error("load config", "error", err)
		os.Exit(1)
	}

	slog.Info("starting server", "port", cfg.Server.Port)

	ctx := context.Background()

	manual := cfg.Media.ManualOnly
	openPool := database.NewPool
	if manual {
		openPool = database.NewLocalMediaPool
		slog.Info("local R2 mode: manual uploads only, migrations and workers disabled")
	} else {
		if err := database.RunMigrations(cfg.DB); err != nil {
			slog.Error("run migrations", "error", err)
			os.Exit(1)
		}
	}

	pool, err := openPool(ctx, cfg.DB)
	if err != nil {
		slog.Error("connect database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	authSvc, err := auth.NewService(cfg.Auth.PasswordHash, cfg.Auth.JWTSecret)
	if err != nil {
		slog.Error("init auth service", "error", err)
		os.Exit(1)
	}

	repo := blogModule.NewRepository(pool)
	svc := blogModule.NewService(repo)
	handler := blogModule.NewHandler(svc)
	imageStorage, err := media.NewLocalStorage(cfg.UploadDir)
	if err != nil {
		slog.Error("init image storage", "error", err)
		os.Exit(1)
	}
	mediaManager, err := media.NewManager(media.NewRepository(pool), imageStorage, cfg.Media)
	if err != nil {
		slog.Error("init media manager", "error", err)
		os.Exit(1)
	}
	svc.SetMediaObserver(mediaManager)
	mediaHandler := media.NewHandler(media.NewService(imageStorage), imageStorage).WithManager(mediaManager)
	momentsSvc := moments.NewService(moments.NewRepository(pool))
	momentsSvc.SetMediaObserver(mediaManager)
	momentsHandler := moments.NewHandler(momentsSvc)
	profileHandler := profile.NewHandler(profile.NewService(profile.NewRepository(pool), imageStorage))
	importRepo := importer.NewRepository(pool)
	importHandler := importer.NewHandler(importer.NewService(importRepo, imageStorage))
	maintenanceCtx, stopMaintenance := context.WithCancel(ctx)
	defer stopMaintenance()
	notionSync := notion.New(pool, imageStorage, cfg.NotionToken, cfg.NotionDataSource)
	notionSync.SetMediaManager(mediaManager)
	if !manual {
		mediaDone := make(chan struct{})
		go func() {
			defer close(mediaDone)
			mediaManager.Run(maintenanceCtx)
		}()
		notionDone := make(chan struct{})
		go func() {
			defer close(notionDone)
			notionSync.Run(maintenanceCtx)
		}()
		defer func() { stopMaintenance(); <-notionDone; <-mediaDone }()
		go func() {
			ticker := time.NewTicker(15 * time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-maintenanceCtx.Done():
					return
				case <-ticker.C:
					cleanupCtx, cancel := context.WithTimeout(maintenanceCtx, 10*time.Second)
					if err := importRepo.Cleanup(cleanupCtx); err != nil && maintenanceCtx.Err() == nil {
						slog.Error("expired import preview cleanup failed")
					}
					cancel()
				}
			}
		}()
	}

	authHandler := auth.NewHandler(authSvc, auth.NewLoginLimiter(), cfg.Auth.CookieSecure)
	authMw := auth.NewMiddleware(authSvc)
	var syncHandler *syncModule.Handler
	var workerServer *http.Server
	if !manual && cfg.Sync.Enabled {
		syncHandler = syncModule.NewHandler(syncModule.NewService(syncModule.NewRepository(pool), repo, mediaManager, cfg.Sync.AccountKey, cfg.Sync.ExecutorID))
		privateRouter := chi.NewRouter()
		privateRouter.Mount("/internal/sync", syncHandler.WorkerRoutes(cfg.Sync.WorkerCredential))
		workerServer = &http.Server{Addr: cfg.Sync.Listen, Handler: privateRouter, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	}

	r := chi.NewRouter()
	// 作者会话走 HttpOnly Cookie，跨域请求必须携带凭证：
	// AllowedOrigins 使用配置中的明确来源列表，不允许通配符与凭证混用。
	// 同源部署（Nginx/Vite 代理 /api）下浏览器仍会携带 Origin，
	// 非安全方法的来源校验由 OriginGuard 统一执行。
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.Auth.AllowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           300,
	}))
	r.Use(middleware.OriginGuard(cfg.Auth.AllowedOrigins))
	r.Use(chiMiddleware.RequestID)
	// RealIP 只信任来自受控代理网段的 X-Real-IP / X-Forwarded-For；
	// 部署时不得让公网绕过代理直接访问 API 端口，否则按 IP 的限流会失真。
	r.Use(middleware.RealIP())
	r.Use(middleware.Logger)
	r.Use(chiMiddleware.Recoverer)

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(authMw.Identity)
		r.Mount("/auth", authHandler.Routes())
		if syncHandler != nil {
			r.Mount("/sync", syncHandler.Routes(authMw.RequireOwner))
		}
		blogModule.RegisterRoutes(r, handler, authMw.RequireOwner)
		r.Mount("/media", mediaHandler.Routes(authMw.RequireOwner))
		r.Mount("/moments", momentsHandler.Routes(authMw.RequireOwner))
		r.Mount("/imports", importHandler.Routes(authMw.RequireOwner))
		r.With(authMw.RequireOwner).Get("/notion/submissions", notion.ResultsHandler(notionSync))
		// 头像对访客公开，修改头像走 ownerOnly 强制作者身份。
		r.Mount("/profile", profileHandler.Routes(authMw.RequireOwner))
	})

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	})

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	if manual {
		addr = "127.0.0.1" + addr
	}
	srv := &http.Server{
		Addr:         addr,
		Handler:      r,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGTERM)
	if workerServer != nil {
		go func() {
			slog.Info("sync worker listener started", "addr", workerServer.Addr)
			if err := workerServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				slog.Error("sync worker listener failed")
				done <- syscall.SIGTERM
			}
		}()
	}

	go func() {
		slog.Info("server listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()

	<-done
	stopMaintenance()
	slog.Info("shutting down...")

	shutdownCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if workerServer != nil {
		if err := workerServer.Shutdown(shutdownCtx); err != nil {
			slog.Error("sync worker shutdown failed")
		}
	}

	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("server shutdown", "error", err)
	}

	slog.Info("server stopped")
}
