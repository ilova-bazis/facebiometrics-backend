package config

import (
	"os"
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		default_ time.Duration
		want     time.Duration
		wantErr  bool
	}{
		{"empty uses default", "", 30 * time.Second, 30 * time.Second, false},
		{"valid seconds", "5s", time.Minute, 5 * time.Second, false},
		{"valid minutes", "2m", time.Second, 2 * time.Minute, false},
		{"invalid", "abc", time.Second, 0, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key := "TEST_PARSE_DURATION"
			if tc.value == "" {
				os.Unsetenv(key)
			} else {
				os.Setenv(key, tc.value)
			}
			defer os.Unsetenv(key)

			got, err := parseDuration(key, tc.default_)
			if tc.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("expected %v, got %v", tc.want, got)
			}
		})
	}
}

func TestParseBool(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		default_ bool
		want     bool
	}{
		{"empty uses default", "", true, true},
		{"true", "true", false, true},
		{"1", "1", false, true},
		{"yes", "yes", false, true},
		{"false", "false", true, false},
		{"0", "0", true, false},
		{"no", "no", true, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key := "TEST_PARSE_BOOL"
			if tc.value == "" {
				os.Unsetenv(key)
			} else {
				os.Setenv(key, tc.value)
			}
			defer os.Unsetenv(key)

			got := parseBool(key, tc.default_)
			if got != tc.want {
				t.Fatalf("expected %v, got %v", tc.want, got)
			}
		})
	}
}

func TestGetDefault(t *testing.T) {
	key := "TEST_GET_DEFAULT"
	os.Unsetenv(key)
	defer os.Unsetenv(key)

	if got := getDefault(key, "fallback"); got != "fallback" {
		t.Fatalf("expected fallback, got %s", got)
	}

	os.Setenv(key, "set")
	if got := getDefault(key, "fallback"); got != "set" {
		t.Fatalf("expected set, got %s", got)
	}
}
