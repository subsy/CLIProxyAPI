# Subscription usage on TRMNL

One private plugin works on the Original and X in full-screen mode. A local command reads this fork's routing dashboard and sends a summary to TRMNL. The proxy needs no public endpoint or configuration change if the management dashboard already works locally.

![Original with synthetic quota readings](original.png)

[TRMNL X preview with the same sample readings](x.png)

## Connect both displays

1. Use a TRMNL account with [Developer Edition](https://docs.trmnl.com/go/private-plugins/webhooks#authorization) enabled on at least one device. Open [Private Plugin](https://trmnl.com/plugin_settings?keyname=private_plugin), set **Name** to **Subscription usage** and **Strategy** to **Webhook**, then save.
2. Open **Edit Markup** and paste [full.liquid](full.liquid) into **Full**. Save it. The waiting message stays until the first update.
3. On the proxy host, build the command from the repository root with Go 1.26.10 or newer. In Bash, read the management key used by the routing dashboard and the plugin's **Webhook URL** into the environment without saving either value in shell history.

   ```bash
   go build -o ./bin/trmnl ./cmd/trmnl
   read -rsp 'Management key: ' CLIPROXY_MANAGEMENT_KEY && echo
   read -rsp 'TRMNL Webhook URL: ' TRMNL_WEBHOOK_URL && echo
   export CLIPROXY_MANAGEMENT_KEY TRMNL_WEBHOOK_URL
   ./bin/trmnl
   ```

4. Check the printed JSON. The default run only reads the proxy. Run `./bin/trmnl -push` to publish one update. Under **Playlists**, include the full-screen plugin on both devices. TRMNL renders updates on its own schedule.
5. Schedule the same command on the proxy host every 15 minutes. For example, use this cron entry with a private, mode 600 shell file outside the repository that exports the two variables. Replace the binary path with the location from step 3.

   ```cron
   */15 * * * * . "$HOME/.config/cliproxy/trmnl.env" && /absolute/path/to/bin/trmnl -push
   ```

Both devices can share one feed. For separate views, create two plugin instances and run once per webhook with `-provider claude` or `-provider codex`. The default proxy is `http://127.0.0.1:8317`. Use `-proxy` for a different base URL. Non-loopback addresses require HTTPS.

## Read the screen

- **Account** uses a recognized plan or “Acct” and a number assigned by sorting the provider's credential IDs locally. Numbers stay put as routing changes, but adding or removing accounts can renumber them. API keys are excluded.
- **#** follows the dashboard's order across plans for reset-soonest and fill-first. The rotation symbol means round-robin or weighted round-robin. Session affinity and model restrictions can change which account serves a request.
- **5h left** and **Week left** show the remaining percentages for the account's main windows. **Reset** counts down to the weekly reset. A dash means the reading is missing or expired. **Wait**, **Limit**, **Login** and **Off** flag cooldown, quota pressure, a required sign-in and disabled accounts.
- **Burndown** shows average weekly quota remaining over the past seven days at three-hour intervals. Each account with a reading has equal weight regardless of plan size. Disabled accounts and those requiring sign-in are excluded. When coverage is partial, the chart shows how many accounts have readings. The Original lists seven rows per provider and the X lists twelve. The graph and totals include accounts beyond those rows.
- **Time** is the UTC snapshot time. Quota comes from upstream responses and can be older. The graph fills in as the proxy records changes. A reset can raise the line. Missing readings leave gaps when no account has a valid reading.

## Data and delivery

The command reads `/v8/management/routing/overview` and `/v8/management/routing/quota-history`. The webhook receives only the displayed summaries, chart coordinates and up to twelve rows per provider. Emails, credential IDs, proxy keys and raw history stay local. Treat the webhook URL as a secret.

TRMNL's [standard limits](https://docs.trmnl.com/go/private-plugins/webhooks#rate-limits) are 12 sends per hour and 5 KB per update. The command checks the size before sending. A failed read or delivery exits nonzero. The previous screen can remain visible, so check the timestamp if an update seems overdue.
