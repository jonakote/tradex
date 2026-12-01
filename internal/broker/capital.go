// Package broker is the ONLY place in tradex allowed to place or close a
// real position on Capital.com. internal/feed is deliberately read-only
// (enforced by internal/feed/capital_test.go) — this package exists
// precisely so that boundary never has to move.
//
// Hard safety gate: NewClient refuses to construct a client at all unless
// the configured base URL contains "demo". There is currently no supported
// way to point this package at a live-money endpoint; that is intentional,
// not an oversight, until a live rollout is a deliberate, separate decision.
package broker

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"tradex/internal/capital/sessionlimit"
)

// Config carries the same credentials as feed.CapitalConfig, duplicated
// here rather than imported so this package never depends on (and can
// never be confused with) the read-only feed source.
type Config struct {
	APIKey     string
	Identifier string
	Password   string
	BaseURL    string
}

// Client is an authorized, order-capable Capital.com REST client.
type Client struct {
	cfg  Config
	http *http.Client

	mu       sync.Mutex
	cst      string
	security string
	authAt   time.Time
}

// NewClient refuses to run against anything that doesn't look like a demo
// endpoint. This is the single safety control that matters most: every
// other check in this package can have a bug, but if this one holds, a bug
// elsewhere costs demo dollars, not real ones.
//
// Hardened 2026-11-24 (security/bug audit): the original check was a bare
// substring test (strings.Contains(..., "demo")), which a malformed or
// spoofed base_url could pass without actually being Capital.com's real
// demo host -- e.g. "https://api.demo-lookalike.example.com" contains
// "demo" but isn't the real endpoint. Now parses the URL and requires the
// HOSTNAME itself (not path/query, which an attacker-controlled suffix
// could still contain "demo" in) to start with "demo-", matching
// Capital.com's actual naming convention (demo-api-capital.backend-
// capital.com vs the real api-capital.backend-capital.com with no
// "demo-" prefix at all).
func NewClient(cfg Config) (*Client, error) {
	if cfg.APIKey == "" || cfg.Identifier == "" || cfg.Password == "" || cfg.BaseURL == "" {
		return nil, fmt.Errorf("broker: api_key, identifier, password and base_url are all required")
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Hostname() == "" {
		return nil, fmt.Errorf("broker: refusing to start — base_url %q does not parse as a URL", cfg.BaseURL)
	}
	if !strings.HasPrefix(strings.ToLower(u.Hostname()), "demo-") {
		return nil, fmt.Errorf("broker: refusing to start — base_url %q's hostname does not start with \"demo-\"; "+
			"this package will not place real-money orders without a deliberate code change, not a config flag", cfg.BaseURL)
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: 15 * time.Second}}, nil
}

func (c *Client) login() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cst != "" && time.Since(c.authAt) < 8*time.Minute {
		return nil
	}
	// Retry with jittered backoff on 429 only. Root cause (found
	// 2026-11-30): this project runs 14 concurrent `tradex execute`
	// processes, each with its own in-memory session cache and its own
	// 8-minute re-login timer; Capital.com rate-limits the /session
	// endpoint, and 14 independent processes occasionally collide on it
	// within the same minute. Before this fix, a single collision
	// surfaced as a flat login failure with no recovery, which was
	// silently dropping the hourly hard-daily-loss-cap check
	// (AccountSummary) on whichever process lost the race -- observed
	// ~250 times across 42 distinct minutes in the execute logs. A
	// short retry loop is cheap and self-heals the vast majority of
	// Short 429 retries plus a shared cross-process rate limiter
	// serialize login requests from both the broker and feed clients;
	// all execute processes use the same API key, so per-client mutexes
	// alone do not prevent synchronized re-login collisions.
	var lastErr error
	limiter, err := sessionlimit.ForAPIKey(c.cfg.APIKey, c.cfg.BaseURL)
	if err != nil {
		return fmt.Errorf("broker: login rate limiter: %w", err)
	}
	for attempt := 0; attempt < 4; attempt++ {
		if err := limiter.Wait(); err != nil {
			return fmt.Errorf("broker: login rate limiter: %w", err)
		}
		if attempt > 0 {
			backoff := time.Duration(500*(1<<attempt)) * time.Millisecond
			jitter := time.Duration(rand.Int63n(int64(backoff) / 2))
			time.Sleep(backoff + jitter)
		}
		body, _ := json.Marshal(map[string]string{"identifier": c.cfg.Identifier, "password": c.cfg.Password})
		req, _ := http.NewRequest("POST", c.cfg.BaseURL+"/api/v1/session", bytes.NewReader(body))
		req.Header.Set("X-CAP-API-KEY", c.cfg.APIKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("broker: login: %w", err)
			continue
		}
		if resp.StatusCode == 429 {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			lastErr = fmt.Errorf("broker: login: status 429: %s", string(b))
			if delay := sessionlimit.RetryAfter(resp.Header.Get("Retry-After"), time.Now()); delay > 0 {
				time.Sleep(delay)
			}
			continue
		}
		if resp.StatusCode != 200 {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return fmt.Errorf("broker: login: status %d: %s", resp.StatusCode, string(b))
		}
		c.cst = resp.Header.Get("CST")
		c.security = resp.Header.Get("X-SECURITY-TOKEN")
		resp.Body.Close()
		c.authAt = time.Now()
		if c.cst == "" || c.security == "" {
			return fmt.Errorf("broker: login: missing session headers")
		}
		return nil
	}
	return lastErr
}

// do executes one authenticated request. On a 401/403 it clears the
// cached session and retries ONCE with a fresh login before giving up
// -- added 2026-11-28. Each of the 10 concurrent `tradex execute`
// processes caches its own CST/X-SECURITY-TOKEN in memory and only
// re-logs-in on its own 8-minute timer (see login()); it has no way to
// know if another process's login just evicted ITS session (Capital.com
// may invalidate a prior session on a fresh login to the same account).
// Before this fix, that would surface as a flat request failure with no
// recovery until this process's own timer happened to expire. Checked
// the logs across all 10 processes first: no 401/403 has actually
// occurred yet in ~2 weeks of live running, so this is a dormant
// structural risk, not something observed causing failures -- but it's
// a one-line-cheap self-heal, so fixing it now rather than waiting for
// the first real incident.
func (c *Client) do(method, path string, body any, out any) error {
	err := c.doOnce(method, path, body, out)
	if err != nil && isAuthError(err) {
		c.mu.Lock()
		c.cst, c.security = "", "" // force a real re-login, not just the 8-minute cache check
		c.mu.Unlock()
		err = c.doOnce(method, path, body, out)
	}
	return err
}

func isAuthError(err error) bool {
	s := err.Error()
	return strings.Contains(s, "status 401") || strings.Contains(s, "status 403")
}

func (c *Client) doOnce(method, path string, body any, out any) error {
	if err := c.login(); err != nil {
		return err
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.cfg.BaseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("CST", c.cst)
	req.Header.Set("X-SECURITY-TOKEN", c.security)
	req.Header.Set("X-CAP-API-KEY", c.cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("broker: %s %s: status %d: %s", method, path, resp.StatusCode, string(data))
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// Account is the current trading account's balance snapshot.
type Account struct {
	Balance    float64
	Available  float64
	ProfitLoss float64
}

// AccountSummary returns the active account's balance info.
func (c *Client) AccountSummary() (Account, error) {
	var full struct {
		Accounts []struct {
			Preferred bool `json:"preferred"`
			Balance   struct {
				Balance    float64 `json:"balance"`
				Available  float64 `json:"available"`
				ProfitLoss float64 `json:"profitLoss"`
			} `json:"balance"`
		} `json:"accounts"`
	}
	if err := c.do("GET", "/api/v1/accounts", nil, &full); err != nil {
		return Account{}, err
	}
	for _, a := range full.Accounts {
		if a.Preferred {
			return Account{Balance: a.Balance.Balance, Available: a.Balance.Available, ProfitLoss: a.Balance.ProfitLoss}, nil
		}
	}
	if len(full.Accounts) > 0 {
		a := full.Accounts[0]
		return Account{Balance: a.Balance.Balance, Available: a.Balance.Available, ProfitLoss: a.Balance.ProfitLoss}, nil
	}
	return Account{}, fmt.Errorf("broker: no accounts returned")
}

// Position is one open position as Capital.com reports it.
type Position struct {
	DealID    string
	Epic      string
	Direction string
	Size      float64
	Level     float64 // entry price
	StopLevel float64
}

// OpenPositions lists every currently open position on the account.
func (c *Client) OpenPositions() ([]Position, error) {
	var out struct {
		Positions []struct {
			Position struct {
				DealID    string  `json:"dealId"`
				Direction string  `json:"direction"`
				Size      float64 `json:"size"`
				Level     float64 `json:"level"`
				StopLevel float64 `json:"stopLevel"`
			} `json:"position"`
			Market struct {
				Epic string `json:"epic"`
			} `json:"market"`
		} `json:"positions"`
	}
	if err := c.do("GET", "/api/v1/positions", nil, &out); err != nil {
		return nil, err
	}
	var positions []Position
	for _, p := range out.Positions {
		positions = append(positions, Position{
			DealID: p.Position.DealID, Epic: p.Market.Epic, Direction: p.Position.Direction,
			Size: p.Position.Size, Level: p.Position.Level, StopLevel: p.Position.StopLevel,
		})
	}
	return positions, nil
}

// ClosedFillLevel looks up the real fill price Capital.com recorded when
// a position with this epic closed via its own broker-side stop or
// take-profit (source "SL"/"TP" in the activity feed), rather than
// through our own ClosePosition call. Used only by execute.go's reverse
// reconciliation path (a locally-tracked position the broker no longer
// has open) so the recorded pnl reflects the REAL fill, not an
// approximation from the next available candle close -- found
// 2026-11-17 on US30's first live stop-out: the candle-close
// approximation happened to land on the opposite side of entry from the
// real fill, turning a real ~$19.66 loss into a recorded ~$0.82 gain.
// Returns ok=false if no matching activity is found in the lookback
// window, so the caller can fall back to the old approximation.
//
// IMPORTANT: Capital.com's /history/activity endpoint rejects any
// from/to span over roughly a day with errorCode "error.invalid.
// daterange" (silently -- c.do returns no transport error, the body
// just carries zero activities). Querying from the position's actual
// OpenedAt therefore ALWAYS failed for anything held more than ~24h,
// silently falling through to the same wrong candle approximation this
// function exists to avoid. Found 2026-11-18 on JPM (held ~27h): real
// stop fill was 323.29 (a real ~$11.30 loss), recorded as a +$1.32
// gain. Fixed by always querying a fixed, safe 20h lookback ending now
// instead of since->now -- reconciliation runs on every scan, so the
// close we're looking for happened within the last scan interval
// anyway, never days ago.
func (c *Client) ClosedFillLevel(epic string, since time.Time) (level float64, ok bool, err error) {
	lookback := time.Now().UTC().Add(-20 * time.Hour)
	if since.After(lookback) {
		lookback = since.UTC()
	}
	from := lookback.Format("2006-01-02T15:04:05")
	to := time.Now().UTC().Format("2006-01-02T15:04:05")
	var out struct {
		Activities []struct {
			Date    string `json:"date"`
			Epic    string `json:"epic"`
			Source  string `json:"source"`
			Type    string `json:"type"`
			Status  string `json:"status"`
			Details struct {
				Level float64 `json:"level"`
			} `json:"details"`
		} `json:"activities"`
	}
	path := fmt.Sprintf("/api/v1/history/activity?from=%s&to=%s&detailed=true", from, to)
	if err := c.do("GET", path, nil, &out); err != nil {
		return 0, false, err
	}
	// Walk newest-first; the first WORKING_ORDER EXECUTED with source
	// SL/TP for this epic is the real stop/take-profit fill.
	for i := len(out.Activities) - 1; i >= 0; i-- {
		a := out.Activities[i]
		if a.Epic == epic && a.Type == "WORKING_ORDER" && a.Status == "EXECUTED" &&
			(a.Source == "SL" || a.Source == "TP") && a.Details.Level > 0 {
			return a.Details.Level, true, nil
		}
	}
	return 0, false, nil
}

// PlaceOrder opens a market position with a mandatory protective stop.
// direction is "BUY" or "SELL". stopLevel is an absolute price, required —
// this package will not place a position with no broker-side stop.
//
// IMPORTANT: Capital.com's confirms endpoint has been observed to return a
// dealId that does NOT match the actual open position's dealId (a
// workingOrderId vs. position dealId mismatch) — closing by the confirm's
// ID silently fails to find the position. So after confirming ACCEPTED,
// this looks the real position up by epic/direction/size/level match and
// returns THAT dealId, never the confirm's raw field.
func (c *Client) PlaceOrder(epic, direction string, size, stopLevel float64) (dealID string, fillPrice float64, err error) {
	if stopLevel <= 0 {
		return "", 0, fmt.Errorf("broker: refusing to place %s %s: no protective stop given", direction, epic)
	}
	body := map[string]any{
		"epic":           epic,
		"direction":      direction,
		"size":           size,
		"guaranteedStop": false,
		"stopLevel":      stopLevel,
	}
	var placeResp struct {
		DealReference string `json:"dealReference"`
	}
	if err := c.do("POST", "/api/v1/positions", body, &placeResp); err != nil {
		return "", 0, err
	}
	var confirm struct {
		DealStatus string  `json:"dealStatus"`
		Reason     string  `json:"reason"`
		Level      float64 `json:"level"`
	}
	for i := 0; i < 3; i++ {
		time.Sleep(time.Duration(i) * 500 * time.Millisecond)
		if err := c.do("GET", "/api/v1/confirms/"+placeResp.DealReference, nil, &confirm); err == nil && confirm.DealStatus != "" {
			break
		}
	}
	// Only hard-fail on an EXPLICIT rejection (a real, non-empty
	// DealStatus that isn't ACCEPTED). If all 3 confirm polls
	// errored/timed out (DealStatus still ""), that's NOT evidence the
	// order was rejected -- the POST to /api/v1/positions already
	// succeeded, so the order may well have filled; only the (separate,
	// flaky) confirmation GET failed. Found 2026-11-28 self-auditing
	// this method: the original code returned a hard "order rejected"
	// here on an unconfirmed status, which skips the OpenPositions
	// matching fallback below entirely -- a real, unmanaged position
	// could then sit on the broker (with its stop, since that was sent
	// in the POST) completely untracked by trades.Trades, with no exit
	// management or margin accounting from that point on.
	if confirm.DealStatus != "" && confirm.DealStatus != "ACCEPTED" {
		return "", 0, fmt.Errorf("broker: order rejected: %s (%s)", confirm.DealStatus, confirm.Reason)
	}
	// Resolve the real position dealId by matching, not by trusting the
	// confirm's own dealId field. Size compared with a tolerance, not
	// exact equality -- a fractional size (shares especially: 1.2, 0.1,
	// etc.) can round-trip through the API's JSON encoding with a
	// different float64 bit pattern than what we sent, so `==` can
	// miss a real, correctly-opened position. Found 2026-11-17 on the
	// very first share order (AAPL, size 1.2): the confirm showed the
	// position really opened, but the exact-equality lookup never
	// found it, and the order was incorrectly reported as failed.
	const sizeTolerance = 1e-6
	for i := 0; i < 3; i++ {
		positions, err := c.OpenPositions()
		if err == nil {
			for _, p := range positions {
				if p.Epic == epic && p.Direction == direction && math.Abs(p.Size-size) < sizeTolerance {
					return p.DealID, p.Level, nil
				}
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	return "", 0, fmt.Errorf("broker: order ACCEPTED (ref %s) but the resulting position could not be found in OpenPositions — refusing to report success without a real dealId", placeResp.DealReference)
}

// UpdateStopLevel amends an already-open position's protective stop to a
// new price, via Capital.com's PUT /api/v1/positions/{dealId}.
//
// Added 2026-11-27: PlaceOrder's stopLevel is necessarily computed BEFORE
// the fill is known (the broker only returns the real fill price AFTER
// the order is already placed and confirmed) -- so for a signal that's
// stale by the time of execution (daily-bar strategies detect off
// yesterday's close, then execute whenever the next scan happens), the
// stop ends up a fixed DISTANCE from the STALE pre-fill estimate, not
// from the REAL fill price. Found by reconciling a PLATINUM stop-out
// (-$10.67, 462bps realized loss) against its own designed stop width
// (StopMultiplier×AvgLossBps = 343bps) -- the 119bps gap traced exactly
// to ~1.1% of adverse fill slippage between signal and execution. Not
// random noise: every recent broker-side stop-out checked showed the
// same signal-vs-fill mismatch. This method lets execute.go correct the
// stop to the real fill price immediately after PlaceOrder returns,
// instead of leaving a silently-mispriced stop in place for the life of
// the trade.
func (c *Client) UpdateStopLevel(dealID string, stopLevel float64) error {
	if stopLevel <= 0 {
		return fmt.Errorf("broker: refusing to amend %s: non-positive stop level %v", dealID, stopLevel)
	}
	body := map[string]any{
		"stopLevel":      stopLevel,
		"guaranteedStop": false,
	}
	var placeResp struct {
		DealReference string `json:"dealReference"`
	}
	if err := c.do("PUT", "/api/v1/positions/"+dealID, body, &placeResp); err != nil {
		return err
	}
	var confirm struct {
		DealStatus string `json:"dealStatus"`
		Reason     string `json:"reason"`
	}
	for i := 0; i < 3; i++ {
		time.Sleep(time.Duration(i) * 500 * time.Millisecond)
		if err := c.do("GET", "/api/v1/confirms/"+placeResp.DealReference, nil, &confirm); err == nil && confirm.DealStatus != "" {
			break
		}
	}
	// Never treat an UNCONFIRMED amend as success. If all 3 confirm
	// polls failed or timed out (DealStatus still ""), that is NOT the
	// same as a confirmed ACCEPTED -- the amend may have been silently
	// rejected broker-side (e.g. "stop too close to market"), leaving
	// the OLD stop still in force. The original code treated empty
	// DealStatus as a pass (`confirm.DealStatus != "" && ... != "ACCEPTED"`
	// is false when DealStatus is ""), which is a false SUCCESS -- found
	// 2026-11-28 self-auditing this method the day after writing it.
	// execute.go's caller relies on this error to decide whether to
	// keep reporting the ORIGINAL stopLevel as authoritative; silently
	// returning nil here means it would report a stop that may not
	// actually be the one in force on the broker.
	if confirm.DealStatus != "ACCEPTED" {
		return fmt.Errorf("broker: stop amend unconfirmed (status %q): %s", confirm.DealStatus, confirm.Reason)
	}
	return nil
}

// ClosePosition closes an open position fully by its deal ID, then
// confirms the close actually completed via GET /api/v1/confirms/
// {dealReference} -- same pattern as PlaceOrder and UpdateStopLevel.
//
// Added 2026-11-28: the original version only checked the DELETE's HTTP
// status (<300) and returned nil -- per Capital.com's own API docs, a
// 200 on DELETE /positions/{dealId} only means the close REQUEST was
// accepted for async processing, carrying a dealReference that must
// still be confirmed; it does not mean the position actually closed
// (same "POST success != fill" gap PlaceOrder already guards against).
// This matters most on the hard-daily-loss-cap flatten path
// (ShouldFlattenEverything in execute.go): if a close silently failed
// broker-side, the old code would still delete it from the local
// trades journal and report "flattened", leaving a real, unmanaged,
// losing position open on the broker at exactly the moment the system
// most needed it closed.
func (c *Client) ClosePosition(dealID string) error {
	req, err := http.NewRequest("DELETE", c.cfg.BaseURL+"/api/v1/positions/"+dealID, nil)
	if err != nil {
		return err
	}
	if loginErr := c.login(); loginErr != nil {
		return loginErr
	}
	req.Header.Set("CST", c.cst)
	req.Header.Set("X-SECURITY-TOKEN", c.security)
	req.Header.Set("X-CAP-API-KEY", c.cfg.APIKey)
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		data, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("broker: close %s: status %d: %s", dealID, resp.StatusCode, string(data))
	}
	var placeResp struct {
		DealReference string `json:"dealReference"`
	}
	data, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(data, &placeResp); err != nil || placeResp.DealReference == "" {
		return fmt.Errorf("broker: close %s: accepted (status %d) but no dealReference in response, can't confirm: %s", dealID, resp.StatusCode, string(data))
	}
	var confirm struct {
		DealStatus string `json:"dealStatus"`
		Reason     string `json:"reason"`
	}
	for i := 0; i < 3; i++ {
		time.Sleep(time.Duration(i) * 500 * time.Millisecond)
		if err := c.do("GET", "/api/v1/confirms/"+placeResp.DealReference, nil, &confirm); err == nil && confirm.DealStatus != "" {
			break
		}
	}
	if confirm.DealStatus != "ACCEPTED" {
		return fmt.Errorf("broker: close %s unconfirmed (status %q): %s", dealID, confirm.DealStatus, confirm.Reason)
	}
	return nil
}
