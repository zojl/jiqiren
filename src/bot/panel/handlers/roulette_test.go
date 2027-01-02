package handlers

import (
	"strings"
	"testing"
	"time"

	"jiqiren/bot/casino"
	"jiqiren/bot/database/model"
)

func TestRouletteBoardIsLaidOutLikeATable(t *testing.T) {
	board := rouletteBoard()
	if (len(board) != 3) {
		t.Fatalf("%d rows", len(board))
	}

	seen := map[int]bool{}
	for i, row := range board {
		if (len(row.Cells) != 12 || row.GridRow != i+1) {
			t.Fatalf("row %d: %d cells, grid row %d", i, len(row.Cells), row.GridRow)
		}
		for j, cell := range row.Cells {
			seen[cell.Number] = true
			if (cell.Color != casino.NumberColor(cell.Number) || cell.GridColumn != j+2) {
				t.Fatalf("%d: color %s, grid column %d", cell.Number, cell.Color, cell.GridColumn)
			}
			// Every number in a row belongs to that row's column bet.
			if (casino.BetPayout(casino.RouletteBet{Kind: casino.BetColumn, Number: row.Column, Amount: 1}, cell.Number) != 3) {
				t.Fatalf("%d is not in column %d", cell.Number, row.Column)
			}
		}
	}
	if (len(seen) != 36 || seen[0]) {
		t.Fatalf("board holds %d numbers", len(seen))
	}

	if (board[0].Cells[0].Number != 3 || board[0].Cells[11].Number != 36 || board[2].Cells[0].Number != 1 || board[2].Cells[11].Number != 34 || board[0].Column != 3 || board[2].Column != 1) {
		t.Fatal("top row is 3…36 (column 3), bottom row 1…34 (column 1)")
	}
}

func TestRouletteBetsLabelForEveryKind(t *testing.T) {
	label := rouletteBetsLabel([]casino.RouletteBet{
		{Kind: casino.BetNumber, Number: 7, Amount: 1},
		{Kind: casino.BetDozen, Number: 2, Amount: 2},
		{Kind: casino.BetColumn, Number: 3, Amount: 3},
		{Kind: casino.BetLow, Amount: 4},
		{Kind: casino.BetHigh, Amount: 5},
		{Kind: casino.BetEven, Amount: 6},
		{Kind: casino.BetOdd, Amount: 7},
		{Kind: casino.BetRed, Amount: 8},
		{Kind: casino.BetBlack, Amount: 9},
	})
	want := "7 × 1, 13–24 × 2, кол. 3 × 3, 1–18 × 4, 19–36 × 5, чёт × 6, нечет × 7, 🔴 × 8, ⚫ × 9"
	if (label != want) {
		t.Fatalf("label = %q", label)
	}
}

func TestBuildRouletteSpinView(t *testing.T) {
	spin := model.CasinoRouletteSpin{
		Id: 9,
		Number: 17,
		Bets: `[{"kind":"number","number":17,"amount":25},{"kind":"red","number":0,"amount":1000}]`,
		Stake: 1025,
		Payout: 900,
		ServerSeed: "seed",
		ServerSeedHash: "hash",
		ClientSeed: "client",
		Created: time.Date(2026, 12, 31, 12, 0, 5, 0, time.UTC),
	}

	view := buildRouletteSpinView(spin)
	if (view.Bets != "17 × 25, 🔴 × 1 000" || view.Color != casino.ColorBlack || view.Net != "−125" || view.IsWin) {
		t.Fatalf("view = %+v", view)
	}
	if (view.Date != "31.12.2026 15:00:05") {
		t.Fatalf("date %q, want MSK", view.Date)
	}

	spin.Payout = 1025 + 1
	if (!buildRouletteSpinView(spin).IsWin) {
		t.Fatal("more back than staked is a win")
	}
}

func TestRouletteTemplate(t *testing.T) {
	page := render(t, "casino_roulette", roulettePageData{
		Tabs: casinoTabsData{Active: "roulette"},
		Balance: "1 000",
		BalanceRaw: 1000,
		SeedHash: "abc123",
		Board: rouletteBoard(),
		Spins: []rouletteSpinView{{Id: 3, Number: 0, Color: "green", Bets: "0 × 1", ServerSeed: "s<eed", ClientSeed: `my "seed"`, Net: "+35", IsWin: true}},
	})

	for _, want := range []string{
		`data-seed-hash="abc123"`, `data-balance="1000"`, `data-bet-number="36"`, `data-bet-kind="red"`,
		`data-bet-kind="dozen" data-bet-number="3"`, `data-bet-kind="column" data-bet-number="1"`, `data-bet-kind="odd"`, `data-bet-kind="high"`,
		`style="grid-row: 3; grid-column: 2"`,
		`<a href="/panel/casino/roulette" class="active">рулетка</a>`,
		`data-server-seed="s&lt;eed"`, `data-client-seed="my &#34;seed&#34;"`,
	} {
		if (!strings.Contains(page, want)) {
			t.Errorf("roulette page lacks %q", want)
		}
	}

	// The fairness details are there, but folded away.
	details := strings.Index(page, `<details class="roulette-fairness">`)
	hash := strings.Index(page, `data-field="seedHash"`)
	closing := details + strings.Index(page[details:], `</details>`)
	if (details < 0 || hash < details || hash > closing || strings.Contains(page, `<details class="roulette-fairness" open`)) {
		t.Fatal("the seed hash must live inside the closed fairness spoiler")
	}
}

func TestCasinoOperationLabelsForRoulette(t *testing.T) {
	if (casinoOperationLabel(model.CasinoKindRouletteBet, nil) != "рулетка: ставка" || casinoOperationLabel(model.CasinoKindRouletteWin, nil) != "рулетка: выигрыш") {
		t.Fatal("roulette ledger labels")
	}
}
