package features

import (
	"errors"
	"time"

	"tradex/internal/domain"
	"tradex/internal/instrument"
)

const TradewinkVWAPBounceSpecVersion = "tradewink-vwap-bounce-0.2.0"

type TradewinkVWAPBouncePattern struct {
	Kind                      VWAPBounceKind
	Entry, Stop, Target, VWAP domain.Price
	RiskTicks                 int64
	DetectedAt, TimeExitAt    time.Time
	SpecVersion               string
}

// TradewinkVWAPSession returns the anchor interval appropriate to this instrument.
func TradewinkVWAPSession(symbol string, at time.Time) (time.Time, time.Time, bool) {
	if symbol == "BTCUSD" {
		u := at.UTC()
		start := time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
		return start, start.Add(24 * time.Hour), true
	}
	if symbol != "EURUSD" && symbol != "GBPUSD" {
		return time.Time{}, time.Time{}, false
	}
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		return time.Time{}, time.Time{}, false
	}
	local := at.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 7, 0, 0, 0, loc)
	end := time.Date(local.Year(), local.Month(), local.Day(), 16, 0, 0, 0, loc)
	return start.UTC(), end.UTC(), true
}

func DetectTradewinkVWAPBounce(spec instrument.Spec, window []domain.Candle, spreadTicks int64) (TradewinkVWAPBouncePattern, bool) {
	if len(window) < 13 || spreadTicks < 0 || spec.PriceScale <= 0 {
		return TradewinkVWAPBouncePattern{}, false
	}
	last := window[len(window)-1]
	start, end, ok := TradewinkVWAPSession(last.Symbol, last.OpenTime)
	if !ok || last.Timeframe != 15*time.Minute || last.OpenTime.Before(start) || !last.CloseTime.Before(end) {
		return TradewinkVWAPBouncePattern{}, false
	}
	var bars []domain.Candle
	for _, b := range window {
		if !b.OpenTime.Before(start) && b.OpenTime.Before(end) {
			bars = append(bars, b)
		}
	}
	if len(bars) < 13 || bars[len(bars)-1].OpenTime != last.OpenTime {
		return TradewinkVWAPBouncePattern{}, false
	}
	for i := 1; i < len(bars); i++ {
		if !bars[i].OpenTime.Equal(bars[i-1].CloseTime) {
			return TradewinkVWAPBouncePattern{}, false
		}
	}
	vwaps := make([]domain.Price, len(bars))
	var weighted, volume int64
	for i, b := range bars {
		if b.TickCount == 0 || b.TickCount > uint64(^uint64(0)>>1) {
			return TradewinkVWAPBouncePattern{}, false
		}
		v := int64(b.TickCount)
		typical := (int64(b.High) + int64(b.Low) + int64(b.Close)) / 3
		if typical <= 0 || v > int64(^uint64(0)>>1)/typical || weighted > int64(^uint64(0)>>1)-typical*v {
			return TradewinkVWAPBouncePattern{}, false
		}
		weighted += typical * v
		volume += v
		vwaps[i] = domain.Price(weighted / volume)
	}
	ix := len(bars) - 1
	touch := bars[ix-1]
	// Three preceding completed bars establish a rising/falling trend above/below rising/falling VWAP.
	long, short := true, true
	for j := ix - 4; j < ix-1; j++ {
		if bars[j].Close <= vwaps[j] || (j > ix-4 && vwaps[j] <= vwaps[j-1]) {
			long = false
		}
		if bars[j].Close >= vwaps[j] || (j > ix-4 && vwaps[j] >= vwaps[j-1]) {
			short = false
		}
	}
	within := func(p, v domain.Price) bool {
		d := int64(p) - int64(v)
		if d < 0 {
			d = -d
		}
		return d*10000 <= int64(v)*30
	}
	longTouch := long && within(touch.Low, vwaps[ix-1])
	shortTouch := short && within(touch.High, vwaps[ix-1])
	// Pullback activity is compared with the three trend bars; confirmation uses preceding two bars.
	var impulse int64
	for j := ix - 4; j <= ix-2; j++ {
		impulse += int64(bars[j].TickCount)
	}
	lowPullback := int64(touch.TickCount)*3 < impulse
	confirmVol := int64(last.TickCount)*2 >= 3*(int64(touch.TickCount)+int64(bars[ix-2].TickCount))
	var kind VWAPBounceKind
	var stop, target domain.Price
	if longTouch && lowPullback && last.Close > touch.High && last.Close > vwaps[ix] && confirmVol {
		kind = VWAPBounceBullish
		stop = touch.Low - 1
		target = priorSwingHigh(bars[ix-9 : ix-1])
	} else if shortTouch && lowPullback && last.Close < touch.Low && last.Close < vwaps[ix] && confirmVol {
		kind = VWAPBounceBearish
		stop = touch.High + 1
		target = priorSwingLow(bars[ix-9 : ix-1])
	} else {
		return TradewinkVWAPBouncePattern{}, false
	}
	entry := last.Close
	risk := int64(entry) - int64(stop)
	reward := int64(target) - int64(entry)
	if kind == VWAPBounceBearish {
		risk = -risk
		reward = -reward
	}
	if risk <= 0 || reward < 2*risk {
		return TradewinkVWAPBouncePattern{}, false
	}
	return TradewinkVWAPBouncePattern{Kind: kind, Entry: entry, Stop: stop, Target: target, VWAP: vwaps[ix], RiskTicks: risk, DetectedAt: last.CloseTime, TimeExitAt: end, SpecVersion: TradewinkVWAPBounceSpecVersion}, true
}

// FilterCompleteTradewinkVWAPSessions removes sessions with missing or malformed 15m bars.
// It is an offline data-quality gate; the detector itself only sees information through the current bar.
func FilterCompleteTradewinkVWAPSessions(symbol string, candles []domain.Candle) ([]domain.Candle, int, error) {
	if symbol != "EURUSD" && symbol != "GBPUSD" && symbol != "BTCUSD" {
		return nil, 0, errors.New("unsupported Tradewink VWAP symbol")
	}
	const interval = 15 * time.Minute
	sessions := make(map[time.Time][]domain.Candle)
	var order []time.Time
	for _, bar := range candles {
		if bar.Symbol != symbol || bar.Timeframe != interval || !bar.CloseTime.Equal(bar.OpenTime.Add(interval)) {
			return nil, 0, errors.New("invalid Tradewink VWAP candle identity or interval")
		}
		start, end, ok := TradewinkVWAPSession(symbol, bar.OpenTime)
		if !ok {
			return nil, 0, errors.New("cannot resolve Tradewink VWAP session")
		}
		if bar.OpenTime.Before(start) || !bar.OpenTime.Before(end) || bar.CloseTime.After(end) {
			continue
		}
		if _, exists := sessions[start]; !exists {
			order = append(order, start)
		}
		sessions[start] = append(sessions[start], bar)
	}
	var kept []domain.Candle
	dropped := 0
	for _, start := range order {
		bars := sessions[start]
		_, end, _ := TradewinkVWAPSession(symbol, start)
		expected := int(end.Sub(start) / interval)
		complete := len(bars) == expected && bars[0].OpenTime.Equal(start) && bars[len(bars)-1].CloseTime.Equal(end)
		for i := 1; complete && i < len(bars); i++ {
			complete = bars[i].OpenTime.Equal(bars[i-1].CloseTime)
		}
		if !complete {
			dropped++
			continue
		}
		kept = append(kept, bars...)
	}
	return kept, dropped, nil
}
