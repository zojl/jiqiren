// Package coinbase reads crypto spot prices and price history from
// Coinbase's public APIs (no key needed). Spot prices are cached for a few
// seconds — long enough that a busy page doesn't hammer the API, short
// enough that the 0.5% desk fee covers how far the market can move
// meanwhile.
package coinbase

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"sync"
	"time"

	"jiqiren/bot/casino"
)

const baseURL = "https://api.coinbase.com/v2/prices/"

// CacheFor is how long a fetched price is reused.
const CacheFor = 5 * time.Second

var httpClient = &http.Client{Timeout: 5 * time.Second}

var ErrUnavailable = errors.New("курс сейчас недоступен")

// Price is a spot price and when it was fetched. Text is the price as
// Coinbase wrote it, kept on each trade.
type Price struct {
	Symbol string
	USD *big.Rat
	Text string
	FetchedAt time.Time
}

type cached struct {
	price Price
	err error
	at time.Time
}

var (
	cacheMutex sync.Mutex
	cache = map[string]cached{}
)

// SpotPrice returns symbol's USD spot price, fresh within CacheFor. A
// failed fetch is cached too (briefly), so an outage doesn't turn every
// page view into a 5-second wait.
func SpotPrice(symbol string) (Price, error) {
	if (!casino.IsCryptoSymbol(symbol)) {
		return Price{}, fmt.Errorf("coinbase: unknown symbol %q", symbol)
	}

	now := time.Now()
	cacheMutex.Lock()
	entry, ok := cache[symbol]
	cacheMutex.Unlock()
	if (ok && now.Sub(entry.at) < CacheFor) {
		return entry.price, entry.err
	}

	price, err := fetch(symbol)
	if (err != nil) {
		err = fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	cacheMutex.Lock()
	cache[symbol] = cached{price: price, err: err, at: now}
	cacheMutex.Unlock()

	return price, err
}

// FreshSpotPrice fetches symbol's price right now, skipping the cache
// (and refreshing it) — for leveraged trades, where even a few seconds of
// lag would be multiplied by the leverage.
func FreshSpotPrice(symbol string) (Price, error) {
	if (!casino.IsCryptoSymbol(symbol)) {
		return Price{}, fmt.Errorf("coinbase: unknown symbol %q", symbol)
	}

	price, err := fetch(symbol)
	if (err != nil) {
		return Price{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	cacheMutex.Lock()
	cache[symbol] = cached{price: price, at: time.Now()}
	cacheMutex.Unlock()

	return price, nil
}

func fetch(symbol string) (Price, error) {
	response, err := httpClient.Get(baseURL + symbol + "-USD/spot")
	if (err != nil) {
		return Price{}, err
	}
	defer response.Body.Close()

	if (response.StatusCode != http.StatusOK) {
		return Price{}, fmt.Errorf("status %d", response.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if (err != nil) {
		return Price{}, err
	}

	return ParseSpotResponse(symbol, body, time.Now())
}

type spotResponse struct {
	Data struct {
		Amount string `json:"amount"`
		Base string `json:"base"`
		Currency string `json:"currency"`
	} `json:"data"`
}

// ParseSpotResponse reads Coinbase's {"data":{"amount":"…","base":"BTC",
// "currency":"USD"}}, refusing anything that isn't that coin in USD.
func ParseSpotResponse(symbol string, body []byte, fetchedAt time.Time) (Price, error) {
	parsed := spotResponse{}
	if err := json.Unmarshal(body, &parsed); (err != nil) {
		return Price{}, err
	}
	if (parsed.Data.Base != symbol || parsed.Data.Currency != "USD") {
		return Price{}, fmt.Errorf("unexpected pair %s-%s", parsed.Data.Base, parsed.Data.Currency)
	}

	usd, err := casino.ParseUSDPrice(parsed.Data.Amount)
	if (err != nil) {
		return Price{}, err
	}

	return Price{Symbol: symbol, USD: usd, Text: parsed.Data.Amount, FetchedAt: fetchedAt}, nil
}

const candlesURL = "https://api.exchange.coinbase.com/products/"

// CandlesCacheFor: history changes slowly; one request per coin and
// granularity every few minutes, however many players look — except the
// one-minute candles of the hour chart, which would fall minutes behind.
const CandlesCacheFor = 3 * time.Minute
const minuteCandlesCacheFor = 30 * time.Second

func candlesCacheFor(granularity int) time.Duration {
	if (granularity <= 60) {
		return minuteCandlesCacheFor
	}

	return CandlesCacheFor
}

// Candle is one candle's closing price, for charting only — trades never
// use it.
type Candle struct {
	Time time.Time
	Close float64
}

type cachedCandles struct {
	candles []Candle
	err error
	at time.Time
}

var (
	candlesMutex sync.Mutex
	candlesCache = map[string]cachedCandles{}
)

// Candles returns symbol's latest candles (up to 300) of granularity
// seconds, oldest first. Granularity must be one Coinbase offers.
func Candles(symbol string, granularity int) ([]Candle, error) {
	if (!casino.IsCryptoSymbol(symbol)) {
		return nil, fmt.Errorf("coinbase: unknown symbol %q", symbol)
	}
	switch granularity {
	case 60, 300, 900, 3600, 21600, 86400:
	default:
		return nil, fmt.Errorf("coinbase: unsupported granularity %d", granularity)
	}

	key := fmt.Sprintf("%s/%d", symbol, granularity)
	now := time.Now()
	candlesMutex.Lock()
	entry, ok := candlesCache[key]
	candlesMutex.Unlock()
	if (ok && now.Sub(entry.at) < candlesCacheFor(granularity)) {
		return entry.candles, entry.err
	}

	candles, err := fetchCandles(symbol, granularity)
	if (err != nil) {
		err = fmt.Errorf("%w: %v", ErrUnavailable, err)
	}

	candlesMutex.Lock()
	candlesCache[key] = cachedCandles{candles: candles, err: err, at: now}
	candlesMutex.Unlock()

	return candles, err
}

func fetchCandles(symbol string, granularity int) ([]Candle, error) {
	request, err := http.NewRequest("GET", fmt.Sprintf("%s%s-USD/candles?granularity=%d", candlesURL, symbol, granularity), nil)
	if (err != nil) {
		return nil, err
	}
	// The exchange API turns away requests without a User-Agent.
	request.Header.Set("User-Agent", "jiqiren-casino")

	response, err := httpClient.Do(request)
	if (err != nil) {
		return nil, err
	}
	defer response.Body.Close()

	if (response.StatusCode != http.StatusOK) {
		return nil, fmt.Errorf("status %d", response.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if (err != nil) {
		return nil, err
	}

	return ParseCandles(body)
}

// ParseCandles reads Coinbase's [[time, low, high, open, close, volume],
// …] (newest first) into closing prices, oldest first.
func ParseCandles(body []byte) ([]Candle, error) {
	rows := [][]float64{}
	if err := json.Unmarshal(body, &rows); (err != nil) {
		return nil, err
	}

	candles := make([]Candle, 0, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		row := rows[i]
		if (len(row) < 5 || row[4] <= 0) {
			return nil, errors.New("malformed candle")
		}
		candles = append(candles, Candle{Time: time.Unix(int64(row[0]), 0), Close: row[4]})
	}

	return candles, nil
}
