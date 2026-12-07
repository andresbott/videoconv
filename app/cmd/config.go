package cmd

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/AndresBott/videoconv/internal/jobs"
	"github.com/go-bumbu/config"
	"github.com/go-bumbu/db/gormdb"
)

type AppCfg struct {
	Server serverCfg
	Obs    obsCfg `config:"Observability"`
	DB     dbCfg
	Jobs   jobsCfg
	Files  filesCfg
	Tools  toolsCfg
	Env    Env

	// Msgs collects the config loader output; it is logged once the logger exists.
	Msgs []Msg
}

type Env struct {
	LogLevel string
	// Production masks API error bodies: no internal detail reaches the client.
	Production bool
}

// serverCfg configures the main HTTP server.
type serverCfg struct {
	BindIp string
	Port   int
	// TrustedProxies are the CIDRs or bare IPs of the reverse proxies in front
	// of the server. The request log takes the client ip from X-Forwarded-For,
	// skipping these from the right. Empty logs the direct peer and ignores the
	// header, which any client can forge.
	TrustedProxies []string
}

func (c serverCfg) Addr() string {
	return listenAddr(c.BindIp, c.Port)
}

// obsCfg configures the observability server (metrics, health, ready).
// Enabled false means the server is never started at all.
type obsCfg struct {
	Enabled bool
	BindIp  string
	Port    int
}

func (c obsCfg) Addr() string {
	return listenAddr(c.BindIp, c.Port)
}

// dbCfg selects the database: Type "sqlite" (default, a local file) or
// "postgres". Only the section matching Type is used.
type dbCfg struct {
	Type     string
	Sqlite   sqliteCfg
	Postgres postgresCfg
}

type sqliteCfg struct {
	// Path of the database file; relative paths are resolved against the
	// working directory at startup.
	Path string
}

type postgresCfg struct {
	Host     string
	Port     int
	User     string
	Password string // prefer the env var VIDEOCONV_DB_POSTGRES_PASSWORD over the file
	DbName   string
	SslMode  string // disable, require (default), verify-full, ...
}

// gormCfg maps the config file section onto the gormdb library's config, so the
// file format stays ours even if the library changes.
func (c dbCfg) gormCfg() gormdb.Cfg {
	return gormdb.Cfg{
		Driver: c.Type,
		Sqlite: gormdb.SqliteCfg{Path: c.Sqlite.Path},
		Postgres: gormdb.PostgresCfg{
			Host:     c.Postgres.Host,
			Port:     c.Postgres.Port,
			User:     c.Postgres.User,
			Password: c.Postgres.Password,
			DbName:   c.Postgres.DbName,
			SslMode:  c.Postgres.SslMode,
		},
	}
}

// jobsCfg configures the background jobs (internal/jobs).
type jobsCfg struct {
	// Parallelism is how many runs execute at once, every job together.
	Parallelism int
	// QueueSize is how many runs may wait at once.
	QueueSize int
	// HistorySize is how many finished runs are kept, every job together;
	// older ones are removed with their logs.
	HistorySize int
	// LogDir holds one log file per run; relative paths are resolved against
	// the working directory at startup. One directory per server process.
	LogDir string
}

// filesCfg configures what the server's file system browsing may show
// (GET /fs/directories, the web UI's folder picker).
type filesCfg struct {
	// Roots are the folders that may be listed, with everything below them;
	// relative paths are resolved against the working directory at startup.
	// Unset or empty means the home folder of the user running the server
	// (none when it has no home folder).
	Roots []string
	// Disabled turns browsing off: there are no roots, so the list of roots is
	// empty and every path is outside them. Roots is then ignored.
	Disabled bool
}

// toolsCfg configures the external tools the server runs.
type toolsCfg struct {
	// Ffprobe is the ffprobe binary load folder probes its files with: a path,
	// or a name looked up on PATH. Empty means "ffprobe" on PATH.
	Ffprobe string
}

func listenAddr(bindIP string, port int) string {
	if bindIP == "" {
		return ":" + strconv.Itoa(port)
	}
	return bindIP + ":" + strconv.Itoa(port)
}

type Msg struct {
	Level string
	Msg   string
}

// EnvVarPrefix is the prefix of the env vars that override config values,
// use like: VIDEOCONV_ENV_LOGLEVEL=debug
const EnvVarPrefix = "VIDEOCONV"

// configSearchPaths is where the config file is looked up when no -c flag is
// given, in order of precedence: the working directory (development), then the
// packaged location (e.g. a deb + systemd unit). Missing files are skipped; if
// none exist the built-in defaults apply.
var configSearchPaths = []string{
	"./config.yaml",
	"/etc/" + appName + "/config.yaml",
}

// resolveConfigFile decides which config file to load. An explicit flag value
// is mandatory — a typo must fail loudly rather than silently fall back to
// defaults. Without a flag the search paths are probed and the first existing
// one wins; an empty return means "no config file, use defaults only".
func resolveConfigFile(flagValue string, searchPaths []string) (path string, mandatory bool) {
	if flagValue != "" {
		return flagValue, true
	}
	for _, p := range searchPaths {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, false
		}
	}
	return "", false
}

// defaultCfg represents the basic set of sensible defaults
var defaultCfg = AppCfg{
	Server: serverCfg{
		BindIp: "",
		Port:   8080,
	},
	Obs: obsCfg{
		Enabled: false,
		BindIp:  "",
		Port:    9090,
	},
	DB: dbCfg{
		Type: gormdb.DriverSqlite,
		// in a directory of its own: SQLite keeps -wal and -shm files next to the db
		Sqlite: sqliteCfg{Path: "data/sqlite/" + appName + ".db"},
		Postgres: postgresCfg{
			Port:    5432,
			SslMode: "require",
		},
	},
	Jobs: jobsCfg{
		Parallelism: jobs.DefaultParallelism,
		QueueSize:   jobs.DefaultQueueSize,
		HistorySize: jobs.DefaultHistorySize,
		LogDir:      "data/job-logs",
	},
	Env: Env{
		LogLevel: "info",
	},
}

// getAppCfg loads the configuration, in increasing order of precedence:
// defaults → .env file → config file → env vars.
// An empty file means "defaults + env only"; mandatory makes a missing file an
// error — used when the path came from -c.
//
// Validation and normalization of the loaded values (absolute paths, trimming
// secrets read from "@<path>" files, cross-field rules) belongs here too, so
// runServer only ever sees a valid config.
func getAppCfg(file string, mandatory bool) (AppCfg, error) {
	configMsg := []Msg{}
	cfg := AppCfg{}
	opts := []any{
		config.Defaults{Item: defaultCfg},              // load default config
		config.EnvFile{Path: ".env", Mandatory: false}, // optional .env in the working directory
	}
	if file != "" {
		opts = append(opts, config.CfgFile{Path: file, Mandatory: mandatory})
	}
	opts = append(opts,
		config.EnvVar{Prefix: EnvVarPrefix}, // load config using ENVs with prefix
		config.Unmarshal{Item: &cfg},        // unmarshal config into cfg struct
		config.Writer{Fn: func(level, msg string) { // store messages about config loading, the logger does not exist yet
			if level == config.InfoLevel {
				configMsg = append(configMsg, Msg{Level: "info", Msg: msg})
			}
			if level == config.DebugLevel {
				configMsg = append(configMsg, Msg{Level: "debug", Msg: msg})
			}
		}},
	)
	_, err := config.Load(opts...)
	cfg.Msgs = configMsg
	if err != nil {
		return cfg, fmt.Errorf("load config: %w", err)
	}
	if _, err := parseTrustedProxies(cfg.Server.TrustedProxies); err != nil {
		return cfg, fmt.Errorf("config Server: %w", err)
	}
	if err := normalizeDBCfg(&cfg.DB); err != nil {
		return cfg, fmt.Errorf("config DB: %w", err)
	}
	if err := normalizeJobsCfg(&cfg.Jobs); err != nil {
		return cfg, fmt.Errorf("config Jobs: %w", err)
	}
	if err := normalizeFilesCfg(&cfg.Files, os.UserHomeDir); err != nil {
		return cfg, fmt.Errorf("config Files: %w", err)
	}
	cfg.Tools.Ffprobe = strings.TrimSpace(cfg.Tools.Ffprobe)
	return cfg, nil
}

// normalizeFilesCfg drops empty Roots entries, makes the others absolute and
// defaults an empty list to the home folder (none when there is no home).
// Disabled leaves no roots at all.
func normalizeFilesCfg(c *filesCfg, home func() (string, error)) error {
	if c.Disabled {
		c.Roots = nil
		return nil
	}
	roots := make([]string, 0, len(c.Roots))
	for _, r := range c.Roots {
		if strings.TrimSpace(r) == "" {
			continue
		}
		abs, err := filepath.Abs(r)
		if err != nil {
			return fmt.Errorf("resolve root %q: %w", r, err)
		}
		roots = append(roots, abs)
	}
	if len(roots) == 0 {
		if h, err := home(); err == nil && h != "" {
			roots = append(roots, h)
		}
	}
	c.Roots = roots
	return nil
}

// normalizeJobsCfg makes the log directory absolute and rejects limits below 1.
func normalizeJobsCfg(c *jobsCfg) error {
	if c.Parallelism < 1 || c.QueueSize < 1 || c.HistorySize < 1 {
		return errors.New("limits must be at least 1: Parallelism, QueueSize, HistorySize")
	}
	if strings.TrimSpace(c.LogDir) == "" {
		return errors.New("LogDir must not be empty")
	}
	abs, err := filepath.Abs(c.LogDir)
	if err != nil {
		return fmt.Errorf("resolve LogDir: %w", err)
	}
	c.LogDir = abs
	return nil
}

// parseTrustedProxies parses CIDRs; a bare IP is a single-address prefix
// (10.0.0.5 == 10.0.0.5/32).
func parseTrustedProxies(entries []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, 0, len(entries))
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if !strings.Contains(e, "/") {
			addr, err := netip.ParseAddr(e)
			if err != nil {
				return nil, fmt.Errorf("invalid trusted proxy %q: %w", e, err)
			}
			out = append(out, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(e)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy %q: %w", e, err)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// normalizeDBCfg makes the sqlite path absolute, so a later chdir cannot move
// the database, and rejects a config gormdb.Open could not work with.
func normalizeDBCfg(c *dbCfg) error {
	if c.Type == gormdb.DriverSqlite && c.Sqlite.Path != "" {
		abs, err := filepath.Abs(c.Sqlite.Path)
		if err != nil {
			return fmt.Errorf("resolve sqlite path: %w", err)
		}
		c.Sqlite.Path = abs
	}
	return c.gormCfg().Validate()
}
