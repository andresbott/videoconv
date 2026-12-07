package cmd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/AndresBott/videoconv/app/logger"
	"github.com/AndresBott/videoconv/app/metainfo"
	"github.com/AndresBott/videoconv/app/router"
	"github.com/AndresBott/videoconv/app/spa"
	"github.com/AndresBott/videoconv/internal/jobs"
	"github.com/AndresBott/videoconv/internal/pipelines"
	"github.com/AndresBott/videoconv/internal/profiles"
	"github.com/AndresBott/videoconv/libs/ffprobe"
	"github.com/AndresBott/videoconv/libs/fsbrowse"
	"github.com/go-bumbu/db/gormdb"
	"github.com/go-bumbu/db/gormdb/postgres"
	"github.com/go-bumbu/db/gormdb/sqlite"
	"github.com/go-bumbu/http/middleware"
	"github.com/go-bumbu/http/middleware/metrics"
	"github.com/spf13/cobra"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func serverCmd() *cobra.Command {
	var configFile string
	cmd := &cobra.Command{
		Use:   "start",
		Short: "start the web server",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runServer(configFile)
		},
	}
	cmd.Flags().StringVarP(&configFile, "config", "c", "",
		fmt.Sprintf("config file; default: %s then %s", configSearchPaths[0], configSearchPaths[1]))
	return cmd
}

// runServer is the composition root: it loads the config, instantiates the
// shared resources (logger, db, ...), wires them into the handlers and hands
// the servers to serveWithGracefulShutdown. Every step returns an error instead
// of panicking, so a failure ends the command with a clear message.
func runServer(configFile string) (err error) {
	path, mandatory := resolveConfigFile(configFile, configSearchPaths)
	cfg, err := getAppCfg(path, mandatory)
	if err != nil {
		return err
	}

	// setup the logger
	l, err := logger.GetDefault(logger.GetLogLevel(cfg.Env.LogLevel))
	if err != nil {
		return err
	}

	l.Info("App startup",
		slog.String("component", "startup"),
		slog.String("version", metainfo.Version),
		slog.String("Build Date", metainfo.BuildTime),
		slog.String("commit", metainfo.ShaVer),
	)
	// print config messages delayed, the logger did not exist while loading the config
	for _, m := range cfg.Msgs {
		if m.Level == "info" {
			l.Info(m.Msg, slog.String("component", "config"))
		} else {
			l.Debug(m.Msg, slog.String("component", "config"))
		}
	}

	// instantiate shared resources here (db, stores, business modules, background workers)
	// and pass the references to the router.
	db, err := openDB(cfg.DB, l)
	if err != nil {
		return err
	}
	// closed on every return: after a failed startup step as well as after shutdown
	defer func() {
		if cerr := gormdb.Close(db); cerr != nil {
			l.Error("close database", slog.String("component", "db"), slog.String("error", cerr.Error()))
			err = errors.Join(err, cerr)
		}
	}()

	mods, err := newModules(cfg, db, l)
	if err != nil {
		return err
	}
	mainHandler, err := newMainHandler(cfg, mods, l)
	if err != nil {
		return err
	}

	servers := []namedServer{{
		name: "main",
		srv: &http.Server{
			Addr:              cfg.Server.Addr(),
			Handler:           mainHandler,
			ReadHeaderTimeout: 5 * time.Second, // gosec G112: Potential Slowloris Attack because ReadHeaderTimeout
		},
	}}

	// The observability server (metrics, health, ready) is opt-in.
	if cfg.Obs.Enabled {
		servers = append(servers, namedServer{
			name: "observability",
			srv: &http.Server{
				Addr:              cfg.Obs.Addr(),
				Handler:           router.Observability(),
				ReadHeaderTimeout: 5 * time.Second,
			},
		})
	} else {
		l.Info("observability server disabled", slog.String("component", "observability"))
	}

	// Background workers start last, once nothing else can fail before serving,
	// and stop in the shutdown hook, which runs on every exit of the servers.
	// The db is closed by the deferred call above, after everything that uses it stopped.
	if err := mods.jobs.Start(context.Background()); err != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), appShutdownTimeout)
		defer cancel()
		return errors.Join(fmt.Errorf("start jobs: %w", err), mods.jobs.ShutDown(stopCtx))
	}
	l.Info("jobs started", slog.String("component", "jobs"), slog.String("logDir", cfg.Jobs.LogDir))
	sweepPipelineSchedules(context.Background(), mods.jobs, mods.pipelines, l)
	shutdown := func(ctx context.Context) error {
		// the scheduler stops first (no new fires), then the runner drains
		return mods.jobs.ShutDown(ctx)
	}

	return serveWithGracefulShutdown(l, servers, shutdown)
}

// modules are the business modules, built once on the shared db.
type modules struct {
	jobs      *jobs.Service
	profiles  *profiles.Service
	pipelines *pipelines.Service
}

// newModules instantiates the business modules on db; each migrates its own
// tables. A module that needs another gets it here, through its interface.
func newModules(cfg AppCfg, db *gorm.DB, l *slog.Logger) (modules, error) {
	pipelinesSvc, err := pipelines.New(db, pipelines.Cfg{Prober: newProber(cfg.Tools, l)})
	if err != nil {
		return modules{}, fmt.Errorf("init pipelines: %w", err)
	}
	jobsSvc, err := jobs.New(db, jobs.Cfg{
		LogDir:      cfg.Jobs.LogDir,
		Parallelism: cfg.Jobs.Parallelism,
		QueueSize:   cfg.Jobs.QueueSize,
		HistorySize: cfg.Jobs.HistorySize,
		Logger:      l,
		// the pipeline job runs the pipelines of the pipelines module
		Pipelines: pipelinesSvc,
	})
	if err != nil {
		return modules{}, fmt.Errorf("init jobs: %w", err)
	}
	profilesSvc, err := profiles.New(db, profiles.Cfg{})
	if err != nil {
		return modules{}, fmt.Errorf("init profiles: %w", err)
	}
	return modules{jobs: jobsSvc, profiles: profilesSvc, pipelines: pipelinesSvc}, nil
}

// newProber returns the prober load folder probes its files with: ffprobe as
// configured in cfg. When the binary is not found it logs one warning and
// returns a prober that fails every load folder with
// pipelines.ErrProberUnavailable, so the rest of the app still starts.
func newProber(cfg toolsCfg, l *slog.Logger) pipelines.Prober {
	p, err := ffprobe.New(ffprobe.Cfg{Binary: cfg.Ffprobe})
	if err != nil {
		bin := cfg.Ffprobe
		if bin == "" {
			bin = "ffprobe"
		}
		l.Warn("ffprobe not available, load folder will fail", slog.String("component", "pipelines"),
			slog.String("binary", bin), slog.Any("err", err))
		return pipelines.UnavailableProber(err)
	}
	return pipelines.FFProber(p)
}

// newMainHandler wires the modules and the web UI into the main handler.
func newMainHandler(cfg AppCfg, mods modules, l *slog.Logger) (http.Handler, error) {
	// Validated by getAppCfg; the error only guards a config that bypassed it.
	proxies, err := parseTrustedProxies(cfg.Server.TrustedProxies)
	if err != nil {
		return nil, fmt.Errorf("config Server: %w", err)
	}
	// Validated by getAppCfg too: the roots are absolute.
	folders, err := fsbrowse.New(fsbrowse.Cfg{Roots: cfg.Files.Roots})
	if err != nil {
		return nil, fmt.Errorf("config Files: %w", err)
	}
	if cfg.Files.Disabled {
		l.Info("file browsing is off (Files.Disabled)", slog.String("component", "files"))
	} else {
		l.Info("file browsing", slog.String("component", "files"), slog.Any("roots", folders.Roots()))
	}
	ui, err := spa.Handler()
	if err != nil {
		return nil, fmt.Errorf("init web UI: %w", err)
	}
	// Request metrics are only recorded when the observability server is there
	// to expose them on /metrics. The observer registers in the Prometheus
	// default registry, so it is created once per process, here.
	var reqMetrics middleware.Observer
	if cfg.Obs.Enabled {
		reqMetrics, err = metrics.NewObserver(metrics.Cfg{})
		if err != nil {
			return nil, fmt.Errorf("init request metrics: %w", err)
		}
	}
	rcfg := router.Cfg{
		Logger:     l,
		Jobs:       mods.jobs,
		Profiles:   mods.profiles,
		Pipelines:  mods.pipelines,
		Folders:    folders,
		UI:         ui,
		Production: cfg.Env.Production,
		Metrics:    reqMetrics,
		// TrustedProxies: the reverse proxies whose X-Forwarded-For the request log trusts.
		TrustedProxies: proxies,
	}
	h, err := router.New(rcfg)
	if err != nil {
		return nil, fmt.Errorf("unable to initialize main app handler: %w", err)
	}
	return h, nil
}

// openDB connects to the configured database, logging GORM's output through
// the app logger.
func openDB(cfg dbCfg, l *slog.Logger) (*gorm.DB, error) {
	gcfg := cfg.gormCfg()
	gcfg.Logger = gormlogger.NewSlogLogger(
		l.With(slog.String("component", "gorm")),
		gormlogger.Config{
			SlowThreshold:             200 * time.Millisecond,
			IgnoreRecordNotFoundError: true, // a miss is a normal outcome, mapped to ErrNotFound
			LogLevel:                  gormlogger.Warn,
		},
	)
	db, err := gormdb.Open(gcfg, gormdb.Drivers{Sqlite: sqlite.Driver{}, Postgres: postgres.Driver{}})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	where := cfg.Sqlite.Path
	if cfg.Type == gormdb.DriverPostgres {
		where = cfg.Postgres.Host + "/" + cfg.Postgres.DbName // never the DSN: it holds the password
	}
	l.Info("database ready", slog.String("component", "db"), slog.String("type", cfg.Type), slog.String("location", where))
	return db, nil
}
