package config

import (
	"strings"
	"testing"
)

func TestShippedConfigIsValid(t *testing.T) {
	if _, err := Load("../../config"); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejects(t *testing.T) {
	tests := map[string]struct {
		change func(*Config)
		want   string
	}{
		"duplicate id":   {func(c *Config) { c.Items = append(c.Items, c.Items[0]) }, "duplicate item id"},
		"negative price": {func(c *Config) { c.Items[2].Price = -1 }, "price"},
		"unknown effect": {func(c *Config) { c.Items[2].Effects = map[string]int{"magic": 1} }, "unknown effect"},
		"level too high": {func(c *Config) { c.Items[2].Level = 101 }, "level must be"},
		"level negative": {func(c *Config) { c.Items[2].Level = -1 }, "level must be"},
		"no starter zone": {func(c *Config) {
			for i := range c.Items {
				c.Items[i].Starter = false
			}
		}, "starter"},
		"zero day": {func(c *Config) { c.DaySeconds = 0 }, "day_seconds"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			c, err := Load("../../config")
			if err != nil {
				t.Fatal(err)
			}
			tt.change(c)
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want an error containing %q", err, tt.want)
			}
		})
	}
}
