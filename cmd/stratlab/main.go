// Command stratlab measures any integrated strategy over a CSV candle file,
// reporting full sample and both time halves with a verdict. It is the single
// measurement entry point for every stop/target strategy (continuation, ICT,
// AMN) and for IBS, so results are directly comparable.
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
	"tradex/internal/feed"
	"tradex/internal/instrument"
	"tradex/internal/strategy/scan"
)

func main() {
	var (
		strategy      = flag.String("strategy", "", "continuation | ict | amn | structuretrend | trianglebreakout | trendlinebreak | trendlinebounce | asianrange | sessionopenmomentum | ebp | ibs | vwapbounce | tradewinkvwapbounce (required)")
		symbol        = flag.String("symbol", "", "instrument symbol (required)")
		path          = flag.String("candles", "", "CSV candle file (required)")
		tf            = flag.String("tf", "1h", "candle interval")
		scaleFlag     = flag.Int64("scale", 0, "price scale; 0 resolves from internal/instrument")
		spread        = flag.Int64("spread-ticks", 0, "spread charged per trade")
		slippage      = flag.Int64("slippage-ticks", 2, "slippage each side")
		costBpsSide   = flag.Int64("cost-bps-per-side", 0, "ad-valorem cost on each fill, in basis points")
		ebpRetraceBps = flag.Int64("ebp-entry-retracement-bps", 5000, "EBP retracement entry (5000 = 50%)")
		ebpStopBps    = flag.Int64("ebp-stop-buffer-atr-bps", 2500, "EBP stop buffer as ATR fraction (2500 = 0.25 ATR)")
		signalFromArg = flag.String("signal-from", "", "include setups detected on/after this UTC date or RFC3339 timestamp")
		signalToArg   = flag.String("signal-to", "", "exclude setups detected on/after this UTC date or RFC3339 timestamp")
		expiry        = flag.Int("expiry-bars", 8, "unfilled limit lifetime")
		maxHold       = flag.Int("max-hold-bars", 48, "time-stop for a stalled position")
		riskUnit      = flag.Int64("risk-unit-ticks", 100, "R unit for hold-exit strategies (IBS)")
		ibsHold       = flag.Int("ibs-hold", 1, "IBS max hold bars")
		ibsLong       = flag.Int64("ibs-long-below-bps", 2000, "IBS long threshold")
		ibsShort      = flag.Int64("ibs-short-above-bps", 0, "IBS short threshold")
		ibsTrend      = flag.Int("ibs-trend-filter-bars", 0, "IBS SMA trend filter window (0 disables)")
		ibsExit       = flag.Int64("ibs-strength-exit-bps", 0, "IBS exit-on-strength threshold (0 disables, uses fixed hold)")
		trendTol      = flag.Int64("trendline-tolerance-ticks", 15, "trendline touch tolerance in ticks")
		trendTouches  = flag.Int("trendline-min-touches", 3, "trendline minimum touches (N swings)")
	)
	flag.Parse()
	if *strategy == "" || *symbol == "" || *path == "" {
		fmt.Fprintln(os.Stderr, "stratlab: -strategy, -symbol and -candles are required")
		os.Exit(2)
	}
	signalFrom, err := parseSignalTime(*signalFromArg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stratlab: invalid -signal-from: %v\n", err)
		os.Exit(2)
	}
	signalTo, err := parseSignalTime(*signalToArg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stratlab: invalid -signal-to: %v\n", err)
		os.Exit(2)
	}
	if !signalFrom.IsZero() && !signalTo.IsZero() && !signalFrom.Before(signalTo) {
		fmt.Fprintln(os.Stderr, "stratlab: -signal-from must be before -signal-to")
		os.Exit(2)
	}
	spec, ok := instrument.Lookup(*symbol)
	scaleVal := *scaleFlag
	if ok && scaleVal == 0 {
		scaleVal = spec.PriceScale
	}
	if scaleVal == 0 {
		fmt.Fprintf(os.Stderr, "stratlab: %s has no verified precision; pass -scale\n", *symbol)
		os.Exit(1)
	}
	interval := feed.IntervalDuration(*tf)
	if interval <= 0 {
		fmt.Fprintf(os.Stderr, "stratlab: unknown timeframe %q\n", *tf)
		os.Exit(1)
	}

	det, err := buildDetector(*strategy, *ibsHold, *ibsLong, *ibsShort, *ibsTrend, *ibsExit, *trendTol, *trendTouches)
	if err == nil {
		det, err = configureEBP(det, *ebpRetraceBps, *ebpStopBps)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "stratlab: %v\n", err)
		os.Exit(1)
	}

	candles, err := readCandles(*path, scaleVal, instrument.Normalize(*symbol), interval)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stratlab: %v\n", err)
		os.Exit(1)
	}
	candles, droppedSessions, err := filterCandlesForStrategy(*strategy, instrument.Normalize(*symbol), candles)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stratlab: %v\n", err)
		os.Exit(1)
	}
	if strings.EqualFold(*strategy, "tradewinkvwapbounce") || strings.EqualFold(*strategy, "tradewink-vwap-bounce") ||
		strings.EqualFold(*strategy, "sessionopenmomentum") || strings.EqualFold(*strategy, "session-open-momentum") {
		fmt.Printf("session filter excluded %d incomplete sessions\n", droppedSessions)
	}

	params := scan.DefaultBTParams()
	params.Costs = scan.Costs{SpreadTicks: *spread, SlippageTicks: *slippage, NotionalBpsPerSide: *costBpsSide}
	params.SpreadTicks = *spread
	params.ExpiryBars = *expiry
	params.MaxHoldBars = *maxHold
	params.RiskUnitTicks = *riskUnit

	admit := signalWindowAdmit(signalFrom, signalTo)
	run := func(c []domain.Candle) (scan.BTResult, error) {
		r, _, err := scan.BacktestFiltered(instrument.Normalize(*symbol), spec, interval, c, det, params, admit)
		return r, err
	}
	full, err := run(candles)
	if err != nil {
		fmt.Fprintf(os.Stderr, "stratlab: %v\n", err)
		os.Exit(1)
	}
	mid := len(candles) / 2
	firstHalf, errA := run(candles[:mid])
	secondHalf, errB := run(candles[mid:])

	fmt.Printf("stratlab  %s  %s  %s  %s\n", det.Name(), det.Spec(), full.Symbol, *tf)
	fmt.Printf("candles   %d bars  %s .. %s   costs spread %d + 2x slip %d + notional %d bps/side\n",
		len(candles), full.From.Format("2006-01-02"), full.To.Format("2006-01-02"), *spread, *slippage, *costBpsSide)
	if !signalFrom.IsZero() || !signalTo.IsZero() {
		fromText, toText := "unbounded", "unbounded"
		if !signalFrom.IsZero() {
			fromText = signalFrom.Format(time.RFC3339)
		}
		if !signalTo.IsZero() {
			toText = signalTo.Format(time.RFC3339)
		}
		fmt.Printf("signal window %s .. %s (UTC, end exclusive)\n", fromText, toText)
	}
	fmt.Println()
	hdr := fmt.Sprintf("%-12s %7s %7s %7s %9s %10s %7s %7s %8s %8s", "sample", "armed", "filled", "trades", "W/L", "net R", "exp.R", "PF", "win%", "maxDD")
	fmt.Println(hdr)
	fmt.Println(strings.Repeat("-", len(hdr)))
	row("full", full, nil)
	row("first half", firstHalf, errA)
	row("second half", secondHalf, errB)

	fmt.Printf("\nexit reasons  stop=%d target=%d time=%d (ambiguous stop=%d)\n", full.StopExits, full.TargetExits, full.TimeExits, full.AmbiguousStops)
	fmt.Println()
	t := full.Report.Trades
	switch {
	case t < 30:
		fmt.Printf("VERDICT: not measurable — %d trades.\n", t)
	case full.ExpectancyRBps <= 0:
		fmt.Printf("VERDICT: negative. %+.3f R/trade over %d trades. Do not promote.\n", rr(full.ExpectancyRBps), t)
	case errA == nil && errB == nil && (firstHalf.ExpectancyRBps <= 0 || secondHalf.ExpectancyRBps <= 0):
		fmt.Printf("VERDICT: not robust. Full %+.3f R, halves %+.3f / %+.3f R.\n",
			rr(full.ExpectancyRBps), rr(firstHalf.ExpectancyRBps), rr(secondHalf.ExpectancyRBps))
	default:
		fmt.Printf("VERDICT: positive in both halves (%+.3f / %+.3f R). Confirm on another instrument.\n",
			rr(firstHalf.ExpectancyRBps), rr(secondHalf.ExpectancyRBps))
	}
}

func filterCandlesForStrategy(strategy, symbol string, candles []domain.Candle) ([]domain.Candle, int, error) {
	switch strings.ToLower(strategy) {
	case "tradewinkvwapbounce", "tradewink-vwap-bounce":
		return features.FilterCompleteTradewinkVWAPSessions(symbol, candles)
	case "sessionopenmomentum", "session-open-momentum":
		return features.FilterCompleteSessionOpenMomentumDays(candles)
	default:
		return candles, 0, nil
	}
}

func rr(bps int64) float64 { return float64(bps) / 10000 }

func parseSignalTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	if parsed, err := time.Parse("2006-01-02", value); err == nil {
		return parsed.UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("want YYYY-MM-DD or RFC3339: %w", err)
	}
	return parsed.UTC(), nil
}

func signalWindowAdmit(from, to time.Time) func(scan.Setup) (bool, error) {
	return func(setup scan.Setup) (bool, error) {
		if !from.IsZero() && setup.DetectedAt.Before(from) {
			return false, nil
		}
		if !to.IsZero() && !setup.DetectedAt.Before(to) {
			return false, nil
		}
		return true, nil
	}
}

func row(label string, r scan.BTResult, err error) {
	if err != nil {
		fmt.Printf("%-12s %s\n", label, err)
		return
	}
	win := 0.0
	if r.Report.Trades > 0 {
		win = float64(r.Wins) * 100 / float64(r.Report.Trades)
	}
	losses := r.Report.Trades - r.Wins
	pf := fmt.Sprintf("%.2f", r.Report.ProfitFactor)
	if r.Report.ProfitFactorInfinite {
		pf = "inf"
	}
	fmt.Printf("%-12s %7d %7d %7d %4d/%-4d %+9.3fR %+7.3fR %7s %7.1f%% %7.1fR\n",
		label, r.Armed, r.Filled, r.Report.Trades, r.Wins, losses, rr(r.NetRBps), rr(r.ExpectancyRBps), pf, win, rr(r.MaxDrawdownRBps))
}

func buildDetector(name string, ibsHold int, ibsLong, ibsShort int64, ibsTrend int, ibsExit int64,
	trendTol int64, trendTouches int) (scan.Detector, error) {
	switch strings.ToLower(name) {
	case "continuation":
		return scan.Continuation{Config: features.DefaultContinuationConfig()}, nil
	case "ict":
		return scan.ICT{Config: features.DefaultICTConfig()}, nil
	case "amn":
		return scan.AMN{Config: features.DefaultAMNConfig()}, nil
	case "structuretrend":
		return scan.StructureTrend{Config: features.DefaultStructureTrendConfig()}, nil
	case "trianglebreakout":
		return scan.TriangleBreakout{Config: features.DefaultTriangleBreakoutConfig()}, nil
	case "trendlinebreak", "trendline-break":
		cfg := features.DefaultTrendlineBreakBounceConfig(features.TrendlineModeBreak)
		cfg.Trendline.ToleranceTicks = trendTol
		cfg.Trendline.MinTouches = trendTouches
		return scan.TrendlineBreak{Config: cfg}, nil
	case "trendlinebounce", "trendline-bounce":
		cfg := features.DefaultTrendlineBreakBounceConfig(features.TrendlineModeBounce)
		cfg.Trendline.ToleranceTicks = trendTol
		cfg.Trendline.MinTouches = trendTouches
		return scan.TrendlineBounce{Config: cfg}, nil
	case "asianrange", "asian-range":
		return scan.AsianRangeBreakout{Config: features.DefaultAsianRangeBreakoutConfig()}, nil
	case "sessionopenmomentum", "session-open-momentum":
		return scan.SessionOpenMomentum{Config: features.DefaultSessionOpenMomentumConfig()}, nil
	case "ebp", "ebp-4h":
		return scan.EBP{Config: features.DefaultEBPConfig()}, nil
	case "ibs":
		return scan.IBS{HoldBars: ibsHold, LongBelowBps: ibsLong, ShortAboveBps: ibsShort,
			TrendFilterBars: ibsTrend, StrengthExitBps: ibsExit}, nil
	case "vwapbounce", "vwap-bounce":
		return scan.VWAPBounce{Config: features.DefaultVWAPBounceConfig()}, nil
	case "tradewinkvwapbounce", "tradewink-vwap-bounce":
		return scan.TradewinkVWAPBounce{}, nil
	}
	return nil, fmt.Errorf("unknown strategy %q", name)
}

func configureEBP(det scan.Detector, entryRetracementBps, stopBufferATRBps int64) (scan.Detector, error) {
	ebp, ok := det.(scan.EBP)
	if !ok {
		return det, nil
	}
	ebp.Config = features.DefaultEBPConfig()
	ebp.Config.EntryRetracementBps = entryRetracementBps
	ebp.Config.StopBufferATRBps = stopBufferATRBps
	if err := ebp.Config.Validate(); err != nil {
		return nil, err
	}
	return ebp, nil
}

func readCandles(path string, scaleVal int64, symbol string, tf time.Duration) ([]domain.Candle, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	var out []domain.Candle
	line := 0
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		line++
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
				return nil, fmt.Errorf("line %d bad price %q", line, rec[i+1])
			}
			s := v * float64(scaleVal)
			if s >= 0 {
				p[i] = domain.Price(int64(s + 0.5))
			} else {
				p[i] = domain.Price(int64(s - 0.5))
			}
		}
		ticks := uint64(1)
		if len(rec) >= 6 {
			ticks, err = strconv.ParseUint(strings.TrimSpace(rec[5]), 10, 64)
			if err != nil {
				return nil, fmt.Errorf("line %d bad volume/tick count %q", line, rec[5])
			}
			if ticks == 0 {
				continue // zero-volume filler bars are not valid VWAP input
			}
		}
		ot := time.UnixMilli(ms).UTC()
		c := domain.Candle{Source: "csv", Symbol: symbol, Timeframe: tf,
			OpenTime: ot, CloseTime: ot.Add(tf), Open: p[0], High: p[1], Low: p[2], Close: p[3], TickCount: ticks}
		if c.Validate() == nil {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s contained no valid candles", path)
	}
	return out, nil
}
