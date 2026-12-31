// Package coinbase reads crypto spot prices from Coinbase's public price
// API (no key needed). Prices are cached for a few seconds — long enough
// that a busy page doesn't hammer the API, short enough that the 1% desk
// fee covers how far the market can move meanwhile.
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
const CacheFor = 15 * time.Second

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
