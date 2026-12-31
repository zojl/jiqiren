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
