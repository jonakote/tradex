// Command rsi2overnightv2 re-measures the RSI2OVERNIGHT strategy (21:00-01:00
// UTC session, scan.RSI2 detector, no trend filter) with real bid/ask spread
// computed directly from paired bid/ask CSVs, a once-per-rollover overnight
// swap charge (matching sizing.go's documented convention: "-0.411bp/day,
// charged once if the trade holds through the 22:00 UTC rollover"), and a
// strict sequential constraint (no new entry while a trade is open), to
// re-check whether the 2026-11-28 measurement still holds on fresh data,
// separately from the live roster's "zero wins in 6 days" retirement in
// commit d5ceb01 (2026-12-04) -- that retirement was about live sample size,
// not a re-measurement finding the edge itself false.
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
	bidPath := flag.String("bid-candles", "", "CSV of bid-side 15m candles (open_time_ms,open,high,low,close,volume)")
	askPath := flag.String("ask-candles", "", "CSV of ask-side 15m candles, same bars -- used only to compute real average spread")
	longBelow := flag.Int64("long-below-bps", 250, "long when RSI(2) <= this (250 = 2.5)")
	exitAbove := flag.Int64("exit-above-bps", 7500, "exit-on-strength: close out when a later bar's RSI(2) >= this")
	maxHold := flag.Int("max-hold-bars", 32, "fallback max hold (bars) if strength exit never fires")
	sessionStart := flag.Int("session-start-hour", 21, "session start hour UTC (inclusive)")
	sessionEnd := flag.Int("session-end-hour", 1, "session end hour UTC (exclusive) -- wraps past midnight if < start")
	swapBps := flag.Float64("swap-bps", 0.411, "overnight swap in bps of price, charged ONCE if the trade holds through the 22:00 UTC rollover")
	costBpsOverride := flag.Int64("cost-bps", 0, "round-trip cost in bps of price; 0 = compute real average spread from -ask-candles")
	splitDate := flag.String("split-date", "2023-11-10", "pre/post split for the holdout check")
	debugN := flag.Int("debug-n", 0, "print the first N trades with entry/exit detail")
	flag.Parse()

	spec, ok := instrument.Lookup(*symbol)
	if !ok {
		fmt.Fprintln(os.Stderr, "unverified symbol")
		os.Exit(1)
	}
	bidCandles, err := readCandles(*bidPath, spec.PriceScale, instrument.Normalize(*symbol))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	cost := *costBpsOverride
	if cost == 0 && *askPath != "" {
		askCandles, err := readCandles(*askPath, spec.PriceScale, instrument.Normalize(*symbol))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		cost = realSpreadBps(bidCandles, askCandles)
	}

	split, err := time.Parse("2006-01-02", *splitDate)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	candles := bidCandles

	inSession := func(h int) bool {
		if *sessionStart <= *sessionEnd {
			return h >= *sessionStart && h < *sessionEnd
		}
		return h >= *sessionStart || h < *sessionEnd
	}

	// Unconditional baseline: mean forward return over h bars from EVERY
	// bar (not conditioned on the signal or session), so a trade's edge
	// compares against the baseline for the SAME holding period.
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
		retBps    int64
		holdBars  int
		exitKind  string
	}
	var trades []trade

	crossesRollover := func(entryTime, exitTime time.Time) bool {
		for t := entryTime; !t.After(exitTime); t = t.Add(15 * time.Minute) {
			if t.Hour() == 22 && t.Minute() == 0 {
				return true
			}
		}
		return false
	}

	i := 2
	for i < len(candles)-1 {
		c := candles[i]
		if !inSession(c.CloseTime.Hour()) {
			i++
			continue
		}
		rsi, ok := features.RSI2Bps(candles[:i+1])
		if !ok || rsi > *longBelow {
			i++
			continue
		}
		entry := c.Close
		exitIdx := -1
		kind := "MAX_HOLD"
		for h := 1; h <= *maxHold && i+h < len(candles); h++ {
			fRSI, ok := features.RSI2Bps(candles[:i+h+1])
			if !ok {
				continue
			}
			if fRSI >= *exitAbove {
				exitIdx = i + h
				kind = "STRENGTH"
				break
			}
		}
		if exitIdx < 0 {
			h := *maxHold
			if i+h >= len(candles) {
				break // ran off the end; drop, no fabricated exit
			}
			exitIdx = i + h
		}
		exit := candles[exitIdx]
		holdBars := exitIdx - i
		grossBps := int64(exit.Close-entry) * 10000 / int64(entry)
		var swap float64
		if crossesRollover(c.CloseTime, exit.CloseTime) {
			swap = *swapBps
		}
		netBps := grossBps - cost - int64(swap+0.5)

		trades = append(trades, trade{closeTime: exit.CloseTime, retBps: netBps, holdBars: holdBars, exitKind: kind})
		if len(trades) <= *debugN {
			entryRSI, _ := features.RSI2Bps(candles[:i+1])
			exitRSI, _ := features.RSI2Bps(candles[:exitIdx+1])
			fmt.Fprintf(os.Stderr, "trade %d: entry %s rsi2=%d price=%d -> exit %s(%s) rsi2=%d price=%d hold=%d net=%+dbp\n",
				len(trades), c.CloseTime.Format(time.RFC3339), entryRSI, entry, exit.CloseTime.Format(time.RFC3339), kind, exitRSI, exit.Close, holdBars, netBps)
		}
		i = exitIdx + 1 // sequential: no new entry while this trade is open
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
	fmt.Printf("symbol=%s long_below=%dbps exit_above=%dbps max_hold=%d session=%02d-%02dUTC cost=%dbps(real) swap=%.3fbp(once/rollover) split=%s\n",
		*symbol, *longBelow, *exitAbove, *maxHold, *sessionStart, *sessionEnd, cost, *swapBps, *splitDate)
	report("full", trades)
	report("pre-split", pre)
	report("post-split", post)
}

// realSpreadBps computes the mean (ask.Close - bid.Close) in bps of bid
// price, over bars present in both series at the same OpenTime -- the
// actual round-trip cost of crossing the spread once each way.
func realSpreadBps(bid, ask []domain.Candle) int64 {
	askByTime := make(map[int64]domain.Price, len(ask))
	for _, c := range ask {
		askByTime[c.OpenTime.UnixMilli()] = c.Close
	}
	var sum float64
	var n int
	for _, b := range bid {
		a, ok := askByTime[b.OpenTime.UnixMilli()]
		if !ok || b.Close == 0 {
			continue
		}
		sum += float64(a-b.Close) * 10000 / float64(b.Close)
		n++
	}
	if n == 0 {
		return 2
	}
	avg := sum / float64(n)
	if avg < 0 {
		avg = 0
	}
	return int64(avg + 0.5)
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
		for i := 0; i < 4; i++ {
			v, err := strconv.ParseFloat(strings.TrimSpace(rec[i+1]), 64)
			if err != nil {
				return nil, err
			}
			s := v * float64(scaleVal)
			if s >= 0 {
				p[i] = domain.Price(int64(s + 0.5))
			} else {
				p[i] = domain.Price(int64(s - 0.5))
			}
		}
		ot := time.UnixMilli(ms).UTC()
		dur := 15 * time.Minute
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
