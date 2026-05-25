package server

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Chart struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

type ServerConfig struct {
	Host            string  `yaml:"host"`
	Port            int     `yaml:"port"`
	LiveMode        bool    `yaml:"live_mode"`
	Monitors        []int32 `yaml:"monitors"`
	LogLevel        string  `yaml:"log_level"`
	HTTPService     bool    `yaml:"http_service"`
	HTTPPort        int     `yaml:"http_port"`
	AdminToken      string  `yaml:"admin_token"`
	AdminDataPath   string  `yaml:"admin_data_path"`
	DefaultMaxUsers int     `yaml:"default_max_users"`

	TCPProxyProtocol bool   `yaml:"tcp_proxy_protocol"`
	RealIPHeader     string `yaml:"real_ip_header"`

	ChatEnabled      bool   `yaml:"chat_enabled"`
	ServerName       string `yaml:"server_name"`
	PhiraAPIEndpoint string `yaml:"phira_api_endpoint"`
	OutboundProxy    string `yaml:"outbound_proxy"`
	RoomListTip      string `yaml:"room_list_tip"`

	ReplayEnabled     bool   `yaml:"replay_enabled"`
	ReplayAutoUpload  bool   `yaml:"replay_auto_upload"`
	ReplayBaseDir     string `yaml:"replay_base_dir"`
	ReplayKeepDays    int    `yaml:"replay_keep_days"`

	ShareStationToken string `yaml:"share_station_token"`
	ShareStationAPI   string `yaml:"share_station_api"`

	RedisEnabled  bool   `yaml:"redis_enabled"`
	RedisAddr     string `yaml:"redis_addr"`
	RedisPassword string `yaml:"redis_password"`
	RedisDB       int    `yaml:"redis_db"`

	TestAccountIDs []int32 `yaml:"test_account_ids"`

	IPBlacklistEnabled    bool `yaml:"ip_blacklist_enabled"`
	IPBlacklistMaxFails   int  `yaml:"ip_blacklist_max_fails"`
	IPBlacklistBanMinutes int  `yaml:"ip_blacklist_ban_minutes"`

	PluginsEnabled bool     `yaml:"plugins_enabled"`
	PluginDir      string   `yaml:"plugin_dir"`
	PluginList     []string `yaml:"plugin_list"`
	PluginMaxRestarts int   `yaml:"plugin_max_restarts"`
}

func DefaultConfig() ServerConfig {
	return ServerConfig{
		Host:            "0.0.0.0",
		Port:            12346,
		LiveMode:        false,
		Monitors:        []int32{2},
		LogLevel:        "info",
		HTTPService:     false,
		HTTPPort:        12347,
		AdminToken:      "",
		AdminDataPath:   "",
		DefaultMaxUsers: 8,

		TCPProxyProtocol: false,
		RealIPHeader:     "",

		ChatEnabled:      true,
		ServerName:       "PhiraMP",
		PhiraAPIEndpoint: "https://phira.5wyxi.com",
		OutboundProxy:    "",
		RoomListTip:      "",

		ReplayEnabled:    false,
		ReplayAutoUpload: false,
		ReplayBaseDir:    "record",
		ReplayKeepDays:   4,

		ShareStationToken: "",
		ShareStationAPI:   "https://share.phira.cn",

		RedisEnabled:  false,
		RedisAddr:     "localhost:6379",
		RedisPassword: "",
		RedisDB:       0,

		TestAccountIDs: nil,

		IPBlacklistEnabled:    true,
		IPBlacklistMaxFails:   10,
		IPBlacklistBanMinutes: 15,

		PluginsEnabled:    false,
		PluginDir:         "plugins",
		PluginList:        nil,
		PluginMaxRestarts: 3,
	}
}

func LoadConfig(path string) (ServerConfig, error) {
	config := DefaultConfig()

	data, err := os.ReadFile(path)
	if err != nil {
		return config, nil
	}

	if err := yaml.Unmarshal(data, &config); err != nil {
		return config, err
	}

	applyEnvOverrides(&config)

	return config, nil
}

func applyEnvOverrides(cfg *ServerConfig) {
	if v := os.Getenv("PHIRAMP_HOST"); v != "" {
		cfg.Host = v
	}
	if v := os.Getenv("PHIRAMP_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.Port = n
		}
	}
	if v := os.Getenv("PHIRAMP_HTTP_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			cfg.HTTPPort = n
		}
	}
	if v := os.Getenv("PHIRAMP_ADMIN_TOKEN"); v != "" {
		cfg.AdminToken = v
	}
	if v := parseBoolEnv("PHIRAMP_HTTP_SERVICE"); v != nil {
		cfg.HTTPService = *v
	}
	if v := parseBoolEnv("PHIRAMP_CHAT_ENABLED"); v != nil {
		cfg.ChatEnabled = *v
	}
	if v := os.Getenv("PHIRAMP_SERVER_NAME"); v != "" {
		cfg.ServerName = v
	}
	if v := os.Getenv("PHIRAMP_PHIRA_API"); v != "" {
		cfg.PhiraAPIEndpoint = v
	}
	if v := os.Getenv("PHIRAMP_OUTBOUND_PROXY"); v != "" {
		cfg.OutboundProxy = v
	}
	if v := os.Getenv("PHIRAMP_REPLAY_AUTO_UPLOAD"); v != "" {
		if b := parseBoolEnv("PHIRAMP_REPLAY_AUTO_UPLOAD"); b != nil {
			cfg.ReplayAutoUpload = *b
		}
	}
	if v := os.Getenv("PHIRAMP_REDIS_ADDR"); v != "" {
		cfg.RedisAddr = v
	}
	if v := os.Getenv("PHIRAMP_REDIS_PASSWORD"); v != "" {
		cfg.RedisPassword = v
	}
}

func parseBoolEnv(key string) *bool {
	v := os.Getenv(key)
	if v == "" {
		return nil
	}
	b := strings.EqualFold(v, "true") || strings.EqualFold(v, "1") || strings.EqualFold(v, "yes")
	return &b
}

func (c ServerConfig) IsDebugEnabled() bool {
	return c.LogLevel == "debug"
}

func (c ServerConfig) IsChatEnabled() bool {
	return c.ChatEnabled
}

func (c *ServerConfig) GetPhiraAPIEndpoint() string {
	if c.PhiraAPIEndpoint == "" {
		return "https://phira.5wyxi.com"
	}
	return strings.TrimRight(c.PhiraAPIEndpoint, "/")
}

func (c *ServerConfig) GetServerName() string {
	if c.ServerName == "" {
		return "PhiraMP"
	}
	return c.ServerName
}

func (c *ServerConfig) GetReplayBaseDir() string {
	if c.ReplayBaseDir == "" {
		return "record"
	}
	return c.ReplayBaseDir
}

func (c *ServerConfig) GetReplayKeepDays() int {
	if c.ReplayKeepDays <= 0 {
		return 4
	}
	return c.ReplayKeepDays
}

func (c *ServerConfig) IsTestAccount(id int32) bool {
	for _, tid := range c.TestAccountIDs {
		if tid == id {
			return true
		}
	}
	return false
}

func (c *ServerConfig) Validate() error {
	if c.HTTPPort <= 0 || c.HTTPPort > 65535 {
		return fmt.Errorf("无效的 HTTP 端口: %d", c.HTTPPort)
	}
	if c.Port <= 0 || c.Port > 65535 {
		return fmt.Errorf("无效的 TCP 端口: %d", c.Port)
	}
	return nil
}

type Record struct {
	ID        int32   `json:"id"`
	Player    int32   `json:"player"`
	Score     int32   `json:"score"`
	Perfect   int32   `json:"perfect"`
	Good      int32   `json:"good"`
	Bad       int32   `json:"bad"`
	Miss      int32   `json:"miss"`
	MaxCombo  int32   `json:"max_combo"`
	Accuracy  float32 `json:"accuracy"`
	FullCombo bool    `json:"full_combo"`
	Std       float32 `json:"std"`
	StdScore  float32 `json:"std_score"`
}