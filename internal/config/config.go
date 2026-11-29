// Package config reads the API's settings from the environment.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// API holds every setting the orders API reads at startup.
type API struct {
	Port        int
	ServiceName string
	LogLevel    string

	DB Database

	SMTP SMTP

	CacheMaxEntries     int
	CatalogSyncInterval time.Duration
	CatalogSyncPageSize int
}

// Database holds the Postgres connection settings.
type Database struct {
	Host           string
	Port           int
	Name           string
	User           string
	Password       string
	SSLMode        string
	PoolMax        int
	AcquireTimeout time.Duration
	QueryTimeout   time.Duration
}

// SMTP holds the order confirmation mail settings. Mail is off when Host is
// empty.
type SMTP struct {
	Host string
	Port int
	From string
}

// Enabled reports whether order confirmation mail is configured.
func (s SMTP) Enabled() bool { return s.Host != "" }

// DSN returns the connection string for the database.
func (d Database) DSN() string {
	return fmt.Sprintf("host=%s port=%d dbname=%s user=%s password=%s sslmode=%s",
		d.Host, d.Port, d.Name, d.User, d.Password, d.SSLMode)
}

// LoadAPI reads the API settings. It returns every invalid setting it finds,
// joined, so a misconfigured deployment reports all of them at once.
func LoadAPI() (API, error) {
	r := reader{}
	c := API{
		Port:        r.int("PORT", 8080),
		ServiceName: firstNonEmpty(os.Getenv("OTEL_SERVICE_NAME"), os.Getenv("SERVICE_NAME"), "shopfront-api"),
		LogLevel:    r.str("LOG_LEVEL", "info"),
		DB:          loadDatabase(&r),
		SMTP: SMTP{
			Host: r.str("SMTP_HOST", ""),
			From: r.str("SMTP_FROM", "orders@shopfront.example"),
		},
		CacheMaxEntries:     r.int("CACHE_MAX_ENTRIES", 1024),
		CatalogSyncInterval: r.duration("CATALOG_SYNC_INTERVAL", 250*time.Millisecond),
		CatalogSyncPageSize: r.int("CATALOG_SYNC_PAGE_SIZE", 200),
	}

	if c.SMTP.Host != "" {
		if os.Getenv("SMTP_PORT") == "" {
			r.errs = append(r.errs, errors.New("SMTP_PORT is required when SMTP_HOST is set"))
		} else {
			c.SMTP.Port = r.int("SMTP_PORT", 0)
		}
	}
	if c.CacheMaxEntries < 0 {
		r.errs = append(r.errs, errors.New("CACHE_MAX_ENTRIES must not be negative"))
	}
	if c.CatalogSyncPageSize < 1 {
		r.errs = append(r.errs, errors.New("CATALOG_SYNC_PAGE_SIZE must be at least 1"))
	}
	if c.DB.PoolMax < 1 {
		r.errs = append(r.errs, errors.New("DB_POOL_MAX must be at least 1"))
	}
	return c, errors.Join(r.errs...)
}

// LoadDatabase reads only the database settings, for the migrate and
// import-catalog commands.
func LoadDatabase() (Database, error) {
	r := reader{}
	d := loadDatabase(&r)
	return d, errors.Join(r.errs...)
}

func loadDatabase(r *reader) Database {
	return Database{
		Host:           r.str("DB_HOST", "localhost"),
		Port:           r.int("DB_PORT", 5432),
		Name:           r.str("DB_NAME", "shopfront"),
		User:           r.str("DB_USER", "shopfront"),
		Password:       r.str("DB_PASSWORD", ""),
		SSLMode:        r.str("DB_SSLMODE", "disable"),
		PoolMax:        r.int("DB_POOL_MAX", 10),
		AcquireTimeout: r.duration("DB_ACQUIRE_TIMEOUT", 3*time.Second),
		QueryTimeout:   r.duration("DB_QUERY_TIMEOUT", 5*time.Second),
	}
}

type reader struct{ errs []error }

func (r *reader) str(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return def
}

func (r *reader) int(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be an integer, got %q", key, v))
		return def
	}
	return n
}

func (r *reader) duration(key string, def time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		r.errs = append(r.errs, fmt.Errorf("%s must be a duration such as 250ms, got %q", key, v))
		return def
	}
	return d
}

func firstNonEmpty(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}
