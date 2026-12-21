//go:build ignore

// Standalone fetch probe for the Friday 30-min opening-range breakout test
// (ClickUp 1an339rm3mw). Not built by default; run with:
//
//	go run scripts/research_orb_fetch.go
//
// The paper's rule only trades the Friday NY session, so rather than
// pulling ~3 years of continuous 1-minute bars (thousands of paged
// requests against Capital.com's demo API), this fetches a single
// 09:00-16:10 America/New_York window per Friday from 2024-01-01 through
// "now" for US100 bid and ask 1-minute candles. Capital.com's intraday
// history for US100 only starts in 2024 (confirmed by the noise-band
// research task, ClickUp 1an339rm3mu). Market-data only: read-only
// History() calls, same as every other ad hoc research script here.
package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"strconv"
	"time"

	"tradex/internal/feed"
	"tradex/internal/instrument"
)

var ny = mustLoadLocation("America/New_York")

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

func fridaysFrom2024() []time.Time {
	var fridays []time.Time
	d := time.Date(2024, 1, 1, 0, 0, 0, 0, ny)
	for d.Weekday() != time.Friday {
		d = d.AddDate(0, 0, 1)
	}
	now := time.Now().In(ny)
	for !d.After(now) {
		fridays = append(fridays, d)
		d = d.AddDate(0, 0, 7)
	}
	return fridays
}

func main() {
	if err := os.MkdirAll("data/orb", 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	spec, ok := instrument.Lookup("US100")
	if !ok {
		fmt.Fprintln(os.Stderr, "no instrument spec for US100")
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
	defer cancel()

	fridays := fridaysFrom2024()
	fmt.Printf("fetching %d Fridays\n", len(fridays))

	for _, side := range []string{"bid", "ask"} {
		source, err := feed.NewCapital(feed.CapitalConfig{
			APIKey:     os.Getenv("CAPITAL_API_KEY"),
			Identifier: os.Getenv("CAPITAL_IDENTIFIER"),
			Password:   os.Getenv("CAPITAL_PASSWORD"),
			BaseURL:    os.Getenv("CAPITAL_BASE_URL"),
			Symbols:    []string{"US100"},
			Interval:   "1m",
			Side:       side,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		outPath := fmt.Sprintf("data/orb/US100_1m_%s.csv", side)
		f, err := os.Create(outPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		w := csv.NewWriter(f)
		w.Write([]string{"open_time_ms", "open", "high", "low", "close"})

		total := 0
		for i, fri := range fridays {
			from := time.Date(fri.Year(), fri.Month(), fri.Day(), 9, 0, 0, 0, ny).UTC()
			to := time.Date(fri.Year(), fri.Month(), fri.Day(), 16, 10, 0, 0, ny).UTC()
			candles, err := source.History(ctx, "US100", from, to)
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s %s: %v (continuing)\n", side, fri.Format("2006-01-02"), err)
				continue
			}
			for _, c := range candles {
				w.Write([]string{
					strconv.FormatInt(c.OpenTime.UnixMilli(), 10),
					strconv.FormatFloat(spec.Price(int64(c.Open)), 'f', -1, 64),
					strconv.FormatFloat(spec.Price(int64(c.High)), 'f', -1, 64),
					strconv.FormatFloat(spec.Price(int64(c.Low)), 'f', -1, 64),
					strconv.FormatFloat(spec.Price(int64(c.Close)), 'f', -1, 64),
				})
			}
			total += len(candles)
			if i%20 == 0 {
				w.Flush()
				fmt.Printf("%s: %d/%d Fridays done, %d bars so far\n", side, i+1, len(fridays), total)
			}
		}
		w.Flush()
		f.Close()
		fmt.Printf("%s: done, %d total bars -> %s\n", side, total, outPath)
	}
}
