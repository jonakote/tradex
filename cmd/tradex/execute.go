// execute.go: `tradex execute <config.json>` — turns a MEASURED IBS signal
// into a real (demo-account) Capital.com order, with every entry gated by
// internal/execution.RiskManager and every order carrying a mandatory
// broker-side protective stop.
//
// Hard boundaries, on purpose:
//   - internal/feed stays read-only; this file never touches it for
//     orders, only for candles/quotes (same as watch.go).
//   - internal/broker refuses to construct against anything but a demo
//     URL — see internal/broker/capital.go.
//   - only symbols present in execution.MeasuredIBSStats are ever traded;
//     an instrument with no measured size entry gets no order, full stop.
//   - every entry is still delivered through the exact same notify.Multi
//     sinks watch.go uses, so Telegram/journal visibility doesn't change.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"tradex/internal/broker"
	"tradex/internal/domain"
	"tradex/internal/execution"
	"tradex/internal/features"
	"tradex/internal/feed"
	"tradex/internal/instrument"
	"tradex/internal/notify"
	"tradex/internal/strategy/scan"
)

// marginFactorPct is the broker's margin requirement as a percent of
// notional, verified live via GET /api/v1/markets/{epic} on 2026-11-11 for
// exactly the instruments this command is allowed to trade. An instrument
// missing here cannot be sized and will be skipped, not guessed.
var marginFactorPct = map[string]float64{
	"US100":    5,
	"US500":    5,
	"PLATINUM": 10,
	"EURUSD":   3.333333,
	"NATGAS":   10,
	"XAUUSD":   5,
	"GBPUSD":   3.333333,
	"BTCUSD":   50,
	"SOLUSD":   50,
	"DOGEUSD":  50,
	"XRPUSD":   50,
	"J225":     5,
	"WTI":      10,
	"BRENT":    10,
	"COPPER":   10,
	"US30":     5,
	"USDCAD":   3.333333,
	"AUDJPY":   5,
	"EURJPY":   3.333333,
	"EURGBP":   3.333333,
	"GBPJPY":   3.333333,
	"AUDUSD":   5,
	"AUDCAD":   5,
	// USDJPY: marginFactor 3.333333% verified live via GET
	// /api/v1/markets/USDJPY on 2026-11-26 (added for the new MONDAYGAP
	// strategy -- see execution.MeasuredMondayGapStats).
	"USDJPY": 3.333333,
	// US shares: marginFactor 20% verified live via GET
	// /api/v1/markets for all 14 on 2026-11-17 (identical across all).
	"AAPL": 20, "MSFT": 20, "TSLA": 20, "NVDA": 20, "AMZN": 20, "META": 20,
	"GOOGL": 20, "JPM": 20, "JNJ": 20, "XOM": 20, "WMT": 20, "V": 20, "KO": 20,
	// CHFJPY/EURCAD/USDCHF/GBPCAD: marginFactor 3.333333%; GBPAUD/EURNZD: 5%.
	// Verified live via GET /api/v1/markets/{epic} on 2026-11-28, added for
	// the new STOCHASTICOVERNIGHT strategy.
	"CHFJPY": 3.333333, "EURCAD": 3.333333, "USDCHF": 3.333333, "GBPCAD": 3.333333,
	"GBPAUD": 5, "EURNZD": 5,
	// CADJPY/AUDNZD: added for STOCHASTICNY. Verified live 2026-11-29.
	"CADJPY": 3.333333, "AUDNZD": 5,
}

type openTrade struct {
	Symbol               string    `json:"symbol"`
	Strategy             string    `json:"strategy"`
	DealID               string    `json:"deal_id"`
	Side                 string    `json:"side"` // "buy"/"sell"
	EntryPrice           float64   `json:"entry_price"`
	Size                 float64   `json:"size"`
	MarginPct            float64   `json:"margin_pct"`
	HoldExitRule         string    `json:"hold_exit_rule"`
	HoldExitThresholdBps int64     `json:"hold_exit_threshold_bps"`
	MaxHoldBars          int       `json:"max_hold_bars"`
	BarsHeld             int       `json:"bars_held"`
	LastBarSeen          time.Time `json:"last_bar_seen"`
	OpenedAt             time.Time `json:"opened_at"`
}

type openTradesFile struct {
	Trades map[string]openTrade `json:"trades"` // keyed by symbol
	// LastEntryDay records, per symbol, the close time (RFC3339, UTC) of
	// the last-closed bar that was used to generate the most recent NEW
	// entry for it -- independent of whether that position is still
	// open. Daily-bar strategies (IBS/RSI2/etc.) compute their signal
	// from a single closed bar that does not change again until the next
	// bar's close, so the signal stays valid until a genuinely new bar
	// closes; without this guard, a position that closes mid-cycle (its
	// own strategy exit, a broker-side stop, a hard-daily-loss flatten,
	// or simply this process being restarted) looks "not open" to the
	// next scan and re-enters on the SAME still-valid signal, repeatedly,
	// bleeding spread/slippage every cycle. Found 2026-12-14 from a real
	// incident: KO opened and closed ~20 times on 2026-12-01 alone (net
	// -$35.91), and NATGAS similarly, both traced to process restarts
	// landing right after an exit with no memory that the symbol had
	// already traded that bar cycle. This field closes that bug class
	// regardless of what triggers the restart/re-check, by making
	// "already traded this bar cycle" durable across restarts, not just
	// "currently open".
	//
	// Originally this stored a bare UTC calendar-day string
	// ("2006-01-02") instead of a bar close time. That undercounted: an
	// entry placed late in a trading day (e.g. 23:15 UTC) recorded that
	// calendar day, so a scan only 45 minutes later, once UTC midnight
	// had passed, saw a DIFFERENT calendar day and treated the daily
	// signal as expired, allowing an immediate re-entry right after the
	// position's own (separately buggy, see evaluateHoldExit)
	// premature exit. Keying on the actual last-closed-bar timestamp
	// instead ties re-entry to the same bar-boundary concept the exit
	// side already uses (LastBarSeen), not UTC midnight. Confirmed in
	// data/demo_executions.jsonl 2026-12-20/21 (USDCAD RSI2, US100 IBS
	// round-tripping within minutes of the Sunday reopen and UTC
	// midnight). ClickUp 1an339rm382.
	LastEntryDay map[string]string `json:"last_entry_day,omitempty"`
}

// entrySafetyBlockReason fails closed when the broker cannot confirm current
// positions or the hard daily-loss check, or when existing positions cannot
// be counted against the account's exposure cap.
func accountEquity(balance, floatingPnL float64) float64 {
	return balance + floatingPnL
}

func allowNewEntries(cfg WatchConfig) bool {
	return !cfg.PauseNewEntries
}

func entrySafetyBlockReason(positionsErr, hardCapErr error, hasOpenPositions, reconcileEquityKnown bool) string {
	if positionsErr != nil {
		return "broker_positions_unavailable"
	}
	if hardCapErr != nil {
		return "hard_daily_loss_check_unavailable"
	}
	if hasOpenPositions && !reconcileEquityKnown {
		return "open_position_margin_unknown"
	}
	return ""
}

func loadOpenTrades(path string) openTradesFile {
	data, err := os.ReadFile(path)
	if err != nil {
		return openTradesFile{Trades: map[string]openTrade{}}
	}
	var f openTradesFile
	if json.Unmarshal(data, &f) != nil || f.Trades == nil {
		return openTradesFile{Trades: map[string]openTrade{}}
	}
	return f
}

func saveOpenTrades(path string, f openTradesFile) error {
	if dir := filepath.Dir(path); dir != "." {
		os.MkdirAll(dir, 0o755)
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func runExecute(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprintln(stderr, "usage: tradex execute <config.json>")
		return 2
	}
	file, err := os.Open(args[0])
	if err != nil {
		fmt.Fprintf(stderr, "tradex execute: open config: %v\n", err)
		return 1
	}
	var cfg WatchConfig
	dec := json.NewDecoder(file)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		file.Close()
		fmt.Fprintf(stderr, "tradex execute: parse config: %v\n", err)
		return 1
	}
	file.Close()
	if cfg.Capital == nil {
		fmt.Fprintln(stderr, "tradex execute: a capital block is required")
		return 1
	}
	if cfg.Capital.APIKey == "" {
		cfg.Capital.APIKey = os.Getenv("CAPITAL_API_KEY")
	}
	if cfg.Capital.Identifier == "" {
		cfg.Capital.Identifier = os.Getenv("CAPITAL_IDENTIFIER")
	}
	if cfg.Capital.Password == "" {
		cfg.Capital.Password = os.Getenv("CAPITAL_PASSWORD")
	}
	if cfg.Capital.BaseURL == "" {
		cfg.Capital.BaseURL = os.Getenv("CAPITAL_BASE_URL")
	}

	bro, err := broker.NewClient(broker.Config{
		APIKey: cfg.Capital.APIKey, Identifier: cfg.Capital.Identifier,
		Password: cfg.Capital.Password, BaseURL: cfg.Capital.BaseURL,
	})
	if err != nil {
		fmt.Fprintf(stderr, "tradex execute: %v\n", err) // includes the demo-URL refusal message
		return 1
	}

	detectors, err := buildDetectors(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "tradex execute: %v\n", err)
		return 1
	}
	maxRequired := 0
	for _, d := range detectors {
		if d.RequiredBars() > maxRequired {
			maxRequired = d.RequiredBars()
		}
	}
	// fetchBars sets how much history each scan requests. It is at least
	// minFetchBars because some configs have no detector that needs bars:
	// MondayGap uses genericDetector (RequiredBars() == 0), so a lookback of
	// maxRequired*3 = 0 asked for an empty window. MondayGap then never saw
	// Friday's close (it has never traded live), and open positions were
	// never checked for a hold exit.
	fetchBars := fetchLookbackBars(maxRequired)
	source, err := feed.NewCapital(*cfg.Capital)
	if err != nil {
		fmt.Fprintf(stderr, "tradex execute: capital.com source: %v\n", err)
		return 1
	}
	timeframe := feed.IntervalDuration(source.Interval())
	// ownSymbols is this process's own symbol set -- see ownsSymbol's
	// doc comment for why trade MANAGEMENT (not reconciliation) must be
	// scoped to it.
	ownSymbols := map[string]bool{}
	for _, s := range source.Symbols() {
		ownSymbols[s] = true
	}
	pollInterval, err := parseDurationOr(cfg.PollInterval, timeframe)
	if err != nil {
		fmt.Fprintf(stderr, "tradex execute: poll_interval: %v\n", err)
		return 1
	}

	journalPath := cfg.Journal
	if journalPath == "" {
		journalPath = "data/signals.jsonl"
	}
	journal, err := notify.NewJournal(journalPath)
	if err != nil {
		fmt.Fprintf(stderr, "tradex execute: journal: %v\n", err)
		return 1
	}
	sinks := []notify.Sink{journal, notify.Writer{Out: stdout}}
	if cfg.Telegram {
		telegram := notify.Telegram{Token: os.Getenv("TELEGRAM_BOT_TOKEN"), ChatID: os.Getenv("TELEGRAM_CHAT_ID")}
		if telegram.Configured() {
			sinks = append(sinks, telegram)
		}
	}
	delivery := notify.Multi{Sinks: sinks, OnError: func(sink string, err error) {
		fmt.Fprintf(stderr, "%s [notify:%s] %v\n", time.Now().UTC().Format(time.RFC3339), sink, err)
	}}

	execJournalPath := "data/demo_executions.jsonl"
	if dir := filepath.Dir(execJournalPath); dir != "." {
		os.MkdirAll(dir, 0o755)
	}
	logExec := func(event map[string]any) {
		event["at"] = time.Now().UTC().Format(time.RFC3339)
		b, _ := json.Marshal(event)
		fmt.Fprintln(stdout, string(b))
		f, err := os.OpenFile(execJournalPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintf(stderr, "exec journal: %v\n", err)
			return
		}
		defer f.Close()
		fmt.Fprintln(f, string(b))
	}

	openTradesPath := "data/demo_open_trades.json"
	lockPath := "data/demo_execute.lock"
	risk, err := execution.NewRiskManager(execution.DefaultRiskConfig())
	if err != nil {
		fmt.Fprintf(stderr, "tradex execute: risk manager: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() { <-stop; cancel() }()

	fmt.Fprintln(stdout, "tradex execute — DEMO ACCOUNT order placement")
	fmt.Fprintf(stdout, "  base_url     %s\n", cfg.Capital.BaseURL)
	fmt.Fprintf(stdout, "  instruments  %v @ %s\n", source.Symbols(), source.Interval())
	fmt.Fprintf(stdout, "  tradeable    %v (only symbols with a measured size entry)\n", tradeableSymbols(source.Symbols()))
	fmt.Fprintln(stdout, "  every order carries a mandatory broker-side protective stop")
	fmt.Fprintln(stdout, "  risk: 1% max per trade, 8 max open positions, 45% max margin, 5%/9% soft/hard daily loss cap")
	fmt.Fprintln(stdout)

	closeAndRecord := func(symbol string, t openTrade, reason string, trades openTradesFile) {
		if err := bro.ClosePosition(t.DealID); err != nil {
			fmt.Fprintf(stderr, "%s [execute:%s] close failed: %v\n", time.Now().UTC().Format(time.RFC3339), symbol, err)
			return
		}
		// Prefer the REAL close fill price from the broker's own
		// activity history -- same fix, same reasoning as the
		// reconciliation path a few hundred lines down for
		// externally-closed positions (see broker.ClosedFillLevel's
		// doc comment: this file's own entry-fill-price bug, found
		// 2026-11-27 off a PLATINUM stop-out, was the same class of
		// "we computed a price instead of asking the broker what it
		// actually filled at" mistake). Before this fix, EVERY
		// strategy_exit/hard_daily_loss_cap close (the most common
		// close path in the system) used a nearby candle's close as
		// an approximation instead, feeding slightly-wrong PnL into
		// risk.RecordClose, which drives the daily-loss-cap threshold.
		epic, _ := instrument.CapitalEpic(symbol)
		if epic == "" {
			epic = symbol
		}
		exitPrice := t.EntryPrice
		if lvl, ok, err := bro.ClosedFillLevel(epic, t.OpenedAt); err == nil && ok {
			exitPrice = lvl
		} else if window, err := source.History(ctx, symbol, time.Now().UTC().Add(-3*timeframe), time.Now().UTC()); err == nil && len(window) > 0 {
			spec, _ := instrument.Lookup(symbol)
			exitPrice = spec.Price(int64(window[len(window)-1].Close)) // fallback approximation only
		}
		sign := 1.0
		if t.Side == "sell" {
			sign = -1.0
		}
		pnl := sign * (exitPrice - t.EntryPrice) * t.Size
		risk.RecordClose(pnl)
		logExec(map[string]any{"event": "close", "symbol": symbol, "strategy": t.Strategy, "deal_id": t.DealID, "side": t.Side,
			"entry": t.EntryPrice, "exit": exitPrice, "size": t.Size, "pnl": pnl, "reason": reason})
		delete(trades.Trades, symbol)
	}

	// Pause-state dedup for the new_entries_paused event: without this,
	// every scan cycle of every intentionally-paused process (e.g. the
	// shares batch, paused since 2026-12-04) logs an identical line to
	// data/demo_executions.jsonl forever, burying real signal (entries,
	// closes, failures) under volume -- 1600+ such lines as of
	// 2026-12-18. Log once on the false->true transition, then at most
	// once per UTC calendar day afterward as a low-volume heartbeat so
	// "is the pause still in effect" stays answerable from the journal
	// without re-logging every poll interval.
	wasPaused := false
	lastPauseHeartbeatDay := ""

	scanOnce := func() {
		lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			fmt.Fprintf(stderr, "tradex execute: lock: %v\n", err)
			return
		}
		defer lockFile.Close()
		// Two `execute` processes (one per config) share the SAME state
		// files on purpose, so risk limits are enforced across the whole
		// account, not per-process. That means their read-modify-write of
		// those files must be serialized, or one process's save can
		// silently erase the other's just-written position. This lock is
		// the fix for exactly that race.
		if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX); err != nil {
			fmt.Fprintf(stderr, "tradex execute: flock: %v\n", err)
			return
		}
		defer syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)

		trades := loadOpenTrades(openTradesPath)

		// Reconcile against the broker's actual open positions before
		// doing anything else. If a position exists on Capital.com for one
		// of our symbols that this process's local state doesn't know
		// about (e.g. a crash between PlaceOrder succeeding and
		// saveOpenTrades running), ADOPT it into local state rather than
		// risk placing a second, duplicate order for the same symbol.
		positions, positionsErr := bro.OpenPositions()
		hasBrokerPositions := len(positions) > 0
		reconcileEquityKnown := false
		if positionsErr == nil {
			byEpic := map[string]broker.Position{}
			for _, p := range positions {
				byEpic[p.Epic] = p
			}
			// MarginPct must be a PERCENT OF EQUITY, same unit every other
			// MarginPct in this file uses -- fetch balance up front so the
			// reconciliation path can actually divide by it, rather than
			// storing a raw dollar amount under a field named "percent"
			// (found 2026-11-17: AAPL's reconciled MarginPct came out as
			// 84.4 -- that's $84.40 of margin on a ~$1000 account, i.e.
			// ~8.4%, not 84.4% -- and the stale comment claiming it gets
			// "recomputed next loop anyway" was false: nothing ever
			// corrected it, so committedMarginPct silently carried a 10x
			// inflated number for as long as the position stayed open,
			// which would have blocked legitimate new entries against the
			// 25% margin cap for no real reason).
			reconcileBalance := 0.0
			if acct, err := bro.AccountSummary(); err == nil && accountEquity(acct.Balance, acct.ProfitLoss) > 0 {
				reconcileBalance = accountEquity(acct.Balance, acct.ProfitLoss)
				reconcileEquityKnown = true
			} else if err != nil {
				logExec(map[string]any{"event": "position_margin_check_unavailable", "error": err.Error()})
			} else {
				logExec(map[string]any{"event": "position_margin_check_unavailable", "error": "nonpositive account balance"})
			}
			for symbol := range marginFactorPct {
				if _, tracked := trades.Trades[symbol]; tracked {
					continue
				}
				epic, _ := instrument.CapitalEpic(symbol)
				if epic == "" {
					epic = symbol
				}
				p, found := byEpic[epic]
				if !found {
					continue
				}
				fmt.Fprintf(stderr, "%s [execute:%s] RECONCILED an untracked open broker position (dealId=%s) — adopting it instead of risking a duplicate order\n",
					time.Now().UTC().Format(time.RFC3339), symbol, p.DealID)
				side := "buy"
				if p.Direction == "SELL" {
					side = "sell"
				}
				marginFactor := marginFactorPct[symbol]
				marginPct := 0.0
				if reconcileBalance > 0 {
					marginPct = p.Size * p.Level * marginFactor / 100 / reconcileBalance * 100
				}
				trades.Trades[symbol] = openTrade{
					Symbol: symbol, Strategy: "UNKNOWN", DealID: p.DealID, Side: side, EntryPrice: p.Level, Size: p.Size,
					MarginPct: marginPct,
					// HoldExitRule deliberately left empty here: which
					// strategy actually fired this position is lost
					// information by the time we're reconciling (the
					// local openTrade record that would have carried it
					// never got written). A reconciled position therefore
					// only ever exits via MaxHoldBars or its broker-side
					// stop, never the strategy's own measured
					// reversion condition -- a real behavior difference
					// from a normally-tracked trade, but a deliberate,
					// understood one: guessing the wrong oscillator rule
					// is worse than falling back to the simple, safe
					// timeout.
					MaxHoldBars: 10, LastBarSeen: time.Now().UTC(), OpenedAt: time.Now().UTC(),
				}
			}
			// Reverse direction: a position we're LOCALLY tracking that
			// the broker no longer has open at all -- almost always its
			// own protective stop firing (closeAndRecord's own
			// bro.ClosePosition call only runs when WE decide to exit;
			// a stop/take-profit executes directly on Capital.com's side
			// and never goes through that path). Found 2026-11-17: US30
			// hit its stop at 50646.1 (entry 51582.5) while this process
			// slept between scans -- the local record stayed "open"
			// forever after that, since every future close attempt
			// would also fail (ClosePosition on an already-closed deal
			// errors out and closeAndRecord just logs and returns,
			// permanently stuck). Detect it here instead: if a tracked
			// dealId is missing from the broker's own position list,
			// treat it as externally closed, record the real pnl from
			// recent price history, and remove it so the symbol can
			// trade again.
			for symbol, t := range trades.Trades {
				epic, _ := instrument.CapitalEpic(symbol)
				if epic == "" {
					epic = symbol
				}
				if p, found := byEpic[epic]; found && p.DealID == t.DealID {
					continue // still genuinely open
				}
				fmt.Fprintf(stderr, "%s [execute:%s] RECONCILED a locally-tracked position no longer on the broker (dealId=%s) — likely its own stop/take-profit fired; recording the real close\n",
					time.Now().UTC().Format(time.RFC3339), symbol, t.DealID)
				exitPrice := t.EntryPrice
				if lvl, ok, err := bro.ClosedFillLevel(epic, t.OpenedAt); err == nil && ok {
					exitPrice = lvl // real stop/take-profit fill, preferred
				} else if window, err := source.History(ctx, symbol, time.Now().UTC().Add(-3*timeframe), time.Now().UTC()); err == nil && len(window) > 0 {
					spec, _ := instrument.Lookup(symbol)
					exitPrice = spec.Price(int64(window[len(window)-1].Close)) // fallback approximation only
				}
				sign := 1.0
				if t.Side == "sell" {
					sign = -1.0
				}
				pnl := sign * (exitPrice - t.EntryPrice) * t.Size
				risk.RecordClose(pnl)
				logExec(map[string]any{"event": "close", "symbol": symbol, "strategy": t.Strategy, "deal_id": t.DealID, "side": t.Side,
					"entry": t.EntryPrice, "exit": exitPrice, "size": t.Size, "pnl": pnl, "reason": "broker_closed_externally"})
				delete(trades.Trades, symbol)
			}
			saveOpenTrades(openTradesPath, trades)
		} else {
			logExec(map[string]any{"event": "broker_positions_check_failed", "error": positionsErr.Error()})
		}

		// Daily hard-loss flatten check, before anything else. This is
		// the last line of defense before force-liquidation, so a
		// transient AccountSummary failure skipping it silently (the
		// `err == nil &&` short-circuit) is worth a loud log line of
		// its own, not just falling through unremarked -- found
		// 2026-11-28 reviewing this exact fail-open path.
		hardCapAcct, acctErr := bro.AccountSummary()
		if acctErr != nil {
			logExec(map[string]any{"event": "hard_cap_check_skipped", "reason": "AccountSummary failed", "error": acctErr.Error()})
		} else if risk.ShouldFlattenEverything(hardCapAcct.Balance, hardCapAcct.ProfitLoss) {
			logExec(map[string]any{"event": "HARD_DAILY_LOSS_CAP_BREACHED", "action": "flattening all open positions", "balance": hardCapAcct.Balance})
			for symbol, t := range trades.Trades {
				closeAndRecord(symbol, t, "hard_daily_loss_cap", trades)
			}
			saveOpenTrades(openTradesPath, trades)
			return
		}

		// Manage existing positions: exit-on-condition or max-hold.
		//
		// trades.Trades is data/demo_open_trades.json, ONE file shared by
		// every execute process against the single demo account -- that
		// sharing is deliberate for broker reconciliation above (one
		// account, one position list), but this loop additionally
		// evaluates each trade's hold-exit rule against `window`, fetched
		// via THIS process's OWN feed at THIS process's OWN configured
		// interval/timeframe. Before this fix, a 15m-interval process
		// (e.g. intraday_rsi2_v1) would also iterate every OTHER
		// process's open symbols (e.g. confluence_both's daily US100/
		// PLATINUM) and run evaluateHoldExit on them using 15-minute
		// candles instead of the daily candles the position was opened
		// under: a fresh 15m bar closes minutes after entry, its noisy
		// single-bar IBS/RSI2 reading routinely already satisfies the
		// confluence exit threshold, and the trade closes as
		// "strategy_exit" within 30 minutes. Confirmed in
		// data/demo_executions.jsonl 2026-12-24: daily_confluence_both_v2
		// sold US100 and PLATINUM via IBS at 00:01:24/26Z, both closed
		// strategy_exit at 00:31:41/43Z -- a ~30 minute round trip no
		// daily-hold strategy should ever produce. ClickUp 1an339rmkna.
		// Restricting management to symbols THIS process actually trades
		// (source.Symbols(), the same list used for scanning/entries)
		// ensures a symbol is only ever managed at the interval it was
		// opened under.
		for symbol, t := range trades.Trades {
			if !ownsSymbol(ownSymbols, symbol) {
				continue
			}
			_, ok := instrument.Lookup(symbol)
			if !ok {
				continue
			}
			window, err := source.History(ctx, symbol, time.Now().UTC().Add(-time.Duration(fetchBars*3)*timeframe), time.Now().UTC())
			if err != nil || len(window) == 0 {
				continue
			}
			var exit bool
			t, exit = evaluateHoldExit(t, window)
			trades.Trades[symbol] = t
			if exit {
				closeAndRecord(symbol, t, "strategy_exit", trades)
			}
		}
		saveOpenTrades(openTradesPath, trades)

		// Existing positions have been reconciled and managed above. A pause
		// must only suppress new entries; keep this process alive so exits and
		// broker-side stop reconciliation continue to run.
		if !allowNewEntries(cfg) {
			today := time.Now().UTC().Format("2006-01-02")
			if !wasPaused {
				logExec(map[string]any{"event": "new_entries_paused", "reason": "config_pause_new_entries"})
				wasPaused = true
				lastPauseHeartbeatDay = today
			} else if lastPauseHeartbeatDay != today {
				logExec(map[string]any{"event": "new_entries_paused", "reason": "config_pause_new_entries", "heartbeat": true})
				lastPauseHeartbeatDay = today
			}
			return
		}
		if wasPaused {
			logExec(map[string]any{"event": "new_entries_resumed", "reason": "config_pause_new_entries"})
			wasPaused = false
			lastPauseHeartbeatDay = ""
		}

		if reason := entrySafetyBlockReason(positionsErr, acctErr, hasBrokerPositions, reconcileEquityKnown); reason != "" {
			logExec(map[string]any{"event": "new_entries_blocked_safety", "reason": reason})
			return
		}

		// Look for new entries, only on tradeable (measured) symbols with
		// no position already open.
		acct, err := bro.AccountSummary()
		if err != nil {
			fmt.Fprintf(stderr, "%s [execute] account summary: %v\n", time.Now().UTC().Format(time.RFC3339), err)
			return
		}
		equity := accountEquity(acct.Balance, acct.ProfitLoss)
		if equity <= 0 {
			logExec(map[string]any{"event": "new_entries_blocked_safety", "reason": "nonpositive_account_equity", "balance": acct.Balance, "floating_pnl": acct.ProfitLoss})
			return
		}
		committedMarginPct := 0.0
		for _, t := range trades.Trades {
			committedMarginPct += t.MarginPct
		}
		today := time.Now().UTC().Format("2006-01-02")
		if trades.LastEntryDay == nil {
			trades.LastEntryDay = map[string]string{}
		}

		for _, symbol := range source.Symbols() {
			if ctx.Err() != nil {
				return
			}
			// Session-hour gate (intraday configs only -- 0/0 means no
			// gating, so every daily-bar config is unaffected). Checked
			// before anything else since it's the cheapest possible
			// filter and the whole reason it exists: an edge measured
			// only during active London/NY hours degrades badly outside
			// them (see docs/STRATEGY_SUITE.md's intraday IBS section).
			if cfg.SessionStartHourUTC != 0 || cfg.SessionEndHourUTC != 0 {
				h := time.Now().UTC().Hour()
				var inSession bool
				if cfg.SessionStartHourUTC <= cfg.SessionEndHourUTC {
					inSession = h >= cfg.SessionStartHourUTC && h < cfg.SessionEndHourUTC
				} else {
					// Midnight-wrapping session (e.g. 22-02 UTC): found
					// 2026-11-24 during a security/bug audit -- the
					// original h<start||h>=end test silently blocked
					// EVERY hour whenever start>end, since neither
					// term alone covers the wraparound. Not yet
					// triggered live (no deployed config currently
					// crosses midnight), but a real landmine for the
					// next session-gated config that does.
					inSession = h >= cfg.SessionStartHourUTC || h < cfg.SessionEndHourUTC
				}
				if !inSession {
					continue
				}
			}
			if _, open := trades.Trades[symbol]; open {
				continue
			}
			// Already attempted (opened, regardless of whether that
			// position has since closed) a new entry for this symbol
			// today -- a daily-bar signal is valid all day, so without
			// this check a mid-day exit (strategy exit, broker stop,
			// hard-loss flatten, or this process simply restarting)
			// looks like a fresh opportunity and re-enters repeatedly.
			// Commodity session gate: some instruments (NATGAS
			// confirmed live) have their own daily maintenance break and
			// weekend closure independent of any intraday config. Not a
			// money-losing bug by itself (the broker just rejects the
			// order, 400, no fill) but a clean avoidable failure --
			// verified from real "currently closed" rejections, see
			// symbolMarketClosed's doc comment.
			if symbolMarketClosed(symbol, time.Now()) {
				continue
			}
			// FX/index weekend gate -- see weekendMarketClosed's doc
			// comment. Added alongside the commodity gate above for the
			// same reason: a known, avoidable rejection, not a decision
			// that needs re-litigating every weekend.
			if weekendMarketClosed(symbol, time.Now()) {
				continue
			}
			marginFactor, haveMargin := marginFactorPct[symbol]
			if !haveMargin {
				continue
			}
			spec, ok := instrument.Lookup(symbol)
			if !ok {
				continue
			}
			window, err := source.History(ctx, symbol, time.Now().UTC().Add(-time.Duration(fetchBars*3)*timeframe), time.Now().UTC())
			// len(window) == 0 must be checked explicitly: maxRequired
			// can be 0 (e.g. the MondayGap detector), and the re-entry
			// gate below indexes window[len(window)-1].
			if err != nil || len(window) == 0 || len(window) < maxRequired {
				continue
			}
			// Re-entry gate, keyed on the signal bar rather than the UTC
			// calendar date. See openTradesFile.LastEntryDay's doc
			// comment: a raw date-string comparison let a late-day entry
			// (e.g. 23:15 UTC) get treated as a "new day" by a scan only
			// minutes later, once UTC midnight passed, and re-enter
			// immediately after its own premature exit. Blocking on the
			// actual last-closed-bar timestamp instead means re-entry
			// waits for a genuinely new bar, matching the exit side's
			// BarsHeld/LastBarSeen semantics. ClickUp 1an339rm382.
			lastClosedBarClose := window[len(window)-1].CloseTime
			if ts, ok := trades.LastEntryDay[symbol]; ok && ts != "" {
				if prevClose, perr := time.Parse(time.RFC3339, ts); perr == nil {
					if !lastClosedBarClose.After(prevClose) {
						continue // no new bar since the entry that used this signal
					}
				} else if ts == today {
					// Pre-fix value (a bare "2006-01-02" date string, not
					// RFC3339) from before this change shipped -- treat
					// as "already entered today" one more time so an
					// in-flight deploy doesn't open a duplicate position.
					continue
				}
			}
			var spreadTicks int64
			var liveQuote domain.Quote
			if q, err := source.Snapshot(ctx, symbol); err == nil {
				liveQuote = q
				if s := int64(q.Ask - q.Bid); s > 0 {
					spreadTicks = s
				}
				// Real-time max-spread gate (intraday configs only --
				// 0 means no gate, every existing config unaffected).
				// Added 2026-11-20: the intraday IBS edge on EURUSD/
				// GBPUSD is thin enough (+0.29bp/trade) that it flips
				// negative once spread exceeds ~1bp (confirmed: robust
				// at 0.64-0.99bp, negative at 1.64bp+) -- a snapshot
				// taken once during backtesting is not a promise about
				// what spread will actually be paid live, especially
				// outside peak liquidity. Checking the REAL spread at
				// the moment of each potential entry, not trusting any
				// assumption, is the only honest way to run this.
				if cfg.MaxSpreadBps > 0 && q.Bid > 0 {
					mid := (q.Bid + q.Ask) / 2
					spreadBps := float64(q.Ask-q.Bid) / float64(mid) * 10000
					if spreadBps > cfg.MaxSpreadBps {
						logExec(map[string]any{"event": "entry_blocked", "symbol": symbol,
							"reason": "real-time spread too wide for this edge", "spread_bps": spreadBps, "max_spread_bps": cfg.MaxSpreadBps})
						continue
					}
				}
			}
			var ibsSetup, rsi2Setup, breakoutSetup, rsi2OvernightSetup, stochSetup, stochNYSetup scan.Setup
			var ibsOK, rsi2OK, breakoutOK, rsi2OvernightOK, stochOK, stochNYOK bool
			for _, det := range detectors {
				name := strings.ToUpper(det.Name())
				if (name != "IBS" && name != "RSI2" && name != "BREAKOUT" && name != "RSI2OVERNIGHT" && name != "STOCHASTIC" && name != "STOCHASTICNY") || len(window) < det.RequiredBars() {
					continue
				}
				if s, ok := det.Detect(spec, window, spreadTicks); ok {
					switch name {
					case "IBS":
						ibsSetup, ibsOK = s, true
					case "RSI2":
						rsi2Setup, rsi2OK = s, true
					case "BREAKOUT":
						breakoutSetup, breakoutOK = s, true
					case "RSI2OVERNIGHT":
						rsi2OvernightSetup, rsi2OvernightOK = s, true
					case "STOCHASTIC":
						stochSetup, stochOK = s, true
					case "STOCHASTICNY":
						stochNYSetup, stochNYOK = s, true
					}
				}
			}

			// MONDAYGAP: not a scan.Detector, because it needs the LIVE
			// quote (today's actual price), not just closed bars -- the
			// Detector interface is contractually closed-bars-only (see
			// scan.Detector's doc comment). Special-cased here instead,
			// same pattern as the session-hour/spread gates above.
			// Found 2026-11-26 from scratch (not a paper): Mondays that
			// open with a gap DOWN from the last closed (Friday's) bar
			// show a robust, cost-inclusive recovery by Monday's own
			// close, on every FX/crypto instrument tested. See
			// execution.MeasuredMondayGapStats for the full writeup.
			var mondayGapSetup scan.Setup
			var mondayGapOK bool
			if cfg.MondayGapEnabled && time.Now().UTC().Weekday() == time.Monday && len(window) > 0 && liveQuote.Bid > 0 && liveQuote.Ask > 0 {
				fridayClose := window[len(window)-1].Close
				liveMid := (liveQuote.Bid + liveQuote.Ask) / 2
				if fridayClose > 0 {
					gapBps := float64(liveMid-fridayClose) / float64(fridayClose) * 10000
					if gapBps < 0 {
						mondayGapSetup = scan.Setup{
							Side:      "buy",
							EntryType: "MARKET",
							Entry:     liveMid,
							HoldBars:  1, // exits once Monday's own daily bar closes -- see sizing.go's comment
							Reason:    "mondaygap",
						}
						mondayGapOK = true
					}
				}
			}

			var setup scan.Setup
			var found bool
			var matchedStrategy string
			switch {
			// CONFLUENCE: IBS and RSI2 are NOT individually confirmed on
			// these symbols (XAUUSD/GBPUSD) — only trade when both fire
			// on the same symbol, same day, same side.
			case execution.ConfluenceOnlySymbols[symbol]:
				if ibsOK && rsi2OK && ibsSetup.Side == rsi2Setup.Side {
					setup, found, matchedStrategy = ibsSetup, true, "CONFLUENCE"
				}
			// CONFLUENCE BOOST: IBS and RSI2 are ALREADY independently
			// confirmed on these symbols (US100/PLATINUM) — a
			// single-signal day still trades normally; agreement just
			// gets a separately-measured, stronger size on top.
			case execution.ConfluenceBoostSymbols[symbol] && ibsOK && rsi2OK && ibsSetup.Side == rsi2Setup.Side:
				setup, found, matchedStrategy = ibsSetup, true, "CONFLUENCE"
			case ibsOK:
				setup, found, matchedStrategy = ibsSetup, true, "IBS"
			case rsi2OK:
				setup, found, matchedStrategy = rsi2Setup, true, "RSI2"
			case breakoutOK:
				setup, found, matchedStrategy = breakoutSetup, true, "BREAKOUT"
			case mondayGapOK:
				setup, found, matchedStrategy = mondayGapSetup, true, "MONDAYGAP"
			case rsi2OvernightOK:
				setup, found, matchedStrategy = rsi2OvernightSetup, true, "RSI2OVERNIGHT"
			case stochOK:
				setup, found, matchedStrategy = stochSetup, true, "STOCHASTIC"
			case stochNYOK:
				setup, found, matchedStrategy = stochNYSetup, true, "STOCHASTICNY"
			}
			if !found {
				continue
			}

			var stats execution.IBSStats
			var riskPct float64
			switch matchedStrategy {
			case "IBS":
				s, haveStats := execution.MeasuredIBSStats[symbol]
				if !haveStats {
					continue
				}
				stats = s
				var ok bool
				riskPct, ok = execution.HalfKellyRiskPct(symbol)
				if !ok {
					continue
				}
			case "RSI2":
				s, haveStats := execution.MeasuredRSI2Stats[symbol]
				if !haveStats {
					continue
				}
				stats = s
				var ok bool
				riskPct, ok = execution.RSI2RiskPct(symbol)
				if !ok {
					continue
				}
			case "CONFLUENCE":
				s, haveStats := execution.MeasuredConfluenceStats[symbol]
				if !haveStats {
					continue
				}
				stats = s
				var ok bool
				riskPct, ok = execution.ConfluenceRiskPct(symbol)
				if !ok {
					continue
				}
				// Confluence exits on EITHER oscillator reaching its own
				// strategy's threshold, not a single generic one — see
				// currentOscillatorBps's "confluence_strength_above" case.
				setup.HoldExitRule = "confluence_strength_above"
			case "BREAKOUT":
				s, haveStats := execution.MeasuredBreakoutStats[symbol]
				if !haveStats {
					continue
				}
				stats = s
				var ok bool
				riskPct, ok = execution.BreakoutRiskPct(symbol)
				if !ok {
					continue
				}
				// setup.HoldExitRule is already "donchian_low_break" from
				// the detector itself -- left alone here, unlike
				// CONFLUENCE above which overwrites it.
			case "MONDAYGAP":
				s, haveStats := execution.MeasuredMondayGapStats[symbol]
				if !haveStats {
					continue
				}
				stats = s
				var ok bool
				riskPct, ok = execution.MondayGapRiskPct(symbol)
				if !ok {
					continue
				}
				// setup.HoldBars is already 1 from the special-cased
				// detection above -- exits once Monday's own daily bar
				// closes, the only exit timing that stayed robust in
				// research (see sizing.go's comment).
			case "RSI2OVERNIGHT":
				s, haveStats := execution.MeasuredRSI2OvernightStats[symbol]
				if !haveStats {
					continue
				}
				stats = s
				var ok bool
				riskPct, ok = execution.RSI2OvernightRiskPct(symbol)
				if !ok {
					continue
				}
				// setup.HoldExitRule is already "rsi2_strength_above"
				// from the wrapped detector itself, same as plain RSI2.
			case "STOCHASTIC":
				s, haveStats := execution.MeasuredStochasticOvernightStats[symbol]
				if !haveStats {
					continue
				}
				stats = s
				var ok bool
				riskPct, ok = execution.StochasticOvernightRiskPct(symbol)
				if !ok {
					continue
				}
				// setup.HoldExitRule is already "stoch_strength_above"
				// from the Stochastic detector itself.
			case "STOCHASTICNY":
				s, haveStats := execution.MeasuredStochasticNYStats[symbol]
				if !haveStats {
					continue
				}
				stats = s
				var ok bool
				riskPct, ok = execution.StochasticNYRiskPct(symbol)
				if !ok {
					continue
				}
				// setup.HoldExitRule is already "stoch_strength_above"
				// from the wrapped Stochastic detector itself.
			default:
				continue
			}
			entryPrice := spec.Price(int64(setup.Entry))
			stopDistPrice := entryPrice * execution.ProtectiveStopBps(stats.AvgLossBps, stats.StopMultiplier) / 10000
			minDeal := instrument.MinDealSize(symbol)
			size := execution.SizeToStop(equity, riskPct, stopDistPrice, minDeal)
			if size <= 0 {
				continue
			}
			// Hard backstop independent of the risk-manager's own margin
			// check below: never let a single trade's MARGIN requirement
			// exceed 50% of equity, regardless of what the size
			// calculation above produced. Protects against a
			// unit-conversion mistake in MinDealSize/marginFactorPct
			// actually causing an oversized order instead of just a
			// documentation note about one -- 50% is well above
			// RiskManager's own 25% total-committed-margin cap, so this
			// only ever fires on something that already breaks that
			// check too; it exists purely as a second, independent guard.
			//
			// This used to check raw NOTIONAL against 15% of equity, with
			// no leverage adjustment -- on a $1000 account trading a
			// ~$28,000 index at 5% margin, a correctly-sized, safe $550
			// notional position (needing only $27.50 margin, 2.75% of
			// equity) was rejected because $550 > $150 (15% of equity).
			// That blocked every real signal on leveraged instruments from
			// ever converting to a trade -- caught 2026-11-13 when four
			// straight hours of US100 entry_blocked log lines turned out
			// to be a real sizing bug, not low signal frequency.
			thisMarginPct := size * entryPrice * marginFactor / 100 / equity * 100
			if thisMarginPct > 50 {
				logExec(map[string]any{"event": "entry_blocked", "symbol": symbol, "reason": "margin backstop: computed size too large relative to equity", "margin_pct": thisMarginPct})
				continue
			}

			ok, reason := risk.ApproveEntry(equity, acct.ProfitLoss, len(trades.Trades), committedMarginPct, thisMarginPct)
			if !ok {
				logExec(map[string]any{"event": "entry_blocked", "symbol": symbol, "reason": reason})
				continue
			}

			// Currency exposure cap: block an entry that would push
			// combined directional risk in either of this symbol's
			// two currency legs beyond CurrencyExposureCapR across
			// every open position in data/demo_open_trades.json --
			// shared and file-locked across every execute process,
			// so this sees positions opened by other strategies too.
			// See currency_cap.go's doc comment / ClickUp 1an339rm7eb.
			if blockReason := currencyExposureBlockReason(symbol, setup.Side, openSides(trades.Trades)); blockReason != "" {
				logExec(map[string]any{"event": "entry_blocked", "symbol": symbol, "reason": blockReason})
				continue
			}

			direction := "BUY"
			stopLevel := entryPrice - stopDistPrice
			if setup.Side == "sell" {
				direction = "SELL"
				stopLevel = entryPrice + stopDistPrice
			}
			// Snap to the instrument's real tick grid before sending it
			// to the broker -- added 2026-11-28: raw bps-of-price
			// arithmetic can produce more decimal precision than
			// Capital.com's tick size supports for fine-tick instruments
			// (COPPER 0.00001, NATGAS 0.0001, etc.), which either gets
			// silently rounded broker-side to an unknown boundary or
			// risks a rejected order -- spec.Ticks/spec.Price already
			// exist and are used for this exact purpose elsewhere.
			stopLevel = spec.Price(spec.Ticks(stopLevel))
			epic, ok := instrument.CapitalEpic(symbol)
			if !ok {
				epic = symbol
			}
			dealID, fillPrice, err := bro.PlaceOrder(epic, direction, size, stopLevel)
			if err != nil {
				logExec(map[string]any{"event": "entry_failed", "symbol": symbol, "error": err.Error()})
				continue
			}
			if fillPrice > 0 {
				entryPrice = fillPrice
			}
			// Correct the stop to the REAL fill price, not the stale
			// pre-fill estimate it was placed with (PlaceOrder has no
			// choice -- the broker only reveals fillPrice AFTER the
			// order is already confirmed). See broker.Client.
			// UpdateStopLevel's doc comment for the real stop-out this
			// was found from (PLATINUM, 462bps realized vs a 343bps
			// designed stop, traced to ~1.1% signal-to-fill slippage).
			// Best-effort: if the amend fails, the original (still
			// safe, just possibly off-design) stop stays in place --
			// never leave a position with NO stop over this.
			correctedStopDist := entryPrice * execution.ProtectiveStopBps(stats.AvgLossBps, stats.StopMultiplier) / 10000
			correctedStopLevel := entryPrice - correctedStopDist
			if setup.Side == "sell" {
				correctedStopLevel = entryPrice + correctedStopDist
			}
			correctedStopLevel = spec.Price(spec.Ticks(correctedStopLevel)) // same tick-grid snap as the original stopLevel above
			if math.Abs(correctedStopLevel-stopLevel) > 1e-9 {
				if err := bro.UpdateStopLevel(dealID, correctedStopLevel); err != nil {
					logExec(map[string]any{"event": "stop_amend_failed", "symbol": symbol, "deal_id": dealID,
						"original_stop": stopLevel, "attempted_stop": correctedStopLevel, "error": err.Error()})
				} else {
					logExec(map[string]any{"event": "stop_amended", "symbol": symbol, "deal_id": dealID,
						"original_stop": stopLevel, "corrected_stop": correctedStopLevel, "fill_price": entryPrice})
					stopLevel = correctedStopLevel
				}
			}
			hold := t_holdBars(setup)
			trades.Trades[symbol] = openTrade{
				Symbol: symbol, Strategy: matchedStrategy, DealID: dealID, Side: setup.Side, EntryPrice: entryPrice,
				Size: size, MarginPct: thisMarginPct, HoldExitRule: setup.HoldExitRule,
				HoldExitThresholdBps: setup.HoldExitThresholdBps, MaxHoldBars: hold,
				LastBarSeen: window[len(window)-1].CloseTime, OpenedAt: time.Now().UTC(),
			}
			trades.LastEntryDay[symbol] = window[len(window)-1].CloseTime.UTC().Format(time.RFC3339)
			committedMarginPct += thisMarginPct
			sig := buildStrategySignal(detectorFor(matchedStrategy, detectors), setup, spec, source.Interval(), spreadTicks, time.Now().UTC())
			delivery.Send(ctx, sig)
			logExec(map[string]any{"event": "entry", "symbol": symbol, "strategy": matchedStrategy, "deal_id": dealID, "side": setup.Side,
				"entry": entryPrice, "size": size, "risk_pct": riskPct, "stop": stopLevel, "margin_pct": thisMarginPct})
		}
		saveOpenTrades(openTradesPath, trades)
	}

	scanOnce()
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			fmt.Fprintln(stdout, "tradex execute: stopped")
			return 0
		case <-ticker.C:
			scanOnce()
		}
	}
}

func t_holdBars(setup scan.Setup) int {
	if setup.HoldBars > 0 {
		return setup.HoldBars
	}
	return 10
}

// genericDetector is a minimal scan.Detector stand-in purely so
// buildStrategySignal's det.Name()/det.Spec() label a signal correctly
// for a matchedStrategy that isn't a real scan.Detector (MONDAYGAP
// needs the live quote, not just closed bars; CONFLUENCE is a label
// synthesized from IBS+RSI2 agreement, not a detector of its own).
// Detect and RequiredBars are never actually called on this value --
// buildStrategySignal only reads Name()/Spec(), and IsValidated takes
// det.Name() as a plain string, not det.Validated().
// minFetchBars is the smallest history window runExecute requests per
// symbol per scan (see fetchBars in runExecute).
const minFetchBars = 10

// fetchLookbackBars returns how many bars of history to request given the
// largest RequiredBars() among a config's detectors, never fewer than
// minFetchBars.
func fetchLookbackBars(maxRequired int) int {
	if maxRequired < minFetchBars {
		return minFetchBars
	}
	return maxRequired
}

type genericDetector struct {
	name, specVersion string
}

func (d genericDetector) Name() string      { return d.name }
func (d genericDetector) Spec() string      { return d.specVersion }
func (d genericDetector) Validated() bool   { return false } // unused; see comment above
func (d genericDetector) RequiredBars() int { return 0 }
func (d genericDetector) Detect(_ instrument.Spec, _ []domain.Candle, _ int64) (scan.Setup, bool) {
	return scan.Setup{}, false
}

// detectorFor resolves the REAL detector that produced matchedStrategy,
// instead of always labeling a signal with detectors[0] -- found
// 2026-11-28: for any multi-strategy config (every live config except
// the single-strategy ones) where the matched strategy wasn't whichever
// one happened to be listed first, buildStrategySignal was mislabeling
// the Strategy field AND, because execution.IsValidated(det.Name(), ...)
// is keyed off that same wrong name, reporting the WRONG Validated flag
// too (checking the wrong symbol's robustness in the wrong stats table).
func detectorFor(matchedStrategy string, detectors []scan.Detector) scan.Detector {
	want := strings.ToUpper(matchedStrategy)
	switch want {
	case "CONFLUENCE":
		return genericDetector{name: "CONFLUENCE", specVersion: "confluence-v1"}
	case "MONDAYGAP":
		return genericDetector{name: "MONDAYGAP", specVersion: "mondaygap-v1"}
	}
	for _, det := range detectors {
		if strings.ToUpper(det.Name()) == want {
			return det
		}
	}
	if len(detectors) > 0 {
		return detectors[0] // last-resort fallback, should not normally be reached
	}
	return genericDetector{name: matchedStrategy, specVersion: "unknown"}
}

func ibsOf(c domain.Candle, spec instrument.Spec) (int64, bool) {
	rng := int64(c.High - c.Low)
	if rng <= 0 {
		return 0, false
	}
	return int64(c.Close-c.Low) * 10000 / rng, true
}

// currentOscillatorBps dispatches to the right underlying reading (IBS
// needs only the latest candle; RSI2 needs the window's last 3 closes)
// based on the hold-exit rule's strategy prefix, so the same generic
// exit-management loop works for either strategy.
func currentOscillatorBps(holdExitRule string, window []domain.Candle) (int64, bool) {
	if len(window) == 0 {
		return 0, false
	}
	switch {
	case strings.HasPrefix(holdExitRule, "ibs_"):
		return ibsOf(window[len(window)-1], instrument.Spec{})
	case strings.HasPrefix(holdExitRule, "rsi2_"):
		return features.RSI2Bps(window)
	}
	return 0, false
}

// ownsSymbol reports whether this execute process's own configured
// symbol set (source.Symbols(), built once into ownSymbols) includes
// symbol. The exit-management loop must call this before touching a
// trade in the shared data/demo_open_trades.json file: that file is
// deliberately shared across all execute processes for ONE thing --
// broker reconciliation against the single demo account -- but a
// hold-exit decision additionally depends on the candle interval the
// position was opened under (daily IBS/RSI2 bars vs. 15m/1h scalp
// bars), which only the owning process's feed actually fetches.
// Letting every process manage every symbol caused a real incident:
// see the comment at this function's call site. ClickUp 1an339rmkna.
func ownsSymbol(ownSymbols map[string]bool, symbol string) bool {
	return ownSymbols[symbol]
}

// evaluateHoldExit decides whether an open trade should exit on this
// scan, and returns the trade's updated LastBarSeen/BarsHeld bookkeeping
// alongside that decision.
//
// A bar that was already open when the trade was entered -- i.e. entry
// happened mid-bar, which is routine for a daily strategy scanned hourly
// -- must NOT count toward the minimum hold. Before this fix, BarsHeld
// incremented as soon as ANY newer-than-LastBarSeen bar closed, including
// the entry's own still-forming bar. An entry placed late in a trading
// day (e.g. 23:15 UTC) would see that same day's bar close only tens of
// minutes later (at the next UTC-midnight bar boundary), count as "1 bar
// held", and become eligible for the confluence/donchian/max-hold exit
// checks -- which routinely fire on the very next evaluation, since nothing
// about the already-near-reverted oscillator value changes in 45 minutes.
// Confirmed in data/demo_executions.jsonl 2026-12-20/21: USDCAD RSI2 entry
// 22:15:28, strategy_exit 23:15:57 (close of a bar that opened BEFORE
// entry); US100 IBS entry 23:15:36, strategy_exit 00:00:49 (same pattern,
// 45 minutes). ClickUp 1an339rm382.
//
// The fix: only count -- and only evaluate exit rules against -- a bar
// whose OWN OpenTime is at or after the trade's OpenedAt. That is the
// first bar that is entirely new information relative to the entry.
func evaluateHoldExit(t openTrade, window []domain.Candle) (openTrade, bool) {
	if len(window) == 0 {
		return t, false
	}
	last := window[len(window)-1]
	if !last.CloseTime.After(t.LastBarSeen) {
		return t, false // no new closed bar yet
	}
	t.LastBarSeen = last.CloseTime
	if last.OpenTime.Before(t.OpenedAt) {
		// This bar was already forming (or already fully in the past,
		// for a reconciled position whose OpenedAt is just "now") when
		// we entered. Its close is not a genuine bar held after entry,
		// so don't count it and don't evaluate any exit rule from it --
		// doing so is exactly the bug above.
		return t, false
	}
	t.BarsHeld++

	exit := t.BarsHeld >= t.MaxHoldBars
	if !exit && t.HoldExitRule == "confluence_strength_above" {
		// OR of both oscillators against their own strategy's
		// threshold -- the only kind of exit confluence trades
		// use, so hardcoded rather than routed through the
		// generic single-value dispatch below.
		if ibs, ok := currentOscillatorBps("ibs_strength_above", window); ok && ibs >= 5000 {
			exit = true
		}
		if rsi2, ok := currentOscillatorBps("rsi2_strength_above", window); ok && rsi2 >= 7000 {
			exit = true
		}
	}
	if !exit && t.HoldExitRule == "donchian_low_break" {
		// Trailing-channel exit, recomputed fresh from current
		// history every scan -- unlike the oscillator checks
		// below which read a single bar's indicator value, this
		// needs the whole window. HoldExitThresholdBps carries
		// the exit-channel size (bars), not a bps threshold --
		// see scan.Breakout.Detect's comment.
		if features.DonchianExitLong(window, int(t.HoldExitThresholdBps)) {
			exit = true
		}
	}
	if !exit && t.HoldExitRule != "" && t.HoldExitRule != "confluence_strength_above" && t.HoldExitRule != "donchian_low_break" {
		if osc, ok := currentOscillatorBps(t.HoldExitRule, window); ok {
			if strings.HasSuffix(t.HoldExitRule, "_strength_above") && osc >= t.HoldExitThresholdBps {
				exit = true
			}
			if strings.HasSuffix(t.HoldExitRule, "_strength_below") && osc <= t.HoldExitThresholdBps {
				exit = true
			}
		}
	}
	return t, exit
}

// weekendCloseUTC holds, per instrument class, the UTC hour FX/index
// markets stop accepting orders on Friday and the UTC hour they reopen on
// Sunday. Verified from real live rejections in data/demo_executions.jsonl
// 2026-12-20: USDCAD "Timetable ... Fri - 21:59:50; Sun 22:00 -" and US100
// "Timetable ... Fri - 22:00; Sun 23:00 -". Unlike NATGAS (see
// commodityDailyBreakUTC), these symbols previously had no weekend guard at
// all, so every hourly scan from Friday close through Sunday reopen logged
// an avoidable entry_failed "currently closed" rejection (~45/day measured
// over one weekend). ClickUp 1an339rm382.
var weekendCloseUTC = map[instrument.Class][2]int{
	instrument.ClassFX:    {22, 22},
	instrument.ClassIndex: {22, 23},
}

// weekendMarketClosed reports whether symbol's class has a known weekend
// closure and, if so, whether now falls inside it. Classes without an
// entry (crypto, shares -- shares have their own exchange hours not
// modeled here, commodities use commodityDailyBreakUTC) are never gated.
func weekendMarketClosed(symbol string, now time.Time) bool {
	spec, ok := instrument.Lookup(symbol)
	if !ok {
		return false
	}
	brk, ok := weekendCloseUTC[spec.Class]
	if !ok {
		return false
	}
	now = now.UTC()
	h := now.Hour()
	switch now.Weekday() {
	case time.Saturday:
		return true
	case time.Friday:
		return h >= brk[0]
	case time.Sunday:
		return h < brk[1]
	default:
		return false
	}
}

// commodityDailyBreakUTC holds, per symbol, the one-hour UTC daily
// maintenance window Capital.com closes that market for, verified from a
// real live rejection (see entry_failed events for NATGAS in
// data/execute_longonly_v2.log, 2026-12-05/06: "NATURALGAS is currently
// closed. Timetable in place: UTC; Mon - 22:00, 23:00 -; ... Fri - 22:00;
// Sun 23:00 -"). A rejected order here costs nothing (no fill), but is a
// clean, avoidable failure now that the exact schedule is known.
var commodityDailyBreakUTC = map[string][2]int{
	"NATGAS": {22, 23},
}

// symbolMarketClosed reports whether symbol's venue-specific session is
// closed right now: the daily maintenance break every weekday, plus the
// weekend closure from Friday's break start through Sunday's reopen.
// Symbols with no entry in commodityDailyBreakUTC are never gated here
// (FX/crypto/indices use the generic intraday SessionStartHourUTC config
// instead, which is per-config, not per-symbol).
func symbolMarketClosed(symbol string, now time.Time) bool {
	brk, ok := commodityDailyBreakUTC[symbol]
	if !ok {
		return false
	}
	now = now.UTC()
	h := now.Hour()
	switch now.Weekday() {
	case time.Saturday:
		return true
	case time.Friday:
		return h >= brk[0]
	case time.Sunday:
		return h < brk[1]
	default:
		return h >= brk[0] && h < brk[1]
	}
}

func tradeableSymbols(all []string) []string {
	var out []string
	for _, s := range all {
		_, inIBS := execution.MeasuredIBSStats[s]
		_, inRSI2 := execution.MeasuredRSI2Stats[s]
		_, inConfluence := execution.MeasuredConfluenceStats[s]
		_, inBreakout := execution.MeasuredBreakoutStats[s]
		_, inMondayGap := execution.MeasuredMondayGapStats[s]
		_, inRSI2Overnight := execution.MeasuredRSI2OvernightStats[s]
		_, inStochOvernight := execution.MeasuredStochasticOvernightStats[s]
		_, inStochNY := execution.MeasuredStochasticNYStats[s]
		if inIBS || inRSI2 || inConfluence || inBreakout || inMondayGap || inRSI2Overnight || inStochOvernight || inStochNY {
			out = append(out, s)
		}
	}
	return out
}

var _ = strings.ToLower // keep import if unused elsewhere in file set
