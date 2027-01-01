package coinbase

import (
	"testing"
	"time"
)

func TestParseSpotResponse(t *testing.T) {
	at := time.Now()
	price, err := ParseSpotResponse("BTC", []byte(`{"data":{"amount":"49696.04","base":"BTC","currency":"USD"}}`), at)
	if (err != nil || price.Text != "49696.04" || price.USD.FloatString(2) != "49696.04" || !price.FetchedAt.Equal(at)) {
		t.Fatalf("price = %+v, err = %v", price, err)
	}

	bad := map[string]string{
		"wrong coin": `{"data":{"amount":"1611.26","base":"ETH","currency":"USD"}}`,
		"wrong currency": `{"data":{"amount":"45000","base":"BTC","currency":"EUR"}}`,
		"no amount": `{"data":{"base":"BTC","currency":"USD"}}`,
		"zero": `{"data":{"amount":"0","base":"BTC","currency":"USD"}}`,
		"error body": `{"errors":[{"id":"not_found"}]}`,
		"not json": `<html>`,
	}
	for name, body := range bad {
		if _, err := ParseSpotResponse("BTC", []byte(body), at); (err == nil) {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestSpotPriceRefusesUnknownSymbols(t *testing.T) {
	if _, err := SpotPrice("DOGE"); (err == nil) {
		t.Fatal("unknown symbol accepted")
	}
}

func TestParseCandles(t *testing.T) {
	body := []byte(`[[1798732800,49518.85,49719.67,49580.99,49644.94,140.04],[1798729200,49575.49,50750,50670.04,49581.01,1726.11]]`)
	candles, err := ParseCandles(body)
	if (err != nil || len(candles) != 2) {
		t.Fatalf("candles = %+v, err = %v", candles, err)
	}
	if (candles[0].Time.Unix() != 1798729200 || candles[0].Close != 49581.01 || candles[1].Close != 49644.94) {
		t.Fatalf("candles must be oldest first with closing prices: %+v", candles)
	}

	for name, bad := range map[string]string{"short row": `[[1,2,3]]`, "zero close": `[[1,2,3,4,0,6]]`, "not json": `{"message":"NotFound"}`} {
		if _, err := ParseCandles([]byte(bad)); (err == nil) {
			t.Errorf("%s accepted", name)
		}
	}
	if candles, err := ParseCandles([]byte(`[]`)); (err != nil || len(candles) != 0) {
		t.Fatal("an empty history is fine")
	}
}

func TestCandlesRefusesBadInput(t *testing.T) {
	if _, err := Candles("DOGE", 3600); (err == nil) {
		t.Fatal("unknown symbol accepted")
	}
	if _, err := Candles("BTC", 1234); (err == nil) {
		t.Fatal("unsupported granularity accepted")
	}
}

func TestCandlesCacheFor(t *testing.T) {
	if (candlesCacheFor(60) != 30*time.Second || candlesCacheFor(300) != CandlesCacheFor || candlesCacheFor(86400) != CandlesCacheFor) {
		t.Fatal("cache time")
	}
}
