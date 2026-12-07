package cmd

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestResolveConfigFile covers the packaged-vs-development lookup: an explicit
// -c is mandatory so typos fail loudly, while the implicit search falls through
// the working directory to /etc and finally to defaults-only.
func TestResolveConfigFile(t *testing.T) {
	dir := t.TempDir()
	local := filepath.Join(dir, "config.yaml")
	etc := filepath.Join(dir, "etc-config.yaml")
	if err := os.WriteFile(etc, []byte("Env:\n  LogLevel: debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name          string
		flag          string
		paths         []string
		wantPath      string
		wantMandatory bool
	}{
		{
			name:          "explicit flag wins and is mandatory",
			flag:          "/nonexistent/custom.yaml",
			paths:         []string{etc},
			wantPath:      "/nonexistent/custom.yaml",
			wantMandatory: true,
		},
		{
			name:          "first existing search path is used",
			paths:         []string{local, etc},
			wantPath:      etc,
			wantMandatory: false,
		},
		{
			name:          "no config found means defaults only",
			paths:         []string{local, filepath.Join(dir, "missing.yaml")},
			wantPath:      "",
			wantMandatory: false,
		},
		{
			name:          "a directory in the search path is skipped",
			paths:         []string{dir, etc},
			wantPath:      etc,
			wantMandatory: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path, mandatory := resolveConfigFile(tc.flag, tc.paths)
			if path != tc.wantPath {
				t.Errorf("path: got %q, want %q", path, tc.wantPath)
			}
			if mandatory != tc.wantMandatory {
				t.Errorf("mandatory: got %v, want %v", mandatory, tc.wantMandatory)
			}
		})
	}
}

// TestGetAppCfgMissingMandatoryFile ensures a bad -c path is an error rather
// than a silent fall-through to defaults.
func TestGetAppCfgMissingMandatoryFile(t *testing.T) {
	if _, err := getAppCfg(filepath.Join(t.TempDir(), "nope.yaml"), true); err == nil {
		t.Fatal("expected an error for a missing mandatory config file")
	}
}

// TestGetAppCfgNoFileUsesDefaults verifies the empty-path case yields the built-in defaults.
func TestGetAppCfgNoFileUsesDefaults(t *testing.T) {
	cfg, err := getAppCfg("", false)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if cfg.Server.Port != defaultCfg.Server.Port {
		t.Errorf("port: got %d, want %d", cfg.Server.Port, defaultCfg.Server.Port)
	}
	if cfg.Obs.Enabled {
		t.Error("observability server should be disabled by default")
	}
}

// TestGetAppCfgFileAndEnv verifies the precedence: config file over defaults, env vars over the file.
func TestGetAppCfgFileAndEnv(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yaml")
	content := "Server:\n  Port: 7000\nObservability:\n  Enabled: true\nEnv:\n  LogLevel: warn\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvVarPrefix+"_ENV_LOGLEVEL", "debug")

	cfg, err := getAppCfg(file, true)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if cfg.Server.Port != 7000 {
		t.Errorf("port: got %d, want 7000", cfg.Server.Port)
	}
	if !cfg.Obs.Enabled {
		t.Error("observability server should be enabled by the config file")
	}
	if cfg.Env.LogLevel != "debug" {
		t.Errorf("log level: got %q, want the env var value %q", cfg.Env.LogLevel, "debug")
	}
}

// TestGetAppCfgEnvPrefix pins the app's env var prefix: VIDEOCONV_ overrides
// the config, the reference-app's REFAPP_ does nothing.
func TestGetAppCfgEnvPrefix(t *testing.T) {
	t.Setenv("VIDEOCONV_SERVER_PORT", "7001")
	t.Setenv("REFAPP_ENV_LOGLEVEL", "debug")

	cfg, err := getAppCfg("", false)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if cfg.Server.Port != 7001 {
		t.Errorf("port: got %d, want 7001 from VIDEOCONV_SERVER_PORT", cfg.Server.Port)
	}
	if cfg.Env.LogLevel == "debug" {
		t.Error("REFAPP_ENV_LOGLEVEL must be ignored")
	}
}

// TestGetAppCfgJobs covers the Jobs section: defaults with an absolute log
// directory, and limits below 1 failing the load.
func TestGetAppCfgJobs(t *testing.T) {
	cfg, err := getAppCfg("", false)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if !filepath.IsAbs(cfg.Jobs.LogDir) || cfg.Jobs.Parallelism < 1 || cfg.Jobs.QueueSize < 1 || cfg.Jobs.HistorySize < 1 {
		t.Errorf("defaults: got %+v; want an absolute LogDir and limits of at least 1", cfg.Jobs)
	}

	for name, env := range map[string][2]string{
		"zero parallelism": {"_JOBS_PARALLELISM", "0"},
		"empty log dir":    {"_JOBS_LOGDIR", " "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(EnvVarPrefix+env[0], env[1])
			if _, err := getAppCfg("", false); err == nil {
				t.Error("want an error")
			}
		})
	}
}

// TestGetAppCfgDB covers the DB section: SQLite by default with an absolute
// path, Postgres selected via the file with the password from an env var, and
// a broken DB config failing the load instead of the startup.
func TestGetAppCfgDB(t *testing.T) {
	t.Run("defaults to sqlite with an absolute path", func(t *testing.T) {
		cfg, err := getAppCfg("", false)
		if err != nil {
			t.Fatalf("getAppCfg: %v", err)
		}
		if cfg.DB.Type != "sqlite" {
			t.Errorf("type: got %q, want sqlite", cfg.DB.Type)
		}
		if !filepath.IsAbs(cfg.DB.Sqlite.Path) {
			t.Errorf("sqlite path: got %q, want an absolute path", cfg.DB.Sqlite.Path)
		}
	})

	t.Run("postgres from file and env", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "config.yaml")
		content := "DB:\n  Type: postgres\n  Postgres:\n    Host: db.local\n    User: app\n    DbName: app\n"
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(EnvVarPrefix+"_DB_POSTGRES_PASSWORD", "s3cret")

		cfg, err := getAppCfg(file, true)
		if err != nil {
			t.Fatalf("getAppCfg: %v", err)
		}
		pg := cfg.DB.gormCfg().Postgres
		if pg.Host != "db.local" || pg.DbName != "app" || pg.Password != "s3cret" {
			t.Errorf("postgres cfg: got %+v", pg)
		}
		if pg.Port != 5432 || pg.SslMode != "require" {
			t.Errorf("postgres defaults lost: got port %d, sslmode %q", pg.Port, pg.SslMode)
		}
	})

	for name, content := range map[string]string{
		"unknown type":          "DB:\n  Type: oracle\n",
		"postgres without host": "DB:\n  Type: postgres\n  Postgres:\n    DbName: app\n",
		"sqlite without path":   "DB:\n  Sqlite:\n    Path: \"\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := getAppCfg(file, true); err == nil {
				t.Fatal("expected an invalid DB config to fail the load")
			}
		})
	}
}

// TestGetAppCfgIgnoresAuth checks a config file written for the reference
// app, with its Auth section, still loads: the section means nothing here.
func TestGetAppCfgIgnoresAuth(t *testing.T) {
	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte("Auth:\n  Method: proxy\nServer:\n  Port: 7002\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := getAppCfg(file, true)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if cfg.Server.Port != 7002 {
		t.Errorf("port: got %d, want 7002", cfg.Server.Port)
	}
}

// TestGetAppCfgServerTrustedProxies covers Server.TrustedProxies: empty by
// default (the request log uses the direct peer), validated on load.
func TestGetAppCfgServerTrustedProxies(t *testing.T) {
	cfg, err := getAppCfg("", false)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if len(cfg.Server.TrustedProxies) != 0 {
		t.Errorf("default: got %v, want none", cfg.Server.TrustedProxies)
	}

	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte("Server:\n  TrustedProxies: [\"10.0.0.0/33\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := getAppCfg(file, true); err == nil {
		t.Fatal("expected an invalid Server.TrustedProxies to fail the load")
	}
}

// TestGetAppCfgFilesRoots covers Files.Roots: the home folder by default,
// relative entries made absolute and blank ones dropped.
func TestGetAppCfgFilesRoots(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cfg, err := getAppCfg("", false)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if want := []string{home}; !slices.Equal(cfg.Files.Roots, want) {
		t.Errorf("default: got %v, want %v", cfg.Files.Roots, want)
	}

	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte("Files:\n  Roots: [\"/data\", \" \", \"media\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = getAppCfg(file, true)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/data", filepath.Join(wd, "media")}; !slices.Equal(cfg.Files.Roots, want) {
		t.Errorf("from the file: got %v, want %v", cfg.Files.Roots, want)
	}
}

// TestNormalizeFilesCfgWithoutHome checks a missing home folder leaves no root
// instead of failing the load.
func TestNormalizeFilesCfgWithoutHome(t *testing.T) {
	c := filesCfg{}
	if err := normalizeFilesCfg(&c, func() (string, error) { return "", errors.New("no home") }); err != nil {
		t.Fatal(err)
	}
	if len(c.Roots) != 0 {
		t.Errorf("roots: got %v, want none", c.Roots)
	}
}

// TestNormalizeFilesCfgDisabled checks Files.Disabled leaves no root, even
// with configured roots and a home folder.
func TestNormalizeFilesCfgDisabled(t *testing.T) {
	c := filesCfg{Disabled: true, Roots: []string{"/data"}}
	if err := normalizeFilesCfg(&c, func() (string, error) { return "/home/u", nil }); err != nil {
		t.Fatal(err)
	}
	if len(c.Roots) != 0 {
		t.Errorf("roots: got %v, want none", c.Roots)
	}
}

// TestGetAppCfgFilesDisabled covers Files.Disabled from the file and from the
// env var: no roots, where Roots: [] still means the home folder.
func TestGetAppCfgFilesDisabled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	file := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(file, []byte("Files:\n  Roots: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := getAppCfg(file, true)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if cfg.Files.Disabled {
		t.Error("Disabled: got true by default, want false")
	}
	if want := []string{home}; !slices.Equal(cfg.Files.Roots, want) {
		t.Errorf("Roots: []: got %v, want %v", cfg.Files.Roots, want)
	}

	if err := os.WriteFile(file, []byte("Files:\n  Disabled: true\n  Roots: [\"/data\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = getAppCfg(file, true)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if !cfg.Files.Disabled || len(cfg.Files.Roots) != 0 {
		t.Errorf("from the file: got Disabled %v, Roots %v, want true and none", cfg.Files.Disabled, cfg.Files.Roots)
	}

	t.Setenv(EnvVarPrefix+"_FILES_DISABLED", "true")
	cfg, err = getAppCfg("", false)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if !cfg.Files.Disabled || len(cfg.Files.Roots) != 0 {
		t.Errorf("from the env: got Disabled %v, Roots %v, want true and none", cfg.Files.Disabled, cfg.Files.Roots)
	}
}

// TestRunServerWiresTheRouter runs the real composition root past the router:
// the main server's port is taken, so runServer fails only once it binds, after
// router.New accepted every dependency it was given.
func TestRunServerWiresTheRouter(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = taken.Close() }()
	port := taken.Addr().(*net.TCPAddr).Port

	file := filepath.Join(t.TempDir(), "config.yaml")
	content := "Server:\n  BindIp: 127.0.0.1\n  Port: " + strconv.Itoa(port) + "\n" +
		"DB:\n  Sqlite:\n    Path: " + filepath.Join(t.TempDir(), "app.db") + "\n" +
		"Jobs:\n  LogDir: " + filepath.Join(t.TempDir(), "job-logs") + "\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	err = runServer(file)
	if err == nil || !strings.Contains(err.Error(), "address already in use") {
		t.Fatalf("got %v, want the bind error of the main server", err)
	}
}

// TestGetAppCfgTools covers the Tools section: no ffprobe path by default
// (ffprobe on PATH), and a path from the env var, trimmed.
func TestGetAppCfgTools(t *testing.T) {
	cfg, err := getAppCfg("", false)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if cfg.Tools.Ffprobe != "" {
		t.Errorf("default Ffprobe: got %q, want empty", cfg.Tools.Ffprobe)
	}

	t.Setenv(EnvVarPrefix+"_TOOLS_FFPROBE", " /opt/ffprobe ")
	cfg, err = getAppCfg("", false)
	if err != nil {
		t.Fatalf("getAppCfg: %v", err)
	}
	if cfg.Tools.Ffprobe != "/opt/ffprobe" {
		t.Errorf("Ffprobe from the env: got %q, want /opt/ffprobe", cfg.Tools.Ffprobe)
	}
}
