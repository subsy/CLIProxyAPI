package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/dashboard"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
)

// Read only the dashboard fields used locally. Never forward the management responses.
type routingOverview struct {
	At      time.Time `json:"observed_at"`
	Routing struct {
		Strategy string `json:"strategy"`
	} `json:"routing"`
	Groups []struct {
		Provider    string    `json:"provider"`
		Credentials []account `json:"credentials"`
	} `json:"groups"`
}

type account struct {
	ID          string                 `json:"id"`
	Kind        string                 `json:"auth_kind"`
	Plan        string                 `json:"plan"`
	Order       int                    `json:"routing_order"`
	Tier        string                 `json:"routing_tier"`
	Disabled    bool                   `json:"disabled"`
	Unavailable bool                   `json:"unavailable"`
	Status      string                 `json:"status"`
	Login       string                 `json:"needs_relogin"`
	Observed    time.Time              `json:"quota_observed_at"`
	Windows     []coreauth.QuotaWindow `json:"windows"`
}

type quotaHistory struct {
	Credentials []struct {
		ID      string                    `json:"id"`
		Samples []dashboard.HistorySample `json:"samples"`
	} `json:"credentials"`
}

type display struct {
	Updated  string  `json:"updated"`
	Strategy string  `json:"strategy"`
	Panels   []panel `json:"panels"`
}

type panel struct {
	Name  string `json:"name"`
	Total int    `json:"total"`
	Ready int    `json:"ready"`
	Known int    `json:"known"`
	Left  int    `json:"left"`
	Path  string `json:"path"`
	Rows  []row  `json:"rows"`
}

type row struct {
	Rank  int    `json:"rank"`
	Label string `json:"label"`
	Short int    `json:"short"`
	Week  int    `json:"week"`
	Reset string `json:"reset"`
	State string `json:"state"`
}

func screen(overview routingOverview, history quotaHistory, filter string) display {
	strategy := overview.Routing.Strategy
	out := display{
		Updated:  overview.At.UTC().Format("02 Jan 15:04 UTC"),
		Strategy: strings.ReplaceAll(strategy, "-", " "),
		Panels:   []panel{},
	}
	ordered := strategy == coreauth.RoutingStrategyResetSoonest || strategy == coreauth.RoutingStrategyFillFirst
	samples := make(map[string][]dashboard.HistorySample)
	for _, c := range history.Credentials {
		samples[c.ID] = c.Samples
	}
	// The proxy currently parses subscription windows for these two providers.
	for _, provider := range []string{"claude", "codex"} {
		if filter != "" && provider != filter {
			continue
		}
		var accounts []account
		for _, group := range overview.Groups {
			if group.Provider != provider {
				continue
			}
			for _, a := range group.Credentials {
				if a.Kind != coreauth.AuthKindAPIKey && a.Plan != "api-key" {
					accounts = append(accounts, a)
				}
			}
		}
		if len(accounts) != 0 {
			out.Panels = append(out.Panels, providerPanel(provider, accounts, samples, overview.At, ordered))
		}
	}
	return out
}

func (a account) state() string {
	switch {
	case a.Disabled || a.Status == "disabled":
		return "Off"
	case a.Login != "":
		return "Login"
	case a.Unavailable:
		return "Wait"
	case a.Tier == "exhausted":
		return "Limit"
	default:
		return ""
	}
}

func label(plan string, index int) string {
	// Plans can contain arbitrary metadata. Send only recognized plan names.
	switch plan {
	case "max", "pro", "plus", "free", "team", "go", "ultra":
		plan = strings.ToUpper(plan[:1]) + plan[1:]
	default:
		plan = "Acct"
	}
	return fmt.Sprintf("%s %02d", plan, index)
}

func providerPanel(provider string, accounts []account, samples map[string][]dashboard.HistorySample, now time.Time, ordered bool) panel {
	p := panel{Name: strings.ToUpper(provider[:1]) + provider[1:], Total: len(accounts)}
	// Labels follow the local roster, independent of changes in routing order.
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].ID < accounts[j].ID })
	names := make(map[string]string)
	for i, a := range accounts {
		names[a.ID] = label(a.Plan, i+1)
	}
	sort.SliceStable(accounts, func(i, j int) bool {
		if x, y := accounts[i].state() == "", accounts[j].state() == ""; x != y {
			return x
		}
		return accounts[i].Order < accounts[j].Order
	})

	var trend burndown
	for _, a := range accounts {
		r := row{Label: names[a.ID], Short: -1, Week: -1, State: a.state()}
		if r.State == "" {
			p.Ready++
			if ordered {
				r.Rank = p.Ready
			}
		}
		var week coreauth.QuotaWindow
		for _, w := range a.Windows {
			if w.Limit != "" || strings.Contains(w.Key, "_") {
				continue
			}
			switch w.WindowMinutes {
			case 300:
				r.Short = int(math.Round(remaining(w.UsedFraction, w.ResetAt, now)))
			case 7 * 1440:
				week = w
			}
		}
		if week.Key != "" {
			r.Week = int(math.Round(remaining(week.UsedFraction, week.ResetAt, now)))
			r.Reset = countdown(week.ResetAt.Sub(now))
		}
		if r.State != "Off" && r.State != "Login" {
			trend.add(samples[a.ID], week, a.Observed, now)
		}
		if len(p.Rows) < 12 {
			p.Rows = append(p.Rows, r)
		}
	}
	p.Left, p.Known, p.Path = trend.chart()
	return p
}

func remaining(used float64, reset, at time.Time) float64 {
	if used < 0 || (!reset.IsZero() && !reset.After(at)) {
		return -1
	}
	return 100 * max(0, 1-used)
}

func countdown(d time.Duration) string {
	switch {
	case d <= 0:
		return ""
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(1, int(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%dd %dh", int(d.Hours())/24, int(d.Hours())%24)
	}
}

// Three-hour samples span the last seven days, including both endpoints.
const intervals = 7 * 8

type burndown [intervals + 1]struct {
	sum   float64
	count int
}

func (b *burndown) add(samples []dashboard.HistorySample, week coreauth.QuotaWindow, observed, now time.Time) {
	var last dashboard.HistoryWindow
	for i := range b {
		at := now.Add(time.Duration(i-intervals) * 3 * time.Hour)
		for len(samples) > 0 && samples[0].At <= at.Unix() {
			for _, w := range samples[0].Windows {
				if w.Key == week.Key || (week.Key == "" && (w.Key == "7d" || w.Key == "primary" || w.Key == "secondary")) {
					last = w
				}
			}
			samples = samples[1:]
		}
		// Use the overview for the current point, even when the recorder lags.
		// An older history sample cannot establish a missing live reading.
		left := -1.0
		if week.Key != "" && (i == intervals || (!observed.IsZero() && !observed.After(at))) {
			left = remaining(week.UsedFraction, week.ResetAt, at)
		} else if i < intervals && last.Key != "" && (last.ResetAt == 0 || last.ResetAt > at.Unix()) {
			left = remaining(last.Used, time.Time{}, at)
		}
		if left >= 0 {
			b[i].sum += left
			b[i].count++
		}
	}
}

func (b *burndown) chart() (left, known int, path string) {
	var line strings.Builder
	command := "M"
	left = -1
	for i, point := range b {
		if point.count == 0 {
			command = "M"
			continue
		}
		avg := int(math.Round(point.sum / float64(point.count)))
		fmt.Fprintf(&line, "%s%d %d", command, i*6, 100-avg)
		command = "L"
		if i == intervals {
			left, known = avg, point.count
		}
	}
	return left, known, line.String()
}
