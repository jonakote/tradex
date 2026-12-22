// Command stochv2 measures Stochastic %K mean-reversion v0.2 on generic
// daily bars: a 200-SMA trend filter (long-only in an uptrend, short-only
// in a downtrend, same overlay convention as cmd/ibsv2/cmd/rsi2v2) and
// exit-on-strength (exit when a later bar's own %K crosses back toward the
// opposite extreme, capped by a max hold), using the already-generic
// features.StochasticKBps (N-bar high/low range %K) rather than either of
// the two hardcoded 15-minute session detectors (STOCHASTICOVERNIGHT,
// STOCHASTICNY) that this project already runs live. This fills the gap
// ClickUp 1an339rm28j identified: no reusable daily/generic Stochastic
// measurement tool existed (see docs/STRATEGY_SUITE.md "Breadth expansion:
// IBS/RSI2 on untested instruments" section, "Stochastic scope" note).
//
// Standard lookback is 14 (Lane's original), matching
// features.StochasticKBps's doc comment; not fitted to any result.
// Parameters otherwise mirror cmd/ibsv2 exactly (trend filter, exit-on-
// strength, max-hold fallback, drift-adjusted baseline, pre/post split).
//
// Not wired into any build target or scan.Detector; promote only if a
// genuine holdout confirms an edge.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"tradex/internal/domain"
	"tradex/internal/features"
	"tradex/internal/instrument"
)

func main() {
	symbol := flag.String("symbol", "", "instrument symbol")
	path := flag.String("candles", "", "CSV candle file (open_time_ms,open,high,low,close,volume)")
	trendBars := flag.Int("trend-bars", 200, "SMA window for the trend filter")
	lookback := flag.Int("lookback", 14, "Stochastic %K lookback window (Lane's original: 14)")
	longBelow := flag.Int64("long-below-bps", 2000, "long when %K <= this (2000 = 0.20, oversold)")
	exitAbove := flag.Int64("exit-above-bps", 5000, "exit-on-strength: close out when a later bar's %K >= this (5000 = 0.50)")
	shortAbove := flag.Int64("short-above-bps", 8000, "short when %K >= this (8000 = 0.80, overbought)")
	exitBelow := flag.Int64("exit-below-bps", 5000, "exit-on-weakness for shorts: close out when a later bar's %K <= this")
	side := flag.String("side", "both", "long | short | both -- which side(s) to measure")
	maxHold := flag.Int("max-hold-bars", 10, "fallback max hold if strength exit never fires")
	costBps := flag.Int64("cost-bps", 0, "round-trip cost in bps of price (0 = use per-symbol default)")
	longSwapBps := flag.Float64("long-swap-bps", 0, "overnight financing cost per day held for a LONG, in bps of price (0 = ignore, no live-verified swap for these instruments yet)")
	shortSwapBps := flag.Float64("short-swap-bps", 0, "overnight financing cost per day held for a SHORT, same convention")
	splitDate := flag.String("split-date", "2023-01-01", "pre/post split for the holdout check")
	flag.Parse()

	spec, ok := instrument.Lookup(*symbol)
	if !ok {
		fmt.Fprintln(os.Stderr, "unverified symbol")
		os.Exit(1)
	}
	candles, err := readCandles(*path, spec.PriceScale, instrument.Normalize(*symbol))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cost := *costBps
	if cost == 0 {
		cost = defaultCostBps(*symbol)
	}
	split, err := time.Parse("2006-01-02", *splitDate)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	// Unconditional baseline: for each holding length h (1..maxHold), the
	// mean forward return over h bars starting from EVERY bar in the
	// series (not conditioned on the signal), so a trade's edge compares
	// against the baseline for the SAME holding period, not its own future.
	baseline := make([]float64, *maxHold+1)
	for h := 1; h <= *maxHold; h++ {
		var sum float64
		var n int
		for i := 0; i+h < len(candles); i++ {
			sum += float64(candles[i+h].Close-candles[i].Close) * 10000 / float64(candles[i].Close)
			n++
		}
		if n > 0 {
			baseline[h] = sum / float64(n)
		}
	}

	type trade struct {
		closeTime time.Time
		retBps    int64 // net of cost AND swap
		holdBars  int
		exitKind  string
		side      string
	}
	var trades []trade

	takeLong := *side == "long" || *side == "both"
	takeShort := *side == "short" || *side == "both"

	minIdx := *trendBars
	if *lookback > minIdx {
		minIdx = *lookback
	}

	for i := minIdx; i < len(candles)-1; i++ {
		sma := sma(candles[i-*trendBars+1 : i+1])
		c := candles[i]
		k, ok := features.StochasticKBps(candles[:i+1], *lookback)
		if !ok {
			continue
		}
		up := int64(c.Close) > sma
		down := !up

		tryLong := takeLong && up && k <= *longBelow
		tryShort := takeShort && down && k >= *shortAbove
		if !tryLong && !tryShort {
			continue
		}
		entry := c.Close
		exitIdx := -1
		kind := "MAX_HOLD"
		for h := 1; h <= *maxHold && i+h < len(candles); h++ {
			fK, ok := features.StochasticKBps(candles[:i+h+1], *lookback)
			if !ok {
				continue
			}
			if tryLong && fK >= *exitAbove {
				exitIdx = i + h
				kind = "STRENGTH"
				break
			}
			if tryShort && fK <= *exitBelow {
				exitIdx = i + h
				kind = "STRENGTH"
				break
			}
		}
		if exitIdx < 0 {
			h := *maxHold
			if i+h >= len(candles) {
				continue // ran off the end; drop, no fabricated exit
			}
			exitIdx = i + h
		}
		exit := candles[exitIdx]
		holdBars := exitIdx - i
		var grossBps int64
		var swapBps float64
		sideLabel := "long"
		if tryLong {
			grossBps = int64(exit.Close-entry) * 10000 / int64(entry)
			swapBps = *longSwapBps * float64(holdBars)
		} else {
			sideLabel = "short"
			grossBps = int64(entry-exit.Close) * 10000 / int64(entry)
			swapBps = *shortSwapBps * float64(holdBars)
		}
		netBps := grossBps - cost - int64(swapBps+0.5)

		trades = append(trades, trade{
			closeTime: exit.CloseTime, retBps: netBps,
			holdBars: holdBars, exitKind: kind, side: sideLabel,
		})
	}

	report := func(label string, ts []trade) {
		if len(ts) == 0 {
			fmt.Printf("%-14s 0 trades\n", label)
			return
		}
		var sumRet int64
		var sumDrift float64
		var sumWin, sumLoss int64
		wins, strengthExits := 0, 0
		var sumHold int
		for _, t := range ts {
			sumRet += t.retBps
			sumDrift += baseline[t.holdBars]
			sumHold += t.holdBars
			if t.retBps > 0 {
				wins++
				sumWin += t.retBps
			} else if t.retBps < 0 {
				sumLoss += -t.retBps
			}
			if t.exitKind == "STRENGTH" {
				strengthExits++
			}
		}
		n := float64(len(ts))
		meanDriftBps := sumDrift / n
		edge := float64(sumRet)/n - meanDriftBps
		losses := len(ts) - wins
		avgWin, avgLoss := 0.0, 0.0
		if wins > 0 {
			avgWin = float64(sumWin) / float64(wins)
		}
		if losses > 0 {
			avgLoss = float64(sumLoss) / float64(losses)
		}
		fmt.Printf("%-14s %4d trades  mean_ret %+7.2fbp  drift %+7.2fbp  edge %+7.2fbp  win%% %5.1f%%  avg_hold %.1fbars  strength_exit%% %.1f%%  avg_win %+6.2fbp  avg_loss %6.2fbp\n",
			label, len(ts), float64(sumRet)/n, meanDriftBps, edge, 100*float64(wins)/n, float64(sumHold)/n, 100*float64(strengthExits)/n, avgWin, avgLoss)
	}

	var pre, post []trade
	for _, t := range trades {
		if t.closeTime.Before(split) {
			pre = append(pre, t)
		} else {
			post = append(post, t)
		}
	}
	fmt.Printf("symbol=%s trend_bars=%d lookback=%d long_below=%dbps short_above=%dbps exit_above=%dbps exit_below=%dbps side=%s max_hold=%d cost=%dbps long_swap=%.3fbp/day short_swap=%.3fbp/day split=%s\n",
		*symbol, *trendBars, *lookback, *longBelow, *shortAbove, *exitAbove, *exitBelow, *side, *maxHold, cost, *longSwapBps, *shortSwapBps, *splitDate)
	report("full", trades)
	report("pre-split", pre)
	report("post-split", post)
}

func defaultCostBps(symbol string) int64 {
	switch {
	case strings.Contains(symbol, "USDT"):
		return 20 // 0.1%/side round trip at the median-price fee convention used elsewhere
	case symbol == "XAUUSD" || symbol == "XAGUSD":
		return 5
	case symbol == "AUDUSD" || symbol == "USDJPY":
		return 10 // FX majors -- matches the GBPUSD precedent in docs/STRATEGY_SUITE.md
	case symbol == "UK100" || symbol == "US30" || symbol == "DE40" || symbol == "FR40" || symbol == "J225":
		return 5 // indices
	case symbol == "WTI" || symbol == "BRENT":
		return 8 // energy
	case symbol == "PALLADIUM" || symbol == "COPPER":
		return 10 // metals
	default:
		return 2
	}
}

func sma(bars []domain.Candle) int64 {
	var total int64
	for _, b := range bars {
		total += int64(b.Close)
	}
	return total / int64(len(bars))
}

func readCandles(path string, scaleVal int64, symbol string) ([]domain.Candle, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	var out []domain.Candle
	first := true
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if first {
			first = false
			if len(rec) > 0 && !isNumeric(rec[0]) {
				continue // header row
			}
		}
		if len(rec) < 5 {
			continue
		}
		ms, err := strconv.ParseInt(strings.TrimSpace(rec[0]), 10, 64)
		if err != nil {
			continue
		}
		p := make([]domain.Price, 4)
		parseFailed := false
		for i := 0; i < 4; i++ {
			v, err := strconv.ParseFloat(strings.TrimSpace(rec[i+1]), 64)
			if err != nil {
				parseFailed = true
				break
			}
			s := v * float64(scaleVal)
			if s >= 0 {
				p[i] = domain.Price(int64(s + 0.5))
			} else {
				p[i] = domain.Price(int64(s - 0.5))
			}
		}
		if parseFailed {
			continue
		}
		ot := time.UnixMilli(ms).UTC()
		dur := 24 * time.Hour
		c := domain.Candle{Source: "csv", Symbol: symbol, Timeframe: dur,
			OpenTime: ot, CloseTime: ot.Add(dur), Open: p[0], High: p[1], Low: p[2], Close: p[3], TickCount: 1}
		if c.Validate() == nil {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s contained no valid candles", path)
	}
	return out, nil
}

func isNumeric(s string) bool {
	_, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return err == nil
}
