package config

import (
	"strings"
	"testing"
)

// Test_Load_shippedConfig checks the real files, so a bad edit to them fails here
// before it can stop the server from starting.
func Test_Load_shippedConfig(test *testing.T) {
	if _, err := Load("../../config"); err != nil {
		test.Fatal(err)
	}
}

// Test_Validate_rejectsBadConfig starts from the good config and breaks one thing
// at a time, so each failure can only come from the rule being tested.
func Test_Validate_rejectsBadConfig(test *testing.T) {
	testCases := map[string]struct {
		change    func(*Config)
		wantError string
	}{
		"duplicate id":   {func(config *Config) { config.Items = append(config.Items, config.Items[0]) }, "duplicate item id"},
		"negative price": {func(config *Config) { config.Items[2].Price = -1 }, "price"},
		"unknown effect": {func(config *Config) { config.Items[2].Effects = map[string]int{"magic": 1} }, "unknown effect"},
		"level too high": {func(config *Config) { config.Items[2].Level = 101 }, "level must be"},
		"level negative": {func(config *Config) { config.Items[2].Level = -1 }, "level must be"},
		"no starter zone": {func(config *Config) {
			// Change items by index: a plain range loop hands out copies.
			for index := range config.Items {
				config.Items[index].Starter = false
			}
		}, "starter"},
		"huge price": {func(config *Config) { config.Items[2].Price = maxAmount + 1 }, "price"},
		"huge day":   {func(config *Config) { config.DaySeconds = MaxSeconds + 1 }, "day_seconds"},
		"zero day":   {func(config *Config) { config.DaySeconds = 0 }, "day_seconds"},
	}
	for name, testCase := range testCases {
		test.Run(name, func(test *testing.T) {
			// Load again each time so one case's damage cannot leak into the next.
			config, err := Load("../../config")
			if err != nil {
				test.Fatal(err)
			}
			testCase.change(config)
			if err := config.Validate(); err == nil || !strings.Contains(err.Error(), testCase.wantError) {
				test.Fatalf("got %v, want an error containing %q", err, testCase.wantError)
			}
		})
	}
}
