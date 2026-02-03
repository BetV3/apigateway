package config

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// Config represents the complete gateway configuration.
type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Backends []Backend      `yaml:"backends"`
	Routes   []Route        `yaml:"routes"`
	Auth     AuthConfig     `yaml:"auth"`
	Redis    RedisConfig    `yaml:"redis"`
}

// ServerConfig holds server-level settings.
type ServerConfig struct {
	Port            int           `yaml:"port"`
	ReadTimeout     time.Duration `yaml:"readTimeout"`
	WriteTimeout    time.Duration `yaml:"writeTimeout"`
	IdleTimeout     time.Duration `yaml:"idleTimeout"`
	ShutdownTimeout time.Duration `yaml:"shutdownTimeout"`
}

// Backend represents an upstream service.
type Backend struct {
	Name        string   `yaml:"name"`
	Upstreams   []string `yaml:"upstreams"`
	HealthCheck string   `yaml:"healthCheck"`
}

// Route defines a single route configuration.
type Route struct {
	Path       string          `yaml:"path"`
	Methods    []string        `yaml:"methods"`
	Backend    string          `yaml:"backend"`
	StripPath  bool            `yaml:"stripPath"`
	Auth       RouteAuth       `yaml:"auth"`
	RateLimit  *RateLimitConfig `yaml:"rateLimit"`
	Timeout    time.Duration   `yaml:"timeout"`
}

// RouteAuth specifies authentication requirements for a route.
type RouteAuth struct {
	Mode          string   `yaml:"mode"` // required, optional, none
	RequiredRoles []string `yaml:"requiredRoles"`
}

// RateLimitConfig defines rate limiting settings.
type RateLimitConfig struct {
	Requests int           `yaml:"requests"`
	Window   time.Duration `yaml:"window"`
	Burst    int           `yaml:"burst"`
	Key      string        `yaml:"key"` // ip, user, apikey
}

// AuthConfig holds JWT authentication settings.
type AuthConfig struct {
	JWKSURL         string        `yaml:"jwksUrl"`
	Issuer          string        `yaml:"issuer"`
	Audience        string        `yaml:"audience"`
	CacheExpiration time.Duration `yaml:"cacheExpiration"`
}

// RedisConfig holds Redis connection settings.
type RedisConfig struct {
	Addr     string `yaml:"addr"`
	Password string `yaml:"password"`
	DB       int    `yaml:"db"`
}

// Load reads and parses a configuration file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config file: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validating config: %w", err)
	}

	cfg.setDefaults()
	return &cfg, nil
}

// Validate checks the configuration for errors.
func (c *Config) Validate() error {
	if len(c.Routes) == 0 {
		return fmt.Errorf("at least one route is required")
	}

	backendNames := make(map[string]bool)
	for _, b := range c.Backends {
		if b.Name == "" {
			return fmt.Errorf("backend name is required")
		}
		if len(b.Upstreams) == 0 {
			return fmt.Errorf("backend %s must have at least one upstream", b.Name)
		}
		backendNames[b.Name] = true
	}

	for i, r := range c.Routes {
		if r.Path == "" {
			return fmt.Errorf("route %d: path is required", i)
		}
		if r.Backend == "" {
			return fmt.Errorf("route %d: backend is required", i)
		}
		if !backendNames[r.Backend] {
			return fmt.Errorf("route %d: backend %s not defined", i, r.Backend)
		}
		if r.Auth.Mode != "" && r.Auth.Mode != "required" && r.Auth.Mode != "optional" && r.Auth.Mode != "none" {
			return fmt.Errorf("route %d: invalid auth mode %s", i, r.Auth.Mode)
		}
		if r.RateLimit != nil {
			if r.RateLimit.Key != "" && r.RateLimit.Key != "ip" && r.RateLimit.Key != "user" && r.RateLimit.Key != "apikey" {
				return fmt.Errorf("route %d: invalid rate limit key %s", i, r.RateLimit.Key)
			}
		}
	}

	return nil
}

func (c *Config) setDefaults() {
	if c.Server.Port == 0 {
		c.Server.Port = 8080
	}
	if c.Server.ReadTimeout == 0 {
		c.Server.ReadTimeout = 10 * time.Second
	}
	if c.Server.WriteTimeout == 0 {
		c.Server.WriteTimeout = 10 * time.Second
	}
	if c.Server.IdleTimeout == 0 {
		c.Server.IdleTimeout = 60 * time.Second
	}
	if c.Server.ShutdownTimeout == 0 {
		c.Server.ShutdownTimeout = 30 * time.Second
	}

	for i := range c.Routes {
		if c.Routes[i].Auth.Mode == "" {
			c.Routes[i].Auth.Mode = "none"
		}
		if c.Routes[i].Timeout == 0 {
			c.Routes[i].Timeout = 30 * time.Second
		}
		if len(c.Routes[i].Methods) == 0 {
			c.Routes[i].Methods = []string{"GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS"}
		}
		if c.Routes[i].RateLimit != nil {
			if c.Routes[i].RateLimit.Key == "" {
				c.Routes[i].RateLimit.Key = "ip"
			}
			if c.Routes[i].RateLimit.Window == 0 {
				c.Routes[i].RateLimit.Window = time.Minute
			}
			if c.Routes[i].RateLimit.Burst == 0 {
				c.Routes[i].RateLimit.Burst = c.Routes[i].RateLimit.Requests
			}
		}
	}

	if c.Auth.CacheExpiration == 0 {
		c.Auth.CacheExpiration = 5 * time.Minute
	}

	if c.Redis.Addr == "" {
		c.Redis.Addr = "localhost:6379"
	}
}

// GetBackend returns a backend by name.
func (c *Config) GetBackend(name string) *Backend {
	for i := range c.Backends {
		if c.Backends[i].Name == name {
			return &c.Backends[i]
		}
	}
	return nil
}
