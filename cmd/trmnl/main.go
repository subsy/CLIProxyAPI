// Command trmnl publishes one routing dashboard snapshot to a private TRMNL plugin.
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
	log "github.com/sirupsen/logrus"
)

func main() {
	push := flag.Bool("push", false, "send to TRMNL instead of printing the webhook body")
	base := flag.String("proxy", "http://127.0.0.1:8317", "CLIProxyAPI base URL")
	provider := flag.String("provider", "", "limit the display to claude or codex")
	flag.Parse()

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	body, err := snapshot(client, *base, os.Getenv("CLIPROXY_MANAGEMENT_KEY"), *provider)
	if err == nil {
		if *push {
			err = publish(client, os.Getenv("TRMNL_WEBHOOK_URL"), body)
		} else {
			_, err = fmt.Println(string(body))
		}
	}
	if err != nil {
		log.Error(err)
		os.Exit(1)
	}
}

func snapshot(client *http.Client, base, key, provider string) ([]byte, error) {
	if provider != "" && provider != "claude" && provider != "codex" {
		return nil, errors.New("expected -provider claude or codex")
	}
	if key == "" {
		return nil, errors.New("set CLIPROXY_MANAGEMENT_KEY")
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("invalid proxy URL")
	}
	local := u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(local && u.Scheme == "http") {
		return nil, errors.New("use HTTPS for a remote proxy")
	}

	read := func(endpoint string, target any) error {
		req, errRequest := http.NewRequest(http.MethodGet, u.JoinPath("v8/management/routing", endpoint).String(), nil)
		if errRequest != nil {
			return fmt.Errorf("invalid request for %s", endpoint)
		}
		req.Header.Set("Authorization", "Bearer "+key)
		return exchange(client, req, endpoint, target)
	}
	var overview routingOverview
	var history quotaHistory
	if errRead := read("overview", &overview); errRead != nil {
		return nil, errRead
	}
	if errRead := read("quota-history", &history); errRead != nil {
		return nil, errRead
	}
	if overview.At.IsZero() || overview.Groups == nil || history.Credentials == nil {
		return nil, errors.New("incomplete routing dashboard data")
	}
	return webhookBody(screen(overview, history, provider))
}

func webhookBody(data display) ([]byte, error) {
	doc := ojson.NewDocString("{}")
	if errSet := doc.Set("merge_variables", data); errSet != nil {
		return nil, fmt.Errorf("encode display: %w", errSet)
	}
	body := doc.Bytes()
	if len(body) > 5000 {
		return nil, errors.New("snapshot exceeds the 5 KB webhook limit")
	}
	return body, nil
}

func publish(client *http.Client, webhook string, body []byte) error {
	const prefix = "https://trmnl.com/api/custom_plugins/"
	id := strings.TrimPrefix(webhook, prefix)
	if id == "" || id == webhook || strings.ContainsAny(id, "/?#") {
		return errors.New("set TRMNL_WEBHOOK_URL to the private plugin's webhook URL")
	}
	req, err := http.NewRequest(http.MethodPost, webhook, bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid TRMNL webhook URL")
	}
	req.Header.Set("Content-Type", "application/json")
	return exchange(client, req, "TRMNL", nil)
}

func exchange(client *http.Client, req *http.Request, name string, target any) error {
	res, err := client.Do(req)
	if err != nil {
		// Transport errors can include the entire private webhook URL.
		return fmt.Errorf("%s request failed", name)
	}
	defer func() {
		if errClose := res.Body.Close(); errClose != nil {
			log.Warnf("could not close %s response", name)
		}
	}()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s returned HTTP %d", name, res.StatusCode)
	}
	if target != nil {
		if errDecode := json.NewDecoder(res.Body).Decode(target); errDecode != nil {
			return fmt.Errorf("invalid %s response", name)
		}
	}
	return nil
}
