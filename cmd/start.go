package cmd

import (
	"context"
	"path/filepath"
	"time"

	"github.com/bestruirui/octopus/internal/conf"
	"github.com/bestruirui/octopus/internal/db"
	"github.com/bestruirui/octopus/internal/extension"
	"github.com/bestruirui/octopus/internal/op"
	"github.com/bestruirui/octopus/internal/server"
	"github.com/bestruirui/octopus/internal/task"
	"github.com/bestruirui/octopus/internal/utils/log"
	"github.com/bestruirui/octopus/internal/utils/shutdown"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var (
	cfgFile             string
	extensionsDirFlag   string
	disableExtensions   bool
	disableUIExtensions bool
)

var startCmd = &cobra.Command{
	Use:   "start",
	Short: "Start " + conf.APP_NAME,
	PreRunE: func(cmd *cobra.Command, args []string) error {
		conf.PrintBanner()
		if err := conf.Load(cfgFile); err != nil {
			return err
		}
		log.SetLevel(conf.AppConfig.Log.Level)
		return nil
	},
	Run: func(cmd *cobra.Command, args []string) {
		shutdown.Init(log.Logger)
		defer shutdown.Listen()
		if err := db.InitDB(conf.AppConfig.Database.Type, conf.AppConfig.Database.Path, conf.IsDebug()); err != nil {
			log.Errorf("database init error: %v", err)
			return
		}
		shutdown.Register(db.Close)

		if err := op.InitCache(); err != nil {
			log.Errorf("cache init error: %v", err)
			return
		}
		op.SyncExtensionClientProfile()
		shutdown.Register(op.SaveCache)

		if err := op.UserInit(); err != nil {
			log.Errorf("user init error: %v", err)
			return
		}

		// 日志图片缓存初始化失败只降级本地预览（warn），不阻断服务；远程图片 URL 仍可用。
		if err := op.InitRelayLogImageFiles(relayLogImageDirectory()); err != nil {
			log.Warnf("relay log image cache init failed: %v", err)
		}

		extMgr, err := extension.Init(context.Background(), extension.Options{
			Dir:                 extensionsDirectory(),
			DisableExtensions:   disableExtensions,
			DisableUIExtensions: disableUIExtensions,
			DB:                  db.GetDB(),
			TaskScheduler:       task.DefaultScheduler(),
		})
		if err != nil {
			log.Errorf("extension manager init error: %v", err)
			return
		}
		shutdown.Register(extension.Close)

		if err := server.Start(); err != nil {
			log.Errorf("server start error: %v", err)
			return
		}
		shutdown.Register(server.Close)

		task.Register("extension_revision_sync", 5*time.Second, false, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := extMgr.SyncRevision(ctx); err != nil {
				log.Warnf("extension revision sync failed: %v", err)
			}
		})
		task.Register("extension_quota_lease_reclaim", time.Minute, false, func() {
			if _, err := extMgr.ReclaimExpiredLeases(context.Background()); err != nil {
				log.Warnf("extension lease reclaim failed: %v", err)
			}
		})
		task.Init()
		go task.RUN()
	},
}

func init() {
	startCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default is ./data/config.json)")
	startCmd.PersistentFlags().StringVar(&extensionsDirFlag, "extensions-dir", "", "extensions directory (default is <config-dir>/extensions)")
	startCmd.PersistentFlags().BoolVar(&disableExtensions, "disable-extensions", false, "disable third-party backend extensions (required bindings still fail closed)")
	startCmd.PersistentFlags().BoolVar(&disableUIExtensions, "disable-ui-extensions", false, "disable serving UI extension assets")
	rootCmd.AddCommand(startCmd)
}

func extensionsDirectory() string {
	if extensionsDirFlag != "" {
		return extensionsDirFlag
	}
	configFile := cfgFile
	if configFile == "" {
		configFile = viper.ConfigFileUsed()
	}
	if configFile == "" {
		return filepath.Join("data", "extensions")
	}
	return filepath.Join(filepath.Dir(configFile), "extensions")
}

// relayLogImageDirectory 返回日志图片缓存目录：默认位于配置旁（默认 data/log-images），
// 显式 --config 时随配置目录隔离；相对配置路径仍沿用进程相对目录的原有语义。
func relayLogImageDirectory() string {
	configFile := cfgFile
	if configFile == "" {
		configFile = viper.ConfigFileUsed()
	}
	if configFile == "" {
		return filepath.Join("data", "log-images")
	}
	return filepath.Join(filepath.Dir(configFile), "log-images")
}
