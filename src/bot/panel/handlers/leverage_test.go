package handlers

import (
	"strings"
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
	"jiqiren/bot/database/repository"
	"jiqiren/bot/external/coinbase"
)

var leverageOpenedAt = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

func openPosition(side string) model.CasinoLeveragePosition {
	return model.CasinoLeveragePosition{Id: 4, Symbol: "BTC", Side: side, Leverage: 10, Margin: 1000, Notional: 10000, EntryPrice: "50000", OpenFee: 10, Status: model.LeverageStatusOpen, Opened: leverageOpenedAt}
}

func TestBuildOpenLeverageView(t *testing.T) {
	price, _ := casino.ParseUSDPrice("51500")
	view := buildOpenLeverageView(openPosition(casino.LeverageLong), &coinbase.Price{Symbol: "BTC", USD: price, Text: "51500"}, leverageOpenedAt.Add(time.Hour))
	// +3% at ×10 an hour later: equity 1289 — +279 on the 1000 margin and
	// the 10 paid to open it, the same as closing now would show.
	if (view.Side != "лонг" || !view.IsLong || view.PnL != "+279" || view.PnLPercent != "+27.9%" || !view.IsProfit) {
		t.Fatalf("view = %+v", view)
	}
	if (view.Current != "$51 500" || view.Entry != "$50 000" || !strings.HasPrefix(view.Liquidation, "$45 055.") || view.Notional != "10 000") {
		t.Fatalf("prices: %+v", view)
	}
	// Closing now pays 1289: the 10 closing fee and 1 of funding taken.
	if (view.Payout != "1 289" || view.OpenFee != "10" || view.CloseFee != "10" || view.Funding != "1") {
		t.Fatalf("closing costs: %+v", view)
	}

	short := buildOpenLeverageView(openPosition(casino.LeverageShort), &coinbase.Price{Symbol: "BTC", USD: price, Text: "51500"}, leverageOpenedAt)
	if (short.Side != "шорт" || short.PnL != "−320" || short.PnLPercent != "−32.0%" || short.IsProfit) {
		t.Fatalf("short = %+v", short)
	}

	blind := buildOpenLeverageView(openPosition(casino.LeverageLong), nil, leverageOpenedAt)
	if (blind.Current != "" || blind.PnL != "" || blind.Liquidation == "") {
		t.Fatalf("without a price: %+v", blind)
	}
}

func TestBuildClosedLeverageView(t *testing.T) {
	closed := leverageOpenedAt.Add(2 * time.Hour)
	position := openPosition(casino.LeverageLong)
	position.Status = model.LeverageStatusLiquidated
	position.ExitPrice = "44000"
	position.Closed = &closed
	view := buildClosedLeverageView(position)
	if (view.Status != "ликвидирована" || view.PnL != "−1 010" || view.Exit != "$44 000" || view.Closed != "31.12 17:00" || view.IsProfit) {
		t.Fatalf("view = %+v", view)
	}

	position.Status = model.LeverageStatusClosed
	position.Payout = 1289
	if (buildClosedLeverageView(position).PnL != "+279" || buildClosedLeverageView(position).Status != "закрыта") {
		t.Fatal("a closed position's result is payout − margin − opening fee")
	}
}

func TestSignedPercent(t *testing.T) {
	cases := map[[2]int64]string{{289, 1000}: "+28.9%", {-310, 1000}: "−31.0%", {0, 100}: "+0.0%", {5, 0}: ""}
	for in, want := range cases {
		if got := signedPercent(in[0], in[1]); (got != want) {
			t.Errorf("signedPercent(%d, %d) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

func TestBuildChartPositions(t *testing.T) {
	eth := openPosition(casino.LeverageShort)
	eth.Symbol = "ETH"
	positions := buildChartPositions([]model.CasinoLeveragePosition{openPosition(casino.LeverageLong), eth}, "BTC", leverageOpenedAt)
	if (len(positions) != 1 || positions[0].Entry != 50000 || positions[0].Liquidation != 45050 || !positions[0].IsLong || positions[0].Label != "лонг ×10") {
		t.Fatalf("positions = %+v", positions)
	}
}

func TestLeverageTopAndPage(t *testing.T) {
	now := leverageOpenedAt.Add(time.Hour)
	rows := buildCasinoTopLeverageRows([]repository.CasinoTopLeverage{{
		CasinoTopPlayer: repository.CasinoTopPlayer{UserId: 7, Username: "Testoviy Igrok", FractionIcon: "🈵", Level: 39},
		Symbol: "TON", Side: casino.LeverageShort, Leverage: 5, Net: 4200, Closed: now.Add(-time.Minute),
	}}, 7, now)
	if (len(rows) != 1 || rows[0].Position != "шорт TON ×5" || rows[0].Net != "+4 200" || !rows[0].IsMe) {
		t.Fatalf("rows = %+v", rows)
	}

	top := render(t, "casino_top", casinoTopData{Tabs: casinoTabsData{Active: "top"}, Leverage: rows})
	if (!strings.Contains(top, "сделки с плечом за сутки") || !strings.Contains(top, "шорт TON ×5")) {
		t.Fatal("top page leverage board")
	}

	page := render(t, "casino_crypto", cryptoPageData{Tabs: casinoTabsData{Active: "crypto"}, Coins: buildCryptoCoinViews(nil, stubPrices(nil)), Leverages: casino.LeverageChoices()})
	for _, want := range []string{`data-leverage-side="short"`, `data-leverage="10"`, `data-leverage="50">×50</button>`, `class="btn lottery-count selected" data-leverage="2"`, `data-close-url="/panel/casino/crypto/leverage/close"`} {
		if (!strings.Contains(page, want)) {
			t.Errorf("crypto page lacks %q", want)
		}
	}

	if (casinoOperationLabel(model.CasinoKindLeverageOpen+":BTC", nil) != "плечо: залог BTC" || casinoOperationLabel(model.CasinoKindLeverageClose+":ETH", nil) != "плечо: закрытие ETH") {
		t.Fatal("leverage ledger labels")
	}
}
