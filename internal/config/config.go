package config

import (
	"os"
	"path/filepath"
)

type Config struct {
	ListenAddr   string `json:"listen_addr"`
	ProxyAddr    string `json:"proxy_addr"`
	DataDir      string `json:"data_dir"`
	DBPath       string `json:"db_path"`
	STRMRoot     string `json:"strm_root"`
	AdminUser    string `json:"admin_user"`
	AdminPass    string `json:"admin_pass"`
	JWTSecret    string `json:"jwt_secret"`
	SecretKey    string `json:"-"`
	BaseURL      string `json:"base_url"`
	LogBufferMax int    `json:"log_buffer_max"`
}

func Load() *Config {
	dataDir := envOr("SKYSTRM_DATA_DIR", "./data")
	strmRoot := envOr("SKYSTRM_STRM_ROOT", "./strm")
	dbPath := envOr("SKYSTRM_DB_PATH", filepath.Join(dataDir, "skystrm.db"))

	jwtSecret := envOr("SKYSTRM_JWT_SECRET", "skystrm-change-me-in-production")
	return &Config{
		ListenAddr:   envOr("SKYSTRM_LISTEN_ADDR", ":9527"),
		ProxyAddr:    envOr("SKYSTRM_PROXY_ADDR", ":8095"),
		DataDir:      dataDir,
		DBPath:       dbPath,
		STRMRoot:     strmRoot,
		AdminUser:    envOr("SKYSTRM_ADMIN_USER", "admin"),
		AdminPass:    envOr("SKYSTRM_ADMIN_PASS", "admin123"),
		JWTSecret:    jwtSecret,
		SecretKey:    envOr("SKYSTRM_SECRET_KEY", jwtSecret),
		BaseURL:      envOr("SKYSTRM_BASE_URL", "http://127.0.0.1:9527"),
		LogBufferMax: 500,
	}
}

func (c *Config) EnsureDirs() error {
	if err := os.MkdirAll(c.DataDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(c.STRMRoot, 0o755); err != nil {
		return err
	}
	return os.MkdirAll(filepath.Dir(c.DBPath), 0o755)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
