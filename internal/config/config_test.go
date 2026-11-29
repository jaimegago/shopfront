package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoadAPIDefaults(t *testing.T) {
	c, err := LoadAPI()
	if err != nil {
		t.Fatalf("LoadAPI: %v", err)
	}
	if c.Port != 8080 || c.DB.PoolMax != 10 || c.CacheMaxEntries != 1024 {
		t.Fatalf("unexpected defaults: %+v", c)
	}
	if c.DB.AcquireTimeout != 3*time.Second {
		t.Fatalf("acquire timeout = %v", c.DB.AcquireTimeout)
	}
	if c.SMTP.Enabled() {
		t.Fatal("mail should be off without SMTP_HOST")
	}
}

func TestSMTPPortRequiredWithHost(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.com")
	_, err := LoadAPI()
	if err == nil || !strings.Contains(err.Error(), "SMTP_PORT is required when SMTP_HOST is set") {
		t.Fatalf("err = %v", err)
	}
}

func TestSMTPConfigured(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_PORT", "587")
	c, err := LoadAPI()
	if err != nil {
		t.Fatalf("LoadAPI: %v", err)
	}
	if !c.SMTP.Enabled() || c.SMTP.Port != 587 {
		t.Fatalf("smtp = %+v", c.SMTP)
	}
}

func TestInvalidValuesAreAllReported(t *testing.T) {
	t.Setenv("PORT", "eighty")
	t.Setenv("DB_ACQUIRE_TIMEOUT", "3")
	t.Setenv("CACHE_MAX_ENTRIES", "-1")
	_, err := LoadAPI()
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"PORT", "DB_ACQUIRE_TIMEOUT", "CACHE_MAX_ENTRIES"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestCacheLimitZeroIsAccepted(t *testing.T) {
	t.Setenv("CACHE_MAX_ENTRIES", "0")
	c, err := LoadAPI()
	if err != nil {
		t.Fatalf("LoadAPI: %v", err)
	}
	if c.CacheMaxEntries != 0 {
		t.Fatalf("CacheMaxEntries = %d", c.CacheMaxEntries)
	}
}
