package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/joho/godotenv"
)

type MaintenanceConfig struct {
	UsageEventsRetentionMonths    int
	DailyCostRetentionMonths      int
	PartitionsAheadCount          int
	MaintenanceScheduleDayOfMonth int
	MaintenanceScheduleHour       int
}

type JobCreatorConfig struct {
	IntervalMinutes int
}

type Config struct {
	Server      ServerConfig
	Database    DatabaseConfig
	Maintenance MaintenanceConfig
	JobCreator  JobCreatorConfig
}

type ServerConfig struct {
	Port            string
	Host            string
	AllowedOrigins  []string
	ShutdownTimeout int
	AdminAPIKey     string // empty disables the admin API
	JWTSecret       string // signs dashboard session tokens; required
	JWTTTLHours     int
	LogFormat       string // "json" (default) or "text"
	LogLevel        string // debug, info (default), warn, error
}

type DatabaseConfig struct {
	Host            string
	Port            int
	User            string
	Password        string
	DBName          string
	MaxConns        int
	MinConns        int
	MaxConnLifetime int
	MaxConnIdleTime int
	Debug           bool // when true, log every query (SQL + args) to stdout
}

var (
	instance *Config
	once     sync.Once
)

func GetConfig() *Config {
	once.Do(func() {
		instance = loadConfig()
	})
	return instance
}

func loadConfig() *Config {
	_ = godotenv.Load()

	return &Config{
		Server: ServerConfig{
			Port:            getEnv("SERVER_PORT", "8080"),
			Host:            getEnv("SERVER_HOST", "0.0.0.0"),
			AllowedOrigins:  splitList(getEnv("ALLOWED_ORIGINS", "*")),
			ShutdownTimeout: getEnvAsInt("SHUTDOWN_TIMEOUT", 30),
			AdminAPIKey:     getEnv("ADMIN_API_KEY", ""),
			JWTSecret:       getEnv("JWT_SECRET", ""),
			JWTTTLHours:     getEnvAsInt("JWT_TTL_HOURS", 168),
			LogFormat:       getEnv("LOG_FORMAT", "json"),
			LogLevel:        getEnv("LOG_LEVEL", "info"),
		},
		Database: DatabaseConfig{
			Host:            getEnv("DB_HOST", "localhost"),
			Port:            getEnvAsInt("DB_PORT", 5432),
			User:            getEnv("DB_USER", "postgres"),
			Password:        getEnv("DB_PASSWORD", "postgres"),
			DBName:          getEnv("DB_NAME", "llm_meter"),
			MaxConns:        getEnvAsInt("DB_MAX_CONNS", 25),
			MinConns:        getEnvAsInt("DB_MIN_CONNS", 5),
			MaxConnLifetime: getEnvAsInt("DB_MAX_CONN_LIFETIME", 3600),
			MaxConnIdleTime: getEnvAsInt("DB_MAX_CONN_IDLE_TIME", 600),
			Debug:           getEnv("DB_DEBUG", "") == "1" || getEnv("DB_DEBUG", "") == "true",
		},
		Maintenance: MaintenanceConfig{
			UsageEventsRetentionMonths:    getEnvAsInt("MAINTENANCE_USAGE_EVENTS_RETENTION_MONTHS", 6),
			DailyCostRetentionMonths:      getEnvAsInt("MAINTENANCE_DAILY_COST_RETENTION_MONTHS", 12),
			PartitionsAheadCount:          getEnvAsInt("MAINTENANCE_PARTITIONS_AHEAD", 3),
			MaintenanceScheduleDayOfMonth: getEnvAsInt("MAINTENANCE_SCHEDULE_DAY", 1),
			MaintenanceScheduleHour:       getEnvAsInt("MAINTENANCE_SCHEDULE_HOUR", 2),
		},
		JobCreator: JobCreatorConfig{
			IntervalMinutes: getEnvAsInt("JOB_CREATOR_INTERVAL_MINUTES", 120),
		},
	}
}

func (c *DatabaseConfig) GetDSN() string {
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=disable",
		c.Host, c.Port, c.User, c.Password, c.DBName,
	)
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvAsInt(key string, defaultValue int) int {
	valueStr := getEnv(key, "")
	if value, err := strconv.Atoi(valueStr); err == nil {
		return value
	}
	return defaultValue
}

// splitList parses a comma-separated list, dropping blanks: "a, b,," -> [a b].
func splitList(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}
