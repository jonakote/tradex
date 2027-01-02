package features

import (
	"errors"
	"math"
	"time"

	"tradex/internal/domain"
)

// TrendlineKind distinguishes a support line (fitted through swing lows,
// implying an uptrend) from a resistance line (fitted through swing highs,
// implying a downtrend). A trendline is geometric evidence only; it is not
// an executable trade by itself (see trendlinebreakbounce.go for that).
type TrendlineKind string

const (
	TrendlineSupport    TrendlineKind = "SUPPORT"
	TrendlineResistance TrendlineKind = "RESISTANCE"
)

// TrendlineConfig controls the deterministic trendline fit. Price values are
// expressed in domain ticks (or an ATR-derived tick count supplied by the
// caller); tolerance is the maximum perpendicular-in-price distance a touch
// may sit from the fitted line and still count as a touch.
type TrendlineConfig struct {
	// MinTouches is N: the number of most-recent confirmed swing
	// lows/highs used to fit the line. Must be >=3 (a line through two
	// points always "fits"; it is not evidence of anything).
	MinTouches int `json:"min_touches"`
	// ToleranceTicks is how far (in ticks) a touch may sit from the
	// fitted line and still count, and how far a close may cross the
	// line between touches before the line is invalidated.
	ToleranceTicks int64 `json:"tolerance_ticks"`
	// MaxAgeBars bounds the pivot-index span from the first to the last
	// touch. A line fitted across touches spanning longer than this is
	// stale/structurally irrelevant and rejected.
	MaxAgeBars int `json:"max_age_bars"`
}

func DefaultTrendlineConfig() TrendlineConfig {
	return TrendlineConfig{MinTouches: 3, ToleranceTicks: 15, MaxAgeBars: 200}
}

func (c TrendlineConfig) Validate() error {
	if c.MinTouches < 3 {
		return errors.New("trendline minimum touches must be at least three")
	}
	if c.ToleranceTicks < 0 {
		return errors.New("trendline tolerance cannot be negative")
	}
	if c.MaxAgeBars <= 0 {
		return errors.New("trendline max age must be positive")
	}
	return nil
}

// Trendline is a confirmed, timestamped line built only from confirmed
// swings. It can be projected to any later index without re-reading future
// candles, exactly like TrianglePattern's boundaries.
type Trendline struct {
	Kind           TrendlineKind `json:"kind"`
	StartIndex     int           `json:"start_index"`
	EndIndex       int           `json:"end_index"`
	StartPrice     domain.Price  `json:"start_price"`
	EndPrice       domain.Price  `json:"end_price"`
	Touches        int           `json:"touches"`
	ToleranceTicks int64         `json:"tolerance_ticks"`
	StartAt        time.Time     `json:"start_at"`
	DetectedAt     time.Time     `json:"detected_at"`
}

func (l Trendline) at(index int) float64 {
	return lineAt(l.StartIndex, l.EndIndex, l.StartPrice, l.EndPrice, index)
}

// BoundaryAt projects the line to any index (including beyond EndIndex).
func (l Trendline) BoundaryAt(index int) domain.Price {
	return domain.Price(math.Round(l.at(index)))
}

// DetectTrendline fits a line through the last config.MinTouches confirmed
// swing lows (kind=SwingLow -> TrendlineSupport, an uptrend line) or swing
// highs (kind=SwingHigh -> TrendlineResistance, a downtrend line).
//
// Requirements, all deterministic and checked before any geometry is
// trusted:
//  1. at least MinTouches confirmed swings of the requested kind, all from
//     the same instrument/timeframe stream, strictly increasing in time;
//  2. every touch within ToleranceTicks of the fitted line (same tolerance
//     test as triangle.go's fitsLine);
//  3. the line's slope has the expected sign (support rises, resistance
//     falls -- a flat or wrong-signed fit is not a trendline, it is noise);
//  4. the pivot-index span from first to last touch is <= MaxAgeBars.
//
// Returns false for ambiguous or insufficient geometry rather than
// inventing a line.
func DetectTrendline(swings []Swing, kind SwingKind, config TrendlineConfig) (Trendline, bool) {
	if config.Validate() != nil {
		return Trendline{}, false
	}
	if kind != SwingHigh && kind != SwingLow {
		return Trendline{}, false
	}
	pts := confirmedSwings(swings, kind)
	if len(pts) < config.MinTouches {
		return Trendline{}, false
	}
	pts = pts[len(pts)-config.MinTouches:]
	if !sameStream(pts) {
		return Trendline{}, false
	}
	first, last := pts[0], pts[len(pts)-1]
	span := last.PivotIndex - first.PivotIndex
	if span <= 0 || span > config.MaxAgeBars {
		return Trendline{}, false
	}
	m := slope(first, last)
	switch kind {
	case SwingLow:
		if m <= 0 {
			return Trendline{}, false
		}
	case SwingHigh:
		if m >= 0 {
			return Trendline{}, false
		}
	}
	if !fitsLine(pts, config.ToleranceTicks) {
		return Trendline{}, false
	}
	tlKind := TrendlineSupport
	if kind == SwingHigh {
		tlKind = TrendlineResistance
	}
	return Trendline{
		Kind:           tlKind,
		StartIndex:     first.PivotIndex,
		EndIndex:       last.PivotIndex,
		StartPrice:     first.Price,
		EndPrice:       last.Price,
		Touches:        len(pts),
		ToleranceTicks: config.ToleranceTicks,
		StartAt:        first.PivotTime.UTC(),
		DetectedAt:     last.ConfirmedAt.UTC(),
	}, true
}

// ValidBetweenTouches enforces "no close beyond it between touches": across
// window[StartIndex..min(EndIndex,len(window)-1)], no candle closed beyond
// the line (by more than ToleranceTicks) on the invalidating side -- below
// for a support line, above for a resistance line. window must be indexed
// identically to the swing pivot indices used to build this line (i.e. the
// same trailing window passed to the fresh SwingDetector that produced the
// swings DetectTrendline consumed).
func (l Trendline) ValidBetweenTouches(window []domain.Candle) bool {
	end := l.EndIndex
	if end >= len(window) {
		end = len(window) - 1
	}
	for i := l.StartIndex; i <= end; i++ {
		if i < 0 {
			continue
		}
		line := l.at(i)
		close := float64(window[i].Close)
		switch l.Kind {
		case TrendlineSupport:
			if close < line-float64(l.ToleranceTicks) {
				return false
			}
		case TrendlineResistance:
			if close > line+float64(l.ToleranceTicks) {
				return false
			}
		}
	}
	return true
}
