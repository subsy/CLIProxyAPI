package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/MoeForge/moego/json"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/dashboard"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSnapshotToWebhook(t *testing.T) {
	const overview = `{"observed_at":"2026-12-15T12:00:00Z","routing":{"strategy":"reset-soonest"},
	"groups":[{"provider":"codex","credentials":[
		{"id":"private-a","plan":"plus","routing_order":3,"auth_kind":"oauth","email":"private@example.com",
		 "windows":[{"key":"secondary","window_minutes":10080,"used_fraction":0.8}]},
		{"id":"private-key","auth_kind":"apikey","routing_order":1}]},
		{"provider":"codex","credentials":[
		{"id":"private-b","plan":"pro","routing_order":2,"auth_kind":"oauth","windows":[
		 {"key":"secondary","window_minutes":300,"used_fraction":0.25},
		 {"key":"primary","window_minutes":10080,"used_fraction":0.4,"reset_at":"2026-12-17T18:00:00Z"},
		 {"key":"addon:primary","limit":"addon","window_minutes":10080,"used_fraction":0.99}]}]},
		{"provider":"claude","credentials":[{"id":"private-c","plan":"private-plan","windows":[
		 {"key":"7d","window_minutes":10080,"used_fraction":-1},
		 {"key":"7d_oi","window_minutes":10080,"used_fraction":0.1},
		 {"key":"5h","window_minutes":300,"used_fraction":0.1,"reset_at":"2026-12-15T11:00:00Z"}]}]}]}`
	const history = `{"credentials":[{"id":"private-b","samples":[{"t":1797325200,"w":[{"k":"primary","u":0.2}]}]}]}`
	const webhook = "https://trmnl.com/api/custom_plugins/fixture"
	var posted []byte
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		body := ""
		switch r.URL.String() {
		case "http://127.0.0.1:8317/v8/management/routing/overview":
			body = overview
		case "http://127.0.0.1:8317/v8/management/routing/quota-history":
			body = history
		case webhook:
			if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "" {
				t.Fatal("unexpected webhook method or headers")
			}
			posted, _ = io.ReadAll(r.Body)
		default:
			t.Fatal("unexpected endpoint")
		}
		if body != "" && (r.Method != "GET" || r.Header.Get("Authorization") != "Bearer private-key") {
			t.Fatal("expected authenticated read")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	body, err := snapshot(client, "http://127.0.0.1:8317/", "private-key", "")
	if err != nil {
		t.Fatal(err)
	}
	if posted != nil || bytes.Contains(body, []byte("private")) {
		t.Fatal("unexpected data disclosure")
	}
	if errPost := publish(client, webhook, body); errPost != nil {
		t.Fatal(errPost)
	}
	var payload struct {
		Display display `json:"merge_variables"`
	}
	if errDecode := json.Unmarshal(posted, &payload); errDecode != nil {
		t.Fatal(errDecode)
	}
	panels := payload.Display.Panels
	if len(panels) != 2 || panels[0].Name != "Claude" || panels[0].Left != -1 || panels[0].Rows[0].Short != -1 {
		t.Fatalf("unknown or expired quota: %+v", panels)
	}
	p := panels[1]
	if p.Total != 2 || p.Left != 40 || p.Known != 2 || p.Rows[0] != (row{Rank: 1, Label: "Pro 02", Short: 75, Week: 60, Reset: "2d 6h"}) || p.Rows[1].Label != "Plus 01" {
		t.Fatalf("wrong order across plans or incorrect quota: %+v", p)
	}
	if p.Path != "M330 20L336 60" {
		t.Fatalf("unexpected chart %q", p.Path)
	}
}

func TestBurndownGapsAndResets(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	at := func(hours int) int64 { return now.Add(time.Duration(hours) * time.Hour).Unix() }
	var b burndown
	b.add([]dashboard.HistorySample{
		{At: at(-12), Windows: []dashboard.HistoryWindow{{Key: "7d", Used: .8, ResetAt: at(-6)}}},
		{At: at(-3), Windows: []dashboard.HistoryWindow{{Key: "7d", Used: .1, ResetAt: at(162)}}},
	}, coreauth.QuotaWindow{Key: "7d", UsedFraction: .2}, now, now)
	left, known, path := b.chart()
	if left != 80 || known != 1 || path != "M312 80L318 80M330 10L336 20" {
		t.Fatalf("left=%d known=%d path=%q", left, known, path)
	}
}

func TestRotationAndParkedAccounts(t *testing.T) {
	for _, strategy := range []string{"round-robin", "weighted-round-robin", "fill-first", "reset-soonest"} {
		var data routingOverview
		if err := json.Unmarshal([]byte(`{"groups":[{"provider":"claude","credentials":[{"id":"a","disabled":true},{"id":"b","needs_relogin":"private"},{"id":"c","unavailable":true},{"id":"d","routing_tier":"exhausted"},{"id":"e","routing_order":5}]},{"provider":"codex","credentials":[{"id":"f"}]}]}`), &data); err != nil {
			t.Fatal(err)
		}
		data.Routing.Strategy = strategy
		panels := screen(data, quotaHistory{}, "claude").Panels
		if len(panels) != 1 || panels[0].Ready != 1 {
			t.Fatalf("wrong provider or ready count: %+v", panels)
		}
		for i, state := range []string{"", "Off", "Login", "Wait", "Limit"} {
			r := panels[0].Rows[i]
			wantRank := 0
			if i == 0 && !strings.Contains(strategy, "round-robin") {
				wantRank = 1
			}
			if r.State != state || r.Rank != wantRank {
				t.Errorf("%s row %d: %+v", strategy, i, r)
			}
		}
	}
}

func TestWebhookErrorsKeepURLPrivate(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "trmnl.com" {
			t.Fatal("unexpected host")
		}
		return nil, errors.New("network down")
	})}
	for _, url := range []string{"https://trmnl.com/api/custom_plugins/private", "https://example.org/private"} {
		if err := publish(client, url, nil); err == nil || strings.Contains(err.Error(), "/private") {
			t.Fatal("expected a sanitized error")
		}
	}
}

func TestLargeRosterFitsWebhook(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	var data display
	for _, provider := range []string{"claude", "codex"} {
		var accounts []account
		for i := range 50 {
			used := 0.0
			if i >= 12 {
				used = 1
			}
			accounts = append(accounts, account{
				ID: time.Duration(i).String(), Plan: "ultra", Order: i + 1, Observed: now.Add(-7 * 24 * time.Hour),
				Windows: []coreauth.QuotaWindow{
					{Key: "7d", WindowMinutes: 10080, UsedFraction: used, ResetAt: now.Add(23*time.Hour + 59*time.Minute)},
					{Key: "5h", WindowMinutes: 300},
				},
			})
		}
		p := providerPanel(provider, accounts, nil, now, true)
		if len(p.Rows) != 12 || p.Total != 50 || p.Left != 24 {
			t.Fatalf("truncated the aggregate: %+v", p)
		}
		data.Panels = append(data.Panels, p)
	}
	body, err := webhookBody(data)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("100 subscriptions, %d bytes", len(body))
}
