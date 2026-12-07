package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"time"

	"tradex/internal/feed"
	"tradex/internal/instrument"
)

// runMarkets dumps the raw GET /api/v1/markets/{epic} payload for one
// symbol, so dealingRules.minDealSize can be read and transcribed into
// internal/instrument's MinDealSize table by hand -- that table is
// deliberately not auto-populated (see its own comment: an instrument
// absent there returns (0, false) and callers must not guess).
func runMarkets(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		fmt.Fprintln(stderr, "usage: tradex markets <symbol>")
		return 2
	}
	symbol := instrument.Normalize(args[0])

	source, err := feed.NewCapital(feed.CapitalConfig{
		APIKey:     os.Getenv("CAPITAL_API_KEY"),
		Identifier: os.Getenv("CAPITAL_IDENTIFIER"),
		Password:   os.Getenv("CAPITAL_PASSWORD"),
		BaseURL:    os.Getenv("CAPITAL_BASE_URL"),
		Symbols:    []string{symbol},
		Interval:   "1d",
	})
	if err != nil {
		fmt.Fprintf(stderr, "tradex markets: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	payload, err := source.MarketDetails(ctx, symbol)
	if err != nil {
		fmt.Fprintf(stderr, "tradex markets: %v\n", err)
		return 1
	}
	fmt.Fprintln(stdout, string(payload))
	return 0
}
