//go:build ignore

// Ad hoc research-only probe (not merged into any command), per ClickUp
// 1an339rm3mu: try fetching USATECHIDXUSD/USA500IDXUSD M1 from Dukascopy
// for 2022-2023, to extend the noise-band momentum test before Capital.com's
// own 2024+ history. Bypasses internal/feed/dukascopy's "published"
// allowlist deliberately (these symbols are not verified/registered
// instruments for trading, only probed here for research bars) and guesses
// the price scale empirically (sanity-checked against known index levels).
//
// Run: go run scripts/research_duka_idx.go <symbol> <scale> <from> <to> <out.csv>
package main

import (
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"strconv"
	"time"

	"tradex/internal/encoding/lzma"
)

const (
	baseURL = "https://datafeed.dukascopy.com/datafeed"
	ua      = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

type rec struct {
	t              time.Time
	o, h, l, c, v  float64
}

func main() {
	if len(os.Args) < 6 {
		fmt.Fprintln(os.Stderr, "usage: symbol scale from to out.csv")
		os.Exit(2)
	}
	symbol := os.Args[1]
	scale, _ := strconv.ParseFloat(os.Args[2], 64)
	from, _ := time.Parse("2006-01-02", os.Args[3])
	to, _ := time.Parse("2006-01-02", os.Args[4])
	out := os.Args[5]

	f, err := os.Create(out)
	must(err)
	defer f.Close()
	w := csv.NewWriter(f)
	defer w.Flush()
	w.Write([]string{"open_time_ms", "open", "high", "low", "close", "volume"})

	client := &http.Client{Timeout: 60 * time.Second}
	day := from
	missing, fetched := 0, 0
	for day.Before(to) {
		url := fmt.Sprintf("%s/%s/%04d/%02d/%02d/BID_candles_min_1.bi5",
			baseURL, symbol, day.Year(), int(day.Month())-1, day.Day())
		data, err := fetchOnce(client, url)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", day.Format("2006-01-02"), err)
			day = day.AddDate(0, 0, 1)
			time.Sleep(300 * time.Millisecond)
			continue
		}
		if len(data) == 0 {
			missing++
			day = day.AddDate(0, 0, 1)
			time.Sleep(200 * time.Millisecond)
			continue
		}
		payload, err := lzma.Decode(data)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: decode: %v\n", day.Format("2006-01-02"), err)
			day = day.AddDate(0, 0, 1)
			continue
		}
		recs := decode(payload, day, scale)
		for _, r := range recs {
			w.Write([]string{
				strconv.FormatInt(r.t.UnixMilli(), 10),
				fmtf(r.o), fmtf(r.h), fmtf(r.l), fmtf(r.c), fmtf(r.v),
			})
		}
		fetched++
		if fetched%50 == 0 {
			w.Flush()
			fmt.Fprintf(os.Stderr, "progress: %s day=%s fetched=%d missing=%d\n",
				symbol, day.Format("2006-01-02"), fetched, missing)
		}
		day = day.AddDate(0, 0, 1)
		time.Sleep(250 * time.Millisecond)
	}
	w.Flush()
	fmt.Fprintf(os.Stderr, "done %s: fetched=%d missing=%d -> %s\n", symbol, fetched, missing, out)
}

func fmtf(v float64) string { return strconv.FormatFloat(v, 'f', 4, 64) }

func fetchOnce(client *http.Client, url string) ([]byte, error) {
	for attempt := 0; attempt < 5; attempt++ {
		req, _ := http.NewRequest("GET", url, nil)
		req.Header.Set("User-Agent", ua)
		resp, err := client.Do(req)
		if err != nil {
			time.Sleep(time.Duration(1+attempt) * time.Second)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode == 404 {
			return nil, nil
		}
		if resp.StatusCode == 503 || resp.StatusCode == 429 {
			time.Sleep(time.Duration(2<<uint(attempt)) * time.Second)
			continue
		}
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("http %d", resp.StatusCode)
		}
		return body, nil
	}
	return nil, fmt.Errorf("exhausted retries")
}

func decode(payload []byte, day time.Time, scale float64) []rec {
	const recordSize = 24
	epoch := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	var out []rec
	for i := 0; i+recordSize <= len(payload); i += recordSize {
		offsetSec := int32(binary.BigEndian.Uint32(payload[i : i+4]))
		o := int32(binary.BigEndian.Uint32(payload[i+4 : i+8]))
		c := int32(binary.BigEndian.Uint32(payload[i+8 : i+12]))
		l := int32(binary.BigEndian.Uint32(payload[i+12 : i+16]))
		h := int32(binary.BigEndian.Uint32(payload[i+16 : i+20]))
		vbits := binary.BigEndian.Uint32(payload[i+20 : i+24])
		v := float64(math.Float32frombits(vbits))
		out = append(out, rec{
			t: epoch.Add(time.Duration(offsetSec) * time.Second),
			o: float64(o) / scale, h: float64(h) / scale,
			l: float64(l) / scale, c: float64(c) / scale, v: v,
		})
	}
	return out
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}
