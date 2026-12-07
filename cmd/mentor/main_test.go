package main

import (
	"slices"
	"testing"
	"time"

	mentoradv "github.com/rafaelqueiroz89/mentor/internal/mentor"
)

func TestParseConfig(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		want    config
		wantErr bool
	}{
		{
			name: "defaults",
			want: config{addr: "127.0.0.1:8080", data: "data/mentor.json", model: mentoradv.DefaultModel, timeout: 20 * time.Second},
		},
		{
			name: "environment",
			env:  map[string]string{"MENTOR_ADDR": ":9090", "MENTOR_LLM_TIMEOUT": "5s", "MENTOR_FAULT": "timeout", "ANTHROPIC_API_KEY": "k"},
			want: config{addr: ":9090", data: "data/mentor.json", model: mentoradv.DefaultModel, timeout: 5 * time.Second, fault: mentoradv.FaultTimeout, apiKey: "k"},
		},
		{
			name: "flags win over environment",
			args: []string{"-addr", ":7070", "-timeout", "2s"},
			env:  map[string]string{"MENTOR_ADDR": ":9090", "MENTOR_LLM_TIMEOUT": "5s"},
			want: config{addr: ":7070", data: "data/mentor.json", model: mentoradv.DefaultModel, timeout: 2 * time.Second},
		},
		{name: "bad timeout", env: map[string]string{"MENTOR_LLM_TIMEOUT": "soon"}, wantErr: true},
		{name: "negative timeout", args: []string{"-timeout", "-1s"}, wantErr: true},
		{name: "unknown fault", env: map[string]string{"MENTOR_FAULT": "explode"}, wantErr: true},
		{name: "unknown flag", args: []string{"-nope"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseConfig(tt.args, func(k string) string { return tt.env[k] })
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseConfig() error = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Errorf("parseConfig() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestAdvisorMode(t *testing.T) {
	tests := []struct {
		cfg  config
		want string
	}{
		{config{model: "m"}, "offline (no ANTHROPIC_API_KEY), graph-based paths only"},
		{config{model: "m", apiKey: "k"}, "Claude (m)"},
		{config{model: "m", apiKey: "k", fault: mentoradv.FaultError}, "Claude (m), fault injection: error"},
	}
	for _, tt := range tests {
		if _, got := advisor(tt.cfg, nil); got != tt.want {
			t.Errorf("advisor(%+v) mode = %q, want %q", tt.cfg, got, tt.want)
		}
	}
}

func TestAllowedHosts(t *testing.T) {
	tests := []struct {
		addr string
		want []string
	}{
		{"127.0.0.1:8080", []string{"localhost", "127.0.0.1", "::1"}},
		{"127.0.0.2:8080", []string{"localhost", "127.0.0.1", "::1", "127.0.0.2"}},
		{"[::1]:8080", []string{"localhost", "127.0.0.1", "::1"}},
		{"localhost:8080", []string{"localhost", "127.0.0.1", "::1"}},
		{":8080", nil},
		{"192.168.1.5:8080", nil},
		{"not an address", nil},
	}
	for _, tt := range tests {
		if got := allowedHosts(tt.addr); !slices.Equal(got, tt.want) {
			t.Errorf("allowedHosts(%q) = %v, want %v", tt.addr, got, tt.want)
		}
	}
}
